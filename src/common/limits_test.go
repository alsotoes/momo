package common

import (
	"strconv"
	"testing"

	"gopkg.in/ini.v1"
)

func TestResolveObjectLimitsDefaults(t *testing.T) {
	l := ResolveObjectLimits(0)
	if l.MaxObject != DefaultMaxObjectSize {
		t.Fatalf("max object = %d, want default %d", l.MaxObject, DefaultMaxObjectSize)
	}
	if l.MaxSinglePut != Min64(DefaultMaxObjectSize, MaxSinglePutSize) {
		t.Fatalf("single put = %d", l.MaxSinglePut)
	}
	if l.MaxPart != Min64(DefaultMaxObjectSize, MaxPartSize) {
		t.Fatalf("part = %d", l.MaxPart)
	}
}

func TestResolveObjectLimitsCeilingAndCaps(t *testing.T) {
	l := ResolveObjectLimits(20 * GiB)
	if l.MaxObject != 20*GiB || l.MaxSinglePut != MaxSinglePutSize || l.MaxPart != MaxPartSize {
		t.Fatalf("limits = %+v", l)
	}

	huge := ResolveObjectLimits(MaxObjectSizeCeiling + 1)
	if huge.MaxObject != MaxObjectSizeCeiling {
		t.Fatalf("ceiling not applied: %d", huge.MaxObject)
	}

	small := ResolveObjectLimits(2 * MiB)
	if small.MaxSinglePut != 2*MiB || small.MaxPart != 2*MiB {
		t.Fatalf("small limits not capped to object size: %+v", small)
	}
}

func storageSection(t *testing.T, body string) *ini.Section {
	t.Helper()
	f := iniFile(t, "[storage]\n"+body)
	sec, err := f.GetSection("storage")
	if err != nil {
		t.Fatalf("GetSection: %v", err)
	}
	return sec
}

func itoa64(v int64) string { return strconv.FormatInt(v, 10) }

func TestLoadStorageMaxObjectSize(t *testing.T) {
	cfg, err := loadStorageConfig(storageSection(t, ""))
	if err != nil {
		t.Fatalf("defaults: %v", err)
	}
	if cfg.MaxObjectSize != DefaultMaxObjectSize {
		t.Fatalf("default max = %d", cfg.MaxObjectSize)
	}

	cfg, err = loadStorageConfig(storageSection(t, "max_object_size=21474836480\n"))
	if err != nil {
		t.Fatalf("override: %v", err)
	}
	if cfg.MaxObjectSize != 20*GiB {
		t.Fatalf("override max = %d", cfg.MaxObjectSize)
	}

	for _, body := range []string{"max_object_size=0\n", "max_object_size=-1\n", "max_object_size=" + itoa64(MaxObjectSizeCeiling+1) + "\n"} {
		if _, err := loadStorageConfig(storageSection(t, body)); err == nil {
			t.Fatalf("%q must be rejected", body)
		}
	}
}
