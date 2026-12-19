package common

import (
	"errors"
	"syscall"
	"testing"

	"gopkg.in/ini.v1"
)

func storageSec(t *testing.T, body string) *ini.Section {
	t.Helper()
	f := iniFile(t, "[storage]\n"+body)
	sec, err := f.GetSection("storage")
	if err != nil {
		t.Fatalf("GetSection: %v", err)
	}
	return sec
}

func TestStorageCompressionConfigDefaultsAndValid(t *testing.T) {
	cfg, err := loadStorageConfig(storageSec(t, ""))
	if err != nil || cfg.Compression != "none" || cfg.CompressionLevel != 5 || cfg.CompressionMinSize != 1024 {
		t.Fatalf("defaults: %+v err %v", cfg, err)
	}
	cfg, err = loadStorageConfig(storageSec(t, "compression=gzip\ncompression_level=9\ncompression_min_size=64\n"))
	if err != nil || cfg.Compression != "gzip" || cfg.CompressionLevel != 9 || cfg.CompressionMinSize != 64 {
		t.Fatalf("valid: %+v err %v", cfg, err)
	}
}

func TestStorageCompressionConfigInvalid(t *testing.T) {
	cases := []string{
		"compression=lz4\n",
		"compression_level=0\n",
		"compression_level=10\n",
		"compression_min_size=0\n",
		"compression_min_size=-5\n",
	}
	for _, body := range cases {
		if _, err := loadStorageConfig(storageSec(t, body)); err == nil || !errors.Is(err, syscall.EINVAL) {
			t.Errorf("%q: got %v, want EINVAL", body, err)
		}
	}
}
