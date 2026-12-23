package transport

import (
	"errors"
	"strings"
	"syscall"
	"testing"

	"github.com/alsotoes/momo/src/storage"
)

// extractSnapshotID pulls the SnapshotId out of the create/list XML.
func extractSnapshotID(t *testing.T, resp string) string {
	t.Helper()
	const open = "<SnapshotId>"
	i := strings.Index(resp, open)
	if i < 0 {
		t.Fatalf("response missing SnapshotId:\n%s", resp)
	}
	rest := resp[i+len(open):]
	j := strings.Index(rest, "</SnapshotId>")
	if j < 0 {
		t.Fatalf("response has unterminated SnapshotId:\n%s", resp)
	}
	return rest[:j]
}

// assertContains fails when resp lacks any of the wanted substrings.
func assertContains(t *testing.T, resp string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(resp, w) {
			t.Fatalf("response missing %q:\n%s", w, resp)
		}
	}
}

// mustS3Call runs one request through the gateway and returns the response.
// Error responses are expected in negative cases, so the handler error is not
// treated as a test failure.
func mustS3Call(t *testing.T, store storage.Store, method, target string) string {
	t.Helper()
	resp, _ := runS3RequestCaptureBucket(t, s3Req(method, target, ""), store, "bucket")
	return resp
}

func TestS3Snapshots_FullStack(t *testing.T) {
	store, closeFn := newVersionedS3Stack(t)
	defer closeFn()
	cs := store.(*storage.CASStore)
	if err := cs.Put("photos/a.txt", "h1", 5, "", strings.NewReader("hello")); err != nil {
		t.Fatalf("seed object: %v", err)
	}

	created := mustS3Call(t, store, "PUT", "/bucket?snapshot")
	assertContains(t, created, "HTTP/1.1 200 OK", "<CreateSnapshotResult>")
	id := extractSnapshotID(t, created)

	listed := mustS3Call(t, store, "GET", "/bucket?snapshots")
	assertContains(t, listed, "<ListSnapshotsResult>", id)

	restored := mustS3Call(t, store, "POST", "/bucket?snapshot-restore&snapshot-id="+id)
	assertContains(t, restored, "<RestoreSnapshotResult>", "<Restored>1</Restored>")

	deleted := mustS3Call(t, store, "DELETE", "/bucket?snapshot&snapshot-id="+id)
	assertContains(t, deleted, "204 No Content")
}

func TestS3Snapshots_ValidationAndMissing(t *testing.T) {
	store, _ := newVersionedS3Stack(t)
	for _, tc := range []struct {
		method, target, want string
	}{
		{"POST", "/bucket?snapshot-restore", "Missing snapshot-id"},
		{"DELETE", "/bucket?snapshot", "Missing snapshot-id"},
		{"POST", "/bucket?snapshot-restore&snapshot-id=nope", "NoSuchSnapshot"},
		{"DELETE", "/bucket?snapshot&snapshot-id=nope", "NoSuchSnapshot"},
	} {
		resp := mustS3Call(t, store, tc.method, tc.target)
		assertContains(t, resp, tc.want)
	}
}

// TestS3Snapshots_UnsupportedStore proves a store without the snapshot
// capability answers 501 NotImplemented on every snapshot route.
func TestS3Snapshots_UnsupportedStore(t *testing.T) {
	for _, req := range []struct{ method, target string }{
		{"GET", "/bucket?snapshots"},
		{"PUT", "/bucket?snapshot"},
		{"POST", "/bucket?snapshot-restore&snapshot-id=x"},
		{"DELETE", "/bucket?snapshot&snapshot-id=x"},
	} {
		resp := mustS3Call(t, &mockStore{}, req.method, req.target)
		assertContains(t, resp, "501", "NotImplemented")
	}
}

// TestSnapshotErrorStatusMapping covers the status mapping for the storage
// errors the routes can surface.
func TestSnapshotErrorStatusMapping(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{syscall.EINVAL, 400, "InvalidArgument"},
		{syscall.ENOENT, 404, "NoSuchSnapshot"},
		{errors.New("boom"), 500, "InternalError"},
	} {
		status, code, _ := snapshotErrorStatus(tc.err)
		if status != tc.status || code != tc.code {
			t.Fatalf("mapping %v = %d %s, want %d %s", tc.err, status, code, tc.status, tc.code)
		}
	}
}
