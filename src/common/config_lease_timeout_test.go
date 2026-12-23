package common

import (
	"errors"
	"strings"
	"syscall"
	"testing"
)

// TestGetConfig_LeaseTimeout pins #1636: [p2p] lease_timeout is now wired into
// the S3 delete lease path, accepted with bounds 1..3600 and default 10.
func TestGetConfig_LeaseTimeout(t *testing.T) {
	cases := []struct {
		name  string
		extra string
		want  int
	}{
		{"default when unset", "\n[p2p]\nenabled = true\n", 10},
		{"explicit value", "\n[p2p]\nenabled = true\nlease_timeout = 45\n", 45},
		{"lower bound", "\n[p2p]\nenabled = true\nlease_timeout = 1\n", 1},
		{"upper bound", "\n[p2p]\nenabled = true\nlease_timeout = 3600\n", 3600},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := GetConfig(writeConfigWithSections(t, tc.extra))
			if err != nil {
				t.Fatalf("load: %v", err)
			}
			if !cfg.P2P.Enabled {
				t.Fatalf("p2p must be enabled by fixture")
			}
			if cfg.P2P.LeaseTimeout != tc.want {
				t.Fatalf("LeaseTimeout = %d, want %d", cfg.P2P.LeaseTimeout, tc.want)
			}
		})
	}
}

func TestGetConfig_LeaseTimeoutInvalid(t *testing.T) {
	cases := []struct {
		name  string
		extra string
	}{
		{"zero", "\n[p2p]\nenabled = true\nlease_timeout = 0\n"},
		{"negative", "\n[p2p]\nenabled = true\nlease_timeout = -5\n"},
		{"above upper bound", "\n[p2p]\nenabled = true\nlease_timeout = 3601\n"},
		{"not an integer", "\n[p2p]\nenabled = true\nlease_timeout = soon\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := GetConfig(writeConfigWithSections(t, tc.extra))
			if err == nil {
				t.Fatalf("lease_timeout %q must fail config load", tc.name)
			}
			if !strings.Contains(err.Error(), "lease_timeout") {
				t.Fatalf("error must name lease_timeout, got %v", err)
			}
			if !errors.Is(err, syscall.EINVAL) {
				t.Fatalf("error must carry EINVAL, got %v", err)
			}
		})
	}
}
