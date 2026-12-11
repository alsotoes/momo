package common

import (
	"testing"
	"time"
)

func TestLoadServerConfigDialTimeouts(t *testing.T) {
	cfg, err := loadServerConfig(serverSection(t, ""))
	if err != nil {
		t.Fatalf("load defaults: %v", err)
	}
	if cfg.DialTimeoutSeconds != 10 || cfg.IdleTimeoutSeconds != 30 {
		t.Fatalf("defaults = %d,%d, want 10,30", cfg.DialTimeoutSeconds, cfg.IdleTimeoutSeconds)
	}

	cfg, err = loadServerConfig(serverSection(t, "dial_timeout=3\nidle_timeout=45\n"))
	if err != nil {
		t.Fatalf("load overrides: %v", err)
	}
	if cfg.DialTimeoutSeconds != 3 || cfg.IdleTimeoutSeconds != 45 {
		t.Fatalf("overrides = %d,%d", cfg.DialTimeoutSeconds, cfg.IdleTimeoutSeconds)
	}

	for _, body := range []string{"dial_timeout=0\n", "idle_timeout=0\n"} {
		if _, err := loadServerConfig(serverSection(t, body)); err == nil {
			t.Fatalf("%q must be rejected", body)
		}
	}
}

func TestConfigurationTimeoutMethods(t *testing.T) {
	cfg := Configuration{}
	if cfg.DialTimeout() != DefaultDialTimeout || cfg.IdleTimeout() != DefaultIdleTimeout {
		t.Fatalf("defaults = %s,%s", cfg.DialTimeout(), cfg.IdleTimeout())
	}
	cfg.Server.DialTimeoutSeconds = 2
	cfg.Server.IdleTimeoutSeconds = 7
	if cfg.DialTimeout() != 2*time.Second || cfg.IdleTimeout() != 7*time.Second {
		t.Fatalf("configured = %s,%s", cfg.DialTimeout(), cfg.IdleTimeout())
	}
}
