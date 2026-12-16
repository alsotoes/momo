package server

import (
	"bytes"
	"strings"
	"testing"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/replication_order"
)

func TestWriteReplicationOrderGaugesComponentsAndCounters(t *testing.T) {
	tr := replication_order.NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 1, 1, replication_order.DefaultWeights)
	tr.Observe(common.ReplicationChain, replication_order.ModeResult{Success: true, LatencyNs: 1000, Bytes: 100})
	r := replication_order.NewReorderer(tr, 0)
	replication_order.SetExportSnapshot(r)
	replication_order.SetActiveMode(common.ReplicationChain)
	t.Cleanup(func() {
		replication_order.SetExportSnapshot(nil)
		replication_order.ClearActiveMode()
	})
	scores, ok := replication_order.Scores()
	if !ok {
		t.Fatal("expected scores")
	}
	var buf bytes.Buffer
	writeReplicationOrderGauges(&buf, scores)
	out := buf.String()
	for _, want := range []string{
		`momo_replication_mode_latency_ns{mode="1"} 1000`,
		`momo_replication_mode_success_rate{mode="1"} 1.0000`,
		`momo_replication_mode_error_rate{mode="1"} 0.0000`,
		`momo_replication_mode_throughput_bps{mode="1"} `,
		`momo_replication_mode_active{mode="1"} 1`,
		`momo_replication_mode_rank{mode="1"} 0`,
		`momo_replication_mode_switches_total`,
		`momo_replication_order_changes_total`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in output:\n%s", want, out)
		}
	}
}
