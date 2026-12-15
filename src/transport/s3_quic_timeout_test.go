package transport

import (
	"context"
	"crypto/tls"
	"net"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/quic-go/quic-go"
)

func TestS3CommunicatorHeaderTimeoutDefaultsAndOverride(t *testing.T) {
	conn, peer := net.Pipe()
	defer func() { _ = conn.Close() }()
	defer func() { _ = peer.Close() }()

	if got := NewS3Communicator(conn).headerTimeoutOrDefault(); got != common.DefaultS3ReadHeaderTimeout {
		t.Fatalf("direct default header timeout = %s, want %s", got, common.DefaultS3ReadHeaderTimeout)
	}
	if got := (&S3Communicator{}).headerTimeoutOrDefault(); got != common.DefaultS3ReadHeaderTimeout {
		t.Fatalf("zero-value default header timeout = %s, want %s", got, common.DefaultS3ReadHeaderTimeout)
	}
	if got := newS3Communicator(conn, 250*time.Millisecond).headerTimeoutOrDefault(); got != 250*time.Millisecond {
		t.Fatalf("configured header timeout = %s, want 250ms", got)
	}
}

func TestProtocolFactoryS3HeaderTimeoutInjection(t *testing.T) {
	cfg := common.Configuration{
		Global: common.ConfigurationGlobal{Protocol: "s3-tcp"},
		S3:     common.ConfigurationS3{ReadHeaderTimeoutSeconds: 7},
	}
	factory := NewProtocolFactory(cfg)
	conn, peer := net.Pipe()
	defer func() { _ = conn.Close() }()
	defer func() { _ = peer.Close() }()

	comm, err := factory.NewCommunicator(conn)
	if err != nil {
		t.Fatalf("NewCommunicator: %v", err)
	}
	s3, ok := comm.(*S3Communicator)
	if !ok {
		t.Fatalf("expected *S3Communicator, got %T", comm)
	}
	if got := s3.headerTimeoutOrDefault(); got != 7*time.Second {
		t.Fatalf("factory S3 header timeout = %s, want 7s", got)
	}
}

func TestQUICListenerAcceptTimeoutWiring(t *testing.T) {
	factory := NewProtocolFactory(common.Configuration{
		Global: common.ConfigurationGlobal{Protocol: "momo-quic", TLSInsecure: true},
		Server: common.ConfigurationServer{QUICAcceptTimeoutSeconds: 5},
	})
	l, err := factory.Listen("127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer func() { _ = l.Close() }()
	ql, ok := l.(*QUICListener)
	if !ok {
		t.Fatalf("expected *QUICListener, got %T", l)
	}
	if got := ql.acceptTimeoutOrDefault(); got != 5*time.Second {
		t.Fatalf("configured QUIC accept timeout = %s, want 5s", got)
	}

	defaultListener := &QUICListener{}
	if got := defaultListener.acceptTimeoutOrDefault(); got != common.DefaultQUICAcceptTimeout {
		t.Fatalf("default QUIC accept timeout = %s, want %s", got, common.DefaultQUICAcceptTimeout)
	}
	if got := defaultListener.s3HeaderTimeout(); got != common.DefaultS3ReadHeaderTimeout {
		t.Fatalf("default listener S3 header timeout = %s, want %s", got, common.DefaultS3ReadHeaderTimeout)
	}
	s3Factory := NewProtocolFactory(common.Configuration{
		Global: common.ConfigurationGlobal{Protocol: "s3-quic", TLSInsecure: true},
		S3:     common.ConfigurationS3{ReadHeaderTimeoutSeconds: 9},
	})
	s3Listener := &QUICListener{factory: s3Factory}
	if got := s3Listener.s3HeaderTimeout(); got != 9*time.Second {
		t.Fatalf("factory listener S3 header timeout = %s, want 9s", got)
	}
}

func TestQUICListenerHonorsAcceptTimeout(t *testing.T) {
	factory := NewProtocolFactory(common.Configuration{
		Global: common.ConfigurationGlobal{Protocol: "momo-quic", TLSInsecure: true},
	})
	l, err := factory.Listen("127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer func() { _ = l.Close() }()
	ql := l.(*QUICListener)
	ql.acceptTimeout = 150 * time.Millisecond

	// No client connects: the connection accept wait must honor the configured
	// short timeout instead of waiting the historical 30s.
	start := time.Now()
	if _, err := ql.Accept(); err == nil {
		t.Fatal("expected accept timeout error with no client")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("connection accept waited %v, configured timeout was 150ms", elapsed)
	}

	// Client establishes a QUIC connection but never opens a stream: the stream
	// accept wait must use the same configured timeout (and close the conn).
	dialCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	rawConn, err := quic.DialAddr(dialCtx, ql.Addr().String(), &tls.Config{
		InsecureSkipVerify: true, // test self-signed listener
		NextProtos:         []string{"momo-quic"},
	}, nil)
	if err != nil {
		t.Fatalf("client QUIC dial: %v", err)
	}
	defer func() { _ = rawConn.CloseWithError(0, "test done") }()

	start = time.Now()
	_, err = ql.Accept()
	if err == nil {
		t.Fatal("expected stream accept timeout error")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("stream accept waited %v, configured timeout was 150ms", elapsed)
	}
}

func TestProtocolFactoryS3QUICHeaderTimeoutInjection(t *testing.T) {
	factory := NewProtocolFactory(common.Configuration{
		Global: common.ConfigurationGlobal{Protocol: "s3-quic", TLSInsecure: true},
		S3:     common.ConfigurationS3{ReadHeaderTimeoutSeconds: 4},
	})
	l, err := factory.Listen("127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer func() { _ = l.Close() }()

	accepted := make(chan Communicator, 1)
	acceptErr := make(chan error, 1)
	go func() {
		comm, err := l.Accept()
		if err != nil {
			acceptErr <- err
			return
		}
		accepted <- comm
	}()

	client, err := factory.Dial(l.Addr().String())
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer func() { _ = client.Close() }()
	// A write forces the QUIC handshake and stream data to flow so the
	// server's AcceptStream completes on an otherwise idle connection.
	if _, err := client.Write([]byte("GET / HTTP/1.1\r\nHost: test\r\n\r\n")); err != nil {
		t.Fatalf("client probe write: %v", err)
	}

	select {
	case server := <-accepted:
		defer func() { _ = server.Close() }()
		for name, comm := range map[string]Communicator{"dial": client, "accept": server} {
			s3, ok := comm.(*S3Communicator)
			if !ok {
				t.Fatalf("%s expected *S3Communicator, got %T", name, comm)
			}
			if got := s3.headerTimeoutOrDefault(); got != 4*time.Second {
				t.Fatalf("%s S3 header timeout = %s, want 4s", name, got)
			}
		}
	case err := <-acceptErr:
		t.Fatalf("Accept: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for s3-quic accept")
	}
}
