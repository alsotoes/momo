package server

import (
	"context"
	"errors"
	"syscall"
	"testing"

	"github.com/alsotoes/momo/src/common"
)

// targetPusher records which node each push went to.
type targetPusher struct {
	targets []int
	hashes  []string
}

func (p *targetPusher) Push(_ context.Context, hash string, target int) error {
	p.hashes = append(p.hashes, hash)
	p.targets = append(p.targets, target)
	return nil
}

func installProbe(t *testing.T, present map[int]bool, probeErr error) {
	t.Helper()
	setBlobProbe(func(_ context.Context, peer int32, _ string) (bool, error) {
		if probeErr != nil {
			return false, probeErr
		}
		return present[int(peer)], nil
	})
	t.Cleanup(func() { setBlobProbe(nil) })
}

func spreadCmap(domains ...string) *common.ClusterMap {
	nodes := make([]*common.Node, len(domains))
	for i, d := range domains {
		nodes[i] = &common.Node{ID: i, Weight: 1, Domain: d}
	}
	return &common.ClusterMap{Nodes: nodes}
}

func domainRunner(t *testing.T, cmap *common.ClusterMap, max int) (*rebalanceRunner, *targetPusher, *string) {
	t.Helper()
	store, hashes := rebalanceTestStore(t, 1)
	p := &targetPusher{}
	r := &rebalanceRunner{
		store:  store,
		pusher: p,
		cmap:   cmap,
		self:   0,
		rf:     2,
		cfg:    common.ConfigurationRebalance{MaxShedPerCycle: max},
	}
	return r, p, &hashes[0]
}

func TestDomainSpread_MigratesDuplicate(t *testing.T) {
	installProbe(t, map[int]bool{1: true, 2: false, 3: false}, nil)
	r, p, hash := domainRunner(t, spreadCmap("a", "a", "b", "c"), 8)

	moved, err := r.domainSpreadCycle(t.Context())
	if err != nil {
		t.Fatalf("domainSpreadCycle: %v", err)
	}
	if moved != 1 {
		t.Fatalf("moved = %d, want 1", moved)
	}
	if len(p.targets) != 1 || p.targets[0] != 2 {
		t.Fatalf("push targets = %v, want [2]", p.targets)
	}
	if exists, _ := r.store.BlobExists(*hash); exists {
		t.Fatal("local copy still present after migration")
	}
}

func TestDomainSpread_NoDomainsNoOp(t *testing.T) {
	installProbe(t, map[int]bool{1: true}, nil)
	r, p, hash := domainRunner(t, spreadCmap("", "", ""), 8)

	if _, err := r.domainSpreadCycle(t.Context()); err != nil {
		t.Fatalf("domainSpreadCycle: %v", err)
	}
	if len(p.targets) != 0 {
		t.Fatalf("pushed with no domains configured: %v", p.targets)
	}
	if exists, _ := r.store.BlobExists(*hash); !exists {
		t.Fatal("blob dropped when no domains are configured")
	}
}

func TestDomainSpread_AlreadySpreadNoOp(t *testing.T) {
	installProbe(t, map[int]bool{1: true, 2: false}, nil)
	r, p, hash := domainRunner(t, spreadCmap("a", "b", "c"), 8)

	if _, err := r.domainSpreadCycle(t.Context()); err != nil {
		t.Fatalf("domainSpreadCycle: %v", err)
	}
	if len(p.targets) != 0 {
		t.Fatalf("pushed although replicas already span domains: %v", p.targets)
	}
	if exists, _ := r.store.BlobExists(*hash); !exists {
		t.Fatal("blob dropped although it was not a duplicate-domain copy")
	}
}

func TestDomainSpread_NoTargetKeepsReplica(t *testing.T) {
	installProbe(t, map[int]bool{1: true, 2: true}, nil)
	r, p, hash := domainRunner(t, spreadCmap("a", "a", "b"), 8)

	if _, err := r.domainSpreadCycle(t.Context()); err != nil {
		t.Fatalf("domainSpreadCycle: %v", err)
	}
	if len(p.targets) != 0 {
		t.Fatalf("migrated with no empty different-domain target: %v", p.targets)
	}
	if exists, _ := r.store.BlobExists(*hash); !exists {
		t.Fatal("blob dropped although no replacement target existed")
	}
}

func TestDomainSpread_ProbeErrorNoOp(t *testing.T) {
	installProbe(t, nil, errors.New("peer unreachable"))
	r, p, hash := domainRunner(t, spreadCmap("a", "a", "b", "c"), 8)

	if _, err := r.domainSpreadCycle(t.Context()); err != nil {
		t.Fatalf("domainSpreadCycle: %v", err)
	}
	if len(p.targets) != 0 {
		t.Fatalf("pushed despite an unknown live set: %v", p.targets)
	}
	if exists, _ := r.store.BlobExists(*hash); !exists {
		t.Fatal("blob dropped on an unknown live set")
	}
}

func TestShed_DoesNotReduceReplicaCount(t *testing.T) {
	store, hashes := rebalanceTestStore(t, 1)
	hash := hashes[0]
	cmap := spreadCmap("a", "b")
	cfg := alwaysShedConfig(8)

	installProbe(t, map[int]bool{1: true}, nil)
	p := &targetPusher{}
	if moved, err := rebalanceCycle(t.Context(), store, p, cmap, 0, 2, cfg); err != nil || moved != 0 {
		t.Fatalf("shed to an existing holder: moved=%d err=%v", moved, err)
	}
	if len(p.targets) != 0 {
		t.Fatalf("pushed to an existing holder: %v", p.targets)
	}
	if exists, _ := store.BlobExists(hash); !exists {
		t.Fatal("blob dropped although the target already held it")
	}

	setBlobProbe(func(context.Context, int32, string) (bool, error) { return false, nil })
	p2 := &targetPusher{}
	if moved, err := rebalanceCycle(t.Context(), store, p2, cmap, 0, 2, cfg); err != nil || moved != 1 {
		t.Fatalf("shed to an empty peer: moved=%d err=%v", moved, err)
	}
	if exists, _ := store.BlobExists(hash); exists {
		t.Fatal("blob not dropped after a real shed")
	}
}

func TestBlobExists_UsesBackendPresence(t *testing.T) {
	store, hashes := rebalanceTestStore(t, 1)
	if exists, err := store.BlobExists(hashes[0]); err != nil || !exists {
		t.Fatalf("BlobExists present: exists=%v err=%v", exists, err)
	}
	if _, err := store.BlobExists(""); !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("BlobExists empty: got %v, want EINVAL", err)
	}
}
