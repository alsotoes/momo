package client

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"os"
	"sync"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
	momocrypto "github.com/alsotoes/momo/src/crypto"
	"github.com/alsotoes/momo/src/transport"
)

// ConnectOptions carries the upload target and replication options for Connect.
type ConnectOptions struct {
	RemotePath        string
	ServerID          int
	Timestamp         int64
	RequestedMode     int
	ReplicationFactor int
}

// StreamOptions carries the object metadata and upload options for ConnectStream.
type StreamOptions struct {
	Name              string
	Hash              string
	Size              int64
	RemotePath        string
	S3Headers         map[string]string
	ServerID          int
	Timestamp         int64
	RequestedMode     int
	ReplicationFactor int
}

type clientEncryption struct {
	tenantKey     []byte
	encCipher     *momocrypto.Cipher
	envelopeMode  bool
	e2eeMasterKey []byte
}

// Connect establishes connections with daemon(s) and sends a file.
// It first connects to a specified daemon to determine the replication mode.
// If splay replication is active, it connects to all other daemons.
// Finally, it sends the file to all established connections concurrently.
func Connect(wg *sync.WaitGroup, cfg common.Configuration, filePath string, opts ConnectOptions) (err error) {
	var communicators []transport.Communicator
	defer wg.Done()
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Panic recovered in client.Connect: %v", r)
			closeCommunicators(communicators)
			err = fmt.Errorf("panic in Connect: %v: %w", r, syscall.EIO)
		}
	}()
	daemons := cfg.Daemons
	if opts.ServerID < 0 || opts.ServerID >= len(daemons) {
		log.Printf("Server ID %d is out of range", opts.ServerID)
		return
	}
	authToken := cfg.Global.AuthToken
	factory := transport.NewProtocolFactory(cfg)

	enc, err := prepareClientEncryption(cfg)
	if err != nil {
		return err
	}
	comm, replicationMode, err := dialPrimaryDaemon(factory, daemons[opts.ServerID].Host, opts, authToken)
	if err != nil {
		return err
	}
	communicators = append(communicators, comm)

	fileHash, encryptedTmp, err := prepareUploadPayload(cfg, filePath, opts.ServerID, enc)
	if err != nil {
		return err
	}
	defer cleanupUploadSpool(encryptedTmp)

	expectedReplicas := 1
	if replicationMode == common.ReplicationPrimarySplay {
		peers, replicas := dialSplayPeers(factory, daemons, fileHash, opts, authToken)
		expectedReplicas = replicas
		communicators = append(communicators, peers...)
	}
	defer closeCommunicators(communicators)

	meta, err := buildUploadMetadata(cfg, filePath, fileHash, encryptedTmp, opts.RemotePath, enc)
	if err != nil {
		return err
	}

	uploadStart := time.Now()
	uploaded := sendToReplicas(communicators, filePath, meta, encryptedTmp, !isGatewayProtocol(cfg.Global.Protocol))

	// #1474: report cluster-wide PrimarySplay outcome from the trusted native
	// client; the tracker compares it with server-coordinated mode observations.
	if shouldReportPrimarySplayFeedback(cfg, replicationMode, expectedReplicas) {
		sendPrimarySplayFeedback(factory.Dial, daemons[opts.ServerID].Host, authToken, opts.Timestamp, primarySplaySummary{
			start: uploadStart, size: meta.Size, acked: uploaded, replicas: expectedReplicas,
		})
	}
	if outcomeErr := uploadOutcome(len(communicators), uploaded); outcomeErr != nil {
		return outcomeErr
	}
	if uploaded < len(communicators) {
		log.Printf("WARNING: %s stored on %d of %d replicas (degraded; the repair loop restores the target count)", common.SanitizeLog(meta.Name), uploaded, len(communicators))
	}
	return nil
}

func prepareClientEncryption(cfg common.Configuration) (clientEncryption, error) {
	enc := clientEncryption{envelopeMode: cfg.Global.E2EEKey != ""}
	if enc.envelopeMode {
		if len(cfg.Global.E2EEKey) != momocrypto.MaxKeyHexSize {
			err := fmt.Errorf("invalid E2EE key: must be 64 hex characters: %w", syscall.EINVAL)
			log.Printf("%v", err)
			return enc, err
		}
		masterKey, err := hex.DecodeString(cfg.Global.E2EEKey)
		if err != nil {
			err = fmt.Errorf("failed to decode E2EE key: %v: %w", err, syscall.EINVAL)
			log.Printf("%v", err)
			return enc, err
		}
		enc.e2eeMasterKey = masterKey
		// The metadata wireName HMAC key is derived from the client-held E2EE
		// master key (DomainContent), so the server can never derive it.
		tenantKey, err := momocrypto.DeriveKey(masterKey, cfg.Global.EncryptionTenant, momocrypto.DomainContent)
		if err != nil {
			log.Printf("Failed to derive tenant key: %v", err)
			return enc, err
		}
		enc.tenantKey = tenantKey
		if cfg.Global.OPRFEnabled {
			err = fmt.Errorf("envelope E2EE mode is mutually exclusive with OPRF confidential dedup: %w", syscall.EINVAL)
			log.Printf("%v", err)
			return enc, err
		}
		return enc, nil
	}
	if !cfg.Global.EncryptionEnabled {
		return enc, nil
	}
	masterKey, decErr := hex.DecodeString(cfg.Global.EncryptionKey)
	if decErr != nil {
		err := fmt.Errorf("failed to decode encryption key: %v: %w", decErr, syscall.EINVAL)
		log.Printf("%v", err)
		return enc, err
	}
	// Content cipher is derived from the tenant key (not the raw master
	// key), scoped to the content domain, so per-tenant isolation actually
	// applies to payloads (Rule/security finding 3).
	tenantKey, err := momocrypto.DeriveKey(masterKey, cfg.Global.EncryptionTenant, momocrypto.DomainContent)
	if err != nil {
		log.Printf("Failed to derive tenant key: %v", err)
		return enc, err
	}
	enc.tenantKey = tenantKey
	// With OPRF confidential dedup enabled, the content key is derived from
	// the plaintext dedup tag via the threshold OPRF, so it is deferred
	// until after the tag is computed. The tenant key is still used for the
	// metadata wireName HMAC.
	if !cfg.Global.OPRFEnabled {
		cipher, err := momocrypto.NewCipher(tenantKey)
		if err != nil {
			log.Printf("Failed to create encryption cipher: %v", err)
			return enc, err
		}
		enc.encCipher = cipher
	}
	return enc, nil
}

func dialPrimaryDaemon(factory *transport.ProtocolFactory, host string, opts ConnectOptions, authToken string) (transport.Communicator, int, error) {
	comm, err := factory.Dial(host)
	if err != nil {
		log.Printf("Failed to connect to initial daemon %s: %v", host, common.SanitizeLog(err.Error()))
		return nil, 0, fmt.Errorf("connect to primary daemon %s: %w", host, syscall.ENOTCONN)
	}
	// Perform handshake to get replication mode
	replicationMode, err := comm.HandshakeClient(authToken, opts.Timestamp, opts.RequestedMode)
	if err != nil {
		log.Printf("Handshake failed with %s: %v", host, common.SanitizeLog(err.Error()))
		comm.Close()
		return nil, 0, fmt.Errorf("handshake with primary daemon %s: %w", host, syscall.EACCES)
	}
	return comm, replicationMode, nil
}

func dialSplayPeers(factory *transport.ProtocolFactory, daemons []*common.Daemon, fileHash string, opts ConnectOptions, authToken string) ([]transport.Communicator, int) {
	expectedReplicas := 1
	nodes := make([]*common.Node, len(daemons))
	for i, d := range daemons {
		nodes[i] = &common.Node{ID: i, Weight: 1, Addr: d.Host, Domain: d.FailureDomain}
	}
	cmap := &common.ClusterMap{Nodes: nodes}
	placement, err := cmap.Placement(fileHash, opts.ReplicationFactor)
	if err != nil {
		log.Printf("WARNING: CRUSH placement failed for hash %s, replicating to initial daemon only: %v (errno=%d)", common.SanitizeLog(fileHash), common.SanitizeLog(err.Error()), syscall.EHOSTUNREACH)
	} else if len(placement) > 0 {
		expectedReplicas = len(placement)
	}
	var peers []transport.Communicator
	for _, node := range placement {
		if node.ID == opts.ServerID {
			continue // Already connected
		}
		peerComm, err := factory.Dial(node.Addr)
		if err != nil {
			log.Printf("Failed to connect to daemon %s: %v", node.Addr, common.SanitizeLog(err.Error()))
			continue
		}
		// Perform handshake with the other daemons
		if _, err := peerComm.HandshakeClient(authToken, opts.Timestamp, opts.RequestedMode); err != nil {
			log.Printf("Handshake failed with peer %s: %v", node.Addr, common.SanitizeLog(err.Error()))
			_ = peerComm.Close()
			continue
		}
		peers = append(peers, peerComm)
	}
	return peers, expectedReplicas
}

func prepareUploadPayload(cfg common.Configuration, filePath string, serverID int, enc clientEncryption) (string, string, error) {
	if cfg.Global.EncryptionEnabled || enc.envelopeMode {
		return prepareEncryptedPayload(cfg, filePath, serverID, enc)
	}
	fileHash, err := common.HashFile(filePath)
	if err != nil {
		log.Printf("Failed to hash file %s: %v", common.SanitizeLog(filePath), common.SanitizeLog(err.Error()))
		return "", "", err
	}
	return fileHash, "", nil
}

func prepareEncryptedPayload(cfg common.Configuration, filePath string, serverID int, enc clientEncryption) (string, string, error) {
	fileInfo, rErr := os.Stat(filePath)
	if rErr != nil {
		log.Printf("Failed to stat file %s: %v", common.SanitizeLog(filePath), common.SanitizeLog(rErr.Error()))
		return "", "", rErr
	}
	maxObject := common.ResolveObjectLimits(cfg.Storage.MaxObjectSize).MaxObject
	if fileInfo.Size() > maxObject {
		log.Printf("File %s size %d exceeds maximum %d: %v", common.SanitizeLog(filePath), fileInfo.Size(), maxObject, syscall.EFBIG)
		return "", "", fmt.Errorf("file exceeds maximum object size: %w", syscall.EFBIG)
	}
	file, rErr := os.Open(filePath)
	if rErr != nil {
		log.Printf("Failed to open file %s: %v", common.SanitizeLog(filePath), common.SanitizeLog(rErr.Error()))
		return "", "", rErr
	}
	var fileHash string
	if cfg.Global.OPRFEnabled {
		oprfHash, cipher, err := deriveOPRFFileHash(cfg, file, filePath, serverID)
		if err != nil {
			_ = file.Close()
			return "", "", err
		}
		fileHash = oprfHash
		enc.encCipher = cipher
	}
	tmp, cErr := os.CreateTemp("", "momo-enc-*")
	if cErr != nil {
		_ = file.Close()
		log.Printf("Failed to create encrypted spool: %v", cErr)
		return "", "", fmt.Errorf("create encrypted spool: %w", syscall.EIO)
	}
	encryptedTmp := tmp.Name()
	encHash, encErr := writeEncryptedSpool(tmp, file, filePath, cfg.Global.OPRFEnabled, cfg.Global.E2EEKeyID, enc)
	_ = file.Close()
	if encErr != nil {
		_ = tmp.Close()
		_ = os.Remove(encryptedTmp)
		return "", "", encErr
	}
	if sErr := tmp.Close(); sErr != nil {
		log.Printf("Failed to close encrypted spool: %v", sErr)
	}
	if encHash != "" {
		fileHash = encHash
	}
	return fileHash, encryptedTmp, nil
}

func deriveOPRFFileHash(cfg common.Configuration, file *os.File, filePath string, serverID int) (string, *momocrypto.Cipher, error) {
	tagHash := sha256.New()
	if _, cErr := io.Copy(tagHash, file); cErr != nil {
		log.Printf("Failed to hash file %s for OPRF tag: %v", common.SanitizeLog(filePath), common.SanitizeLog(cErr.Error()))
		return "", nil, fmt.Errorf("hash %s for OPRF tag: %w", filePath, syscall.EIO)
	}
	if _, seekErr := file.Seek(0, io.SeekStart); seekErr != nil {
		log.Printf("Failed to rewind file %s for encryption: %v", common.SanitizeLog(filePath), common.SanitizeLog(seekErr.Error()))
		return "", nil, fmt.Errorf("rewind %s for encryption: %w", filePath, syscall.EIO)
	}
	fileHash := hex.EncodeToString(tagHash.Sum(nil))
	contentKey, kErr := deriveOPRFContentKey(cfg, fileHash, serverID)
	if kErr != nil {
		log.Printf("Failed to derive OPRF content key for %s: %v", common.SanitizeLog(filePath), common.SanitizeLog(kErr.Error()))
		return "", nil, fmt.Errorf("derive OPRF content key: %w", syscall.EIO)
	}
	cipher, kErr := momocrypto.NewCipher(contentKey)
	if kErr != nil {
		log.Printf("Failed to create OPRF cipher for %s: %v", common.SanitizeLog(filePath), common.SanitizeLog(kErr.Error()))
		return "", nil, fmt.Errorf("create OPRF cipher: %w", syscall.EIO)
	}
	return fileHash, cipher, nil
}

func writeEncryptedSpool(tmp, file *os.File, filePath string, oprf bool, e2eeKeyID string, enc clientEncryption) (string, error) {
	h := sha256.New()
	if enc.envelopeMode {
		// Envelope E2EE (zero-trust): wrap the content under a fresh
		// per-object data key inside a self-describing envelope keyed by
		// the client-held E2EE master key. The spool is the envelope bytes
		// (opaque to the server); the CAS/dedup hash is H(ciphertext).
		if err := momocrypto.EncryptEnvelope(io.MultiWriter(tmp, h), file, enc.e2eeMasterKey, e2eeKeyID); err != nil {
			log.Printf("Failed to encrypt envelope for %s: %v", common.SanitizeLog(filePath), common.SanitizeLog(err.Error()))
			return "", err
		}
		return hex.EncodeToString(h.Sum(nil)), nil
	}
	if err := enc.encCipher.EncryptStream(file, io.MultiWriter(tmp, h)); err != nil {
		log.Printf("Failed to encrypt file %s: %v", common.SanitizeLog(filePath), err)
		return "", err
	}
	// The CAS/dedup key is H(plaintext) when OPRF is enabled; otherwise
	// it is H(ciphertext) (Phase A behavior).
	if oprf {
		return "", nil
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func buildUploadMetadata(cfg common.Configuration, filePath, fileHash, encryptedTmp, remotePath string, enc clientEncryption) (*common.FileMetadata, error) {
	fileInfo, err := os.Stat(filePath)
	if err != nil {
		log.Printf("Failed to get file info for %s: %v", common.SanitizeLog(filePath), common.SanitizeLog(err.Error()))
		return nil, err
	}
	meta := &common.FileMetadata{
		Name:       fileInfo.Name(),
		Hash:       fileHash,
		Size:       fileInfo.Size(),
		RemotePath: remotePath,
	}

	// Validate RemotePath and length limit before transmission
	wireName := meta.Name
	if meta.RemotePath != "" {
		normalized, err := common.NormalizeVirtualPath(meta.RemotePath)
		if err != nil {
			log.Printf("Failed to upload %s: invalid remote path %q: %v", common.SanitizeLog(filePath), common.SanitizeLog(meta.RemotePath), err)
			return nil, err
		}
		wireName = normalized + "/" + meta.Name
	}

	// E2EE: encrypt the wireName for metadata confidentiality.
	// Uses HMAC-SHA256 with the tenant key to produce a deterministic
	// opaque key (64 hex chars) that fits within FileInfoLength.
	// In envelope mode the tenant key is derived from the client-held E2EE
	// master key, so the server can never derive the wireName either.
	if enc.encCipher != nil || enc.envelopeMode {
		mac := hmac.New(sha256.New, enc.tenantKey)
		mac.Write([]byte(wireName))
		wireName = hex.EncodeToString(mac.Sum(nil))
		meta.Name = wireName
		// Ciphertext size comes from the streamed spool, not the plaintext.
		if info, sErr := os.Stat(encryptedTmp); sErr == nil {
			meta.Size = info.Size()
		} else {
			log.Printf("Failed to stat encrypted spool: %v", sErr)
			return nil, fmt.Errorf("stat encrypted spool: %w", syscall.EIO)
		}
	}

	if len(wireName) > common.FileInfoLength {
		log.Printf("Failed to upload %s: remote path and filename exceed limit of %d characters", common.SanitizeLog(filePath), common.FileInfoLength)
		return nil, fmt.Errorf("remote path and filename exceed %d characters: %w", common.FileInfoLength, syscall.ENAMETOOLONG)
	}

	log.Printf("=> Hash:    %s", common.SanitizeLog(meta.Hash))
	log.Printf("=> Name:    %s", common.SanitizeLog(meta.Name))
	log.Printf("=> Size:    %d", meta.Size)
	return meta, nil
}

// sendToReplicas sends the file to all established connections concurrently
// and returns how many replicas acknowledged the upload.
func sendToReplicas(communicators []transport.Communicator, filePath string, meta *common.FileMetadata, encryptedTmp string, requireAck bool) int {
	var wgSendFile sync.WaitGroup
	var (
		uploadMu sync.Mutex
		uploaded int
	)
	wgSendFile.Add(len(communicators))
	for _, c := range communicators {
		go func(c transport.Communicator) {
			defer wgSendFile.Done()
			if sErr := sendFile(c, filePath, meta, encryptedTmp, requireAck); sErr != nil {
				return
			}
			uploadMu.Lock()
			uploaded++
			uploadMu.Unlock()
		}(c)
	}
	wgSendFile.Wait()
	return uploaded
}

func cleanupUploadSpool(encryptedTmp string) {
	if encryptedTmp == "" {
		return
	}
	if rmErr := os.Remove(encryptedTmp); rmErr != nil && !os.IsNotExist(rmErr) {
		log.Printf("Failed to remove encrypted spool %s: %v", encryptedTmp, rmErr)
	}
}

func closeCommunicators(communicators []transport.Communicator) {
	for _, c := range communicators {
		_ = c.Close()
	}
}

// isGatewayProtocol reports whether the configured protocol is an S3 gateway.
// The native client can speak to a gateway well enough to store an object, but
// the gateway answers in HTTP, so the native ACK frame is not a confirmation.
func isGatewayProtocol(protocol string) bool {
	return protocol == "s3-tcp" || protocol == "s3-quic"
}

// uploadOutcome is the caller-visible result of a client-side fan-out. A write
// that reached no replica stored nothing, so the caller must see a failure
// (Rule 9: no silent data loss). Partial success is degraded, not failed: the
// bytes are durable on at least one node and the R2 repair loop can restore the
// target replica count.
func uploadOutcome(total, acknowledged int) error {
	if total == 0 {
		return fmt.Errorf("no replica connection was established: %w", syscall.ENOTCONN)
	}
	if acknowledged == 0 {
		return fmt.Errorf("all %d replica(s) failed to store the object: %w", total, syscall.EIO)
	}
	return nil
}

// sendFile sends a file over a network connection.
// It first sends the file's metadata (SHA-256 hash, name, and size) and then the file's content.
// It waits for an acknowledgment ("ACK") from the server upon successful reception.
// sendFile reports whether this replica stored the object. Every failure is
// both logged and returned so the caller can decide whether the upload as a
// whole succeeded (uploadOutcome).
//
// requireAck is false for the S3 gateway protocols, where the native ACK frame
// is not part of the wire contract: a completed payload write is the only
// available signal there, so an unreadable ACK is reported as unconfirmed
// rather than as a lost write (see the upload contract in ERROR_CODES.md).
func sendFile(comm transport.Communicator, filePath string, meta *common.FileMetadata, encryptedTmp string, requireAck bool) (err error) {
	// 🛡️ Zero-Crash (Rule 37): a panic becomes an error, never a dead upload.
	defer common.RecoverErr("sendFile", &err)

	// Send metadata and receive status
	status, err := comm.SendMetadata(meta)
	if err != nil {
		log.Printf("Failed to send metadata for %s: %v", common.SanitizeLog(meta.Name), common.SanitizeLog(err.Error()))
		return err
	}

	// ⚡ Bolt: Handle deduplication shortcut.
	if status == transport.MetadataStatusSkipPayload {
		log.Printf("Server already has content for %s, skipping upload.", common.SanitizeLog(meta.Name))
	} else {
		var src *os.File
		var err error
		if encryptedTmp != "" {
			src, err = os.Open(encryptedTmp)
		} else {
			src, err = os.Open(filePath)
		}
		if err != nil {
			log.Printf("Failed to open file %s: %v", common.SanitizeLog(filePath), common.SanitizeLog(err.Error()))
			return err
		}
		if _, err := io.Copy(comm, src); err != nil {
			_ = src.Close()
			log.Printf("Error sending file %s: %v", common.SanitizeLog(meta.Name), common.SanitizeLog(err.Error()))
			return err
		}
		if cErr := src.Close(); cErr != nil {
			log.Printf("Failed to close %s: %v", common.SanitizeLog(filePath), common.SanitizeLog(cErr.Error()))
			return cErr
		}
	}

	// Wait for ACK: a server that withholds the ACK (quorum unmet, storage
	// failure) has not stored the object, so this replica counts as failed.
	if err := comm.ReceiveACK(); err != nil {
		if !requireAck {
			log.Printf("WARNING: %s: gateway protocols do not confirm storage over the native ACK (unconfirmed: %v)", common.SanitizeLog(meta.Name), common.SanitizeLog(err.Error()))
			return nil
		}
		log.Printf("Failed to read ACK from server: %v", common.SanitizeLog(err.Error()))
		return err
	}

	log.Printf("File %s sent successfully.", common.SanitizeLog(meta.Name))
	return nil
}

// ConnectStream establishes a connection with a daemon and sends file content
// from an io.Reader with pre-computed metadata. This is used by the server
// for replication forwarding when the blob may not be on the local filesystem
// (e.g., S3 or raw device backends).
// s3Headers carries preserved S3 object metadata (Content-Type, x-amz-meta-*)
// to replicated peers (issue #772); it may be nil.
func ConnectStream(cfg common.Configuration, content io.Reader, opts StreamOptions) error {
	daemons := cfg.Daemons
	if opts.ServerID < 0 || opts.ServerID >= len(daemons) {
		err := fmt.Errorf("server ID %d is out of range: %w", opts.ServerID, syscall.EINVAL)
		log.Printf("%v", err)
		return err
	}
	authToken := cfg.Global.AuthToken
	peerToken := common.DerivePeerTokenString(authToken)
	factory := transport.NewProtocolFactory(cfg)

	comm, err := factory.Dial(daemons[opts.ServerID].Host)
	if err != nil {
		log.Printf("Failed to connect to daemon %s: %v", daemons[opts.ServerID].Host, common.SanitizeLog(err.Error()))
		return err
	}
	defer comm.Close()

	_, err = comm.HandshakeClient(peerToken, opts.Timestamp, opts.RequestedMode)
	if err != nil {
		log.Printf("Handshake failed with %s: %v", daemons[opts.ServerID].Host, common.SanitizeLog(err.Error()))
		return err
	}

	meta := &common.FileMetadata{
		Name:       opts.Name,
		Hash:       opts.Hash,
		Size:       opts.Size,
		RemotePath: opts.RemotePath,
		S3Headers:  opts.S3Headers,
	}

	wireName := meta.Name
	if meta.RemotePath != "" {
		normalized, err := common.NormalizeVirtualPath(meta.RemotePath)
		if err != nil {
			log.Printf("Failed to upload %s: invalid remote path %q: %v", common.SanitizeLog(opts.Name), common.SanitizeLog(meta.RemotePath), err)
			return err
		}
		wireName = normalized + "/" + meta.Name
	}
	if len(wireName) > common.FileInfoLength {
		err := fmt.Errorf("remote path and filename exceed limit of %d characters: %w", common.FileInfoLength, syscall.ENAMETOOLONG)
		log.Printf("Failed to upload %s: %v", common.SanitizeLog(opts.Name), err)
		return err
	}

	log.Printf("=> Hash:    %s", common.SanitizeLog(meta.Hash))
	log.Printf("=> Name:    %s", common.SanitizeLog(meta.Name))
	log.Printf("=> Size:    %d", meta.Size)

	return sendFileStream(comm, content, meta)
}

// sendFileStream sends file content from an io.Reader over a network connection.
func sendFileStream(comm transport.Communicator, content io.Reader, meta *common.FileMetadata) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Panic recovered in sendFileStream for %s: %v", common.SanitizeLog(meta.Name), r)
			err = fmt.Errorf("panic in sendFileStream: %v: %w", r, syscall.EIO)
		}
	}()

	status, err := comm.SendMetadata(meta)
	if err != nil {
		log.Printf("Failed to send metadata for %s: %v", common.SanitizeLog(meta.Name), common.SanitizeLog(err.Error()))
		return err
	}

	if status == transport.MetadataStatusSkipPayload {
		log.Printf("Server already has content for %s, skipping upload.", common.SanitizeLog(meta.Name))
	} else {
		if _, err := io.Copy(comm, content); err != nil {
			log.Printf("Error sending file %s: %v", common.SanitizeLog(meta.Name), common.SanitizeLog(err.Error()))
			return err
		}
	}

	if err := comm.ReceiveACK(); err != nil {
		log.Printf("Failed to read ACK from server: %v", common.SanitizeLog(err.Error()))
		return err
	}

	log.Printf("File %s sent successfully.", common.SanitizeLog(meta.Name))
	return nil
}

// Download retrieves an encrypted file from a daemon, decrypts it, and writes
// the plaintext to dst. The encryptedName and contentHash must be the values
// computed during upload (HMAC of wireName and SHA-256 of ciphertext).
// If encryption is disabled, the content is written directly to dst.
func Download(cfg common.Configuration, encryptedName, contentHash string, serverId int, dst io.Writer) (err error) {
	// 🛡️ Zero-Crash: Unified panic recovery for all network-facing methods (Rule 37/43).
	defer common.RecoverErr("client.Download", &err)

	daemons := cfg.Daemons
	if serverId < 0 || serverId >= len(daemons) {
		return fmt.Errorf("server ID %d out of range: %w", serverId, syscall.EINVAL)
	}

	if handled, err := cachedDownload(cfg, encryptedName, contentHash, serverId, dst); handled {
		return err
	}
	return downloadFromDaemon(cfg, encryptedName, contentHash, serverId, dst)
}

func cachedDownload(cfg common.Configuration, encryptedName, contentHash string, serverId int, dst io.Writer) (bool, error) {
	// Persistent client cache (#1466): a validated hit is decrypted into a
	// bounded buffer first so a corrupt/old-key entry never emits partial bytes.
	data, ok := clientCacheLookup(cfg, encryptedName, contentHash)
	if !ok {
		return false, nil
	}
	var out bytes.Buffer
	if derr := decryptAndStreamPayload(cfg, bytes.NewReader(data), int64(len(data)), contentHash, serverId, &out); derr != nil {
		clientCacheRemove(cfg, encryptedName, contentHash)
		return false, nil
	}
	if _, werr := dst.Write(out.Bytes()); werr != nil {
		return true, fmt.Errorf("write cached content: %w", werr)
	}
	return true, nil
}

func downloadFromDaemon(cfg common.Configuration, encryptedName, contentHash string, serverId int, dst io.Writer) error {
	factory := transport.NewProtocolFactory(cfg)
	comm, err := factory.Dial(cfg.Daemons[serverId].Host)
	if err != nil {
		return fmt.Errorf("failed to connect: %w", err)
	}
	defer comm.Close()

	size, err := requestDownload(comm, cfg, encryptedName, contentHash)
	if err != nil {
		return err
	}
	// ⚡ Bolt: Stream content directly from network to decryptor to output.
	// Cache capture is bounded by max_bytes and only armed when the size fits.
	reader, cacheBuf := downloadReaderWithCache(cfg, comm, contentHash, size)
	if err := decryptAndStreamPayload(cfg, reader, size, contentHash, serverId, dst); err != nil {
		return err
	}
	if cacheBuf != nil && int64(cacheBuf.Len()) == size {
		clientCacheStore(cfg, encryptedName, contentHash, cacheBuf.Bytes())
	}
	return nil
}

func requestDownload(comm transport.Communicator, cfg common.Configuration, encryptedName, contentHash string) (int64, error) {
	// Write handshake: auth token (64) + timestamp (19) + mode byte 'G'.
	// The GET mode is sent as the literal byte 'G', not ModeGet + '0'.
	authToken := common.PadString(cfg.Global.AuthToken, common.AuthTokenLength)
	var handshakeBuf [common.AuthTokenLength + common.TimestampLength + 1]byte
	copy(handshakeBuf[:common.AuthTokenLength], authToken)
	copy(handshakeBuf[common.AuthTokenLength:], common.PadString("0", common.TimestampLength))
	handshakeBuf[common.AuthTokenLength+common.TimestampLength] = 'G'

	if _, err := comm.Write(handshakeBuf[:]); err != nil {
		return 0, fmt.Errorf("failed to send GET handshake: %w", err)
	}

	// Send GET request: 64-byte padded name + 64-byte padded hash.
	var requestBuf [128]byte
	copy(requestBuf[:64], common.PadString(encryptedName, 64))
	copy(requestBuf[64:128], common.PadString(contentHash, 64))

	if _, err := comm.Write(requestBuf[:]); err != nil {
		return 0, fmt.Errorf("failed to send GET request: %w", err)
	}

	// Read response: 1-byte status + 64-byte size.
	var respBuf [65]byte
	if _, err := io.ReadFull(comm, respBuf[:]); err != nil {
		return 0, fmt.Errorf("failed to read GET response: %w", err)
	}

	if respBuf[0] != '0' {
		return 0, fmt.Errorf("server returned error status %q: %w", respBuf[0], syscall.ENOENT)
	}

	sizeStr := common.TrimNullBytesString(respBuf[1:65])
	size, err := common.SafeParseInt([]byte(sizeStr))
	if err != nil {
		return 0, fmt.Errorf("failed to parse file size: %w", err)
	}

	// 🛡️ Zero-Crash: Validate size against MaxFileSize to prevent unbounded
	// allocation (Rule 4). An attacker could send a maliciously large size.
	maxObject := common.ResolveObjectLimits(cfg.Storage.MaxObjectSize).MaxObject
	if size < 0 || size > maxObject {
		return 0, fmt.Errorf("file size %d exceeds maximum %d: %w", size, maxObject, syscall.EFBIG)
	}
	return size, nil
}

func downloadReaderWithCache(cfg common.Configuration, comm transport.Communicator, contentHash string, size int64) (io.Reader, *bytes.Buffer) {
	if clientCacheEligible(cfg, contentHash) && size > 0 && size <= cfg.ClientCache.MaxBytes {
		cacheBuf := &bytes.Buffer{}
		return io.TeeReader(comm, cacheBuf), cacheBuf
	}
	return comm, nil
}

func createContentCipher(cfg common.Configuration, contentHash string, serverId int) (*momocrypto.Cipher, error) {
	if cfg.Global.OPRFEnabled {
		// The content key is derived from the dedup tag H(plaintext) via the
		// threshold OPRF, matching the upload path. Fail closed on quorum miss.
		oprfKey, dErr := deriveOPRFContentKey(cfg, contentHash, serverId)
		if dErr != nil {
			return nil, dErr
		}
		cipher, dErr := momocrypto.NewCipher(oprfKey)
		if dErr != nil {
			return nil, fmt.Errorf("failed to create OPRF decryption cipher: %w", dErr)
		}
		return cipher, nil
	}

	// Derive the tenant content key (DomainContent) to match the upload
	// cipher, rather than the raw master key.
	masterKey, dErr := hex.DecodeString(cfg.Global.EncryptionKey)
	if dErr != nil {
		return nil, fmt.Errorf("failed to decode encryption key: %w", dErr)
	}
	tenantKey, dErr := momocrypto.DeriveKey(masterKey, cfg.Global.EncryptionTenant, momocrypto.DomainContent)
	if dErr != nil {
		return nil, fmt.Errorf("failed to derive tenant key: %w", dErr)
	}
	cipher, dErr := momocrypto.NewCipher(tenantKey)
	if dErr != nil {
		return nil, fmt.Errorf("failed to create decryption cipher: %w", dErr)
	}
	return cipher, nil
}

func decryptAndStreamPayload(cfg common.Configuration, r io.Reader, size int64, contentHash string, serverId int, dst io.Writer) error {
	limited := io.LimitReader(r, size)
	if cfg.Global.E2EEKey != "" {
		// Envelope E2EE (zero-trust): the wire bytes are a self-describing
		// envelope whose data key is wrapped by the client-held E2EE master
		// key. The serving node only ever stores opaque ciphertext, so the
		// client (and only the client) can unwrap it.
		if cfg.Global.OPRFEnabled {
			return fmt.Errorf("envelope E2EE mode is mutually exclusive with OPRF confidential dedup: %w", syscall.EINVAL)
		}
		masterKey, dErr := hex.DecodeString(cfg.Global.E2EEKey)
		if dErr != nil {
			return fmt.Errorf("failed to decode E2EE key: %w", dErr)
		}
		if _, dErr := momocrypto.DecryptEnvelope(limited, dst, masterKey); dErr != nil {
			return fmt.Errorf("failed to decrypt envelope content: %w", dErr)
		}
		return nil
	}
	if cfg.Global.EncryptionEnabled {
		cipher, err := createContentCipher(cfg, contentHash, serverId)
		if err != nil {
			return err
		}
		if err := cipher.DecryptStream(limited, dst); err != nil {
			return fmt.Errorf("failed to decrypt content: %w", err)
		}
		return nil
	}
	if _, err := io.CopyN(dst, r, size); err != nil {
		return fmt.Errorf("failed to read content: %w", err)
	}
	return nil
}

// DownloadWithFallbackRouter retrieves a file using CRUSH placement and the
// supplied Ant Colony Pheromone router to select the healthiest replica,
// falling back to sibling replicas if any node fails. The router is injected
// (#1149): there is no package-level default, so a caller decides the lifetime
// of the learned trails and tests can supply a deterministic router.
func DownloadWithFallbackRouter(cfg common.Configuration, encryptedName, contentHash string, serverId int, dst io.Writer, router PheromoneRouter) (err error) {
	// 🛡️ Zero-Crash: Unified panic recovery for all network-facing methods (Rule 37/43).
	defer common.RecoverErr("client.DownloadWithFallback", &err)

	candidates, err := resolveCRUSHCandidates(cfg, contentHash, serverId)
	if err != nil {
		return err
	}

	if router == nil {
		return fmt.Errorf("download requires a pheromone router: %w", syscall.EINVAL)
	}

	ordered, pErr := router.PrioritizeReplicas(candidates)
	if pErr != nil || len(ordered) == 0 {
		ordered = candidates
	}

	return tryReplicaDownloads(cfg, encryptedName, contentHash, ordered, dst, router)
}

func resolveCRUSHCandidates(cfg common.Configuration, contentHash string, serverId int) ([]*common.Node, error) {
	daemons := cfg.Daemons
	if len(daemons) == 0 {
		return nil, fmt.Errorf("no daemons configured: %w", syscall.EINVAL)
	}

	factor := cfg.Global.ReplicationFactor
	if factor <= 0 {
		factor = 1
	}

	nodes := make([]*common.Node, len(daemons))
	for i, d := range daemons {
		nodes[i] = &common.Node{ID: i, Weight: 1, Addr: d.Host, Domain: d.FailureDomain}
	}

	if contentHash != "" {
		cmap := &common.ClusterMap{Nodes: nodes}
		placement, pErr := cmap.Placement(contentHash, factor)
		if pErr == nil && len(placement) > 0 {
			return placement, nil
		}
	}

	if serverId >= 0 && serverId < len(daemons) {
		return []*common.Node{nodes[serverId]}, nil
	}
	return nil, fmt.Errorf("server ID %d out of range: %w", serverId, syscall.EINVAL)
}

func tryReplicaDownloads(cfg common.Configuration, encryptedName, contentHash string, candidates []*common.Node, dst io.Writer, router PheromoneRouter) error {
	seeker, isSeeker := dst.(io.Seeker)
	var startOffset int64
	if isSeeker {
		if cur, sErr := seeker.Seek(0, io.SeekCurrent); sErr == nil {
			startOffset = cur
		} else {
			isSeeker = false
		}
	}

	var lastErr error
	for _, candidate := range candidates {
		start := time.Now()
		if isSeeker {
			_, _ = seeker.Seek(startOffset, io.SeekStart)
		}

		err := Download(cfg, encryptedName, contentHash, candidate.ID, dst)
		if err == nil {
			// Success! Strengthen pheromone trail
			router.RecordSuccess(candidate.ID, time.Since(start))
			return nil
		}

		// Failure! Penalize sick or failing node
		router.RecordFailure(candidate.ID)
		lastErr = err
		log.Printf("AUDIT: Download from replica %d failed (%v), trying sibling replica...", candidate.ID, err)
	}

	return fmt.Errorf("all %d replica downloads failed (last error: %v): %w", len(candidates), lastErr, syscall.EHOSTUNREACH)
}

// shouldReportPrimarySplayFeedback reports whether this native upload should
// send trusted PrimarySplay end-to-end feedback (#1474).
func shouldReportPrimarySplayFeedback(cfg common.Configuration, replicationMode, replicas int) bool {
	if replicationMode != common.ReplicationPrimarySplay || replicas <= 0 {
		return false
	}
	ro := cfg.ReplicationOrder
	return ro.Enabled && ro.ObservationSource == common.ObservationSourceDataPath
}

type primarySplaySummary struct {
	start    time.Time
	size     int64
	acked    int
	replicas int
}

func sendPrimarySplayFeedback(dial func(string) (transport.Communicator, error), target, authToken string, timestamp int64, sum primarySplaySummary) {
	latency := time.Since(sum.start).Nanoseconds()
	if latency <= 0 {
		latency = 1
	}
	fb := common.UploadFeedback{
		Mode:      common.ReplicationPrimarySplay,
		Success:   sum.acked == sum.replicas,
		LatencyNs: latency,
		Bytes:     sum.size,
		Replicas:  sum.replicas,
		Acked:     sum.acked,
	}
	sendUploadFeedbackToTarget(dial, target, authToken, timestamp, fb)
}

// sendUploadFeedbackToTarget dials only the initial target daemon and reports
// feedback through a communicator exposing the trusted sender. Best-effort:
// failures never affect the upload result (#1480).
func sendUploadFeedbackToTarget(dial func(string) (transport.Communicator, error), target, authToken string, timestamp int64, fb common.UploadFeedback) {
	comm, err := dial(target)
	if err != nil {
		log.Printf("PrimarySplay feedback dial %s failed: %v", target, common.SanitizeLog(err.Error()))
		return
	}
	if sender, ok := comm.(interface {
		SendUploadFeedback(string, int64, common.UploadFeedback) error
	}); ok {
		if err := sender.SendUploadFeedback(authToken, timestamp, fb); err != nil {
			log.Printf("PrimarySplay feedback to %s failed: %v", target, common.SanitizeLog(err.Error()))
		}
	}
	_ = comm.Close()
}
