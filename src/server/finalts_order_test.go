package server

import (
	"bytes"
	"net"
	"testing"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/storage"
	"github.com/alsotoes/momo/src/transport"
)

func stringReaderComm(payload []byte) *daemonComm {
	c := newDaemonComm()
	c.remote = &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9998}
	c.read = bytes.NewBuffer(append([]byte(nil), payload...))
	return c
}

func TestGetFileWithTimestampEnforcesAuthoritativeOrder(t *testing.T) {
	store, err := storage.NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewCASStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	first := []byte("authoritative-newer")
	firstHash := common.HashBytes(first)
	applied, err := getFileWithTimestamp(stringReaderComm(first), store, "obj", firstHash, int64(len(first)), "", 200)
	if err != nil || !applied {
		t.Fatalf("first getFileWithTimestamp: applied=%v err=%v", applied, err)
	}

	stale := []byte("delayed-older")
	staleHash := common.HashBytes(stale)
	applied, err = getFileWithTimestamp(stringReaderComm(stale), store, "obj", staleHash, int64(len(stale)), "", 100)
	if err != nil || applied {
		t.Fatalf("stale getFileWithTimestamp: applied=%v err=%v", applied, err)
	}
	meta, err := store.GetMeta("obj")
	if err != nil {
		t.Fatalf("GetMeta: %v", err)
	}
	if meta.Hash != firstHash || meta.ModTime != 200 {
		t.Fatalf("stale upload changed metadata: %+v", meta)
	}
}

func TestStoreLocallyPropagatesFinalTs(t *testing.T) {
	store, err := storage.NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewCASStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	payload := []byte("final-ts-payload")
	hash := common.HashBytes(payload)
	rt := &daemonRuntime{cfg: common.Configuration{}, store: store, metrics: NewMetricsCollector()}
	job := &replicationJob{
		rt:         rt,
		comm:       stringReaderComm(payload),
		storageKey: "obj",
		meta:       common.FileMetadata{Name: "obj", Hash: hash, Size: int64(len(payload))},
		finalTs:    777,
		tracker:    &forwardTracker{},
	}
	if !job.storeLocally() {
		t.Fatal("storeLocally failed")
	}
	meta, err := store.GetMeta("obj")
	if err != nil {
		t.Fatalf("GetMeta: %v", err)
	}
	if meta.ModTime != 777 || meta.Hash != hash {
		t.Fatalf("finalTs not propagated: %+v", meta)
	}

	// A stale delayed write must not replace the stored object.
	stale := []byte("stale-payload")
	staleHash := common.HashBytes(stale)
	staleJob := &replicationJob{
		rt:         rt,
		comm:       stringReaderComm(stale),
		storageKey: "obj",
		meta:       common.FileMetadata{Name: "obj", Hash: staleHash, Size: int64(len(stale))},
		finalTs:    500,
		tracker:    &forwardTracker{},
	}
	if !staleJob.storeLocally() {
		t.Fatal("stale storeLocally should be ignored as handled")
	}
	meta, _ = store.GetMeta("obj")
	if meta.Hash != hash || meta.ModTime != 777 {
		t.Fatalf("stale storeLocally overwrote newer object: %+v", meta)
	}
}

var _ = transport.Communicator(nil)
