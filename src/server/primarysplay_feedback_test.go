package server

import (
	"errors"
	"syscall"
	"testing"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/metrics"
	"github.com/alsotoes/momo/src/replication_order"
)

func feedbackConfig(mode, source string) common.Configuration {
	return common.Configuration{
		ReplicationOrder: common.ConfigurationReplicationOrder{
			Enabled:                mode != common.ReplicationOrderModeOff,
			Mode:                   mode,
			ObservationSource:      source,
			UnmeasuredLatencyPrior: 0.5,
			SampleEveryN:           1,
		},
		Global: common.ConfigurationGlobal{
			ReplicationOrder: []int{common.ReplicationChain, common.ReplicationSplay, common.ReplicationPrimarySplay},
		},
	}
}

func validFeedback() common.UploadFeedback {
	return common.UploadFeedback{Mode: common.ReplicationPrimarySplay, Success: true, LatencyNs: 5, Bytes: 100, Replicas: 3, Acked: 3}
}

func TestRecordUploadFeedbackRecordsOnController(t *testing.T) {
	metrics.SetControllerElector(nil)
	t.Cleanup(func() { metrics.SetControllerElector(nil) })
	obs := &recordingDataPathObserver{}
	rt := &daemonRuntime{cfg: feedbackConfig(common.ReplicationOrderModeAuto, common.ObservationSourceDataPath), serverId: 0, metrics: NewMetricsCollector(), orderObserver: obs}
	if err := rt.RecordUploadFeedback(validFeedback()); err != nil {
		t.Fatalf("RecordUploadFeedback: %v", err)
	}
	if obs.count() != 1 {
		t.Fatalf("expected one observation, got %d", obs.count())
	}
	if obs.modes[0] != common.ReplicationPrimarySplay || !obs.results[0].Success || obs.results[0].Bytes != 100 || obs.results[0].LatencyNs != 5 {
		t.Fatalf("unexpected observation: %v %+v", obs.modes, obs.results)
	}

	partial := validFeedback()
	partial.Success = false
	partial.Acked = 2
	if err := rt.RecordUploadFeedback(partial); err != nil {
		t.Fatalf("partial feedback: %v", err)
	}
	if obs.count() != 2 || obs.results[1].Success {
		t.Fatalf("partial failure not recorded as failure: %+v", obs.results)
	}
}

func TestRecordUploadFeedbackRefusesUntrustedOrInactive(t *testing.T) {
	cases := []struct {
		name     string
		cfg      common.Configuration
		serverID int
	}{
		{"disabled", feedbackConfig(common.ReplicationOrderModeOff, common.ObservationSourceDataPath), 0},
		{"control plane", feedbackConfig(common.ReplicationOrderModeAuto, common.ObservationSourceControlPlane), 0},
		{"non controller", feedbackConfig(common.ReplicationOrderModeAuto, common.ObservationSourceDataPath), 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			metrics.SetControllerElector(nil)
			t.Cleanup(func() { metrics.SetControllerElector(nil) })
			obs := &recordingDataPathObserver{}
			rt := &daemonRuntime{cfg: tc.cfg, serverId: tc.serverID, metrics: NewMetricsCollector(), orderObserver: obs}
			if err := rt.RecordUploadFeedback(validFeedback()); err != nil {
				t.Fatalf("ignored feedback should not error: %v", err)
			}
			if obs.count() != 0 {
				t.Fatalf("expected no observation, got %d", obs.count())
			}
		})
	}
}

func TestRecordUploadFeedbackRejectsInvalid(t *testing.T) {
	obs := &recordingDataPathObserver{}
	rt := &daemonRuntime{cfg: feedbackConfig(common.ReplicationOrderModeAuto, common.ObservationSourceDataPath), serverId: 0, metrics: NewMetricsCollector(), orderObserver: obs}
	bad := validFeedback()
	bad.Acked = 9
	if err := rt.RecordUploadFeedback(bad); !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("expected EINVAL, got %v", err)
	}
	if obs.count() != 0 {
		t.Fatalf("invalid feedback must not record")
	}
}

func TestRecordUploadFeedbackSampling(t *testing.T) {
	obs := &recordingDataPathObserver{}
	cfg := feedbackConfig(common.ReplicationOrderModeAuto, common.ObservationSourceDataPath)
	cfg.ReplicationOrder.SampleEveryN = 2
	rt := &daemonRuntime{cfg: cfg, serverId: 0, metrics: NewMetricsCollector(), orderObserver: obs}
	for i := 0; i < 5; i++ {
		if err := rt.RecordUploadFeedback(validFeedback()); err != nil {
			t.Fatal(err)
		}
	}
	if obs.count() != 3 {
		t.Fatalf("expected 3 of 5 observations with sample_every_n=2, got %d", obs.count())
	}
}

func TestFeedbackSinkAdapterFeedsPublishedTracker(t *testing.T) {
	metrics.SetControllerElector(nil)
	t.Cleanup(func() { metrics.SetControllerElector(nil) })
	tr := replication_order.NewTracker([]int{common.ReplicationPrimarySplay}, 0.5, 1, replication_order.DefaultWeights)
	reorderer := replication_order.NewReorderer(tr, 0)
	replication_order.SetExportSnapshot(reorderer)
	t.Cleanup(func() { replication_order.SetExportSnapshot(nil) })
	rt := &daemonRuntime{cfg: feedbackConfig(common.ReplicationOrderModeAuto, common.ObservationSourceDataPath), serverId: 0, metrics: NewMetricsCollector(), orderObserver: replicationOrderDataPathObserver{}}
	if err := rt.RecordUploadFeedback(validFeedback()); err != nil {
		t.Fatal(err)
	}
	st := tr.Stats(common.ReplicationPrimarySplay)
	if st == nil || st.Samples != 1 || st.Throughput <= 0 {
		t.Fatalf("unexpected tracker stats: %+v", st)
	}
}
