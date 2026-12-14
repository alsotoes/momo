package server

import (
	"log"
	"time"

	"github.com/alsotoes/momo/src/common"
)

// Network deadlines used to be hardcoded (#1149 Phase 4). They are now
// configurable, but a zero value — an older config, or a test that constructs
// common.Configuration directly — keeps the historical default rather than
// producing an immediate timeout.
const (
	defaultHandshakeTimeout         = 10 * time.Second
	defaultMetadataDeadline         = 60 * time.Second
	defaultPropagationTimeout       = 11 * time.Second
	defaultMaxConcurrentConnections = 1000
	defaultHomeostasisInterval      = 10 * time.Second
)

// handshakeTimeout returns the configured handshake deadline or the default.
func handshakeTimeout(cfg common.Configuration) time.Duration {
	if cfg.Server.HandshakeTimeout > 0 {
		return time.Duration(cfg.Server.HandshakeTimeout) * time.Second
	}
	return defaultHandshakeTimeout
}

// metadataDeadline returns the configured post-handshake metadata deadline.
func metadataDeadline(cfg common.Configuration) time.Duration {
	if cfg.Server.MetadataDeadline > 0 {
		return time.Duration(cfg.Server.MetadataDeadline) * time.Second
	}
	return defaultMetadataDeadline
}

// propagationTimeout returns how long a mode broadcast waits for an ack.
func propagationTimeout(cfg common.Configuration) time.Duration {
	if cfg.Coordination.PropagationTimeout > 0 {
		return time.Duration(cfg.Coordination.PropagationTimeout) * time.Second
	}
	return defaultPropagationTimeout
}

// homeostasisInterval returns how often admission samples host pressure.
func homeostasisInterval(cfg common.Configuration) time.Duration {
	if cfg.Server.HomeostasisIntervalSeconds > 0 {
		return time.Duration(cfg.Server.HomeostasisIntervalSeconds) * time.Second
	}
	return defaultHomeostasisInterval
}

// homeostasisThresholds maps the configured watermarks into the admission
// controller's threshold set.
func homeostasisThresholds(cfg common.Configuration) HomeostasisThresholds {
	return HomeostasisThresholds{
		ModerateWater: cfg.Server.HomeostasisModerateWater,
		CriticalWater: cfg.Server.HomeostasisCriticalWater,
		ModerateLimit: cfg.Server.HomeostasisModerateLimit,
		CriticalLimit: cfg.Server.HomeostasisCriticalLimit,
	}
}

// replicationForwardDeadline sizes the forwarding wait by object size: a base
// floor plus one second per MiB at the configured minimum rate, capped so a
// stalled peer cannot block a handler forever. A zero config keeps the legacy
// global value (tests and programmatically built configurations).
func replicationForwardDeadline(cfg common.Configuration, size int64) time.Duration {
	base := time.Duration(cfg.Server.ReplicationForwardTimeoutSeconds) * time.Second
	if cfg.Server.ReplicationForwardTimeoutSeconds <= 0 {
		return forwardTimeout()
	}
	rateMiB := cfg.Server.ReplicationForwardMinRateMiB
	if size <= 0 || rateMiB <= 0 {
		return base
	}
	per := time.Duration(float64(size) / (float64(rateMiB) * float64(common.MiB)) * float64(time.Second))
	deadline := base + per
	if capDeadline := time.Duration(cfg.Server.ReplicationForwardMaxTimeoutSeconds) * time.Second; capDeadline > 0 && deadline > capDeadline {
		deadline = capDeadline
	}
	return deadline
}

// maxConcurrentConnections bounds simultaneous replication connections.
func maxConcurrentConnections(cfg common.Configuration) int {
	if cfg.Server.MaxConcurrentConnections > 0 {
		return cfg.Server.MaxConcurrentConnections
	}
	return defaultMaxConcurrentConnections
}

// deadlineSetter is the narrow communicator surface beginPhase needs.
type deadlineSetter interface {
	SetAbsoluteDeadline(t interface{}) error
	Close() error
}

// beginPhase applies an absolute deadline for one protocol phase. When the
// deadline cannot be applied the connection is closed and the function reports
// false: continuing would leave an unbounded read, which is exactly the
// slowloris condition these deadlines exist to prevent.
func beginPhase(comm deadlineSetter, remoteAddr, phase string, d time.Duration) bool {
	if err := comm.SetAbsoluteDeadline(time.Now().Add(d)); err != nil {
		log.Printf("AUDIT: Failed to set %s deadline for %s: %v", phase, common.SanitizeLog(remoteAddr), err)
		if cerr := comm.Close(); cerr != nil {
			log.Printf("AUDIT: Failed to close connection for %s: %v", common.SanitizeLog(remoteAddr), cerr)
		}
		return false
	}
	return true
}
