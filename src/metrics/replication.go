// Package metrics provides the metrics collection and analysis functionality for the momo application.
package metrics

import (
	"context"
	"encoding/json"
	"log"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
)

// notifyDaemon writes one replication-mode payload to a daemon endpoint and
// reports whether the write succeeded.
func notifyDaemon(id int, addr string, buf []byte, cfg common.Configuration) (sent bool) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Panic recovered in Metrics broadcast to node %d: %v (errno=%d)", id, r, syscall.EIO)
			sent = false
		}
	}()
	conn, err := common.DialSocketWithContextAndTimeouts(context.Background(), addr, cfg.DialTimeout(), cfg.IdleTimeout())
	if err != nil {
		log.Printf("Dial error for node %d (%s): %v", id, addr, common.SanitizeLog(err.Error()))
		return false
	}
	defer func() { _ = conn.Close() }()

	if err := conn.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil {
		log.Printf("Failed to set write deadline for node %d: %v", id, common.SanitizeLog(err.Error()))
		return false
	}
	if _, err := conn.Write(buf); err != nil {
		log.Printf("Failed to notify node %d: %v", id, common.SanitizeLog(err.Error()))
		return false
	}
	return true
}

// pushNewReplicationMode notifies all daemons in the cluster of a replication
// mode change and returns how many peer writes succeeded and failed.
func pushNewReplicationMode(cfg common.Configuration, paddedAuthToken []byte, newReplicationMode int) (succeeded, failed int) {
	log.Printf("Notifying all daemons of new replication mode: %d", newReplicationMode)

	data := common.ReplicationData{
		New:       newReplicationMode,
		TimeStamp: time.Now().UnixNano(),
	}

	jsonData, err := json.Marshal(data)
	if err != nil {
		log.Printf("Encode error: %v", common.SanitizeLog(err.Error()))
		return 0, len(cfg.Daemons)
	}

	// ⚡ Bolt: Consolidate AuthToken and JSON payload.
	buf := make([]byte, 0, len(paddedAuthToken)+len(jsonData)+1)
	buf = append(buf, paddedAuthToken...)
	buf = append(buf, jsonData...)
	buf = append(buf, '\n')

	var okCount, failCount atomic.Int64
	var wg sync.WaitGroup
	for i, d := range cfg.Daemons {
		wg.Add(1)
		go func(id int, addr string) {
			defer wg.Done()
			if notifyDaemon(id, addr, buf, cfg) {
				okCount.Add(1)
				return
			}
			failCount.Add(1)
		}(i, d.ChangeReplication)
	}
	wg.Wait()
	return int(okCount.Load()), int(failCount.Load())
}
