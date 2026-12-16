package client

import (
	"errors"
	"testing"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/transport"
)

type fakeFeedbackComm struct {
	transport.Communicator
	got *common.UploadFeedback
	err error
}

func (f *fakeFeedbackComm) SendUploadFeedback(_ string, _ int64, fb common.UploadFeedback) error {
	f.got = &fb
	return f.err
}

func (f *fakeFeedbackComm) Close() error { return nil }

func TestShouldReportPrimarySplayFeedback(t *testing.T) {
	cfg := common.Configuration{ReplicationOrder: common.ConfigurationReplicationOrder{Enabled: true, Mode: common.ReplicationOrderModeAuto, ObservationSource: common.ObservationSourceDataPath}}
	if !shouldReportPrimarySplayFeedback(cfg, common.ReplicationPrimarySplay, 3) {
		t.Fatal("expected feedback for PrimarySplay data_path")
	}
	if shouldReportPrimarySplayFeedback(cfg, common.ReplicationChain, 3) {
		t.Fatal("Chain uses server-side observation")
	}
	if shouldReportPrimarySplayFeedback(cfg, common.ReplicationPrimarySplay, 0) {
		t.Fatal("no replicas means no feedback")
	}
	cfg.ReplicationOrder.Enabled = false
	if shouldReportPrimarySplayFeedback(cfg, common.ReplicationPrimarySplay, 3) {
		t.Fatal("disabled ordering must not send feedback")
	}
	cfg.ReplicationOrder.Enabled = true
	cfg.ReplicationOrder.ObservationSource = common.ObservationSourceControlPlane
	if shouldReportPrimarySplayFeedback(cfg, common.ReplicationPrimarySplay, 3) {
		t.Fatal("control_plane must not send feedback")
	}
}

func TestSendUploadFeedbackToDaemons(t *testing.T) {
	cfg := common.Configuration{Daemons: []*common.Daemon{{Host: "a:1"}, {Host: "b:2"}}}
	fb := common.UploadFeedback{Mode: common.ReplicationPrimarySplay, Success: false, LatencyNs: 10, Bytes: 5, Replicas: 3, Acked: 2}
	comms := map[string]*fakeFeedbackComm{}
	dial := func(addr string) (transport.Communicator, error) {
		if addr == "b:2" {
			return nil, errors.New("dial fail")
		}
		c := &fakeFeedbackComm{}
		comms[addr] = c
		return c, nil
	}
	sendUploadFeedbackToDaemons(cfg, dial, "tok", 123, fb)
	if comms["a:1"] == nil || comms["a:1"].got == nil || *comms["a:1"].got != fb {
		t.Fatalf("feedback not sent to a:1: %+v", comms)
	}
}
