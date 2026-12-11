package transport

import (
	"io"
	"net"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
)

func pipeComm(t *testing.T) (*S3Communicator, func()) {
	t.Helper()
	server, client := net.Pipe()
	go func() { _, _ = io.Copy(io.Discard, client) }()
	m := &S3Communicator{conn: server}
	return m, func() { _ = server.Close(); _ = client.Close() }
}

func TestSpoolPartRejectsOversize(t *testing.T) {
	m, done := pipeComm(t)
	defer done()
	m.SetMaxObjectSize(4)

	req := httptest.NewRequest("PUT", "/b/k?partNumber=1", strings.NewReader("0123456789"))
	path := filepath.Join(t.TempDir(), "1.part")
	if _, _, err := m.spoolPart(req, path); err == nil {
		t.Fatal("oversize part must be refused")
	}
}

func TestCompleteMultipartRejectsAssembledOversize(t *testing.T) {
	m, done := pipeComm(t)
	defer done()
	m.SetMaxObjectSize(4)

	id := "test-oversize-" + time.Now().Format("150405.000000000")
	uploads[id] = &multipartUpload{
		bucket: "b", key: "k",
		parts: []multipartPart{{partNumber: 1, size: 3}, {partNumber: 2, size: 3}},
	}
	defer delete(uploads, id)

	req := httptest.NewRequest("POST", "/b/k?uploadId="+id, nil)
	if _, _, err := m.handleCompleteMultipartUpload(req, "b", "k"); err == nil {
		t.Fatal("assembled oversize object must be refused")
	}
}

func TestSetMaxObjectSizeClampsToCeiling(t *testing.T) {
	m := &S3Communicator{}
	m.SetMaxObjectSize(common.MaxObjectSizeCeiling * 2)
	if m.maxObject() != common.MaxObjectSizeCeiling {
		t.Fatalf("max = %d", m.maxObject())
	}
}
