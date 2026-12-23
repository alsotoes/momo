// Package common provides shared functionality for the momo application.
package common

import (
	"encoding/hex"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"gopkg.in/ini.v1"
)

const (
	// sectionGlobal is the name of the [global] section in the configuration file.
	sectionGlobal = "global"
	// sectionMetrics is the name of the [metrics] section in the configuration file.
	sectionMetrics = "metrics"
	// sectionP2P is the name of the [p2p] section in the configuration file.
	sectionP2P = "p2p"
	// sectionStorage is the name of the [storage] section in the configuration file.
	sectionStorage = "storage"
	// sectionMomofs is the name of the optional [momofs] section in the configuration file.
	sectionMomofs = "momofs"
	// sectionAdaptive is the name of the optional [adaptive] section (#1145).
	sectionAdaptive = "adaptive"
	sectionTiering  = "tiering"
	// sectionS3 is the name of the optional [s3] section in the configuration file.
	sectionS3 = "s3"
	// sectionRebalance is the name of the optional [rebalance] section (R11, #1143).
	sectionRebalance = "rebalance"
	// sectionLoadRedirect is the optional [load_redirect] section (#1451).
	sectionLoadRedirect = "load_redirect"
	// sectionCache is the optional [cache] server read-cache section (#1466).
	sectionCache = "cache"
	// sectionClientCache is the optional [client_cache] section (#1466).
	sectionClientCache = "client_cache"
	// sectionPins is the optional [pins] GC-pin policy section (#1577).
	sectionPins = "pins"
	// sectionAutoDrain is the optional [auto_drain] section (#1450).
	sectionAutoDrain = "auto_drain"
	// sectionConsistency is the optional [consistency] section (#1443).
	sectionConsistency = "consistency"
	// sectionRecoveryQoS is the optional [recovery_qos] section (#1439).
	sectionRecoveryQoS = "recovery_qos"
	// sectionTenants is the name of the [tenants] section in the configuration file (R8, #936).
	sectionTenants = "tenants"
	// sectionACL is the prefix of the per-bucket ACL sections, `[acl.<bucket>]`.
	sectionACL = "acl."
	// sectionAudit is the name of the [audit] section in the configuration file (R8, #936).
	sectionAudit = "audit"
	// sectionSecrets is the name of the [secrets] section in the configuration file (R9, #937).
	sectionSecrets = "secrets"
	// sectionCoordinationFailover is the optional [coordination_failover] section
	// (coordinator failover Phase 2, #1148).
	sectionCoordinationFailover = "coordination_failover"
	// sectionReplicationOrder is the optional [replication_order] section (#1146).
	sectionReplicationOrder = "replication_order"
	// sectionCoordination is the optional [coordination] election section (#1144).
	sectionCoordination = "coordination"
	// sectionServer is the optional [server] deadline tuning section (#1149).
	sectionServer = "server"
	// prefixDaemon is the prefix for daemon sections in the configuration file (e.g., [daemon.0]).
	prefixDaemon = "daemon."
	// prefixTenant is the prefix for tenant sections in the configuration file (e.g., [tenant.xxx]).
	prefixTenant = "tenant."
)

// Storage backend identifiers accepted by the [storage] section.
// These are shared with the blob-store factory (storage/factory.go) so the
// config-time validation and the runtime switch can never drift (issue #649).
const (
	BackendLocal = "local"
	BackendNFS   = "nfs"
	BackendS3    = "s3"
	BackendRaw   = "raw"

	// Adaptive volume storage backends (R-VS, #1128).
	BackendVolume   = "volume"
	BackendAdaptive = "adaptive"

	// DefaultAdaptiveThreshold is the default size boundary (bytes) for the
	// adaptive backend: blobs at or below it go to the volume store.
	DefaultAdaptiveThreshold int64 = 1 << 20 // 1 MiB
	// DefaultVolumeSizeBytes is the default volume superblock size (bytes).
	DefaultVolumeSizeBytes int64 = 1 << 30 // 1 GiB
	// MaxVolumeSizeBytes caps a configured volume size.
	MaxVolumeSizeBytes int64 = 32 << 30 // 32 GiB
)

// defaultClientSideReplicationModes is the default when client_side_replication_modes
// is not specified in config. Defined at package level to avoid per-call allocation.
var defaultClientSideReplicationModes = []int{ReplicationPrimarySplay}

// GetConfig loads and validates the configuration from the given file path.
func GetConfig(path string) (Configuration, error) {
	cfg, err := ini.Load(path)
	if err != nil {
		return Configuration{}, fmt.Errorf("failed to load configuration file %q: %w", path, err)
	}
	var config Configuration
	if err := loadBaseConfig(cfg, path, &config); err != nil {
		return Configuration{}, err
	}
	if err := loadStorageNetworkConfig(cfg, &config); err != nil {
		return Configuration{}, err
	}
	if err := loadPolicyConfig(cfg, &config); err != nil {
		return Configuration{}, err
	}
	if err := loadAuxiliaryConfig(cfg, &config); err != nil {
		return Configuration{}, err
	}
	return config, nil
}

// loadOptionalSectionInto loads a named INI section into dst when present.
func loadOptionalSectionInto[T any](cfg *ini.File, name string, dst *T, load func(*ini.Section) (T, error)) error {
	section, err := cfg.GetSection(name)
	if err != nil {
		return nil
	}
	value, lerr := load(section)
	if lerr != nil {
		return fmt.Errorf("failed to load [%s] section: %w", name, lerr)
	}
	*dst = value
	return nil
}

func loadBaseConfig(cfg *ini.File, path string, config *Configuration) error {
	globalSec, err := cfg.GetSection(sectionGlobal)
	if err != nil {
		return fmt.Errorf("configuration section [%s] not found in %q", sectionGlobal, path)
	}
	config.Global, err = loadGlobalConfig(globalSec)
	if err != nil {
		return fmt.Errorf("failed to load [%s] section: %w", sectionGlobal, err)
	}
	if err := applyClientSideReplicationModes(globalSec, &config.Global); err != nil {
		return err
	}
	metricsSec, err := cfg.GetSection(sectionMetrics)
	if err != nil {
		return fmt.Errorf("configuration section [%s] not found in %q", sectionMetrics, path)
	}
	config.Metrics, err = loadMetricsConfig(metricsSec)
	if err != nil {
		return fmt.Errorf("failed to load [%s] section: %w", sectionMetrics, err)
	}
	config.Daemons, err = loadDaemons(cfg)
	if err != nil {
		return err
	}
	return loadOPRFAndP2PConfig(cfg, config)
}

func applyClientSideReplicationModes(globalSec *ini.Section, globalCfg *ConfigurationGlobal) error {
	raw := globalSec.Key("client_side_replication_modes").String()
	if raw == "" {
		return nil
	}
	modes, err := parseModeIDList(raw, "client_side_replication_modes")
	if err != nil {
		return err
	}
	if len(modes) > 0 {
		globalCfg.ClientSideReplicationModes = modes
	}
	return nil
}

// parseModeIDList parses a comma-separated list of replication mode IDs.
func parseModeIDList(raw, key string) ([]int, error) {
	count := strings.Count(raw, ",") + 1
	modes := make([]int, 0, count)
	for len(raw) > 0 {
		idx := strings.IndexByte(raw, ',')
		var part string
		if idx == -1 {
			part = raw
			raw = ""
		} else {
			part = raw[:idx]
			raw = raw[idx+1:]
		}
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		mode, err := strconv.Atoi(trimmed)
		if err != nil {
			return nil, fmt.Errorf("failed to parse '%s' part %q: %w", key, trimmed, err)
		}
		modes = append(modes, mode)
	}
	return modes, nil
}

func loadOPRFAndP2PConfig(cfg *ini.File, config *Configuration) error {
	if err := resolveOPRFThreshold(config); err != nil {
		return err
	}
	if err := validateOPRFShares(config); err != nil {
		return err
	}
	if err := loadOptionalSectionInto(cfg, sectionP2P, &config.P2P, loadP2PConfig); err != nil {
		return err
	}
	if config.Global.OPRFEnabled && config.Global.OPRFThreshold > 1 && !config.P2P.Enabled {
		return fmt.Errorf("'oprf_threshold' > 1 requires [p2p] enabled: %w", syscall.EINVAL)
	}
	return nil
}

func resolveOPRFThreshold(config *Configuration) error {
	if config.Global.OPRFThreshold == 0 {
		config.Global.OPRFThreshold = len(config.Daemons)
	}
	if config.Global.OPRFThreshold > len(config.Daemons) {
		return fmt.Errorf("'oprf_threshold' %d exceeds number of daemons %d: %w", config.Global.OPRFThreshold, len(config.Daemons), syscall.EINVAL)
	}
	return nil
}

func validateOPRFShares(config *Configuration) error {
	if !config.Global.OPRFEnabled {
		return nil
	}
	seen := make(map[int]struct{}, len(config.Daemons))
	for i, d := range config.Daemons {
		if d.OPRFShare == "" {
			return fmt.Errorf("daemon %d is missing 'oprf_share' in [daemon.%d] while oprf is enabled: %w", i, i, syscall.EINVAL)
		}
		if len(d.OPRFShare) != 64 {
			return fmt.Errorf("'oprf_share' for [daemon.%d] must be 64 hex characters (256-bit): %w", i, syscall.EINVAL)
		}
		if d.OPRFShareIndex == 0 {
			d.OPRFShareIndex = i + 1
		}
		if d.OPRFShareIndex < 1 || d.OPRFShareIndex > len(config.Daemons) {
			return fmt.Errorf("'oprf_share_index' %d for [daemon.%d] out of range [1,%d]: %w", d.OPRFShareIndex, i, len(config.Daemons), syscall.EINVAL)
		}
		if _, dup := seen[d.OPRFShareIndex]; dup {
			return fmt.Errorf("duplicate 'oprf_share_index' %d across daemons: %w", d.OPRFShareIndex, syscall.EINVAL)
		}
		seen[d.OPRFShareIndex] = struct{}{}
	}
	return nil
}

func loadStorageNetworkConfig(cfg *ini.File, config *Configuration) error {
	config.Storage = defaultStorageConfig()
	if err := loadOptionalSectionInto(cfg, sectionStorage, &config.Storage, loadStorageConfig); err != nil {
		return err
	}
	config.S3 = defaultS3Config()
	if err := loadOptionalSectionInto(cfg, sectionS3, &config.S3, loadS3Config); err != nil {
		return err
	}
	if err := loadCoordinationSections(cfg, config); err != nil {
		return err
	}
	config.Server = defaultServerConfig()
	if err := loadOptionalSectionInto(cfg, sectionServer, &config.Server, loadServerConfig); err != nil {
		return err
	}
	return loadRebalanceSection(cfg, config)
}

func loadCoordinationSections(cfg *ini.File, config *Configuration) error {
	if sec, err := cfg.GetSection(sectionCoordinationFailover); err == nil {
		var lerr error
		if config.CoordinationFailover, lerr = loadCoordinationFailoverConfig(sec); lerr != nil {
			return fmt.Errorf("failed to load [%s] section: %w", sectionCoordinationFailover, lerr)
		}
		if config.CoordinationFailover.Enabled && !config.P2P.Enabled {
			return fmt.Errorf("[coordination_failover] enabled=true requires [p2p] enabled=true: %w", syscall.EINVAL)
		}
	}
	if sec, err := cfg.GetSection(sectionCoordination); err == nil {
		var lerr error
		if config.Coordination, lerr = loadCoordinationConfig(sec); lerr != nil {
			return fmt.Errorf("failed to load [%s] section: %w", sectionCoordination, lerr)
		}
		if config.Coordination.Enabled && !config.P2P.Enabled {
			return fmt.Errorf("[coordination] enabled=true requires [p2p] enabled=true: %w", syscall.EINVAL)
		}
	} else {
		config.Coordination = ConfigurationCoordination{MetricsControllerLeaseTTL: 30}
	}
	return nil
}

func loadRebalanceSection(cfg *ini.File, config *Configuration) error {
	sec, err := cfg.GetSection(sectionRebalance)
	if err != nil {
		config.Rebalance = defaultRebalanceConfig()
		return nil
	}
	if config.Rebalance, err = loadRebalanceConfig(sec); err != nil {
		return fmt.Errorf("failed to load [%s] section: %w", sectionRebalance, err)
	}
	if config.Rebalance.Enabled {
		if err := validateRebalanceConfig(*config); err != nil {
			return err
		}
	}
	return nil
}

func loadPolicyConfig(cfg *ini.File, config *Configuration) error {
	config.LoadRedirect = defaultLoadRedirectConfig()
	if err := loadOptionalSectionInto(cfg, sectionLoadRedirect, &config.LoadRedirect, loadLoadRedirectConfig); err != nil {
		return err
	}
	config.Cache = defaultCacheConfig()
	if err := loadOptionalSectionInto(cfg, sectionCache, &config.Cache, loadCacheConfig); err != nil {
		return err
	}
	config.ClientCache = defaultClientCacheConfig()
	if err := loadOptionalSectionInto(cfg, sectionClientCache, &config.ClientCache, loadClientCacheConfig); err != nil {
		return err
	}
	config.Pins = defaultPinsConfig()
	if err := loadOptionalSectionInto(cfg, sectionPins, &config.Pins, loadPinsConfig); err != nil {
		return err
	}
	config.AutoDrain = defaultAutoDrainConfig()
	if err := loadOptionalSectionInto(cfg, sectionAutoDrain, &config.AutoDrain, loadAutoDrainConfig); err != nil {
		return err
	}
	config.Consistency = defaultConsistencyConfig()
	if err := loadOptionalSectionInto(cfg, sectionConsistency, &config.Consistency, loadConsistencyConfig); err != nil {
		return err
	}
	config.RecoveryQoS = defaultRecoveryQoSConfig()
	return loadOptionalSectionInto(cfg, sectionRecoveryQoS, &config.RecoveryQoS, loadRecoveryQoSConfig)
}

func loadAuxiliaryConfig(cfg *ini.File, config *Configuration) error {
	if err := loadFeatureSections(cfg, config); err != nil {
		return err
	}
	return loadAuditAndSecrets(cfg, config)
}

func loadFeatureSections(cfg *ini.File, config *Configuration) error {
	if err := loadMomofsSection(cfg, config); err != nil {
		return err
	}
	if err := loadOptionalSectionInto(cfg, sectionTiering, &config.Tiering, loadTieringConfig); err != nil {
		return err
	}
	if err := loadOptionalSectionInto(cfg, sectionAdaptive, &config.Adaptive, loadAdaptiveConfig); err != nil {
		return err
	}
	if err := loadReplicationOrderSection(cfg, config); err != nil {
		return err
	}
	var err error
	config.Tenants, err = loadTenantsConfig(cfg)
	if err != nil {
		return fmt.Errorf("failed to load [%s] section: %w", sectionTenants, err)
	}
	config.ACLs, err = loadACLConfig(cfg)
	if err != nil {
		return fmt.Errorf("failed to load [%s] sections: %w", sectionACL, err)
	}
	return nil
}

func loadMomofsSection(cfg *ini.File, config *Configuration) error {
	sec, err := cfg.GetSection(sectionMomofs)
	if err != nil {
		return nil
	}
	momofsCfg, lerr := loadMomofsConfig(sec)
	if lerr != nil {
		return fmt.Errorf("failed to load [%s] section: %w", sectionMomofs, lerr)
	}
	config.Momofs = momofsCfg
	if !config.Momofs.Enabled {
		return nil
	}
	return validateMomofsConfig(*config)
}

func validateMomofsConfig(config Configuration) error {
	if config.Momofs.MetadataReplication < 1 {
		return fmt.Errorf("'metadata_replication' must be >= 1: %w", syscall.EINVAL)
	}
	if config.Momofs.MetadataReplication > len(config.Daemons) {
		return fmt.Errorf("'metadata_replication' %d exceeds number of daemons %d: %w", config.Momofs.MetadataReplication, len(config.Daemons), syscall.EINVAL)
	}
	if config.Momofs.MetadataQuorum != 0 {
		if config.Momofs.MetadataQuorum < 1 || config.Momofs.MetadataQuorum > config.Momofs.MetadataReplication {
			return fmt.Errorf("'metadata_quorum' %d out of range [1, metadata_replication=%d]: %w", config.Momofs.MetadataQuorum, config.Momofs.MetadataReplication, syscall.EINVAL)
		}
	}
	if config.Momofs.MetadataTTL < 0 {
		return fmt.Errorf("'metadata_ttl' must be >= 0: %w", syscall.EINVAL)
	}
	if !config.P2P.Enabled {
		return fmt.Errorf("[momofs] enabled=true requires [p2p] enabled=true: %w", syscall.EINVAL)
	}
	return nil
}

func loadReplicationOrderSection(cfg *ini.File, config *Configuration) error {
	sec, err := cfg.GetSection(sectionReplicationOrder)
	if err != nil {
		return nil
	}
	if config.ReplicationOrder, err = loadReplicationOrderConfig(sec); err != nil {
		return fmt.Errorf("failed to load [%s] section: %w", sectionReplicationOrder, err)
	}
	if config.ReplicationOrder.Enabled && len(config.ReplicationOrder.SizeBuckets) > 0 &&
		!hasServerSideFanout(config.Global.ReplicationOrder) {
		return fmt.Errorf("'size_buckets' requires a server-side forwarding mode (Chain or Splay) in 'replication_order': %w", syscall.EINVAL)
	}
	return nil
}

func loadAuditAndSecrets(cfg *ini.File, config *Configuration) error {
	if sec, err := cfg.GetSection(sectionAudit); err == nil {
		var lerr error
		if config.Audit, lerr = loadAuditConfig(sec); lerr != nil {
			return fmt.Errorf("failed to load [%s] section: %w", sectionAudit, lerr)
		}
	} else {
		config.Audit = defaultAuditConfig()
	}
	if _, secErr := cfg.GetSection(sectionSecrets); secErr == nil {
		secretsCfg, err := loadSecretsConfig(cfg)
		if err != nil {
			return fmt.Errorf("failed to load [%s] section: %w", sectionSecrets, err)
		}
		config.Secrets = secretsCfg
	} else {
		config.Secrets = SecretsConfig{}
	}
	return nil
}

// loadMomofsConfig loads the optional [momofs] section from the configuration.
// defaults for the R11 rebalance loop.
const (
	defaultRebalanceInterval = 60
	defaultRebalanceHigh     = 85.0
	defaultRebalanceLow      = 70.0
	defaultRebalanceMaxShed  = 64
	defaultPeerDiskSaturated = 95.0
	defaultPeerInflightSat   = 1000
	defaultDomainScanCap     = 64
	defaultDomainConcurrency = 8
	defaultDomainBudgetSecs  = 10
	defaultPlacementScanCap  = 64
)

func defaultRecoveryQoSConfig() ConfigurationRecoveryQoS {
	return ConfigurationRecoveryQoS{}
}

func loadRecoveryQoSConfig(section *ini.Section) (ConfigurationRecoveryQoS, error) {
	cfg := defaultRecoveryQoSConfig()
	cfg.Enabled = section.Key("enabled").MustBool(false)
	cfg.ScrubBytesPerSec = section.Key("scrub_bytes_per_sec").MustFloat64(0)
	cfg.ScrubOpsPerSec = section.Key("scrub_ops_per_sec").MustFloat64(0)
	cfg.RebuildBytesPerSec = section.Key("rebuild_bytes_per_sec").MustFloat64(0)
	cfg.RebuildOpsPerSec = section.Key("rebuild_ops_per_sec").MustFloat64(0)
	cfg.RebalanceBytesPerSec = section.Key("rebalance_bytes_per_sec").MustFloat64(0)
	cfg.RebalanceOpsPerSec = section.Key("rebalance_ops_per_sec").MustFloat64(0)
	cfg.MaxConcurrency = section.Key("max_concurrency").MustInt(0)
	cfg.PauseLatencyMs = section.Key("pause_latency_ms").MustFloat64(0)
	cfg.ResumeLatencyMs = section.Key("resume_latency_ms").MustFloat64(0)
	cfg.DiskPausePercent = section.Key("disk_pause_percent").MustFloat64(0)
	if cfg.ScrubBytesPerSec < 0 || cfg.ScrubOpsPerSec < 0 || cfg.RebuildBytesPerSec < 0 ||
		cfg.RebuildOpsPerSec < 0 || cfg.RebalanceBytesPerSec < 0 ||
		cfg.RebalanceOpsPerSec < 0 || cfg.MaxConcurrency < 0 || cfg.DiskPausePercent < 0 ||
		cfg.DiskPausePercent > 100 || cfg.PauseLatencyMs < 0 || cfg.ResumeLatencyMs < 0 ||
		cfg.ResumeLatencyMs > cfg.PauseLatencyMs {
		return ConfigurationRecoveryQoS{}, fmt.Errorf("invalid recovery_qos bounds: %w", syscall.EINVAL)
	}
	return cfg, nil
}

func defaultConsistencyConfig() ConfigurationConsistency {
	return ConfigurationConsistency{ReadQuorum: "any"}
}

func loadConsistencyConfig(section *ini.Section) (ConfigurationConsistency, error) {
	cfg := defaultConsistencyConfig()
	if v := strings.TrimSpace(strings.ToLower(section.Key("read_quorum").String())); v != "" {
		cfg.ReadQuorum = v
	}
	switch cfg.ReadQuorum {
	case "any", "quorum", "all":
	default:
		return ConfigurationConsistency{}, fmt.Errorf("invalid consistency read_quorum %q (valid: any, quorum, all): %w", cfg.ReadQuorum, syscall.EINVAL)
	}
	return cfg, nil
}

func defaultAutoDrainConfig() ConfigurationAutoDrain {
	return ConfigurationAutoDrain{
		Enabled: false, IntervalSeconds: 5, DiskPercent: 95, MemoryPercent: 90,
		GoroutineCount: 10000, ReadLatencyMs: 0, SustainSamples: 3,
		CooldownSeconds: 300, TimeoutSeconds: 30,
	}
}

func loadAutoDrainConfig(section *ini.Section) (ConfigurationAutoDrain, error) {
	cfg := defaultAutoDrainConfig()
	cfg.Enabled = section.Key("enabled").MustBool(false)
	cfg.IntervalSeconds = section.Key("interval_seconds").MustInt(cfg.IntervalSeconds)
	cfg.DiskPercent = section.Key("disk_percent").MustFloat64(cfg.DiskPercent)
	cfg.MemoryPercent = section.Key("memory_percent").MustFloat64(cfg.MemoryPercent)
	cfg.GoroutineCount = section.Key("goroutine_count").MustInt(cfg.GoroutineCount)
	cfg.ReadLatencyMs = section.Key("read_latency_ms").MustFloat64(cfg.ReadLatencyMs)
	cfg.SustainSamples = section.Key("sustain_samples").MustInt(cfg.SustainSamples)
	cfg.CooldownSeconds = section.Key("cooldown_seconds").MustInt(cfg.CooldownSeconds)
	cfg.TimeoutSeconds = section.Key("timeout_seconds").MustInt(cfg.TimeoutSeconds)
	if cfg.IntervalSeconds <= 0 || cfg.SustainSamples < 1 || cfg.TimeoutSeconds <= 0 || cfg.GoroutineCount < 1 {
		return ConfigurationAutoDrain{}, fmt.Errorf("interval_seconds, timeout_seconds, sustain_samples and goroutine_count must be positive: %w", syscall.EINVAL)
	}
	if cfg.CooldownSeconds < 0 || cfg.ReadLatencyMs < 0 {
		return ConfigurationAutoDrain{}, fmt.Errorf("cooldown_seconds and read_latency_ms must be non-negative: %w", syscall.EINVAL)
	}
	if cfg.DiskPercent <= 0 || cfg.DiskPercent > 100 || cfg.MemoryPercent <= 0 || cfg.MemoryPercent > 100 {
		return ConfigurationAutoDrain{}, fmt.Errorf("disk_percent and memory_percent must be in (0, 100]: %w", syscall.EINVAL)
	}
	return cfg, nil
}

func defaultCacheConfig() ConfigurationCache {
	return ConfigurationCache{Enabled: false, MaxBytes: 8 << 20, TTLSeconds: 60}
}

func loadCacheConfig(section *ini.Section) (ConfigurationCache, error) {
	rc := defaultCacheConfig()
	rc.Enabled = section.Key("enabled").MustBool(false)
	rc.MaxBytes = int64(section.Key("max_bytes").MustInt(int(rc.MaxBytes)))
	rc.TTLSeconds = section.Key("ttl_seconds").MustInt(rc.TTLSeconds)
	if rc.MaxBytes <= 0 {
		return ConfigurationCache{}, fmt.Errorf("'max_bytes' must be > 0: %w", syscall.EINVAL)
	}
	if rc.TTLSeconds < 1 {
		return ConfigurationCache{}, fmt.Errorf("'ttl_seconds' must be >= 1: %w", syscall.EINVAL)
	}
	return rc, nil
}

func defaultClientCacheConfig() ConfigurationClientCache {
	return ConfigurationClientCache{Enabled: false, Dir: "", MaxBytes: 8 << 20, TTLSeconds: 86400}
}

// defaultPinsConfig is the disabled default: no auto-pin prefixes.
func defaultPinsConfig() ConfigurationPins { return ConfigurationPins{} }

// loadPinsConfig parses [pins] (#1577): auto_pin_prefixes is a comma-separated
// list of namespace prefixes ("*" matches everything) and auto_pin_expiry_days
// bounds the pin lifetime (0 = no expiry, valid 0..36500).
func loadPinsConfig(section *ini.Section) (ConfigurationPins, error) {
	var pc ConfigurationPins
	pc.ExpiryDays = section.Key("auto_pin_expiry_days").MustInt(0)
	if pc.ExpiryDays < 0 || pc.ExpiryDays > 36500 {
		return ConfigurationPins{}, fmt.Errorf("'auto_pin_expiry_days' must be between 0 and 36500: %w", syscall.EINVAL)
	}
	raw := strings.TrimSpace(section.Key("auto_pin_prefixes").String())
	if raw == "" {
		return pc, nil
	}
	for _, part := range strings.Split(raw, ",") {
		prefix := strings.TrimSpace(part)
		if prefix == "*" {
			pc.Prefixes = append(pc.Prefixes, "")
			continue
		}
		if prefix == "" || strings.Contains(prefix, "*") || strings.ContainsAny(prefix, "\\") {
			return ConfigurationPins{}, fmt.Errorf("'auto_pin_prefixes' has an invalid prefix %q: %w", prefix, syscall.EINVAL)
		}
		pc.Prefixes = append(pc.Prefixes, prefix)
	}
	return pc, nil
}

func loadClientCacheConfig(section *ini.Section) (ConfigurationClientCache, error) {
	rc := defaultClientCacheConfig()
	rc.Enabled = section.Key("enabled").MustBool(false)
	rc.Dir = strings.TrimSpace(section.Key("dir").String())
	rc.MaxBytes = int64(section.Key("max_bytes").MustInt(int(rc.MaxBytes)))
	rc.TTLSeconds = section.Key("ttl_seconds").MustInt(rc.TTLSeconds)
	if rc.MaxBytes <= 0 {
		return ConfigurationClientCache{}, fmt.Errorf("'max_bytes' must be > 0: %w", syscall.EINVAL)
	}
	if rc.TTLSeconds < 1 {
		return ConfigurationClientCache{}, fmt.Errorf("'ttl_seconds' must be >= 1: %w", syscall.EINVAL)
	}
	return rc, nil
}

func defaultLoadRedirectConfig() ConfigurationLoadRedirect {
	return ConfigurationLoadRedirect{
		Enabled:                false,
		LocalDiskSaturated:     95,
		LocalInflightSaturated: 1000,
		CooldownSeconds:        5,
		CohesionRatio:          2.0,
		CohesionMinPeers:       2,
	}
}

func loadLoadRedirectConfig(section *ini.Section) (ConfigurationLoadRedirect, error) {
	rc := defaultLoadRedirectConfig()
	rc.Enabled = section.Key("enabled").MustBool(false)
	rc.LocalDiskSaturated = section.Key("local_disk_saturated").MustFloat64(rc.LocalDiskSaturated)
	rc.LocalInflightSaturated = section.Key("local_inflight_saturated").MustInt(rc.LocalInflightSaturated)
	rc.CooldownSeconds = section.Key("cooldown_seconds").MustInt(rc.CooldownSeconds)
	rc.CohesionRatio = section.Key("cohesion_ratio").MustFloat64(rc.CohesionRatio)
	rc.CohesionMinPeers = section.Key("cohesion_min_peers").MustInt(rc.CohesionMinPeers)
	if rc.LocalDiskSaturated <= 0 || rc.LocalDiskSaturated > 100 {
		return ConfigurationLoadRedirect{}, fmt.Errorf("'local_disk_saturated' must be in (0, 100]: %w", syscall.EINVAL)
	}
	if rc.LocalInflightSaturated <= 0 {
		return ConfigurationLoadRedirect{}, fmt.Errorf("'local_inflight_saturated' must be > 0: %w", syscall.EINVAL)
	}
	if rc.CooldownSeconds < 0 || rc.CohesionRatio < 0 || rc.CohesionRatio > 100 || rc.CohesionMinPeers < 1 {
		return ConfigurationLoadRedirect{}, fmt.Errorf("'cooldown_seconds', 'cohesion_ratio' and 'cohesion_min_peers' out of range: %w", syscall.EINVAL)
	}
	return rc, nil
}

func defaultRebalanceConfig() ConfigurationRebalance {
	return ConfigurationRebalance{
		Enabled:                  false,
		Interval:                 defaultRebalanceInterval,
		DiskHighWater:            defaultRebalanceHigh,
		DiskLowWater:             defaultRebalanceLow,
		MaxShedPerCycle:          defaultRebalanceMaxShed,
		PeerDiskSaturatedPercent: defaultPeerDiskSaturated,
		PeerInflightSaturated:    defaultPeerInflightSat,
		DomainProbeScanCap:       defaultDomainScanCap,
		DomainProbeConcurrency:   defaultDomainConcurrency,
		DomainCycleBudgetSeconds: defaultDomainBudgetSecs,
		PlacementScanCap:         defaultPlacementScanCap,
	}
}

// validateRebalanceConfig rejects configurations where shedding cannot be safe
// or meaningful, so an operator learns at startup instead of never seeing a
// cycle run (R11, #1143).
func validateRebalanceConfig(config Configuration) error {
	if !config.P2P.Enabled {
		return fmt.Errorf("[rebalance] enabled=true requires [p2p] enabled=true: %w", syscall.EINVAL)
	}
	if !config.Storage.DegradedRead {
		return fmt.Errorf("[rebalance] enabled=true requires storage degraded_read=true (a shed blob must stay readable via a survivor): %w", syscall.EINVAL)
	}
	if config.Global.ReplicationFactor < 2 {
		return fmt.Errorf("[rebalance] enabled=true requires replication_factor >= 2: %w", syscall.EINVAL)
	}
	if len(config.Daemons) < 2 {
		return fmt.Errorf("[rebalance] enabled=true requires at least two daemons: %w", syscall.EINVAL)
	}
	return nil
}

// loadRebalanceConfig parses and validates the [rebalance] section (R11, #1143).
func loadRebalanceConfig(section *ini.Section) (ConfigurationRebalance, error) {
	rc := defaultRebalanceConfig()
	rc.Enabled = section.Key("enabled").MustBool(false)
	rc.Interval = section.Key("interval").MustInt(defaultRebalanceInterval)
	rc.DiskHighWater = section.Key("disk_high_water").MustFloat64(defaultRebalanceHigh)
	rc.DiskLowWater = section.Key("disk_low_water").MustFloat64(defaultRebalanceLow)
	rc.MaxShedPerCycle = section.Key("max_shed_per_cycle").MustInt(defaultRebalanceMaxShed)
	rc.MaxBandwidthMbps = section.Key("max_bandwidth_mbps").MustFloat64(0)
	rc.PeerDiskSaturatedPercent = section.Key("peer_disk_saturated").MustFloat64(defaultPeerDiskSaturated)
	rc.PeerInflightSaturated = section.Key("peer_inflight_saturated").MustInt(defaultPeerInflightSat)
	rc.DomainProbeScanCap = section.Key("domain_probe_scan_cap").MustInt(defaultDomainScanCap)
	rc.DomainProbeConcurrency = section.Key("domain_probe_concurrency").MustInt(defaultDomainConcurrency)
	rc.DomainCycleBudgetSeconds = section.Key("domain_cycle_budget_seconds").MustInt(defaultDomainBudgetSecs)
	rc.PlacementScanCap = section.Key("placement_scan_cap").MustInt(defaultPlacementScanCap)
	rc.DryRun = section.Key("dry_run").MustBool(false)
	if section.HasKey("access_heat_enabled") {
		v, err := section.Key("access_heat_enabled").Bool()
		if err != nil {
			return ConfigurationRebalance{}, fmt.Errorf("'access_heat_enabled' must be a boolean: %w", syscall.EINVAL)
		}
		rc.AccessHeatEnabled = v
	}

	if rc.Interval <= 0 {
		return ConfigurationRebalance{}, fmt.Errorf("'interval' must be > 0: %w", syscall.EINVAL)
	}
	if rc.DiskHighWater <= 0 || rc.DiskHighWater > 100 {
		return ConfigurationRebalance{}, fmt.Errorf("'disk_high_water' must be in (0, 100]: %w", syscall.EINVAL)
	}
	if rc.DiskLowWater < 0 || rc.DiskLowWater >= rc.DiskHighWater {
		return ConfigurationRebalance{}, fmt.Errorf("'disk_low_water' must be in [0, disk_high_water): %w", syscall.EINVAL)
	}
	if rc.MaxShedPerCycle <= 0 {
		return ConfigurationRebalance{}, fmt.Errorf("'max_shed_per_cycle' must be > 0: %w", syscall.EINVAL)
	}
	if rc.MaxBandwidthMbps < 0 {
		return ConfigurationRebalance{}, fmt.Errorf("'max_bandwidth_mbps' must be >= 0: %w", syscall.EINVAL)
	}
	if rc.PeerDiskSaturatedPercent <= 0 || rc.PeerDiskSaturatedPercent > 100 {
		return ConfigurationRebalance{}, fmt.Errorf("'peer_disk_saturated' must be in (0, 100]: %w", syscall.EINVAL)
	}
	if rc.PeerInflightSaturated <= 0 || rc.DomainProbeScanCap <= 0 || rc.DomainProbeConcurrency <= 0 || rc.DomainCycleBudgetSeconds <= 0 || rc.PlacementScanCap <= 0 {
		return ConfigurationRebalance{}, fmt.Errorf("'peer_inflight_saturated', 'domain_probe_scan_cap', 'domain_probe_concurrency', 'domain_cycle_budget_seconds' and 'placement_scan_cap' must be positive: %w", syscall.EINVAL)
	}
	return rc, nil
}

// loadCoordinationConfig parses the [coordination] election section (#1144).
func loadCoordinationConfig(section *ini.Section) (ConfigurationCoordination, error) {
	cfg := ConfigurationCoordination{
		Enabled:                   section.Key("enabled").MustBool(false),
		MetricsControllerLeaseTTL: section.Key("metrics_controller_lease_ttl").MustInt(30),
		PropagationTimeout:        section.Key("propagation_timeout").MustInt(11),
	}
	if cfg.MetricsControllerLeaseTTL <= 0 {
		return ConfigurationCoordination{}, fmt.Errorf("metrics_controller_lease_ttl must be positive, got %d: %w",
			cfg.MetricsControllerLeaseTTL, syscall.EINVAL)
	}
	if cfg.PropagationTimeout <= 0 {
		return ConfigurationCoordination{}, fmt.Errorf("propagation_timeout must be positive, got %d: %w",
			cfg.PropagationTimeout, syscall.EINVAL)
	}
	return cfg, nil
}

// defaultServerConfig returns the historical hardcoded values (#1149).
func defaultServerConfig() ConfigurationServer {
	return ConfigurationServer{
		HandshakeTimeout:                    10,
		MetadataDeadline:                    60,
		MaxConcurrentConnections:            1000,
		ConnectionCapacityModel:             "fixed",
		HomeostasisIntervalSeconds:          10,
		DialTimeoutSeconds:                  10,
		IdleTimeoutSeconds:                  30,
		NativeControlTimeoutSeconds:         5,
		NativeOperationTimeoutSeconds:       10,
		QUICAcceptTimeoutSeconds:            30,
		HomeostasisModerateWater:            80,
		HomeostasisCriticalWater:            90,
		HomeostasisModerateLimit:            50,
		HomeostasisCriticalLimit:            25,
		ReplicationForwardTimeoutSeconds:    30,
		ReplicationForwardMinRateMiB:        10,
		ReplicationForwardMaxTimeoutSeconds: 600,
	}
}

// loadServerConfig parses the [server] deadline section (#1149 Phase 4).
func loadServerConfig(section *ini.Section) (ConfigurationServer, error) {
	cfg := defaultServerConfig()
	applyServerInts(section, &cfg)
	if err := parseServerTimeouts(section, &cfg); err != nil {
		return ConfigurationServer{}, err
	}
	if err := parseServerCapacityModel(section, &cfg); err != nil {
		return ConfigurationServer{}, err
	}
	if err := validateServerConfig(cfg); err != nil {
		return ConfigurationServer{}, err
	}
	return cfg, nil
}

// parseServerCapacityModel validates [server] connection_capacity_model (#1448).
// An absent or empty value keeps the historical "fixed" estimate.
func parseServerCapacityModel(section *ini.Section, cfg *ConfigurationServer) error {
	model := strings.TrimSpace(section.Key("connection_capacity_model").String())
	if model == "" {
		model = "fixed"
	}
	switch model {
	case "fixed", "derived":
		cfg.ConnectionCapacityModel = model
		return nil
	default:
		return fmt.Errorf("'connection_capacity_model' must be \"fixed\" or \"derived\", got %q: %w", model, syscall.EINVAL)
	}
}

// applyServerInts applies the historical optional server keys, ignoring
// unparsable values to preserve the legacy loader behavior.
func applyServerInts(section *ini.Section, cfg *ConfigurationServer) {
	ints := map[string]*int{
		"handshake_timeout":               &cfg.HandshakeTimeout,
		"metadata_deadline":               &cfg.MetadataDeadline,
		"max_concurrent_connections":      &cfg.MaxConcurrentConnections,
		"homeostasis_interval":            &cfg.HomeostasisIntervalSeconds,
		"dial_timeout":                    &cfg.DialTimeoutSeconds,
		"idle_timeout":                    &cfg.IdleTimeoutSeconds,
		"homeostasis_moderate_water":      &cfg.HomeostasisModerateWater,
		"homeostasis_critical_water":      &cfg.HomeostasisCriticalWater,
		"homeostasis_moderate_limit":      &cfg.HomeostasisModerateLimit,
		"homeostasis_critical_limit":      &cfg.HomeostasisCriticalLimit,
		"replication_forward_timeout":     &cfg.ReplicationForwardTimeoutSeconds,
		"replication_forward_min_rate":    &cfg.ReplicationForwardMinRateMiB,
		"replication_forward_max_timeout": &cfg.ReplicationForwardMaxTimeoutSeconds,
	}
	for key, dst := range ints {
		if v, err := section.Key(key).Int(); err == nil {
			*dst = v
		}
	}
}

// parseServerTimeouts applies the optional native and QUIC deadlines; an
// explicitly present key must be an integer within its bounded range (a zero
// max means no upper bound beyond positive).
func parseServerTimeouts(section *ini.Section, cfg *ConfigurationServer) error {
	specs := map[string]struct {
		dst      *int
		min, max int
	}{
		"native_control_timeout":   {&cfg.NativeControlTimeoutSeconds, 1, 0},
		"native_operation_timeout": {&cfg.NativeOperationTimeoutSeconds, 1, 0},
		"quic_accept_timeout":      {&cfg.QUICAcceptTimeoutSeconds, 1, 300},
	}
	for key, spec := range specs {
		if !section.HasKey(key) {
			continue
		}
		v, err := section.Key(key).Int()
		if err != nil || v < spec.min || (spec.max > 0 && v > spec.max) {
			if spec.max > 0 {
				return fmt.Errorf("'%s' must be an integer in [%d,%d]: %w", key, spec.min, spec.max, syscall.EINVAL)
			}
			return fmt.Errorf("'%s' must be a positive integer: %w", key, syscall.EINVAL)
		}
		*spec.dst = v
	}
	return nil
}

func serverDeadlinesPositive(cfg ConfigurationServer) bool {
	return cfg.HandshakeTimeout > 0 && cfg.MetadataDeadline > 0 && cfg.MaxConcurrentConnections > 0 &&
		cfg.HomeostasisIntervalSeconds > 0 && cfg.DialTimeoutSeconds > 0 && cfg.IdleTimeoutSeconds > 0 &&
		cfg.NativeControlTimeoutSeconds > 0 && cfg.NativeOperationTimeoutSeconds > 0 &&
		cfg.QUICAcceptTimeoutSeconds > 0
}

// validateServerConfig enforces the positive deadlines and the ordered
// homeostatic watermarks/limits.
func validateServerConfig(cfg ConfigurationServer) error {
	if !serverDeadlinesPositive(cfg) {
		return fmt.Errorf("handshake_timeout, metadata_deadline, max_concurrent_connections, homeostasis_interval, dial_timeout, idle_timeout, native_control_timeout, native_operation_timeout and quic_accept_timeout must be positive: %w", syscall.EINVAL)
	}
	if cfg.HomeostasisModerateWater <= 0 || cfg.HomeostasisCriticalWater > 100 ||
		cfg.HomeostasisModerateWater >= cfg.HomeostasisCriticalWater {
		return fmt.Errorf("homeostasis_moderate_water must be in (0, homeostasis_critical_water] and homeostasis_critical_water in (moderate_water, 100]: %w", syscall.EINVAL)
	}
	if cfg.ReplicationForwardTimeoutSeconds <= 0 || cfg.ReplicationForwardMinRateMiB < 0 ||
		cfg.ReplicationForwardMaxTimeoutSeconds < cfg.ReplicationForwardTimeoutSeconds {
		return fmt.Errorf("replication forwarding requires timeout > 0, min_rate >= 0, and max_timeout >= timeout: %w", syscall.EINVAL)
	}
	if cfg.HomeostasisModerateLimit <= 0 || cfg.HomeostasisModerateLimit > 100 ||
		cfg.HomeostasisCriticalLimit <= 0 || cfg.HomeostasisCriticalLimit > cfg.HomeostasisModerateLimit {
		return fmt.Errorf("homeostasis limits must satisfy 0 < critical_limit <= moderate_limit <= 100: %w", syscall.EINVAL)
	}
	return nil
}

func loadCoordinationFailoverConfig(section *ini.Section) (ConfigurationCoordinationFailover, error) {
	cf := ConfigurationCoordinationFailover{
		Enabled:            section.Key("enabled").MustBool(false),
		Interval:           section.Key("interval").MustInt(10),
		CPUThreshold:       section.Key("cpu_threshold").MustFloat64(90),
		MemoryThreshold:    section.Key("memory_threshold").MustFloat64(90),
		GoroutineThreshold: section.Key("goroutine_threshold").MustInt(100000),
		Cooldown:           section.Key("cooldown").MustInt(60),
	}
	if cf.Interval <= 0 {
		return ConfigurationCoordinationFailover{}, fmt.Errorf("'interval' must be > 0: %w", syscall.EINVAL)
	}
	if cf.CPUThreshold < 0 || cf.CPUThreshold > 100 {
		return ConfigurationCoordinationFailover{}, fmt.Errorf("'cpu_threshold' must be in [0, 100]: %w", syscall.EINVAL)
	}
	if cf.MemoryThreshold < 0 || cf.MemoryThreshold > 100 {
		return ConfigurationCoordinationFailover{}, fmt.Errorf("'memory_threshold' must be in [0, 100]: %w", syscall.EINVAL)
	}
	if cf.GoroutineThreshold < 0 {
		return ConfigurationCoordinationFailover{}, fmt.Errorf("'goroutine_threshold' must be >= 0: %w", syscall.EINVAL)
	}
	if cf.Cooldown < 0 {
		return ConfigurationCoordinationFailover{}, fmt.Errorf("'cooldown' must be >= 0: %w", syscall.EINVAL)
	}
	return cf, nil
}

// Metadata-hint replay sweep bounds (#1446). The default preserves the
// historical five-minute sweep; the floor prevents a busy loop.
const (
	DefaultMetadataHintReplaySeconds = 300
	MinMetadataHintReplaySeconds     = 5
	MaxMetadataHintReplaySeconds     = 3600
)

func loadMomofsConfig(section *ini.Section) (ConfigurationMomofs, error) {
	var momofsCfg ConfigurationMomofs
	momofsCfg.Enabled = section.Key("enabled").MustBool(false)
	momofsCfg.MetadataReplication = section.Key("metadata_replication").MustInt(3)
	momofsCfg.MetadataQuorum = section.Key("metadata_quorum").MustInt(0) // 0 = default (M/2)+1
	momofsCfg.MetadataTTL = 60 * time.Second
	if section.HasKey("metadata_ttl") {
		// 🛡️ issue #1323: no metadata response cache exists, so this key would
		// silently do nothing.
		return ConfigurationMomofs{}, fmt.Errorf("'metadata_ttl' is not implemented yet (no metadata cache): see https://github.com/alsotoes/momo/issues/1323: %w", syscall.ENOTSUP)
	}
	replay, err := optionalInt(section, "metadata_hint_replay_seconds", DefaultMetadataHintReplaySeconds)
	if err != nil {
		return ConfigurationMomofs{}, err
	}
	if replay < MinMetadataHintReplaySeconds || replay > MaxMetadataHintReplaySeconds {
		return ConfigurationMomofs{}, fmt.Errorf("'metadata_hint_replay_seconds' must be in [%d, %d], got %d: %w",
			MinMetadataHintReplaySeconds, MaxMetadataHintReplaySeconds, replay, syscall.EINVAL)
	}
	momofsCfg.MetadataHintReplaySeconds = replay
	momofsCfg.MetadataShardSplitThreshold = section.Key("metadata_shard_split_threshold").MustInt64(0)
	momofsCfg.MetadataShardSplitMax = section.Key("metadata_shard_split_max").MustInt(0)
	momofsCfg.MetadataShardSplitDryRun = section.Key("metadata_shard_split_dry_run").MustBool(false)
	momofsCfg.MetadataShardSplitAutoComplete = section.Key("metadata_shard_split_auto_complete").MustBool(false)
	if momofsCfg.MetadataShardSplitThreshold < 0 || momofsCfg.MetadataShardSplitMax < 0 || momofsCfg.MetadataShardSplitMax > 65536 {
		return ConfigurationMomofs{}, fmt.Errorf("invalid metadata_shard_split_* bounds: %w", syscall.EINVAL)
	}

	// Backward compat: accept deprecated "consistency" key but log warning
	if consistency := section.Key("consistency").String(); consistency != "" {
		log.Printf("AUDIT: [momofs] 'consistency' key is deprecated (R6 #934). Use 'enabled' instead.")
		if consistency != "cached" {
			return ConfigurationMomofs{}, fmt.Errorf("'consistency' only accepts \"cached\", got %q: %w", consistency, syscall.EINVAL)
		}
	}
	return momofsCfg, nil
}

// defaultS3Config returns the default [s3] gateway tuning configuration.
func defaultS3Config() ConfigurationS3 {
	return ConfigurationS3{
		NotificationRetryMax:     3,
		ReadHeaderTimeoutSeconds: 10,
	}
}

// loadS3Config loads the [s3] section from the configuration (R10, #938).
func loadS3Config(section *ini.Section) (ConfigurationS3, error) {
	var s3Cfg ConfigurationS3
	s3Cfg.LifecycleWorkerInterval = section.Key("lifecycle_worker_interval").MustDuration(0)
	if s3Cfg.LifecycleWorkerInterval < 0 {
		return ConfigurationS3{}, fmt.Errorf("'lifecycle_worker_interval' must be >= 0: %w", syscall.EINVAL)
	}
	s3Cfg.NotificationRetryMax = section.Key("notification_retry_max").MustInt(3)
	s3Cfg.NotificationAllowPrivateEndpoints = section.Key("notification_allow_private_endpoints").MustBool(false)
	if s3Cfg.NotificationRetryMax < 1 {
		return ConfigurationS3{}, fmt.Errorf("'notification_retry_max' must be >= 1: %w", syscall.EINVAL)
	}
	s3Cfg.ReadHeaderTimeoutSeconds = defaultS3Config().ReadHeaderTimeoutSeconds
	if section.HasKey("read_header_timeout") {
		v, err := section.Key("read_header_timeout").Int()
		if err != nil || v < 1 || v > 60 {
			return ConfigurationS3{}, fmt.Errorf("'read_header_timeout' must be an integer in [1,60]: %w", syscall.EINVAL)
		}
		s3Cfg.ReadHeaderTimeoutSeconds = v
	}
	return s3Cfg, nil
}

// defaultAuditConfig returns the default audit configuration.
func defaultAuditConfig() AuditConfig {
	return AuditConfig{
		Enabled:       false,
		RetentionDays: 365,
	}
}

// loadAuditConfig loads the [audit] section from the configuration (R8, #936).
func loadAuditConfig(section *ini.Section) (AuditConfig, error) {
	var auditCfg AuditConfig
	auditCfg.Enabled = section.Key("enabled").MustBool(false)
	auditCfg.RetentionDays = section.Key("retention_days").MustInt(365)
	if auditCfg.RetentionDays < 1 {
		return AuditConfig{}, fmt.Errorf("'retention_days' must be >= 1: %w", syscall.EINVAL)
	}
	return auditCfg, nil
}

// loadSecretsConfig loads the [secrets] section from the configuration (R9, #937).
// Per-source options are read from child sections, e.g. [secrets.env], [secrets.file].
func loadSecretsConfig(cfg *ini.File) (SecretsConfig, error) {
	section, err := cfg.GetSection(sectionSecrets)
	if err != nil {
		return SecretsConfig{}, nil // no [secrets] section
	}
	secretsCfg, err := loadSecretsBase(section)
	if err != nil {
		return SecretsConfig{}, err
	}
	sourceConfigs := make(map[SecretsSource]SecretsSourceConfig, len(secretsCfg.Sources))
	for _, source := range secretsCfg.Sources {
		sourceConfigs[source] = loadSourceConfig(cfg, source)
	}
	secretsCfg.SourceConfigs = sourceConfigs
	return secretsCfg, nil
}

// loadSecretsBase parses the scalar [secrets] options (everything except
// per-source child sections).
func loadSecretsBase(section *ini.Section) (SecretsConfig, error) {
	var cfg SecretsConfig
	cfg.Enabled = section.Key("enabled").MustBool(false)
	cfg.EnvPrefix = section.Key("env_prefix").String()
	cfg.FilePath = section.Key("file_path").String()

	interval, err := parseOptionalDuration(section, "rotation_interval")
	if err != nil {
		return SecretsConfig{}, err
	}
	cfg.RotationInterval = interval

	grace, err := parseOptionalDuration(section, "rotation_grace_period")
	if err != nil {
		return SecretsConfig{}, err
	}
	if grace == 0 {
		grace = 24 * time.Hour
	}
	cfg.RotationGracePeriod = grace

	sources, err := parseSecretSources(section)
	if err != nil {
		return SecretsConfig{}, err
	}
	cfg.Sources = sources
	return cfg, nil
}

// parseOptionalDuration reads an optional Go duration key ("" -> 0).
func parseOptionalDuration(section *ini.Section, key string) (time.Duration, error) {
	v := section.Key(key).String()
	if v == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("invalid %q value %q: %w", key, v, syscall.EINVAL)
	}
	return d, nil
}

// parseSecretSources parses the comma-separated "sources" key.
func parseSecretSources(section *ini.Section) ([]SecretsSource, error) {
	v := section.Key("sources").String()
	if v == "" {
		return nil, nil
	}
	var sources []SecretsSource
	for _, part := range strings.Split(v, ",") {
		source := SecretsSource(strings.TrimSpace(part))
		switch source {
		case SecretsSourceEnv, SecretsSourceFile, SecretsSourceVault, SecretsSourceAWS, SecretsSourceGCP, SecretsSourceAzure:
			sources = append(sources, source)
		default:
			return nil, fmt.Errorf("unknown secret source %q: %w", source, syscall.EINVAL)
		}
	}
	return sources, nil
}

// loadSourceConfig reads the [secrets.<source>] child section and applies
// backward-compatible defaults.
func loadSourceConfig(cfg *ini.File, source SecretsSource) SecretsSourceConfig {
	sc := SecretsSourceConfig{Source: source}
	if child, err := cfg.GetSection(sectionSecrets + "." + string(source)); err == nil {
		fillSourceConfig(child, &sc)
	}
	if sc.Source == SecretsSourceEnv && sc.EnvPrefix == "" {
		sc.EnvPrefix = "MOMO_"
	}
	if sc.Source == SecretsSourceFile && sc.FilePath == "" {
		sc.FilePath = "conf/momo.conf"
	}
	return sc
}

// fillSourceConfig copies keys from a [secrets.<source>] child section.
func fillSourceConfig(child *ini.Section, sc *SecretsSourceConfig) {
	switch sc.Source {
	case SecretsSourceEnv:
		sc.EnvPrefix = child.Key("prefix").String()
	case SecretsSourceFile:
		sc.FilePath = child.Key("path").String()
	case SecretsSourceVault:
		sc.VaultAddress = child.Key("address").String()
		sc.VaultToken = child.Key("token").String()
		sc.VaultPath = child.Key("path").String()
		sc.VaultMount = child.Key("mount").String()
	case SecretsSourceAWS:
		sc.AWSRegion = child.Key("region").String()
		sc.AWSSecretName = child.Key("secret_name").String()
	case SecretsSourceGCP:
		sc.GCPProjectID = child.Key("project_id").String()
		sc.GCPSecretID = child.Key("secret_id").String()
		sc.GCPVersion = child.Key("version").String()
	case SecretsSourceAzure:
		sc.AzureVaultURL = child.Key("vault_url").String()
		sc.AzureSecretName = child.Key("secret_name").String()
		sc.AzureVersion = child.Key("version").String()
	}
}

// loadTenantsConfig loads all [tenant.*] sections from the configuration (R8, #936).
func loadTenantsConfig(cfg *ini.File) (map[string]*TenantConfig, error) {
	tenants := make(map[string]*TenantConfig)
	sectionNames := cfg.SectionStrings()

	for _, sectionName := range sectionNames {
		if !strings.HasPrefix(sectionName, prefixTenant) {
			continue
		}

		section, err := cfg.GetSection(sectionName)
		if err != nil {
			return nil, fmt.Errorf("unexpected error getting section %s", sectionName)
		}

		t := &TenantConfig{}
		t.ID = section.Key("id").String()
		if t.ID == "" {
			return nil, fmt.Errorf("tenant %q missing 'id'", sectionName)
		}
		t.MasterKeyID = section.Key("master_key_id").String()
		if t.MasterKeyID == "" {
			return nil, fmt.Errorf("tenant %q missing 'master_key_id'", sectionName)
		}
		t.AuthToken = section.Key("auth_token").String()
		if t.AuthToken == "" {
			return nil, fmt.Errorf("tenant %q missing 'auth_token'", sectionName)
		}
		if len(t.AuthToken) > AuthTokenLength {
			return nil, fmt.Errorf("tenant %q 'auth_token' length exceeds maximum allowed length of %d bytes", sectionName, AuthTokenLength)
		}
		t.QuotaBytes, _ = section.Key("quota_bytes").Int64()
		t.QuotaObjects, _ = section.Key("quota_objects").Int64()
		t.Enabled = section.Key("enabled").MustBool(true)

		if _, exists := tenants[t.ID]; exists {
			return nil, fmt.Errorf("duplicate tenant ID %q", t.ID)
		}
		tenants[t.ID] = t
	}
	return tenants, nil
}

// loadACLConfig parses the per-bucket ACL sections (#1325).
//
// Each `[acl.<bucket>]` section holds one key per tenant, whose value is a
// comma-separated permission list:
//
//	[acl.photos]
//	acme = read,write
//	beta = read,!delete
//
// A permission prefixed with "!" is stored as an explicit deny, which is what
// makes the tri-state evaluation from #1313 reachable from configuration. An
// entry may be "*" (every tenant) or "admin" (bypasses ACL checks).
func loadACLConfig(cfg *ini.File) (map[string]*BucketACL, error) {
	acls := make(map[string]*BucketACL)
	for _, sectionName := range cfg.SectionStrings() {
		if !strings.HasPrefix(sectionName, sectionACL) {
			continue
		}
		acl, err := loadBucketACL(cfg, sectionName)
		if err != nil {
			return nil, err
		}
		acls[acl.Bucket] = acl
	}
	return acls, nil
}

// loadBucketACL parses one `[acl.<bucket>]` section.
func loadBucketACL(cfg *ini.File, sectionName string) (*BucketACL, error) {
	bucket := strings.TrimPrefix(sectionName, sectionACL)
	if bucket == "" {
		return nil, fmt.Errorf("ACL section %q has no bucket name: %w", sectionName, syscall.EINVAL)
	}
	// A bucket name is a path component here: no separators, no traversal.
	if strings.ContainsAny(bucket, "/\\") || HasPathTraversalChars(bucket) {
		return nil, fmt.Errorf("ACL section %q: invalid bucket name %q: %w", sectionName, bucket, syscall.EINVAL)
	}

	section, err := cfg.GetSection(sectionName)
	if err != nil {
		return nil, fmt.Errorf("unexpected error getting section %s", sectionName)
	}

	acl := &BucketACL{Bucket: bucket}
	for _, key := range section.KeyStrings() {
		tenantID := strings.TrimSpace(key)
		if tenantID == "" {
			return nil, fmt.Errorf("ACL section %q has an empty tenant key: %w", sectionName, syscall.EINVAL)
		}
		entries, perr := parseACLPermissions(tenantID, section.Key(key).String())
		if perr != nil {
			return nil, fmt.Errorf("ACL section %q, tenant %q: %w", sectionName, tenantID, perr)
		}
		acl.Entries = append(acl.Entries, entries...)
	}
	if len(acl.Entries) == 0 {
		return nil, fmt.Errorf("ACL section %q declares no permissions: %w", sectionName, syscall.EINVAL)
	}
	return acl, nil
}

// parseACLPermissions turns "read,write,!delete" into ACL entries, rejecting
// unknown permission names so a typo cannot silently widen access.
func parseACLPermissions(tenantID, raw string) ([]ACLEntry, error) {
	var entries []ACLEntry
	for _, part := range strings.Split(raw, ",") {
		perm := strings.TrimSpace(part)
		if perm == "" {
			continue
		}
		effect := "allow"
		if strings.HasPrefix(perm, "!") {
			effect = "deny"
			perm = strings.TrimSpace(strings.TrimPrefix(perm, "!"))
		}
		switch Permission(perm) {
		case PermRead, PermWrite, PermDelete, PermAdmin:
			entries = append(entries, ACLEntry{TenantID: tenantID, Permission: Permission(perm), Effect: effect})
		default:
			return nil, fmt.Errorf("unknown permission %q (want read, write, delete or admin): %w", perm, syscall.EINVAL)
		}
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("no permissions listed: %w", syscall.EINVAL)
	}
	return entries, nil
}

// getConfigFromFileMu protects getConfigFromFileFn from concurrent reads/writes (Rule 471).
var (
	getConfigFromFileMu sync.RWMutex
	getConfigFromFileFn = func() (Configuration, error) {
		return GetConfig("conf/momo.conf")
	}
)

// GetConfigFromFile loads the configuration from the default path "conf/momo.conf".
// It is thread-safe; tests may override the implementation via SetConfigFromFile.
func GetConfigFromFile() (Configuration, error) {
	getConfigFromFileMu.RLock()
	fn := getConfigFromFileFn
	getConfigFromFileMu.RUnlock()
	return fn()
}

// SetConfigFromFile overrides the config loader implementation (for testing).
func SetConfigFromFile(fn func() (Configuration, error)) {
	getConfigFromFileMu.Lock()
	getConfigFromFileFn = fn
	getConfigFromFileMu.Unlock()
}

// loadGlobalConfig loads the [global] section from the configuration.
func loadGlobalConfig(section *ini.Section) (ConfigurationGlobal, error) {
	var cfg ConfigurationGlobal
	if err := loadGlobalBasics(section, &cfg); err != nil {
		return ConfigurationGlobal{}, err
	}
	if err := loadGlobalReplicationSettings(section, &cfg); err != nil {
		return ConfigurationGlobal{}, err
	}
	if err := loadGlobalProtocolAndAuth(section, &cfg); err != nil {
		return ConfigurationGlobal{}, err
	}
	if err := loadGlobalEncryption(section, &cfg); err != nil {
		return ConfigurationGlobal{}, err
	}
	return cfg, nil
}

func optionalIntValue(section *ini.Section, key string) (int, bool) {
	k, err := section.GetKey(key)
	if err != nil {
		return 0, false
	}
	v, err := k.Int()
	if err != nil {
		return 0, false
	}
	return v, true
}

func optionalBoolValue(section *ini.Section, key string) (bool, bool) {
	k, err := section.GetKey(key)
	if err != nil {
		return false, false
	}
	v, err := k.Bool()
	if err != nil {
		return false, false
	}
	return v, true
}

func loadGlobalBasics(section *ini.Section, cfg *ConfigurationGlobal) error {
	var err error
	cfg.Debug, err = section.Key("debug").Bool()
	if err != nil {
		return fmt.Errorf("failed to parse 'debug': %w", err)
	}
	cfg.AuthToken = section.Key("auth_token").String()
	if cfg.AuthToken == "" {
		return fmt.Errorf("'auth_token' is missing or empty")
	}
	replicationOrderStr := section.Key("replication_order").String()
	if replicationOrderStr == "" {
		return fmt.Errorf("'replication_order' is missing or empty")
	}
	order, err := parseModeIDList(replicationOrderStr, "replication_order")
	if err != nil {
		return err
	}
	if len(order) == 0 {
		return fmt.Errorf("'replication_order' contains no valid entries: %w", syscall.EINVAL)
	}
	cfg.ReplicationOrder = order
	// Copy the default slice instead of aliasing it: the shared package-level
	// slice must never be mutated in place by config consumers (Rule 9).
	cfg.ClientSideReplicationModes = append([]int(nil), defaultClientSideReplicationModes...)
	cfg.PolymorphicSystem, err = section.Key("polymorphic_system").Bool()
	if err != nil {
		return fmt.Errorf("failed to parse 'polymorphic_system': %w", err)
	}
	return nil
}

func loadGlobalReplicationSettings(section *ini.Section, cfg *ConfigurationGlobal) error {
	if err := loadGlobalReplicationFactor(section, cfg); err != nil {
		return err
	}
	if err := loadGlobalMinimumDurability(section, cfg); err != nil {
		return err
	}
	return loadGlobalWriteQuorum(section, cfg)
}

func loadGlobalReplicationFactor(section *ini.Section, cfg *ConfigurationGlobal) error {
	replicationFactorKey, err := section.GetKey("replication_factor")
	if err != nil {
		log.Printf("WARNING: No replication_factor found, defaulting to 3")
		cfg.ReplicationFactor = 3
		return nil
	}
	factor, ferr := replicationFactorKey.Int()
	if ferr != nil || factor < 1 {
		return fmt.Errorf("invalid 'replication_factor': must be an integer >= 1")
	}
	cfg.ReplicationFactor = factor
	return nil
}

func loadGlobalMinimumDurability(section *ini.Section, cfg *ConfigurationGlobal) error {
	// minimum_durability_factor: the floor on replica copies the metrics
	// controller may select under load. 0 (default) disables the floor.
	// Must be >= 0 and, when enabled, must not exceed the desired replication
	// factor (issue #822).
	v, ok := optionalIntValue(section, "minimum_durability_factor")
	if !ok {
		return nil
	}
	if v < 0 {
		return fmt.Errorf("'minimum_durability_factor' must be >= 0: %w", syscall.EINVAL)
	}
	if v > cfg.ReplicationFactor {
		return fmt.Errorf("'minimum_durability_factor' %d exceeds 'replication_factor' %d: %w", v, cfg.ReplicationFactor, syscall.EINVAL)
	}
	cfg.MinimumDurabilityFactor = v
	return nil
}

func loadGlobalWriteQuorum(section *ini.Section, cfg *ConfigurationGlobal) error {
	// write_quorum: minimum durable replicas required before a write is
	// acknowledged (R3-C2, #931). Default 1; must be within [1,
	// replication_factor] so an ack is never demanded above the configured
	// replication count.
	cfg.WriteQuorum = 1
	v, ok := optionalIntValue(section, "write_quorum")
	if !ok {
		return nil
	}
	if v < 1 || v > cfg.ReplicationFactor {
		return fmt.Errorf("'write_quorum' %d out of range [1, replication_factor=%d]: %w", v, cfg.ReplicationFactor, syscall.EINVAL)
	}
	// 🛡️ issue #1323: a quorum above 1 is only meaningful when the
	// receiving server forwards to peers and waits for their ACKs
	// (chain or splay). Client-side PrimarySplay and None never collect
	// replica acknowledgements, so a quorum would be unattainable and
	// every write would fail. Refuse it instead of accepting a setting
	// that can never be satisfied.
	if v > 1 && !hasServerSideFanout(cfg.ReplicationOrder) {
		return fmt.Errorf("'write_quorum' > 1 requires a server-side forwarding mode (chain or splay) in 'replication_order': %w", syscall.EINVAL)
	}
	cfg.WriteQuorum = v
	return nil
}

func loadGlobalProtocolAndAuth(section *ini.Section, cfg *ConfigurationGlobal) error {
	if err := loadGlobalProtocol(section, cfg); err != nil {
		return err
	}
	// 🛡️ Sentinel: Fail securely if the AuthToken exceeds the maximum allowed length (64 bytes).
	// Silently truncating long tokens reduces their effective entropy and can hide configuration errors.
	if len(cfg.AuthToken) > AuthTokenLength {
		return fmt.Errorf("'auth_token' length exceeds maximum allowed length of %d bytes", AuthTokenLength)
	}
	// auth_backoff_delay (ms): base delay for adaptive failed-auth backoff.
	// 0 (default) disables throttling.
	if v, ok := optionalIntValue(section, "auth_backoff_delay"); ok {
		if v < 0 {
			return fmt.Errorf("'auth_backoff_delay' must be >= 0: %w", syscall.EINVAL)
		}
		cfg.AuthBackoffDelay = v
	}
	cfg.CACertPath = section.Key("ca_cert").String()
	cfg.TLSCertPath = section.Key("tls_cert").String()
	cfg.TLSKeyPath = section.Key("tls_key").String()
	if v, ok := optionalBoolValue(section, "tls_insecure"); ok {
		cfg.TLSInsecure = v
	}
	return nil
}

func loadGlobalProtocol(section *ini.Section, cfg *ConfigurationGlobal) error {
	protocolKey, err := section.GetKey("protocol")
	if err != nil {
		log.Printf("WARNING: No protocol definition found, falling back to default (momo-tcp)")
		cfg.Protocol = "momo-tcp"
		return nil
	}
	protocolStr := protocolKey.String()
	switch protocolStr {
	case "momo-tcp", "momo-quic", "s3-tcp", "s3-quic":
		cfg.Protocol = protocolStr
	default:
		return fmt.Errorf("invalid or unsupported protocol: %q", protocolStr)
	}
	return nil
}

func loadGlobalEncryption(section *ini.Section, cfg *ConfigurationGlobal) error {
	if v, ok := optionalBoolValue(section, "encryption_enabled"); ok {
		cfg.EncryptionEnabled = v
	}
	cfg.EncryptionKey = section.Key("encryption_key").String()
	cfg.EncryptionTenant = section.Key("encryption_tenant").String()
	cfg.E2EEKey = section.Key("e2ee_key").String()
	cfg.E2EEKeyID = section.Key("e2ee_key_id").String()
	cfg.PlacementEpoch = section.Key("placement_epoch").MustUint64(0)
	cfg.PlacementCrushTree = section.Key("placement_crush_tree").MustBool(false)
	if v, ok := optionalBoolValue(section, "oprf_enabled"); ok {
		cfg.OPRFEnabled = v
	}
	if v, ok := optionalIntValue(section, "oprf_threshold"); ok {
		if v < 1 {
			return fmt.Errorf("'oprf_threshold' must be >= 1: %w", syscall.EINVAL)
		}
		cfg.OPRFThreshold = v
	}
	return validateGlobalEncryption(cfg)
}

func validateGlobalEncryption(cfg *ConfigurationGlobal) error {
	if cfg.E2EEKey != "" {
		if len(cfg.E2EEKey) != 64 {
			return fmt.Errorf("'e2ee_key' must be 64 hex characters (256-bit): %w", syscall.EINVAL)
		}
		if _, err := hex.DecodeString(cfg.E2EEKey); err != nil {
			return fmt.Errorf("'e2ee_key' must be valid hex: %w", err)
		}
	}
	if cfg.E2EEKeyID == "" {
		cfg.E2EEKeyID = "default"
	}
	if cfg.EncryptionEnabled {
		if len(cfg.EncryptionKey) != 64 {
			return fmt.Errorf("'encryption_key' must be 64 hex characters (256-bit) when encryption is enabled: %w", syscall.EINVAL)
		}
		if _, err := hex.DecodeString(cfg.EncryptionKey); err != nil {
			return fmt.Errorf("'encryption_key' must be valid hex: %w", err)
		}
	}
	if cfg.EncryptionTenant == "" {
		cfg.EncryptionTenant = "default"
	}
	// Envelope E2EE (client-held key) and OPRF confidential dedup share the
	// wire format's key-management slot; they are mutually exclusive in the
	// first iteration (issue #780).
	if cfg.E2EEKey != "" && cfg.OPRFEnabled {
		return fmt.Errorf("'e2ee_key' (envelope E2EE) is mutually exclusive with OPRF confidential dedup: %w", syscall.EINVAL)
	}
	return nil
}

// loadMetricsConfig loads the [metrics] section from the configuration.
// loadAdaptiveConfig parses the optional [adaptive] section (#1145).
func loadAdaptiveConfig(section *ini.Section) (ConfigurationAdaptive, error) {
	cfg := ConfigurationAdaptive{Alpha: 0.2, MinSamples: 30}
	cfg.Enabled, _ = section.Key("enabled").Bool()
	if !cfg.Enabled {
		return cfg, nil
	}
	alpha, err := optionalFloat(section, "alpha", cfg.Alpha)
	if err != nil {
		return ConfigurationAdaptive{}, err
	}
	if alpha <= 0 || alpha > 1 {
		return ConfigurationAdaptive{}, fmt.Errorf("'alpha' must be in (0,1], got %v: %w", alpha, syscall.EINVAL)
	}
	cfg.Alpha = alpha

	minSamples, err := optionalInt(section, "min_samples", cfg.MinSamples)
	if err != nil {
		return ConfigurationAdaptive{}, err
	}
	if minSamples < 1 {
		return ConfigurationAdaptive{}, fmt.Errorf("'min_samples' must be >= 1, got %d: %w", minSamples, syscall.EINVAL)
	}
	cfg.MinSamples = minSamples

	persist, err := optionalInt(section, "persist_interval", 300)
	if err != nil {
		return ConfigurationAdaptive{}, err
	}
	if persist < 0 {
		return ConfigurationAdaptive{}, fmt.Errorf("'persist_interval' must be >= 0, got %d: %w", persist, syscall.EINVAL)
	}
	cfg.PersistInterval = persist
	return cfg, nil
}

// hasServerSideFanout reports whether any configured replication mode makes the
// receiving server forward a write to peers (chain or splay). It gates
// write_quorum > 1, which only server-side forwarding can satisfy because the
// client-side PrimarySplay path does not collect replica acknowledgements.
func hasServerSideFanout(order []int) bool {
	for _, mode := range order {
		if mode == ReplicationChain || mode == ReplicationSplay {
			return true
		}
	}
	return false
}

// loadReplicationOrderConfig parses the optional [replication_order] section.
// Disabled by default: with enabled=false the static config replication order
// is used verbatim (zero behavioral change).
func loadReplicationOrderConfig(section *ini.Section) (ConfigurationReplicationOrder, error) {
	cfg := ConfigurationReplicationOrder{
		Enabled:                  false,
		Mode:                     ReplicationOrderModeOff,
		ReevaluateSeconds:        600, // 10 minutes
		Alpha:                    0.2,
		MinSamples:               30,
		SuccessWeight:            0.4,
		LatencyWeight:            0.3,
		ThroughputWeight:         0.2,
		ErrorWeight:              0.1,
		ObservationSource:        ObservationSourceControlPlane,
		UnmeasuredLatencyPrior:   0.5,
		MinScoreDelta:            0.05,
		MaxOrderChanges:          3,
		OrderChangeWindowSeconds: 3600,
		SampleEveryN:             1,
		ScoreDecayFactor:         0.1,
		PromotionPolicy:          "promote_top",
		CanaryMode:               -1,
	}
	enabled, _ := section.Key("enabled").Bool()
	mode, err := parseReplicationOrderMode(section, enabled)
	if err != nil {
		return ConfigurationReplicationOrder{}, err
	}
	cfg.Mode = mode
	cfg.Enabled = cfg.Mode != ReplicationOrderModeOff
	if !cfg.Enabled {
		return cfg, nil
	}
	interval, err := optionalInt(section, "reevaluate_seconds", cfg.ReevaluateSeconds)
	if err != nil {
		return ConfigurationReplicationOrder{}, err
	}
	if interval < 1 {
		return ConfigurationReplicationOrder{}, fmt.Errorf("'reevaluate_seconds' must be >= 1, got %d: %w", interval, syscall.EINVAL)
	}
	cfg.ReevaluateSeconds = interval

	alpha, err := optionalFloat(section, "alpha", cfg.Alpha)
	if err != nil {
		return ConfigurationReplicationOrder{}, err
	}
	if alpha <= 0 || alpha > 1 {
		return ConfigurationReplicationOrder{}, fmt.Errorf("'alpha' must be in (0,1], got %v: %w", alpha, syscall.EINVAL)
	}
	cfg.Alpha = alpha

	minSamples, err := optionalInt(section, "min_samples", cfg.MinSamples)
	if err != nil {
		return ConfigurationReplicationOrder{}, err
	}
	if minSamples < 1 {
		return ConfigurationReplicationOrder{}, fmt.Errorf("'min_samples' must be >= 1, got %d: %w", minSamples, syscall.EINVAL)
	}
	cfg.MinSamples = minSamples

	// Validate that the weights sum to 1 within float tolerance.
	cfg.SuccessWeight, err = optionalFloat(section, "success_weight", cfg.SuccessWeight)
	if err != nil {
		return ConfigurationReplicationOrder{}, err
	}
	cfg.LatencyWeight, err = optionalFloat(section, "latency_weight", cfg.LatencyWeight)
	if err != nil {
		return ConfigurationReplicationOrder{}, err
	}
	cfg.ThroughputWeight, err = optionalFloat(section, "throughput_weight", cfg.ThroughputWeight)
	if err != nil {
		return ConfigurationReplicationOrder{}, err
	}
	cfg.ErrorWeight, err = optionalFloat(section, "error_weight", cfg.ErrorWeight)
	if err != nil {
		return ConfigurationReplicationOrder{}, err
	}
	if d := cfg.SuccessWeight + cfg.LatencyWeight + cfg.ThroughputWeight + cfg.ErrorWeight - 1.0; d < -1e-9 || d > 1e-9 {
		return ConfigurationReplicationOrder{}, fmt.Errorf("replication_order weights must sum to 1, got %v: %w",
			[]float64{cfg.SuccessWeight, cfg.LatencyWeight, cfg.ThroughputWeight, cfg.ErrorWeight}, syscall.EINVAL)
	}
	if source := strings.TrimSpace(section.Key("observation_source").String()); source != "" {
		if source != ObservationSourceControlPlane && source != ObservationSourceDataPath {
			return ConfigurationReplicationOrder{}, fmt.Errorf("'observation_source' must be %q or %q, got %q: %w",
				ObservationSourceControlPlane, ObservationSourceDataPath, source, syscall.EINVAL)
		}
		cfg.ObservationSource = source
	}
	prior, err := optionalFloat(section, "unmeasured_latency_prior", cfg.UnmeasuredLatencyPrior)
	if err != nil {
		return ConfigurationReplicationOrder{}, err
	}
	if prior < 0 || prior > 1 {
		return ConfigurationReplicationOrder{}, fmt.Errorf("'unmeasured_latency_prior' must be in [0,1], got %v: %w", prior, syscall.EINVAL)
	}
	cfg.UnmeasuredLatencyPrior = prior
	return parseReplicationOrderGuardrails(section, cfg)
}

func parseReplicationOrderMode(section *ini.Section, enabled bool) (string, error) {
	mode := strings.TrimSpace(section.Key("mode").String())
	if mode == "observe_only" {
		mode = ReplicationOrderModeWarn
	}
	if mode == "" {
		if enabled {
			return ReplicationOrderModeAuto, nil
		}
		return ReplicationOrderModeOff, nil
	}
	switch mode {
	case ReplicationOrderModeOff, ReplicationOrderModeWarn, ReplicationOrderModeAuto:
		return mode, nil
	default:
		return "", fmt.Errorf("'mode' must be off, warn, or auto, got %q: %w", mode, syscall.EINVAL)
	}
}

func parseReplicationOrderGuardrails(section *ini.Section, cfg ConfigurationReplicationOrder) (ConfigurationReplicationOrder, error) {
	var err error
	cfg.MinScoreDelta, err = optionalFloat(section, "min_score_delta", cfg.MinScoreDelta)
	if err != nil {
		return ConfigurationReplicationOrder{}, err
	}
	if cfg.MinScoreDelta < 0 || cfg.MinScoreDelta > 1 {
		return ConfigurationReplicationOrder{}, fmt.Errorf("'min_score_delta' must be in [0,1], got %v: %w", cfg.MinScoreDelta, syscall.EINVAL)
	}
	cfg.MaxOrderChanges, err = optionalInt(section, "max_order_changes", cfg.MaxOrderChanges)
	if err != nil {
		return ConfigurationReplicationOrder{}, err
	}
	if cfg.MaxOrderChanges < 0 {
		return ConfigurationReplicationOrder{}, fmt.Errorf("'max_order_changes' must be >= 0, got %d: %w", cfg.MaxOrderChanges, syscall.EINVAL)
	}
	cfg.OrderChangeWindowSeconds, err = optionalInt(section, "order_change_window_seconds", cfg.OrderChangeWindowSeconds)
	if err != nil {
		return ConfigurationReplicationOrder{}, err
	}
	if cfg.OrderChangeWindowSeconds < 1 {
		return ConfigurationReplicationOrder{}, fmt.Errorf("'order_change_window_seconds' must be >= 1, got %d: %w", cfg.OrderChangeWindowSeconds, syscall.EINVAL)
	}
	cfg.SampleEveryN, err = optionalInt(section, "sample_every_n", cfg.SampleEveryN)
	if err != nil {
		return ConfigurationReplicationOrder{}, err
	}
	if cfg.SampleEveryN < 1 {
		return ConfigurationReplicationOrder{}, fmt.Errorf("'sample_every_n' must be >= 1, got %d: %w", cfg.SampleEveryN, syscall.EINVAL)
	}
	cfg.NodeLocalObservation, _ = section.Key("node_local_observation").Bool()
	cfg.GossipAggregation, _ = section.Key("gossip_aggregation").Bool()
	cfg.ScoreDecaySeconds, err = optionalInt(section, "score_decay_seconds", cfg.ScoreDecaySeconds)
	if err != nil {
		return ConfigurationReplicationOrder{}, err
	}
	if cfg.ScoreDecaySeconds < 0 {
		return ConfigurationReplicationOrder{}, fmt.Errorf("'score_decay_seconds' must be >= 0, got %d: %w", cfg.ScoreDecaySeconds, syscall.EINVAL)
	}
	cfg.ScoreDecayFactor, err = optionalFloat(section, "score_decay_factor", cfg.ScoreDecayFactor)
	if err != nil {
		return ConfigurationReplicationOrder{}, err
	}
	if cfg.ScoreDecayFactor <= 0 || cfg.ScoreDecayFactor > 1 {
		return ConfigurationReplicationOrder{}, fmt.Errorf("'score_decay_factor' must be in (0,1], got %v: %w", cfg.ScoreDecayFactor, syscall.EINVAL)
	}
	cfg.PersistIntervalSeconds, err = optionalInt(section, "persist_interval_seconds", cfg.PersistIntervalSeconds)
	if err != nil {
		return ConfigurationReplicationOrder{}, err
	}
	if cfg.PersistIntervalSeconds < 0 {
		return ConfigurationReplicationOrder{}, fmt.Errorf("'persist_interval_seconds' must be >= 0, got %d: %w", cfg.PersistIntervalSeconds, syscall.EINVAL)
	}
	buckets, err := parseSizeBuckets(section.Key("size_buckets").String())
	if err != nil {
		return ConfigurationReplicationOrder{}, err
	}
	cfg.SizeBuckets = buckets
	cfg.PromotionPolicy = strings.TrimSpace(section.Key("promotion_policy").String())
	if cfg.PromotionPolicy == "" {
		cfg.PromotionPolicy = "promote_top"
	}
	if cfg.PromotionPolicy != "promote_top" && cfg.PromotionPolicy != "follow_active" {
		return ConfigurationReplicationOrder{}, fmt.Errorf("'promotion_policy' must be promote_top or follow_active, got %q: %w", cfg.PromotionPolicy, syscall.EINVAL)
	}
	cfg.CanaryIntervalSeconds, err = optionalInt(section, "canary_interval_seconds", cfg.CanaryIntervalSeconds)
	if err != nil {
		return ConfigurationReplicationOrder{}, err
	}
	if cfg.CanaryIntervalSeconds < 0 {
		return ConfigurationReplicationOrder{}, fmt.Errorf("'canary_interval_seconds' must be >= 0, got %d: %w", cfg.CanaryIntervalSeconds, syscall.EINVAL)
	}
	cfg.CanaryMode, err = optionalInt(section, "canary_mode", cfg.CanaryMode)
	if err != nil {
		return ConfigurationReplicationOrder{}, err
	}
	if cfg.CanaryMode < -1 || cfg.CanaryMode > commonMaxReplicationMode {
		return ConfigurationReplicationOrder{}, fmt.Errorf("'canary_mode' must be -1..%d, got %d: %w", commonMaxReplicationMode, cfg.CanaryMode, syscall.EINVAL)
	}
	return cfg, nil
}

const commonMaxReplicationMode = 3

func parseSizeBuckets(raw string) ([]int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	out := make([]int64, 0, len(parts))
	var prev int64
	for _, part := range parts {
		v, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil || v <= 0 {
			return nil, fmt.Errorf("'size_buckets' thresholds must be positive integers: %w", syscall.EINVAL)
		}
		if v <= prev {
			return nil, fmt.Errorf("'size_buckets' thresholds must be strictly ascending: %w", syscall.EINVAL)
		}
		prev = v
		out = append(out, v)
	}
	return out, nil
}

// optionalFloat reads a float key, returning fallback when absent.
func optionalFloat(section *ini.Section, key string, fallback float64) (float64, error) {
	if section.Key(key).String() == "" {
		return fallback, nil
	}
	v, err := section.Key(key).Float64()
	if err != nil {
		return 0, fmt.Errorf("failed to parse '%s': %w", key, err)
	}
	return v, nil
}

// optionalInt reads an int key, returning fallback when absent.
func optionalInt(section *ini.Section, key string, fallback int) (int, error) {
	if section.Key(key).String() == "" {
		return fallback, nil
	}
	v, err := section.Key(key).Int()
	if err != nil {
		return 0, fmt.Errorf("failed to parse '%s': %w", key, err)
	}
	return v, nil
}

func loadMetricsConfig(section *ini.Section) (ConfigurationMetrics, error) {
	var metricsCfg ConfigurationMetrics
	var err error

	metricsCfg.Interval, err = section.Key("interval").Int()
	if err != nil {
		return ConfigurationMetrics{}, fmt.Errorf("failed to parse 'interval': %w", err)
	}

	metricsCfg.MinThreshold, err = section.Key("min_threshold").Float64()
	if err != nil {
		return ConfigurationMetrics{}, fmt.Errorf("failed to parse 'min_threshold': %w", err)
	}

	metricsCfg.MaxThreshold, err = section.Key("max_threshold").Float64()
	if err != nil {
		return ConfigurationMetrics{}, fmt.Errorf("failed to parse 'max_threshold': %w", err)
	}

	metricsCfg.FallbackInterval, err = section.Key("fallback_interval").Int()
	if err != nil {
		return ConfigurationMetrics{}, fmt.Errorf("failed to parse 'fallback_interval': %w", err)
	}
	if metricsCfg.FallbackInterval <= 0 {
		return ConfigurationMetrics{}, fmt.Errorf("'fallback_interval' must be positive, got %d: %w", metricsCfg.FallbackInterval, syscall.EINVAL)
	}

	metricsCfg.PrometheusPort, err = section.Key("prometheus_port").Int()
	if err != nil {
		metricsCfg.PrometheusPort = 0
	}

	metricsCfg.PrometheusBindHost = section.Key("prometheus_bind_host").String()

	metricsCfg.EnableLatencyHistograms, err = section.Key("enable_latency_histograms").Bool()
	if err != nil {
		metricsCfg.EnableLatencyHistograms = false
	}

	metricsCfg.AdminToken = strings.TrimSpace(section.Key("admin_token").String())
	if metricsCfg.AdminToken != "" && len(metricsCfg.AdminToken) < MinAdminTokenLength {
		return ConfigurationMetrics{}, fmt.Errorf("'admin_token' must be at least %d characters: %w", MinAdminTokenLength, syscall.EINVAL)
	}

	return metricsCfg, nil
}

// parseP2PTimeouts applies the optional transport deadlines, keeping the
// historical defaults when a key is absent.
func parseP2PTimeouts(section *ini.Section, cfg *ConfigurationP2P) error {
	cfg.WriteTimeout, cfg.ReadTimeout = 5, 30
	for key, dst := range map[string]*int{"write_timeout": &cfg.WriteTimeout, "read_timeout": &cfg.ReadTimeout} {
		if !section.HasKey(key) {
			continue
		}
		v, err := section.Key(key).Int()
		if err != nil || v <= 0 {
			return fmt.Errorf("'%s' must be a positive integer: %w", key, syscall.EINVAL)
		}
		*dst = v
	}
	return nil
}

// parseP2PPhiMode validates [p2p] phi_accrual_mode, defaulting to off.
func parseP2PPhiMode(section *ini.Section) (string, error) {
	mode := strings.TrimSpace(section.Key("phi_accrual_mode").String())
	if mode == "" {
		mode = "off"
	}
	switch mode {
	case "off", "warn", "enforce":
		return mode, nil
	default:
		return "", fmt.Errorf("'phi_accrual_mode' must be \"off\", \"warn\", or \"enforce\", got %q: %w", mode, syscall.EINVAL)
	}
}

func p2pBoundedInt(section *ini.Section, key string, def, lower, upper int) (int, error) {
	if !section.HasKey(key) {
		return def, nil
	}
	v, err := section.Key(key).Int()
	if err != nil || v < lower || v > upper {
		return 0, fmt.Errorf("'%s' must be an integer in [%d, %d]: %w", key, lower, upper, syscall.EINVAL)
	}
	return v, nil
}

func p2pBoundedFloat(section *ini.Section, key string, def, lower, upper float64) (float64, error) {
	if !section.HasKey(key) {
		return def, nil
	}
	v, err := section.Key(key).Float64()
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < lower || v > upper {
		return 0, fmt.Errorf("'%s' must be a number in [%v, %v]: %w", key, lower, upper, syscall.EINVAL)
	}
	return v, nil
}

// parseP2PPhiConfig parses and validates the bounded phi-accrual settings
// (#1459). Absent keys keep the default-safe off mode and historical values.
func parseP2PPhiConfig(section *ini.Section, cfg *ConfigurationP2P) error {
	mode, err := parseP2PPhiMode(section)
	if err != nil {
		return err
	}
	window, err := p2pBoundedInt(section, "phi_window_size", 100, 16, 512)
	if err != nil {
		return err
	}
	minSamples, err := p2pBoundedInt(section, "phi_min_samples", 8, 2, 64)
	if err != nil {
		return err
	}
	if minSamples > window {
		return fmt.Errorf("'phi_min_samples' must not exceed 'phi_window_size': %w", syscall.EINVAL)
	}
	threshold, err := p2pBoundedFloat(section, "phi_threshold", 8, 1, 20)
	if err != nil {
		return err
	}
	cfg.PhiAccrualMode = mode
	cfg.PhiWindowSize = window
	cfg.PhiMinSamples = minSamples
	cfg.PhiThreshold = threshold
	return nil
}

// parseLeaseTimeout reads [p2p] lease_timeout (#1636): the S3 delete lease
// path consumes this duration; the native path keeps its caller-supplied
// operation timeout (#666). Unset keeps the 10s default; values outside
// 1..3600 fail with EINVAL naming the key.
func parseLeaseTimeout(section *ini.Section) (int, error) {
	if !section.HasKey("lease_timeout") {
		return 10, nil
	}
	lease, err := section.Key("lease_timeout").Int()
	if err != nil || lease < 1 || lease > 3600 {
		return 0, fmt.Errorf("'lease_timeout' must be an integer between 1 and 3600 seconds: %w", syscall.EINVAL)
	}
	return lease, nil
}

// loadP2PConfig loads the [p2p] section from the configuration.
func loadP2PConfig(section *ini.Section) (ConfigurationP2P, error) {
	var p2pCfg ConfigurationP2P
	var err error

	p2pCfg.Enabled, err = section.Key("enabled").Bool()
	if err != nil {
		p2pCfg.Enabled = false
	}

	p2pCfg.GossipPort = section.Key("gossip_port").String()
	if p2pCfg.GossipPort == "" {
		p2pCfg.GossipPort = "4450"
	}

	p2pCfg.GossipInterval, err = section.Key("gossip_interval").Int()
	if err != nil || p2pCfg.GossipInterval <= 0 {
		p2pCfg.GossipInterval = 1
	}

	p2pCfg.SuspicionTimeout, err = section.Key("suspicion_timeout").Int()
	if err != nil || p2pCfg.SuspicionTimeout <= 0 {
		p2pCfg.SuspicionTimeout = 5
	}

	p2pCfg.Fanout, err = section.Key("fanout").Int()
	if err != nil {
		p2pCfg.Fanout = 0
	}
	// fanout == 0 (default) means adaptive gossip fanout (ceil(ln N)), bounded.
	// A positive fanout is an explicit fixed override. Negative/zero is clamped
	// to adaptive (issue #825).
	if p2pCfg.Fanout < 0 {
		return ConfigurationP2P{}, fmt.Errorf("'fanout' must be >= 0 (0 = adaptive): %w", syscall.EINVAL)
	}

	p2pCfg.PingTimeout, err = section.Key("ping_timeout").Int()
	if err != nil || p2pCfg.PingTimeout <= 0 {
		p2pCfg.PingTimeout = 500
	}

	if perr := parseP2PTimeouts(section, &p2pCfg); perr != nil {
		return ConfigurationP2P{}, perr
	}
	if perr := parseP2PPhiConfig(section, &p2pCfg); perr != nil {
		return ConfigurationP2P{}, perr
	}

	p2pCfg.IndirectPingCount, err = section.Key("indirect_ping_count").Int()
	if err != nil || p2pCfg.IndirectPingCount <= 0 {
		p2pCfg.IndirectPingCount = 3
	}
	if p2pCfg.IndirectPingCount > 10 {
		p2pCfg.IndirectPingCount = 10
	}

	p2pCfg.ScatterGatherTimeout, err = section.Key("scatter_gather_timeout").Int()
	if err != nil || p2pCfg.ScatterGatherTimeout <= 0 {
		p2pCfg.ScatterGatherTimeout = 5
	}

	p2pCfg.LeaseTimeout, err = parseLeaseTimeout(section)
	if err != nil {
		return ConfigurationP2P{}, err
	}

	p2pCfg.TLSCertFile = section.Key("tls_cert_file").String()
	p2pCfg.TLSKeyFile = section.Key("tls_key_file").String()
	p2pCfg.TLSCAFile = section.Key("tls_ca_file").String()

	return p2pCfg, nil
}

// defaultStorageConfig returns the default storage configuration.
func defaultStorageConfig() ConfigurationStorage {
	return ConfigurationStorage{
		Backend:            BackendLocal,
		GCInterval:         300,
		TombstoneRetention: 86400,
		ScrubInterval:      3600,
		VerifyOnRead:       true,
		RebuildInterval:    300,
		DegradedRead:       true,
		RebuildWorkers:     4,
		Durability:         "",
		MultipartUploadTTL: "24h",
		MaxObjectSize:      DefaultMaxObjectSize,
		Compression:        "none",
		CompressionLevel:   5,
		CompressionMinSize: 1024,
	}
}

// storageDurabilityNames are the R3 storage durability mode names (mirrors
// src/storage's enum; kept here so config can validate the enum without
// importing storage, which imports common).
var storageDurabilityNames = map[string]struct{}{
	"fsync":        {},
	"group-commit": {},
	"none":         {},
}

// loadStorageConfig loads the [storage] section from the configuration.
func loadStorageConfig(section *ini.Section) (ConfigurationStorage, error) {
	cfg := defaultStorageConfig()
	if err := loadStorageBackend(section, &cfg); err != nil {
		return ConfigurationStorage{}, err
	}
	if err := loadStorageIntervals(section, &cfg); err != nil {
		return ConfigurationStorage{}, err
	}
	if err := loadStorageDurability(section, &cfg); err != nil {
		return ConfigurationStorage{}, err
	}
	if err := loadStorageCompression(section, &cfg); err != nil {
		return ConfigurationStorage{}, err
	}
	if err := loadStorageLimits(section, &cfg); err != nil {
		return ConfigurationStorage{}, err
	}
	if err := loadStorageS3Fields(section, &cfg); err != nil {
		return ConfigurationStorage{}, err
	}
	if err := validateStorageS3Credentials(&cfg); err != nil {
		return ConfigurationStorage{}, err
	}
	return cfg, nil
}

func loadStorageBackend(section *ini.Section, cfg *ConfigurationStorage) error {
	cfg.Backend = section.Key("backend").String()
	if cfg.Backend == "" {
		cfg.Backend = BackendLocal
	}
	// Incomplete multipart uploads expire after this long (issue #1361); "0"
	// disables reaping, which lets an abandoned upload pin its parts forever.
	if raw := section.Key("multipart_upload_ttl").String(); raw != "" {
		ttl, perr := time.ParseDuration(raw)
		if perr != nil {
			return fmt.Errorf("invalid [storage] multipart_upload_ttl %q: %w", raw, syscall.EINVAL)
		}
		if ttl < 0 {
			return fmt.Errorf("[storage] multipart_upload_ttl must not be negative: %w", syscall.EINVAL)
		}
		cfg.MultipartUploadTTL = raw
	}
	// 🛡️ Validate the backend eagerly so an invalid value (e.g. "foobar") fails
	// at config load time instead of surfacing as a runtime error later (issue #649).
	switch cfg.Backend {
	case BackendLocal, BackendNFS, BackendS3, BackendRaw, BackendVolume, BackendAdaptive:
	default:
		return fmt.Errorf("unsupported storage backend %q (valid: %s, %s, %s, %s, %s, %s): %w", cfg.Backend, BackendLocal, BackendNFS, BackendS3, BackendRaw, BackendVolume, BackendAdaptive, syscall.EINVAL)
	}
	return nil
}

func positiveIntOrDefault(section *ini.Section, key string, def int) int {
	v, err := section.Key(key).Int()
	if err != nil || v <= 0 {
		return def
	}
	return v
}

func positiveInt64OrDefault(section *ini.Section, key string, def int64) int64 {
	v, err := section.Key(key).Int64()
	if err != nil || v <= 0 {
		return def
	}
	return v
}

func loadStorageIntervals(section *ini.Section, cfg *ConfigurationStorage) error {
	cfg.GCInterval = positiveIntOrDefault(section, "gc_interval", 300)
	cfg.TombstoneRetention = positiveIntOrDefault(section, "tombstone_retention", 86400)
	cfg.ScrubInterval = positiveIntOrDefault(section, "scrub_interval", 3600)
	var err error
	cfg.VerifyOnRead, err = section.Key("verify_on_read").Bool()
	if err != nil {
		cfg.VerifyOnRead = true
	}
	cfg.RebuildInterval = positiveIntOrDefault(section, "rebuild_interval", 300)
	cfg.DegradedRead, err = section.Key("degraded_read").Bool()
	if err != nil {
		cfg.DegradedRead = true
	}
	cfg.RebuildWorkers = positiveIntOrDefault(section, "rebuild_workers", 4)
	cfg.AdaptiveThreshold = positiveInt64OrDefault(section, "adaptive_threshold", DefaultAdaptiveThreshold)
	return nil
}

func loadStorageDurability(section *ini.Section, cfg *ConfigurationStorage) error {
	// durability: R3 write-durability profile (R3-C1/R3-G1, #931). Empty
	// defaults to fsync; invalid values are rejected eagerly so writes are
	// never silently configured below the expected durability contract.
	durabilityName := section.Key("durability").String()
	if durabilityName != "" {
		if _, ok := storageDurabilityNames[durabilityName]; !ok {
			return fmt.Errorf("invalid storage durability %q (valid: fsync, group-commit, none): %w", durabilityName, syscall.EINVAL)
		}
		cfg.Durability = durabilityName
	} else {
		cfg.Durability = ""
	}
	return nil
}

func loadStorageCompression(section *ini.Section, cfg *ConfigurationStorage) error {
	// #1426 transparent compression at rest.
	cfg.Compression = section.Key("compression").String()
	if cfg.Compression == "" {
		cfg.Compression = "none"
	}
	if cfg.Compression != "none" && cfg.Compression != "gzip" {
		return fmt.Errorf("invalid storage compression %q (valid: none, gzip): %w", cfg.Compression, syscall.EINVAL)
	}
	if lv, lerr := section.Key("compression_level").Int(); lerr == nil {
		cfg.CompressionLevel = lv
	}
	if cfg.CompressionLevel < 1 || cfg.CompressionLevel > 9 {
		return fmt.Errorf("[storage] compression_level must be in 1..9: %w", syscall.EINVAL)
	}
	if ms, merr := section.Key("compression_min_size").Int64(); merr == nil {
		cfg.CompressionMinSize = ms
	}
	if cfg.CompressionMinSize <= 0 {
		return fmt.Errorf("[storage] compression_min_size must be > 0: %w", syscall.EINVAL)
	}
	return nil
}

func loadStorageLimits(section *ini.Section, cfg *ConfigurationStorage) error {
	if v, verr := section.Key("max_object_size").Int64(); verr == nil {
		cfg.MaxObjectSize = v
	}
	if cfg.MaxObjectSize <= 0 || cfg.MaxObjectSize > MaxObjectSizeCeiling {
		return fmt.Errorf("[storage] max_object_size must be in (0, %d]: %w", MaxObjectSizeCeiling, syscall.EINVAL)
	}
	cfg.VolumeSize = positiveInt64OrDefault(section, "volume_size", DefaultVolumeSizeBytes)
	if cfg.VolumeSize > MaxVolumeSizeBytes {
		return fmt.Errorf("volume_size %d exceeds maximum %d: %w", cfg.VolumeSize, MaxVolumeSizeBytes, syscall.EINVAL)
	}
	return nil
}

func loadStorageS3Fields(section *ini.Section, cfg *ConfigurationStorage) error {
	cfg.S3Endpoint = section.Key("s3_endpoint").String()
	cfg.S3Region = section.Key("s3_region").String()
	cfg.S3Bucket = section.Key("s3_bucket").String()
	cfg.S3AccessKey = section.Key("s3_access_key").String()
	cfg.S3SecretKey = section.Key("s3_secret_key").String()
	cfg.S3ServerAccessKey = section.Key("s3_server_access_key").String()
	cfg.S3ServerSecretKey = section.Key("s3_server_secret_key").String()
	var err error
	cfg.S3PathStyle, err = section.Key("s3_path_style").Bool()
	if err != nil {
		cfg.S3PathStyle = true
	}
	cfg.S3Insecure, err = section.Key("s3_insecure").Bool()
	if err != nil {
		cfg.S3Insecure = false
	}
	cfg.RawDevicePath = section.Key("raw_device_path").String()
	return nil
}

func validateStorageS3Credentials(cfg *ConfigurationStorage) error {
	// issue #656: dedicated S3 gateway SigV4 credentials must be set as a pair
	// and stay within the wire field bounds (PadString rejects >64 bytes).
	if (cfg.S3ServerAccessKey == "") != (cfg.S3ServerSecretKey == "") {
		return fmt.Errorf("'s3_server_access_key' and 's3_server_secret_key' must be configured together: %w", syscall.EINVAL)
	}
	if len(cfg.S3ServerAccessKey) > AuthTokenLength {
		return fmt.Errorf("'s3_server_access_key' length exceeds maximum allowed length of %d bytes", AuthTokenLength)
	}
	if len(cfg.S3ServerSecretKey) > AuthTokenLength {
		return fmt.Errorf("'s3_server_secret_key' length exceeds maximum allowed length of %d bytes", AuthTokenLength)
	}
	return nil
}

// loadDaemons loads all [daemon.*] sections from the configuration.
func loadDaemons(cfg *ini.File) ([]*Daemon, error) {
	var daemons []*Daemon
	for _, sectionName := range cfg.SectionStrings() {
		if !strings.HasPrefix(sectionName, prefixDaemon) {
			continue
		}
		section, err := cfg.GetSection(sectionName)
		if err != nil {
			// This should not happen as we are iterating over existing sections
			return nil, fmt.Errorf("unexpected error getting section %s", sectionName)
		}
		d, err := parseDaemonSection(sectionName, section)
		if err != nil {
			return nil, err
		}
		daemons = append(daemons, d)
	}
	if len(daemons) == 0 {
		return nil, fmt.Errorf("no [%s*] sections found in configuration", prefixDaemon)
	}
	return daemons, nil
}

func parseDaemonSection(sectionName string, section *ini.Section) (*Daemon, error) {
	d := &Daemon{}
	if err := loadDaemonRequiredFields(sectionName, section, d); err != nil {
		return nil, err
	}
	if err := loadDaemonOPRFFields(sectionName, section, d); err != nil {
		return nil, err
	}
	if err := loadDaemonPlacementFields(sectionName, section, d); err != nil {
		return nil, err
	}
	if err := loadDaemonMetricsPort(sectionName, section, d); err != nil {
		return nil, err
	}
	return d, nil
}

func loadDaemonRequiredFields(sectionName string, section *ini.Section, d *Daemon) error {
	requiredFields := map[string]*string{
		"host":               &d.Host,
		"change_replication": &d.ChangeReplication,
		"data":               &d.Data,
		"drive":              &d.Drive,
	}
	keys := make([]string, 0, len(requiredFields))
	for key := range requiredFields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		ptr := requiredFields[key]
		*ptr = section.Key(key).String()
		if *ptr == "" {
			return fmt.Errorf("missing '%s' in section [%s]", key, sectionName)
		}
	}
	return nil
}

func loadDaemonOPRFFields(sectionName string, section *ini.Section, d *Daemon) error {
	d.OPRFShare = section.Key("oprf_share").String()
	if d.OPRFShare != "" {
		if _, err := hex.DecodeString(d.OPRFShare); err != nil {
			return fmt.Errorf("invalid 'oprf_share' in section [%s]: must be valid hex: %w", sectionName, err)
		}
	}
	if v, ok := optionalIntValue(section, "oprf_share_index"); ok {
		d.OPRFShareIndex = v
	}
	return nil
}

func loadDaemonPlacementFields(sectionName string, section *ini.Section, d *Daemon) error {
	d.MetricsBindHost = section.Key("metrics_host").String()
	// failure_domain is optional (R1, #929); empty means the daemon is
	// unclassified and shares the default failure domain with every other
	// unclassified node.
	d.FailureDomain = section.Key("failure_domain").String()
	// weight is optional (R11): heavier nodes own proportionally more data.
	d.Weight = section.Key("weight").MustInt(1)
	if d.Weight < 1 {
		return fmt.Errorf("invalid 'weight' %d in section [%s]: must be >= 1: %w", d.Weight, sectionName, syscall.EINVAL)
	}
	d.Drain = section.Key("drain").MustBool(false)
	d.Tier = strings.TrimSpace(strings.ToLower(section.Key("tier").String()))
	if d.Tier != "" && d.Tier != "hot" && d.Tier != "warm" && d.Tier != "cold" {
		return fmt.Errorf("invalid 'tier' %q in section [%s]: must be hot/warm/cold: %w", d.Tier, sectionName, syscall.EINVAL)
	}
	return nil
}

func loadDaemonMetricsPort(sectionName string, section *ini.Section, d *Daemon) error {
	if key, err := section.GetKey("metrics_port"); err == nil {
		v, e := key.Int()
		if e != nil {
			return fmt.Errorf("invalid 'metrics_port' in section [%s]: %v: %w", sectionName, e, syscall.EINVAL)
		}
		if v < 1 || v > 65535 {
			return fmt.Errorf("invalid 'metrics_port' %d in section [%s]: must be in [1, 65535]: %w", v, sectionName, syscall.EINVAL)
		}
		d.MetricsBindPort = v
	}
	return nil
}

func loadTieringConfig(section *ini.Section) (ConfigurationTiering, error) {
	cfg := ConfigurationTiering{Enabled: section.Key("enabled").MustBool(false)}
	cfg.PreferredTier = strings.TrimSpace(strings.ToLower(section.Key("preferred_tier").String()))
	if cfg.PreferredTier != "" && cfg.PreferredTier != "hot" && cfg.PreferredTier != "warm" && cfg.PreferredTier != "cold" {
		return ConfigurationTiering{}, fmt.Errorf("'preferred_tier' must be hot/warm/cold: %w", syscall.EINVAL)
	}
	if cfg.Enabled && cfg.PreferredTier == "" {
		return ConfigurationTiering{}, fmt.Errorf("'preferred_tier' required when tiering enabled: %w", syscall.EINVAL)
	}
	return cfg, nil
}
