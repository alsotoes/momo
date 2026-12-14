package transport

import (
	"bytes"
	"io"
	"net"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
)

func TestNewMomoCommunicatorsDefaultTimeouts(t *testing.T) {
	tcp := NewMomoTCPCommunicator(nil)
	if tcp.controlTimeoutOrDefault() != common.DefaultNativeControlTimeout ||
		tcp.operationTimeoutOrDefault() != common.DefaultNativeOperationTimeout {
		t.Fatalf("tcp defaults = %s,%s", tcp.controlTimeoutOrDefault(), tcp.operationTimeoutOrDefault())
	}
	quic := NewMomoQUICCommunicator(nil, nil)
	if quic.controlTimeoutOrDefault() != common.DefaultNativeControlTimeout ||
		quic.operationTimeoutOrDefault() != common.DefaultNativeOperationTimeout {
		t.Fatalf("quic defaults = %s,%s", quic.controlTimeoutOrDefault(), quic.operationTimeoutOrDefault())
	}
}

func TestNewMomoCommunicatorsZeroTimeoutsUseDefaults(t *testing.T) {
	tcp := newMomoTCPCommunicator(nil, 0, 0, 0)
	if tcp.controlTimeoutOrDefault() != common.DefaultNativeControlTimeout ||
		tcp.operationTimeoutOrDefault() != common.DefaultNativeOperationTimeout {
		t.Fatalf("tcp zero defaults = %s,%s", tcp.controlTimeoutOrDefault(), tcp.operationTimeoutOrDefault())
	}
	quic := newMomoQUICCommunicator(nil, nil, 0, 0, 0)
	if quic.controlTimeoutOrDefault() != common.DefaultNativeControlTimeout ||
		quic.operationTimeoutOrDefault() != common.DefaultNativeOperationTimeout {
		t.Fatalf("quic zero defaults = %s,%s", quic.controlTimeoutOrDefault(), quic.operationTimeoutOrDefault())
	}
	if (&MomoTCPCommunicator{}).controlTimeoutOrDefault() != common.DefaultNativeControlTimeout ||
		(&MomoTCPCommunicator{}).operationTimeoutOrDefault() != common.DefaultNativeOperationTimeout ||
		(&MomoQUICCommunicator{}).controlTimeoutOrDefault() != common.DefaultNativeControlTimeout ||
		(&MomoQUICCommunicator{}).operationTimeoutOrDefault() != common.DefaultNativeOperationTimeout {
		t.Fatal("zero-value communicators must fall back to defaults")
	}
}

func TestNewMomoCommunicatorsOverrides(t *testing.T) {
	tcp := newMomoTCPCommunicator(nil, 2*time.Second, 7*time.Second, 9*time.Second)
	if tcp.controlTimeoutOrDefault() != 2*time.Second || tcp.operationTimeoutOrDefault() != 7*time.Second {
		t.Fatalf("tcp overrides = %s,%s", tcp.controlTimeoutOrDefault(), tcp.operationTimeoutOrDefault())
	}
	quic := newMomoQUICCommunicator(nil, nil, 3*time.Second, 8*time.Second, 11*time.Second)
	if quic.controlTimeoutOrDefault() != 3*time.Second || quic.operationTimeoutOrDefault() != 8*time.Second {
		t.Fatalf("quic overrides = %s,%s", quic.controlTimeoutOrDefault(), quic.operationTimeoutOrDefault())
	}
}

func TestProtocolFactoryInjectsNativeTimeouts(t *testing.T) {
	cfg := common.Configuration{
		Global: common.ConfigurationGlobal{Protocol: "momo-tcp"},
		Server: common.ConfigurationServer{
			NativeControlTimeoutSeconds:   4,
			NativeOperationTimeoutSeconds: 9,
		},
	}
	factory := NewProtocolFactory(cfg)
	server, client := net.Pipe()
	defer func() { _ = server.Close() }()
	defer func() { _ = client.Close() }()
	comm, err := factory.NewCommunicator(server)
	if err != nil {
		t.Fatalf("NewCommunicator: %v", err)
	}
	tcp, ok := comm.(*MomoTCPCommunicator)
	if !ok {
		t.Fatalf("comm type = %T", comm)
	}
	if tcp.controlTimeoutOrDefault() != 4*time.Second || tcp.operationTimeoutOrDefault() != 9*time.Second {
		t.Fatalf("factory timeouts = %s,%s", tcp.controlTimeoutOrDefault(), tcp.operationTimeoutOrDefault())
	}
}

func TestNativeWriteUsesProgressAwareIdle(t *testing.T) {
	client, server := net.Pipe()
	defer func() { _ = client.Close() }()
	defer func() { _ = server.Close() }()
	comm := newMomoTCPCommunicator(client, 5*time.Second, 10*time.Second, 120*time.Millisecond)
	data := bytes.Repeat([]byte("x"), 12)
	readDone := make(chan error, 1)
	go func() {
		buf := make([]byte, 1)
		for range data {
			if _, err := server.Read(buf); err != nil {
				readDone <- err
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		readDone <- nil
	}()

	for i := range data {
		if _, err := comm.Write(data[i : i+1]); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	if err := <-readDone; err != nil {
		t.Fatalf("reader: %v", err)
	}
}

func TestNativeWriteStalledFailsAtIdle(t *testing.T) {
	client, server := net.Pipe()
	defer func() { _ = client.Close() }()
	defer func() { _ = server.Close() }()
	comm := newMomoTCPCommunicator(client, 5*time.Second, 10*time.Second, 80*time.Millisecond)
	start := time.Now()
	_, err := comm.Write([]byte("stalled"))
	if err == nil {
		t.Fatal("expected stalled write to time out")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("stalled write took %v, expected idle timeout", elapsed)
	}
}

var _ io.Writer = (*MomoTCPCommunicator)(nil)
