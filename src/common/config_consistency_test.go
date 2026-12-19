package common

import (
	"errors"
	"syscall"
	"testing"

	"gopkg.in/ini.v1"
)

func consistencySec(t *testing.T, body string) *ini.Section {
	t.Helper()
	f := iniFile(t, "[consistency]\n"+body)
	sec, err := f.GetSection("consistency")
	if err != nil {
		t.Fatalf("GetSection: %v", err)
	}
	return sec
}

func TestConsistencyConfigDefaultsAndValid(t *testing.T) {
	c, err := loadConsistencyConfig(consistencySec(t, ""))
	if err != nil || c.ReadQuorum != "any" {
		t.Fatalf("defaults: %+v err %v", c, err)
	}
	for _, mode := range []string{"any", "quorum", "all"} {
		c, err := loadConsistencyConfig(consistencySec(t, "read_quorum="+mode+"\n"))
		if err != nil || c.ReadQuorum != mode {
			t.Fatalf("%s: %+v err %v", mode, c, err)
		}
	}
}

func TestConsistencyConfigInvalid(t *testing.T) {
	if _, err := loadConsistencyConfig(consistencySec(t, "read_quorum=sometimes\n")); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("invalid mode err=%v want EINVAL", err)
	}
}
