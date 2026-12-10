package server

import (
	"bytes"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/transport"
)

// fakeModeConn is the minimal transport.Communicator the change-replication
// handlers touch. Unused methods come from the embedded nil interface.
type fakeModeConn struct {
	transport.Communicator
	remote       net.Addr
	in           *bytes.Buffer
	handshakeErr error
	sendModeErr  error
	writeErr     error
	written      bytes.Buffer
}

func (f *fakeModeConn) SetAbsoluteDeadline(interface{}) error { return nil }
func (f *fakeModeConn) Close() error                          { return nil }
func (f *fakeModeConn) RemoteAddr() net.Addr                  { return f.remote }
func (f *fakeModeConn) HandshakeServer([]byte) (int, int64, error) {
	return 0, 0, f.handshakeErr
}
func (f *fakeModeConn) SendReplicationMode(int) error { return f.sendModeErr }
func (f *fakeModeConn) Read(p []byte) (int, error)    { return f.in.Read(p) }
func (f *fakeModeConn) Write(p []byte) (int, error) {
	if f.writeErr != nil {
		return 0, f.writeErr
	}
	return f.written.Write(p)
}

func fakeConn(payload string) *fakeModeConn {
	return &fakeModeConn{
		remote: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 12345},
		in:     bytes.NewBufferString(payload),
	}
}

func resetModeState(t *testing.T) {
	t.Helper()
	replicationStateMutex.Lock()
	replicationState = common.ReplicationData{}
	currentReplicationMode = common.ReplicationNone
	replicationStateMutex.Unlock()
	t.Cleanup(func() {
		replicationStateMutex.Lock()
		replicationState = common.ReplicationData{}
		currentReplicationMode = common.ReplicationNone
		replicationStateMutex.Unlock()
	})
}

func TestAuthenticateModeChangePeer(t *testing.T) {
	cfg := common.Configuration{}
	limiter := common.NewAuthLimiter(0) // disabled

	conn := fakeConn("")
	if addr, ok := authenticateModeChangePeer(conn, cfg, limiter, []byte("token")); !ok || addr == "" {
		t.Fatalf("success path: ok=%v addr=%q", ok, addr)
	}

	bad := fakeConn("")
	bad.handshakeErr = errors.New("bad token")
	if _, ok := authenticateModeChangePeer(bad, cfg, limiter, []byte("token")); ok {
		t.Fatal("handshake failure must reject")
	}

	noEcho := fakeConn("")
	noEcho.sendModeErr = errors.New("write failed")
	if _, ok := authenticateModeChangePeer(noEcho, cfg, limiter, []byte("token")); ok {
		t.Fatal("failed mode echo must reject")
	}

	// Rate-limited source is rejected before the handshake.
	limited := common.NewAuthLimiter(time.Second)
	src := common.SanitizeLog(fakeConn("").remote.String())
	limited.RecordFailure(src)
	if _, ok := authenticateModeChangePeer(fakeConn(""), cfg, limited, []byte("token")); ok {
		t.Fatal("rate-limited source must be rejected")
	}
}

func TestApplyModeChangeFromPeer(t *testing.T) {
	resetModeState(t)
	dir := t.TempDir()
	cfg := common.Configuration{Daemons: []*common.Daemon{{Data: dir}}}

	// Decode failure: no ACK, not ok.
	if _, _, ok := applyModeChangeFromPeer(fakeConn("not-json"), cfg, 0, "peer"); ok {
		t.Fatal("invalid payload must not be accepted")
	}

	// Applied + persisted.
	conn := fakeConn(`{"new":1,"timestamp":100}`)
	newJSON, applied, ok := applyModeChangeFromPeer(conn, cfg, 0, "peer")
	if !ok || !applied || newJSON == nil {
		t.Fatalf("apply: ok=%v applied=%v json=%v", ok, applied, newJSON)
	}
	if mode, found, err := common.NewCoordinationModeStore(dir).LoadMode(); err != nil || !found || mode != 1 {
		t.Fatalf("persisted mode: mode=%d found=%v err=%v", mode, found, err)
	}

	// Stale update is acknowledged but not applied.
	stale := fakeConn(`{"new":2,"timestamp":50}`)
	if _, applied, ok := applyModeChangeFromPeer(stale, cfg, 0, "peer"); !ok || applied {
		t.Fatalf("stale: ok=%v applied=%v", ok, applied)
	}
}

func TestServeModeChangeConnection(t *testing.T) {
	resetModeState(t)
	dir := t.TempDir()
	cfg := common.Configuration{Daemons: []*common.Daemon{{Data: dir}}}
	factory := transport.NewProtocolFactory(cfg)
	limiter := common.NewAuthLimiter(0)

	// Normal path: applied, ACKed, no peers to propagate to.
	ok := fakeConn(`{"new":1,"timestamp":200}`)
	serveModeChangeConnection(factory, ok, cfg, 0, limiter, []byte("token"), newReplicationPool())
	if ok.written.String() != "OK" {
		t.Fatalf("ACK = %q, want OK", ok.written.String())
	}

	// ACK failure is logged, not fatal.
	badACK := fakeConn(`{"new":1,"timestamp":201}`)
	badACK.writeErr = errors.New("broken pipe")
	serveModeChangeConnection(factory, badACK, cfg, 0, limiter, []byte("token"), newReplicationPool())

	// Handshake failure exits before apply.
	badHandshake := fakeConn(`{"new":1,"timestamp":202}`)
	badHandshake.handshakeErr = errors.New("bad token")
	serveModeChangeConnection(factory, badHandshake, cfg, 0, limiter, []byte("token"), newReplicationPool())
	if badHandshake.written.Len() != 0 {
		t.Fatal("handshake failure must not ACK")
	}
}

func TestPropagateModeChangeNoPeersAndDialFailure(t *testing.T) {
	// Single daemon: nothing to propagate, returns immediately.
	one := common.Configuration{Daemons: []*common.Daemon{{}}}
	propagateModeChange(transport.NewProtocolFactory(one), one, []byte(`{}`), 0, newReplicationPool(), "peer")

	// Two daemons with an unreachable peer: the goroutine fails fast and the
	// bounded wait still returns.
	two := common.Configuration{
		Daemons:      []*common.Daemon{{}, {ChangeReplication: "127.0.0.1:1"}},
		Coordination: common.ConfigurationCoordination{PropagationTimeout: 1},
	}
	done := make(chan struct{})
	go func() {
		propagateModeChange(transport.NewProtocolFactory(two), two, []byte(`{}`), 0, newReplicationPool(), "peer")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("propagation did not return within the bound")
	}
}
