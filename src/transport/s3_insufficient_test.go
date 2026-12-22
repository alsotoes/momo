package transport

import (
	"bytes"
	"io"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"
)

type captureS3Conn struct {
	bytes.Buffer
}

func (c *captureS3Conn) Read([]byte) (int, error)         { return 0, io.EOF }
func (c *captureS3Conn) Write(p []byte) (int, error)      { return c.Buffer.Write(p) }
func (c *captureS3Conn) Close() error                     { return nil }
func (c *captureS3Conn) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (c *captureS3Conn) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (c *captureS3Conn) SetDeadline(time.Time) error      { return nil }
func (c *captureS3Conn) SetReadDeadline(time.Time) error  { return nil }
func (c *captureS3Conn) SetWriteDeadline(time.Time) error { return nil }

func TestS3OnStorageErrorInsufficientStorage(t *testing.T) {
	conn := &captureS3Conn{}
	comm := NewS3Communicator(conn)
	comm.meta.Name = "full.bin"
	if err := comm.OnStorageError(syscall.ENOSPC); err == nil {
		t.Fatal("expected returned ENOSPC error")
	}
	resp := conn.String()
	if !strings.Contains(resp, "InsufficientStorage") ||
		!strings.Contains(resp, "insufficient storage space") {
		t.Fatalf("unexpected response: %q", resp)
	}
}
