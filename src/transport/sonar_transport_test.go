package transport

import (
	"bytes"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
)

type replayS3Conn struct {
	reader io.Reader
	writer io.Writer
}

func (c *replayS3Conn) Read(p []byte) (int, error) {
	if c.reader == nil {
		return 0, io.EOF
	}
	return c.reader.Read(p)
}
func (c *replayS3Conn) Write(p []byte) (int, error) {
	if c.writer == nil {
		return len(p), nil
	}
	return c.writer.Write(p)
}
func (c *replayS3Conn) Close() error                     { return nil }
func (c *replayS3Conn) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (c *replayS3Conn) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (c *replayS3Conn) SetDeadline(time.Time) error      { return nil }
func (c *replayS3Conn) SetReadDeadline(time.Time) error  { return nil }
func (c *replayS3Conn) SetWriteDeadline(time.Time) error { return nil }

type failingBody struct{}

func (failingBody) Read([]byte) (int, error) { return 0, errors.New("body failed") }
func (failingBody) Close() error             { return nil }

type failingWriterConn struct {
	replayS3Conn
}

func (c *failingWriterConn) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestReceiveMetadataErrorsAndFallbacks(t *testing.T) {
	cases := []struct {
		name string
		req  string
	}{
		{"invalid request", "bad request\r\n"},
		{"root path", "PUT / HTTP/1.1\r\nHost: x\r\nContent-Length: 0\r\n\r\n"},
		{"hash fallback and traversal", "PUT /a HTTP/1.1\r\nHost: x\r\nContent-Sha256: ../bad\r\nContent-Length: 0\r\n\r\n"},
		{"hash fallback", "PUT /a HTTP/1.1\r\nHost: x\r\nContent-Sha256: goodhash\r\nContent-Length: 0\r\n\r\n"},
		{"streaming literal", "PUT /a HTTP/1.1\r\nHost: x\r\nX-Amz-Content-Sha256: STREAMING-AWS4-HMAC-SHA256-PAYLOAD\r\nContent-Length: 0\r\n\r\n"},
	}
	for _, tc := range cases {
		comm := NewS3Communicator(&replayS3Conn{reader: bytes.NewReader([]byte(tc.req))})
		_, _ = comm.ReceiveMetadata()
	}
}

func TestCollectS3HeadersEmptyValueAndPrefixes(t *testing.T) {
	req := httptest.NewRequest(http.MethodPut, "/b/k", nil)
	req.Header["Content-Type"] = []string{"   "}
	req.Header["X-Amz-Meta-Foo"] = []string{"bar"}
	headers := collectS3Headers(req)
	if headers["x-amz-meta-foo"] != "bar" {
		t.Fatalf("missing user meta header: %#v", headers)
	}
	if _, ok := headers[s3HeaderContentType]; ok {
		t.Fatalf("blank content-type should be skipped: %#v", headers)
	}
}

func TestFormatListObjectsV2SkipsNonPrefix(t *testing.T) {
	files := []common.FileMetadata{{Name: "other"}, {Name: "pre-1"}}
	xmlBytes, _, err := FormatListObjectsV2XML("b", "pre", "", 10, "", false, files)
	if err != nil {
		t.Fatalf("FormatListObjectsV2XML: %v", err)
	}
	if bytes.Contains(xmlBytes, []byte("other")) || !bytes.Contains(xmlBytes, []byte("pre-1")) {
		t.Fatalf("prefix filter mismatch: %s", xmlBytes)
	}
}

func TestParseS3RangeEdgeBranches(t *testing.T) {
	if _, ok := parseS3RangeInt(""); ok {
		t.Fatal("empty range int should fail")
	}
	if _, ok := parseS3RangeInt("-1"); ok {
		t.Fatal("negative range int should fail")
	}
	for _, hdr := range []string{"items=0-1", "bytes=0-1,2-3", "bytes=abc-def", "bytes=-", "bytes=-x", "bytes=x-", "bytes=5-3"} {
		_, _, _, _ = parseS3Range(hdr, 10)
	}
}

type errorDeleteStore struct {
	mockStore
}

func (s *errorDeleteStore) Delete(string) error { return errors.New("delete failed") }

func TestBatchDeleteErrorBranches(t *testing.T) {
	comm := NewS3Communicator(&replayS3Conn{})
	comm.SetConfiguredBucket("bucket")

	if _, _, err := comm.handleBatchDelete("wrong", httptest.NewRequest(http.MethodPost, "/wrong?delete", nil)); !errors.Is(err, ErrRequestHandled) {
		t.Fatalf("invalid bucket: got %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/bucket?delete", nil)
	req.Body = failingBody{}
	if _, _, err := comm.handleBatchDelete("bucket", req); !errors.Is(err, ErrRequestHandled) {
		t.Fatalf("body read failure: got %v", err)
	}
	big := httptest.NewRequest(http.MethodPost, "/bucket?delete", strings.NewReader(strings.Repeat("x", int(maxDeleteBodyBytes)+1)))
	if _, _, err := comm.handleBatchDelete("bucket", big); !errors.Is(err, ErrRequestHandled) {
		t.Fatalf("oversized body: got %v", err)
	}
	bad := httptest.NewRequest(http.MethodPost, "/bucket?delete", strings.NewReader("not-xml"))
	if _, _, err := comm.handleBatchDelete("bucket", bad); !errors.Is(err, ErrRequestHandled) {
		t.Fatalf("malformed body: got %v", err)
	}

	comm.SetStore(&errorDeleteStore{})
	if ok, delErr, _ := comm.deleteBatchKey("bucket", "../bad"); ok || delErr == nil {
		t.Fatal("expected invalid-key delete error")
	}
	if ok, delErr, _ := comm.deleteBatchKey("bucket", "k"); ok || delErr == nil {
		t.Fatal("expected store delete error")
	}
	comm.SetLeaseAcquirer(&ctrlLease{err: errors.New("locked")})
	if _, delErr, _ := comm.deleteBatchKey("bucket", "k"); delErr == nil {
		t.Fatal("expected lease error")
	}
	comm.SetLeaseAcquirer(&ctrlLease{})
	comm.SetStore(&mockStore{})
	comm.SetDeletePropagator(ctrlPropagator{err: errors.New("peer down")})
	comm.SetMetricsHook(&ctrlMetrics{latency: true})
	if ok, delErr, _ := comm.deleteBatchKey("bucket", "k"); !ok || delErr != nil {
		t.Fatalf("expected successful delete: ok=%v err=%v", ok, delErr)
	}

	// Successful batch response and metrics.
	body := `<Delete><Object><Key>k</Key></Object></Delete>`
	good := httptest.NewRequest(http.MethodPost, "/bucket?delete", strings.NewReader(body))
	if _, _, err := comm.handleBatchDelete("bucket", good); !errors.Is(err, ErrRequestHandled) {
		t.Fatalf("successful batch: got %v", err)
	}

	failComm := NewS3Communicator(&failingWriterConn{})
	failComm.SetConfiguredBucket("bucket")
	failComm.SetStore(&mockStore{})
	failReq := httptest.NewRequest(http.MethodPost, "/bucket?delete", strings.NewReader(body))
	if _, _, err := failComm.handleBatchDelete("bucket", failReq); err == nil || errors.Is(err, ErrRequestHandled) {
		t.Fatalf("expected write failure, got %v", err)
	}
}

func TestFactoryListenFailureBranches(t *testing.T) {
	for _, protocol := range []string{protocolMomoTCP, protocolS3TCP} {
		cfg := common.Configuration{Global: common.ConfigurationGlobal{Protocol: protocol, TLSInsecure: true}}
		f := NewProtocolFactory(cfg)
		if _, err := f.Listen("127.0.0.1:bad-port"); err == nil {
			t.Errorf("%s invalid address should fail", protocol)
		}
	}
	tcpFactory := NewProtocolFactory(common.Configuration{Global: common.ConfigurationGlobal{Protocol: protocolMomoTCP}})
	tcpFactory.tlsConfig = &tlsConfigStub
	l, err := tcpFactory.Listen("127.0.0.1:0")
	if err != nil {
		t.Fatalf("momo-tcp with TLS: %v", err)
	}
	_ = l.Close()

	s3Factory := NewProtocolFactory(common.Configuration{Global: common.ConfigurationGlobal{Protocol: protocolS3TCP}})
	s3Factory.tlsConfig = &tlsConfigStub
	sl, err := s3Factory.Listen("127.0.0.1:0")
	if err != nil {
		t.Fatalf("s3-tcp with TLS: %v", err)
	}
	_ = sl.Close()

	quicCfg := common.Configuration{
		Global: common.ConfigurationGlobal{Protocol: protocolMomoQUIC},
	}
	qf := NewProtocolFactory(quicCfg)
	if _, err := qf.Listen("127.0.0.1:bad-port"); err == nil {
		t.Fatal("invalid quic address should fail")
	}
}

func TestHandshakeHelperErrorBranches(t *testing.T) {
	if _, err := parseHandshakeRequestedMode('!'); !errors.Is(err, syscall.EBADMSG) {
		t.Fatalf("invalid mode: got %v", err)
	}
	for _, b := range []byte{'0', '9', 'L', 'D', 'G', 'O', 'F'} {
		if _, err := parseHandshakeRequestedMode(b); err != nil {
			t.Fatalf("mode %q failed: %v", b, err)
		}
	}
	if _, _, _, err := readChallengeHandshake(bytes.NewBufferString("x"), []byte("token")); err == nil {
		t.Fatal("short challenge handshake should fail")
	}
	shortTok := bytes.NewBufferString("x")
	if _, _, _, err := readTokenHandshake(shortTok, []byte("token"), &net.TCPAddr{}); err == nil {
		t.Fatal("short token handshake should fail")
	}
	zeroBuf := bytes.NewBuffer(make([]byte, common.AuthTokenLength+common.TimestampLength+1))
	if _, _, _, err := readTokenHandshake(zeroBuf, bytes.Repeat([]byte("a"), common.AuthTokenLength), &net.TCPAddr{}); !errors.Is(err, syscall.EACCES) {
		t.Fatalf("bad token: got %v", err)
	}
	matching := make([]byte, common.AuthTokenLength+common.TimestampLength+1)
	if _, _, _, err := readTokenHandshake(bytes.NewBuffer(matching), make([]byte, common.AuthTokenLength), &net.TCPAddr{}); !errors.Is(err, syscall.EBADMSG) {
		t.Fatalf("bad timestamp: got %v", err)
	}

	tcp := newMomoTCPCommunicator(&replayS3Conn{reader: bytes.NewReader([]byte("x"))}, time.Second, time.Second, time.Second)
	if _, _, err := tcp.HandshakeServer([]byte("token")); err == nil {
		t.Fatal("short TCP handshake should fail")
	}
	quic := &MomoQUICCommunicator{timeoutConn: common.NewIdleTimeoutConn(&replayS3Conn{reader: bytes.NewReader([]byte("x"))}, time.Second)}
	quic.useChallengeResp = true
	if _, _, err := quic.HandshakeServer([]byte("token")); err == nil {
		t.Fatal("short QUIC challenge handshake should fail")
	}
	quic.useChallengeResp = false
	if _, _, err := quic.HandshakeServer([]byte("token")); err == nil {
		t.Fatal("short QUIC token handshake should fail")
	}
}

var tlsConfigStub = tls.Config{}
