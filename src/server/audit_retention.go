package server

import (
	"context"
	"log"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/storage"
)

// Audit pruning cadence. Retention is expressed in days; the sweep runs at
// half the window so the log never lags its policy by more than that, clamped
// to [10m, 24h] so neither short nor year-long retention changes the cost
// class of the pass unexpectedly (#1307, #1423).
const (
	auditPruneMinInterval = 10 * time.Minute
	auditPruneMaxInterval = 24 * time.Hour
)

// auditPruneIntervalFor returns the sweep cadence for a retention window.
func auditPruneIntervalFor(retentionDays int) time.Duration {
	d := time.Duration(retentionDays) * 24 * time.Hour / 2
	if d < auditPruneMinInterval {
		return auditPruneMinInterval
	}
	if d > auditPruneMaxInterval {
		return auditPruneMaxInterval
	}
	return d
}

// pruneAuditOnce runs one retention pass: delete entries older than
// retentionDays and record the outcome. Kept separate from the loop so both
// stay within the complexity budget (Rule 345).
func pruneAuditOnce(store *storage.CASStore, collector *MetricsCollector, retentionDays int) {
	cutoff := time.Now().AddDate(0, 0, -retentionDays)
	pruned, err := store.PruneAuditLog(cutoff)
	if collector != nil {
		collector.IncAuditPruneRun()
	}
	if err != nil {
		log.Printf("⚠️ audit retention: prune failed: %v", err)
		return
	}
	if pruned == 0 {
		return
	}
	if collector != nil {
		collector.AddAuditPruned(uint64(pruned))
	}
	log.Printf("AUDIT: pruned %d audit entries older than %d days", pruned, retentionDays)
}

// startAuditPruneLoop enforces the [audit] retention_days policy: once at
// startup (so a long-down node catches up immediately) and then every
// auditPruneInterval. It returns a channel closed when the loop exits, so the
// caller can wait for a clean shutdown in tests.
func startAuditPruneLoop(ctx context.Context, store *storage.CASStore, collector *MetricsCollector, retentionDays int) <-chan struct{} {
	done := make(chan struct{})
	if store == nil || retentionDays < 1 {
		close(done)
		return done
	}
	go func() {
		defer close(done)
		defer common.RecoverClose("audit prune loop", nil) //nolint:staticcheck // log-only guard
		pruneAuditOnce(store, collector, retentionDays)
		ticker := time.NewTicker(auditPruneIntervalFor(retentionDays))
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				pruneAuditOnce(store, collector, retentionDays)
			}
		}
	}()
	return done
}
