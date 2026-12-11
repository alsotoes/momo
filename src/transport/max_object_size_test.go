package transport

import (
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"testing"

	"github.com/alsotoes/momo/src/common"
)

func TestMaxObjectHelpersDefaultAndOverride(t *testing.T) {
	m := &S3Communicator{}
	if m.maxObject() != common.DefaultMaxObjectSize || m.maxSinglePut() != common.DefaultMaxObjectSize || m.maxPart() != common.DefaultMaxObjectSize {
		t.Fatalf("defaults: %d %d %d", m.maxObject(), m.maxSinglePut(), m.maxPart())
	}

	m.SetMaxObjectSize(20 * common.GiB)
	if m.maxObject() != 20*common.GiB || m.maxSinglePut() != common.MaxSinglePutSize || m.maxPart() != common.MaxPartSize {
		t.Fatalf("override: %d %d %d", m.maxObject(), m.maxSinglePut(), m.maxPart())
	}
}

func TestDeclaredDecodedLengthBound(t *testing.T) {
	server, client := net.Pipe()
	defer func() { _ = client.Close() }()
	go func() { _, _ = io.Copy(io.Discard, client) }()
	m := &S3Communicator{conn: server}
	defer func() { _ = server.Close() }()
	req := httptest.NewRequest("PUT", "/b/k", nil)

	req.Header.Set(s3StreamingDecodedContentLength, fmt.Sprintf("%d", common.MaxSinglePutSize+1))
	if _, err := m.declaredDecodedLength(req, m.maxSinglePut()); err == nil {
		t.Fatal("length above single-PUT ceiling must be refused")
	}

	m.SetMaxObjectSize(20 * common.GiB)
	req.Header.Set(s3StreamingDecodedContentLength, fmt.Sprintf("%d", 2*common.GiB))
	got, err := m.declaredDecodedLength(req, m.maxSinglePut())
	if err != nil || got != 2*common.GiB {
		t.Fatalf("accepted = %d err=%v", got, err)
	}
}
