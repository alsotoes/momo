package server

import (
	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/metrics"
	"github.com/alsotoes/momo/src/replication_order"
)

// dataPathObserver receives completed data-path upload observations when the
// controller-local data_path policy is active.
type dataPathObserver interface {
	Observe(mode int, result replication_order.ModeResult)
}

// replicationOrderDataPathObserver bridges daemonRuntime to the published
// controller tracker in the replication_order package.
type replicationOrderDataPathObserver struct{}

func (replicationOrderDataPathObserver) Observe(mode int, result replication_order.ModeResult) {
	replication_order.ObserveDataPath(mode, result)
}

// observeDataPath applies the observation_source policy and controller-local
// scope before recording a completed upload. Only server-coordinated Chain and
// Splay writes are comparable; PrimarySplay/None keep their control-plane
// observations and cross-node aggregation is deferred to #1475.
func (rt *daemonRuntime) observeDataPath(mode int, result replication_order.ModeResult) {
	if rt == nil || rt.orderObserver == nil {
		return
	}
	if !rt.cfg.ReplicationOrder.Enabled || rt.cfg.ReplicationOrder.ObservationSource != common.ObservationSourceDataPath {
		return
	}
	if mode != common.ReplicationChain && mode != common.ReplicationSplay {
		return
	}
	if !metrics.IsControllerNode(rt.serverId) {
		return
	}
	rt.orderObserver.Observe(mode, result)
}
