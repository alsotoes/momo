package storage

import (
	"syscall"
	"testing"

	"go.etcd.io/bbolt"
)

func TestLoadMetaFromReplicasApplyFailureLogs(t *testing.T) {
	store, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewCASStore: %v", err)
	}
	store.SetMetadataResolver(func(string) (DistributedMeta, error) {
		return DistributedMeta{Hash: "h", Size: 1}, nil
	})
	if err := store.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if store.loadMetaFromReplicas("name\nwith-control") {
		t.Fatal("expected failed apply")
	}
}

func TestGetS3MetaDecodeFailureLogs(t *testing.T) {
	store, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewCASStore: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.db.Update(func(tx *bbolt.Tx) error {
		return tx.Bucket(bucketS3Meta).Put([]byte("bad\nname"), []byte("{not json"))
	}); err != nil {
		t.Fatalf("seed bad meta: %v", err)
	}
	if got := store.GetS3Meta("bad\nname"); len(got) != 0 {
		t.Fatalf("expected nil meta, got %v", got)
	}
	_ = syscall.EINVAL
}
