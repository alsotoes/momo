package server

import (
	"sync"
	"time"

	"github.com/alsotoes/momo/src/common"
)

// maxReplicationClockSkew bounds how far in the future a mode timestamp may be.
// Without it one peer with a badly skewed clock (or a hostile one) could stamp a
// timestamp no honest update can ever beat, freezing the cluster's mode for as
// long as the skew lasts.
const maxReplicationClockSkew = 10 * time.Minute

// ReplicationState holds one node's replication mode and the last mode change.
// It replaces the former package globals so each daemon owns its state and a
// single process cannot share state across nodes (#1149 Phase 3).
type ReplicationState struct {
	mu   sync.RWMutex
	mode int
	data common.ReplicationData
}

// NewReplicationState returns a state initialized to ReplicationNone.
func NewReplicationState() *ReplicationState {
	return &ReplicationState{mode: common.ReplicationNone}
}

// snapshot returns the last mode change.
func (s *ReplicationState) snapshot() common.ReplicationData {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data
}

// current returns the active replication mode.
func (s *ReplicationState) current() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.mode
}

// set updates the mode without ordering checks (local/administrative path).
func (s *ReplicationState) set(mode int, timestamp int64) common.ReplicationData {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setLocked(mode, timestamp)
}

// apply updates the mode if it is not stale, reporting whether it applied.
// A zero timestamp keeps the legacy unconditional behavior for manual CLI
// invocations and older callers.
func (s *ReplicationState) apply(mode int, timestamp int64) (common.ReplicationData, bool) {
	return s.applyAt(mode, timestamp, time.Now())
}

// applyAt is apply with an explicit clock.
func (s *ReplicationState) applyAt(mode int, timestamp int64, now time.Time) (common.ReplicationData, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if timestamp > 0 && s.data.TimeStamp > 0 && timestamp <= s.data.TimeStamp {
		return s.data, false
	}
	if timestamp > 0 && timestamp > now.Add(maxReplicationClockSkew).UnixNano() {
		return s.data, false
	}
	return s.setLocked(mode, timestamp), true
}

// setLocked mutates the state; callers hold the write lock.
func (s *ReplicationState) setLocked(mode int, timestamp int64) common.ReplicationData {
	s.data.Old = s.mode
	s.data.New = mode
	s.data.TimeStamp = timestamp
	s.mode = mode
	return s.data
}
