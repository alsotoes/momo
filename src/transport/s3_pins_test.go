package transport

import (
	"errors"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/storage"
)

// pinS3Req builds a raw S3 request with the optional pin headers.
func pinS3Req(method, target, reason, expiry string) string {
	b := method + " " + target + " HTTP/1.1\r\n" +
		"Host: 127.0.0.1:4440\r\n" +
		"Authorization: Bearer a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6q7r8s9t0u1v2w3x4y5z6a1b2c3d4e5f6\r\n"
	if reason != "" {
		b += headerPinReason + ": " + reason + "\r\n"
	}
	if expiry != "" {
		b += headerPinExpiry + ": " + expiry + "\r\n"
	}
	b += "\r\n"
	return b
}

func runPinRequest(t *testing.T, store storage.Store, req string) string {
	t.Helper()
	resp, _ := runS3RequestCaptureBucket(t, req, store, "bucket")
	return resp
}

func seedPinnedObject(t *testing.T, store storage.Store) {
	t.Helper()
	cs := store.(*storage.CASStore)
	if err := cs.Put("legal/doc.txt", "hpin1", 5, "", strings.NewReader("hello")); err != nil {
		t.Fatalf("seed: %v", err)
	}
}

// TestS3Pins_FullStack pins #1577: PUT/GET/DELETE ?pin round-trip a pin with
// reason and expiry, and an unpinned object reports 404 NoSuchPin.
func TestS3Pins_FullStack(t *testing.T) {
	store, closeFn := newVersionedS3Stack(t)
	defer closeFn()
	seedPinnedObject(t, store)

	expiry := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	resp := runPinRequest(t, store, pinS3Req("PUT", "/bucket/legal/doc.txt?pin", "legal hold", expiry))
	assertContains(t, resp, "HTTP/1.1 200 OK", "<PinInfoResult>", "<Reason>legal hold</Reason>")

	resp = runPinRequest(t, store, pinS3Req("GET", "/bucket/legal/doc.txt?pin", "", ""))
	assertContains(t, resp, "<PinInfoResult>", "<Hash>hpin1</Hash>", "<Reason>legal hold</Reason>")

	resp = runPinRequest(t, store, pinS3Req("DELETE", "/bucket/legal/doc.txt?pin", "", ""))
	assertContains(t, resp, "204 No Content")

	resp = runPinRequest(t, store, pinS3Req("GET", "/bucket/legal/doc.txt?pin", "", ""))
	assertContains(t, resp, "404", "NoSuchPin")
}

// TestS3Pins_ValidationAndMissing covers missing objects, bad expiry headers
// and stores without the pin capability.
func TestS3Pins_ValidationAndMissing(t *testing.T) {
	store, _ := newVersionedS3Stack(t)
	seedPinnedObject(t, store)

	resp := runPinRequest(t, store, pinS3Req("PUT", "/bucket/missing.txt?pin", "", ""))
	assertContains(t, resp, "404", "NoSuchKey")

	resp = runPinRequest(t, store, pinS3Req("PUT", "/bucket/legal/doc.txt?pin", "r", "not-a-time"))
	assertContains(t, resp, "400", "InvalidArgument")

	resp = runPinRequest(t, store, pinS3Req("PUT", "/bucket/legal/doc.txt?pin", "r", time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)))
	assertContains(t, resp, "400", "InvalidArgument")

	for _, req := range []string{
		pinS3Req("GET", "/bucket/legal/doc.txt?pin", "", ""),
		pinS3Req("PUT", "/bucket/legal/doc.txt?pin", "", ""),
		pinS3Req("DELETE", "/bucket/legal/doc.txt?pin", "", ""),
	} {
		resp = runPinRequest(t, &mockStore{}, req)
		assertContains(t, resp, "501", "NotImplemented")
	}
}

// TestPinErrorStatusMapping covers the pin error mapping helper.
func TestPinErrorStatusMapping(t *testing.T) {
	if status, code, _ := pinErrorStatus(syscall.EINVAL); status != 400 || code != "InvalidArgument" {
		t.Fatalf("EINVAL mapping = %d %s", status, code)
	}
	if status, code, _ := pinErrorStatus(errors.New("boom")); status != 500 || code != "InternalError" {
		t.Fatalf("other mapping = %d %s", status, code)
	}
}
