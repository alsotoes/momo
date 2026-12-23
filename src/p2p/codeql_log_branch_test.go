package p2p

import (
	"testing"

	"github.com/alsotoes/momo/src/storage"
)

func TestPutMetadataLocalApplyFailureLogs(t *testing.T) {
	p, store, _ := newQuorumProvider(t, 0, []int32{0, 1}, 2, 1)
	if err := store.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	_, _ = p.PutMetadata(&PutMetadataArgs{Name: "obj\nname", Hash: "abc", Size: 3, MetadataReplicas: []int32{0, 1}})
}

func TestApplyResolvedLocallyFailureLogs(t *testing.T) {
	p, store, _ := newQuorumProvider(t, 0, []int32{0, 1}, 2)
	if err := store.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	p.applyResolvedLocally([]int32{0, 1}, "obj\nname", &ResolveMetadataReply{Hash: "h", Size: 1, MetadataReplicas: []int32{0, 1}}, "shard")
}

var _ = storage.MetadataFields{}
