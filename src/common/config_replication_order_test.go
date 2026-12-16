package common

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestGetConfig_ReplicationOrderDefaultsObservationSettings(t *testing.T) {
	content := validConfig + "\n[replication_order]\nenabled = true\n"
	tmpfile := filepath.Join(t.TempDir(), "momo.conf")
	if err := os.WriteFile(tmpfile, []byte(content), 0666); err != nil {
		t.Fatal(err)
	}
	cfg, err := GetConfig(tmpfile)
	if err != nil {
		t.Fatalf("GetConfig failed: %v", err)
	}
	ro := cfg.ReplicationOrder
	if ro.ObservationSource != ObservationSourceControlPlane {
		t.Errorf("expected default observation_source %q, got %q", ObservationSourceControlPlane, ro.ObservationSource)
	}
	if ro.UnmeasuredLatencyPrior != 0.5 {
		t.Errorf("expected default unmeasured_latency_prior 0.5, got %v", ro.UnmeasuredLatencyPrior)
	}
}

func TestGetConfig_ReplicationOrderObservationSettingsOverride(t *testing.T) {
	content := validConfig + "\n[replication_order]\nenabled = true\nobservation_source = data_path\nunmeasured_latency_prior = 0.25\n"
	tmpfile := filepath.Join(t.TempDir(), "momo.conf")
	if err := os.WriteFile(tmpfile, []byte(content), 0666); err != nil {
		t.Fatal(err)
	}
	cfg, err := GetConfig(tmpfile)
	if err != nil {
		t.Fatalf("GetConfig failed: %v", err)
	}
	ro := cfg.ReplicationOrder
	if ro.ObservationSource != ObservationSourceDataPath {
		t.Errorf("expected observation_source data_path, got %q", ro.ObservationSource)
	}
	if ro.UnmeasuredLatencyPrior != 0.25 {
		t.Errorf("expected prior 0.25, got %v", ro.UnmeasuredLatencyPrior)
	}
}

func TestGetConfig_ReplicationOrderInvalidObservationSettings(t *testing.T) {
	cases := []struct {
		name    string
		extra   string
		wantKey string
	}{
		{name: "unknown observation source", extra: "observation_source = both\n", wantKey: "observation_source"},
		{name: "prior above one", extra: "unmeasured_latency_prior = 1.1\n", wantKey: "unmeasured_latency_prior"},
		{name: "prior below zero", extra: "unmeasured_latency_prior = -0.1\n", wantKey: "unmeasured_latency_prior"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			content := validConfig + "\n[replication_order]\nenabled = true\n" + tc.extra
			tmpfile := filepath.Join(t.TempDir(), "momo.conf")
			if err := os.WriteFile(tmpfile, []byte(content), 0666); err != nil {
				t.Fatal(err)
			}
			_, err := GetConfig(tmpfile)
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tc.wantKey) || !errors.Is(err, syscall.EINVAL) {
				t.Fatalf("expected EINVAL mentioning %s, got %v", tc.wantKey, err)
			}
		})
	}
}
