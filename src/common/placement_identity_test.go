package common

import (
	"errors"
	"syscall"
	"testing"
)

func testCluster() *ClusterMap {
	return &ClusterMap{Nodes: []*Node{
		{ID: 0, Addr: "a:1", Weight: 1, Domain: "rack-a"},
		{ID: 1, Addr: "b:1", Weight: 2, Domain: "rack-b"},
		{ID: 2, Addr: "c:1", Weight: 1, Domain: "rack-c"},
	}}
}

func TestPlacementFingerprintCanonicalAndSensitive(t *testing.T) {
	m := testCluster()
	fp := PlacementFingerprint(m)
	if fp == "" || len(fp) != 64 {
		t.Fatalf("fingerprint=%q", fp)
	}
	if PlacementFingerprint(testCluster()) != fp {
		t.Fatal("same config must yield identical fingerprint")
	}
	// Reordered nodes produce same canonical fingerprint.
	rev := &ClusterMap{Nodes: []*Node{m.Nodes[2], m.Nodes[0], m.Nodes[1]}}
	if PlacementFingerprint(rev) != fp {
		t.Fatal("order should not change fingerprint")
	}
	changed := testCluster()
	changed.Nodes[1].Weight = 3
	if PlacementFingerprint(changed) == fp {
		t.Fatal("weight change must change fingerprint")
	}
	dom := testCluster()
	dom.Nodes[0].Domain = "rack-z"
	if PlacementFingerprint(dom) == fp {
		t.Fatal("domain change must change fingerprint")
	}
	drain := testCluster()
	drain.Nodes[2].Drained.Store(true)
	if PlacementFingerprint(drain) == fp {
		t.Fatal("drain change must change fingerprint")
	}
	if PlacementFingerprint(nil) != "" {
		t.Fatal("nil map fingerprint should be empty")
	}
}

func TestDiffPlacementsReportsMovementAndDomains(t *testing.T) {
	a := testCluster()
	b := testCluster()
	b.Nodes[0].Drained.Store(true)
	rep, err := DiffPlacements(a, b, 200, 2)
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if !rep.Mismatch || rep.MovementPct <= 0 || rep.Samples != 200 {
		t.Fatalf("report=%+v", rep)
	}
	if rep.DomainViolations < 0 || rep.CapacitySkew < 0 {
		t.Fatalf("bad counters: %+v", rep)
	}
	// Identical maps -> zero movement, no mismatch.
	same, err := DiffPlacements(a, testCluster(), 100, 2)
	if err != nil || same.Mismatch || same.MovementPct != 0 {
		t.Fatalf("same report=%+v err=%v", same, err)
	}
	// Default sampling and nil error mapping.
	if _, err := DiffPlacements(nil, a, 0, 1); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("nil map err=%v", err)
	}
}

func TestTreePlacementOptInDeterministicAndDomainSpread(t *testing.T) {
	m := &ClusterMap{Nodes: []*Node{
		{ID: 0, Addr: "a", Weight: 1, Domain: "rack-a"},
		{ID: 1, Addr: "b", Weight: 2, Domain: "rack-a"},
		{ID: 2, Addr: "c", Weight: 1, Domain: "rack-b"},
		{ID: 3, Addr: "d", Weight: 1, Domain: "rack-c"},
	}}
	flat, err := m.Placement("obj-1", 2)
	if err != nil || len(flat) != 2 {
		t.Fatalf("flat=%v err=%v", flat, err)
	}
	if PlacementFingerprint(m) == "" {
		t.Fatal("flat fingerprint empty")
	}
	m.TreePlacement = true
	if PlacementFingerprint(m) == "" {
		t.Fatal("tree fingerprint empty")
	}
	tree1, err := m.Placement("obj-1", 2)
	if err != nil || len(tree1) != 2 {
		t.Fatalf("tree=%v err=%v", tree1, err)
	}
	if tree1[0].Domain == tree1[1].Domain {
		t.Fatalf("tree placement must spread domains: %+v", tree1)
	}
	tree2, _ := m.Placement("obj-1", 2)
	if tree1[0].ID != tree2[0].ID || tree1[1].ID != tree2[1].ID {
		t.Fatalf("tree placement not deterministic: %v vs %v", tree1, tree2)
	}
	noDom := &ClusterMap{TreePlacement: true, Nodes: []*Node{{ID: 0, Addr: "a", Weight: 1}, {ID: 1, Addr: "b", Weight: 1}}}
	got, err := noDom.Placement("x", 2)
	if err != nil || len(got) != 2 || got[0].ID == got[1].ID {
		t.Fatalf("no-domain tree got=%v err=%v", got, err)
	}
}

func TestTieringPlacementFilterAndFallback(t *testing.T) {
	m := NewClusterMap([]*Daemon{{Host: "a", Tier: "hot"}, {Host: "b", Tier: "cold"}, {Host: "c", Tier: "hot"}})
	got, err := m.Placement("x", 2)
	if err != nil || len(got) != 2 {
		t.Fatalf("flat got=%v err=%v", got, err)
	}
	m.TieringEnabled = true
	m.PreferredTier = "hot"
	got, err = m.Placement("x", 2)
	if err != nil || len(got) != 2 {
		t.Fatalf("tier got=%v err=%v", got, err)
	}
	for _, n := range got {
		if n.Tier != "hot" {
			t.Fatalf("expected hot tier got %q", n.Tier)
		}
	}
	// Unavailable preferred tier falls back to all eligible nodes.
	m.PreferredTier = "warm"
	got, err = m.Placement("x", 2)
	if err != nil || len(got) != 2 {
		t.Fatalf("fallback got=%v err=%v", got, err)
	}
	if PlacementFingerprint(m) == "" {
		t.Fatal("fingerprint empty")
	}
}
