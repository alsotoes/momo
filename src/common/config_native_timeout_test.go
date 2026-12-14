package common

import (
	"testing"
	"time"
)

func TestLoadServerConfigNativeTimeouts(t *testing.T) {
	cfg, err := loadServerConfig(serverSection(t, ""))
	if err != nil {
		t.Fatalf("load defaults: %v", err)
	}
	if cfg.NativeControlTimeoutSeconds != 5 || cfg.NativeOperationTimeoutSeconds != 10 {
		t.Fatalf("defaults = %d,%d, want 5,10", cfg.NativeControlTimeoutSeconds, cfg.NativeOperationTimeoutSeconds)
	}

	cfg, err = loadServerConfig(serverSection(t, "native_control_timeout=20\nnative_operation_timeout=45\n"))
	if err != nil {
		t.Fatalf("load overrides: %v", err)
	}
	if cfg.NativeControlTimeoutSeconds != 20 || cfg.NativeOperationTimeoutSeconds != 45 {
		t.Fatalf("overrides = %d,%d", cfg.NativeControlTimeoutSeconds, cfg.NativeOperationTimeoutSeconds)
	}

	for _, body := range []string{
		"native_control_timeout=0\n",
		"native_control_timeout=-1\n",
		"native_control_timeout=abc\n",
		"native_operation_timeout=0\n",
		"native_operation_timeout=-2\n",
		"native_operation_timeout=1.5\n",
	} {
		if _, err := loadServerConfig(serverSection(t, body)); err == nil {
			t.Fatalf("%q must be rejected", body)
		}
	}
}

func TestConfigurationNativeTimeoutMethods(t *testing.T) {
	cfg := Configuration{}
	if cfg.NativeControlTimeout() != DefaultNativeControlTimeout || cfg.NativeOperationTimeout() != DefaultNativeOperationTimeout {
		t.Fatalf("defaults = %s,%s", cfg.NativeControlTimeout(), cfg.NativeOperationTimeout())
	}
	cfg.Server.NativeControlTimeoutSeconds = 3
	cfg.Server.NativeOperationTimeoutSeconds = 12
	if cfg.NativeControlTimeout() != 3*time.Second || cfg.NativeOperationTimeout() != 12*time.Second {
		t.Fatalf("configured = %s,%s", cfg.NativeControlTimeout(), cfg.NativeOperationTimeout())
	}
}
