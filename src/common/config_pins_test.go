package common

import (
	"errors"
	"strings"
	"syscall"
	"testing"
)

// TestGetConfig_PinsDefaultsAndPrefixes pins #1577: [pins] parses
// auto_pin_prefixes (comma-separated, "*" = all) and auto_pin_expiry_days.
func TestGetConfig_PinsDefaultsAndPrefixes(t *testing.T) {
	cases := []struct {
		name     string
		extra    string
		prefixes string
		expiry   int
	}{
		{"absent section", "", "", 0},
		{"empty prefixes", "\n[pins]\nauto_pin_expiry_days = 30\n", "", 30},
		{"single prefix", "\n[pins]\nauto_pin_prefixes = legal/\n", "legal/", 0},
		{"multiple prefixes", "\n[pins]\nauto_pin_prefixes = legal/, compliance/\nauto_pin_expiry_days = 365\n", "legal/\x00compliance/", 365},
		{"star matches all", "\n[pins]\nauto_pin_prefixes = *\n", "", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := GetConfig(writeConfigWithSections(t, tc.extra))
			if err != nil {
				t.Fatalf("load: %v", err)
			}
			if got := strings.Join(cfg.Pins.Prefixes, "\x00"); got != tc.prefixes {
				t.Fatalf("prefixes = %q, want %q", got, tc.prefixes)
			}
			if cfg.Pins.ExpiryDays != tc.expiry {
				t.Fatalf("expiry = %d, want %d", cfg.Pins.ExpiryDays, tc.expiry)
			}
		})
	}
}

func TestGetConfig_PinsInvalid(t *testing.T) {
	cases := []struct {
		name  string
		extra string
	}{
		{"negative expiry", "\n[pins]\nauto_pin_expiry_days = -1\n"},
		{"too large expiry", "\n[pins]\nauto_pin_expiry_days = 36501\n"},
		{"empty element", "\n[pins]\nauto_pin_prefixes = legal/,,other/\n"},
		{"glob inside prefix", "\n[pins]\nauto_pin_prefixes = leg*l/\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := GetConfig(writeConfigWithSections(t, tc.extra))
			if !errors.Is(err, syscall.EINVAL) {
				t.Fatalf("error must carry EINVAL, got %v", err)
			}
		})
	}
}
