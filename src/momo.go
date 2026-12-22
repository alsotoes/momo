package main

import (
	"compress/gzip"
	"context"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/client"
	"github.com/alsotoes/momo/src/common"
	momocrypto "github.com/alsotoes/momo/src/crypto"
	"github.com/alsotoes/momo/src/metrics"
	"github.com/alsotoes/momo/src/momofs"
	"github.com/alsotoes/momo/src/server"
	"github.com/alsotoes/momo/src/storage"
	"github.com/alsotoes/momo/src/transport"
)

const msgIndexOutOfRange = "index out of range"

// Exit codes for distinct failure classes (issue #935, R7)
const (
	ExitGenericError = 1 // Unclassified failure (backward compatible)
	ExitConfigError  = 2 // Configuration error (missing/invalid config, flags)
	ExitNetworkError = 3 // Network bind/connect failure
	ExitStorageError = 4 // Storage initialization or disk full (ENOSPC)
	ExitCryptoError  = 5 // Encryption key decode/derivation, TLS
	ExitP2PError     = 6 // P2P gossip/lease failure
)

// fatalExit logs the error and exits with the specified code.
// Replaces log.Fatalf which always exits with code 1.
func fatalExit(code int, format string, v ...any) {
	log.Printf("FATAL: "+format, v...)
	os.Exit(code)
}

func main() {
	Run()
}

// Run is the main entry point for the momo application.
// It parses command-line flags to determine whether to run in client or server mode.
//
// In client mode, it connects to the server and uploads a file.
// In server mode, it starts the server, which listens for incoming connections
// and handles file uploads and replication.
//
// The following command-line flags are available:
//
//	-imp: Server, client or metric server impersonation (default: "client").
//	-id: Server daemon id (default: -1).
//	-file: File path to upload (default: "/tmp/momo").
//	-config: Path to the configuration file (default: "conf/momo.conf").
//	-mode: Replication mode code for "repl" impersonation.
func Run() {
	flags := parseMomoFlags()
	cfg, err := common.GetConfig(flags.configPath)
	if err != nil {
		fatalExit(ExitConfigError, "Failed to get config: %v", common.SanitizeLog(err.Error()))
	}
	common.LogStdOut(cfg.Global.Debug)
	validateMomoFlags(cfg, flags)
	dispatchMomoCommand(cfg, flags)
}

type momoFlags struct {
	impersonation  string
	serverID       int
	filePath       string
	configPath     string
	config2Path    string
	mode           int
	remotePath     string
	e2eeKey        string
	e2eeKeyID      string
	outPath        string
	mountPoint     string
	fsData         string
	backupOutput   string
	backupCompress bool
	restoreInput   string
	restoreForce   bool
}

func parseMomoFlags() momoFlags {
	impersonation := flag.String("imp", "client", "Server, client, metric server, replication changer (repl), backup, or restore impersonation")
	serverID := flag.Int("id", -1, "Server daemon id")
	filePath := flag.String("file", "/tmp/momo", "File path to upload")
	configPath := flag.String("config", "conf/momo.conf", "Path to the configuration file")
	config2Path := flag.String("config2", "", "Second configuration file for placement-diff")
	mode := flag.Int("mode", -1, "Replication mode to set (used with -imp repl)")
	remotePath := flag.String("remote-path", "", "Remote virtual directory path to upload the file to")
	e2eeKey := flag.String("e2ee-key", "", "64-hex 256-bit E2EE master key for envelope encrypt/decrypt (client-held, never shared with the server); applies to native client mode and the S3 s3enc/s3dec impersonations")
	e2eeKeyID := flag.String("e2ee-key-id", "", "Key identifier stored in the envelope (default: \"default\")")
	outPath := flag.String("out", "", "Output path for -imp s3enc / s3dec")
	mountPoint := flag.String("fs-mount", "", "Mount point for -imp fs (momofs FUSE)")
	fsData := flag.String("fs-data", "", "Optional data directory override for -imp fs (default: daemon data dir from config)")
	backupOutput := flag.String("backup-output", "", "Output file path for -imp backup")
	backupCompress := flag.Bool("backup-compress", false, "Compress backup with gzip")
	restoreInput := flag.String("restore-input", "", "Input backup file path for -imp restore")
	restoreForce := flag.Bool("restore-force", false, "Overwrite existing database when restoring")
	flag.Parse()
	return momoFlags{
		impersonation: *impersonation, serverID: *serverID, filePath: *filePath,
		configPath: *configPath, config2Path: *config2Path, mode: *mode,
		remotePath: *remotePath, e2eeKey: *e2eeKey, e2eeKeyID: *e2eeKeyID,
		outPath: *outPath, mountPoint: *mountPoint, fsData: *fsData,
		backupOutput: *backupOutput, backupCompress: *backupCompress,
		restoreInput: *restoreInput, restoreForce: *restoreForce,
	}
}

func validateMomoFlags(cfg common.Configuration, flags momoFlags) {
	if flags.impersonation == "server" && (flags.serverID >= len(cfg.Daemons) || flags.serverID < 0) {
		fatalExit(ExitConfigError, msgIndexOutOfRange)
	}
	if flags.impersonation == "repl" && flags.serverID != -1 && (flags.serverID >= len(cfg.Daemons) || flags.serverID < 0) {
		fatalExit(ExitConfigError, msgIndexOutOfRange)
	}
}

func dispatchMomoCommand(cfg common.Configuration, flags momoFlags) {
	switch flags.impersonation {
	case "client":
		runClientCommand(cfg, flags)
	case "server":
		runServerCommand(cfg, flags)
	case "placement-diff":
		runPlacementDiffCommand(cfg, flags)
	case "repl":
		runReplCommand(cfg, flags)
	case "s3enc", "s3dec":
		runS3EnvelopeCommand(flags)
	case "fs":
		runFuseCommand(cfg, flags)
	case "backup":
		runBackupCommand(cfg, flags)
	case "restore":
		runRestoreCommand(flags)
	case "rotate-secrets":
		runRotateSecretsCommand(cfg, flags)
	default:
		fatalExit(ExitConfigError, "*** ERROR: Option unknown: %s", common.SanitizeLog(flags.impersonation))
	}
}

func runClientCommand(cfg common.Configuration, flags momoFlags) {
	serverID := flags.serverID
	if serverID == -1 {
		serverID = selectPrimaryServer(cfg, flags.filePath)
	}
	if serverID >= len(cfg.Daemons) || serverID < 0 {
		fatalExit(ExitConfigError, msgIndexOutOfRange)
	}
	// Envelope E2EE (zero-trust): client-held key for the native protocol.
	// This overrides config values so the CLI flag is the source of truth;
	// the key never leaves the client and is never persisted to the server.
	if flags.e2eeKey != "" {
		cfg.Global.E2EEKey = flags.e2eeKey
	}
	if flags.e2eeKeyID != "" {
		cfg.Global.E2EEKeyID = flags.e2eeKeyID
	}
	var wg sync.WaitGroup
	wg.Add(1)
	uploadErr := client.Connect(&wg, cfg, flags.filePath, client.ConnectOptions{RemotePath: flags.remotePath, ServerID: serverID, Timestamp: time.Now().UnixNano(), ReplicationFactor: cfg.Global.ReplicationFactor})
	wg.Wait()
	if uploadErr != nil {
		// Rule 9: never report a stored object that was not stored. The exit
		// code is what a script sees, so the failure must reach it.
		fatalExit(ExitNetworkError, "Upload of %s failed: %v", common.SanitizeLog(flags.filePath), common.SanitizeLog(uploadErr.Error()))
	}
}

func selectPrimaryServer(cfg common.Configuration, filePath string) int {
	// ⚡ Bolt: Implement dynamic load balancing if no serverId is specified.
	fileHash, err := common.HashFile(filePath)
	if err != nil {
		fatalExit(ExitCryptoError, "Failed to hash file: %v", err)
	}
	nodes := make([]*common.Node, len(cfg.Daemons))
	for i, d := range cfg.Daemons {
		nodes[i] = &common.Node{ID: i, Weight: 1, Addr: d.Host, Domain: d.FailureDomain}
	}
	cmap := &common.ClusterMap{Nodes: nodes}
	placement, err := cmap.Placement(fileHash, 1)
	if err != nil {
		fatalExit(ExitNetworkError, "Placement failed: %v", err)
	}
	serverID := placement[0].ID
	log.Printf("Selected primary node %d for file %s", serverID, common.SanitizeLog(filePath))
	return serverID
}

func runServerCommand(cfg common.Configuration, flags momoFlags) {
	if err := runServer(context.Background(), cfg, flags.serverID); err != nil {
		fatalExit(ExitP2PError, "Server error: %v", common.SanitizeLog(err.Error()))
	}
}

func runPlacementDiffCommand(cfg common.Configuration, flags momoFlags) {
	if flags.config2Path == "" {
		fatalExit(ExitConfigError, "placement-diff requires -config and -config2")
	}
	cfgB, bErr := common.GetConfig(flags.config2Path)
	if bErr != nil {
		fatalExit(ExitConfigError, "Failed to get second config: %v", common.SanitizeLog(bErr.Error()))
	}
	rep, dErr := common.DiffPlacements(common.NewClusterMap(cfg.Daemons), common.NewClusterMap(cfgB.Daemons), 1000, cfg.Global.ReplicationFactor)
	if dErr != nil {
		fatalExit(ExitConfigError, "placement-diff failed: %v", common.SanitizeLog(dErr.Error()))
	}
	out, _ := json.MarshalIndent(rep, "", "  ")
	fmt.Println(string(out))
}

func runReplCommand(cfg common.Configuration, flags momoFlags) {
	if flags.mode == -1 {
		fatalExit(ExitConfigError, "Replication mode (-mode) must be specified for 'repl' impersonation")
	}
	data := common.ReplicationData{New: flags.mode, TimeStamp: time.Now().UnixNano()}
	jsonBytes, err := json.Marshal(data)
	if err != nil {
		fatalExit(ExitCryptoError, "Failed to marshal replication data: %v", err)
	}
	factory := transport.NewProtocolFactory(cfg)
	// ⚡ Bolt: Broadcast replication change to all nodes to ensure cluster-wide consistency.
	// In a balanced primary model, every node needs to know the latest intended mode.
	if flags.serverID == -1 {
		broadcastReplicationChange(cfg, factory, jsonBytes)
		return
	}
	server.ChangeReplicationModeClient(factory, jsonBytes, flags.serverID)
}

func broadcastReplicationChange(cfg common.Configuration, factory *transport.ProtocolFactory, jsonBytes []byte) {
	var wg sync.WaitGroup
	for i := range cfg.Daemons {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					log.Printf("CRITICAL: Panic recovered in Replication Broadcast to node %d: %v", id, r)
				}
			}()
			server.ChangeReplicationModeClient(factory, jsonBytes, id)
		}(i)
	}
	wg.Wait()
}

func runS3EnvelopeCommand(flags momoFlags) {
	if err := runS3Envelope(flags.impersonation, flags.filePath, flags.outPath, flags.e2eeKey, flags.e2eeKeyID); err != nil {
		fatalExit(ExitCryptoError, "S3 envelope error: %v", common.SanitizeLog(err.Error()))
	}
}

func runFuseCommand(cfg common.Configuration, flags momoFlags) {
	if err := runFuseMount(cfg, flags.serverID, flags.mountPoint, flags.fsData); err != nil {
		fatalExit(ExitStorageError, "momofs mount error: %v", common.SanitizeLog(err.Error()))
	}
}

func runBackupCommand(cfg common.Configuration, flags momoFlags) {
	if flags.backupOutput == "" {
		fatalExit(ExitConfigError, "-backup-output is required for -imp backup: %v", syscall.EINVAL)
	}
	if err := runBackup(cfg, flags.backupOutput, flags.backupCompress); err != nil {
		fatalExit(ExitStorageError, "Backup failed: %v", common.SanitizeLog(err.Error()))
	}
}

func runRestoreCommand(flags momoFlags) {
	if flags.restoreInput == "" {
		fatalExit(ExitConfigError, "-restore-input is required for -imp restore: %v", syscall.EINVAL)
	}
	if err := runRestore(flags.restoreInput, flags.restoreForce); err != nil {
		fatalExit(ExitStorageError, "Restore failed: %v", common.SanitizeLog(err.Error()))
	}
}

func runRotateSecretsCommand(cfg common.Configuration, flags momoFlags) {
	if err := runRotateSecrets(cfg, flags.serverID); err != nil {
		fatalExit(ExitCryptoError, "Rotate secrets failed: %v", common.SanitizeLog(err.Error()))
	}
}

// runFuseMount mounts the momofs FUSE filesystem (R4, #932) at mountpoint,
// backed by the configured storage for the given daemon. It serves until the
// process receives SIGINT/SIGTERM, then unmounts and exits.
func runFuseMount(cfg common.Configuration, serverId int, mountPoint, dataDirOverride string) error {
	if mountPoint == "" {
		return fmt.Errorf("-fs-mount (mount point) is required for -imp fs: %w", syscall.EINVAL)
	}
	if serverId == -1 {
		serverId = 0
	}
	if serverId >= len(cfg.Daemons) || serverId < 0 {
		return fmt.Errorf("index out of range: serverId %d (have %d daemons): %w", serverId, len(cfg.Daemons), syscall.EINVAL)
	}

	daemon := *cfg.Daemons[serverId]
	if dataDirOverride != "" {
		daemon.Data = dataDirOverride
	}

	encKeyHex := ""
	if cfg.Global.EncryptionEnabled {
		masterKey, decErr := hex.DecodeString(cfg.Global.EncryptionKey)
		if decErr != nil {
			return fmt.Errorf("failed to decode encryption key: %v: %w", decErr, syscall.EINVAL)
		}
		atRestKey, kErr := momocrypto.DeriveKey(masterKey, cfg.Global.EncryptionTenant, momocrypto.DomainAtRest)
		if kErr != nil {
			return fmt.Errorf("failed to derive at-rest key: %w", kErr)
		}
		encKeyHex = hex.EncodeToString(atRestKey)
	}
	store, err := storage.NewStore(cfg.Storage, &daemon, encKeyHex)
	if err != nil {
		return fmt.Errorf("failed to initialize storage: %w", err)
	}
	defer store.Close()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	log.Printf("momofs: mounting FUSE at %s (id %d)", mountPoint, serverId)
	if err := momofs.ServeFUSE(ctx, mountPoint, store,
		momofs.WithSpoolDir(filepath.Join(daemon.Data, "fuse-spool")),
		momofs.WithMaxObjectSize(cfg.Storage.MaxObjectSize),
	); err != nil {
		return err
	}
	return nil
}

// runS3Envelope implements the -imp s3enc and -imp s3dec modes: a client-side
// envelope-encryption helper for the S3 gateway (issue #777). It encrypts a
// local file into a self-describing momo E2EE envelope object (for upload via
// any S3 client to the momo gateway) or decrypts such an envelope back to
// plaintext. The master key is client-held only; it must never be the server's
// EncryptionKey.
func runS3Envelope(mode, filePath, outPath, e2eeKey, keyID string) error {
	if e2eeKey == "" {
		return fmt.Errorf("s3 %s requires -e2ee-key (64 hex characters): %w", mode, syscall.EINVAL)
	}
	if len(e2eeKey) != momocrypto.MaxKeyHexSize {
		return fmt.Errorf("s3 %s requires a 64-hex 256-bit -e2ee-key: %w", mode, syscall.EINVAL)
	}
	masterKey, err := hex.DecodeString(e2eeKey)
	if err != nil {
		return fmt.Errorf("failed to decode -e2ee-key: %w", err)
	}
	if keyID == "" {
		keyID = "default"
	}

	in, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("failed to open %s: %w", filePath, err)
	}
	defer in.Close()

	out := io.Writer(os.Stdout)
	var outFile *os.File
	if outPath != "" {
		outFile, err = os.Create(outPath)
		if err != nil {
			return fmt.Errorf("failed to create %s: %w", outPath, err)
		}
		defer outFile.Close()
		out = outFile
	}

	switch mode {
	case "s3enc":
		if err := momocrypto.EncryptEnvelope(out, in, masterKey, keyID); err != nil {
			return fmt.Errorf("failed to encrypt envelope: %w", err)
		}
	case "s3dec":
		if _, err := momocrypto.DecryptEnvelope(in, out, masterKey); err != nil {
			return fmt.Errorf("failed to decrypt envelope: %w", err)
		}
	}
	if outFile != nil {
		if err := outFile.Sync(); err != nil {
			return fmt.Errorf("failed to sync %s: %w", outPath, err)
		}
	}
	return nil
}

// runBackup creates a consistent backup of the metadata database.
func runBackup(cfg common.Configuration, outputPath string, compress bool) error {
	// Determine the data directory from the first daemon (for single-node backup)
	if len(cfg.Daemons) == 0 {
		return fmt.Errorf("no daemons configured: %w", syscall.EINVAL)
	}

	daemon := *cfg.Daemons[0]
	encKeyHex := ""
	if cfg.Global.EncryptionEnabled {
		masterKey, decErr := hex.DecodeString(cfg.Global.EncryptionKey)
		if decErr != nil {
			return fmt.Errorf("failed to decode encryption key: %v: %w", decErr, syscall.EINVAL)
		}
		atRestKey, kErr := momocrypto.DeriveKey(masterKey, cfg.Global.EncryptionTenant, momocrypto.DomainAtRest)
		if kErr != nil {
			return fmt.Errorf("failed to derive at-rest key: %w", kErr)
		}
		encKeyHex = hex.EncodeToString(atRestKey)
	}

	store, err := storage.NewStore(cfg.Storage, &daemon, encKeyHex)
	if err != nil {
		return fmt.Errorf("failed to initialize storage: %w", err)
	}
	defer store.Close()

	// Cast to CASStore to access Backup method
	casStore, ok := store.(*storage.CASStore)
	if !ok {
		return fmt.Errorf("backup requires CASStore backend: %w", syscall.EINVAL)
	}

	// Open output file
	var out *os.File
	if compress {
		out, err = os.Create(outputPath + ".gz")
		if err != nil {
			return fmt.Errorf("failed to create output file: %w", err)
		}
		defer out.Close()
		gz := gzip.NewWriter(out)
		defer gz.Close()
		log.Printf("Creating compressed backup to %s.gz", outputPath)
		if err := casStore.Backup(gz); err != nil {
			return fmt.Errorf("backup failed: %w", err)
		}
		if err := gz.Close(); err != nil {
			return fmt.Errorf("failed to close gzip writer: %w", err)
		}
	} else {
		out, err = os.Create(outputPath)
		if err != nil {
			return fmt.Errorf("failed to create output file: %w", err)
		}
		defer out.Close()
		log.Printf("Creating backup to %s", outputPath)
		if err := casStore.Backup(out); err != nil {
			return fmt.Errorf("backup failed: %w", err)
		}
	}
	if err := out.Sync(); err != nil {
		return fmt.Errorf("failed to sync backup file: %w", err)
	}
	log.Printf("Backup completed successfully")
	return nil
}

// runRestore restores the metadata database from a backup file.
func runRestore(inputPath string, force bool) error {
	// Handle .gz files
	if strings.HasSuffix(inputPath, ".gz") {
		f, err := os.Open(inputPath)
		if err != nil {
			return fmt.Errorf("failed to open compressed backup: %w", err)
		}
		defer f.Close()
		gz, err := gzip.NewReader(f)
		if err != nil {
			return fmt.Errorf("failed to create gzip reader: %w", err)
		}
		defer gz.Close()

		// Decompress to a temporary file
		tmpFile, err := os.CreateTemp("", "momo-restore-*.db")
		if err != nil {
			return fmt.Errorf("failed to create temp file: %w", err)
		}
		defer os.Remove(tmpFile.Name())
		defer tmpFile.Close()

		if _, err := io.Copy(tmpFile, gz); err != nil {
			return fmt.Errorf("failed to decompress backup: %w", err)
		}
		if err := tmpFile.Close(); err != nil {
			return fmt.Errorf("failed to close temp file: %w", err)
		}
		inputPath = tmpFile.Name()
	}

	if err := storage.Restore(inputPath, "momo.db", force); err != nil {
		return fmt.Errorf("restore failed: %w", err)
	}
	log.Printf("Restore completed successfully")
	return nil
}

// runRotateSecrets reports that key rotation is not available. The previous
// implementation POSTed to /reload-secrets, which only re-read the provider
// chain into the key registry: it did not generate a key, and the running
// daemon never adopted one anyway (#1329). Reporting the refusal is the honest
// behaviour; provider secrets can still be reloaded with SIGHUP or
// POST /reload-secrets.
func runRotateSecrets(cfg common.Configuration, serverId int) error {
	if serverId < 0 || serverId >= len(cfg.Daemons) {
		return fmt.Errorf("invalid server ID %d: %w", serverId, syscall.EINVAL)
	}
	return fmt.Errorf("%w: the daemon keeps using its configured secret; use SIGHUP or POST /reload-secrets to reload provider secrets: https://github.com/alsotoes/momo/issues/1329: %w",
		common.ErrRotationNotWired, syscall.ENOTSUP)
}

// runMetricsLoop runs the metrics loop with panic recovery.
func runMetricsLoop(ctx context.Context, cfg common.Configuration, serverId int) (err error) {
	defer common.RecoverErrWith("Metrics Loop", syscall.EINVAL, &err)
	var modeStore metrics.ModeStore
	if serverId >= 0 && serverId < len(cfg.Daemons) {
		modeStore = common.NewCoordinationModeStore(cfg.Daemons[serverId].Data)
	}
	metrics.GetMetrics(ctx, cfg, serverId, modeStore)
	return nil
}

// runReplicationServer runs the replication server with panic recovery.
func runReplicationServer(ctx context.Context, cfg common.Configuration, serverId int, timestamp int64, state *server.ReplicationState) (err error) {
	defer common.RecoverErrWith("Replication Server", syscall.ENETDOWN, &err)
	return server.ChangeReplicationModeServer(ctx, cfg, serverId, timestamp, state)
}

// runMainDaemon runs the main server daemon with panic recovery.
func runMainDaemon(ctx context.Context, cfg common.Configuration, serverId int, state *server.ReplicationState) (err error) {
	defer common.RecoverErr("Main Daemon", &err)
	return server.Daemon(ctx, cfg, serverId, state)
}

// runServer starts the momo server.
// It initializes the metrics collector, the replication mode change listener, and the main daemon.
// It waits for all three components to finish before shutting down.
func runServer(ctx context.Context, cfg common.Configuration, serverId int) (err error) {
	log.Printf("*** SERVER CODE")
	now := time.Now()
	timestamp := now.UnixNano()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	defer common.RecoverErr("runServer", &err)

	state := server.NewReplicationState()
	errChan := make(chan error, 3)
	var wg sync.WaitGroup
	wg.Add(3)

	go func() {
		defer wg.Done()
		if e := runMetricsLoop(ctx, cfg, serverId); e != nil {
			errChan <- e
		}
	}()

	go func() {
		defer wg.Done()
		errChan <- runReplicationServer(ctx, cfg, serverId, timestamp, state)
	}()

	go func() {
		defer wg.Done()
		errChan <- runMainDaemon(ctx, cfg, serverId, state)
	}()

	go func() {
		wg.Wait()
		close(errChan)
	}()

	var firstErr error
	for e := range errChan {
		if e != nil && firstErr == nil {
			firstErr = e
			cancel()
		}
	}

	return firstErr
}
