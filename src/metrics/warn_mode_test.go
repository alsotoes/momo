package metrics

import (
	"testing"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/replication_order"
)

func TestWarnModeKeepsStaticOrder(t *testing.T) {
	tr := replication_order.NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 1.0, 1, replication_order.Weights{Latency: 1})
	reorderer := replication_order.NewReorderer(tr, 0)
	tr.Observe(common.ReplicationChain, replication_order.ModeResult{Success: true, LatencyNs: 200})
	tr.Observe(common.ReplicationSplay, replication_order.ModeResult{Success: true, LatencyNs: 50})
	c := &metricsController{
		cfg: common.Configuration{
			ReplicationOrder: common.ConfigurationReplicationOrder{Enabled: true, Mode: common.ReplicationOrderModeWarn},
			Global:           common.ConfigurationGlobal{ReplicationOrder: []int{common.ReplicationChain, common.ReplicationSplay}},
		},
		order:   []int{common.ReplicationChain, common.ReplicationSplay},
		tracker: reorderer,
	}
	c.refreshOrder()
	if c.order[0] != common.ReplicationChain {
		t.Fatalf("warn mode mutated live order: %v", c.order)
	}
	if got := reorderer.Order(); got[0] != common.ReplicationSplay {
		t.Fatalf("proposed ranking should still be computed: %v", got)
	}
}

func TestAutoModeAdoptsProposedOrder(t *testing.T) {
	tr := replication_order.NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 1.0, 1, replication_order.Weights{Latency: 1})
	reorderer := replication_order.NewReorderer(tr, 0)
	tr.Observe(common.ReplicationChain, replication_order.ModeResult{Success: true, LatencyNs: 200})
	tr.Observe(common.ReplicationSplay, replication_order.ModeResult{Success: true, LatencyNs: 50})
	c := &metricsController{
		cfg: common.Configuration{
			ReplicationOrder: common.ConfigurationReplicationOrder{Enabled: true, Mode: common.ReplicationOrderModeAuto},
			Global:           common.ConfigurationGlobal{ReplicationOrder: []int{common.ReplicationChain, common.ReplicationSplay}},
		},
		order:   []int{common.ReplicationChain, common.ReplicationSplay},
		tracker: reorderer,
	}
	c.refreshOrder()
	if c.order[0] != common.ReplicationSplay {
		t.Fatalf("auto mode should adopt order: %v", c.order)
	}
}
