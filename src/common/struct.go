package common

import "time"

// FileMetadata stores the metadata for a file.
type FileMetadata struct {
	// Name is the name of the file.
	Name string
	// Hash is the SHA-256 hash of the file.
	Hash string
	// Size is the size of the file in bytes.
	Size int64
	// RemotePath is the virtual folder or directory path of the file.
	RemotePath string
	// ModTime is the last modification time in Unix nanoseconds.
	// A value of 0 means the modification time is unknown.
	ModTime int64
	// S3Headers holds optional S3 object metadata (Content-Type, Cache-Control,
	// Content-Disposition, Content-Encoding, Expires, and x-amz-meta-* user
	// headers) captured from an S3 PUT and echoed on S3 GET/HEAD. It is additive
	// only: the replication-critical fields above (Name, Hash, Size, RemotePath,
	// ModTime) remain authoritative and are the only fields carried by the fixed
	// momo wire framing. S3 headers are stored at rest per object and propagated
	// between peers as an additive X-Momo-S3-Meta header (base64-encoded), so
	// peers without support simply store/echo no headers.
	S3Headers map[string]string
	// Checksums holds optional additive integrity checksums (issue #903).
	// Protocol-agnostic: any surface maps its client checksums onto these
	// ChecksumRefs, verified centrally by the shared ingest path (getFile) and,
	// opt-in, on retrieval. Like S3Headers, it is additive only: it is carried
	// between peers as an additive extension so peers without support are
	// unaffected, and it is NEVER the content-address (Hash remains that).
	Checksums []ChecksumRef
}

// ReplicationData stores the information about a replication mode change.
type ReplicationData struct {
	// Old is the old replication mode.
	Old int `json:"old"`
	// New is the new replication mode.
	New int `json:"new"`
	// TimeStamp is the timestamp of the replication mode change.
	TimeStamp int64 `json:"timestamp"`
}

// Daemon represents a daemon in the system.
type Daemon struct {
	// Host is the address of the daemon.
	Host string
	// ChangeReplication is the endpoint for changing the replication mode.
	ChangeReplication string
	// Data is the endpoint for data operations.
	Data string
	// Drive is the drive used by the daemon.
	Drive string
	// Weight is the node's placement weight for weighted rendezvous hashing
	// (R11). A heavier node owns proportionally more data. Default 1; must be > 0.
	// A zero value is normalized to 1 so programmatic configs stay valid.
	Weight int
	// Drain removes the node from new placements (weight 0) while its existing
	// blobs migrate to their placement holders.
	Drain bool
	// Tier is the optional capability tag (hot/warm/cold) (#1453).
	Tier string
	// FailureDomain is the optional failure-domain label (rack/zone/DC) of the
	// daemon (R1, #929). Empty means unclassified: the node shares the default
	// failure domain with every other unclassified node.
	FailureDomain string
	// MetricsBindHost is an optional per-daemon bind address (host) for the
	// /metrics endpoint. Empty falls back to the global [metrics] bind host.
	MetricsBindHost string
	// MetricsBindPort is an optional per-daemon bind port for the /metrics
	// endpoint. 0 (unset) falls back to the global [metrics] prometheus_port.
	MetricsBindPort int
	// OPRFShare is the hex-encoded 256-bit Shamir share of the threshold OPRF
	// secret assigned to this daemon. Required when oprf_enabled is true.
	// Each daemon holds a distinct share; no daemon holds the full secret.
	OPRFShare string
	// OPRFShareIndex is the Shamir evaluation point (daemon index + 1) of
	// OPRFShare. Defaults to the daemon's position in the config when unset.
	OPRFShareIndex int
}

// ConfigurationGlobal holds the global configuration for the application.
type ConfigurationGlobal struct {
	// Debug enables or disables debug mode.
	Debug bool
	// Protocol defines the network stack to use (e.g., momo-tcp, momo-quic, s3-tcp).
	Protocol string
	// AuthToken is the authentication token used for node-to-node and client-to-node communication.
	AuthToken string
	// ReplicationOrder is the order of replication modes to use.
	ReplicationOrder []int
	// ClientSideReplicationModes lists mode IDs that require a momo-aware client.
	// External S3 clients (e.g., aws-cli) cannot use these modes; the server
	// downgrades to the next server-side mode in ReplicationOrder per-connection.
	ClientSideReplicationModes []int
	// ReplicationFactor is the number of replicas to maintain for each object.
	ReplicationFactor int
	// MinimumDurabilityFactor is the minimum achievable replica count the
	// metrics-driven controller may select (issue #822). A value of 0 (default)
	// disables the floor so the controller behaves as before. When > 0, the
	// controller refuses to automatically degrade to a mode whose achievable
	// replica count is below this floor, holding the current higher-durability
	// mode and logging the refusal instead of silently losing durability.
	MinimumDurabilityFactor int
	// WriteQuorum is the minimum number of durable replicas required before a
	// write is acknowledged (R3-C2, #931). Default 1; valid range
	// [1, ReplicationFactor]; validated at config load. A write that cannot
	// reach `write_quorum` durable replicas fails instead of silently acking.
	WriteQuorum int
	// PolymorphicSystem enables or disables the polymorphic system.
	PolymorphicSystem bool
	// CACertPath is the path to a PEM-encoded CA certificate file used to verify
	// QUIC/TCP peer certificates and to require client certificates (mutual TLS)
	// on servers. When empty, InsecureSkipVerify is used with a warning.
	CACertPath string
	// TLSCertPath is the path to a PEM-encoded TLS certificate, used for both
	// TCP and QUIC (the QUIC listener presents it instead of a self-signed cert).
	// When empty, TCP connections use plaintext (backward compatible) and QUIC
	// listeners fall back to a self-signed certificate.
	TLSCertPath string
	// TLSKeyPath is the path to a PEM-encoded TLS private key, matching TLSCertPath.
	// When empty, TCP connections use plaintext (backward compatible).
	TLSKeyPath string
	// TLSInsecure skips TLS certificate verification. Defaults to false.
	// When true, QUIC InsecureSkipVerify is used and TCP TLS skip verification.
	// Must be explicitly set to true to opt in; not recommended for production.
	TLSInsecure bool
	// EncryptionEnabled controls whether E2EE encryption is applied to content.
	// When true, all content is encrypted with AES-GCM-256 before storage/transfer.
	EncryptionEnabled bool
	// EncryptionKey is the 64-char hex-encoded 256-bit master encryption key.
	// Required when EncryptionEnabled is true.
	EncryptionKey string
	// EncryptionTenant is the tenant identifier for per-tenant key derivation.
	// Defaults to "default" when empty. Used with HKDF-SHA256 to derive per-tenant keys.
	EncryptionTenant string
	// PlacementEpoch is the operator placement configuration epoch (#1520).
	PlacementEpoch uint64
	// PlacementCrushTree opts into full CRUSH tree placement (#1454).
	PlacementCrushTree bool
	// OPRFEnabled enables threshold-OPRF confidential dedup. Defaults to
	// EncryptionEnabled when not set explicitly.
	OPRFEnabled bool
	// OPRFThreshold is the minimum number of OPRF share evaluations required
	// to derive a content key. Defaults to the number of configured daemons
	// when 0. Must satisfy 1 <= OPRFThreshold <= len(daemons).
	OPRFThreshold int
	// E2EEKey is the 64-hex 256-bit client-held master key for native protocol
	// (momo-tcp/momo-quic) envelope encryption. When set, content is wrapped in
	// a self-describing momo E2EE envelope (per-object data key under this
	// client-held master key) so the serving node never sees plaintext
	// (zero-trust vs the serving node, issue #780). The key is client-held only
	// and must never be the server's EncryptionKey.
	E2EEKey string
	// E2EEKeyID is the key identifier stored in the envelope header. Defaults
	// to "default" when empty.
	E2EEKeyID string
	// AuthBackoffDelay is the base delay (in milliseconds) applied to the
	// adaptive backoff after a failed authentication, per source. A value of 0
	// (default) disables auth throttling entirely so existing behavior is
	// unchanged. When > 0, consecutive failures from a source grow the delay
	// exponentially and, past a threshold, trigger a temporary lockout.
	AuthBackoffDelay int
}

// ConfigurationMomofs holds the momofs distributed metadata configuration (R6, #934).
type ConfigurationMomofs struct {
	// Enabled controls whether the distributed metadata catalog is active.
	// When false (default), momo operates in legacy local-only mode with no
	// distributed metadata, full backward compatibility.
	Enabled bool
	// MetadataReplication is the number of metadata replicas per shard (M).
	// Default 3. Valid range: 1..=cluster_size.
	MetadataReplication int
	// MetadataQuorum is the write quorum (W) for metadata writes.
	// Default (M/2)+1. Valid range: 1..=MetadataReplication.
	MetadataQuorum int
	// MetadataTTL is the TTL for the local metadata cache (Phase 3).
	// Default 60s. A value of 0 disables caching.
	MetadataTTL time.Duration
	// MetadataHintReplaySeconds is how often pending metadata hints are swept
	// for already-ALIVE peers. Default 300; valid range 5..3600 (#1446).
	MetadataHintReplaySeconds int
	// MetadataShardSplitThreshold is the metadata object count that triggers a
	// versioned shard split (#1452); 0 disables (default).
	MetadataShardSplitThreshold int64
	// MetadataShardSplitMax caps shard doubling; 0 uses default 65536.
	MetadataShardSplitMax int
	// MetadataShardSplitDryRun reports split plans without mutating the ring.
	MetadataShardSplitDryRun bool
	// MetadataShardSplitAutoComplete commits a verified split migration (#1519).
	MetadataShardSplitAutoComplete bool
}

// ConfigurationS3 holds the optional [s3] gateway tuning configuration (R10, #938).
type ConfigurationS3 struct {
	// LifecycleWorkerInterval is how often the lifecycle background worker scans
	// versioned/bucketed objects and applies expiration/transition rules.
	// 0 (default) disables the worker.
	LifecycleWorkerInterval time.Duration
	// NotificationRetryMax bounds the number of delivery attempts per webhook
	// notification rule, with exponential backoff between attempts. Default 3;
	// validated at config load to be >= 1.
	NotificationRetryMax int
	// NotificationAllowPrivateEndpoints permits loopback/private webhook targets
	// for S3 notifications (SSRF guard opt-in; default false) (#1538).
	NotificationAllowPrivateEndpoints bool
	// ReadHeaderTimeoutSeconds bounds every S3 HTTP request and response header
	// read, in seconds. Default 10; valid range 1..60 (keeps slowloris
	// protection finite).
	ReadHeaderTimeoutSeconds int
}

// ConfigurationMetrics holds the metrics configuration for the application.
// MinAdminTokenLength is the shortest accepted [metrics] admin_token. Shorter
// values are rejected at load time: a weak bearer token on an administrative
// listener is closer to no token than to protection.
const MinAdminTokenLength = 16

type ConfigurationMetrics struct {
	// Interval is the interval at which to collect metrics.
	Interval int
	// MaxThreshold is the maximum threshold for metrics.
	MaxThreshold float64
	// MinThreshold is the minimum threshold for metrics.
	MinThreshold float64
	// FallbackInterval is the interval at which to fall back to a lower replication mode.
	FallbackInterval int
	// PrometheusPort is the port for the Prometheus /metrics endpoint (0 = disabled).
	PrometheusPort int
	// PrometheusBindHost is the default bind address for the /metrics endpoint.
	// Empty binds all interfaces.
	PrometheusBindHost string
	// EnableLatencyHistograms opts-in the momo_request_latency_seconds and
	// momo_replication_latency_seconds histograms (R5 phase 4, #933). When
	// false (default) there is zero overhead on the request path.
	EnableLatencyHistograms bool
	// AdminToken protects the admin listener (#1289). When set, every endpoint
	// except /health requires "Authorization: Bearer <token>". When empty, the
	// mutating /reload-secrets endpoint is only served on a loopback bind.
	AdminToken string
}

// TenantConfig holds per-tenant configuration (R8, #936).
type TenantConfig struct {
	// ID is the unique tenant identifier (UUID v4).
	ID string
	// MasterKeyID references the root key used to wrap this tenant's KEK.
	MasterKeyID string
	// AuthToken is the opaque auth token for this tenant (tenant_id + HMAC).
	AuthToken string
	// QuotaBytes is the maximum storage bytes for this tenant (0 = unlimited).
	QuotaBytes int64
	// QuotaObjects is the maximum object count for this tenant (0 = unlimited).
	QuotaObjects int64
	// Enabled controls whether this tenant is active.
	Enabled bool
}

// AuditConfig holds the audit logging configuration (R8, #936).
type AuditConfig struct {
	// Enabled controls whether audit logging is active.
	Enabled bool
	// RetentionDays is how long audit log entries are retained before pruning.
	RetentionDays int
}

// ConfigurationP2P holds the P2P transport and gossip configuration.
type ConfigurationP2P struct {
	// Enabled controls whether the P2P transport starts alongside the main listener.
	Enabled bool
	// GossipPort is the port for P2P gossip communication.
	GossipPort string
	// GossipInterval is the heartbeat interval in seconds.
	GossipInterval int
	// SuspicionTimeout is the timeout before a peer is marked suspect, in seconds.
	SuspicionTimeout int
	// Fanout is the number of random peers to gossip to per heartbeat.
	Fanout int
	// PingTimeout is the timeout for a direct ping ack, in milliseconds.
	PingTimeout int
	// IndirectPingCount is the number of peers to ask for indirect pings.
	IndirectPingCount int
	// PhiAccrualMode enables phi-accrual failure detection: off (default),
	// warn (observe only), or enforce (#1459).
	PhiAccrualMode string
	// PhiWindowSize is the bounded inter-arrival sample window (16..512).
	PhiWindowSize int
	// PhiMinSamples is the minimum intervals before phi is scored (2..64).
	PhiMinSamples int
	// PhiThreshold is the phi suspicion threshold (1..20).
	PhiThreshold float64
	// WriteTimeout is the P2P transport write deadline, in seconds. Default 5.
	WriteTimeout int
	// ReadTimeout is the P2P transport read deadline, in seconds. Default 30.
	ReadTimeout int
	// ScatterGatherTimeout is the timeout for scatter-gather queries, in seconds.
	ScatterGatherTimeout int
	// LeaseTimeout is the default lease duration for consensus operations, in seconds.
	LeaseTimeout int
	// TLSCertFile is the path to the TLS certificate file for P2P transport.
	TLSCertFile string
	// TLSKeyFile is the path to the TLS private key file for P2P transport.
	TLSKeyFile string
	// TLSCAFile is the path to the CA certificate file for verifying peer certificates.
	TLSCAFile string
}

// ConfigurationStorage holds the storage and garbage collection configuration.
type ConfigurationStorage struct {
	// Backend selects the storage backend type.
	// Valid values: "local" (default), "nfs", "s3", "raw".
	// An empty string defaults to "local".
	Backend string
	// GCInterval is how often the garbage collector runs, in seconds.
	GCInterval int
	// TombstoneRetention is how long tombstones are kept, in seconds.
	TombstoneRetention int
	// ScrubInterval is how often the background integrity scrub runs, in seconds.
	ScrubInterval int
	// ScrubDepth selects shallow (existence) or deep (hash verify) scrub; default deep.
	ScrubDepth string
	// VerifyOnRead re-derives the blob SHA-256 at read EOF and fails reads when
	// the content no longer matches its address key. Defaults to true (issue #924).
	VerifyOnRead bool
	// RebuildInterval is how often the background self-heal rebuild loop runs,
	// in seconds (R2, #930). 0 or negative falls back to the default (300).
	RebuildInterval int
	// DegradedRead enables survivor-set read fallback when a blob's local copy
	// is missing but a verified survivor replica holds it (R2-C1, #930).
	// Defaults to true.
	DegradedRead bool
	// RebuildWorkers bounds the number of concurrent blob repairs in a single
	// rebuild pass (R2-C6, #930). 0 or negative falls back to the default (4).
	RebuildWorkers int
	// Durability is the R3 write-durability profile (R3-C1, #931):
	// "fsync" (default), "group-commit", or "none". Empty defaults to fsync.
	// Invalid values are rejected at config load.
	Durability string
	// MultipartUploadTTL is how long an incomplete S3 multipart upload keeps its
	// spooled parts before the reaper discards them, as a Go duration
	// (default "24h"; "0" disables reaping). Idle sessions and orphaned spill
	// directories both expire (issue #1361).
	MultipartUploadTTL string
	// AdaptiveThreshold is the object-size boundary (bytes) used by the
	// "adaptive" backend (R-VS, #1128): blobs at or below it are packed into
	// volume superblocks, larger ones go to the per-blob local layout.
	// 0 or negative falls back to the default (1 MiB).
	AdaptiveThreshold int64
	// Compression selects transparent at-rest blob compression: "none"
	// (default) or "gzip". Invalid values fail config load (#1426).
	Compression string
	// CompressionLevel is the gzip level (1..9, default 5) (#1426).
	CompressionLevel int
	// CompressionMinSize is the minimum plaintext size (bytes, >0, default
	// 1024) eligible for compression (#1426).
	CompressionMinSize int64
	// MaxObjectSize is the object-size limit in bytes enforced by this store
	// and every surface above it. Default 1 GiB; the ceiling is 5 TiB.
	MaxObjectSize int64
	// InlineMaxSize stores payloads of this size or smaller inline in metadata
	// (#1462); 0 disables (default). Valid 0..65536.
	InlineMaxSize int64
	// LargeObjectStripeSize enables opt-in large-object striping (#1463); 0 disabled.
	LargeObjectStripeSize int64
	// MetadataSnapshotIntervalSeconds schedules whole metadata snapshots (#1457); 0 disables.
	MetadataSnapshotIntervalSeconds int
	// MetadataSnapshotKeep keeps the newest N scheduled snapshots (default 7).
	MetadataSnapshotKeep int
	// VolumeSize is the size (bytes) at which a volume superblock is sealed
	// and a new active volume is started (R-VS, #1128). 0 defaults to 1 GiB;
	// values above MaxVolumeSize (32 GiB) are rejected.
	VolumeSize int64
	// S3Endpoint is the S3-compatible API endpoint URL.
	S3Endpoint string
	// S3Region is the S3 region name.
	S3Region string
	// S3Bucket is the S3 bucket name for blob storage.
	S3Bucket string
	// S3AccessKey is the S3 access key ID for authentication.
	S3AccessKey string
	// S3SecretKey is the S3 secret access key for authentication.
	S3SecretKey string
	// S3ServerAccessKey is the SigV4 access key ID accepted by this node's S3
	// gateway for inbound external clients. When set, inbound SigV4 requests
	// must present this access key and be signed with S3ServerSecretKey,
	// decoupling gateway credentials from the momo auth token (issue #656).
	// When empty, the legacy single-token mode applies: access key and secret
	// are both derived from the global auth token.
	S3ServerAccessKey string
	// S3ServerSecretKey is the SigV4 secret key used to verify inbound SigV4
	// signatures against this node's S3 gateway. Only meaningful together with
	// S3ServerAccessKey (issue #656).
	S3ServerSecretKey string
	// S3PathStyle uses path-style addressing (bucket in URL path) instead of virtual-host style.
	S3PathStyle bool
	// S3Insecure allows an http:// S3 endpoint (cleartext). Defaults to false;
	// when false, an http:// endpoint is rejected to prevent silent credential
	// and payload disclosure. When true, a prominent warning is logged at
	// startup. https:// endpoints are always accepted regardless of this flag.
	S3Insecure bool
	// RawDevicePath is the path to the raw block device for blob storage.
	// Overrides Daemon.Drive if set.
	RawDevicePath string
}

// SecretsSource represents the source type for secret resolution.
type SecretsSource string

const (
	// SecretsSourceEnv reads secrets from environment variables (MOMO_<NAME>).
	SecretsSourceEnv SecretsSource = "env"
	// SecretsSourceFile reads secrets from a config file (e.g., momo.conf).
	SecretsSourceFile SecretsSource = "file"
	// SecretsSourceVault reads secrets from HashiCorp Vault.
	SecretsSourceVault SecretsSource = "vault"
	// SecretsSourceAWS reads secrets from AWS Secrets Manager.
	SecretsSourceAWS SecretsSource = "aws-sm"
	// SecretsSourceGCP reads secrets from GCP Secret Manager.
	SecretsSourceGCP SecretsSource = "gcp-sm"
	// SecretsSourceAzure reads secrets from Azure Key Vault.
	SecretsSourceAzure SecretsSource = "azure-kv"
)

// SecretsSourceConfig holds configuration for a single secret source.
type SecretsSourceConfig struct {
	// Source is the type of secret source.
	Source SecretsSource
	// EnvPrefix is the prefix for environment variables (default: "MOMO_").
	EnvPrefix string
	// FilePath is the path to the config file for file source.
	FilePath string
	// Vault configuration
	VaultAddress string
	VaultToken   string
	VaultPath    string
	VaultMount   string
	// AWS Secrets Manager configuration
	AWSRegion     string
	AWSSecretName string
	// GCP Secret Manager configuration
	GCPProjectID string
	GCPSecretID  string
	GCPVersion   string
	// Azure Key Vault configuration
	AzureVaultURL   string
	AzureSecretName string
	AzureVersion    string
}

// SecretsConfig holds the configuration for secret management.
type SecretsConfig struct {
	// Enabled controls whether the secrets management system is active.
	// When false, static config values are used directly.
	Enabled bool
	// Sources is the ordered list of secret sources to try (first hit wins).
	// Example: ["env", "file", "vault"]
	Sources []SecretsSource
	// SourceConfigs holds per-source configuration.
	SourceConfigs map[SecretsSource]SecretsSourceConfig
	// RotationInterval is the interval for automatic key rotation (e.g., "90d").
	// Empty disables scheduled rotation.
	RotationInterval time.Duration
	// RotationGracePeriod is how long old keys remain active after rotation.
	// Default 24h. Keys are marked retired after this period.
	RotationGracePeriod time.Duration
	// EnvPrefix is the prefix for environment variables (default: "MOMO_").
	// Deprecated: use SourceConfigs[env].EnvPrefix instead.
	EnvPrefix string
	// FilePath is the path to the config file for file source.
	// Deprecated: use SourceConfigs[file].FilePath instead.
	FilePath string
}

// KeyStatus represents the lifecycle status of a key.
type KeyStatus string

const (
	// KeyStatusActive is the currently active key for encryption/signing.
	KeyStatusActive KeyStatus = "active"
	// KeyStatusRetired is a retired key kept for decryption of existing data.
	KeyStatusRetired KeyStatus = "retired"
	// KeyStatusCompromised marks a key as compromised (emergency rotation).
	KeyStatusCompromised KeyStatus = "compromised"
	// KeyStatusPendingRotation is a key generated but not yet activated.
	KeyStatusPendingRotation KeyStatus = "pending_rotation"
)

// KeyEntry represents a versioned key in the registry.
type KeyEntry struct {
	// KeyID is the unique identifier for this key version (UUID v4).
	KeyID string
	// Purpose is the key's purpose: "encryption", "auth", "e2ee", "oprf".
	Purpose string
	// Version is the monotonically increasing version number.
	Version int
	// Material is the key material (plaintext for in-memory, encrypted at rest).
	Material []byte
	// Algorithm is the key algorithm: "AES-256-GCM", "HMAC-SHA256", "OPRF-Shamir".
	Algorithm string
	// Status is the lifecycle status of the key.
	Status KeyStatus
	// CreatedAt is when this key version was created.
	CreatedAt time.Time
	// RotatedAt is when this key was rotated out (nil if still active).
	RotatedAt *time.Time
	// TenantID is the tenant this key belongs to (empty for global keys).
	TenantID string
	// OPRFShareIndex is the Shamir share index for OPRF keys.
	OPRFShareIndex int
}

// Configuration holds the overall configuration for the application.
type Configuration struct {
	// Daemons is a list of daemons in the system.
	Daemons []*Daemon
	// Global is the global configuration.
	Global ConfigurationGlobal
	// Metrics is the metrics configuration.
	Metrics ConfigurationMetrics
	// P2P is the P2P transport configuration.
	P2P ConfigurationP2P
	// Storage is the storage and GC configuration.
	Storage ConfigurationStorage
	// Tenants maps tenant ID to per-tenant configuration (R8, #936).
	Tenants map[string]*TenantConfig

	// ACLs maps bucket name to its configured access control list (#1325).
	// Seeded into the store at startup; object-level ACLs remain API-only.
	ACLs map[string]*BucketACL
	// Audit is the audit logging configuration (R8, #936).
	Audit AuditConfig
	// Momofs is the optional [momofs] FUSE configuration.
	Momofs ConfigurationMomofs
	// Adaptive is the optional [adaptive] self-tuning configuration (#1145).
	Adaptive ConfigurationAdaptive
	// ReplicationOrder is the optional [replication_order] self-tuning
	// configuration (#1146). Disabled by default.
	ReplicationOrder ConfigurationReplicationOrder
	// Secrets is the secrets management configuration (R9, #937).
	Secrets SecretsConfig
	// S3 is the optional [s3] gateway tuning configuration (R10, #938).
	S3 ConfigurationS3
	// Rebalance is the optional [rebalance] configuration (R11, #1143).
	Rebalance ConfigurationRebalance
	// Tiering is the optional [tiering] capability placement configuration (#1453).
	Tiering ConfigurationTiering
	// LoadRedirect is the optional [load_redirect] config (#1451).
	LoadRedirect ConfigurationLoadRedirect
	// AutoDrain is the optional [auto_drain] self-drain config (#1450).
	AutoDrain ConfigurationAutoDrain
	// Consistency is the optional [consistency] read policy config (#1443).
	Consistency ConfigurationConsistency
	// RecoveryQoS is the optional [recovery_qos] background scheduler (#1439).
	RecoveryQoS ConfigurationRecoveryQoS
	// Cache is the optional [cache] server read-cache config (#1466).
	Cache ConfigurationCache
	// ClientCache is the optional [client_cache] persistent client cache (#1466).
	ClientCache ConfigurationClientCache
	// Pins is the optional [pins] GC-pin policy config (#1577).
	Pins ConfigurationPins
	// CoordinationFailover holds the proactive coordination handoff settings.
	CoordinationFailover ConfigurationCoordinationFailover
	// Coordination holds the distributed-coordination election settings.
	Coordination ConfigurationCoordination
	// Server holds the optional [server] network-deadline tuning.
	Server ConfigurationServer
}

// ConfigurationServer externalises network deadlines and the replication
// acceptance cap that were previously hardcoded (#1149 Phase 4). Zero values
// fall back to the historical defaults, so an absent section changes nothing.
type ConfigurationServer struct {
	// HandshakeTimeout is the deadline for the protocol handshake, in seconds.
	// Default 10.
	HandshakeTimeout int
	// MetadataDeadline is the deadline for receiving an object's metadata after
	// a handshake, in seconds. Default 60.
	MetadataDeadline int
	// MaxConcurrentConnections bounds simultaneous replication connections
	// accepted by the propagation server. Default 1000. This is the
	// replication bound; admission capacity is sized separately (#1448).
	MaxConcurrentConnections int
	// ConnectionCapacityModel selects the admission per-connection memory
	// estimate: "fixed" (default, historical 4 MiB) or "derived" (opt-in
	// buffer-based estimate, #1448).
	ConnectionCapacityModel string
	// HomeostasisIntervalSeconds is how often the admission controller samples
	// host CPU/memory pressure, in seconds. Default 10.
	HomeostasisIntervalSeconds int
	// DialTimeoutSeconds is the outbound TCP dial timeout, in seconds.
	// Default 10.
	DialTimeoutSeconds int
	// IdleTimeoutSeconds is the rolling idle timeout applied to outbound
	// connections and native protocol communicators, in seconds. Default 30.
	IdleTimeoutSeconds int
	// NativeControlTimeoutSeconds is the control read/write and short
	// operation deadline for native momo-tcp/momo-quic communicators, in
	// seconds. Default 5.
	NativeControlTimeoutSeconds int
	// NativeOperationTimeoutSeconds is the longer native protocol operation
	// deadline (OPRF evaluation/read, delete lease acquisition), in seconds.
	// Default 10.
	NativeOperationTimeoutSeconds int
	// QUICAcceptTimeoutSeconds bounds QUIC listener connection and stream
	// acceptance, in seconds. Default 30; valid range 1..300.
	QUICAcceptTimeoutSeconds int
	// HomeostasisModerateWater is the CPU/memory percentage above which the
	// admission limit drops to HomeostasisModerateLimit. Default 80.
	HomeostasisModerateWater int
	// HomeostasisCriticalWater is the CPU/memory percentage above which the
	// admission limit drops to HomeostasisCriticalLimit. Default 90.
	HomeostasisCriticalWater int
	// HomeostasisModerateLimit is the admission limit as a percentage of
	// capacity above the moderate water mark. Default 50.
	HomeostasisModerateLimit int
	// HomeostasisCriticalLimit is the admission limit as a percentage of
	// capacity above the critical water mark. Default 25.
	HomeostasisCriticalLimit int
	// ReplicationForwardTimeoutSeconds is the base deadline for replication
	// forwarders to finish and ACK, in seconds. Default 30.
	ReplicationForwardTimeoutSeconds int
	// ReplicationForwardMinRateMiB sizes the forwarding deadline by object
	// size (MiB/s). Default 10; 0 disables size scaling.
	ReplicationForwardMinRateMiB int
	// ReplicationForwardMaxTimeoutSeconds caps the size-scaled forwarding
	// deadline, in seconds. Default 600; must be at least the base.
	ReplicationForwardMaxTimeoutSeconds int
}

// ConfigurationCoordination controls lease-based election of coordination roles
// (#1144). Disabled keeps the legacy behaviour: only node 0 runs the
// polymorphic replication-mode controller.
type ConfigurationCoordination struct {
	// Enabled elects a metrics-controller lease holder on every node instead of
	// pinning the role to node 0. Default false.
	Enabled bool
	// MetricsControllerLeaseTTL is the lease duration in seconds. A node renews
	// at a third of it and takes over after a holder stops renewing. Default 30.
	MetricsControllerLeaseTTL int
	// PropagationTimeout is how long a replication-mode broadcast waits for a
	// peer acknowledgement, in seconds. Default 11.
	PropagationTimeout int
}

// ConfigurationCoordinationFailover controls proactive coordination handoff:
// a node that is running out of CPU, memory or goroutines resigns its leases so
// a healthy peer can take over (coordinator failover Phase 2, #1148).
type ConfigurationCoordinationFailover struct {
	// Enabled starts the health monitor. Default false.
	Enabled bool
	// Interval is how often the node samples its own health, in seconds.
	Interval int
	// CPUThreshold is the CPU percentage that triggers resignation (0 disables).
	CPUThreshold float64
	// MemoryThreshold is the memory percentage that triggers resignation
	// (0 disables).
	MemoryThreshold float64
	// GoroutineThreshold is the goroutine count that triggers resignation
	// (0 disables).
	GoroutineThreshold int
	// Cooldown suppresses repeated resignations while the node stays unhealthy,
	// in seconds.
	Cooldown int
}

// ConfigurationRecoveryQoS controls the shared background I/O scheduler (#1439).
type ConfigurationRecoveryQoS struct {
	Enabled              bool
	ScrubBytesPerSec     float64
	ScrubOpsPerSec       float64
	RebuildBytesPerSec   float64
	RebuildOpsPerSec     float64
	RebalanceBytesPerSec float64
	RebalanceOpsPerSec   float64
	MaxConcurrency       int
	PauseLatencyMs       float64
	ResumeLatencyMs      float64
	DiskPausePercent     float64
}

// ConfigurationTiering controls opt-in capability-tier placement (#1453).
type ConfigurationTiering struct {
	Enabled       bool
	PreferredTier string
}

// ConfigurationConsistency controls read consistency policy (#1443):
// read_quorum is any (default), quorum, or all.
type ConfigurationConsistency struct {
	ReadQuorum string
}

// ConfigurationAutoDrain controls opt-in apoptosis-style self-drain (#1450).
type ConfigurationAutoDrain struct {
	Enabled         bool
	IntervalSeconds int
	DiskPercent     float64
	MemoryPercent   float64
	GoroutineCount  int
	ReadLatencyMs   float64
	SustainSamples  int
	CooldownSeconds int
	TimeoutSeconds  int
}

// ConfigurationCache controls the opt-in bounded server read cache (#1466).
type ConfigurationCache struct {
	Enabled    bool
	MaxBytes   int64
	TTLSeconds int
}

// ConfigurationClientCache controls the opt-in persistent client cache (#1466).
type ConfigurationClientCache struct {
	Enabled    bool
	Dir        string
	MaxBytes   int64
	TTLSeconds int
}

// ConfigurationPins controls the opt-in auto-pin write policy (#1577): writes
// whose namespace name starts with one of Prefixes are pinned for ExpiryDays
// days (0 = no expiry). Empty Prefixes disables the policy.
type ConfigurationPins struct {
	Prefixes   []string
	ExpiryDays int
}

// ConfigurationLoadRedirect controls opt-in load-aware read redirection (#1451).
// It is a read-only hint: redirects never change durability or placement.
type ConfigurationLoadRedirect struct {
	Enabled                bool
	LocalDiskSaturated     float64
	LocalInflightSaturated int
	CooldownSeconds        int
	CohesionRatio          float64
	CohesionMinPeers       int
}

// ConfigurationRebalance controls the stigmergic, coordinator-free blob
// shedding loop (R11, #1143). It only ever relocates bytes that a peer has
// acknowledged; it never deletes the last copy.
type ConfigurationRebalance struct {
	// Enabled starts the shedding loop. Default false.
	Enabled bool
	// Interval is how often the loop evaluates disk pressure, in seconds.
	Interval int
	// DiskHighWater is the used-disk percentage that starts shedding.
	DiskHighWater float64
	// DiskLowWater is the used-disk percentage at which shedding stops.
	DiskLowWater float64
	// MaxShedPerCycle bounds how many blobs move in one evaluation.
	MaxShedPerCycle int
	// MaxBandwidthMbps caps rebalance traffic; 0 means unlimited.
	MaxBandwidthMbps float64
	// PeerDiskSaturatedPercent marks a destination peer as saturated for target
	// selection. Default 95.
	PeerDiskSaturatedPercent float64
	// PeerInflightSaturated marks a destination peer as saturated above this
	// in-flight request count. Default 1000.
	PeerInflightSaturated int
	// DomainProbeScanCap bounds how many blobs one failure-domain pass probes.
	// Default 64.
	DomainProbeScanCap int
	// DomainProbeConcurrency bounds in-flight blob-presence probes per blob.
	// Default 8.
	DomainProbeConcurrency int
	// DomainCycleBudgetSeconds caps one failure-domain pass. Default 10.
	DomainCycleBudgetSeconds int
	// PlacementScanCap bounds how many blobs one weight/placement pass
	// examines. Default 64.
	PlacementScanCap int
	// DryRun logs intended migrations without pushing or dropping bytes.
	DryRun bool
	// AccessHeatEnabled makes R11 shed selection prefer cold blobs using the
	// bounded in-memory access-heat sketch (#1442). Default false keeps the
	// historical oldest-write coldness proxy.
	AccessHeatEnabled bool
}

// Permission represents a S3/bucket operation permission.
type Permission string

const (
	PermRead   Permission = "read"   // GET, HEAD, LIST
	PermWrite  Permission = "write"  // PUT, POST, COPY, DELETE
	PermAdmin  Permission = "admin"  // bucket config, versioning, lifecycle
	PermDelete Permission = "delete" // DELETE (explicit)
)

// ACLEntry represents a single access control entry for a bucket or object.
type ACLEntry struct {
	// TenantID is the tenant this ACL applies to. Empty string = all tenants (global).
	TenantID string
	// Permission is the allowed operation.
	Permission Permission
	// Effect is "allow" or "deny". Default "allow" if empty.
	Effect string
}

// BucketACL holds the ACL for a bucket.
type BucketACL struct {
	// Bucket is the bucket name.
	Bucket string
	// Entries are the ACL entries for this bucket.
	Entries []ACLEntry
}

// ObjectACL holds the ACL for a specific object.
type ObjectACL struct {
	// Key is the object key.
	Key string
	// Entries are the ACL entries for this object.
	Entries []ACLEntry
}

// ACLConfig holds the ACL configuration for a bucket.
type ACLConfig struct {
	// Enabled controls whether ACL enforcement is active.
	Enabled bool
	// DefaultEffect is the default effect when no ACL matches ("allow" or "deny").
	DefaultEffect string
}

// AuditLogEntry represents an immutable audit log entry (R8, #936).
type AuditLogEntry struct {
	Timestamp int64  `json:"timestamp"` // Unix nanoseconds
	TenantID  string `json:"tenant_id"`
	Identity  string `json:"identity"`   // e.g., "aws-cli", "momo-cli", "peer-3"
	Operation string `json:"operation"`  // e.g., "PutObject", "GetObject", "DeleteObject"
	Resource  string `json:"resource"`   // e.g., "bucket/key"
	Outcome   string `json:"outcome"`    // "success" or "failure"
	RequestID string `json:"request_id"` // Correlation ID
	PrevHash  string `json:"prev_hash"`  // SHA-256 of previous entry (hex)
	EntryHash string `json:"entry_hash"` // SHA-256 of this entry (hex)
}

// ConfigurationAdaptive holds the self-tuning control-loop configuration
// (#1145). Disabled by default: with adaptive off, the configured
// [metrics] max_threshold/min_threshold are used verbatim.
type ConfigurationAdaptive struct {
	// Enabled turns adaptive thresholds on.
	Enabled bool
	// Alpha is the EWMA smoothing factor in (0, 1].
	Alpha float64
	// MinSamples is how many observations must be collected before a learned
	// threshold replaces the configured one.
	MinSamples int
	// PersistInterval is how often learned thresholds are written to disk, in
	// seconds. Zero disables persistence.
	PersistInterval int
}

// ConfigurationReplicationOrder holds the self-tuning replication-mode ordering
// configuration (#1146). Disabled by default: with enabled off, the static
// config [global] replication_order is used verbatim.
type ConfigurationReplicationOrder struct {
	// Enabled turns self-tuning replication-mode ordering on.
	Enabled bool
	// ReevaluateSeconds is how often the mode order is recomputed from the
	// observed per-mode performance, in seconds. Default 600 (10 minutes).
	ReevaluateSeconds int
	// Alpha is the EWMA smoothing factor in (0, 1].
	Alpha float64
	// MinSamples is how many observations must be collected before a mode's
	// score is considered reliable.
	MinSamples int
	// SuccessWeight is the weight of the success-rate component (0..1).
	SuccessWeight float64
	// LatencyWeight is the weight of the inverse-latency component (0..1).
	LatencyWeight float64
	// ThroughputWeight is the weight of the throughput component (0..1).
	ThroughputWeight float64
	// ErrorWeight is the weight of the error-rate component (0..1).
	ErrorWeight float64
	// ObservationSource selects whether the tracker ranks modes from controller
	// switch broadcasts only ("control_plane", default) or also controller-local
	// completed data-path uploads ("data_path").
	ObservationSource string
	// UnmeasuredLatencyPrior is the neutral latency score (0..1) used before a
	// mode has latency samples. Default 0.5.
	UnmeasuredLatencyPrior float64
	// Mode is the rollout mode: off, warn (observe_only alias), or auto.
	// Legacy enabled=true with no mode maps to auto.
	Mode string
	// MinScoreDelta is the hysteresis margin required before a challenger
	// overtakes an incumbent. 0 disables hysteresis. Default 0.05.
	MinScoreDelta float64
	// MaxOrderChanges bounds accepted order changes per window. 0 disables.
	// Default 3.
	MaxOrderChanges int
	// OrderChangeWindowSeconds is the circuit-breaker window in seconds.
	// Default 3600.
	OrderChangeWindowSeconds int
	// SampleEveryN records only every Nth data-path observation. Default 1.
	SampleEveryN int
	// NodeLocalObservation lets every node record local observations even
	// when not the controller. Default false.
	NodeLocalObservation bool
	// GossipAggregation merges newer peer mode digests from SWIM gossip into
	// the controller tracker. Default false.
	GossipAggregation bool
	// ScoreDecaySeconds is the interval for decaying stale sample confidence
	// toward the neutral prior. 0 disables decay.
	ScoreDecaySeconds int
	// ScoreDecayFactor is the fraction in (0,1] applied per decay step.
	ScoreDecayFactor float64
	// PersistIntervalSeconds persists tracker stats to BoltDB at this interval.
	// 0 keeps stats in memory only.
	PersistIntervalSeconds int
	// SizeBuckets are ascending positive byte thresholds separating payload
	// size buckets. Empty means one bucket for all sizes.
	SizeBuckets []int64
	// PromotionPolicy selects how refreshOrder reacts to a new order:
	// "promote_top" (default) switches to the new top mode when allowed;
	// "follow_active" only realigns currentIndex.
	PromotionPolicy string
	// CanaryIntervalSeconds probes CanaryMode periodically when > 0.
	CanaryIntervalSeconds int
	// CanaryMode is the mode probed when CanaryIntervalSeconds elapses; -1 disables.
	CanaryMode int
}

// IsAuto reports whether computed order changes may mutate the live order.
func (c ConfigurationReplicationOrder) IsAuto() bool {
	return c.Enabled && (c.Mode == ReplicationOrderModeAuto || c.Mode == "")
}

// IsWarn reports whether rankings are computed in observe-only mode.
func (c ConfigurationReplicationOrder) IsWarn() bool {
	return c.Enabled && c.Mode == ReplicationOrderModeWarn
}
