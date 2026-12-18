package server

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
	"go.uber.org/goleak"
)

type fakeHintReplayer struct {
	calls atomic.Int32
	tick  chan struct{}
}

func (f *fakeHintReplayer) ReplayAllHints() int {
	f.calls.Add(1)
	if f.tick != nil {
		select {
		case f.tick <- struct{}{}:
		default:
		}
	}
	return 0
}

func TestHintReplayIntervalDefaultsAndBounds(t *testing.T) {
	cases := []struct {
		name string
		secs int
		want time.Duration
	}{
		{"zero uses default", 0, 5 * time.Minute},
		{"negative uses default", -3, 5 * time.Minute},
		{"below floor clamps", 1, time.Duration(common.MinMetadataHintReplaySeconds) * time.Second},
		{"configured seconds", 60, time.Minute},
		{"above ceiling clamps", 9999, time.Duration(common.MaxMetadataHintReplaySeconds) * time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := common.Configuration{Momofs: common.ConfigurationMomofs{MetadataHintReplaySeconds: tc.secs}}
			if got := hintReplayInterval(cfg); got != tc.want {
				t.Fatalf("hintReplayInterval(%d) = %v, want %v", tc.secs, got, tc.want)
			}
		})
	}
}

func TestHintReplaySweepReplaysAtInterval(t *testing.T) {
	defer goleak.VerifyNone(t)
	replayer := &fakeHintReplayer{tick: make(chan struct{}, 8)}
	ctx, cancel := context.WithCancel(context.Background())
	done := startHintReplaySweep(ctx, replayer, 10*time.Millisecond)

	deadline := time.After(2 * time.Second)
	for replayer.calls.Load() < 2 {
		select {
		case <-replayer.tick:
		case <-deadline:
			cancel()
			<-done
			t.Fatalf("sweep called ReplayAllHints %d times, want >= 2", replayer.calls.Load())
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("sweep did not exit after cancel")
	}
}

func TestHintReplaySweepNonPositiveIntervalUsesDefault(t *testing.T) {
	// Non-positive programmatic intervals resolve to five minutes, so no tick
	// fires during this short observation window.
	replayer := &fakeHintReplayer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := startHintReplaySweep(ctx, replayer, 0)
	time.Sleep(20 * time.Millisecond)
	cancel()
	<-done
	if got := replayer.calls.Load(); got != 0 {
		t.Fatalf("unexpected calls with default interval: %d", got)
	}
}
