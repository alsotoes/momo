package transport

import (
	"bytes"
	"errors"
	"io"
	"net/http/httptest"
	"syscall"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/storage"
)

const sonarS3Auth = "a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6q7r8s9t0u1v2w3x4y5z6a1b2c3d4e5f6"

func newDirectS3(w io.Writer, store storage.Store) *S3Communicator {
	c := NewS3Communicator(&replayS3Conn{writer: w})
	if store != nil {
		c.SetStore(store)
	}
	return c
}

type tenantAuthStore struct {
	*mockStore
	authorizeErr error
	quotaErr     error
	tenantToken  string
	tenantID     string
}

func (s *tenantAuthStore) GetTenantIDByAuthToken(token string) (string, error) {
	if token == s.tenantToken {
		return s.tenantID, nil
	}
	return "", syscall.ENOENT
}
func (s *tenantAuthStore) Authorize(string, common.Permission, string) error { return s.authorizeErr }
func (s *tenantAuthStore) AdjustTenantQuota(string, int64, int64) error      { return s.quotaErr }

func runS3HandshakeDirect(t *testing.T, comm *S3Communicator, req string) (int, int64, error) {
	t.Helper()
	comm.reader.Reset(bytes.NewBufferString(req))
	return comm.HandshakeServer([]byte(common.PadString(sonarS3Auth, common.AuthTokenLength)))
}

func TestS3HandshakeAuthAndRouteBranches(t *testing.T) {
	guid := "GET / HTTP/1.1\r\nHost: x\r\n\r\n"
	cases := []string{
		"bad request\r\n",
		"GET / HTTP/1.1\r\nHost: x\r\nAuthorization: AWS4-HMAC-SHA256 broken\r\n\r\n",
		"GET /?X-Amz-Algorithm=AWS4-HMAC-SHA256 HTTP/1.1\r\nHost: x\r\n\r\n",
		"GET / HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer " + string(bytes.Repeat([]byte("z"), 80)) + "\r\n\r\n",
		"GET / HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer invalid\r\n\r\n",
		"GET /?acl HTTP/1.1\r\nHost: x\r\n\r\n",
		"GET /b/k?acl HTTP/1.1\r\nHost: x\r\n\r\n",
		"GET /?versioning HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer " + sonarS3Auth + "\r\n\r\n",
		"GET / HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer " + sonarS3Auth + "x\r\n\r\n",
	}
	for _, req := range cases {
		comm := newDirectS3(io.Discard, &mockStore{})
		_, _, _ = runS3HandshakeDirect(t, comm, req)
	}

	// Peer token and tenant token paths reach the GET list route.
	peerReq := "GET / HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer " + common.DerivePeerTokenString(sonarS3Auth) + "\r\n\r\n"
	comm := newDirectS3(io.Discard, &mockStore{})
	_, _, _ = runS3HandshakeDirect(t, comm, peerReq)
	tenantStore := &tenantAuthStore{mockStore: &mockStore{}, tenantToken: "tenant-token", tenantID: "t1", authorizeErr: syscall.EACCES}
	tenantComm := newDirectS3(io.Discard, tenantStore)
	_, _, _ = runS3HandshakeDirect(t, tenantComm, "GET /b/k HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer tenant-token\r\n\r\n")
	tenantComm.tenantID = "t1"
	tenantComm.store = tenantStore
	_ = tenantComm.authorizeS3Request(httptest.NewRequest("DELETE", "/b/k", nil), "b", "k")

	// Unsupported SigV4 path with existing store and routes.
	noStore := newDirectS3(&bytes.Buffer{}, nil)
	_, _, _ = runS3HandshakeDirect(t, noStore, guid)
}

func TestS3RouteHelperBranches(t *testing.T) {
	comm := newDirectS3(&bytes.Buffer{}, &mockStore{})
	comm.SetConfiguredBucket("bucket")

	if err := comm.requireValidBucket("wrong"); !errors.Is(err, syscall.ENOENT) {
		t.Fatalf("wrong bucket: %v", err)
	}
	if got := s3ResourceName("b", ""); got != "bucket/b" {
		t.Fatalf("resource: %q", got)
	}
	if permissionForS3Method("DELETE") != common.PermDelete || permissionForS3Method("PATCH") != common.PermRead {
		t.Fatal("permission mapping mismatch")
	}

	// POST handlers with missing store or bad bucket.
	req := httptest.NewRequest("POST", "/bucket/k?uploads", nil)
	if _, _, err := comm.handlePostCreateMultipart("wrong", "k"); err == nil {
		t.Fatal("expected invalid bucket")
	}
	noStore := newDirectS3(&bytes.Buffer{}, nil)
	if _, _, err := noStore.handlePostCompleteMultipart(req, "bucket", "k"); err == nil {
		t.Fatal("expected store missing")
	}
	if _, _, err := noStore.handlePostBatchDelete(req, "bucket"); err == nil {
		t.Fatal("expected store missing")
	}
	comm.store = &mockStore{}
	if handled, _, _, _ := comm.handlePutUploadPartCopy(req, req.URL.Query(), "bucket", "k"); handled {
		t.Fatal("copy without header should not handle")
	}
	copyReq := httptest.NewRequest("PUT", "/bucket/k?uploadId=1&partNumber=1", nil)
	copyReq.Header.Set("X-Amz-Copy-Source", "/bucket/src")
	if handled, _, _, err := comm.handlePutUploadPartCopy(copyReq, copyReq.URL.Query(), "bucket", "k"); !handled || err == nil {
		t.Fatalf("copy expected handled error, got handled=%v err=%v", handled, err)
	}
	if handled, _, _, _ := comm.handlePutUploadPart(req, req.URL.Query(), "bucket", ""); handled {
		t.Fatal("empty key should not handle")
	}
	noPart := httptest.NewRequest("PUT", "/bucket/k?uploadId=1", nil)
	if handled, _, _, _ := comm.handlePutUploadPart(noPart, noPart.URL.Query(), "bucket", "k"); handled {
		t.Fatal("missing part number should not handle")
	}
	badPart := httptest.NewRequest("PUT", "/bucket/k?uploadId=1&partNumber=1", nil)
	if handled, _, _, err := comm.handlePutUploadPart(badPart, badPart.URL.Query(), "wrong", "k"); !handled || err == nil {
		t.Fatalf("bad bucket upload part expected error")
	}
	_, _, _, _ = noStore.handlePutCopyObject(copyReq, "bucket", "k")
	_, _, _, _ = noStore.handlePutBucketConfigRoutes(req, req.URL.Query(), "bucket", "")

}

func TestS3GetAndListHelperBranches(t *testing.T) {
	comm := newDirectS3(&bytes.Buffer{}, &mockStore{})
	comm.SetConfiguredBucket("bucket")
	// GET bucket config routes (nil capabilities) and list errors.
	getReq := httptest.NewRequest("GET", "/bucket?notification", nil)
	if _, _, _, err := comm.handleGetBucketConfigRoutes(getReq.URL.Query(), "bucket"); err == nil {
		t.Fatal("notification rejected expected")
	}
	if handled, _, _, _ := comm.handleGetMultipartRoutes(getReq.URL.Query(), "bucket", ""); handled {
		t.Fatal("no uploads query should not handle")
	}
	listReq := httptest.NewRequest("GET", "/bucket?uploads", nil)
	comm.store = &mockStore{listFunc: func() ([]common.FileMetadata, error) { return nil, errors.New("list fail") }}
	if _, _, err := comm.handleS3ListObjects(listReq, listReq.URL.Query(), "bucket"); err == nil {
		t.Fatal("list store error expected")
	}
	comm.store = &mockStore{listFunc: func() ([]common.FileMetadata, error) { return nil, nil }}
	badPrefixReq := httptest.NewRequest("GET", "/bucket?prefix="+string(bytes.Repeat([]byte("p"), 70)), nil)
	if _, _, err := comm.handleS3ListObjects(badPrefixReq, badPrefixReq.URL.Query(), "bucket"); err == nil {
		t.Fatal("invalid list prefix expected")
	}

	// GET root/list write failures and checksum branches.
	failComm := newDirectS3(&failingWriterConn{}, &mockStore{})
	if _, _, err := failComm.handleS3Get(httptest.NewRequest("GET", "/", nil), "", ""); err == nil {
		t.Fatal("root write failure expected")
	}
	locReq := httptest.NewRequest("GET", "/bucket?location", nil)
	if _, _, err := failComm.handleS3Get(locReq, "bucket", ""); err == nil {
		t.Fatal("location write failure expected")
	}
	failComm.SetConfiguredBucket("bucket")
	if _, _, err := failComm.handleS3Get(httptest.NewRequest("GET", "/bucket", nil), "bucket", ""); err == nil {
		t.Fatal("list write failure expected")
	}
	if _, _, err := failComm.handleS3Get(httptest.NewRequest("GET", "/bucket/k", nil), "bucket", "k"); err == nil {
		t.Fatal("get error write failure expected")
	}

	comm.store = &mockStore{getFunc: func(string) (io.ReadCloser, common.FileMetadata, error) {
		return io.NopCloser(bytes.NewReader([]byte("body"))), common.FileMetadata{Hash: "h", Size: 4, ModTime: time.Now().UnixNano()}, nil
	}}
	// checksum path: missing checksum header forces temp computation.
	checksumReq := httptest.NewRequest("GET", "/bucket/k", nil)
	checksumReq.Header.Set("X-Amz-Checksum-Mode", "ENABLED")
	checksumReq.Header.Set("X-Amz-Checksum-Algorithm", checksumAlgoCRC32)
	if _, _, err := comm.handleS3GetObject(checksumReq, "bucket", "k"); err != nil && err != ErrRequestHandled {
		t.Fatalf("checksum get: %v", err)
	}
	// stored checksum present branch.
	comm.store = &mockStore{
		getFunc: func(string) (io.ReadCloser, common.FileMetadata, error) {
			return io.NopCloser(bytes.NewReader([]byte("body"))), common.FileMetadata{Hash: "h", Size: 4}, nil
		},
		s3Meta: map[string]map[string]string{"k": {checksumHeaderFor(checksumAlgoCRC32): "stored"}},
	}
	_, _, _ = comm.handleS3GetObject(checksumReq, "bucket", "k")
	if _, _, err := comm.handleS3Get(httptest.NewRequest("GET", "/bucket/k?uploadId=1", nil), "bucket", "k"); err == nil {
		t.Fatal("list parts error expected")
	}
}

func TestS3BodyAndWriterBranches(t *testing.T) {
	comm := newDirectS3(&failingWriterConn{}, &mockStore{})
	if err := streamGetBody(&failingWriterConn{}, io.NopCloser(bytes.NewReader([]byte("abc"))), false, 0, 3); err == nil {
		t.Fatal("stream write failure expected")
	}
	if err := streamGetBody(&failingWriterConn{}, io.NopCloser(bytes.NewReader(nil)), true, 1, 2); err == nil {
		t.Fatal("range skip failure expected")
	}
	if err := comm.writeGetHeaders(getResponseContext{req: httptest.NewRequest("GET", "/", nil), span: getRangeSpan{start: 0, end: 1, bodyLen: 2, serveRange: true}, meta: common.FileMetadata{Size: 2}, etag: "etag", contentType: "text/plain"}); err == nil {
		t.Fatal("header write failure expected")
	}
	if err := comm.serveGetBody(io.NopCloser(bytes.NewReader([]byte("abc"))), getResponseContext{req: httptest.NewRequest("GET", "/", nil), span: getRangeSpan{start: 0, end: 2, bodyLen: 3, serveRange: true}, meta: common.FileMetadata{Size: 3}, etag: "e"}); err == nil {
		t.Fatal("serveGetBody failure expected")
	}
	if ct := copyTimeoutForSize(1 << 30); ct <= 5*time.Second {
		t.Fatalf("large timeout: %v", ct)
	}
}
