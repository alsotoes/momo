package server

import (
	"bytes"
	"errors"
	"fmt"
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

func newTestModeChangeHandler(cfg common.Configuration, serverId int) *modeChangeHandler {
	return &modeChangeHandler{
		factory:           transport.NewProtocolFactory(cfg),
		cfg:               cfg,
		serverId:          serverId,
		state:             NewReplicationState(),
		authLimiter:       common.NewAuthLimiter(0),
		expectedAuthToken: []byte("token"),
		pool:              newReplicationPool(),
	}
}

func TestAuthenticateModeChangePeer(t *testing.T) {
	h := newTestModeChangeHandler(common.Configuration{}, 0)

	if addr, ok := h.authenticate(fakeConn("")); !ok || addr == "" {
		t.Fatalf("success path: ok=%v addr=%q", ok, addr)
	}

	bad := fakeConn("")
	bad.handshakeErr = errors.New("bad token")
	if _, ok := h.authenticate(bad); ok {
		t.Fatal("handshake failure must reject")
	}

	noEcho := fakeConn("")
	noEcho.sendModeErr = errors.New("write failed")
	if _, ok := h.authenticate(noEcho); ok {
		t.Fatal("failed mode echo must reject")
	}

	// Rate-limited source is rejected before the handshake.
	h.authLimiter = common.NewAuthLimiter(time.Second)
	src := common.SanitizeLog(fakeConn("").remote.String())
	h.authLimiter.RecordFailure(src)
	if _, ok := h.authenticate(fakeConn("")); ok {
		t.Fatal("rate-limited source must be rejected")
	}
}

func TestApplyModeChangeFromPeer(t *testing.T) {
	dir := t.TempDir()
	cfg := common.Configuration{Daemons: []*common.Daemon{{Data: dir}}}
	h := newTestModeChangeHandler(cfg, 0)

	// Decode failure: no ACK, not ok.
	if _, _, ok := h.apply(fakeConn("not-json"), "peer"); ok {
		t.Fatal("invalid payload must not be accepted")
	}

	// Applied + persisted.
	newJSON, applied, ok := h.apply(fakeConn(`{"new":1,"timestamp":100}`), "peer")
	if !ok || !applied || newJSON == nil {
		t.Fatalf("apply: ok=%v applied=%v json=%v", ok, applied, newJSON)
	}
	if h.state.current() != 1 {
		t.Fatalf("state mode: %d", h.state.current())
	}
	if mode, found, err := common.NewCoordinationModeStore(dir).LoadMode(); err != nil || !found || mode != 1 {
		t.Fatalf("persisted mode: mode=%d found=%v err=%v", mode, found, err)
	}

	// Stale update is acknowledged but not applied.
	if _, applied, ok := h.apply(fakeConn(`{"new":2,"timestamp":50}`), "peer"); !ok || applied {
		t.Fatalf("stale: ok=%v applied=%v", ok, applied)
	}
}

func TestApplyModeChangeRefusalRecordsRemoteSource(t *testing.T) {
	cfg := common.Configuration{Daemons: []*common.Daemon{{Data: t.TempDir()}}}
	h := newTestModeChangeHandler(cfg, 0)
	future := time.Now().Add(maxReplicationClockSkew + time.Minute).UnixNano()
	payload := fmt.Sprintf(`{"new":1,"timestamp":%d}`, future)
	_, applied, ok := h.apply(fakeConn(payload), "10.1.2.3:4567")
	if !ok || applied {
		t.Fatalf("beyond-skew apply: ok=%v applied=%v", ok, applied)
	}
	tel := h.state.telemetry()
	if tel.RefusalCount != 1 || tel.LastRefusalSource != "10.1.2.3:4567" {
		t.Fatalf("refusal telemetry = %+v", tel)
	}
}

func TestServeModeChangeConnection(t *testing.T) {
	dir := t.TempDir()
	cfg := common.Configuration{Daemons: []*common.Daemon{{Data: dir}}}

	// Normal path: applied, ACKed, no peers to propagate to.
	h := newTestModeChangeHandler(cfg, 0)
	okConn := fakeConn(`{"new":1,"timestamp":200}`)
	h.serve(okConn)
	if okConn.written.String() != "OK" {
		t.Fatalf("ACK = %q, want OK", okConn.written.String())
	}
	if h.state.current() != 1 {
		t.Fatalf("mode after serve: %d", h.state.current())
	}

	// ACK failure is logged, not fatal.
	badACK := fakeConn(`{"new":1,"timestamp":201}`)
	badACK.writeErr = errors.New("broken pipe")
	h.serve(badACK)

	// Handshake failure exits before apply.
	badHandshake := fakeConn(`{"new":1,"timestamp":202}`)
	badHandshake.handshakeErr = errors.New("bad token")
	h.serve(badHandshake)
	if badHandshake.written.Len() != 0 {
		t.Fatal("handshake failure must not ACK")
	}
}

func TestPropagateModeChangeNoPeersAndDialFailure(t *testing.T) {
	// Single daemon: nothing to propagate, returns immediately.
	one := common.Configuration{Daemons: []*common.Daemon{{}}}
	h := newTestModeChangeHandler(one, 0)
	h.propagate([]byte(`{}`), "peer")

	// Two daemons with an unreachable peer: the goroutine fails fast and the
	// bounded wait still returns.
	two := common.Configuration{
		Daemons:      []*common.Daemon{{}, {ChangeReplication: "127.0.0.1:1"}},
		Coordination: common.ConfigurationCoordination{PropagationTimeout: 1},
	}
	h2 := newTestModeChangeHandler(two, 0)
	done := make(chan struct{})
	go func() {
		h2.propagate([]byte(`{}`), "peer")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("propagation did not return within the bound")
	}
}
