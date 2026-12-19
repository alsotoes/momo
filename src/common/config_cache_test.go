package common

import (
	"errors"
	"syscall"
	"testing"

	"gopkg.in/ini.v1"
)

func cacheSec(t *testing.T, section, body string) *ini.Section {
	t.Helper()
	f := iniFile(t, "["+section+"]\n"+body)
	sec, err := f.GetSection(section)
	if err != nil {
		t.Fatalf("GetSection: %v", err)
	}
	return sec
}

func TestCacheConfigDefaults(t *testing.T) {
	c, err := loadCacheConfig(cacheSec(t, "cache", ""))
	if err != nil || c.Enabled || c.MaxBytes != 8<<20 || c.TTLSeconds != 60 {
		t.Fatalf("cache defaults: %+v err %v", c, err)
	}
	cc, err := loadClientCacheConfig(cacheSec(t, "client_cache", ""))
	if err != nil || cc.Enabled || cc.Dir != "" || cc.MaxBytes != 8<<20 || cc.TTLSeconds != 86400 {
		t.Fatalf("client cache defaults: %+v err %v", cc, err)
	}
}

func TestCacheConfigValid(t *testing.T) {
	c, err := loadCacheConfig(cacheSec(t, "cache", "enabled=true\nmax_bytes=1024\nttl_seconds=10\n"))
	if err != nil || !c.Enabled || c.MaxBytes != 1024 || c.TTLSeconds != 10 {
		t.Fatalf("cache valid: %+v err %v", c, err)
	}
	cc, err := loadClientCacheConfig(cacheSec(t, "client_cache", "enabled=true\ndir=/tmp/x\nmax_bytes=2048\nttl_seconds=30\n"))
	if err != nil || !cc.Enabled || cc.Dir != "/tmp/x" || cc.MaxBytes != 2048 || cc.TTLSeconds != 30 {
		t.Fatalf("client cache valid: %+v err %v", cc, err)
	}
}

func TestCacheConfigInvalid(t *testing.T) {
	bad := []string{"max_bytes=0\n", "ttl_seconds=0\n", "max_bytes=-1\n"}
	for _, body := range bad {
		if _, err := loadCacheConfig(cacheSec(t, "cache", body)); err == nil || !errors.Is(err, syscall.EINVAL) {
			t.Errorf("cache %q: want EINVAL, got %v", body, err)
		}
		if _, err := loadClientCacheConfig(cacheSec(t, "client_cache", body)); err == nil || !errors.Is(err, syscall.EINVAL) {
			t.Errorf("client_cache %q: want EINVAL, got %v", body, err)
		}
	}
}
