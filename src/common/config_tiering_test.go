package common

import (
	"strings"
	"testing"
)

func TestTieringConfigAndDaemonTier(t *testing.T) {
	base := rebalanceClusterConfig()
	good := strings.Replace(base, "[daemon.1]\n", "[daemon.1]\ntier = hot\n", 1)
	good += "\n[tiering]\nenabled = true\npreferred_tier = hot\n"
	cfg, err := GetConfig(writeConfigString(t, good))
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if cfg.Daemons[1].Tier != "hot" || !cfg.Tiering.Enabled || cfg.Tiering.PreferredTier != "hot" {
		t.Fatalf("tiering cfg=%+v daemon=%+v", cfg.Tiering, cfg.Daemons[1].Tier)
	}
	badTier := strings.Replace(base, "[daemon.1]\n", "[daemon.1]\ntier = magnetic\n", 1)
	if _, err := GetConfig(writeConfigString(t, badTier)); err == nil {
		t.Fatal("invalid daemon tier must fail")
	}
	for _, body := range []string{
		"\n[tiering]\nenabled = true\npreferred_tier = warmup\n",
		"\n[tiering]\nenabled = true\n",
	} {
		if _, err := GetConfig(writeConfigString(t, base+body)); err == nil {
			t.Fatalf("invalid tiering section must fail: %q", body)
		}
	}
}
