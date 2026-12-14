package common

import "testing"

func TestLoadServerConfigForwardDeadline(t *testing.T) {
	cfg, err := loadServerConfig(serverSection(t, ""))
	if err != nil {
		t.Fatalf("defaults: %v", err)
	}
	if cfg.ReplicationForwardTimeoutSeconds != 30 || cfg.ReplicationForwardMinRateMiB != 10 || cfg.ReplicationForwardMaxTimeoutSeconds != 600 {
		t.Fatalf("defaults = %+v", cfg)
	}

	cfg, err = loadServerConfig(serverSection(t, "replication_forward_timeout=45\nreplication_forward_min_rate=5\nreplication_forward_max_timeout=900\n"))
	if err != nil {
		t.Fatalf("override: %v", err)
	}
	if cfg.ReplicationForwardTimeoutSeconds != 45 || cfg.ReplicationForwardMinRateMiB != 5 || cfg.ReplicationForwardMaxTimeoutSeconds != 900 {
		t.Fatalf("override = %+v", cfg)
	}

	bad := []string{
		"replication_forward_timeout=0\n",
		"replication_forward_min_rate=-1\n",
		"replication_forward_max_timeout=20\nreplication_forward_timeout=30\n",
	}
	for _, body := range bad {
		if _, err := loadServerConfig(serverSection(t, body)); err == nil {
			t.Fatalf("%q must be rejected", body)
		}
	}
}
