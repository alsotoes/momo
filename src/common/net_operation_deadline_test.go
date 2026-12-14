package common

import (
	"errors"
	"net"
	"syscall"
	"testing"
	"time"
)

func TestIdleTimeoutConnOperationDeadlinePrecedence(t *testing.T) {
	client, server := net.Pipe()
	defer func() { _ = client.Close() }()
	defer func() { _ = server.Close() }()
	conn := NewIdleTimeoutConn(client, 5*time.Second)

	if err := conn.SetReadDeadline(time.Now().Add(60 * time.Millisecond)); err != nil {
		t.Fatalf("SetReadDeadline: %v", err)
	}
	start := time.Now()
	_, err := conn.Read(make([]byte, 1))
	if err == nil {
		t.Fatal("expected read timeout")
	}
	if !errors.Is(err, syscall.ETIMEDOUT) {
		t.Fatalf("err = %v, want ETIMEDOUT", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("read took %v, expected control deadline under 1s", elapsed)
	}
}

func TestIdleTimeoutConnOperationDeadlineClearedReturnsToIdle(t *testing.T) {
	rec := &deadlineConn{}
	conn := NewIdleTimeoutConn(rec, 5*time.Second)
	if err := conn.SetWriteDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatalf("set operation deadline: %v", err)
	}
	op := rec.lastWrite
	if op.IsZero() || time.Until(op) > time.Second {
		t.Fatalf("operation write deadline = %v, want ~50ms", op)
	}
	if err := conn.SetWriteDeadline(time.Time{}); err != nil {
		t.Fatalf("clear operation deadline: %v", err)
	}
	if time.Until(rec.lastWrite) < 2*time.Second {
		t.Fatalf("cleared write deadline = %v, want rolling idle bound", rec.lastWrite)
	}
}

func TestIdleTimeoutConnAbsoluteDeadlineBeatsOperation(t *testing.T) {
	rec := &deadlineConn{}
	conn := NewIdleTimeoutConn(rec, 5*time.Second)
	if err := conn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("set operation deadline: %v", err)
	}
	absolute := time.Now().Add(80 * time.Millisecond)
	conn.SetAbsoluteDeadline(absolute)
	if rec.lastWrite.After(absolute.Add(50*time.Millisecond)) || rec.lastWrite.IsZero() {
		t.Fatalf("absolute deadline did not cap write deadline: %v vs %v", rec.lastWrite, absolute)
	}
}

type deadlineConn struct {
	net.Conn
	lastWrite time.Time
}

func (d *deadlineConn) SetDeadline(t time.Time) error {
	d.lastWrite = t
	return nil
}

func (d *deadlineConn) SetWriteDeadline(t time.Time) error {
	d.lastWrite = t
	return nil
}

func (d *deadlineConn) SetReadDeadline(t time.Time) error { return nil }

func (d *deadlineConn) Close() error { return nil }

func TestIdleTimeoutConnOperationDeadlineNilConn(t *testing.T) {
	conn := NewIdleTimeoutConn(nil, time.Second)
	if err := conn.SetReadDeadline(time.Now()); !errors.Is(err, syscall.EIO) {
		t.Fatalf("read deadline err = %v, want EIO", err)
	}
	if err := conn.SetWriteDeadline(time.Now()); !errors.Is(err, syscall.EIO) {
		t.Fatalf("write deadline err = %v, want EIO", err)
	}
}

func BenchmarkIdleTimeoutConnWrite(b *testing.B) {
	conn := NewIdleTimeoutConn(&mockConn{}, 30*time.Second)
	buf := []byte("benchmark")
	if err := conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := conn.Write(buf); err != nil {
			b.Fatal(err)
		}
	}
}
