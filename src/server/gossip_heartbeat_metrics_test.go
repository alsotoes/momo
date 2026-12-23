package server

import (
	"strings"
	"testing"

	"github.com/alsotoes/momo/src/p2p"
)

// TestGossipHeartbeatMetrics pins #1618 metric names and zero fallback.
func TestGossipHeartbeatMetrics(t *testing.T) {
	mc := NewMetricsCollector()
	mc.SetGossipHeartbeatStats(func() p2p.HeartbeatStats {
		return p2p.HeartbeatStats{Compressed: 4, Plain: 7, Rejected: 1}
	})
	out := captureMetricsOutput(mc)
	for _, want := range []string{
		"momo_gossip_heartbeat_compressed_total 4",
		"momo_gossip_heartbeat_plain_total 7",
		"momo_gossip_heartbeat_rejected_total 1",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in metrics output", want)
		}
	}

	// Without a provider the counters render as zero.
	empty := captureMetricsOutput(NewMetricsCollector())
	for _, want := range []string{
		"momo_gossip_heartbeat_compressed_total 0",
		"momo_gossip_heartbeat_plain_total 0",
		"momo_gossip_heartbeat_rejected_total 0",
	} {
		if !strings.Contains(empty, want) {
			t.Fatalf("missing %q in no-provider output", want)
		}
	}

	// A panicking provider must not break the scrape (Rule 37).
	mc.SetGossipHeartbeatStats(func() p2p.HeartbeatStats { panic("boom") })
	if got := captureMetricsOutput(mc); !strings.Contains(got, "momo_gossip_heartbeat_plain_total 0") {
		t.Fatal("panicking provider must fall back to zero counters")
	}
}
