package server

import (
	"bytes"
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/p2p"
	"github.com/alsotoes/momo/src/storage"
	"github.com/alsotoes/momo/src/transport"
)

// daemonComm is the minimal Communicator the runtime helpers touch. Unused
// methods come from the embedded nil interface.
type daemonComm struct {
	transport.Communicator
	remote    net.Addr
	read      *bytes.Buffer
	peer      bool
	external  bool
	meta      common.FileMetadata
	metaErr   error
	status    int
	statusErr error
	mode      int
	handshake int
	written   bytes.Buffer
}

func (c *daemonComm) SetAbsoluteDeadline(interface{}) error { return nil }
func (c *daemonComm) Close() error                          { return nil }
func (c *daemonComm) RemoteAddr() net.Addr                  { return c.remote }
func (c *daemonComm) IsPeer() bool                          { return c.peer }
func (c *daemonComm) IsExternalClient() bool                { return c.external }
func (c *daemonComm) ReceiveMetadata() (common.FileMetadata, error) {
	return c.meta, c.metaErr
}
func (c *daemonComm) SendMetadataStatus(status int) error {
	c.status = status
	return c.statusErr
}
func (c *daemonComm) SendReplicationMode(mode int) error {
	c.mode = mode
	return nil
}
func (c *daemonComm) HandshakeServer([]byte) (int, int64, error) {
	return c.handshake, 7, nil
}
func (c *daemonComm) Read(p []byte) (int, error)  { return c.read.Read(p) }
func (c *daemonComm) Write(p []byte) (int, error) { return c.written.Write(p) }

func newDaemonComm() *daemonComm {
	return &daemonComm{
		remote: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9999},
		read:   bytes.NewBuffer(nil),
	}
}

func testRuntime(cfg common.Configuration) *daemonRuntime {
	return &daemonRuntime{cfg: cfg, metrics: NewMetricsCollector(), state: NewReplicationState()}
}

func TestNewDaemonRuntimeRejectsBadID(t *testing.T) {
	cfg := common.Configuration{Daemons: []*common.Daemon{{}}}
	if _, err := newDaemonRuntime(context.TODO(), cfg, 3, NewReplicationState()); err == nil {
		t.Fatal("out-of-range server id must fail")
	}
}

func TestResolveModePrimaryAndSecondary(t *testing.T) {
	rt := testRuntime(common.Configuration{})
	rt.state.set(common.ReplicationChain, 0)

	// Primary: uses local state.
	primary := newDaemonComm()
	mode, finalTs, _ := rt.authenticate(primary, "peer", common.NewAuthLimiter(0), []byte("t"))
	if mode != common.ReplicationChain || finalTs == 0 {
		t.Fatalf("primary: mode=%d ts=%d", mode, finalTs)
	}

	// Secondary: trusts the requested mode and timestamp.
	secondary := newDaemonComm()
	secondary.peer = true
	secondary.handshake = common.ReplicationSplay
	mode, finalTs, _ = rt.authenticate(secondary, "peer", common.NewAuthLimiter(0), []byte("t"))
	if mode != common.ReplicationSplay || finalTs != 7 {
		t.Fatalf("secondary: mode=%d ts=%d", mode, finalTs)
	}
}

func TestResolveModeZeroAndExternalDowngrade(t *testing.T) {
	rt := testRuntime(common.Configuration{Global: common.ConfigurationGlobal{
		ClientSideReplicationModes: []int{common.ReplicationSplay},
		ReplicationOrder:           []int{common.ReplicationNone, common.ReplicationChain, common.ReplicationSplay},
	}})

	// Zero mode is bounded to ReplicationNone.
	zero := newDaemonComm()
	zero.peer = true
	if mode, _ := rt.resolveMode(zero, 0, 1); mode != common.ReplicationNone {
		t.Fatalf("zero mode: %d", mode)
	}

	// External client downgrades a client-side mode to a server-side one.
	ext := newDaemonComm()
	ext.external = true
	rt.state.set(common.ReplicationSplay, 0)
	if mode, _ := rt.resolveMode(ext, common.ReplicationSplay, 1); mode != common.ReplicationNone {
		t.Fatalf("external downgrade: %d", mode)
	}
}

func TestReadMetadataValidation(t *testing.T) {
	rt := testRuntime(common.Configuration{})
	rt.store = &storage.CASStore{}

	valid := newDaemonComm()
	valid.meta = common.FileMetadata{Hash: "abc", Name: "dir/file.txt", Size: 10}
	if _, key, path, name, ok := rt.readMetadata(valid, "p"); !ok || key != "dir/file.txt" || path != "dir" || name != "file.txt" {
		t.Fatalf("valid: ok=%v key=%q path=%q name=%q", ok, key, path, name)
	}

	cases := []struct {
		name string
		meta common.FileMetadata
		err  error
	}{
		{"recv err", common.FileMetadata{}, errors.New("boom")},
		{"empty hash", common.FileMetadata{Hash: "", Name: "a"}, nil},
		{"dot hash", common.FileMetadata{Hash: "a.b", Name: "a"}, nil},
		{"empty name", common.FileMetadata{Hash: "abc", Name: ""}, nil},
		{"bad path", common.FileMetadata{Hash: "abc", Name: "../etc"}, nil},
		{"negative size", common.FileMetadata{Hash: "abc", Name: "a", Size: -1}, nil},
		{"too big", common.FileMetadata{Hash: "abc", Name: "a", Size: common.MaxFileSize + 1}, nil},
	}
	for _, tc := range cases {
		c := newDaemonComm()
		c.meta, c.metaErr = tc.meta, tc.err
		if _, _, _, _, ok := rt.readMetadata(c, "p"); ok {
			t.Fatalf("%s: expected rejection", tc.name)
		}
	}

	// Missing store is rejected even with a valid payload.
	rt.store = nil
	noStore := newDaemonComm()
	noStore.meta = common.FileMetadata{Hash: "abc", Name: "a", Size: 1}
	if _, _, _, _, ok := rt.readMetadata(noStore, "p"); ok {
		t.Fatal("nil store must be rejected")
	}
}

func TestAnnounceMetadataStatusDedup(t *testing.T) {
	store := newUnsignedTestStore(t)
	payload := "hello world"
	hash := common.HashBytes([]byte(payload))
	if err := store.Put("obj", hash, int64(len(payload)), "", strings.NewReader(payload)); err != nil {
		t.Fatalf("put: %v", err)
	}
	rt := &daemonRuntime{store: store, metrics: NewMetricsCollector()}
	meta := common.FileMetadata{Hash: hash, Name: "obj"}

	// Same name + hash dedups.
	c := newDaemonComm()
	if dedup, ok := rt.announceMetadataStatus(c, "p", meta, "obj"); !ok || !dedup || c.status != transport.MetadataStatusSkipPayload {
		t.Fatalf("dedup: ok=%v dedup=%v status=%d", ok, dedup, c.status)
	}

	// A new name with an existing hash still needs the payload.
	c2 := newDaemonComm()
	if dedup, ok := rt.announceMetadataStatus(c2, "p", meta, "other"); !ok || dedup || c2.status != transport.MetadataStatusSendPayload {
		t.Fatalf("new name: ok=%v dedup=%v status=%d", ok, dedup, c2.status)
	}

	// Status send failure aborts.
	c3 := newDaemonComm()
	c3.statusErr = errors.New("write failed")
	if _, ok := rt.announceMetadataStatus(c3, "p", meta, "obj"); ok {
		t.Fatal("status send failure must abort")
	}
}

func TestReplicationJobFinalize(t *testing.T) {
	uploadStart := time.Now()

	// Forwarding failure suppresses the ACK.
	rt := testRuntime(common.Configuration{Global: common.ConfigurationGlobal{WriteQuorum: 1}})
	j := &replicationJob{rt: rt, meta: common.FileMetadata{Size: 3}, tracker: &forwardTracker{}, canDedup: true}
	j.tracker.fail()
	if j.finalize(uploadStart) {
		t.Fatal("failed forwarding must withhold ACK")
	}

	// Short write quorum suppresses the ACK.
	rt2 := testRuntime(common.Configuration{Global: common.ConfigurationGlobal{WriteQuorum: 3}})
	j2 := &replicationJob{rt: rt2, meta: common.FileMetadata{Size: 3}, tracker: &forwardTracker{}, canDedup: true}
	if j2.finalize(uploadStart) {
		t.Fatal("short quorum must withhold ACK")
	}

	// Success.
	rt3 := testRuntime(common.Configuration{Global: common.ConfigurationGlobal{WriteQuorum: 1}})
	j3 := &replicationJob{rt: rt3, meta: common.FileMetadata{Size: 3}, tracker: &forwardTracker{}, canDedup: true}
	if !j3.finalize(uploadStart) {
		t.Fatal("success path must ACK")
	}
}

func TestForwardTrackerWait(t *testing.T) {
	// Completed forwarders return without failing.
	done := &forwardTracker{}
	if done.wait(NewMetricsCollector(), "f"); done.failedNow() {
		t.Fatal("completed tracker must not fail")
	}

	// A pending forwarder trips the deadline.
	pending := &forwardTracker{}
	pending.add(1)
	orig := replicationForwardTimeout.Load()
	replicationForwardTimeout.Store(int64(time.Millisecond))
	defer replicationForwardTimeout.Store(orig)
	pending.wait(NewMetricsCollector(), "f")
	if !pending.failedNow() {
		t.Fatal("deadline must mark the tracker failed")
	}
	pending.done() // release the tracker's wait goroutine
}

func TestReplicationJobStoreChainSplay(t *testing.T) {
	store := newUnsignedTestStore(t)
	payload := "payload"
	hash := common.HashBytes([]byte(payload))
	if err := store.Put("obj", hash, int64(len(payload)), "", strings.NewReader(payload)); err != nil {
		t.Fatalf("put: %v", err)
	}
	rt := &daemonRuntime{store: store, metrics: NewMetricsCollector(), cfg: common.Configuration{}}
	job := &replicationJob{
		rt: rt, comm: newDaemonComm(), storageKey: "obj",
		meta:     common.FileMetadata{Hash: hash, Size: int64(len(payload)), Name: "obj"},
		canDedup: true, tracker: &forwardTracker{},
	}

	if !job.storeLocally() {
		t.Fatal("dedup storeLocally failed")
	}

	// Chain as the last placement member: store locally, no forward.
	job.tracker = &forwardTracker{}
	if !job.chain([]*common.Node{{ID: rt.serverId}}) {
		t.Fatal("chain tail failed")
	}

	// Splay secondary (not primary, not external): store locally only.
	job.tracker = &forwardTracker{}
	if !job.splay([]*common.Node{{ID: rt.serverId + 1}}) {
		t.Fatal("splay secondary failed")
	}
}

func TestRuntimeHelpers(t *testing.T) {
	rt := testRuntime(common.Configuration{})
	if rt.reloadFn(context.TODO()) != nil {
		t.Fatal("nil rotation manager must yield nil reloadFn")
	}

	// Rebalance and tenancy no-op for a non-CAS store.
	rt.startRebalance(context.TODO(), nil)
	if err := rt.seedTenancy(nil); err != nil {
		t.Fatalf("seedTenancy nil: %v", err)
	}

	// Close is safe with nothing opened.
	rt.Close()

	// Capability injection reaches a communicator that supports it.
	_ = p2p.NewLeaseManager(0, nil)
	_ = p2p.NewScatterGather(0, nil, nil)
}

type fakeOPRF struct{}

func (fakeOPRF) EvaluateOPRF([]byte, time.Duration) ([]transport.OPRFEvalResult, error) {
	return nil, nil
}

// setterComm records capability injection and implements every optional setter.
type setterComm struct {
	*daemonComm
	storeSet, bucketSet, retrySet, credsSet, hookSet bool
	listerSet, deleterSet, leaseSet, oprfSet         bool
}

func (c *setterComm) SetStore(storage.Store)                         { c.storeSet = true }
func (c *setterComm) SetConfiguredBucket(string)                     { c.bucketSet = true }
func (c *setterComm) SetNotificationRetryMax(int)                    { c.retrySet = true }
func (c *setterComm) SetSigV4GatewayCredentials(string, string)      { c.credsSet = true }
func (c *setterComm) SetMetricsHook(transport.MetricsHook)           { c.hookSet = true }
func (c *setterComm) SetGlobalLister(transport.GlobalLister)         { c.listerSet = true }
func (c *setterComm) SetDeletePropagator(transport.DeletePropagator) { c.deleterSet = true }
func (c *setterComm) SetLeaseAcquirer(transport.LeaseAcquirer)       { c.leaseSet = true }
func (c *setterComm) SetOPRFService(transport.OPRFService)           { c.oprfSet = true }

func TestConfigureCommunicatorInjection(t *testing.T) {
	rt := testRuntime(common.Configuration{})
	rt.store = &storage.CASStore{}
	rt.scatterGather = p2p.NewScatterGather(0, nil, nil)
	rt.leaseManager = p2p.NewLeaseManager(0, nil)
	rt.oprfService = fakeOPRF{}

	comm := &setterComm{daemonComm: newDaemonComm()}
	rt.configureCommunicator(comm)
	rt.configureCluster(comm)

	if !comm.storeSet || !comm.bucketSet || !comm.retrySet || !comm.credsSet || !comm.hookSet {
		t.Fatalf("base injection incomplete: %+v", comm)
	}
	if !comm.listerSet || !comm.deleterSet || !comm.leaseSet || !comm.oprfSet {
		t.Fatalf("cluster injection incomplete: %+v", comm)
	}
}

func TestRecoverConnection(t *testing.T) {
	rt := testRuntime(common.Configuration{})
	comm := newDaemonComm()
	func() {
		defer rt.recoverConnection(comm)
		panic("boom")
	}()
}

func TestForwardTrackerDoneN(t *testing.T) {
	tr := &forwardTracker{}
	tr.add(2)
	tr.doneN(2)
	tr.wait(NewMetricsCollector(), "f")
	if tr.failedNow() {
		t.Fatal("doneN completion must not fail")
	}
}
