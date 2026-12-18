package server

import (
	"context"
	"testing"

	"github.com/alsotoes/momo/src/storage"
)

func TestRebalanceHeatShedsHotBlobLast(t *testing.T) {
	store, hashes := rebalanceTestStore(t, 3)
	store.EnableAccessHeat()
	// hashes[0] is the oldest write but hot; cold blobs must be shed first.
	store.RecordAccess(hashes[0])
	store.RecordAccess(hashes[0])
	pusher := &recordingPusher{}
	cfg := alwaysShedConfig(2)
	cfg.AccessHeatEnabled = true
	moved, err := rebalanceCycle(context.Background(), store, pusher, testCmap(t), 0, 2, cfg)
	if err != nil {
		t.Fatalf("cycle: %v", err)
	}
	if moved != 2 {
		t.Fatalf("moved = %d, want 2", moved)
	}
	for _, pushed := range pusher.pushed {
		if pushed == hashes[0] {
			t.Fatalf("hot blob %s was shed before cold blobs", hashes[0])
		}
	}
	remaining, err := store.ListBlobs()
	if err != nil {
		t.Fatalf("ListBlobs: %v", err)
	}
	if len(remaining) != 1 || remaining[0].Hash != hashes[0] {
		t.Fatalf("remaining = %+v, want hot hash %s", remaining, hashes[0])
	}
}

func TestSortBlobsForSheddingFallbackWhenDisabled(t *testing.T) {
	blobs := []storage.BlobInfo{
		{Hash: "cold-newer", ModTime: 200},
		{Hash: "old", ModTime: 100},
	}
	cfg := defaultTestRebalanceCfg()
	sortBlobsForShedding(blobs, nil, cfg)
	if blobs[0].Hash != "old" {
		t.Fatalf("disabled heat must sort oldest first, got %+v", blobs)
	}
}

func TestSortBlobsForSheddingUnknownHeatTiesOnModTime(t *testing.T) {
	store, _ := rebalanceTestStore(t, 1)
	store.EnableAccessHeat()
	blobs := []storage.BlobInfo{
		{Hash: "newer-unread", ModTime: 200},
		{Hash: "older-unread", ModTime: 100},
		{Hash: "hot-old", ModTime: 50},
	}
	store.RecordAccess("hot-old")
	store.RecordAccess("hot-old")
	cfg := defaultTestRebalanceCfg()
	cfg.AccessHeatEnabled = true
	sortBlobsForShedding(blobs, store, cfg)
	if blobs[2].Hash != "hot-old" {
		t.Fatalf("hot blob must sort last, got %+v", blobs)
	}
	if blobs[0].Hash != "older-unread" || blobs[1].Hash != "newer-unread" {
		t.Fatalf("unknown/zero heat must tie on oldest write, got %+v", blobs)
	}
}
