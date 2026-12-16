package replication_order

import (
	"sync"
	"sync/atomic"
)

// ModeDigest is one bounded per-mode summary exchanged over SWIM gossip
// (#1475).
type ModeDigest struct {
	Mode        int
	LatencyNs   int64
	Throughput  float64
	SuccessRate float64
	ErrorRate   float64
	Samples     int
}

// PeerModeDigest is one peer's latest gossip digest snapshot.
type PeerModeDigest struct {
	PeerID          int32
	UpdatedUnixNano int64
	Entries         []ModeDigest
}

const maxModeDigestEntries = 8

// ModeScore is one mode's ranking state, exported as Prometheus gauges (#1146).
type ModeScore struct {
	Mode        int
	Score       float64
	Samples     int
	LatencyNs   int64
	Throughput  float64
	ErrorRate   float64
	SuccessRate float64
}

// exportMu guards exportSnapshot: the scrape path and the controller tick run
// on different goroutines.
var (
	exportMu       sync.RWMutex
	exportSnapshot *Reorderer
	activeMode     int64 = -1
	modeSwitches   atomic.Uint64
	orderChanges   atomic.Uint64
)

// SetActiveMode publishes the mode currently applied by the controller.
func SetActiveMode(mode int) {
	exportMu.Lock()
	activeMode = int64(mode)
	exportMu.Unlock()
}

// ClearActiveMode marks no active mode.
func ClearActiveMode() {
	exportMu.Lock()
	activeMode = -1
	exportMu.Unlock()
}

// ActiveMode returns the currently applied mode, or ok=false when unset.
func ActiveMode() (mode int, ok bool) {
	exportMu.RLock()
	m := activeMode
	exportMu.RUnlock()
	if m < 0 {
		return 0, false
	}
	return int(m), true
}

// RecordModeSwitch increments the live replication-mode switch counter.
func RecordModeSwitch() { modeSwitches.Add(1) }

// ModeSwitchesTotal returns the number of controller mode switches.
func ModeSwitchesTotal() uint64 { return modeSwitches.Load() }

func recordOrderChange() { orderChanges.Add(1) }

// OrderChangesTotal returns accepted dynamic order changes.
func OrderChangesTotal() uint64 { return orderChanges.Load() }

// SetExportSnapshot publishes the active reorderer for metrics export, or nil
// when ordering is disabled. The exporter then reports nothing rather than a
// misleading zero.
func SetExportSnapshot(r *Reorderer) {
	exportMu.Lock()
	exportSnapshot = r
	exportMu.Unlock()
}

// Scores returns one entry per tracked mode, in the configured mode order so a
// scrape is stable. ok is false when no tracker is active.
func Scores() (scores []ModeScore, ok bool) {
	exportMu.RLock()
	r := exportSnapshot
	exportMu.RUnlock()
	if r == nil {
		return nil, false
	}
	modes := r.Modes()
	scores = make([]ModeScore, 0, len(modes))
	for _, mode := range modes {
		entry := ModeScore{Mode: mode}
		if st := r.Stats(mode); st != nil {
			entry.Score = st.Score
			entry.Samples = st.Samples
			entry.LatencyNs = st.LatencyNs
			entry.Throughput = st.Throughput
			entry.ErrorRate = st.ErrorRate
			entry.SuccessRate = st.SuccessRate
		}
		scores = append(scores, entry)
	}
	return scores, true
}

// ObserveDataPath records one completed data-path upload into the published
// controller tracker. It is a no-op when no tracker is published.
func ObserveDataPath(mode int, result ModeResult) {
	exportMu.RLock()
	r := exportSnapshot
	exportMu.RUnlock()
	if r == nil {
		return
	}
	r.Observe(mode, result)
}

// ActiveOrder returns the current dynamic mode order when a tracker is
// published. The returned slice is a copy; ok is false when ordering is
// unavailable.
func ActiveOrder() (order []int, ok bool) {
	exportMu.RLock()
	r := exportSnapshot
	exportMu.RUnlock()
	if r == nil {
		return nil, false
	}
	order = r.Order()
	if len(order) == 0 {
		return nil, false
	}
	return order, true
}

// LocalDigest returns this node's bounded per-mode digest from the published
// tracker for gossip publication (#1475). Entries are capped at 8.
func LocalDigest() []ModeDigest {
	scores, ok := Scores()
	if !ok {
		return nil
	}
	if len(scores) > maxModeDigestEntries {
		scores = scores[:maxModeDigestEntries]
	}
	out := make([]ModeDigest, 0, len(scores))
	for _, sc := range scores {
		out = append(out, ModeDigest{
			Mode: sc.Mode, LatencyNs: sc.LatencyNs, Throughput: sc.Throughput,
			SuccessRate: sc.SuccessRate, ErrorRate: sc.ErrorRate, Samples: sc.Samples,
		})
	}
	return out
}

// OrderForSize returns the current dynamic score order for a payload size
// bucket when a tracker is published (#1480).
func OrderForSize(size int64) []int {
	exportMu.RLock()
	r := exportSnapshot
	exportMu.RUnlock()
	if r == nil {
		return nil
	}
	return r.OrderForSize(size)
}
