package server

import (
	"context"
	"log"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
)

const (
	// MinConcurrentConnections is the absolute floor for connection concurrency.
	MinConcurrentConnections = 32
	// MaxConcurrentConnections is the upper safety bound on bare-metal systems.
	MaxConcurrentConnections = 10000
	// DefaultConcurrentLimit is the fallback when environment probing fails.
	DefaultConcurrentLimit = 1000
	// EstimatedPerConnRAMBytes is the historical fixed per-connection estimate.
	EstimatedPerConnRAMBytes = 4 * 1024 * 1024 // 4 MiB

	// ConnectionCapacityModelFixed preserves the historical 4 MiB estimate.
	ConnectionCapacityModelFixed = "fixed"
	// ConnectionCapacityModelDerived opts into the buffer-derived estimate (#1448).
	ConnectionCapacityModelDerived = "derived"

	// Derived per-connection memory coefficients (#1448). They mirror the
	// actual bounded buffers in the request path: S3 request head (64 KiB
	// LimitedConnReader), throttled streaming chunk (64 KiB), network/bufio
	// allowance (128 KiB), goroutine stack allowance (32 KiB), and
	// per-connection metadata overhead (128 KiB).
	derivedS3RequestHeadBytes   = 64 << 10
	derivedStreamingChunkBytes  = 64 << 10
	derivedNetworkBufferBytes   = 128 << 10
	derivedGoroutineStackBytes  = 32 << 10
	derivedPerConnOverheadBytes = 128 << 10
	derivedSafetyFactor         = 4
	MinDerivedPerConnRAMBytes   = 512 << 10
	MaxDerivedPerConnRAMBytes   = 16 << 20
)

// capacityHostInputs are the observed host constraints the capacity model uses.
type capacityHostInputs struct {
	FDLimit        int
	UsableRAMBytes int64
}

// ConnectionCapacityInfo is the admission-capacity probe result and basis
// exposed via telemetry (#1448).
type ConnectionCapacityInfo struct {
	Model                    string `json:"model"`
	Capacity                 int    `json:"capacity"`
	CurrentLimit             int    `json:"current_limit"`
	Active                   int    `json:"active"`
	EstimatedPerConnRAMBytes int64  `json:"estimated_per_conn_ram_bytes"`
	UsableRAMBytes           int64  `json:"usable_ram_bytes"`
	FDCeiling                int    `json:"fd_ceiling"`
	RAMCeiling               int    `json:"ram_ceiling"`
	MinClamp                 int    `json:"min_clamp"`
	MaxClamp                 int    `json:"max_clamp"`
	BindingConstraint        string `json:"binding_constraint"`
	ReplicationLimit         int    `json:"replication_limit"`
}

// derivedPerConnRAMBytes computes the buffer-based per-connection estimate
// with the configured safety factor, clamped to its explicit bounds.
func derivedPerConnRAMBytes() int64 {
	raw := int64(derivedS3RequestHeadBytes+derivedStreamingChunkBytes+derivedNetworkBufferBytes+
		derivedGoroutineStackBytes+derivedPerConnOverheadBytes) * derivedSafetyFactor
	if raw < MinDerivedPerConnRAMBytes {
		return MinDerivedPerConnRAMBytes
	}
	if raw > MaxDerivedPerConnRAMBytes {
		return MaxDerivedPerConnRAMBytes
	}
	return raw
}

// sizeConnectionCapacity is the pure capacity model (#1448): min(FD ceiling,
// RAM ceiling) clamped to [Min, Max], with the binding constraint recorded.
// "fixed" preserves the historical 4 MiB estimate; "derived" uses the
// buffer-based estimate. Any other model falls back to fixed.
func sizeConnectionCapacity(model string, inputs capacityHostInputs, replicationLimit int) ConnectionCapacityInfo {
	if model != ConnectionCapacityModelDerived {
		model = ConnectionCapacityModelFixed
	}
	if inputs.FDLimit <= 0 {
		inputs.FDLimit = 1024
	}
	if inputs.UsableRAMBytes <= 0 {
		inputs.UsableRAMBytes = 4 << 30
	}
	estimate := int64(EstimatedPerConnRAMBytes)
	if model == ConnectionCapacityModelDerived {
		estimate = derivedPerConnRAMBytes()
	}
	if replicationLimit <= 0 {
		replicationLimit = defaultMaxConcurrentConnections
	}

	rawFD := inputs.FDLimit / 4
	rawRAM := int(inputs.UsableRAMBytes / estimate)
	minRaw := rawFD
	binding := "fd"
	if rawRAM < rawFD {
		minRaw = rawRAM
		binding = "ram"
	}

	fdCeiling := rawFD
	if fdCeiling < MinConcurrentConnections {
		fdCeiling = MinConcurrentConnections
	}
	ramCeiling := rawRAM
	if ramCeiling < MinConcurrentConnections {
		ramCeiling = MinConcurrentConnections
	}
	capLimit := fdCeiling
	if ramCeiling < capLimit {
		capLimit = ramCeiling
	}
	if minRaw < MinConcurrentConnections {
		capLimit = MinConcurrentConnections
		binding = "min_clamp"
	} else if minRaw > MaxConcurrentConnections {
		capLimit = MaxConcurrentConnections
		binding = "max_clamp"
	}

	return ConnectionCapacityInfo{
		Model:                    model,
		Capacity:                 capLimit,
		CurrentLimit:             capLimit,
		EstimatedPerConnRAMBytes: estimate,
		UsableRAMBytes:           inputs.UsableRAMBytes,
		FDCeiling:                fdCeiling,
		RAMCeiling:               ramCeiling,
		MinClamp:                 MinConcurrentConnections,
		MaxClamp:                 MaxConcurrentConnections,
		BindingConstraint:        binding,
		ReplicationLimit:         replicationLimit,
	}
}

// AdaptiveConcurrencyController defines the compile-time Go interface seam (Rule 74)
// for epigenetic environment probing and homeostatic connection admission control.
type AdaptiveConcurrencyController interface {
	// AcquireSlot requests a connection slot. It blocks until a slot is available
	// or ctx is canceled. Returns true if acquired, false if canceled or throttled.
	AcquireSlot(ctx context.Context) bool

	// ReleaseSlot releases a previously acquired connection slot.
	ReleaseSlot()

	// Capacity returns the calculated maximum connection ceiling from epigenetic probing.
	Capacity() int

	// CurrentLimit returns the dynamically adjusted admission limit under load.
	CurrentLimit() int

	// Active returns the number of currently active connection slots.
	Active() int

	// UpdateMetrics adjusts the dynamic admission limit homeostatically based on host load.
	UpdateMetrics(cpuPercent, memUsedPercent float64)
}

// HomeostasisThresholds controls the admission controller's load-shedding
// watermarks (percent CPU/memory) and the resulting admission limits (percent
// of capacity). Zero values fall back to DefaultHomeostasisThresholds.
type HomeostasisThresholds struct {
	ModerateWater int
	CriticalWater int
	ModerateLimit int
	CriticalLimit int
}

// DefaultHomeostasisThresholds preserves the historical 80/90 -> 50%/25%.
func DefaultHomeostasisThresholds() HomeostasisThresholds {
	return HomeostasisThresholds{ModerateWater: 80, CriticalWater: 90, ModerateLimit: 50, CriticalLimit: 25}
}

// valid reports whether the thresholds are ordered and within range.
func (h HomeostasisThresholds) valid() bool {
	return h.ModerateWater > 0 && h.CriticalWater > h.ModerateWater && h.CriticalWater <= 100 &&
		h.ModerateLimit > 0 && h.ModerateLimit <= 100 &&
		h.CriticalLimit > 0 && h.CriticalLimit <= h.ModerateLimit
}

// normalize replaces invalid thresholds with the defaults.
func (h HomeostasisThresholds) normalize() HomeostasisThresholds {
	if !h.valid() {
		return DefaultHomeostasisThresholds()
	}
	return h
}

// epigeneticController implements AdaptiveConcurrencyController.
type epigeneticController struct {
	capacity     int
	currentLimit atomic.Int64
	active       atomic.Int64
	sem          chan struct{}
	thresholds   HomeostasisThresholds
	info         ConnectionCapacityInfo
}

// NewAdaptiveConcurrencyController probes the host environment on startup and returns
// an initialized AdaptiveConcurrencyController with the historical fixed model.
func NewAdaptiveConcurrencyController(thresholds ...HomeostasisThresholds) AdaptiveConcurrencyController {
	return NewAdaptiveConcurrencyControllerFromConfig(common.Configuration{}, thresholds...)
}

// NewAdaptiveConcurrencyControllerFromConfig sizes admission capacity using
// the configured [server] connection_capacity_model (#1448). An absent model
// keeps the historical "fixed" 4 MiB estimate.
func NewAdaptiveConcurrencyControllerFromConfig(cfg common.Configuration, thresholds ...HomeostasisThresholds) AdaptiveConcurrencyController {
	info := sizeConnectionCapacity(cfg.Server.ConnectionCapacityModel, probeCapacityHostInputs(), maxConcurrentConnections(cfg))
	return newControllerWithCapacityInfo(info, thresholds...)
}

// NewAdaptiveConcurrencyControllerWithCapacity creates a controller with an explicit
// capacity for testing and isolated simulation.
func NewAdaptiveConcurrencyControllerWithCapacity(capLimit int, thresholds ...HomeostasisThresholds) AdaptiveConcurrencyController {
	if capLimit < 1 {
		capLimit = 1
	}
	info := ConnectionCapacityInfo{
		Model:                    ConnectionCapacityModelFixed,
		Capacity:                 capLimit,
		CurrentLimit:             capLimit,
		EstimatedPerConnRAMBytes: EstimatedPerConnRAMBytes,
		MinClamp:                 MinConcurrentConnections,
		MaxClamp:                 MaxConcurrentConnections,
		BindingConstraint:        "explicit",
		ReplicationLimit:         defaultMaxConcurrentConnections,
	}
	return newControllerWithCapacityInfo(info, thresholds...)
}

func newControllerWithCapacityInfo(info ConnectionCapacityInfo, thresholds ...HomeostasisThresholds) *epigeneticController {
	if info.Capacity < 1 {
		info.Capacity = 1
	}
	th := DefaultHomeostasisThresholds()
	if len(thresholds) > 0 {
		th = thresholds[0].normalize()
	}
	ctrl := &epigeneticController{
		capacity:   info.Capacity,
		sem:        make(chan struct{}, info.Capacity),
		thresholds: th,
		info:       info,
	}
	ctrl.currentLimit.Store(int64(info.Capacity))
	return ctrl
}

// CapacitySnapshot returns the probe basis plus live admission state. It only
// reads atomics and immutable fields, so scrape-time access is lock-free.
func (c *epigeneticController) CapacitySnapshot() ConnectionCapacityInfo {
	snap := c.info
	snap.Capacity = c.capacity
	snap.CurrentLimit = int(c.currentLimit.Load())
	snap.Active = int(c.active.Load())
	return snap
}

// Capacity returns the epigenetic maximum connection capacity.
func (c *epigeneticController) Capacity() int {
	return c.capacity
}

// CurrentLimit returns the active homeostatic connection limit.
func (c *epigeneticController) CurrentLimit() int {
	return int(c.currentLimit.Load())
}

// Active returns the number of active connection handlers.
func (c *epigeneticController) Active() int {
	return int(c.active.Load())
}

// AcquireSlot reserves a connection slot, observing homeostatic load shedding.
func (c *epigeneticController) AcquireSlot(ctx context.Context) bool {
	// 🛡️ Zero-Crash: Unified panic recovery (Rule 37).
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Panic recovered in AcquireSlot: %v", r)
		}
	}()

	// Homeostatic check: shed connections if active count exceeds dynamic threshold
	if c.active.Load() >= c.currentLimit.Load() {
		return false
	}

	select {
	case c.sem <- struct{}{}:
		c.active.Add(1)
		return true
	case <-ctx.Done():
		return false
	}
}

// ReleaseSlot frees a connection slot upon handler completion.
func (c *epigeneticController) ReleaseSlot() {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Panic recovered in ReleaseSlot: %v", r)
		}
	}()

	select {
	case <-c.sem:
		c.active.Add(-1)
	default:
	}
}

// UpdateMetrics homeostatically scales the connection limit under system pressure.
func (c *epigeneticController) UpdateMetrics(cpuPercent, memUsedPercent float64) {
	limit := int64(c.capacity)
	th := c.thresholds

	if cpuPercent > float64(th.CriticalWater) || memUsedPercent > float64(th.CriticalWater) {
		limit = int64(c.capacity) * int64(th.CriticalLimit) / 100
	} else if cpuPercent > float64(th.ModerateWater) || memUsedPercent > float64(th.ModerateWater) {
		limit = int64(c.capacity) * int64(th.ModerateLimit) / 100
	}

	if limit < MinConcurrentConnections && c.capacity >= MinConcurrentConnections {
		limit = MinConcurrentConnections
	}
	if limit < 1 {
		limit = 1
	}

	c.currentLimit.Store(limit)
}

// probeEnvironment evaluates host constraints (FDs, cgroups, memory) using
// the historical fixed model to size the daemon.
func probeEnvironment() int {
	return sizeConnectionCapacity(ConnectionCapacityModelFixed, probeCapacityHostInputs(), defaultMaxConcurrentConnections).Capacity
}

// probeCapacityHostInputs gathers the measured host constraints.
func probeCapacityHostInputs() capacityHostInputs {
	fdLimit := 1024
	var rlim syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &rlim); err == nil && rlim.Cur > 0 {
		fdLimit = int(rlim.Cur)
	}
	return capacityHostInputs{FDLimit: fdLimit, UsableRAMBytes: probeAvailableRAM()}
}

// probeAvailableRAM checks container cgroup limits or falls back to system runtime memory.
func probeAvailableRAM() int64 {
	// Check cgroups v2
	if data, err := os.ReadFile("/sys/fs/cgroup/memory.max"); err == nil {
		val := strings.TrimSpace(string(data))
		if val != "max" {
			if limit, err := strconv.ParseInt(val, 10, 64); err == nil && limit > 0 {
				return limit
			}
		}
	}

	// Check cgroups v1
	if data, err := os.ReadFile("/sys/fs/cgroup/memory/memory.limit_in_bytes"); err == nil {
		val := strings.TrimSpace(string(data))
		if limit, err := strconv.ParseInt(val, 10, 64); err == nil && limit > 0 && limit < (1<<62) {
			return limit
		}
	}

	// Fallback to runtime memory inspection
	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)
	if memStats.Sys > 0 {
		return int64(memStats.Sys) * 4
	}

	// Safe fallback (4 GiB assumed)
	return 4 * 1024 * 1024 * 1024
}

// startConcurrencyHomeostasis samples host pressure and feeds the admission
// controller, so the connection limit actually follows load (Phase 4 of
// adaptive-thresholds-v1, #1145). Before this, UpdateMetrics was never called
// and the controller stayed at its boot-time capacity.
func startConcurrencyHomeostasis(ctx context.Context, ctrl AdaptiveConcurrencyController, pressure func() (cpu, memUsed float64), interval time.Duration) {
	if ctrl == nil || pressure == nil || interval <= 0 {
		return
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cpu, memUsed := pressure()
				ctrl.UpdateMetrics(cpu, memUsed)
			}
		}
	}()
}
