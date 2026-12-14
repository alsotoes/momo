package server

import (
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
)

func cfgWithForward(base, rate, max int) common.Configuration {
	var c common.Configuration
	c.Server.ReplicationForwardTimeoutSeconds = base
	c.Server.ReplicationForwardMinRateMiB = rate
	c.Server.ReplicationForwardMaxTimeoutSeconds = max
	return c
}

func TestReplicationForwardDeadline(t *testing.T) {
	cfg := cfgWithForward(30, 10, 600)
	cases := []struct {
		size int64
		want time.Duration
	}{
		{0, 30 * time.Second},
		{100 << 20, 40 * time.Second},        // 100 MiB / 10 MiB/s = 10 s
		{1 << 30, 132400 * time.Millisecond}, // 1024/10 = 102.4 s
		{10 << 30, 600 * time.Second},        // capped
	}
	for _, tc := range cases {
		if got := replicationForwardDeadline(cfg, tc.size); got != tc.want {
			t.Fatalf("size %d: got %v want %v", tc.size, got, tc.want)
		}
	}
}

func TestReplicationForwardDeadlineScalingDisabled(t *testing.T) {
	cfg := cfgWithForward(30, 0, 600)
	if got := replicationForwardDeadline(cfg, 10<<30); got != 30*time.Second {
		t.Fatalf("disabled scaling = %v", got)
	}
}

func TestReplicationForwardDeadlineZeroConfigUsesGlobal(t *testing.T) {
	orig := replicationForwardTimeout.Load()
	replicationForwardTimeout.Store(int64(7 * time.Second))
	defer replicationForwardTimeout.Store(orig)

	if got := replicationForwardDeadline(common.Configuration{}, 1<<30); got != 7*time.Second {
		t.Fatalf("zero config = %v", got)
	}
}

func TestForwardTrackerUsesDeadline(t *testing.T) {
	tr := &forwardTracker{timeout: time.Millisecond}
	tr.add(1)
	tr.wait(NewMetricsCollector(), "f")
	if !tr.failedNow() {
		t.Fatal("tracker deadline must mark the wait failed")
	}
	tr.done()
}
