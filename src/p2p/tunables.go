package p2p

import (
	"fmt"
	"syscall"
	"time"
)

// Runtime gossip/SWIM tunable bounds (#1449). The floor prevents a busy loop
// and the ceilings keep a misconfiguration from flooding peers or delaying
// failure detection indefinitely.
const (
	MinGossipHeartbeatInterval = 10 * time.Millisecond
	MaxGossipHeartbeatInterval = 60 * time.Second
	MinGossipSuspicionTimeout  = 10 * time.Millisecond
	MaxGossipSuspicionTimeout  = 10 * time.Minute
	MinGossipPingTimeout       = 1 * time.Millisecond
	MaxGossipPingTimeout       = 1 * time.Minute
	MinGossipIndirectPingCount = 1
	MaxGossipIndirectPingCount = 10
)

// GossipTunables is the immutable runtime snapshot of the gossip/SWIM timing
// and fanout knobs (#1449). Readers load it atomically; writers replace it.
type GossipTunables struct {
	HeartbeatInterval time.Duration
	SuspicionTimeout  time.Duration
	Fanout            int
	PingTimeout       time.Duration
	IndirectPingCount int
	Version           uint64
	Source            string
}

// GossipTunablesPatch is the JSON admin-endpoint patch shape. Nil fields keep
// the current snapshot value.
type GossipTunablesPatch struct {
	HeartbeatIntervalMs *int64 `json:"heartbeat_interval_ms"`
	SuspicionTimeoutMs  *int64 `json:"suspicion_timeout_ms"`
	PingTimeoutMs       *int64 `json:"ping_timeout_ms"`
	Fanout              *int   `json:"fanout"`
	IndirectPingCount   *int   `json:"indirect_ping_count"`
}

// validate enforces bounded ranges, returning EINVAL naming the field.
func (t GossipTunables) validate() error {
	if t.HeartbeatInterval < MinGossipHeartbeatInterval || t.HeartbeatInterval > MaxGossipHeartbeatInterval {
		return fmt.Errorf("'heartbeat_interval_ms' must be in [%d, %d] ms, got %d: %w",
			MinGossipHeartbeatInterval.Milliseconds(), MaxGossipHeartbeatInterval.Milliseconds(),
			t.HeartbeatInterval.Milliseconds(), syscall.EINVAL)
	}
	if t.SuspicionTimeout < MinGossipSuspicionTimeout || t.SuspicionTimeout > MaxGossipSuspicionTimeout {
		return fmt.Errorf("'suspicion_timeout_ms' must be in [%d, %d] ms, got %d: %w",
			MinGossipSuspicionTimeout.Milliseconds(), MaxGossipSuspicionTimeout.Milliseconds(),
			t.SuspicionTimeout.Milliseconds(), syscall.EINVAL)
	}
	if t.PingTimeout < MinGossipPingTimeout || t.PingTimeout > MaxGossipPingTimeout {
		return fmt.Errorf("'ping_timeout_ms' must be in [%d, %d] ms, got %d: %w",
			MinGossipPingTimeout.Milliseconds(), MaxGossipPingTimeout.Milliseconds(),
			t.PingTimeout.Milliseconds(), syscall.EINVAL)
	}
	if t.Fanout < 0 || t.Fanout > maxGossipFanout {
		return fmt.Errorf("'fanout' must be in [0, %d], got %d: %w", maxGossipFanout, t.Fanout, syscall.EINVAL)
	}
	if t.IndirectPingCount < MinGossipIndirectPingCount || t.IndirectPingCount > MaxGossipIndirectPingCount {
		return fmt.Errorf("'indirect_ping_count' must be in [%d, %d], got %d: %w",
			MinGossipIndirectPingCount, MaxGossipIndirectPingCount, t.IndirectPingCount, syscall.EINVAL)
	}
	return nil
}

// gossipTunablesFromConfig builds the initial snapshot from boot config,
// filling zero values from the historical defaults so existing minimal test
// configurations remain valid.
func gossipTunablesFromConfig(cfg GossipConfig) GossipTunables {
	def := DefaultGossipConfig(cfg.LocalID)
	t := GossipTunables{
		HeartbeatInterval: cfg.HeartbeatInterval,
		SuspicionTimeout:  cfg.SuspicionTimeout,
		Fanout:            cfg.Fanout,
		PingTimeout:       cfg.PingTimeout,
		IndirectPingCount: cfg.IndirectPingCount,
		Version:           1,
		Source:            "config",
	}
	if t.HeartbeatInterval <= 0 {
		t.HeartbeatInterval = def.HeartbeatInterval
	}
	if t.SuspicionTimeout <= 0 {
		t.SuspicionTimeout = def.SuspicionTimeout
	}
	if t.PingTimeout <= 0 {
		t.PingTimeout = def.PingTimeout
	}
	if t.IndirectPingCount <= 0 {
		t.IndirectPingCount = def.IndirectPingCount
	}
	if t.IndirectPingCount > MaxGossipIndirectPingCount {
		t.IndirectPingCount = MaxGossipIndirectPingCount
	}
	if t.Fanout < 0 {
		t.Fanout = 0
	}
	if t.Fanout > maxGossipFanout {
		t.Fanout = maxGossipFanout
	}
	return t
}

// applyPatch returns the candidate snapshot for patch (before validation).
func (t GossipTunables) applyPatch(patch GossipTunablesPatch) GossipTunables {
	next := t
	next.Version = 0
	next.Source = ""
	if patch.HeartbeatIntervalMs != nil {
		next.HeartbeatInterval = time.Duration(*patch.HeartbeatIntervalMs) * time.Millisecond
	}
	if patch.SuspicionTimeoutMs != nil {
		next.SuspicionTimeout = time.Duration(*patch.SuspicionTimeoutMs) * time.Millisecond
	}
	if patch.PingTimeoutMs != nil {
		next.PingTimeout = time.Duration(*patch.PingTimeoutMs) * time.Millisecond
	}
	if patch.Fanout != nil {
		next.Fanout = *patch.Fanout
	}
	if patch.IndirectPingCount != nil {
		next.IndirectPingCount = *patch.IndirectPingCount
	}
	return next
}

// equalValues compares only tunable values (ignoring version/source).
func (t GossipTunables) equalValues(o GossipTunables) bool {
	return t.HeartbeatInterval == o.HeartbeatInterval &&
		t.SuspicionTimeout == o.SuspicionTimeout &&
		t.Fanout == o.Fanout &&
		t.PingTimeout == o.PingTimeout &&
		t.IndirectPingCount == o.IndirectPingCount
}
