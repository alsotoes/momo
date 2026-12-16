package server

import (
	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/metrics"
	"github.com/alsotoes/momo/src/p2p"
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
	if !rt.cfg.ReplicationOrder.NodeLocalObservation && !metrics.IsControllerNode(rt.serverId) {
		return
	}
	if !rt.sampleAllowed() {
		return
	}
	rt.orderObserver.Observe(mode, result)
}

// RecordUploadFeedback records trusted native-client PrimarySplay end-to-end
// feedback (#1474) under the data_path policy on the controller, or locally on
// non-controllers when NodeLocalObservation is enabled so gossip can forward
// the digest (#1483). Control_plane configurations silently ignore it;
// malformed feedback is rejected with EINVAL.
func (rt *daemonRuntime) RecordUploadFeedback(fb common.UploadFeedback) error {
	if err := fb.Validate(); err != nil {
		return err
	}
	if !rt.dataPathActive() {
		return nil
	}
	if !rt.cfg.ReplicationOrder.NodeLocalObservation && !metrics.IsControllerNode(rt.serverId) {
		return nil
	}
	if !rt.sampleAllowed() {
		return nil
	}
	if rt.orderObserver != nil {
		rt.orderObserver.Observe(fb.Mode, replication_order.ModeResult{
			Success: fb.Success, LatencyNs: fb.LatencyNs, Bytes: fb.Bytes, SizeBytes: fb.Bytes,
		})
	}
	return nil
}

// withGossipModeDigest wraps a load sampler so the node's bounded per-mode
// digest rides in the SWIM MsgLoad payload (#1475).
func withGossipModeDigest(base func() p2p.PeerLoad) func() p2p.PeerLoad {
	return func() p2p.PeerLoad {
		load := base()
		entries := replication_order.LocalDigest()
		if len(entries) > 8 {
			entries = entries[:8]
		}
		load.ModeDigestCount = uint8(len(entries))
		for i, e := range entries {
			load.ModeDigest[i] = p2p.ModeDigest{
				Mode: e.Mode, LatencyNs: e.LatencyNs, Throughput: e.Throughput,
				SuccessRate: e.SuccessRate, ErrorRate: e.ErrorRate, Samples: e.Samples,
			}
		}
		return load
	}
}

func peerDigestSnapshot(peers []*p2p.Peer) []replication_order.PeerModeDigest {
	out := make([]replication_order.PeerModeDigest, 0, len(peers))
	for _, peer := range peers {
		load, ok := peer.Load()
		if !ok || load.ModeDigestCount == 0 {
			continue
		}
		count := int(load.ModeDigestCount)
		entries := make([]replication_order.ModeDigest, 0, count)
		for i := 0; i < count && i < len(load.ModeDigest); i++ {
			e := load.ModeDigest[i]
			entries = append(entries, replication_order.ModeDigest{
				Mode: e.Mode, LatencyNs: e.LatencyNs, Throughput: e.Throughput,
				SuccessRate: e.SuccessRate, ErrorRate: e.ErrorRate, Samples: e.Samples,
			})
		}
		out = append(out, replication_order.PeerModeDigest{
			PeerID: peer.ID, UpdatedUnixNano: load.UpdatedUnixNano, Entries: entries,
		})
	}
	return out
}

// installPeerDigestSource publishes the gossip peer digest reader for the
// metrics controller (#1475).
func installPeerDigestSource(transport *p2p.TCPTransport) {
	if transport == nil {
		return
	}
	metrics.SetPeerDigestSource(func() []replication_order.PeerModeDigest {
		return peerDigestSnapshot(transport.Peers().All())
	})
}
