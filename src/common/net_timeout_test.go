package common

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestDialSocketWithTimeoutsAppliesIdleDeadline(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = ln.Close() }()

	accepted := make(chan net.Conn, 1)
	go func() {
		c, aerr := ln.Accept()
		if aerr == nil {
			accepted <- c
		}
	}()

	conn, err := DialSocketWithContextAndTimeouts(context.Background(), ln.Addr().String(), time.Second, 100*time.Millisecond)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = conn.Close() }()
	defer func() {
		select {
		case c := <-accepted:
			_ = c.Close()
		case <-time.After(time.Second):
		}
	}()

	start := time.Now()
	buf := make([]byte, 1)
	if _, rerr := conn.Read(buf); rerr == nil {
		t.Fatal("expected the idle timeout to fire on a silent peer")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("idle timeout took %s, want ~100ms", elapsed)
	}
}
