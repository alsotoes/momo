package common

import (
	"testing"
	"time"

	"gopkg.in/ini.v1"
)

func s3Section(t *testing.T, body string) *ini.Section {
	t.Helper()
	f := iniFile(t, "[s3]\n"+body)
	sec, err := f.GetSection("s3")
	if err != nil {
		t.Fatalf("GetSection: %v", err)
	}
	return sec
}

func TestLoadS3ConfigReadHeaderTimeout(t *testing.T) {
	cfg, err := loadS3Config(s3Section(t, ""))
	if err != nil {
		t.Fatalf("defaults: %v", err)
	}
	if cfg.ReadHeaderTimeoutSeconds != 10 {
		t.Fatalf("default read_header_timeout = %d, want 10", cfg.ReadHeaderTimeoutSeconds)
	}
	for _, body := range []string{"read_header_timeout=1\n", "read_header_timeout=25\n", "read_header_timeout=60\n"} {
		cfg, err = loadS3Config(s3Section(t, body))
		if err != nil {
			t.Fatalf("%q: %v", body, err)
		}
	}
	cfg, err = loadS3Config(s3Section(t, "read_header_timeout=25\n"))
	if err != nil || cfg.ReadHeaderTimeoutSeconds != 25 {
		t.Fatalf("override = %d, err=%v", cfg.ReadHeaderTimeoutSeconds, err)
	}
	for _, body := range []string{
		"read_header_timeout=0\n",
		"read_header_timeout=-1\n",
		"read_header_timeout=61\n",
		"read_header_timeout=abc\n",
		"read_header_timeout=1.5\n",
	} {
		if _, err := loadS3Config(s3Section(t, body)); err == nil {
			t.Fatalf("%q must be rejected", body)
		}
	}
}

func TestLoadServerConfigQUICAcceptTimeout(t *testing.T) {
	cfg, err := loadServerConfig(serverSection(t, ""))
	if err != nil {
		t.Fatalf("defaults: %v", err)
	}
	if cfg.QUICAcceptTimeoutSeconds != 30 {
		t.Fatalf("default quic_accept_timeout = %d, want 30", cfg.QUICAcceptTimeoutSeconds)
	}
	for _, body := range []string{"quic_accept_timeout=1\n", "quic_accept_timeout=45\n", "quic_accept_timeout=300\n"} {
		if _, err := loadServerConfig(serverSection(t, body)); err != nil {
			t.Fatalf("%q: %v", body, err)
		}
	}
	cfg, err = loadServerConfig(serverSection(t, "quic_accept_timeout=45\n"))
	if err != nil || cfg.QUICAcceptTimeoutSeconds != 45 {
		t.Fatalf("override = %d, err=%v", cfg.QUICAcceptTimeoutSeconds, err)
	}
	for _, body := range []string{
		"quic_accept_timeout=0\n",
		"quic_accept_timeout=-1\n",
		"quic_accept_timeout=301\n",
		"quic_accept_timeout=abc\n",
		"quic_accept_timeout=1.5\n",
	} {
		if _, err := loadServerConfig(serverSection(t, body)); err == nil {
			t.Fatalf("%q must be rejected", body)
		}
	}
}

func TestConfigurationS3AndQUICTimeoutMethods(t *testing.T) {
	var cfg Configuration
	if cfg.S3ReadHeaderTimeout() != DefaultS3ReadHeaderTimeout {
		t.Fatalf("default S3 header timeout = %s", cfg.S3ReadHeaderTimeout())
	}
	if cfg.QUICAcceptTimeout() != DefaultQUICAcceptTimeout {
		t.Fatalf("default QUIC accept timeout = %s", cfg.QUICAcceptTimeout())
	}
	cfg.S3.ReadHeaderTimeoutSeconds = 3
	cfg.Server.QUICAcceptTimeoutSeconds = 12
	if cfg.S3ReadHeaderTimeout() != 3*time.Second || cfg.QUICAcceptTimeout() != 12*time.Second {
		t.Fatalf("configured = %s,%s", cfg.S3ReadHeaderTimeout(), cfg.QUICAcceptTimeout())
	}
}
