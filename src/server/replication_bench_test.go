package server

import (
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
)

// BenchmarkReplicationModeSwitch measures the local state transition applied
// when a mode change is accepted (#1144, target < 100ms). Persistence and
// network propagation are separate, disk/network-bound stages and are covered
// by the failover E2E, not here.
func BenchmarkReplicationModeSwitch(b *testing.B) {
	// Start from a zero state so the timestamp-ordering guard always accepts.
	replicationStateMutex.Lock()
	replicationState = common.ReplicationData{}
	currentReplicationMode = common.ReplicationNone
	replicationStateMutex.Unlock()
	b.Cleanup(func() {
		replicationStateMutex.Lock()
		replicationState = common.ReplicationData{}
		currentReplicationMode = common.ReplicationNone
		replicationStateMutex.Unlock()
	})

	base := time.Now().UnixNano()
	now := time.Now()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		state, ok := applyReplicationStateAt(common.ReplicationChain, base+int64(i)+1, now)
		if !ok {
			b.Fatalf("switch rejected at iteration %d (state ts=%d)", i, state.TimeStamp)
		}
	}
}
