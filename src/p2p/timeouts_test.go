package p2p

import (
	"testing"
	"time"
)

func TestTransportTimeoutDefaults(t *testing.T) {
	tr := NewTCPTransport(TCPTransportConfig{})
	if tr.writeTimeout() != DefaultWriteTimeout || tr.readTimeout() != DefaultReadTimeout {
		t.Fatalf("defaults = %v,%v", tr.writeTimeout(), tr.readTimeout())
	}
}

func TestTransportTimeoutOverride(t *testing.T) {
	tr := NewTCPTransport(TCPTransportConfig{WriteTimeout: 2 * time.Second, ReadTimeout: 45 * time.Second})
	if tr.writeTimeout() != 2*time.Second || tr.readTimeout() != 45*time.Second {
		t.Fatalf("override = %v,%v", tr.writeTimeout(), tr.readTimeout())
	}
}
