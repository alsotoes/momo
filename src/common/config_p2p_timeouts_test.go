package common

import (
	"testing"

	"gopkg.in/ini.v1"
)

func p2pSection(t *testing.T, body string) *ini.Section {
	t.Helper()
	f := iniFile(t, "[p2p]\n"+body)
	sec, err := f.GetSection("p2p")
	if err != nil {
		t.Fatalf("GetSection: %v", err)
	}
	return sec
}

func TestLoadP2PTransportTimeouts(t *testing.T) {
	cfg, err := loadP2PConfig(p2pSection(t, ""))
	if err != nil {
		t.Fatalf("defaults: %v", err)
	}
	if cfg.WriteTimeout != 5 || cfg.ReadTimeout != 30 {
		t.Fatalf("defaults = %d,%d", cfg.WriteTimeout, cfg.ReadTimeout)
	}

	cfg, err = loadP2PConfig(p2pSection(t, "write_timeout=12\nread_timeout=90\n"))
	if err != nil {
		t.Fatalf("override: %v", err)
	}
	if cfg.WriteTimeout != 12 || cfg.ReadTimeout != 90 {
		t.Fatalf("override = %d,%d", cfg.WriteTimeout, cfg.ReadTimeout)
	}

	for _, body := range []string{"write_timeout=0\n", "read_timeout=-1\n"} {
		if _, err := loadP2PConfig(p2pSection(t, body)); err == nil {
			t.Fatalf("%q must be rejected", body)
		}
	}
}
