package common

import (
	"errors"
	"strings"
	"syscall"
	"testing"
)

func TestGetConfig_MetadataHintReplayDefaults(t *testing.T) {
	// A present [momofs] section without the key gets the historical 5m default.
	cfg, err := GetConfig(writeConf(t, baseConfigForMomofs()+"[momofs]\nconsistency = cached\n"))
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if cfg.Momofs.MetadataHintReplaySeconds != DefaultMetadataHintReplaySeconds {
		t.Fatalf("default replay seconds = %d, want %d", cfg.Momofs.MetadataHintReplaySeconds, DefaultMetadataHintReplaySeconds)
	}
	if DefaultMetadataHintReplaySeconds != 300 {
		t.Fatalf("historical default changed: %d", DefaultMetadataHintReplaySeconds)
	}
}

func TestGetConfig_MetadataHintReplayOverride(t *testing.T) {
	cfg, err := GetConfig(writeConf(t, baseConfigForMomofs()+"[momofs]\nmetadata_hint_replay_seconds = 60\n"))
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if cfg.Momofs.MetadataHintReplaySeconds != 60 {
		t.Fatalf("replay seconds = %d, want 60", cfg.Momofs.MetadataHintReplaySeconds)
	}
}

func TestGetConfig_MetadataHintReplayInvalid(t *testing.T) {
	cases := []struct {
		name  string
		value string
	}{
		{"below floor", "4"},
		{"above ceiling", "3601"},
		{"zero", "0"},
		{"negative", "-5"},
		{"non-integer", "fast"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := GetConfig(writeConf(t, baseConfigForMomofs()+"[momofs]\nmetadata_hint_replay_seconds = "+tc.value+"\n"))
			if err == nil {
				t.Fatal("expected config error")
			}
			if !strings.Contains(err.Error(), "metadata_hint_replay_seconds") {
				t.Fatalf("error must name the key, got %v", err)
			}
			if tc.name != "non-integer" && !errors.Is(err, syscall.EINVAL) {
				t.Fatalf("expected EINVAL, got %v", err)
			}
		})
	}
}

func TestGetConfig_MetadataTTLStillRefused(t *testing.T) {
	_, err := GetConfig(writeConf(t, baseConfigForMomofs()+"[momofs]\nmetadata_ttl = 60\n"))
	if err == nil || !errors.Is(err, syscall.ENOTSUP) {
		t.Fatalf("metadata_ttl must remain ENOTSUP, got %v", err)
	}
}

func baseConfigForMomofs() string {
	return "[global]\ndebug = true\nauth_token = " + strings.Repeat("a", 64) + "\nreplication_order = 1\npolymorphic_system = true\n\n" +
		"[metrics]\ninterval = 10\nmin_threshold = 0.1\nmax_threshold = 0.9\nfallback_interval = 30\n\n" +
		"[daemon.0]\nhost = h0\ndrive = d0\nchange_replication = c0\ndata = d0\n\n"
}
