package transport

import (
	"errors"
	"io"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/storage"
)

type ctrlConn struct {
	read        []byte
	readErr     error
	writes      int
	failWriteAt int
	audit       []string
}

func (c *ctrlConn) Read(p []byte) (int, error) {
	if c.readErr != nil {
		return 0, c.readErr
	}
	if len(c.read) == 0 {
		return 0, io.EOF
	}
	n := copy(p, c.read)
	c.read = c.read[n:]
	return n, nil
}

func (c *ctrlConn) Write(p []byte) (int, error) {
	c.writes++
	if c.failWriteAt > 0 && c.writes == c.failWriteAt {
		return 0, errors.New("write failed")
	}
	return len(p), nil
}

func (c *ctrlConn) writeAuditLog(operation, resource, outcome string) {
	c.audit = append(c.audit, operation+":"+resource+":"+outcome)
}
func (c *ctrlConn) setControlWriteDeadline()  {}
func (c *ctrlConn) setControlReadDeadline()   {}
func (c *ctrlConn) setOperationReadDeadline() {}
func (c *ctrlConn) clearWriteDeadline()       {}
func (c *ctrlConn) controlTimeoutOrDefault() time.Duration {
	return common.DefaultNativeControlTimeout
}
func (c *ctrlConn) operationTimeoutOrDefault() time.Duration {
	return common.DefaultNativeOperationTimeout
}

type ctrlStore struct {
	storage.Store
	list      []common.FileMetadata
	listErr   error
	hash      string
	hashErr   error
	deleteErr error
	getRC     io.ReadCloser
	getMeta   common.FileMetadata
	getErr    error
}

func (s *ctrlStore) List() ([]common.FileMetadata, error) { return s.list, s.listErr }
func (s *ctrlStore) Get(name string) (io.ReadCloser, common.FileMetadata, error) {
	return s.getRC, s.getMeta, s.getErr
}
func (s *ctrlStore) GetHashForName(name string) (string, error) { return s.hash, s.hashErr }
func (s *ctrlStore) Delete(name string) error                   { return s.deleteErr }

type ctrlLister struct {
	files []common.FileMetadata
	err   error
}

func (l ctrlLister) GlobalList(time.Duration) ([]common.FileMetadata, error) {
	return l.files, l.err
}

type ctrlLease struct {
	err      error
	released bool
}

func (l *ctrlLease) AcquireLease(string, time.Duration) error { return l.err }
func (l *ctrlLease) ReleaseLease(string) error                { l.released = true; return nil }

type ctrlPropagator struct{ err error }

func (p ctrlPropagator) PropagateDelete(string, time.Duration) error { return p.err }

type ctrlMetrics struct {
	latency bool
}

func (m *ctrlMetrics) IncDownloads()                              {}
func (m *ctrlMetrics) IncDeletes()                                {}
func (m *ctrlMetrics) AddBytesDownloaded(uint64)                  {}
func (m *ctrlMetrics) IncReplication()                            {}
func (m *ctrlMetrics) IncErrors()                                 {}
func (m *ctrlMetrics) LatencyEnabled() bool                       { return m.latency }
func (m *ctrlMetrics) RecordRequestLatency(string, time.Duration) {}

type ctrlOPRF struct {
	results []OPRFEvalResult
	err     error
}

func (o ctrlOPRF) EvaluateOPRF([]byte, time.Duration) ([]OPRFEvalResult, error) {
	return o.results, o.err
}

func ctrlTarget(name, hash string) []byte {
	return []byte(common.PadString(name, 64) + common.PadString(hash, 64))
}

func TestServeNativeControlUnsupportedMode(t *testing.T) {
	if err := serveNativeControl(&ctrlConn{}, &nativeControlDeps{}, 99); err == nil {
		t.Fatal("expected unsupported mode error")
	}
}

func TestServeNativeListBranches(t *testing.T) {
	if err := serveNativeList(&ctrlConn{failWriteAt: 1}, &nativeControlDeps{}); err == nil {
		t.Fatal("expected non-peer write error")
	}
	if err := serveNativeList(&ctrlConn{}, &nativeControlDeps{isPeer: true}); err == nil {
		t.Fatal("expected nil store error")
	}
	if err := serveNativeList(&ctrlConn{}, &nativeControlDeps{isPeer: true, store: &ctrlStore{}, globalLister: ctrlLister{err: errors.New("list")}}); err == nil {
		t.Fatal("expected global list error")
	}
	if err := serveNativeList(&ctrlConn{}, &nativeControlDeps{isPeer: true, store: &ctrlStore{listErr: errors.New("list")}}); err == nil {
		t.Fatal("expected store list error")
	}
	if err := serveNativeList(&ctrlConn{failWriteAt: 1}, &nativeControlDeps{isPeer: true, store: &ctrlStore{list: []common.FileMetadata{{Name: "a", Hash: "h", Size: 1}}}}); err == nil {
		t.Fatal("expected count write error")
	}
	files := []common.FileMetadata{
		{Name: "a", Hash: "h", Size: 1},
		{Name: strings.Repeat("n", 65), Hash: "h", Size: 1},
		{Name: "b", Hash: strings.Repeat("x", 65), Size: 1},
		{Name: "c", RemotePath: "dir", Hash: "h", Size: 2},
	}
	if err := writeNativeListEntries(&ctrlConn{failWriteAt: 2}, files); err == nil {
		t.Fatal("expected entry write error")
	}
	deps := &nativeControlDeps{isPeer: true, store: &ctrlStore{list: files}}
	if err := serveNativeList(&ctrlConn{}, deps); !errors.Is(err, ErrRequestHandled) {
		t.Fatalf("list success err = %v", err)
	}
}

func TestServeNativeDeleteBranches(t *testing.T) {
	if err := serveNativeDelete(&ctrlConn{}, &nativeControlDeps{}); err == nil {
		t.Fatal("expected nil store error")
	}
	if err := serveNativeDelete(&ctrlConn{readErr: errors.New("read")}, &nativeControlDeps{store: &ctrlStore{}}); err == nil {
		t.Fatal("expected read error")
	}
	trav := &ctrlConn{read: ctrlTarget("../evil", "h")}
	if err := serveNativeDelete(trav, &nativeControlDeps{store: &ctrlStore{}}); err == nil {
		t.Fatal("expected traversal error")
	}
	mismatch := &ctrlConn{read: ctrlTarget("a", "bad")}
	if err := serveNativeDelete(mismatch, &nativeControlDeps{store: &ctrlStore{hash: "good"}}); !errors.Is(err, ErrRequestHandled) {
		t.Fatalf("mismatch err = %v", err)
	}
	hashErr := &ctrlConn{read: ctrlTarget("a", "h")}
	if err := serveNativeDelete(hashErr, &nativeControlDeps{store: &ctrlStore{hashErr: errors.New("hash")}}); !errors.Is(err, ErrRequestHandled) {
		t.Fatalf("hash error = %v", err)
	}
	leaseErr := &ctrlConn{read: ctrlTarget("a", "h")}
	if err := serveNativeDelete(leaseErr, &nativeControlDeps{store: &ctrlStore{hash: "h"}, leaseAcquirer: &ctrlLease{err: errors.New("lease")}}); err == nil {
		t.Fatal("expected lease error")
	}
	deleteErr := &ctrlConn{read: ctrlTarget("a", "h")}
	if err := serveNativeDelete(deleteErr, &nativeControlDeps{store: &ctrlStore{hash: "h", deleteErr: errors.New("delete")}}); err == nil {
		t.Fatal("expected delete error")
	}
	lease := &ctrlLease{}
	okConn := &ctrlConn{read: ctrlTarget("a", "h")}
	metrics := &ctrlMetrics{latency: true}
	err := serveNativeDelete(okConn, &nativeControlDeps{
		store:            &ctrlStore{hash: "h"},
		leaseAcquirer:    lease,
		deletePropagator: ctrlPropagator{err: errors.New("propagate")},
		metricsHook:      metrics,
	})
	if !errors.Is(err, ErrRequestHandled) || !lease.released || len(okConn.audit) != 1 {
		t.Fatalf("delete success err=%v released=%v audit=%v", err, lease.released, okConn.audit)
	}
	if err := deleteNativeBlob(&ctrlConn{failWriteAt: 1}, &nativeControlDeps{store: &ctrlStore{deleteErr: errors.New("delete")}}, "a"); err == nil {
		t.Fatal("expected status write error")
	}
}

func TestServeNativeGetBranches(t *testing.T) {
	if err := serveNativeGet(&ctrlConn{}, &nativeControlDeps{}); err == nil {
		t.Fatal("expected nil store error")
	}
	if err := serveNativeGet(&ctrlConn{readErr: errors.New("read")}, &nativeControlDeps{store: &ctrlStore{}}); err == nil {
		t.Fatal("expected read error")
	}
	if err := serveNativeGet(&ctrlConn{read: ctrlTarget("../evil", "h")}, &nativeControlDeps{store: &ctrlStore{}}); err == nil {
		t.Fatal("expected traversal error")
	}
	if err := serveNativeGet(&ctrlConn{read: ctrlTarget("a", "bad")}, &nativeControlDeps{store: &ctrlStore{hash: "h"}}); !errors.Is(err, ErrRequestHandled) {
		t.Fatalf("mismatch err = %v", err)
	}
	enoent := &ctrlConn{read: ctrlTarget("a", "h")}
	if err := serveNativeGet(enoent, &nativeControlDeps{store: &ctrlStore{hash: "h", getErr: syscall.ENOENT}}); !errors.Is(err, ErrRequestHandled) {
		t.Fatalf("enoent err = %v", err)
	}
	readErr := &ctrlConn{read: ctrlTarget("a", "h")}
	if err := serveNativeGet(readErr, &nativeControlDeps{store: &ctrlStore{hash: "h", getErr: errors.New("get")}}); err == nil {
		t.Fatal("expected get error")
	}
	rc := io.NopCloser(strings.NewReader("payload"))
	ok := &ctrlConn{read: ctrlTarget("a", "h")}
	err := serveNativeGet(ok, &nativeControlDeps{store: &ctrlStore{hash: "h", getRC: rc, getMeta: common.FileMetadata{Size: 7}}, metricsHook: &ctrlMetrics{latency: true}})
	if !errors.Is(err, ErrRequestHandled) {
		t.Fatalf("get success err = %v", err)
	}
	copyFail := &ctrlConn{read: ctrlTarget("a", "h"), failWriteAt: 2}
	err = serveNativeGet(copyFail, &nativeControlDeps{store: &ctrlStore{hash: "h", getRC: io.NopCloser(strings.NewReader("payload")), getMeta: common.FileMetadata{Size: 7}}})
	if err == nil {
		t.Fatal("expected copy error")
	}
}

func TestServeNativeOPRFBranches(t *testing.T) {
	if err := serveNativeOPRF(&ctrlConn{}, &nativeControlDeps{}); err == nil {
		t.Fatal("expected nil service error")
	}
	if err := serveNativeOPRF(&ctrlConn{readErr: errors.New("read")}, &nativeControlDeps{oprfService: ctrlOPRF{}}); err == nil {
		t.Fatal("expected read error")
	}
	if err := serveNativeOPRF(&ctrlConn{}, &nativeControlDeps{oprfService: ctrlOPRF{err: errors.New("eval")}}); err == nil {
		t.Fatal("expected eval error")
	}
	if err := serveNativeOPRF(&ctrlConn{read: make([]byte, 32)}, &nativeControlDeps{oprfService: ctrlOPRF{results: []OPRFEvalResult{{ShareIndex: 1, Eval: []byte("x")}}}}); !errors.Is(err, ErrRequestHandled) {
		t.Fatalf("oprf success err = %v", err)
	}
	if err := writeNativeOPRFResults(&ctrlConn{failWriteAt: 1}, nil); err == nil {
		t.Fatal("expected count write error")
	}
	if err := writeNativeOPRFResults(&ctrlConn{failWriteAt: 2}, []OPRFEvalResult{{ShareIndex: 1, Eval: []byte("x")}}); err == nil {
		t.Fatal("expected index write error")
	}
	if err := writeNativeOPRFResults(&ctrlConn{failWriteAt: 3}, []OPRFEvalResult{{ShareIndex: 1, Eval: []byte("x")}}); err == nil {
		t.Fatal("expected len write error")
	}
	if err := writeNativeOPRFResults(&ctrlConn{failWriteAt: 4}, []OPRFEvalResult{{ShareIndex: 1, Eval: []byte("x")}}); err == nil {
		t.Fatal("expected eval write error")
	}
}
