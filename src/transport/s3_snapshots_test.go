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

// mustS3Call runs one request through the gateway and returns the response,
// failing on transport errors other than ErrRequestHandled.
func mustS3Call(t *testing.T, req string, store storage.Store) string {
	t.Helper()
	resp, err := runS3RequestCaptureBucket(t, req, store, "bucket")
	if err != nil && err != ErrRequestHandled {
		t.Fatalf("request %q: resp=%s err=%v", req, resp, err)
	}
	return resp
}

func TestS3Snapshots_FullStack(t *testing.T) {
	store, closeFn := newVersionedS3Stack(t)
	defer closeFn()
	cs := store.(*storage.CASStore)
	if err := cs.Put("photos/a.txt", "h1", 5, "", strings.NewReader("hello")); err != nil {
		t.Fatalf("seed object: %v", err)
	}

	resp := mustS3Call(t, s3Req("PUT", "/bucket?snapshot", ""), store)
	if !strings.Contains(resp, "HTTP/1.1 200 OK") || !strings.Contains(resp, "<CreateSnapshotResult>") {
		t.Fatalf("PUT snapshot response:\n%s", resp)
	}
	id := extractSnapshotID(t, resp)
	if id == "" {
		t.Fatalf("empty snapshot id:\n%s", resp)
	}

	resp = mustS3Call(t, s3Req("GET", "/bucket?snapshots", ""), store)
	if !strings.Contains(resp, "<ListSnapshotsResult>") || !strings.Contains(resp, id) {
		t.Fatalf("GET snapshots response missing %s:\n%s", id, resp)
	}

	resp = mustS3Call(t, s3Req("POST", "/bucket?snapshot-restore&snapshot-id="+id, ""), store)
	if !strings.Contains(resp, "<RestoreSnapshotResult>") || !strings.Contains(resp, "<Restored>1</Restored>") {
		t.Fatalf("restore response:\n%s", resp)
	}

	resp = mustS3Call(t, s3Req("DELETE", "/bucket?snapshot&snapshot-id="+id, ""), store)
	if !strings.Contains(resp, "204 No Content") {
		t.Fatalf("delete response:\n%s", resp)
	}
}

func TestS3Snapshots_ValidationAndMissing(t *testing.T) {
	store, _ := newVersionedS3Stack(t)

	// Missing snapshot-id on restore and delete.
	resp, _ := runS3RequestCaptureBucket(t, s3Req("POST", "/bucket?snapshot-restore", ""), store, "bucket")
	if !strings.Contains(resp, "Missing snapshot-id") {
		t.Fatalf("expected missing-id error on restore:\n%s", resp)
	}
	resp, _ = runS3RequestCaptureBucket(t, s3Req("DELETE", "/bucket?snapshot", ""), store, "bucket")
	if !strings.Contains(resp, "Missing snapshot-id") {
		t.Fatalf("expected missing-id error on delete:\n%s", resp)
	}

	// Unknown snapshot id on restore and delete.
	resp, _ = runS3RequestCaptureBucket(t, s3Req("POST", "/bucket?snapshot-restore&snapshot-id=nope", ""), store, "bucket")
	if !strings.Contains(resp, "NoSuchSnapshot") {
		t.Fatalf("expected NoSuchSnapshot on restore:\n%s", resp)
	}
	resp, _ = runS3RequestCaptureBucket(t, s3Req("DELETE", "/bucket?snapshot&snapshot-id=nope", ""), store, "bucket")
	if !strings.Contains(resp, "NoSuchSnapshot") {
		t.Fatalf("expected NoSuchSnapshot on delete:\n%s", resp)
	}
}

// TestS3Snapshots_UnsupportedStore proves a store without the snapshot
// capability answers 501 NotImplemented on every snapshot route.
func TestS3Snapshots_UnsupportedStore(t *testing.T) {
	var store storage.Store = &mockStore{}
	for _, req := range []string{
		s3Req("GET", "/bucket?snapshots", ""),
		s3Req("PUT", "/bucket?snapshot", ""),
		s3Req("POST", "/bucket?snapshot-restore&snapshot-id=x", ""),
		s3Req("DELETE", "/bucket?snapshot&snapshot-id=x", ""),
	} {
		resp, _ := runS3RequestCaptureBucket(t, req, store, "bucket")
		if !strings.Contains(resp, "501") || !strings.Contains(resp, "NotImplemented") {
			t.Fatalf("expected 501 NotImplemented for %q:\n%s", req, resp)
		}
	}
}

// TestSnapshotErrorStatusMapping covers the status mapping for the storage
// errors the routes can surface.
func TestSnapshotErrorStatusMapping(t *testing.T) {
	if status, code, _ := snapshotErrorStatus(syscall.EINVAL); status != 400 || code != "InvalidArgument" {
		t.Fatalf("EINVAL mapping = %d %s", status, code)
	}
	if status, code, _ := snapshotErrorStatus(syscall.ENOENT); status != 404 || code != "NoSuchSnapshot" {
		t.Fatalf("ENOENT mapping = %d %s", status, code)
	}
	if status, code, _ := snapshotErrorStatus(errors.New("boom")); status != 500 || code != "InternalError" {
		t.Fatalf("other mapping = %d %s", status, code)
	}
}
