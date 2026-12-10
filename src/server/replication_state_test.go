package server

import (
	"sync"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
)

func TestReplicationStateDefaultsAndSet(t *testing.T) {
	s := NewReplicationState()
	if s.current() != common.ReplicationNone {
		t.Fatalf("default mode: %d", s.current())
	}
	if snap := s.snapshot(); snap.New != common.ReplicationNone || snap.TimeStamp != 0 {
		t.Fatalf("default snapshot: %+v", snap)
	}

	snap := s.set(common.ReplicationChain, 7)
	if snap.Old != common.ReplicationNone || snap.New != common.ReplicationChain || snap.TimeStamp != 7 {
		t.Fatalf("set snapshot: %+v", snap)
	}
	if s.current() != common.ReplicationChain {
		t.Fatalf("mode after set: %d", s.current())
	}
}

func TestReplicationStateIsolation(t *testing.T) {
	a, b := NewReplicationState(), NewReplicationState()
	a.set(common.ReplicationSplay, 1)
	if b.current() != common.ReplicationNone {
		t.Fatalf("state b saw a's change: %d", b.current())
	}
}

func TestReplicationStateApplyOrdering(t *testing.T) {
	s := NewReplicationState()

	// Zero timestamp keeps the legacy unconditional behavior.
	if _, applied := s.apply(common.ReplicationChain, 0); !applied {
		t.Fatal("zero timestamp must apply")
	}

	// Newer timestamp applies.
	if _, applied := s.apply(common.ReplicationSplay, 10); !applied {
		t.Fatal("newer timestamp must apply")
	}

	// Equal and older timestamps are rejected.
	if _, applied := s.apply(common.ReplicationNone, 10); applied {
		t.Fatal("equal timestamp must be rejected")
	}
	if _, applied := s.apply(common.ReplicationNone, 5); applied {
		t.Fatal("older timestamp must be rejected")
	}
	if s.current() != common.ReplicationSplay {
		t.Fatalf("rejected updates changed mode: %d", s.current())
	}
}

func TestReplicationStateApplyClockSkew(t *testing.T) {
	s := NewReplicationState()
	now := time.Unix(1_000_000, 0)

	// A timestamp beyond the allowed skew is rejected.
	future := now.Add(maxReplicationClockSkew + time.Minute).UnixNano()
	if _, applied := s.applyAt(common.ReplicationChain, future, now); applied {
		t.Fatal("future timestamp beyond skew must be rejected")
	}

	// Within skew applies.
	within := now.Add(maxReplicationClockSkew - time.Minute).UnixNano()
	if _, applied := s.applyAt(common.ReplicationChain, within, now); !applied {
		t.Fatal("timestamp within skew must apply")
	}
}

func TestReplicationStateConcurrentAccess(t *testing.T) {
	s := NewReplicationState()
	const workers = 50

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(ts int64) {
			defer wg.Done()
			_, _ = s.apply(common.ReplicationChain, ts)
			_ = s.snapshot()
			_ = s.current()
		}(int64(i + 1))
	}
	wg.Wait()

	// The highest timestamp always wins; no torn write leaves New != mode.
	if got := s.current(); got != common.ReplicationChain {
		t.Fatalf("mode = %d, want chain", got)
	}
	if snap := s.snapshot(); snap.New != s.current() {
		t.Fatalf("torn state: snapshot.New=%d mode=%d", snap.New, s.current())
	}
}
