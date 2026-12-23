package server

import (
	"errors"
	"io"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/storage"
)

type logBranchStore struct {
	storage.Store
}

func (logBranchStore) Has(string) (bool, error)                           { return false, errors.New("has failed") }
func (logBranchStore) WriteAuditLog(*common.AuditLogEntry) error          { return errors.New("audit failed") }
func (logBranchStore) PutS3Meta(string, map[string]string) error          { return errors.New("s3 meta failed") }
func (logBranchStore) Put(string, string, int64, string, io.Reader) error { return nil }

// putFailStore is a Store stub whose Put fails.
type passHasStore struct{ storage.Store }

func (passHasStore) Has(string) (bool, error) { return false, nil }

type putFailStore struct{ storage.Store }

func (putFailStore) Put(string, string, int64, string, io.Reader) error {
	return errors.New("put failed")
}

type adjustFailQuota struct{}

func (adjustFailQuota) AdjustTenantQuota(string, int64, int64) error {
	return errors.New("quota failed")
}

type afterFailStore struct{ *storage.CASStore }

func (afterFailStore) RecordVersion(string, string, string, int64) (string, error) {
	return "", errors.New("version failed")
}
func (afterFailStore) DispatchNotification(string, string, string, storage.EventType, time.Time, int) (storage.NotificationOutcome, error) {
	return storage.NotificationOutcome{}, errors.New("dispatch failed")
}

func TestDaemonRuntimeLogBranches(t *testing.T) {
	rt := &daemonRuntime{store: logBranchStore{}, metrics: NewMetricsCollector(), cmap: &common.ClusterMap{}}
	if _, ok := rt.announceMetadataStatus(newDaemonComm(), "peer\nline", common.FileMetadata{Hash: "h"}, "key"); ok {
		t.Fatal("expected storage error to abort")
	}
	rtPlacement := &daemonRuntime{store: passHasStore{}, metrics: NewMetricsCollector(), cmap: &common.ClusterMap{}}
	if rtPlacement.ingest(newDaemonComm(), ingestRequest{meta: common.FileMetadata{Hash: "h", Name: "f"}, storageKey: "f", fileName: "f"}) {
		t.Fatal("expected placement failure to abort")
	}

	rt2 := &daemonRuntime{store: putFailStore{}, metrics: NewMetricsCollector()}
	job := &replicationJob{rt: rt2, storageKey: "k", fileName: "f\nname", remoteAddr: "peer", meta: common.FileMetadata{Hash: "h"}, canDedup: true}
	if job.storeLocally() {
		t.Fatal("expected dedup metadata failure")
	}
}

func TestServerFileLogBranches(t *testing.T) {
	releaseTenantQuota("t", adjustFailQuota{}, "file\nname", 1, 1)
	auditPut(nil, logBranchStore{}, "audit\nname")
}

func TestServerS3LogBranches(t *testing.T) {
	persistS3Meta(logBranchStore{}, "key\nline", common.FileMetadata{S3Headers: map[string]string{"a": "b"}})

	store, err := storage.NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewCASStore: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.SetBucketVersioning("bucket", "Enabled"); err != nil {
		t.Fatalf("SetBucketVersioning: %v", err)
	}
	afterS3ObjectWriteBucket(afterFailStore{store}, "bucket", "key\nline", "h", 1, 1)
}
