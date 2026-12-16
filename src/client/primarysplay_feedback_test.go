package client

import (
	"errors"
	"testing"
	"time"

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

func TestSendUploadFeedbackTargetDialError(t *testing.T) {
	dial := func(string) (transport.Communicator, error) { return nil, errors.New("dial fail") }
	sendUploadFeedbackToTarget(dial, "a:1", "tok", 123, common.UploadFeedback{Mode: common.ReplicationPrimarySplay, Success: true, LatencyNs: 1, Replicas: 1, Acked: 1})
}

func TestSendUploadFeedbackToTargetSkipsNonSenderAndLogsError(t *testing.T) {
	plain := &plainComm{}
	dial := func(string) (transport.Communicator, error) { return plain, nil }
	sendUploadFeedbackToTarget(dial, "a:1", "tok", 1, common.UploadFeedback{Mode: common.ReplicationPrimarySplay, Success: true, LatencyNs: 1, Replicas: 1, Acked: 1})

	errc := &fakeFeedbackComm{err: errors.New("denied")}
	dial = func(string) (transport.Communicator, error) { return errc, nil }
	sendUploadFeedbackToTarget(dial, "a:1", "tok", 1, common.UploadFeedback{Mode: common.ReplicationPrimarySplay, Success: true, LatencyNs: 1, Replicas: 1, Acked: 1})
	if errc.got == nil {
		t.Fatal("expected attempt to sender")
	}
}

func TestSendPrimarySplayFeedbackBuildsPayload(t *testing.T) {
	c := &fakeFeedbackComm{}
	dialed := []string{}
	dial := func(addr string) (transport.Communicator, error) { dialed = append(dialed, addr); return c, nil }
	sendPrimarySplayFeedback(dial, "a:1", "tok", 99, primarySplaySummary{
		start: time.Now().Add(-time.Millisecond), size: 42, acked: 2, replicas: 3,
	})
	if len(dialed) != 1 || dialed[0] != "a:1" {
		t.Fatalf("feedback must dial only target, got %v", dialed)
	}
	if c.got == nil {
		t.Fatal("feedback not sent")
	}
	fb := *c.got
	if fb.Mode != common.ReplicationPrimarySplay || fb.Success || fb.Bytes != 42 || fb.Acked != 2 || fb.Replicas != 3 || fb.LatencyNs <= 0 {
		t.Fatalf("unexpected feedback: %+v", fb)
	}
}

type plainComm struct{ transport.Communicator }

func (p *plainComm) Close() error { return nil }
