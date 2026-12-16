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

func (rt *daemonRuntime) dataPathActive() bool {
	return rt != nil && rt.cfg.ReplicationOrder.Enabled &&
		rt.cfg.ReplicationOrder.ObservationSource == common.ObservationSourceDataPath
}

func (rt *daemonRuntime) sampleAllowed() bool {
	n := rt.cfg.ReplicationOrder.SampleEveryN
	if n <= 1 {
		return true
	}
	c := rt.orderSampleCount.Add(1)
	return (c-1)%uint64(n) == 0
}

// observeDataPath applies the observation_source policy and controller-local
// scope before recording a completed upload. Only server-coordinated Chain and
// Splay writes are comparable here; PrimarySplay arrives through trusted
// end-to-end feedback (RecordUploadFeedback, #1474).
func (rt *daemonRuntime) observeDataPath(mode int, result replication_order.ModeResult) {
	if !rt.dataPathActive() || rt.orderObserver == nil {
		return
	}
	if mode != common.ReplicationChain && mode != common.ReplicationSplay {
		return
	}
	if !metrics.IsControllerNode(rt.serverId) || !rt.sampleAllowed() {
		return
	}
	rt.orderObserver.Observe(mode, result)
}

// RecordUploadFeedback records trusted native-client PrimarySplay end-to-end
// feedback (#1474) on the controller under the data_path policy. Non-controllers
// and control_plane configurations silently ignore it; malformed feedback is
// rejected with EINVAL.
func (rt *daemonRuntime) RecordUploadFeedback(fb common.UploadFeedback) error {
	if err := fb.Validate(); err != nil {
		return err
	}
	if !rt.dataPathActive() || !metrics.IsControllerNode(rt.serverId) || !rt.sampleAllowed() {
		return nil
	}
	if rt.orderObserver != nil {
		rt.orderObserver.Observe(fb.Mode, replication_order.ModeResult{
			Success: fb.Success, LatencyNs: fb.LatencyNs, Bytes: fb.Bytes,
		})
	}
	return nil
}
