package common

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfigString(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "momo.conf")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func TestDaemonWeightDefaultsToOne(t *testing.T) {
	cfg, err := GetConfig(writeRebalanceConfig(t, "enabled = false\n"))
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if cfg.Daemons[0].Weight != 1 || cfg.Daemons[1].Weight != 1 {
		t.Fatalf("weights = %d,%d, want 1,1", cfg.Daemons[0].Weight, cfg.Daemons[1].Weight)
	}
}

func TestDaemonWeightExplicitAndValidated(t *testing.T) {
	base := rebalanceClusterConfig()
	withWeight := strings.Replace(base, "[daemon.1]\n", "[daemon.1]\nweight = 4\n", 1)

	cfg, err := GetConfig(writeConfigString(t, withWeight))
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if cfg.Daemons[1].Weight != 4 || cfg.Daemons[0].Weight != 1 {
		t.Fatalf("weights = %d,%d, want 1,4", cfg.Daemons[0].Weight, cfg.Daemons[1].Weight)
	}

	for _, w := range []string{"weight = -1\n", "weight = 0\n"} {
		bad := strings.Replace(base, "[daemon.1]\n", "[daemon.1]\n"+w, 1)
		if _, err := GetConfig(writeConfigString(t, bad)); err == nil {
			t.Fatalf("%q must be rejected", w)
		}
	}

	drained := strings.Replace(base, "[daemon.1]\n", "[daemon.1]\ndrain = true\n", 1)
	cfg2, err := GetConfig(writeConfigString(t, drained))
	if err != nil {
		t.Fatalf("GetConfig drain: %v", err)
	}
	if !cfg2.Daemons[1].Drain {
		t.Fatal("drain flag not parsed")
	}
}
