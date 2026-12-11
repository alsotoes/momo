package server

import (
	"context"
	"testing"

	"github.com/alsotoes/momo/src/common"
)

// placementRunner builds a runner whose cluster map excludes self by weight, so
// the placement pass must migrate the locally held blob away.
func placementRunner(t *testing.T, selfDrained bool) (*rebalanceRunner, *targetPusher, string) {
	t.Helper()
	store, hashes := rebalanceTestStore(t, 1)
	p := &targetPusher{}
	cfg := defaultTestRebalanceCfg()
	cfg.PlacementScanCap = 64
	cmap := common.NewClusterMap([]*common.Daemon{
		{Host: "n0", Weight: 1, Drain: selfDrained},
		{Host: "n1", Weight: 1},
		{Host: "n2", Weight: 1},
	})
	return newRebalanceRunner(store, p, cmap, 0, 2, cfg), p, hashes[0]
}

func TestPlacementRebalanceMigratesUnownedBlob(t *testing.T) {
	installProbe(t, map[int]bool{1: false, 2: false}, nil)
	r, p, hash := placementRunner(t, true)

	moved, err := r.placementRebalanceCycle(t.Context())
	if err != nil {
		t.Fatalf("placement cycle: %v", err)
	}
	if moved != 1 || len(p.targets) != 1 {
		t.Fatalf("moved=%d targets=%v, want one migration", moved, p.targets)
	}
	if p.hashes[0] != hash {
		t.Fatalf("pushed %s, want %s", p.hashes[0], hash)
	}
	if exists, _ := r.store.BlobExists(hash); exists {
		t.Fatal("local copy must be dropped after a successful push")
	}
}

func TestPlacementRebalanceKeepsOwnedBlob(t *testing.T) {
	installProbe(t, map[int]bool{1: false, 2: false}, nil)
	r, p, hash := placementRunner(t, false) // self is in the placement set

	moved, err := r.placementRebalanceCycle(t.Context())
	if err != nil {
		t.Fatalf("placement cycle: %v", err)
	}
	if moved != 0 || len(p.targets) != 0 {
		t.Fatalf("moved=%d targets=%v, want none", moved, p.targets)
	}
	if exists, _ := r.store.BlobExists(hash); !exists {
		t.Fatal("owned blob must stay local")
	}
}

func TestPlacementRebalanceDryRunDoesNotMove(t *testing.T) {
	installProbe(t, map[int]bool{1: false, 2: false}, nil)
	r, p, hash := placementRunner(t, true)
	r.dryRun = true

	moved, err := r.placementRebalanceCycle(t.Context())
	if err != nil {
		t.Fatalf("placement cycle: %v", err)
	}
	if moved != 1 {
		t.Fatalf("dry run should report the intended move, got %d", moved)
	}
	if len(p.targets) != 0 {
		t.Fatalf("dry run pushed to %v", p.targets)
	}
	if exists, _ := r.store.BlobExists(hash); !exists {
		t.Fatal("dry run must not drop the local blob")
	}
}

type deadPusher struct{}

func (deadPusher) Push(context.Context, string, int) error {
	return context.DeadlineExceeded
}

func TestPlacementRebalancePushFailureKeepsBlob(t *testing.T) {
	installProbe(t, map[int]bool{1: false, 2: false}, nil)
	store, hashes := rebalanceTestStore(t, 1)
	cfg := defaultTestRebalanceCfg()
	cmap := common.NewClusterMap([]*common.Daemon{
		{Host: "n0", Weight: 1, Drain: true},
		{Host: "n1", Weight: 1},
		{Host: "n2", Weight: 1},
	})
	r := newRebalanceRunner(store, deadPusher{}, cmap, 0, 2, cfg)

	moved, err := r.placementRebalanceCycle(t.Context())
	if err != nil {
		t.Fatalf("placement cycle: %v", err)
	}
	if moved != 0 {
		t.Fatalf("moved = %d, want 0", moved)
	}
	if exists, _ := store.BlobExists(hashes[0]); !exists {
		t.Fatal("a failed push must not drop the local blob")
	}
}
