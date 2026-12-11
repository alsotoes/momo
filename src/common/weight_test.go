package common

import (
	"fmt"
	"testing"
)

func TestNewClusterMapCarriesWeightsAndDomains(t *testing.T) {
	daemons := []*Daemon{
		{Host: "n0:1", FailureDomain: "a", Weight: 3},
		{Host: "n1:2", FailureDomain: "b", Weight: 1},
		{Host: "n2:3", Weight: 1, Drain: true},
	}
	cmap := NewClusterMap(daemons)
	if len(cmap.Nodes) != 3 {
		t.Fatalf("nodes = %d", len(cmap.Nodes))
	}
	for i, n := range cmap.Nodes {
		wantWeight := daemons[i].Weight
		if daemons[i].Drain {
			wantWeight = 0
		}
		if n.ID != i || n.Weight != wantWeight || n.Addr != daemons[i].Host || n.Domain != daemons[i].FailureDomain {
			t.Fatalf("node %d = %+v", i, n)
		}
	}
}

func TestPlacementFavorsHeavierNodes(t *testing.T) {
	cmap := NewClusterMap([]*Daemon{
		{Host: "heavy", Weight: 9},
		{Host: "light", Weight: 1},
	})

	heavyFirst := 0
	const hashes = 2000
	for i := 0; i < hashes; i++ {
		placement, err := cmap.Placement(fmtHash(i), 1)
		if err != nil {
			t.Fatalf("placement: %v", err)
		}
		if placement[0].ID == 0 {
			heavyFirst++
		}
	}
	// Weighted rendezvous hashing should give the 9:1 node roughly 90% of
	// first placements; allow a wide band for hash noise.
	if heavyFirst < hashes*70/100 {
		t.Fatalf("heavy node got %d/%d first placements, want a clear majority", heavyFirst, hashes)
	}
}

func fmtHash(i int) string { return fmt.Sprintf("%064d", i) }
