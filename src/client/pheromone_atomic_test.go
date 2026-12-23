package client

import (
	"sync"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
)

// TestPheromoneOverflowTable covers ids outside the lock-free table (#1635 B8):
// the overflow map keeps exact trail semantics for reward, penalty, evaporation
// and replica selection.
func TestPheromoneOverflowTable(t *testing.T) {
	r := NewPheromoneRouter().(*antColonyRouter)
	const highID = pheromoneSlots + 5

	if got := r.GetPheromone(highID); got != InitialPheromone {
		t.Fatalf("overflow initial = %v", got)
	}
	r.RecordSuccess(highID, 10*time.Millisecond)
	if got := r.GetPheromone(highID); got <= InitialPheromone {
		t.Fatalf("overflow reward not applied: %v", got)
	}
	r.RecordFailure(highID)
	if got := r.GetPheromone(highID); got >= InitialPheromone {
		t.Fatalf("overflow penalty not applied: %v", got)
	}
	r.setPheromone(highID, MaxPheromone)
	r.Evaporate()
	if got, want := r.GetPheromone(highID), MaxPheromone*EvaporationFactor; got > want {
		t.Fatalf("overflow evaporation = %v, want <= %v", got, want)
	}

	// Negative ids also take the overflow path and still participate in selection.
	r.setPheromone(-1, MinPheromone)
	node := &common.Node{ID: highID}
	if sel, err := r.SelectReplica([]*common.Node{node, {ID: -1}}); err != nil || sel == nil {
		t.Fatalf("overflow selection failed: sel=%v err=%v", sel, err)
	}
}

// TestPheromoneLazyEvaporationClaim proves SelectReplica triggers one lazy
// decay after the interval passed without taking the score locks (#1635 B8).
func TestPheromoneLazyEvaporationClaim(t *testing.T) {
	r := NewPheromoneRouter().(*antColonyRouter)
	r.setPheromone(0, MaxPheromone)
	r.lastEvaporate.Store(time.Now().Add(-2 * EvaporationInterval).UnixNano())

	candidates := []*common.Node{{ID: 0}, {ID: 1}}
	if _, err := r.SelectReplica(candidates); err != nil {
		t.Fatalf("select: %v", err)
	}
	if got := r.GetPheromone(0); got >= MaxPheromone {
		t.Fatalf("lazy evaporation did not decay trail: %v", got)
	}
	// A second immediately following select must not evaporate again.
	before := r.GetPheromone(0)
	if _, err := r.SelectReplica(candidates); err != nil {
		t.Fatalf("select: %v", err)
	}
	if after := r.GetPheromone(0); after != before {
		t.Fatalf("unexpected extra evaporation: %v -> %v", before, after)
	}
}

// TestPheromoneConcurrentLockFreeScores exercises the atomic table and overflow
// map concurrently under -race (#1635 B8).
func TestPheromoneConcurrentLockFreeScores(t *testing.T) {
	r := NewPheromoneRouter()
	candidates := []*common.Node{{ID: 0}, {ID: 1}, {ID: pheromoneSlots + 1}, {ID: -3}}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				node := candidates[(id+i)%len(candidates)].ID
				if (id+i)%2 == 0 {
					r.RecordSuccess(node, time.Duration(10+i)*time.Second)
				} else {
					r.RecordFailure(node)
				}
				_, _ = r.SelectReplica(candidates)
				_ = r.GetPheromone(node)
			}
			r.Evaporate()
		}(g)
	}
	wg.Wait()
}
