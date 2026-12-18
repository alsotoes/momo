package common

import (
	"errors"
	"strings"
	"syscall"
	"testing"
)

func TestLoadServerConfig_ConnectionCapacityModel(t *testing.T) {
	cfg, err := loadServerConfig(serverSectionForTest(t, ""))
	if err != nil {
		t.Fatalf("load defaults: %v", err)
	}
	if cfg.ConnectionCapacityModel != "fixed" {
		t.Fatalf("default model = %q, want fixed", cfg.ConnectionCapacityModel)
	}

	cfg, err = loadServerConfig(serverSectionForTest(t, "connection_capacity_model = derived\n"))
	if err != nil {
		t.Fatalf("load derived: %v", err)
	}
	if cfg.ConnectionCapacityModel != "derived" {
		t.Fatalf("model = %q, want derived", cfg.ConnectionCapacityModel)
	}

	_, err = loadServerConfig(serverSectionForTest(t, "connection_capacity_model = auto\n"))
	if err == nil {
		t.Fatal("expected invalid model error")
	}
	if !errors.Is(err, syscall.EINVAL) || !strings.Contains(err.Error(), "connection_capacity_model") {
		t.Fatalf("error must name key and wrap EINVAL, got %v", err)
	}
}
