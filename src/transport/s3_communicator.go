package transport

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"hash"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/storage"
)

// LimitedConnReader wraps a net.Conn with an optional read limit used to
// enforce a bounded read window (e.g. while parsing an HTTP request header,
// Rule 24). All mutating methods are synchronized so the limiter can be driven
// from a different goroutine than the reader without racing (issue #652).
type LimitedConnReader struct {
	mu    sync.Mutex
	r     net.Conn
	limit int64
	read  int64
}

// Read reads up to len(p) bytes from the underlying connection while the
// configured byte limit allows, returning ENOBUFS once the limit is exceeded.
// The blocking read happens outside the lock so a stalled peer cannot starve
// concurrent SetLimit/ClearLimit calls (issue #652).
func (l *LimitedConnReader) Read(p []byte) (n int, err error) {
	l.mu.Lock()
	if l.limit > 0 && l.read >= l.limit {
		l.mu.Unlock()
		return 0, fmt.Errorf("read limit exceeded: %w", syscall.ENOBUFS)
	}
	if l.limit > 0 && int64(len(p)) > (l.limit-l.read) {
		p = p[:l.limit-l.read]
	}
	l.mu.Unlock()
	// Perform the blocking net read outside the lock so a stalled peer cannot
	// starve a concurrent SetLimit/ClearLimit from a limiter goroutine.
	n, err = l.r.Read(p)
	l.mu.Lock()
	l.read += int64(n)
	l.mu.Unlock()
	return n, err
}

// SetLimit imposes a byte limit on subsequent reads, resetting the count.
func (l *LimitedConnReader) SetLimit(limit int64) {
	l.mu.Lock()
	l.limit = limit
	l.read = 0
	l.mu.Unlock()
}

// ClearLimit removes the byte limit, allowing unlimited reads.
func (l *LimitedConnReader) ClearLimit() {
	l.mu.Lock()
	l.limit = 0
	l.read = 0
	l.mu.Unlock()
}

// S3Communicator adapts an S3-over-HTTP connection to the momo Communicator
// surface. It parses HTTP requests, verifies SigV4 signatures, and maps S3
// operations onto the storage layer.
type S3Communicator struct {
	conn       net.Conn
	connReader *LimitedConnReader
	reader     *bufio.Reader
	remoteAddr net.Addr

	// Client state
	clientAuthToken string
	clientTimestamp int64
	// tenantID is the authenticated tenant ID for multi-tenancy (R8, #936)
	tenantID string

	// denialAudit bounds how many refusal records a client can induce (#1321).
	denialAudit *denialAuditLimiter

	// maxObjectSize is the configured object limit; 0 uses the default.
	maxObjectSize int64

	// readHeaderTimeout bounds every HTTP request/response header read so a
	// slowloris client cannot hold the connection open indefinitely (#592).
	readHeaderTimeout time.Duration

	// Server state
	meta common.FileMetadata
	// metaParsed records that HandshakeServer already parsed the object metadata
	// for this request, so ReceiveMetadata must not wait for another one. It is a
	// flag rather than a check on meta.Name because a bucket-root request
	// legitimately yields an empty key.
	metaParsed bool
	// isExternalClient is true when the client did not send X-Momo-Requested-Mode,
	// indicating it is an external S3 client (e.g., aws-cli) that cannot perform
	// client-side replication.
	isExternalClient bool

	// Storage store for list, get, and delete operations
	store storage.Store

	// versioning is the R10 bucket-versioning capability of the store. Nil on
	// stores without versioning support — every versioning route then 501s.
	versioning VersioningStore

	// lock is the R10 object-lock capability of the store. Nil on stores
	// without lock support — every object-lock route then honest-501s.
	lock ObjectLockStore

	// lifecycle is the R10 bucket-lifecycle capability of the store. Nil on
	// stores without lifecycle support — every lifecycle route then 501s.
	lifecycle LifecycleStore
	// snapshots exposes per-bucket metadata snapshots (#1578).
	snapshots SnapshotStore
	// pins exposes GC pinning (#1577).
	pins PinStore

	// notification is the R10 bucket-notification capability of the store. Nil on
	// stores without notification support – every notification route then 501s.
	notification NotificationStore

	// notificationRetryMax bounds webhook delivery attempts per event when this
	// gateway itself dispatches an event (multipart completion, object delete).
	// 0 means the package default; set via SetNotificationRetryMax.
	notificationRetryMax int

	// configuredBucket is the single bucket name exposed by the S3 gateway for
	// bucket-management operations (issue #767). Empty means legacy flat
	// namespace mode where no bucket semantics are enforced.
	configuredBucket string

	// GlobalLister for scatter-gather list queries (optional)
	globalLister GlobalLister
	// LeaseAcquirer for lease-based consensus on deletes (optional)
	leaseAcquirer LeaseAcquirer
	// deleteLeaseTimeout bounds the S3 delete lease (#1636). Zero means the
	// 10s package default; wired from [p2p] lease_timeout by the daemon.
	deleteLeaseTimeout time.Duration
	// DeletePropagator for P2P delete fan-out (optional)
	deletePropagator DeletePropagator
	// OPRFService for threshold-OPRF evaluation (optional). Configured by the
	// server daemon so the dedicated /?momo-oprf-eval endpoint can gather peer
	// evaluations over P2P. Nil disables OPRF on this connection (issue #817).
	oprfService OPRFService
	// MetricsHook for instrumentation (optional)
	metricsHook MetricsHook
	// isPeer is always false for S3 connections (S3 clients are never peers).
	isPeer bool

	// Streaming (aws-chunked) upload state (issue #773). When a PUT arrives
	// with an aws-chunked body, the gateway decodes the framing at the
	// transport boundary, spills the de-framed content to a temp file, and
	// resolves meta.Hash/Size to the decoded content hash/size. The spill is
	// then replayed through Read() so the standard server pipeline sees only
	// de-framed content with the real content-addressed hash.
	streamingPayload bool
	streamingSpill   *os.File
	streamingReader  io.Reader
	// sigV4 holds the per-chunk verification context derived during SigV4
	// verification for signed streaming PUTs (issue #773).
	sigV4 *streamingSigningCtx

	// sigV4AccessKey and sigV4SecretKey are the dedicated S3 gateway SigV4
	// credentials (issue #656). When both are non-empty, inbound SigV4 requests
	// must present sigV4AccessKey and be signed with sigV4SecretKey, decoupling
	// gateway credentials from the momo auth token. When empty, the legacy
	// single-token mode applies (access key and secret both derived from the
	// global auth token).
	sigV4AccessKey string
	sigV4SecretKey string
}

// NewS3Communicator wraps a net.Conn as an S3 gateway communicator.
func NewS3Communicator(conn net.Conn) *S3Communicator {
	return newS3Communicator(conn, common.DefaultS3ReadHeaderTimeout)
}

func newS3Communicator(conn net.Conn, readHeaderTimeout time.Duration) *S3Communicator {
	connReader := &LimitedConnReader{r: conn}
	return &S3Communicator{
		conn:              conn,
		connReader:        connReader,
		reader:            bufio.NewReader(connReader),
		remoteAddr:        conn.RemoteAddr(),
		denialAudit:       newDenialAuditLimiter(),
		readHeaderTimeout: readHeaderTimeout,
	}
}

func (m *S3Communicator) headerTimeoutOrDefault() time.Duration {
	if m.readHeaderTimeout > 0 {
		return m.readHeaderTimeout
	}
	return common.DefaultS3ReadHeaderTimeout
}

// SetStore attaches the storage backend used for S3 object operations.
// VersioningStore is the capability interface the S3 gateway needs for R10
// bucket versioning (implemented by *storage.CASStore). Declared here per the
// consumer-side interface pattern (accept interfaces, return structs) so the
// communicator never depends on the concrete store.
type VersioningStore interface {
	SetBucketVersioning(bucket, status string) error
	BucketVersioning(bucket string) (status string, configured bool, err error)
	IsVersioned(bucket string) (enabled bool, err error)
	RecordVersion(bucket, key, hash string, size int64) (versionID string, err error)
	RecordDeleteMarker(bucket, key string) (versionID string, err error)
	LatestVersion(bucket, key string) (rec storage.VersionRecord, ok bool, err error)
	GetVersion(bucket, key, versionID string) (rec storage.VersionRecord, err error)
	GetVersionContent(bucket, key, versionID string) (rc io.ReadCloser, rec storage.VersionRecord, err error)
	ListVersions(bucket, prefix, keyMarker, versionIDMarker string, maxKeys int) (page storage.VersionPage, err error)
	DeleteVersion(bucket, key, versionID string, now int64, bypass bool) (deleted storage.VersionRecord, err error)
	RepointNamespace(name, hash string) error
}

func (m *S3Communicator) SetStore(store storage.Store) {
	m.store = store
	// Wire the versioning capability when the store provides one (CASStore
	// does; narrower test mocks may not).
	if vs, ok := store.(VersioningStore); ok {
		m.versioning = vs
	}
	if ls, ok := store.(LifecycleStore); ok {
		m.lifecycle = ls
	}
	if ss, ok := store.(SnapshotStore); ok {
		m.snapshots = ss
	}
	if ps, ok := store.(PinStore); ok {
		m.pins = ps
	}
	if ns, ok := store.(NotificationStore); ok {
		m.notification = ns
	}
	if ols, ok := store.(ObjectLockStore); ok {
		m.lock = ols
	}
}

// SetSigV4GatewayCredentials sets the dedicated SigV4 access/secret key pair
// this node's S3 gateway accepts from inbound external clients (issue #656).
// When both are non-empty the gateway requires inbound SigV4 requests to
// present the access key and be signed with the secret key; the momo auth
// token is then never used as either. Calling with empty values restores the
// legacy single-token mode (access key and secret derived from the auth token).
func (m *S3Communicator) SetSigV4GatewayCredentials(accessKey, secretKey string) {
	m.sigV4AccessKey = accessKey
	m.sigV4SecretKey = secretKey
}

// SetConfiguredBucket sets the single bucket name exposed by the S3 gateway for
// bucket-management operations (issue #767). An empty value disables bucket
// semantics (legacy flat namespace mode).
func (m *S3Communicator) SetConfiguredBucket(bucket string) {
	m.configuredBucket = bucket
}

// SetNotificationRetryMax sets the webhook delivery attempt bound used when this
// gateway dispatches a notification itself (multipart completion, delete).
// Values < 1 are ignored so the package default applies.
func (m *S3Communicator) SetNotificationRetryMax(n int) {
	if n >= 1 {
		m.notificationRetryMax = n
	}
}

// SetDeleteLeaseTimeout sets the lease duration used by S3 delete operations
// (#1636, from [p2p] lease_timeout). Non-positive values are ignored so the
// 10s package default applies.
func (m *S3Communicator) SetDeleteLeaseTimeout(d time.Duration) {
	if d > 0 {
		m.deleteLeaseTimeout = d
	}
}

// ConfiguredBucket exposes the single S3 bucket name to the server layer
// (used by the ingest hook that records object versions, R10 #938).
func (m *S3Communicator) ConfiguredBucket() string {
	return m.configuredBucket
}

// validBucket reports whether the addressed bucket name is acceptable under the
// single-bucket policy. When no bucket is configured (legacy flat mode), any
// bucket name is accepted.
func (m *S3Communicator) validBucket(bucket string) bool {
	return m.configuredBucket == "" || bucket == m.configuredBucket
}

// listFiles returns the files in the store, using scatter-gather when available
// so DeleteBucket emptiness checks agree with ListObjectsV2.
func (m *S3Communicator) listFiles(timeout time.Duration) ([]common.FileMetadata, error) {
	if m.globalLister != nil {
		return m.globalLister.GlobalList(timeout)
	}
	return m.store.List()
}

// SetGlobalLister sets the scatter-gather list capability.
func (m *S3Communicator) SetGlobalLister(gl GlobalLister) {
	m.globalLister = gl
}

// SetLeaseAcquirer sets the lease-based consensus capability.
func (m *S3Communicator) SetLeaseAcquirer(la LeaseAcquirer) {
	m.leaseAcquirer = la
}

// SetDeletePropagator sets the P2P delete propagation capability.
func (m *S3Communicator) SetDeletePropagator(dp DeletePropagator) {
	m.deletePropagator = dp
}

// SetMetricsHook sets the metrics instrumentation hook.
func (m *S3Communicator) SetMetricsHook(hook MetricsHook) {
	m.metricsHook = hook
}

// SetOPRFService stores the threshold-OPRF evaluation service so the dedicated
// POST /?momo-oprf-eval endpoint can serve confidential-dedup evaluations on
// the S3 gateway (issue #817). Nil disables OPRF on this connection.
func (m *S3Communicator) SetOPRFService(s OPRFService) {
	m.oprfService = s
}

// s3OPRFEvalTimeout bounds the threshold-OPRF evaluation performed server-side
// when serving a /?momo-oprf-eval request (issue #817). It must be generous
// enough for the P2P round-trips to peers, while preventing a hung evaluation
// from pinning the connection.
const s3OPRFEvalTimeout = 10 * time.Second

const (
	s3HeaderAmzContentSha256 = "X-Amz-Content-Sha256"
	s3QueryListType          = "list-type"
	s3XML200Prefix           = "HTTP/1.1 200 OK\r\nContent-Type: application/xml\r\nContent-Length: "
	s3MsgInsufficientStorage = "There is insufficient storage space to complete the request."
	s3HeaderChecksumAlgo     = "x-amz-checksum-algorithm"
	s3DefaultHost            = "127.0.0.1"
	s3AuthBearerPrefix       = "\r\nAuthorization: Bearer "
	s3TimestampPrefix        = "\r\nX-Momo-Timestamp: "
	s3CRLFConnectionClose    = "\r\nConnection: close\r\n\r\n"
	s3HeaderContentEncoding  = "Content-Encoding"
	s3HeaderContentType      = "content-type"
	s3ConnectionClose        = "Connection: close\r\n\r\n"
	s3MsgStoreNotReady       = "The storage store is not initialized."
	s3MsgInternalError       = "The request failed due to an internal error."
)

// SendOPRFEval implements the Communicator interface for the S3 gateway over a
// dedicated HTTP endpoint. It sends the 32-byte blinded dedup tag and reads the
// evaluation records back in the same wire layout the native protocols use, so
// confidential dedup works uniformly across all four transports (issue #817).
func (m *S3Communicator) SendOPRFEval(authToken string, timestamp int64, blinded []byte, threshold int) (results []OPRFEvalResult, err error) {
	defer common.RecoverErr("S3 SendOPRFEval", &err)

	if len(blinded) != 32 {
		return nil, fmt.Errorf("oprf: blinded tag must be 32 bytes: %w", syscall.EINVAL)
	}
	if strings.ContainsAny(authToken, "\r\n") {
		return nil, fmt.Errorf("auth token contains CRLF characters: %w", syscall.EINVAL)
	}

	host := s3DefaultHost
	if m.remoteAddr != nil {
		host = m.remoteAddr.String()
	}
	if strings.ContainsAny(host, "\r\n") {
		return nil, fmt.Errorf("host contains CRLF characters: %w", syscall.EINVAL)
	}

	// ⚡ Bolt: stack-allocated request header buffer.
	var buf [384]byte
	b := buf[:0]
	b = append(b, "POST /?momo-oprf-eval HTTP/1.1\r\nHost: "...)
	b = append(b, host...)
	b = append(b, s3AuthBearerPrefix...)
	b = append(b, authToken...)
	b = append(b, s3TimestampPrefix...)
	b = strconv.AppendInt(b, timestamp, 10)
	b = append(b, "\r\nContent-Length: 32\r\nConnection: close\r\n\r\n"...)
	if len(b) > len(buf) {
		return nil, fmt.Errorf("oprf: request header exceeds stack buffer: %w", syscall.ENOBUFS)
	}

	m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	defer m.conn.SetWriteDeadline(time.Time{})
	if _, werr := m.conn.Write(b); werr != nil {
		return nil, fmt.Errorf("oprf: failed to write request header: %v: %w", werr, syscall.EPIPE)
	}
	if _, werr := m.conn.Write(blinded); werr != nil {
		return nil, fmt.Errorf("oprf: failed to write blinded tag: %v: %w", werr, syscall.EPIPE)
	}

	_ = m.conn.SetReadDeadline(time.Now().Add(m.headerTimeoutOrDefault()))
	resp, rerr := http.ReadResponse(m.reader, nil)
	m.conn.SetReadDeadline(time.Time{})
	if rerr != nil {
		return nil, fmt.Errorf("oprf: failed to read response: %v: %w", rerr, syscall.EBADMSG)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("oprf: server returned HTTP %d: %w", resp.StatusCode, syscall.EBADMSG)
	}

	// Parse the eval body in the same wire layout as the native protocols:
	// [4-byte BE count] then count × (4-byte BE ShareIndex + 4-byte BE EvalLen + EvalLen bytes).
	var countBuf [4]byte
	if _, err := io.ReadFull(resp.Body, countBuf[:]); err != nil {
		return nil, fmt.Errorf("oprf: failed to read result count: %v: %w", err, syscall.EBADMSG)
	}
	count := int(binary.BigEndian.Uint32(countBuf[:]))
	if count == 0 {
		return nil, fmt.Errorf("oprf: no evaluations returned (quorum not met): %w", syscall.EAGAIN)
	}
	if count > 255 {
		return nil, fmt.Errorf("oprf: implausible evaluation count %d: %w", count, syscall.EBADMSG)
	}

	results = make([]OPRFEvalResult, 0, count)
	for i := 0; i < count; i++ {
		var idxBuf [4]byte
		if _, err := io.ReadFull(resp.Body, idxBuf[:]); err != nil {
			return nil, fmt.Errorf("oprf: failed to read share index: %v: %w", err, syscall.EBADMSG)
		}
		var lenBuf [4]byte
		if _, err := io.ReadFull(resp.Body, lenBuf[:]); err != nil {
			return nil, fmt.Errorf("oprf: failed to read eval length: %v: %w", err, syscall.EBADMSG)
		}
		evalLen := int(binary.BigEndian.Uint32(lenBuf[:]))
		if evalLen > 32 {
			return nil, fmt.Errorf("oprf: implausible eval length %d: %w", evalLen, syscall.EBADMSG)
		}
		eval := make([]byte, evalLen)
		if _, err := io.ReadFull(resp.Body, eval); err != nil {
			return nil, fmt.Errorf("oprf: failed to read eval: %v: %w", err, syscall.EBADMSG)
		}
		results = append(results, OPRFEvalResult{
			ShareIndex: int(binary.BigEndian.Uint32(idxBuf[:])),
			Eval:       eval,
		})
	}

	if len(results) < threshold {
		return nil, fmt.Errorf("oprf: only %d evaluations, need %d: %w", len(results), threshold, syscall.EAGAIN)
	}
	return results, nil
}

// Read reads from the underlying HTTP connection.
func (m *S3Communicator) Read(p []byte) (n int, err error) {
	return m.readUnderlying(p)
}

// readUnderlying is the wire source read without checksum accumulation (issue
// #903): additive-checksum verification now lives centrally in the shared
// ingest path (getFile) via ChecksumExpectations, not in the surface reader.
func (m *S3Communicator) readUnderlying(p []byte) (n int, err error) {
	defer common.RecoverErr("S3 Read", &err)
	// A decoded aws-chunked payload is replayed from the spill file so the
	// server pipeline (getFile/store.Put) consumes only de-framed content.
	var r io.Reader = m.reader
	if m.streamingPayload && m.streamingReader != nil {
		r = m.streamingReader
	}
	n, err = r.Read(p)
	return n, err
}

// ChecksumExpectations returns the additive integrity checksum(s) a client
// supplied for this object, derived from the captured S3 headers (issue #903).
// It satisfies the protocol-agnostic transport.ChecksumProvider interface so
// the shared ingest path (getFile) verifies them centrally. Values come from
// x-amz-checksum-<algo> (present for both direct clients and replicated
// X-Momo-S3-Meta forwarding); compute-only requests (algorithm marker with no
// value) return nothing to verify.
func (m *S3Communicator) ChecksumExpectations() []common.ChecksumRef {
	algo := normalizeChecksumAlgorithm(m.meta.S3Headers[s3HeaderChecksumAlgo])
	if algo == "" {
		return nil
	}
	val := m.meta.S3Headers[checksumHeaderFor(algo)]
	if val == "" {
		return nil
	}
	return []common.ChecksumRef{{Algorithm: algo, Value: val}}
}

// OnIntegrityChecksumMismatch is invoked by getFile when a client-supplied
// additive checksum fails verification. It writes the S3 400 BadDigest response
// so the client is informed, and returns a POSIX-mapped error that getFile
// propagates (which also deletes the just-stored object).
func (m *S3Communicator) OnIntegrityChecksumMismatch() error {
	m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	writeS3Error(m.conn, http.StatusBadRequest, "BadDigest",
		s3MsgChecksumMismatch, m.meta.Name)
	return fmt.Errorf("s3 checksum mismatch: %w", syscall.EBADMSG)
}

// OnStorageError handles storage errors (e.g., ENOSPC) during S3 file ingest.
// It writes the appropriate S3 error response and returns the error.
func (m *S3Communicator) OnStorageError(err error) error {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Panic recovered in S3 OnStorageError: %v", r)
		}
	}()

	m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	defer m.conn.SetWriteDeadline(time.Time{})

	if errors.Is(err, syscall.ENOSPC) {
		writeS3Error(m.conn, http.StatusInsufficientStorage, "InsufficientStorage",
			s3MsgInsufficientStorage, m.meta.Name)
		return err
	}
	// R8 quotas (#1315): the object was refused before its bytes were accepted.
	if errors.Is(err, syscall.EDQUOT) {
		m.writeAuditLog("PutObject", m.meta.Name, "denied")
		if dr, ok := m.metricsHook.(DenialReporter); ok {
			dr.IncQuotaRefusal()
		}
		_, _ = writeS3Error(m.conn, http.StatusForbidden, "QuotaExceeded",
			"The tenant quota for this bucket owner has been exceeded.", m.meta.Name)
		return err
	}
	return err
}

// tenantQuotaAdjuster is the optional storage seam for per-tenant quota
// accounting (#1315). Stores without it leave quotas unenforced.
type tenantQuotaAdjuster interface {
	AdjustTenantQuota(tenantID string, deltaBytes, deltaObjects int64) error
}

// Write writes to the underlying HTTP connection.
func (m *S3Communicator) Write(p []byte) (n int, err error) {
	defer common.RecoverErr("S3 Write", &err)
	return m.conn.Write(p)
}

// Close closes the underlying connection.
func (m *S3Communicator) Close() (err error) {
	defer common.RecoverErr("S3 Close", &err)
	if m.streamingSpill != nil {
		name := m.streamingSpill.Name()
		m.streamingSpill.Close()
		os.Remove(name)
		m.streamingSpill = nil
		m.streamingReader = nil
		m.streamingPayload = false
	}
	return m.conn.Close()
}

// SetAbsoluteDeadline sets a hard deadline for all subsequent operations
// on the connection.
func (m *S3Communicator) SetAbsoluteDeadline(t interface{}) (err error) {
	defer common.RecoverErr("S3 SetAbsoluteDeadline", &err)
	deadline, ok := t.(time.Time)
	if !ok {
		return fmt.Errorf("invalid deadline type: expected time.Time")
	}
	return m.conn.SetDeadline(deadline)
}

// HandshakeClient sends an OPTIONS preflight request to the server to
// negotiate the effective replication mode for the S3 session.
func (m *S3Communicator) HandshakeClient(authToken string, timestamp int64, requestedMode int) (finalMode int, err error) {
	defer common.RecoverErr("S3 HandshakeClient", &err)

	m.clientAuthToken = authToken
	m.clientTimestamp = timestamp

	host := s3DefaultHost
	if m.remoteAddr != nil {
		host = m.remoteAddr.String()
	}

	if strings.ContainsAny(authToken, "\r\n") {
		return 0, fmt.Errorf("auth token contains CRLF characters: %w", syscall.EINVAL)
	}
	if strings.ContainsAny(host, "\r\n") {
		return 0, fmt.Errorf("host contains CRLF characters: %w", syscall.EINVAL)
	}

	// ⚡ Bolt: Eliminate fmt.Sprintf and string allocations using stack-allocated buffer
	var buf [256]byte
	b := buf[:0]
	b = append(b, "OPTIONS / HTTP/1.1\r\nHost: "...)
	b = append(b, host...)
	b = append(b, s3AuthBearerPrefix...)
	b = append(b, authToken...)
	b = append(b, s3TimestampPrefix...)
	b = strconv.AppendInt(b, timestamp, 10)
	b = append(b, "\r\nX-Momo-Requested-Mode: "...)
	b = strconv.AppendInt(b, int64(requestedMode), 10)
	b = append(b, "\r\n\r\n"...)

	// 🛡️ Zero-Crash: Defensive bounds check to verify the formatted content fits safely within the stack buffer
	if len(b) > 256 {
		return 0, fmt.Errorf("buffer overflow: formatted data exceeds stack capacity: %w", syscall.ENOBUFS)
	}

	// 🛡️ Zero-Crash: Set a short write deadline to prevent stalled socket hanging
	m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	defer m.conn.SetWriteDeadline(time.Time{})

	if _, err := m.conn.Write(b); err != nil {
		return 0, fmt.Errorf("failed to write handshake request: %v: %w", err, syscall.EPIPE)
	}

	// 🛡️ Zero-Crash: Set a read deadline before reading the handshake response to
	// prevent the client from blocking indefinitely on an unresponsive server (issue #620).
	_ = m.conn.SetReadDeadline(time.Now().Add(m.headerTimeoutOrDefault()))
	resp, err := http.ReadResponse(m.reader, nil)
	m.conn.SetReadDeadline(time.Time{})
	if err != nil {
		return 0, fmt.Errorf("failed to read handshake response: %v: %w", err, syscall.EBADMSG)
	}
	defer resp.Body.Close()

	modeStr := resp.Header.Get("X-Momo-Replication-Mode")
	if modeStr == "" {
		// 🛡️ Rule 10: Map missing protocol headers to syscall.EBADMSG for consistent propagation.
		return 0, fmt.Errorf("missing replication mode header: %w", syscall.EBADMSG)
	}

	// 🛡️ Zero-Crash: Defensive parsing of external headers
	finalMode, err = strconv.Atoi(modeStr)
	if err != nil {
		return 0, fmt.Errorf("invalid replication mode header: %s: %w", modeStr, syscall.EBADMSG)
	}
	return finalMode, nil
}

// HandshakeServer validates the SigV4 credentials for an S3 request. When
// dedicated gateway credentials are configured, the access key must match and
// the signature must verify with the gateway secret; otherwise the legacy
// single-token mode applies (issue #656).
func (m *S3Communicator) HandshakeServer(expectedAuthToken []byte) (requestedMode int, timestamp int64, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Panic recovered in S3 HandshakeServer: %v", r)
			err = syscall.EIO
			if m != nil && m.conn != nil {
				_ = m.conn.Close()
			}
		}
	}()

	req, err := m.readS3HandshakeRequest()
	if err != nil {
		return 0, 0, err
	}
	closeUnneededRequestBody(req)
	if err := m.authenticateS3Request(req, expectedAuthToken); err != nil {
		return 0, 0, err
	}
	if err := m.rejectTraversalPath(req); err != nil {
		return 0, 0, err
	}
	if handled, mode, ts, herr := m.routeS3OPRFEval(req); handled {
		return mode, ts, herr
	}
	bucket, key := extractS3BucketAndKey(req)
	if err := m.rejectUnsupportedSubresources(req, bucket, key); err != nil {
		return 0, 0, err
	}
	if err := m.authorizeS3Request(req, bucket, key); err != nil {
		return 0, 0, err
	}
	if req.Method != "PUT" {
		return m.dispatchS3NonPut(req, bucket, key)
	}
	return m.completeS3PutHandshake(req, bucket, key)
}

func (m *S3Communicator) setWriteDeadline5() {
	_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
}

func (m *S3Communicator) readS3HandshakeRequest() (*http.Request, error) {
	m.connReader.SetLimit(65536)                                           // 🛡️ Bounded Network Loop/Read (Rule 24)
	defer m.connReader.ClearLimit()                                        // 🛡️ Always clear, even if ReadRequest panics (issue #653)
	_ = m.conn.SetReadDeadline(time.Now().Add(m.headerTimeoutOrDefault())) // 🛡️ Slowloris mitigation (issue #592)
	req, err := http.ReadRequest(m.reader)
	_ = m.conn.SetReadDeadline(time.Time{})
	m.connReader.ClearLimit() // clear immediately so body streaming is never limited (issue #653 regression)
	if err != nil {
		return nil, fmt.Errorf("failed to read handshake request: %v: %w", err, syscall.EBADMSG)
	}
	return req, nil
}

func closeUnneededRequestBody(req *http.Request) {
	// Keep the body open for PUT (upload), for POST ?delete (batch DeleteObjects),
	// and for the POST /?momo-oprf-eval endpoint (issue #817), whose bodies must
	// be read inside their handlers.
	if req.Method == "PUT" {
		return
	}
	q := req.URL.Query()
	_, hasDelete := q["delete"]
	_, isOPRFEval := q["momo-oprf-eval"]
	if req.Method != "POST" || (!hasDelete && !isOPRFEval) {
		_ = req.Body.Close()
	}
}

func (m *S3Communicator) authenticateS3Request(req *http.Request, expectedAuthToken []byte) error {
	authHeader := req.Header.Get("Authorization")
	token, isSigV4, err := m.extractAuthToken(req, authHeader)
	if err != nil {
		return err
	}
	gatewayCreds, err := m.authenticateToken(token, expectedAuthToken, isSigV4)
	if err != nil {
		return err
	}
	if !isSigV4 {
		return nil
	}
	return m.verifyAndSetupSigV4(req, authHeader, token, expectedAuthToken, gatewayCreds)
}

func (m *S3Communicator) extractAuthToken(req *http.Request, authHeader string) (token string, isSigV4 bool, err error) {
	if strings.HasPrefix(authHeader, "Bearer ") {
		return strings.TrimPrefix(authHeader, "Bearer "), false, nil
	}
	if strings.HasPrefix(authHeader, "AWS4-HMAC-SHA256 ") {
		components, perr := parseSigV4AuthHeader(authHeader)
		if perr != nil {
			m.setWriteDeadline5()
			_, _ = writeS3Error(m.conn, http.StatusForbidden, "AuthorizationHeaderMalformed", "The authorization header is malformed.", "")
			return "", true, syscall.EACCES
		}
		return components.AccessKey, true, nil
	}
	if p, ok := parseSigV4QueryAuth(req); ok {
		return p.AccessKey, true, nil
	}
	if isPresignedSigV4(req) {
		// X-Amz-Algorithm present but required presigned params incomplete → 400.
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusBadRequest, "AuthorizationQueryParametersError", "Query-string authentication parameters are missing or malformed.", "")
		return "", false, fmt.Errorf("incomplete presigned auth query parameters: %w", syscall.EBADMSG)
	}
	return "", false, nil
}

func (m *S3Communicator) authenticateToken(token string, expectedAuthToken []byte, isSigV4 bool) (gatewayCreds bool, err error) {
	// A credential longer than the token width cannot be valid, and comparing it
	// would panic inside PadString on attacker-controlled input. Refuse it cleanly.
	if len(token) > common.AuthTokenLength {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusForbidden, "AccessDenied", s3MsgAccessDenied, "")
		return false, syscall.EACCES
	}
	// issue #656: when dedicated S3 gateway SigV4 credentials are configured,
	// inbound SigV4 requests must present the gateway access key and be signed
	// with the gateway secret key. Otherwise the legacy single-token mode holds
	// (access key and secret both derived from the momo auth token).
	gatewayCreds = isSigV4 && m.sigV4AccessKey != ""
	if gatewayCreds {
		want := []byte(common.PadString(common.TrimNullBytesString([]byte(m.sigV4AccessKey)), common.AuthTokenLength))
		if subtle.ConstantTimeCompare([]byte(common.PadString(token, common.AuthTokenLength)), want) != 1 {
			m.setWriteDeadline5()
			_, _ = writeS3Error(m.conn, http.StatusForbidden, "AccessDenied", s3MsgAccessDenied, "")
			return false, syscall.EACCES
		}
		// External S3 client using gateway SigV4 credentials is never a peer.
		m.isPeer = false
		return true, nil
	}
	tokenBuf := []byte(common.PadString(token, common.AuthTokenLength))
	if subtle.ConstantTimeCompare(tokenBuf, expectedAuthToken) == 1 {
		m.isPeer = false
	} else if peerToken := common.DerivePeerToken(expectedAuthToken); subtle.ConstantTimeCompare(tokenBuf, peerToken) == 1 {
		m.isPeer = true
	} else if tenantID := m.resolveTenantToken(token); tenantID != "" {
		// R8 (#1316): a tenant's auth_token is a credential in its own right.
		// Binding it here is what makes ACLs, quotas and tenant-attributed
		// audit entries reachable at all.
		m.tenantID = tenantID
		m.isPeer = false
	} else {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusForbidden, "AccessDenied", s3MsgAccessDenied, "")
		return false, syscall.EACCES
	}
	return false, nil
}

func (m *S3Communicator) verifyAndSetupSigV4(req *http.Request, authHeader, token string, expectedAuthToken []byte, gatewayCreds bool) error {
	secretKey := common.TrimNullBytesString(expectedAuthToken)
	if gatewayCreds {
		secretKey = common.TrimNullBytesString([]byte(m.sigV4SecretKey))
	} else if m.tenantID != "" {
		// Single-token convention, scoped to the tenant: the presented access
		// key doubles as the signing secret.
		secretKey = common.TrimNullBytesString([]byte(token))
	}
	if !verifySigV4Signature(req, authHeader, secretKey) {
		m.writeSigV4Failure(req)
		return syscall.EACCES
	}
	if req.Method == "PUT" && isStreamingLiteral(req.Header.Get(s3HeaderAmzContentSha256)) {
		m.initStreamingSigningContext(req, authHeader, secretKey)
	}
	return nil
}

func (m *S3Communicator) writeSigV4Failure(req *http.Request) {
	log.Printf("AUDIT: SigV4 signature verification failed from %s", m.conn.RemoteAddr())
	m.setWriteDeadline5()
	code, msg := "SignatureDoesNotMatch", "The request signature we calculated does not match the signature you provided. Check your AWS secret access key and signing method."
	if isPresignedSigV4(req) && !verifySigV4Expiry(req) {
		code, msg = "AccessDenied", "Request has expired."
	}
	_, _ = writeS3Error(m.conn, http.StatusForbidden, code, msg, "")
}

func (m *S3Communicator) initStreamingSigningContext(req *http.Request, authHeader, secretKey string) {
	// issue #773: derive the per-chunk verification context for signed
	// streaming PUTs from the (already verified) request signature. The
	// seed signature is the request signature; chunk signatures chain from
	// it with the same derived signing key/date/scope.
	if comps, err := parseSigV4AuthHeader(authHeader); err == nil {
		amzDate := req.Header.Get("X-Amz-Date")
		if amzDate == "" {
			amzDate = comps.AmzDate
		}
		m.sigV4 = &streamingSigningCtx{
			signingKey: deriveSigningKey(secretKey, comps.DateStamp, comps.Region),
			amzDate:    amzDate,
			scope:      comps.DateStamp + "/" + comps.Region + "/s3/aws4_request",
			seedSig:    comps.Signature,
		}
		return
	}
	if comps, ok := parseSigV4QueryAuth(req); ok {
		m.sigV4 = &streamingSigningCtx{
			signingKey: deriveSigningKey(secretKey, comps.DateStamp, comps.Region),
			amzDate:    comps.AmzDate,
			scope:      comps.DateStamp + "/" + comps.Region + "/s3/aws4_request",
			seedSig:    comps.Signature,
		}
	}
	// No SigV4 auth (e.g. Bearer momo peer): m.sigV4 stays nil and the
	// body is de-framed in unsigned mode.
}

func (m *S3Communicator) rejectTraversalPath(req *http.Request) error {
	// 🛡️ Sentinel: Reject requests containing directory traversal characters (".." or "\\") to prevent path traversal attacks.
	if strings.Contains(req.URL.Path, "..") || strings.Contains(req.URL.Path, "\\") {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusBadRequest, "InvalidArgument", "Invalid key path.", req.URL.Path)
		return fmt.Errorf("invalid key path traversal: %s: %w", req.URL.Path, syscall.EBADMSG)
	}
	return nil
}

func (m *S3Communicator) routeS3OPRFEval(req *http.Request) (bool, int, int64, error) {
	// 🛡️ Dedicated threshold-OPRF evaluation endpoint (issue #817): POST
	// /?momo-oprf-eval carries a 32-byte blinded dedup tag and returns the peer
	// evaluations. It is intercepted before S3 REST routing so the momo client
	// gets confidential dedup uniformly across all four transports. Only
	// authenticated callers reach here (auth validated above).
	_, isOPRFEval := req.URL.Query()["momo-oprf-eval"]
	if req.Method != "POST" || !isOPRFEval {
		return false, 0, 0, nil
	}
	if m.oprfService == nil {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusNotImplemented, "NotImplemented", "Threshold-OPRF confidential dedup is not enabled on this node.", "")
		return true, 0, 0, fmt.Errorf("oprf evaluation not enabled: %w", syscall.ENOTSUP)
	}
	mode, ts, err := m.handleOPRFEval(req)
	return true, mode, ts, err
}

func (m *S3Communicator) rejectUnsupportedSubresources(req *http.Request, bucket, key string) error {
	q := req.URL.Query()
	// Issue #820 (P3) / #912: reject unsupported bucket-config subresources at
	// the bucket root with a clean 501 NotImplemented (honest posture), before
	// any object/list/multipart routing. Supported subresources (location,
	// list-type, uploads, uploadId/partNumber, delete) are not in the reject set.
	if key == "" {
		if op, unsupported := unsupportedBucketConfigSubresource(q); unsupported {
			m.setWriteDeadline5()
			_, _ = writeS3Error(m.conn, http.StatusNotImplemented, "NotImplemented",
				fmt.Sprintf("The specified %s operation is not supported by this server.", op), bucket)
			return fmt.Errorf("unsupported bucket-config subresource %q: %w", op, syscall.ENOTSUP)
		}
	}
	// Issue #820 (P4) / #914: reject unsupported object-level subresources at an
	// object key with a clean 501 NotImplemented (honest posture), before any
	// object/list/multipart routing. Supported object params (uploadId,
	// partNumber) are not in the reject set.
	if key != "" {
		if op, unsupported := unsupportedObjectSubresource(q); unsupported {
			m.setWriteDeadline5()
			_, _ = writeS3Error(m.conn, http.StatusNotImplemented, "NotImplemented",
				fmt.Sprintf("The specified %s operation is not supported by this server.", op), key)
			return fmt.Errorf("unsupported object subresource %q: %w", op, syscall.ENOTSUP)
		}
	}
	return nil
}

func (m *S3Communicator) authorizeS3Request(req *http.Request, bucket, key string) error {
	if m.tenantID == "" || m.store == nil {
		return nil
	}
	perm := permissionForS3Method(req.Method)
	resource := s3ResourceName(bucket, key)
	authorizer, ok := m.store.(interface {
		Authorize(string, common.Permission, string) error
	})
	if !ok {
		return nil
	}
	if err := authorizer.Authorize(m.tenantID, perm, resource); err != nil {
		// A refusal completes no operation, so nothing else would record
		// it: audit it and count it here (#1319).
		m.writeAuditLog("Authorize", resource, "denied")
		if dr, ok := m.metricsHook.(DenialReporter); ok {
			dr.IncAuthzDenial()
		}
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusForbidden, "AccessDenied", err.Error(), "")
		return err
	}
	return nil
}

func permissionForS3Method(method string) common.Permission {
	switch method {
	case "GET", "HEAD":
		return common.PermRead
	case "PUT", "POST":
		return common.PermWrite
	case "DELETE":
		return common.PermDelete
	default:
		return common.PermRead
	}
}

func s3ResourceName(bucket, key string) string {
	if key != "" {
		return "object/" + bucket + "/" + key
	}
	return "bucket/" + bucket
}

func (m *S3Communicator) dispatchS3NonPut(req *http.Request, bucket, key string) (int, int64, error) {
	switch req.Method {
	case "POST":
		return m.handleS3Post(req, bucket, key)
	case "GET":
		return m.handleS3Get(req, bucket, key)
	case "HEAD":
		return m.handleS3Head(req, bucket, key)
	case "DELETE":
		return m.handleS3Delete(req, bucket, key)
	default:
		mode, ts, err := m.parseS3HandshakeHeaders(req)
		return mode, ts, err
	}
}

func (m *S3Communicator) handleS3Post(req *http.Request, bucket, key string) (int, int64, error) {
	q := req.URL.Query()
	if _, hasUploads := q["uploads"]; hasUploads && key != "" {
		return m.handlePostCreateMultipart(bucket, key)
	}
	if _, hasUploadID := q["uploadId"]; hasUploadID && key != "" {
		return m.handlePostCompleteMultipart(req, bucket, key)
	}
	if _, hasDelete := q["delete"]; hasDelete {
		return m.handlePostBatchDelete(req, bucket)
	}
	if _, hasRestore := q["snapshot-restore"]; hasRestore && key == "" {
		if m.snapshots == nil {
			return 0, 0, m.rejectSnapshotsUnsupported(bucket)
		}
		return m.handlePostRestoreSnapshot(bucket, q)
	}
	mode, ts, err := m.parseS3HandshakeHeaders(req)
	return mode, ts, err
}

func (m *S3Communicator) handlePostCreateMultipart(bucket, key string) (int, int64, error) {
	if err := m.requireValidBucket(bucket); err != nil {
		return 0, 0, err
	}
	return m.handleCreateMultipartUpload(bucket, key)
}

func (m *S3Communicator) handlePostCompleteMultipart(req *http.Request, bucket, key string) (int, int64, error) {
	if err := m.requireValidBucket(bucket); err != nil {
		return 0, 0, err
	}
	if m.store == nil {
		return 0, 0, m.writeStoreNotReady()
	}
	return m.handleCompleteMultipartUpload(req, bucket, key)
}

func (m *S3Communicator) handlePostBatchDelete(req *http.Request, bucket string) (int, int64, error) {
	if m.store == nil {
		return 0, 0, m.writeStoreNotReady()
	}
	return m.handleBatchDelete(bucket, req)
}

func (m *S3Communicator) writeStoreNotReady() error {
	m.setWriteDeadline5()
	_, _ = writeS3Error(m.conn, http.StatusInternalServerError, "InternalError", s3MsgStoreNotReady, "")
	return fmt.Errorf("storage store not initialized")
}

func (m *S3Communicator) writeNoSuchBucket(bucket string) error {
	m.setWriteDeadline5()
	_, _ = writeS3Error(m.conn, http.StatusNotFound, "NoSuchBucket", s3MsgNoSuchBucket, bucket)
	return fmt.Errorf("unknown bucket %q: %w", bucket, syscall.ENOENT)
}

func (m *S3Communicator) requireValidBucket(bucket string) error {
	if m.validBucket(bucket) {
		return nil
	}
	return m.writeNoSuchBucket(bucket)
}

func (m *S3Communicator) handleS3Get(req *http.Request, bucket, key string) (int, int64, error) {
	if m.store == nil {
		return 0, 0, m.writeStoreNotReady()
	}
	q := req.URL.Query()
	if handled, code, ts, err := m.handleGetRootAndBucketRoutes(req, q, bucket, key); handled {
		return code, ts, err
	}
	if key == "" || q.Get(s3QueryListType) == "2" {
		return m.handleS3ListObjects(req, q, bucket)
	}
	if handled, code, ts, err := m.handleGetMultipartRoutes(q, bucket, key); handled {
		return code, ts, err
	}
	if err := m.requireValidBucket(bucket); err != nil {
		return 0, 0, err
	}
	return m.handleSetGetObjectRoute(req, q, bucket, key)
}

func (m *S3Communicator) handleGetRootAndBucketRoutes(req *http.Request, q url.Values, bucket, key string) (bool, int, int64, error) {
	if bucket == "" && q.Get(s3QueryListType) == "" {
		m.setWriteDeadline5()
		xmlBytes := FormatListBucketsXML(m.configuredBucket)
		if _, werr := writeXMLResponse(m.conn, xmlBytes); werr != nil {
			return true, 0, 0, werr
		}
		return true, 0, 0, ErrRequestHandled
	}
	if key == "" {
		if _, hasLocation := q["location"]; hasLocation {
			if err := m.requireValidBucket(bucket); err != nil {
				return true, 0, 0, err
			}
			m.setWriteDeadline5()
			xmlBytes := FormatGetBucketLocationXML("")
			if _, werr := writeXMLResponse(m.conn, xmlBytes); werr != nil {
				return true, 0, 0, werr
			}
			return true, 0, 0, ErrRequestHandled
		}
		return m.handleGetBucketConfigRoutes(q, bucket)
	}
	return false, 0, 0, nil
}

func (m *S3Communicator) handleGetBucketConfigRoutes(q url.Values, bucket string) (bool, int, int64, error) {
	// R10 Phase 1 (#938): bucket versioning configuration + version listing.
	if _, hasVersioning := q["versioning"]; hasVersioning {
		if m.versioning == nil {
			return true, 0, 0, m.rejectVersioningUnsupported(bucket)
		}
		code, ts, err := m.handleGetVersioning(bucket)
		return true, code, ts, err
	}
	if _, hasVersions := q["versions"]; hasVersions {
		if m.versioning == nil {
			return true, 0, 0, m.rejectVersioningUnsupported(bucket)
		}
		code, ts, err := m.handleGetVersions(bucket, q)
		return true, code, ts, err
	}
	// R10 Phase 2 (#938): bucket lifecycle configuration.
	if _, hasLifecycle := q["lifecycle"]; hasLifecycle {
		if m.lifecycle == nil {
			return true, 0, 0, m.rejectLifecycleUnsupported(bucket)
		}
		code, ts, err := m.handleGetLifecycle(bucket)
		return true, code, ts, err
	}
	if handled, code, ts, err := m.handleSnapshotsRoute(http.MethodGet, q, bucket); handled {
		return true, code, ts, err
	}
	if handled, code, ts, err := m.handleGetNotificationRoute(q, bucket); handled {
		return true, code, ts, err
	}
	// R10 Phase 4 (#938): bucket object-lock configuration.
	if _, hasObjectLock := q["object-lock"]; hasObjectLock {
		if m.lock == nil {
			return true, 0, 0, m.rejectObjectLockUnsupported(bucket)
		}
		code, ts, err := m.handleGetBucketObjectLock(bucket)
		return true, code, ts, err
	}
	return false, 0, 0, nil
}

// handleGetNotificationRoute dispatches GET /{bucket}?notification.
func (m *S3Communicator) handleGetNotificationRoute(q url.Values, bucket string) (bool, int, int64, error) {
	if _, hasNotification := q["notification"]; !hasNotification {
		return false, 0, 0, nil
	}
	if m.notification == nil {
		return true, 0, 0, m.rejectNotificationUnsupported(bucket)
	}
	code, ts, err := m.handleGetNotification(bucket)
	return true, code, ts, err
}

func (m *S3Communicator) handleS3ListObjects(req *http.Request, q url.Values, bucket string) (int, int64, error) {
	if err := m.requireValidBucket(bucket); err != nil {
		return 0, 0, err
	}
	files, err := m.listFiles(5 * time.Second)
	if err != nil {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusInternalServerError, "InternalError", "Failed to list files.", "")
		return 0, 0, fmt.Errorf("failed to list files: %w", err)
	}
	opts := parseListV2Options(q)
	listStart := m.startLatencyTimer()
	xmlBytes, _, formatErr := FormatListObjectsV2XML(bucket, opts.prefix, opts.delimiter, opts.maxKeys, opts.startAfter, opts.fetchOwner, files)
	if formatErr != nil {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusBadRequest, "InvalidArgument", "Invalid list request parameters.", "")
		return 0, 0, formatErr
	}
	m.setWriteDeadline5()
	if _, werr := writeXMLResponse(m.conn, xmlBytes); werr != nil {
		return 0, 0, werr
	}
	m.recordLatency(listStart, "list")
	m.writeAuditLog("ListObjects", bucket, "success")
	return 0, 0, ErrRequestHandled
}

type listV2Options struct {
	prefix     string
	delimiter  string
	startAfter string
	fetchOwner bool
	maxKeys    int
}

func parseListV2Options(q url.Values) listV2Options {
	opts := listV2Options{
		prefix:     q.Get("prefix"),
		delimiter:  q.Get("delimiter"),
		startAfter: q.Get("continuation-token"),
		fetchOwner: strings.EqualFold(q.Get("fetch-owner"), "true"),
		maxKeys:    1000,
	}
	if opts.startAfter == "" {
		opts.startAfter = q.Get("start-after")
	}
	if maxKeysStr := q.Get("max-keys"); maxKeysStr != "" {
		if mk, err := strconv.Atoi(maxKeysStr); err == nil && mk > 0 {
			// 🛡️ Sentinel: Clamp max-keys to 1000 to prevent DoS via memory exhaustion in XML generation
			opts.maxKeys = min(mk, 1000)
		}
	}
	return opts
}

func (m *S3Communicator) handleGetMultipartRoutes(q url.Values, bucket, key string) (bool, int, int64, error) {
	// GET /{bucket}/{key}?uploadId=X -> ListParts (issue #764).
	if _, hasUploadID := q["uploadId"]; hasUploadID && key != "" {
		if err := m.requireValidBucket(bucket); err != nil {
			return true, 0, 0, err
		}
		code, ts, err := m.handleListParts(bucket, key, q.Get("uploadId"))
		return true, code, ts, err
	}
	// GET /?uploads -> ListMultipartUploads (issue #764).
	if key == "" && q.Get(s3QueryListType) == "" {
		if _, hasUploads := q["uploads"]; hasUploads {
			if err := m.requireValidBucket(bucket); err != nil {
				return true, 0, 0, err
			}
			code, ts, err := m.handleListMultipartUploads(bucket)
			return true, code, ts, err
		}
	}
	return false, 0, 0, nil
}

func (m *S3Communicator) handleSetGetObjectRoute(req *http.Request, q url.Values, bucket, key string) (int, int64, error) {
	// R10 Phase 5 (#938): GET /{bucket}/{key}?retention|?legal-hold.
	if handled, code, ts, herr := m.objectLockSubresourceRoute(req, q, bucket, key); handled {
		return code, ts, herr
	}
	// Issue #1375: GET /{bucket}/{key}?tagging.
	if q.Has("tagging") && key != "" {
		return m.handleGetObjectTagging(bucket, key)
	}
	// Issue #1577: GET /{bucket}/{key}?pin.
	if q.Has("pin") && key != "" {
		return m.handleGetPin(bucket, key)
	}
	// R10 Phase 1 (#938): GET a specific object version.
	if versionID := q.Get("versionId"); versionID != "" {
		if m.versioning == nil {
			return 0, 0, m.rejectVersioningUnsupported(key)
		}
		return m.handleGetObjectVersion(bucket, key, versionID, false)
	}
	return m.handleS3GetObject(req, bucket, key)
}

func (m *S3Communicator) startLatencyTimer() time.Time {
	if lr, ok := m.metricsHook.(LatencyRecorder); ok && lr.LatencyEnabled() {
		return time.Now()
	}
	return time.Time{}
}

func (m *S3Communicator) recordLatency(start time.Time, op string) {
	if start.IsZero() {
		return
	}
	if lr, ok := m.metricsHook.(LatencyRecorder); ok {
		lr.RecordRequestLatency(op, time.Since(start))
	}
}

func (m *S3Communicator) handleS3GetObject(req *http.Request, bucket, key string) (int, int64, error) {
	downloadStart := m.startLatencyTimer()
	rc, meta, err := m.store.Get(key)
	if err != nil {
		m.setWriteDeadline5()
		if err == syscall.ENOENT || os.IsNotExist(err) {
			_, _ = writeS3Error(m.conn, http.StatusNotFound, "NoSuchKey", "The specified key does not exist.", key)
			return 0, 0, ErrRequestHandled
		}
		_, _ = writeS3Error(m.conn, http.StatusInternalServerError, "InternalError", s3MsgInternalError, key)
		return 0, 0, fmt.Errorf("failed to get file %q: %w", key, err)
	}
	origRC := rc
	defer func() { _ = origRC.Close() }()

	// ETag/Last-Modified are derived from the same metadata HEAD uses, so
	// conditional and range semantics stay consistent per object (issue #771).
	etag := meta.Hash
	// Preserved S3 object metadata (Content-Type, x-amz-meta-*, cache headers)
	// stored at rest on PUT and echoed here (issue #772).
	s3Headers := m.storedS3Meta(key)
	contentType := s3Headers[s3HeaderContentType]
	rc, forceChecksumHeader, cleanup, handled, herr := m.checksumGetResponse(req, key, s3Headers, rc)
	if handled {
		return 0, 0, herr
	}
	if cleanup != nil {
		defer cleanup()
	}
	rangeHeader := req.Header.Get("Range")
	// If-Match: any listed entity-tag must match, otherwise 412.
	if im := req.Header.Get("If-Match"); im != "" && !etagMatches(im, etag) {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusPreconditionFailed, "PreconditionFailed", "At least one of the pre-conditions you specified did not hold.", key)
		return 0, 0, ErrRequestHandled
	}
	if m.shouldWrite304(req, etag, meta.ModTime) {
		m.write304Response(etag, meta.ModTime, s3Headers, contentType)
		return 0, 0, ErrRequestHandled
	}
	// If-Range: only meaningful alongside a Range header. A non-matching
	// entity-tag or a stale date falls back to the full 200 response.
	if ir := req.Header.Get("If-Range"); ir != "" && rangeHeader != "" && !ifRangeMatches(ir, etag, meta.ModTime) {
		rangeHeader = ""
	}
	span, handled, herr := m.resolveGetRange(rangeHeader, meta, key)
	if handled {
		return 0, 0, herr
	}
	if err := m.serveGetBody(rc, getResponseContext{req: req, span: span, meta: meta, etag: etag, s3Headers: s3Headers, contentType: contentType, forceChecksumHeader: forceChecksumHeader}); err != nil {
		return 0, 0, err
	}
	m.recordDownloadSuccess(downloadStart, span.bodyLen)
	m.writeAuditLog("GetObject", bucket+"/"+key, "success")
	return 0, 0, ErrRequestHandled
}

type getRangeSpan struct {
	start      int64
	end        int64
	bodyLen    int64
	serveRange bool
}

func (m *S3Communicator) resolveGetRange(rangeHeader string, meta common.FileMetadata, key string) (getRangeSpan, bool, error) {
	if rangeHeader == "" {
		return getRangeSpan{bodyLen: meta.Size}, false, nil
	}
	start, end, serveRange, unsatisfiable := parseS3Range(rangeHeader, meta.Size)
	if unsatisfiable {
		m.setWriteDeadline5()
		_, _ = writeRangeNotSatisfiable(m.conn, meta.Size, key)
		return getRangeSpan{}, true, ErrRequestHandled
	}
	span := getRangeSpan{start: start, end: end, serveRange: serveRange, bodyLen: meta.Size}
	if serveRange {
		span.bodyLen = end - start + 1
	}
	return span, false, nil
}

type getResponseContext struct {
	req                 *http.Request
	span                getRangeSpan
	meta                common.FileMetadata
	etag                string
	s3Headers           map[string]string
	contentType         string
	forceChecksumHeader string
}

func (m *S3Communicator) serveGetBody(rc io.Reader, ctx getResponseContext) error {
	_ = m.conn.SetWriteDeadline(time.Now().Add(copyTimeoutForSize(ctx.span.bodyLen)))
	if err := m.writeGetHeaders(ctx); err != nil {
		return err
	}
	return streamGetBody(m.conn, rc, ctx.span.serveRange, ctx.span.start, ctx.span.bodyLen)
}

// checksumGetResponse handles GET with x-amz-checksum-mode: ENABLED, buffering
// an older/unchecksummed object into a temp file to compute a checksum.
func (m *S3Communicator) checksumGetResponse(req *http.Request, key string, s3Headers map[string]string, rc io.ReadCloser) (io.ReadCloser, string, func(), bool, error) {
	if !strings.EqualFold(req.Header.Get("X-Amz-Checksum-Mode"), "ENABLED") {
		return rc, "", nil, false, nil
	}
	alg := normalizeChecksumAlgorithm(s3Headers[s3HeaderChecksumAlgo])
	if alg == "" {
		alg = checksumAlgoCRC32
	}
	hdr := checksumHeaderFor(alg)
	stored := s3Headers[hdr]
	if stored != "" && !isCompositeChecksum(stored) {
		return rc, "", nil, false, nil
	}
	tmp, terr := os.CreateTemp("", "momo-s3-checksum-*")
	if terr != nil {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusInternalServerError, "InternalError", "Failed to buffer object for checksum.", key)
		return rc, "", nil, true, ErrRequestHandled
	}
	cleanup := func() { _ = os.Remove(tmp.Name()) }
	algoHasher := newChecksumHasher(alg)
	if _, cerr := io.Copy(io.MultiWriter(tmp, algoHasher), rc); cerr != nil {
		_ = tmp.Close()
		cleanup()
		return rc, "", nil, true, fmt.Errorf("failed to hash object for checksum: %w", cerr)
	}
	if _, serr := tmp.Seek(0, io.SeekStart); serr != nil {
		_ = tmp.Close()
		cleanup()
		return rc, "", nil, true, fmt.Errorf("failed to rewind checksum buffer: %w", serr)
	}
	forceHeader := hdr + ": " + base64.StdEncoding.EncodeToString(algoHasher.Sum(nil))
	_ = rc.Close()
	return tmp, forceHeader, cleanup, false, nil
}

func (m *S3Communicator) shouldWrite304(req *http.Request, etag string, modTime int64) bool {
	// If-None-Match (with If-Modified-Since as its fallback): 304 when the
	// object has not changed since the client's cached representation.
	if inm := req.Header.Get("If-None-Match"); inm != "" {
		return etagMatches(inm, etag)
	}
	if ims := req.Header.Get("If-Modified-Since"); ims != "" {
		if t, perr := http.ParseTime(ims); perr == nil && !time.Unix(0, modTime).After(t.Truncate(time.Second)) {
			return true
		}
	}
	return false
}

func (m *S3Communicator) write304Response(etag string, modTime int64, s3Headers map[string]string, contentType string) {
	m.setWriteDeadline5()
	var buf [16384]byte
	b := buf[:0]
	b = append(b, "HTTP/1.1 304 Not Modified\r\nETag: \""...)
	b = append(b, etag...)
	b = append(b, "\"\r\nLast-Modified: "...)
	b = time.Unix(0, modTime).UTC().AppendFormat(b, http.TimeFormat)
	b = append(b, "\r\nContent-Length: 0\r\n"...)
	b = appendS3MetaHeaders(b, s3Headers, contentType, false)
	b = append(b, s3ConnectionClose...)
	// 🛡️ Zero-Crash: Defensive bounds check to verify the formatted content fits safely within the stack buffer
	if len(b) > 16384 {
		log.Printf("WARNING: 304 response buffer overflow: %v", syscall.ENOBUFS)
		return
	}
	if _, err := m.conn.Write(b); err != nil {
		log.Printf("WARNING: failed to write 304 response: %v", err)
	}
}

func copyTimeoutForSize(bodyLen int64) time.Duration {
	// 🛡️ Sentinel: Set a progressive write deadline proportional to the file size
	// to prevent long-running connection stalls while supporting large objects.
	copyTimeout := 5 * time.Second
	mb := bodyLen / (1024 * 1024)
	if mb > 0 {
		maxMB := int64(math.MaxInt64 / int64(time.Second))
		if mb > maxMB {
			mb = maxMB
		}
		copyTimeout += time.Duration(mb) * time.Second
	}
	return copyTimeout
}

func (m *S3Communicator) writeGetHeaders(ctx getResponseContext) error {
	// ⚡ Bolt: Eliminate http.Response allocation and bytes.Buffer using stack buffer direct write
	var buf [16384]byte
	b := buf[:0]
	if ctx.span.serveRange {
		b = append(b, "HTTP/1.1 206 Partial Content\r\nContent-Range: bytes "...)
		b = strconv.AppendInt(b, ctx.span.start, 10)
		b = append(b, "-"...)
		b = strconv.AppendInt(b, ctx.span.end, 10)
		b = append(b, "/"...)
		b = strconv.AppendInt(b, ctx.meta.Size, 10)
		b = append(b, "\r\nContent-Length: "...)
	} else {
		b = append(b, "HTTP/1.1 200 OK\r\nContent-Length: "...)
	}
	b = strconv.AppendInt(b, ctx.span.bodyLen, 10)
	b = append(b, "\r\nETag: \""...)
	b = append(b, ctx.etag...)
	b = append(b, "\"\r\nLast-Modified: "...)
	b = time.Unix(0, ctx.meta.ModTime).UTC().AppendFormat(b, http.TimeFormat)
	b = append(b, "\r\n"...)
	// A partial response carries only part of the object, so a whole-object
	// checksum cannot describe it. Clients validate per range and abort with
	// a checksum mismatch, so checksums are omitted on 206 (issue #1354).
	wantChecksums := checksumModeEnabled(ctx.req) && !ctx.span.serveRange
	b = appendS3MetaHeaders(b, ctx.s3Headers, ctx.contentType, wantChecksums)
	if ctx.forceChecksumHeader != "" && !ctx.span.serveRange {
		b = append(b, ctx.forceChecksumHeader...)
		b = append(b, "\r\n"...)
	}
	b = append(b, s3ConnectionClose...)
	// 🛡️ Zero-Crash: Defensive bounds check to verify the formatted content fits safely within the stack buffer
	if len(b) > 16384 {
		return fmt.Errorf("GET response buffer overflow: %w", syscall.ENOBUFS)
	}
	if _, err := m.conn.Write(b); err != nil {
		return fmt.Errorf("failed to write GET headers: %v: %w", err, syscall.EPIPE)
	}
	return nil
}

func streamGetBody(conn net.Conn, rc io.Reader, serveRange bool, start, bodyLen int64) error {
	if serveRange {
		// Skip to the range start without buffering the object in memory,
		// then stream exactly the requested span (bounded-memory design).
		if _, err := io.CopyN(io.Discard, rc, start); err != nil {
			return fmt.Errorf("failed to skip to range start: %v: %w", err, syscall.EPIPE)
		}
		if _, err := io.CopyN(conn, rc, bodyLen); err != nil {
			return fmt.Errorf("failed to stream range body: %v: %w", err, syscall.EPIPE)
		}
		return nil
	}
	if _, err := io.Copy(conn, rc); err != nil {
		return fmt.Errorf("failed to stream GET body: %v: %w", err, syscall.EPIPE)
	}
	return nil
}

func (m *S3Communicator) recordDownloadSuccess(downloadStart time.Time, bodyLen int64) {
	if m.metricsHook == nil {
		return
	}
	m.metricsHook.IncDownloads()
	m.metricsHook.AddBytesDownloaded(uint64(bodyLen))
	if !downloadStart.IsZero() {
		m.metricsHook.(LatencyRecorder).RecordRequestLatency("download", time.Since(downloadStart))
	}
}

func (m *S3Communicator) handleS3Head(req *http.Request, bucket, key string) (requestedMode int, timestamp int64, err error) {
	// 🛡️ Rule 37: Zero-Crash recovery for the HEAD interception block.
	defer common.RecoverErr("S3 HEAD interceptor", &err)

	if m.store == nil {
		return 0, 0, m.writeStoreNotReady()
	}
	if key == "" {
		return m.handleHeadBucketOrRoot(bucket)
	}
	if err := m.requireValidBucket(bucket); err != nil {
		return 0, 0, err
	}
	// R10 Phase 1 (#938): HEAD a specific object version.
	if versionID := req.URL.Query().Get("versionId"); versionID != "" {
		if m.versioning == nil {
			return 0, 0, m.rejectVersioningUnsupported(key)
		}
		return m.handleGetObjectVersion(bucket, key, versionID, true)
	}
	return m.handleS3HeadObject(req, bucket, key)
}

func (m *S3Communicator) handleHeadBucketOrRoot(bucket string) (int, int64, error) {
	// HEAD / -> endpoint/liveness check; HEAD /bucket -> HeadBucket.
	// momo uses a bucket-less model (no bucket registry yet, issue #767),
	// so a configured store implies the bucket exists.
	if bucket != "" {
		if err := m.requireValidBucket(bucket); err != nil {
			return 0, 0, err
		}
	}
	m.setWriteDeadline5()
	_, _ = m.conn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"))
	return 0, 0, ErrRequestHandled
}

func (m *S3Communicator) handleS3HeadObject(req *http.Request, bucket, key string) (int, int64, error) {
	// HeadObject: reuse store.Get metadata so HEAD and GET agree on ETag/Last-Modified.
	rc, meta, err := m.store.Get(key)
	if err != nil {
		m.setWriteDeadline5()
		if err == syscall.ENOENT || os.IsNotExist(err) {
			_, _ = writeS3Error(m.conn, http.StatusNotFound, "NoSuchKey", "The specified key does not exist.", key)
			return 0, 0, ErrRequestHandled
		}
		_, _ = writeS3Error(m.conn, http.StatusInternalServerError, "InternalError", s3MsgInternalError, key)
		return 0, 0, fmt.Errorf("failed to head file %q: %w", key, err)
	}
	_ = rc.Close()

	// ⚡ Bolt: stack-buffer direct write for the header-only response (no body).
	// Preserved S3 object metadata echoed here (issue #772): HEAD mut always
	// agree with GET on Content-Type and x-amz-meta-*.
	s3Headers := m.storedS3Meta(key)
	contentType := s3Headers[s3HeaderContentType]
	var buf [16384]byte
	b := buf[:0]
	b = append(b, s3PutOKETagPrefix...)
	b = append(b, meta.Hash...)
	b = append(b, "\"\r\nContent-Length: "...)
	b = strconv.AppendInt(b, meta.Size, 10)
	b = append(b, "\r\nLast-Modified: "...)
	b = time.Unix(0, meta.ModTime).UTC().AppendFormat(b, http.TimeFormat)
	b = append(b, "\r\n"...)
	b = appendS3MetaHeaders(b, s3Headers, contentType, checksumModeEnabled(req))
	b = append(b, s3ConnectionClose...)

	// 🛡️ Zero-Crash: Defensive bounds check to verify the formatted content fits safely within the stack buffer
	if len(b) > 16384 {
		return 0, 0, fmt.Errorf("HEAD response buffer overflow: %w", syscall.ENOBUFS)
	}
	if _, err := m.conn.Write(b); err != nil {
		return 0, 0, fmt.Errorf("failed to write HEAD response: %v: %w", err, syscall.EPIPE)
	}
	m.writeAuditLog("HeadObject", bucket+"/"+key, "success")
	return 0, 0, ErrRequestHandled
}

func (m *S3Communicator) handleS3Delete(req *http.Request, bucket, key string) (int, int64, error) {
	q := req.URL.Query()
	// DELETE /{bucket}/{key}?uploadId=X -> AbortMultipartUpload.
	if uploadID := q.Get("uploadId"); uploadID != "" && key != "" {
		return m.handleAbortMultipartUpload(uploadID)
	}
	// Issue #1375: DELETE /{bucket}/{key}?tagging.
	if key != "" && q.Has("tagging") {
		return m.handleDeleteObjectTagging(bucket, key)
	}
	// Issue #1577: DELETE /{bucket}/{key}?pin.
	if key != "" && q.Has("pin") {
		return m.handleDeletePin(bucket, key)
	}
	if m.store == nil {
		return 0, 0, m.writeStoreNotReady()
	}
	if key == "" {
		return m.handleDeleteBucket(req, bucket)
	}
	if err := m.requireValidBucket(bucket); err != nil {
		return 0, 0, err
	}
	if handled, code, ts, err := m.handleDeleteVersioning(req, bucket, key); handled {
		return code, ts, err
	}
	return m.deleteObjectKey(bucket, key)
}

func (m *S3Communicator) handleDeleteBucket(req *http.Request, bucket string) (int, int64, error) {
	if m.configuredBucket == "" {
		// Legacy flat mode: no bucket semantics, preserve existing behavior.
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusBadRequest, "InvalidArgument", "Missing key in DELETE request.", "")
		return 0, 0, fmt.Errorf("missing key in DELETE request")
	}
	// Bucket mode: DeleteBucket (204, or 409 BucketNotEmpty if the
	// store still holds objects). Honest single-bucket semantics.
	if err := m.requireValidBucket(bucket); err != nil {
		return 0, 0, err
	}
	q := req.URL.Query()
	// R10 Phase 2 (#938): DELETE /{bucket}?lifecycle.
	if _, hasLifecycle := q["lifecycle"]; hasLifecycle {
		if m.lifecycle == nil {
			return 0, 0, m.rejectLifecycleUnsupported(bucket)
		}
		return m.handleDeleteLifecycle(bucket)
	}
	// R10 Phase 3 (#938): DELETE /{bucket}?notification.
	if _, hasNotification := q["notification"]; hasNotification {
		if m.notification == nil {
			return 0, 0, m.rejectNotificationUnsupported(bucket)
		}
		return m.handleDeleteNotification(bucket)
	}
	// #1578: DELETE /{bucket}?snapshot&snapshot-id=... — delete a snapshot.
	if _, hasSnapshot := q["snapshot"]; hasSnapshot {
		if m.snapshots == nil {
			return 0, 0, m.rejectSnapshotsUnsupported(bucket)
		}
		return m.handleDeleteSnapshot(bucket, q.Get("snapshot-id"))
	}
	files, err := m.listFiles(5 * time.Second)
	if err != nil {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusInternalServerError, "InternalError", "Failed to list files.", "")
		return 0, 0, fmt.Errorf("failed to list files for DeleteBucket: %w", err)
	}
	if len(files) > 0 {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusConflict, "BucketNotEmpty", "The bucket you tried to delete is not empty.", bucket)
		return 0, 0, fmt.Errorf("bucket %q is not empty: %w", bucket, syscall.ENOTEMPTY)
	}
	m.setWriteDeadline5()
	_, _ = m.conn.Write([]byte("HTTP/1.1 204 No Content\r\nConnection: close\r\n\r\n"))
	return 0, 0, ErrRequestHandled
}

func (m *S3Communicator) handleDeleteVersioning(req *http.Request, bucket, key string) (bool, int, int64, error) {
	if m.versioning != nil {
		if versioned, verr := m.versioning.IsVersioned(bucket); verr == nil && versioned {
			code, ts, err := m.handleVersionedDelete(bucket, key, req.URL.Query().Get("versionId"), time.Now().UTC().Unix(), isGovernanceBypass(req))
			return true, code, ts, err
		}
		return false, 0, 0, nil
	}
	if req.URL.Query().Get("versionId") != "" {
		// A store without versioning support cannot honor version-targeted
		// deletes; falling through would delete the whole object.
		return true, 0, 0, m.rejectVersioningUnsupported(key)
	}
	return false, 0, 0, nil
}

func (m *S3Communicator) deleteObjectKey(bucket, key string) (int, int64, error) {
	release, err := m.acquireDeleteLease(key)
	if err != nil {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusServiceUnavailable, "ServiceUnavailable", "The request could not be completed because the resource is locked by another request.", key)
		return 0, 0, fmt.Errorf("failed to acquire lease for delete %q: %w", key, err)
	}
	if release != nil {
		defer release()
	}
	deleteStart := m.startLatencyTimer()
	freedSize, freedQuota := m.readDeleteQuotaSize(key)
	if delErr := m.store.Delete(key); delErr != nil {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusInternalServerError, "InternalError", s3MsgInternalError, key)
		return 0, 0, fmt.Errorf("failed to delete file %q: %w", key, delErr)
	}
	if freedQuota {
		m.releaseTenantQuota(key, freedSize)
	}
	m.propagateDelete(key)
	m.recordDeleteMetrics(deleteStart)
	m.setWriteDeadline5()
	_, _ = m.conn.Write([]byte("HTTP/1.1 204 No Content\r\nConnection: close\r\n\r\n"))
	m.writeAuditLog("DeleteObject", bucket+"/"+key, "success")
	// R10 Phase 3 (#938): fire ObjectRemoved notifications for the deleted key.
	m.dispatchNotification(bucket, key, "", storage.EventObjectRemovedDelete)
	return 0, 0, ErrRequestHandled
}

func (m *S3Communicator) readDeleteQuotaSize(key string) (int64, bool) {
	// R8 quotas (#1315): read the size first so a successful delete can
	// charge the bytes and the object back to the tenant.
	if _, ok := m.store.(tenantQuotaAdjuster); ok && m.tenantID != "" {
		if meta, mErr := m.store.GetMeta(key); mErr == nil {
			return meta.Size, true
		}
	}
	return 0, false
}

func (m *S3Communicator) releaseTenantQuota(key string, freedSize int64) {
	qm, ok := m.store.(tenantQuotaAdjuster)
	if !ok {
		return
	}
	if qErr := qm.AdjustTenantQuota(m.tenantID, -freedSize, -1); qErr != nil {
		log.Printf("AUDIT: failed to release tenant quota for %s: %v", common.SanitizeLog(key), common.SanitizeLog(qErr.Error()))
	}
}

func (m *S3Communicator) propagateDelete(key string) {
	// Propagate delete to all peers via scatter-gather (best-effort).
	if m.deletePropagator == nil {
		return
	}
	if pErr := m.deletePropagator.PropagateDelete(key, 5*time.Second); pErr != nil {
		log.Printf("P2P delete propagation for %s partially failed: %v", common.SanitizeLog(key), common.SanitizeLog(pErr.Error()))
	}
}

func (m *S3Communicator) recordDeleteMetrics(deleteStart time.Time) {
	if m.metricsHook == nil {
		return
	}
	m.metricsHook.IncDeletes()
	if !deleteStart.IsZero() {
		m.metricsHook.(LatencyRecorder).RecordRequestLatency("delete", time.Since(deleteStart))
	}
}

func (m *S3Communicator) completeS3PutHandshake(req *http.Request, bucket, key string) (requestedMode int, timestamp int64, err error) {
	requestedMode, timestamp, err = m.parseS3HandshakeHeaders(req)
	if err != nil {
		return 0, 0, err
	}
	if handled, code, ts, herr := m.handleS3PutEarlyRoutes(req, bucket, key); handled {
		return code, ts, herr
	}
	if handled, code, ts, herr := m.handleS3PutBucketRoutes(req, bucket, key); handled {
		return code, ts, herr
	}
	if handled, code, ts, herr := m.handleS3PutCreateBucket(req, bucket, key); handled {
		return code, ts, herr
	}
	if err := m.prepareS3PutMetadata(req, bucket, key); err != nil {
		return 0, 0, err
	}
	return requestedMode, timestamp, nil
}

func (m *S3Communicator) parseS3HandshakeHeaders(req *http.Request) (int, int64, error) {
	timestamp, err := parseS3TimestampHeader(req)
	if err != nil {
		return 0, 0, err
	}
	requestedModeStr := req.Header.Get("X-Momo-Requested-Mode")
	if requestedModeStr == "" {
		// External S3 client (e.g., aws-cli) — no X-Momo-Requested-Mode header.
		// Force DummyEpoch so the server treats this as a direct client connection
		// and uses its configured replication mode, then downgrades if needed.
		m.isExternalClient = true
		return 0, common.DummyEpoch, nil
	}
	mode, err := strconv.Atoi(requestedModeStr)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid requested mode: %s: %w", requestedModeStr, syscall.EBADMSG)
	}
	return mode, timestamp, nil
}

func parseS3TimestampHeader(req *http.Request) (int64, error) {
	timestampStr := req.Header.Get("X-Momo-Timestamp")
	if timestampStr == "" {
		timestampStr = req.Header.Get("X-Amz-Date")
	}
	if timestampStr == "" {
		return 0, nil
	}
	// Handle Momo timestamp (int64) or Amz-Date (ISO8601)
	if t, err := strconv.ParseInt(timestampStr, 10, 64); err == nil {
		return t, nil
	}
	parsedTime, err := time.Parse("20060102T150405Z", timestampStr)
	if err != nil {
		return 0, fmt.Errorf("invalid timestamp header: %s: %w", timestampStr, syscall.EBADMSG)
	}
	return parsedTime.UnixNano(), nil
}

func (m *S3Communicator) handleS3PutEarlyRoutes(req *http.Request, bucket, key string) (bool, int, int64, error) {
	if err := m.validateSSEHeaders(req); err != nil {
		return true, 0, 0, err
	}
	if err := m.validateTaggingHeader(req); err != nil {
		return true, 0, 0, err
	}
	q := req.URL.Query()
	if handled, code, ts, err := m.handlePutUploadPartCopy(req, q, bucket, key); handled {
		return true, code, ts, err
	}
	if handled, code, ts, err := m.handlePutUploadPart(req, q, bucket, key); handled {
		return true, code, ts, err
	}
	if handled, code, ts, err := m.handlePutCopyObject(req, bucket, key); handled {
		return true, code, ts, err
	}
	return false, 0, 0, nil
}

func (m *S3Communicator) handlePutUploadPartCopy(req *http.Request, q url.Values, bucket, key string) (bool, int, int64, error) {
	copySource := req.Header.Get("X-Amz-Copy-Source")
	if copySource == "" {
		return false, 0, 0, nil
	}
	_, hasUploadID := q["uploadId"]
	_, hasPartNum := q["partNumber"]
	if !hasUploadID || !hasPartNum || key == "" {
		return false, 0, 0, nil
	}
	code, ts, err := m.handleUploadPartCopy(req, bucket, key, copySource)
	return true, code, ts, err
}

func (m *S3Communicator) handlePutUploadPart(req *http.Request, q url.Values, bucket, key string) (bool, int, int64, error) {
	// UploadPart: PUT /{bucket}/{key}?uploadId=X&partNumber=N (issue #764).
	// Intercepted before CopyObject/CreateBucket because the query params
	// are distinct from those operations.
	if _, hasUploadID := q["uploadId"]; !hasUploadID || key == "" {
		return false, 0, 0, nil
	}
	if _, hasPartNum := q["partNumber"]; !hasPartNum {
		return false, 0, 0, nil
	}
	if err := m.requireValidBucket(bucket); err != nil {
		return true, 0, 0, err
	}
	code, ts, err := m.handleUploadPart(req, bucket, key)
	return true, code, ts, err
}

func (m *S3Communicator) handlePutCopyObject(req *http.Request, bucket, key string) (bool, int, int64, error) {
	copySource := req.Header.Get("X-Amz-Copy-Source")
	if copySource == "" {
		return false, 0, 0, nil
	}
	if m.store == nil {
		return true, 0, 0, m.writeStoreNotReady()
	}
	code, ts, err := m.handleCopyObject(bucket, key, copySource)
	return true, code, ts, err
}

func (m *S3Communicator) handleS3PutBucketRoutes(req *http.Request, bucket, key string) (bool, int, int64, error) {
	q := req.URL.Query()
	if handled, code, ts, err := m.handlePutBucketConfigRoutes(req, q, bucket, key); handled {
		return true, code, ts, err
	}
	return m.handlePutObjectSubresourceRoutes(req, q, bucket, key)
}

func (m *S3Communicator) handlePutBucketConfigRoutes(req *http.Request, q url.Values, bucket, key string) (bool, int, int64, error) {
	if key != "" {
		return false, 0, 0, nil
	}
	// R10 Phase 1 (#938): PUT /{bucket}?versioning — set bucket versioning.
	if _, hasVersioning := q["versioning"]; hasVersioning {
		if m.versioning == nil {
			return true, 0, 0, m.rejectVersioningUnsupported(bucket)
		}
		code, ts, err := m.handlePutVersioning(req, bucket)
		return true, code, ts, err
	}
	// R10 Phase 2 (#938): PUT /{bucket}?lifecycle — set bucket lifecycle.
	if _, hasLifecycle := q["lifecycle"]; hasLifecycle {
		if m.lifecycle == nil {
			return true, 0, 0, m.rejectLifecycleUnsupported(bucket)
		}
		code, ts, err := m.handlePutLifecycle(req, bucket)
		return true, code, ts, err
	}
	if handled, code, ts, err := m.handleSnapshotsRoute(http.MethodPut, q, bucket); handled {
		return true, code, ts, err
	}
	// R10 Phase 3 (#938): PUT /{bucket}?notification — set bucket notification.
	if _, hasNotification := q["notification"]; hasNotification {
		if m.notification == nil {
			return true, 0, 0, m.rejectNotificationUnsupported(bucket)
		}
		code, ts, err := m.handlePutNotification(req, bucket)
		return true, code, ts, err
	}
	// R10 Phase 4 (#938): PUT /{bucket}?object-lock. Momo enables lock
	// only at bucket creation, so later PUTs are refused (409) in the
	// handler; the store is still required to be lock-capable.
	if _, hasObjectLock := q["object-lock"]; hasObjectLock {
		if m.lock == nil {
			return true, 0, 0, m.rejectObjectLockUnsupported(bucket)
		}
		code, ts, err := m.handlePutBucketObjectLock(req, bucket)
		return true, code, ts, err
	}
	return false, 0, 0, nil
}

func (m *S3Communicator) handlePutObjectSubresourceRoutes(req *http.Request, q url.Values, bucket, key string) (bool, int, int64, error) {
	if key == "" {
		return false, 0, 0, nil
	}
	// R10 Phase 5 (#938): PUT /{bucket}/{key}?retention|?legal-hold — set
	// object retention or legal hold on a version (default: the current one).
	if handled, code, ts, herr := m.objectLockSubresourceRoute(req, q, bucket, key); handled {
		return true, code, ts, herr
	}
	// Issue #1375: PUT /{bucket}/{key}?tagging.
	if q.Has("tagging") {
		code, ts, err := m.handlePutObjectTagging(req, bucket, key)
		return true, code, ts, err
	}
	// Issue #1577: PUT /{bucket}/{key}?pin.
	if q.Has("pin") {
		code, ts, err := m.handlePutPin(req, bucket, key)
		return true, code, ts, err
	}
	return false, 0, 0, nil
}

func (m *S3Communicator) handleS3PutCreateBucket(req *http.Request, bucket, key string) (bool, int, int64, error) {
	// CreateBucket: PUT to a bucket root (key empty) in bucket mode. Legacy
	// flat mode (no configured bucket) treats every path as an object name.
	if m.configuredBucket == "" || key != "" {
		return false, 0, 0, nil
	}
	if err := m.requireValidBucket(bucket); err != nil {
		return true, 0, 0, err
	}
	// R10 Phase 4 (#938): object lock is enabled only at bucket creation
	// (CreateBucket + x-amz-bucket-object-lock-enabled).
	if strings.EqualFold(req.Header.Get("X-Amz-Bucket-Object-Lock-Enabled"), "true") {
		if handled, herr := m.enableCreateBucketObjectLock(bucket); handled {
			return true, 0, 0, herr
		}
	}
	if err := m.writeCreateBucketResponse(); err != nil {
		return true, 0, 0, err
	}
	return true, 0, 0, ErrRequestHandled
}

func (m *S3Communicator) enableCreateBucketObjectLock(bucket string) (bool, error) {
	if m.lock == nil {
		return true, m.rejectObjectLockUnsupported(bucket)
	}
	if lerr := m.lock.SetBucketObjectLock(bucket); lerr != nil {
		m.setWriteDeadline5()
		if lerr == syscall.EPERM {
			_, _ = writeS3Error(m.conn, http.StatusConflict, "InvalidBucketState", "Object Lock cannot be enabled on a bucket with suspended versioning.", bucket)
			return true, ErrRequestHandled
		}
		_, _ = writeS3Error(m.conn, http.StatusInternalServerError, "InternalError", "Failed to enable object lock.", bucket)
		return true, fmt.Errorf("enable bucket object lock: %w", lerr)
	}
	m.writeAuditLog("PutObjectLock", bucket, "success")
	return false, nil
}

func (m *S3Communicator) writeCreateBucketResponse() error {
	// CreateBucket succeeds (idempotent): 200 + LocationConstraint.
	m.setWriteDeadline5()
	var buf [256]byte
	b := buf[:0]
	xmlBytes := FormatGetBucketLocationXML("")
	b = append(b, "HTTP/1.1 200 OK\r\nLocation: /"...)
	b = append(b, m.configuredBucket...)
	b = append(b, "\r\nContent-Type: application/xml\r\nContent-Length: "...)
	b = strconv.AppendInt(b, int64(len(xmlBytes)), 10)
	b = append(b, s3CRLFConnectionClose...)
	if _, err := m.conn.Write(b); err != nil {
		return fmt.Errorf("failed to write CreateBucket headers: %v: %w", err, syscall.EPIPE)
	}
	if _, err := m.conn.Write(xmlBytes); err != nil {
		return fmt.Errorf("failed to write CreateBucket body: %v: %w", err, syscall.EPIPE)
	}
	return nil
}

func (m *S3Communicator) prepareS3PutMetadata(req *http.Request, bucket, key string) error {
	cleanPath, err := m.validatePutObjectPath(req, bucket, key)
	if err != nil {
		return err
	}
	m.setPutMetadataFields(req, key, cleanPath)
	if err := m.validatePutChecksumAndHash(req, &m.meta); err != nil {
		return err
	}
	if err := m.decodePutPayloadIfNeeded(req); err != nil {
		return err
	}
	m.metaParsed = true
	return nil
}

func (m *S3Communicator) validatePutObjectPath(req *http.Request, bucket, key string) (string, error) {
	// Object upload: enforce the single-bucket policy when configured.
	if err := m.requireValidBucket(bucket); err != nil {
		return "", err
	}
	// 🛡️ Sentinel: Sanitize S3 path to prevent traversal attacks.
	rawPath := req.URL.Path
	cleanPath := path.Clean(rawPath)
	if cleanPath == "." || cleanPath == ".." || strings.HasPrefix(cleanPath, "../") || cleanPath == "/" {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusBadRequest, "InvalidArgument", "Invalid S3 path.", rawPath)
		return "", fmt.Errorf("invalid S3 path: %s: %w", rawPath, syscall.EBADMSG)
	}
	return cleanPath, nil
}

func (m *S3Communicator) setPutMetadataFields(req *http.Request, key, cleanPath string) {
	// Object name: the bucket-relative key whenever the path has one, so a
	// PUT resolves the same object GET/HEAD/DELETE do (they extract the key
	// without the bucket). Storing the full path made hierarchical objects
	// unreadable (issue #1348). A path with no key is a flat top-level
	// object, which legacy flat mode stores under its full path.
	m.meta.Name = key
	if m.meta.Name == "" {
		m.meta.Name = strings.TrimPrefix(cleanPath, "/")
	}
	m.meta.Size = req.ContentLength
	m.meta.Hash = req.Header.Get(s3HeaderAmzContentSha256)
	if m.meta.Hash == "" {
		m.meta.Hash = req.Header.Get("Content-Sha256") // Fallback
	}
	// S3 object metadata (Content-Type, x-amz-meta-*, cache/encoding headers):
	// captured here so server.go persists it at rest and GET/HEAD echo it.
	m.meta.S3Headers = collectS3Headers(req)
	m.applyEncodedPutS3Meta(req)
}

func (m *S3Communicator) applyEncodedPutS3Meta(req *http.Request) {
	s3metaStr := req.Header.Get("X-Momo-S3-Meta")
	if s3metaStr == "" {
		return
	}
	// Peer-forwarded PUT (base64 JSON); overrides direct-client headers
	// so forwarded objects carry the original S3 metadata.
	data, decErr := base64.StdEncoding.DecodeString(s3metaStr)
	if decErr != nil {
		return
	}
	headers, jsonErr := common.UnmarshalS3MetaJSON(data)
	if jsonErr == nil && len(headers) > 0 {
		m.meta.S3Headers = headers
		return
	}
	if jsonErr != nil {
		log.Printf("WARNING: ignoring malformed X-Momo-S3-Meta header: %v", jsonErr)
	}
}

func (m *S3Communicator) validatePutChecksumAndHash(req *http.Request, meta *common.FileMetadata) error {
	// Issue #820 (Tier P2) / #903: validate the requested checksum algorithm
	// up front (deterministic 400 InvalidRequest). The checksum itself is
	// captured into S3Headers by collectS3Headers above and verified
	// centrally by the shared ingest path via ChecksumExpectations, so no
	// surface-side accumulation state is needed here.
	if _, _, cerr := parseChecksum(req); cerr != nil {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusBadRequest, "InvalidRequest",
			fmt.Sprintf("Unsupported checksum algorithm: %v", cerr), "")
		return fmt.Errorf("s3 checksum parse: %w", cerr)
	}
	// 🛡️ Sentinel: Sanitize S3 hash to prevent directory traversal via malicious metadata.
	if meta.Hash != "" && common.HasPathTraversalChars(meta.Hash) {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusBadRequest, "InvalidArgument", "Invalid hash value.", "")
		return fmt.Errorf("invalid hash: %s: %w", meta.Hash, syscall.EBADMSG)
	}
	return nil
}

func (m *S3Communicator) decodePutPayloadIfNeeded(req *http.Request) error {
	lit := req.Header.Get(s3HeaderAmzContentSha256)
	if isStreamingLiteral(lit) || strings.Contains(req.Header.Get(s3HeaderContentEncoding), s3StreamingContentEncoding) {
		// issue #773: aws-chunked streaming payload. Decode the framing at the
		// gateway boundary so de-framed content and the real content hash flow
		// through the standard momo PUT/replication pipeline.
		return m.decodeStreamingPayload(req)
	}
	if m.isExternalClient && m.meta.Hash == "" {
		// An unsigned PUT (e.g. `curl -T`, `UNSIGNED-PAYLOAD`) declares no
		// content hash, but the SHA-256 is the CAS blob key and must exist
		// before ingest. Derive it from the bytes instead of refusing the
		// upload (issue #1346).
		return m.bufferUnsignedPayload(req)
	}
	return nil
}

// handleOPRFEval serves the dedicated threshold-OPRF evaluation endpoint
// (POST /?momo-oprf-eval, issue #817). It reads the client's 32-byte blinded
// dedup tag, gathers peer evaluations via the configured OPRFService, and
// writes them back in the native wire layout so the client-side decoder is
// shared across all four transports. Returns ErrRequestHandled so the daemon
// closes the connection after the exchange.
func (m *S3Communicator) handleOPRFEval(req *http.Request) (requestedMode int, timestamp int64, err error) {
	defer common.RecoverErr("S3 handleOPRFEval", &err)

	// 🛡️ Sentinel: bounded read of the 32-byte blinded tag from the request
	// body (Rule 24). Reject a wrong-length body instead of trusting any
	// Content-Length, preventing framing confusion.
	blinded := make([]byte, 32)
	if _, rerr := io.ReadFull(req.Body, blinded); rerr != nil {
		m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		writeS3Error(m.conn, http.StatusBadRequest, "InvalidRequest", "OPRF evaluation requires a 32-byte blinded tag.", "")
		return 0, 0, fmt.Errorf("oprf: failed to read blinded tag: %v: %w", rerr, syscall.EBADMSG)
	}

	results, evalErr := m.oprfService.EvaluateOPRF(blinded, s3OPRFEvalTimeout)
	if evalErr != nil {
		log.Printf("OPRF evaluation failed: %v", evalErr)
		m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		writeS3Error(m.conn, http.StatusInternalServerError, "InternalError", "OPRF evaluation failed.", "")
		return 0, 0, fmt.Errorf("oprf: evaluation failed: %w", evalErr)
	}

	// Serialize the evaluations in the native wire layout. The daemon's
	// OPRFService fails closed (returns 0 results) when the quorum is unmet, so
	// the client-side decoder detects the same EAGAIN as on native transports.
	var body [1024]byte
	b := body[:0]
	var countBuf [4]byte
	binary.BigEndian.PutUint32(countBuf[:], uint32(len(results)))
	b = append(b, countBuf[:]...)
	for _, r := range results {
		binary.BigEndian.PutUint32(countBuf[:], uint32(r.ShareIndex))
		b = append(b, countBuf[:]...)
		binary.BigEndian.PutUint32(countBuf[:], uint32(len(r.Eval)))
		b = append(b, countBuf[:]...)
		b = append(b, r.Eval...)
	}
	if len(b) > len(body) {
		return 0, 0, fmt.Errorf("oprf: eval response exceeds stack buffer: %w", syscall.ENOBUFS)
	}

	m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	var hbuf [128]byte
	h := hbuf[:0]
	h = append(h, "HTTP/1.1 200 OK\r\nContent-Type: application/octet-stream\r\nContent-Length: "...)
	h = strconv.AppendInt(h, int64(len(b)), 10)
	h = append(h, s3CRLFConnectionClose...)
	if _, werr := m.conn.Write(h); werr != nil {
		return 0, 0, fmt.Errorf("oprf: failed to write response header: %v: %w", werr, syscall.EPIPE)
	}
	if _, werr := m.conn.Write(b); werr != nil {
		return 0, 0, fmt.Errorf("oprf: failed to write eval body: %v: %w", werr, syscall.EPIPE)
	}

	return 0, 0, ErrRequestHandled
}

// decodeStreamingPayload fully consumes an aws-chunked body, verifies the
// per-chunk SigV4 signatures (signed modes), spills the de-framed content to a
// bounded temp file, and resolves m.meta.Hash/Size to the decoded content
// hash/size. On failure it writes the appropriate S3 error response and
// returns a POSIX-mapped error so the connection is torn down cleanly.
func (m *S3Communicator) decodeStreamingPayload(req *http.Request) (err error) {
	return m.decodeStreamingPayloadLimited(req, 0, m.maxSinglePut())
}

// decodeStreamingPayloadLimited de-frames an aws-chunked body, reading at most
// bodyLimit bytes from the connection (0 = unbounded). Parts pass their request
// Content-Length so the decoder cannot read past the part into the next request.
func (m *S3Communicator) decodeStreamingPayloadLimited(req *http.Request, bodyLimit, maxTotal int64) (err error) {
	defer common.RecoverErr("S3 decodeStreamingPayload", &err)

	mode := streamingModeOf(req.Header.Get(s3HeaderAmzContentSha256), req.Header.Get(s3HeaderContentEncoding))
	if mode == streamingNone {
		return nil
	}

	expected, derr := m.declaredDecodedLength(req, maxTotal)
	if derr != nil {
		return derr
	}
	m.setStreamingReadDeadline(expected)
	defer func() { _ = m.conn.SetReadDeadline(time.Time{}) }()

	// Expect: 100-continue — emit the interim response before reading the body.
	if strings.EqualFold(req.Header.Get("Expect"), "100-continue") {
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if _, werr := m.conn.Write([]byte("HTTP/1.1 100 Continue\r\n\r\n")); werr != nil {
			_ = m.conn.SetWriteDeadline(time.Time{})
			return fmt.Errorf("failed to send 100-continue: %v: %w", werr, syscall.EPIPE)
		}
		_ = m.conn.SetWriteDeadline(time.Time{})
	}

	ctx, trailers, cerr := m.streamingContext(mode, req)
	if cerr != nil {
		return cerr
	}

	src := io.Reader(m.reader)
	if bodyLimit > 0 {
		src = io.LimitReader(m.reader, bodyLimit)
	}
	dechunker := newAWSChunkedReader(src, ctx, trailers, maxTotal)

	spill, spillErr := os.CreateTemp("", "momo-aws-chunked-*")
	if spillErr != nil {
		m.writeStreamingError(http.StatusInternalServerError, "InternalError", "Failed to buffer streaming payload.", "")
		return fmt.Errorf("failed to create streaming spill file: %w", syscall.EIO)
	}
	spillName := spill.Name()
	success := false
	defer func() {
		if !success {
			_ = spill.Close()
			_ = os.Remove(spillName)
		}
	}()

	if _, copyErr := io.Copy(spill, dechunker); copyErr != nil {
		return m.decodeError(copyErr)
	}

	decodedSize := dechunker.DecodedSize()
	if expected >= 0 && decodedSize != expected {
		m.writeStreamingError(http.StatusBadRequest, "InvalidArgument", "The decoded content length does not match X-Amz-Decoded-Content-Length.", "")
		return fmt.Errorf("decoded length %d != declared %d: %w", decodedSize, expected, syscall.EBADMSG)
	}

	// A trailing checksum is the client's integrity assertion over the decoded
	// bytes; verifying it here is what makes accepting the trailer meaningful.
	if terr := m.verifyTrailerChecksum(req, dechunker, spill, decodedSize); terr != nil {
		return terr
	}

	// Rewind the spill and hand it to Read() so the server pipeline consumes
	// only de-framed content keyed by the real content hash.
	if _, seekErr := spill.Seek(0, io.SeekStart); seekErr != nil {
		m.writeStreamingError(http.StatusInternalServerError, "InternalError", s3MsgRewindFailed, "")
		return fmt.Errorf("failed to rewind streaming spill: %w", syscall.EIO)
	}

	m.meta.Hash = dechunker.ContentHash()
	m.meta.Size = decodedSize
	m.streamingSpill = spill
	m.streamingReader = spill
	m.streamingPayload = true
	success = true
	return nil
}

// bufferUnsignedPayload derives the content hash for an external S3 PUT that
// declares none. The body is spooled disk-first (never held in memory), hashed
// while copying, rewound, and replayed through Read so the shared ingest path
// still verifies the digest it stores (issue #1346).
func (m *S3Communicator) bufferUnsignedPayload(req *http.Request) (err error) {
	defer common.RecoverErr("S3 bufferUnsignedPayload", &err)

	if req.ContentLength > m.maxSinglePut() {
		m.writeStreamingError(http.StatusRequestEntityTooLarge, "EntityTooLarge",
			s3MsgEntityTooLarge, "")
		return fmt.Errorf("declared length %d exceeds maximum: %w", req.ContentLength, syscall.EOVERFLOW)
	}

	// Honour Expect: 100-continue before pulling the body, mirroring the
	// aws-chunked path so clients start streaming immediately.
	if strings.EqualFold(req.Header.Get("Expect"), "100-continue") {
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if _, werr := m.conn.Write([]byte("HTTP/1.1 100 Continue\r\n\r\n")); werr != nil {
			_ = m.conn.SetWriteDeadline(time.Time{})
			return fmt.Errorf("failed to send 100-continue: %v: %w", werr, syscall.EPIPE)
		}
		_ = m.conn.SetWriteDeadline(time.Time{})
	}

	spill, spillErr := os.CreateTemp("", "momo-s3-unsigned-*")
	if spillErr != nil {
		m.writeStreamingError(http.StatusInternalServerError, "InternalError", "Failed to buffer the upload.", "")
		return fmt.Errorf("create unsigned payload spill: %w", syscall.EIO)
	}
	spillName := spill.Name()
	success := false
	defer func() {
		if !success {
			_ = spill.Close()
			_ = os.Remove(spillName)
		}
	}()

	// Read deadline proportional to the declared size, same policy as the
	// aws-chunked decoder (Rule 24: bounded reads).
	if req.ContentLength > 0 {
		_ = m.conn.SetReadDeadline(time.Now().Add(5*time.Minute + time.Duration(req.ContentLength/(10*1024*1024))*time.Minute))
	} else {
		_ = m.conn.SetReadDeadline(time.Now().Add(15 * time.Minute))
	}
	defer func() { _ = m.conn.SetReadDeadline(time.Time{}) }()

	hasher := sha256.New()
	body := http.MaxBytesReader(nil, req.Body, m.maxSinglePut())
	written, copyErr := io.Copy(io.MultiWriter(spill, hasher), body)
	if copyErr != nil {
		m.writeStreamingError(http.StatusBadRequest, "InvalidArgument", "Failed to read the request body.", "")
		return fmt.Errorf("buffer unsigned payload: %v: %w", copyErr, syscall.EBADMSG)
	}
	if req.ContentLength >= 0 && written != req.ContentLength {
		m.writeStreamingError(http.StatusBadRequest, "IncompleteBody",
			"You did not provide the number of bytes specified by the Content-Length HTTP header.", "")
		return fmt.Errorf("body length %d != declared %d: %w", written, req.ContentLength, syscall.EBADMSG)
	}

	if _, seekErr := spill.Seek(0, io.SeekStart); seekErr != nil {
		m.writeStreamingError(http.StatusInternalServerError, "InternalError", "Failed to rewind buffered upload.", "")
		return fmt.Errorf("failed to rewind unsigned spill: %w", syscall.EIO)
	}

	var hexBuf [sha256.Size * 2]byte
	hex.Encode(hexBuf[:], hasher.Sum(nil))
	m.meta.Hash = string(hexBuf[:])
	m.meta.Size = written
	m.streamingSpill = spill
	m.streamingReader = spill
	m.streamingPayload = true
	success = true
	return nil
}

// writeStreamingError writes an S3 error response with a bounded write deadline.
func (m *S3Communicator) writeStreamingError(status int, code, msg, resource string) {
	m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	writeS3Error(m.conn, status, code, msg, resource)
	m.conn.SetWriteDeadline(time.Time{})
}

// SendReplicationMode records the effective replication mode negotiated for
// the S3 session.
func (m *S3Communicator) SendReplicationMode(mode int) (err error) {
	defer common.RecoverErr("S3 SendReplicationMode", &err)
	// Interim momo framing again: a plain S3 client must not receive an extra
	// 200 before its upload completes, so only momo-framed clients are told the
	// negotiated mode (issue #1346).
	if m.isExternalClient {
		return nil
	}
	// 🛡️ Zero-Crash: Set a short write deadline to prevent stalled socket hanging
	m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	defer m.conn.SetWriteDeadline(time.Time{})

	// ⚡ Bolt: Eliminate http.Response and header map allocations via direct byte response writing
	var buf [256]byte
	b := buf[:0]
	b = append(b, "HTTP/1.1 200 OK\r\nX-Momo-Replication-Mode: "...)
	b = strconv.AppendInt(b, int64(mode), 10)
	b = append(b, "\r\nContent-Length: 0\r\nConnection: keep-alive\r\n\r\n"...)

	// 🛡️ Zero-Crash: Defensive bounds check to verify the formatted content fits safely within the stack buffer
	if len(b) > 256 {
		return fmt.Errorf("buffer overflow: formatted data exceeds stack capacity: %w", syscall.ENOBUFS)
	}

	if _, err = m.conn.Write(b); err != nil {
		return fmt.Errorf("failed to write replication mode response: %v: %w", err, syscall.EPIPE)
	}
	return nil
}

// validatedWireName resolves and validates the wire name for SendMetadata:
// virtual-path normalization, length cap, CRLF rejection, URL-decoding, and
// per-component path-traversal checks (defense-in-depth, #1075/#1076).
func validatedWireName(meta *common.FileMetadata) (string, error) {
	wireName := common.TrimNullBytesFromString(meta.Name)
	if meta.RemotePath != "" {
		norm, err := common.NormalizeVirtualPath(meta.RemotePath)
		if err != nil {
			return "", fmt.Errorf("invalid path: %w", err)
		}
		wireName = norm + "/" + meta.Name
	}
	if len(wireName) > common.FileInfoLength {
		return "", fmt.Errorf("joined remote path exceeds maximum length of %d: %w", common.FileInfoLength, syscall.ENAMETOOLONG)
	}

	// 🛡️ Sentinel: Reject carriage returns or line feeds in the path to prevent HTTP Request Smuggling (CRLF Injection).
	if strings.ContainsAny(wireName, "\r\n") {
		return "", fmt.Errorf("invalid characters in path: %w", syscall.EBADMSG)
	}

	// 🛡️ Sentinel: URL-decode wireName to catch URL-encoded path traversal (e.g., ..%2ffile)
	decodedName, err := url.PathUnescape(wireName)
	if err != nil {
		return "", fmt.Errorf("invalid wireName encoding: %w", syscall.EBADMSG)
	}

	// 🛡️ Sentinel: Validate path traversal on decoded name to catch URL-encoded bypasses.
	// ⚡ Bolt: strings.IndexByte scan avoids the allocations strings.Split would make.
	remName := decodedName
	for {
		i := strings.IndexByte(remName, '/')
		if i == -1 {
			if common.HasPathTraversalChars(remName) {
				return "", fmt.Errorf("path traversal in wireName: %w", syscall.EBADMSG)
			}
			break
		}
		if common.HasPathTraversalChars(remName[:i]) {
			return "", fmt.Errorf("path traversal in wireName: %w", syscall.EBADMSG)
		}
		remName = remName[i+1:]
	}
	return wireName, nil
}

// SendMetadata echoes the received metadata back with a send-payload status
// (S3 requests carry the payload directly, so no transfer handshake applies).
func (m *S3Communicator) SendMetadata(meta *common.FileMetadata) (status int, err error) {
	defer common.RecoverErr("S3 SendMetadata", &err)
	// 🛡️ Zero-Crash: Set a short write deadline to prevent stalled socket hanging
	_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	defer func() { _ = m.conn.SetWriteDeadline(time.Time{}) }()

	host := s3DefaultHost
	if m.remoteAddr != nil {
		host = m.remoteAddr.String()
	}

	// Validate wire name length to prevent protocol buffer overflow
	wireName, err := validatedWireName(meta)
	if err != nil {
		return 0, err
	}

	// 🛡️ Sentinel: Validate hash, auth token, and host for CRLF to prevent HTTP header injection.
	if strings.ContainsAny(meta.Hash, "\r\n") {
		return 0, fmt.Errorf("invalid characters in hash: %w", syscall.EBADMSG)
	}
	if strings.ContainsAny(m.clientAuthToken, "\r\n") {
		return 0, fmt.Errorf("invalid characters in auth token: %w", syscall.EBADMSG)
	}
	if strings.ContainsAny(host, "\r\n") {
		return 0, fmt.Errorf("invalid characters in host: %w", syscall.EBADMSG)
	}

	// ⚡ Bolt: Eliminate fmt.Sprintf and string allocations using stack-allocated buffer
	var buf [16384]byte
	b := buf[:0]
	b = append(b, "PUT /"...)
	b = append(b, wireName...)
	b = append(b, " HTTP/1.1\r\nHost: "...)
	b = append(b, host...)
	b = append(b, s3AuthBearerPrefix...)
	b = append(b, m.clientAuthToken...)
	b = append(b, s3TimestampPrefix...)
	b = strconv.AppendInt(b, m.clientTimestamp, 10)
	b = append(b, "\r\nX-Amz-Content-Sha256: "...)
	b = append(b, common.TrimNullBytesFromString(meta.Hash)...)
	b = append(b, "\r\nContent-Length: "...)
	b = strconv.AppendInt(b, meta.Size, 10)

	// Carry preserved S3 object headers to forwarding peers as a single additive
	// base64-encoded JSON header. Additive only: the momo wire framing fields
	// (Name/Hash/Size/Timestamp) stay unchanged, and peers without support simply
	// ignore the header.
	if len(meta.S3Headers) > 0 {
		data, err := common.MarshalS3MetaJSON(meta.S3Headers)
		if err != nil {
			return 0, err
		}
		enc := make([]byte, base64.StdEncoding.EncodedLen(len(data)))
		base64.StdEncoding.Encode(enc, data)
		b = append(b, "\r\nX-Momo-S3-Meta: "...)
		b = append(b, enc...)
	}

	b = append(b, "\r\n\r\n"...)

	// 🛡️ Zero-Crash: Defensive bounds check to verify the formatted content fits safely within the stack buffer
	if len(b) > 16384 {
		return 0, fmt.Errorf("buffer overflow: formatted data exceeds stack capacity: %w", syscall.ENOBUFS)
	}

	if _, err = m.conn.Write(b); err != nil {
		return 0, fmt.Errorf("failed to write metadata request: %v: %w", err, syscall.EPIPE)
	}

	// ⚡ Bolt: Read the response immediately to get the metadata status.
	// 🛡️ Zero-Crash: Set a read deadline to prevent the client from blocking
	// indefinitely on an unresponsive server (issue #620).
	_ = m.conn.SetReadDeadline(time.Now().Add(m.headerTimeoutOrDefault()))
	resp, err := http.ReadResponse(m.reader, nil)
	m.conn.SetReadDeadline(time.Time{})
	if err != nil {
		return 0, fmt.Errorf("failed to read metadata status response: %v: %w", err, syscall.EBADMSG)
	}
	defer resp.Body.Close()

	statusStr := resp.Header.Get("X-Momo-Metadata-Status")
	if statusStr == "" {
		return MetadataStatusSendPayload, nil
	}
	statusVal, _ := strconv.Atoi(statusStr)
	return statusVal, nil
}

// ReceiveMetadata returns the metadata extracted from the current S3 request.
func (m *S3Communicator) ReceiveMetadata() (meta common.FileMetadata, err error) {
	defer common.RecoverErr("S3 ReceiveMetadata", &err)

	// If HandshakeServer already parsed the PUT request (e.g., from AWS CLI),
	// we just return it.
	// But wait! If the client used OPTIONS for handshake, then the PUT request
	// is the NEXT HTTP request on the same connection!
	// Let's read the next request if we haven't got metadata yet.
	if !m.metaParsed {
		req, err := m.readMetadataHTTPRequest()
		if err != nil {
			return common.FileMetadata{}, err
		}
		if req.Method != "PUT" {
			_ = req.Body.Close()
		}
		if err := m.populateMetadataFromRequest(req); err != nil {
			return common.FileMetadata{}, err
		}
	}
	return m.meta, nil
}

func (m *S3Communicator) readMetadataHTTPRequest() (*http.Request, error) {
	m.connReader.SetLimit(65536)                                           // 🛡️ Bounded Network Loop/Read (Rule 24)
	defer m.connReader.ClearLimit()                                        // 🛡️ Always clear, even if ReadRequest panics (issue #653)
	_ = m.conn.SetReadDeadline(time.Now().Add(m.headerTimeoutOrDefault())) // 🛡️ Slowloris mitigation (issue #592)
	req, err := http.ReadRequest(m.reader)
	_ = m.conn.SetReadDeadline(time.Time{})
	m.connReader.ClearLimit() // clear immediately so body streaming is never limited (issue #653 regression)
	if err != nil {
		return nil, fmt.Errorf("ReceiveMetadata ReadRequest failed: %v: %w", err, syscall.EBADMSG)
	}
	return req, nil
}

func (m *S3Communicator) populateMetadataFromRequest(req *http.Request) error {
	// 🛡️ Sentinel: Sanitize S3 path to prevent traversal attacks.
	rawPath := req.URL.Path
	cleanPath := path.Clean(rawPath)
	if cleanPath == "." || cleanPath == ".." || strings.HasPrefix(cleanPath, "../") || cleanPath == "/" {
		return fmt.Errorf("invalid S3 path: %s: %w", rawPath, syscall.EBADMSG)
	}

	_, key := extractS3BucketAndKey(req)
	m.meta.Name = key
	if m.meta.Name == "" {
		m.meta.Name = strings.TrimPrefix(cleanPath, "/")
	}
	m.meta.Size = req.ContentLength
	hash := req.Header.Get(s3HeaderAmzContentSha256)
	if hash == "" {
		hash = req.Header.Get("Content-Sha256")
	}

	// 🛡️ Sentinel: Sanitize S3 hash to prevent directory traversal via malicious metadata.
	if hash != "" && common.HasPathTraversalChars(hash) {
		return fmt.Errorf("invalid hash: %s: %w", hash, syscall.EBADMSG)
	}
	m.meta.Hash = hash

	// issue #773: the OPTIONS/ReceiveMetadata handshake path cannot decode
	// an aws-chunked body (the streaming frame is only supported on the
	// full server PUT path). Reject streaming uploads here explicitly.
	if isStreamingLiteral(req.Header.Get(s3HeaderAmzContentSha256)) ||
		strings.Contains(req.Header.Get(s3HeaderContentEncoding), s3StreamingContentEncoding) {
		_, _ = writeS3Error(m.conn, http.StatusBadRequest, "InvalidRequest", "aws-chunked streaming uploads require the metadata handshake.", "")
		return fmt.Errorf("streaming upload on handshake path is unsupported: %w", syscall.EBADMSG)
	}

	// OPTIONS-handshake flow: capture S3 metadata from the PUT as well.
	m.meta.S3Headers = collectS3Headers(req)
	applyEncodedS3Meta(req, &m.meta)
	return nil
}

func applyEncodedS3Meta(req *http.Request, meta *common.FileMetadata) {
	s3metaStr := req.Header.Get("X-Momo-S3-Meta")
	if s3metaStr == "" {
		return
	}
	data, decErr := base64.StdEncoding.DecodeString(s3metaStr)
	if decErr != nil {
		return
	}
	headers, jsonErr := common.UnmarshalS3MetaJSON(data)
	if jsonErr == nil && len(headers) > 0 {
		meta.S3Headers = headers
	}
}

// SendMetadataStatus writes an HTTP 200 response carrying the dedup status in
// the X-Momo-Metadata-Status header.
func (m *S3Communicator) SendMetadataStatus(status int) (err error) {
	defer common.RecoverErr("S3 SendMetadataStatus", &err)
	// Interim momo framing is not part of the S3 contract: a plain S3 client
	// reads this 200 as the final response and stops sending its body.
	if m.isExternalClient {
		return nil
	}
	// 🛡️ Zero-Crash: Set a short write deadline to prevent stalled socket hanging
	m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	defer m.conn.SetWriteDeadline(time.Time{})

	// ⚡ Bolt: Eliminate http.Response and header map allocations via direct byte response writing
	var buf [256]byte
	b := buf[:0]
	b = append(b, "HTTP/1.1 200 OK\r\nX-Momo-Metadata-Status: "...)
	b = strconv.AppendInt(b, int64(status), 10)
	b = append(b, "\r\nContent-Length: 0\r\nConnection: keep-alive\r\n\r\n"...)

	// 🛡️ Zero-Crash: Defensive bounds check to verify the formatted content fits safely within the stack buffer
	if len(b) > 256 {
		return fmt.Errorf("buffer overflow: formatted data exceeds stack capacity: %w", syscall.ENOBUFS)
	}

	if _, err = m.conn.Write(b); err != nil {
		return fmt.Errorf("failed to write metadata status response: %v: %w", err, syscall.EPIPE)
	}
	return nil
}

// SendACK sends the server acknowledgment for the S3 request.
func (m *S3Communicator) SendACK(serverId int) (err error) {
	defer common.RecoverErr("S3 SendACK", &err)
	// 🛡️ Zero-Crash: Set a short write deadline to prevent stalled socket hanging
	m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	defer m.conn.SetWriteDeadline(time.Time{})

	// An external S3 client gets a real S3 response (status + ETag), not the
	// momo ACK frame: the framing body is meaningless to it (issue #1346).
	if m.isExternalClient {
		var ebuf [512]byte
		eb := ebuf[:0]
		eb = append(eb, s3PutOKETagPrefix...)
		eb = append(eb, common.TrimNullBytesFromString(m.meta.Hash)...)
		eb = append(eb, "\"\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"...)
		if _, werr := m.conn.Write(eb); werr != nil {
			return fmt.Errorf("failed to write S3 PUT response: %v: %w", werr, syscall.EPIPE)
		}
		return nil
	}

	// ⚡ Bolt: Eliminate http.Response allocation and fmt.Sprintf using stack buffer direct write
	var buf [256]byte
	b := buf[:0]
	b = append(b, "HTTP/1.1 200 OK\r\nContent-Length: "...)

	// serverId string length calculation
	var idBuf [32]byte
	idBytes := strconv.AppendInt(idBuf[:0], int64(serverId), 10)
	bodyLength := 3 + len(idBytes)

	b = strconv.AppendInt(b, int64(bodyLength), 10)
	b = append(b, "\r\nConnection: keep-alive\r\n\r\nACK"...)
	b = append(b, idBytes...)

	// 🛡️ Zero-Crash: Defensive bounds check to verify the formatted content fits safely within the stack buffer
	if len(b) > 256 {
		return fmt.Errorf("buffer overflow: formatted data exceeds stack capacity: %w", syscall.ENOBUFS)
	}

	if _, err = m.conn.Write(b); err != nil {
		return fmt.Errorf("failed to write ACK response: %v: %w", err, syscall.EPIPE)
	}
	return nil
}

// ReceiveACK waits for the server's acknowledgment of the S3 request.
func (m *S3Communicator) ReceiveACK() (err error) {
	defer common.RecoverErr("S3 ReceiveACK", &err)
	// 🛡️ Zero-Crash: Set a read deadline before reading the ACK response to
	// prevent the client from blocking indefinitely on an unresponsive server (issue #620).
	_ = m.conn.SetReadDeadline(time.Now().Add(m.headerTimeoutOrDefault()))
	resp, err := http.ReadResponse(m.reader, nil)
	m.conn.SetReadDeadline(time.Time{})
	if err != nil {
		return fmt.Errorf("failed to read ACK response: %v: %w", err, syscall.EBADMSG)
	}
	defer resp.Body.Close()
	// 🛡️ Zero-Crash: Use LimitReader to prevent unbounded memory allocation
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if err != nil {
		return fmt.Errorf("failed to read ACK body: %w", err)
	}
	if !bytes.HasPrefix(body, []byte("ACK")) {
		return fmt.Errorf("unexpected ACK: %s: %w", string(body), syscall.EBADMSG)
	}
	return nil
}

// RemoteAddr returns the remote address of the S3 client.
// SetMaxObjectSize sets the object limit for this gateway connection. Zero
// keeps the default.
func (m *S3Communicator) SetMaxObjectSize(limit int64) { m.maxObjectSize = limit }

// maxObject is the effective object limit.
func (m *S3Communicator) maxObject() int64 {
	return common.ResolveObjectLimits(m.maxObjectSize).MaxObject
}

// maxSinglePut is the effective single-PUT and part ceiling.
func (m *S3Communicator) maxSinglePut() int64 {
	return common.ResolveObjectLimits(m.maxObjectSize).MaxSinglePut
}

// maxPart is the effective multipart part ceiling.
func (m *S3Communicator) maxPart() int64 {
	return common.ResolveObjectLimits(m.maxObjectSize).MaxPart
}

func (m *S3Communicator) RemoteAddr() net.Addr {
	return m.remoteAddr
}

// IsExternalClient always returns true: S3 clients are external by definition.
func (m *S3Communicator) IsExternalClient() bool {
	return m.isExternalClient
}

// IsPeer always returns false: the S3 gateway never authenticates as a momo peer.
func (m *S3Communicator) IsPeer() bool {
	return m.isPeer
}

// ─── Unsupported bucket-config subresources (P3, #912) ─────────────────────
// S3 bucket-level configuration operations are not implemented. Issue #820 (P3)
// / #912: return a clean S3-compliant 501 NotImplemented instead of letting these
// fall through to the nearest method handler (which misroutes e.g.
// GET /bucket?versioning into ListObjectsV2 or PUT /bucket?tagging into
// CreateBucket). Only bucket-root addresses (key == "") are intercepted;
// object-level variants (GetObjectTagging, ?versionId, etc.) are Tier P4.
var unsupportedBucketConfigSubresources = map[string]string{
	"acl":                 "bucket access-control lists",
	"policy":              "bucket policies",
	"cors":                "CORS configuration",
	"website":             "static website hosting",
	"tagging":             "bucket tagging",
	"encryption":          "bucket encryption",
	"publicAccessBlock":   "public access block",
	"accelerate":          "transfer acceleration",
	"replication":         "replication configuration",
	"requestPayment":      "request-payer configuration",
	"logging":             "logging configuration",
	"analytics":           "bucket analytics configuration",
	"inventory":           "bucket inventory configuration",
	"metrics":             "bucket metrics configuration",
	"intelligent-tiering": "S3 Intelligent-Tiering configuration",
}

// unsupportedBucketConfigSubresource returns the human-readable descriptor of
// the first unsupported bucket-config subresource present in q, if any.
func unsupportedBucketConfigSubresource(q url.Values) (string, bool) {
	for param, _ := range q {
		if op, ok := unsupportedBucketConfigSubresources[param]; ok {
			return op, true
		}
	}
	return "", false
}

// ─── Unsupported object subresources (P4, #914) ────────────────────────────
// S3 object-level subresource operations (ACLs, tagging, SelectObjectContent)
// are not implemented. Issue #820 (P4) / #914: return a clean
// S3-compliant 501 NotImplemented instead of silently misrouting these into
// GetObject/PutObject/DeleteObject. Only object-key addresses (key != "") are
// intercepted; bucket-root bucket-config handling is #912/#913.
var unsupportedObjectSubresources = map[string]string{
	"acl":    "object access-control lists",
	"select": "SelectObjectContent",
}

// msgVersioningUnsupported is the honest-501 message used by every versioning
// route when the backing store has no versioning capability (R10, #938).
const msgVersioningUnsupported = "Versioning is not supported by this storage backend."

// rejectVersioningUnsupported answers 501 NotImplemented and returns the
// connection-teardown error for versioning routes on stores without the
// versioning capability.
func (m *S3Communicator) rejectVersioningUnsupported(resource string) (err error) {
	defer common.RecoverErr("S3 rejectVersioningUnsupported", &err)
	_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, werr := writeS3Error(m.conn, http.StatusNotImplemented, "NotImplemented", msgVersioningUnsupported, resource); werr != nil {
		return fmt.Errorf("failed to write 501 response: %v: %w", werr, syscall.ENOTSUP)
	}
	return fmt.Errorf("versioning store unavailable: %w", syscall.ENOTSUP)
}

// msgLifecycleUnsupported is the honest-501 message used by every lifecycle
// route on stores without the lifecycle capability.
const msgLifecycleUnsupported = "Lifecycle configuration is not supported by this storage backend."

// rejectLifecycleUnsupported answers 501 NotImplemented and returns the
// connection-teardown error for lifecycle routes on stores without the
// lifecycle capability.
func (m *S3Communicator) rejectLifecycleUnsupported(resource string) (err error) {
	defer common.RecoverErr("S3 rejectLifecycleUnsupported", &err)
	_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, werr := writeS3Error(m.conn, http.StatusNotImplemented, "NotImplemented", msgLifecycleUnsupported, resource); werr != nil {
		return fmt.Errorf("failed to write 501 response: %v: %w", werr, syscall.ENOTSUP)
	}
	return fmt.Errorf("lifecycle store unavailable: %w", syscall.ENOTSUP)
}

// msgNotificationUnsupported is the honest-501 message used by every notification
// route on stores without the notification capability.
const msgNotificationUnsupported = "Notification configuration is not supported by this storage backend."

// rejectNotificationUnsupported answers 501 NotImplemented and returns the
// connection-teardown error for notification routes on stores without the
// notification capability.
func (m *S3Communicator) rejectNotificationUnsupported(resource string) (err error) {
	defer common.RecoverErr("S3 rejectNotificationUnsupported", &err)
	_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, werr := writeS3Error(m.conn, http.StatusNotImplemented, "NotImplemented", msgNotificationUnsupported, resource); werr != nil {
		return fmt.Errorf("failed to write 501 response: %v: %w", werr, syscall.ENOTSUP)
	}
	return fmt.Errorf("notification store unavailable: %w", syscall.ENOTSUP)
}

// unsupportedObjectSubresource returns the human-readable descriptor of the
// first unsupported object subresource present in q, if any.
func unsupportedObjectSubresource(q url.Values) (string, bool) {
	for param, _ := range q {
		if op, ok := unsupportedObjectSubresources[param]; ok {
			return op, true
		}
	}
	return "", false
}

// extractS3BucketAndKey parses the bucket name and key path from an S3 HTTP request.
// It supports both virtual-host style and path-style S3 URL schemas.
func extractS3BucketAndKey(req *http.Request) (bucket string, key string) {
	// req.Host may include an explicit port (e.g. "mybucket.localhost:9000").
	// Strip it before host parsing so virtual-host detection still matches.
	host := req.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}

	bucket = bucketFromVirtualHost(host)
	cleanPath := strings.TrimPrefix(path.Clean(req.URL.Path), "/")

	if bucket == "" {
		bucket, key = splitPathBucketKey(cleanPath)
	} else {
		key = cleanPath
	}

	if key == "." {
		key = ""
	}
	return bucket, key
}

// bucketFromVirtualHost extracts the bucket name from a virtual-host style S3
// host (e.g. "mybucket.localhost" or "mybucket.s3.amazonaws.com"). It returns
// "" for path-style hosts. ⚡ Bolt: uses IndexByte to avoid string allocations.
func bucketFromVirtualHost(host string) string {
	if !strings.Contains(host, ".") {
		return ""
	}
	if strings.HasSuffix(host, "localhost") {
		if idx := strings.IndexByte(host, '.'); idx != -1 {
			return host[:idx]
		}
		return ""
	}
	if idx := strings.Index(host, ".s3"); idx != -1 {
		return host[:idx]
	}
	return ""
}

// splitPathBucketKey splits a cleaned path into the bucket and the remaining key
// for path-style requests. An empty or "." path yields no bucket or key.
func splitPathBucketKey(cleanPath string) (bucket, key string) {
	if cleanPath == "" || cleanPath == "." {
		return "", ""
	}
	if idx := strings.IndexByte(cleanPath, '/'); idx != -1 {
		return cleanPath[:idx], cleanPath[idx+1:]
	}
	return cleanPath, ""
}

// FormatListBucketsXML constructs an S3-compliant ListBuckets
// (ListAllMyBucketsResult) XML response listing the configured single bucket.
// An empty configuredBucket yields an empty bucket list (legacy flat mode).
func FormatListBucketsXML(configuredBucket string) []byte {
	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	buf.WriteString(`<ListAllMyBucketsResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Owner><ID>momo</ID><DisplayName>momo</DisplayName></Owner><Buckets>`)
	if configuredBucket != "" {
		buf.WriteString(`<Bucket><Name>`)
		xmlEscape(&buf, configuredBucket)
		buf.WriteString(`</Name><CreationDate>2024-01-01T00:00:00.000Z</CreationDate></Bucket>`)
	}
	buf.WriteString(`</Buckets></ListAllMyBucketsResult>`)
	return buf.Bytes()
}

// FormatGetBucketLocationXML constructs an S3-compliant GetBucketLocation
// response. An empty region (us-east-1) is represented by an empty
// LocationConstraint element.
func FormatGetBucketLocationXML(region string) []byte {
	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	buf.WriteString(`<LocationConstraint xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`)
	xmlEscape(&buf, region)
	buf.WriteString(`</LocationConstraint>`)
	return buf.Bytes()
}

// Continuation-token kinds. The token is base64(kind byte + last emitted key).
// 'K' means the page ended on a Contents key (resume after that key);
// 'P' means it ended on a CommonPrefix (resume after the whole prefix group).
// This is deterministic and stable across s3-tcp/s3-quic and server restarts.
// s3MsgAccessDenied is the single wire message for a rejected credential; AWS
// clients render it verbatim, so it must not drift between call sites.
const s3MsgAccessDenied = "Access Denied."

const (
	// s3ChecksumHeaderPrefix prefixes every S3 checksum response header
	// (x-amz-checksum-<algorithm>).
	s3ChecksumHeaderPrefix = "x-amz-checksum-"
	// s3PutOKETagPrefix starts a successful PUT response; the content hash
	// follows as the ETag (shared by direct and forwarded PUT paths).
	s3PutOKETagPrefix = "HTTP/1.1 200 OK\r\nETag: \""
	// s3MsgEntityTooLarge is the S3 message for a body above the object limit.
	s3MsgEntityTooLarge          = "Your proposed upload exceeds the maximum allowed object size."
	continuationKindKey     byte = 'K'
	continuationKindPrefix  byte = 'P'
	continuationKindUnknown byte = 0
)

func encodeContinuationToken(kind byte, key string) string {
	return base64.StdEncoding.EncodeToString(append([]byte{kind}, []byte(key)...))
}

// decodeContinuationToken parses a continuation token produced by
// encodeContinuationToken. The second return is the plain resume key.
func decodeContinuationToken(token string) (kind byte, key string, ok bool) {
	raw, err := base64.StdEncoding.DecodeString(token)
	if err != nil || len(raw) == 0 {
		return continuationKindUnknown, "", false
	}
	return raw[0], string(raw[1:]), true
}

// FormatListObjectsV2XML constructs an S3-compliant ListObjectsV2 XML response
// using a pre-allocated bytes.Buffer to avoid excessive heap allocations (⚡ Bolt pattern).
// startAfter is the raw value of either the continuation-token or start-after query
// parameter; it selects the page to resume from. When the page is truncated the
// returned nextToken encodes the last emitted element and must be passed back as
// continuation-token on the next request. fetchOwner mirrors the AWS S3
// fetch-owner parameter (default false): when true an Owner element is emitted
// per key.
func FormatListObjectsV2XML(bucketName, prefix, delimiter string, maxKeys int, startAfter string, fetchOwner bool, files []common.FileMetadata) (xmlBytes []byte, nextToken string, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Recovered from panic in FormatListObjectsV2XML: %v", r)
			err = fmt.Errorf("panic in FormatListObjectsV2XML: %v: %w", r, syscall.EIO)
		}
	}()

	if err := validateListV2Args(bucketName, prefix, delimiter, startAfter); err != nil {
		return nil, "", err
	}
	resumeKey, resumePrefixMode := resolveListV2Resume(startAfter)

	// Sort by key so pagination is deterministic regardless of the list source
	// (store.List is sorted, but scatter-gather merges may not be).
	sort.SliceStable(files, func(i, j int) bool { return files[i].Name < files[j].Name })

	var buf bytes.Buffer
	var intBuf [32]byte
	writeListV2Header(&buf, bucketName, prefix, delimiter, maxKeys, intBuf[:0])

	// ⚡ Bolt: Use map[string]struct{} instead of map[string]bool to eliminate 1-byte per-entry overhead for deduplication set
	builder := listV2Builder{
		buf:              &buf,
		prefix:           prefix,
		delimiter:        delimiter,
		resumeKey:        resumeKey,
		resumePrefixMode: resumePrefixMode,
		maxKeys:          maxKeys,
		fetchOwner:       fetchOwner,
		commonPrefixes:   make(map[string]struct{}),
		lastKind:         continuationKindKey,
	}
	var timeBuf [32]byte
	builder.timeBuf = timeBuf[:0]
	builder.intBuf = intBuf[:0]
	for _, file := range files {
		if builder.addFile(file) {
			break
		}
	}

	writeListV2CommonPrefixes(&buf, builder.commonPrefixes)
	nextToken = writeListV2Footer(&buf, intBuf[:0], builder.truncated, builder.keyCount, builder.lastKind, builder.lastToken)
	return buf.Bytes(), nextToken, nil
}

type listV2Builder struct {
	buf              *bytes.Buffer
	prefix           string
	delimiter        string
	resumeKey        string
	resumePrefixMode bool
	maxKeys          int
	fetchOwner       bool
	commonPrefixes   map[string]struct{}
	keyCount         int
	truncated        bool
	lastKind         byte
	lastToken        string
	intBuf           []byte
	timeBuf          []byte
}

// addFile adds one file to the ListObjectsV2 response; it returns true when the
// max-keys limit is reached and iteration should stop.
func (b *listV2Builder) addFile(file common.FileMetadata) bool {
	if invalidListV2File(file) {
		log.Printf("WARNING: Skipping malformed metadata entry in FormatListObjectsV2XML (Name length: %d, Hash length: %d)", len(file.Name), len(file.Hash))
		return false
	}
	key := file.Name
	if skipListV2Key(key, b.prefix, b.resumeKey, b.resumePrefixMode) {
		return false
	}
	if subPrefix, ok := b.subPrefixFor(key); ok {
		if _, seen := b.commonPrefixes[subPrefix]; seen {
			return false
		}
		if b.maxReached() {
			b.truncated = true
			return true
		}
		b.commonPrefixes[subPrefix] = struct{}{}
		b.lastKind = continuationKindPrefix
		b.lastToken = subPrefix
		b.keyCount++
		return false
	}
	if b.maxReached() {
		b.truncated = true
		return true
	}
	writeListV2Contents(b.buf, file, key, b.fetchOwner, b.intBuf, b.timeBuf)
	b.lastKind = continuationKindKey
	b.lastToken = key
	b.keyCount++
	return false
}

func (b *listV2Builder) subPrefixFor(key string) (string, bool) {
	if b.delimiter == "" {
		return "", false
	}
	return listV2SubPrefix(key, b.prefix, b.delimiter)
}

func (b *listV2Builder) maxReached() bool {
	return b.maxKeys > 0 && b.keyCount >= b.maxKeys
}

func validateListV2Args(bucketName, prefix, delimiter, startAfter string) error {
	// 🛡️ Rule 35: Validate input strings for length limits (64 bytes) before writing to the bytes.Buffer.
	if len(bucketName) > 64 || len(prefix) > 64 || len(delimiter) > 64 || len(startAfter) > 1024 {
		return fmt.Errorf("FormatListObjectsV2XML input length exceeds limit: %w", syscall.EINVAL)
	}
	return nil
}

func resolveListV2Resume(startAfter string) (string, bool) {
	if startAfter == "" {
		return "", false
	}
	if kind, key, ok := decodeContinuationToken(startAfter); ok {
		return key, kind == continuationKindPrefix
	}
	return startAfter, false
}

func writeListV2Header(buf *bytes.Buffer, bucketName, prefix, delimiter string, maxKeys int, intBuf []byte) {
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	buf.WriteString(`<ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`)
	buf.WriteString(`<Name>`)
	xmlEscape(buf, bucketName)
	buf.WriteString(`</Name>`)
	buf.WriteString(`<Prefix>`)
	xmlEscape(buf, prefix)
	buf.WriteString(`</Prefix>`)
	if delimiter != "" {
		buf.WriteString(`<Delimiter>`)
		xmlEscape(buf, delimiter)
		buf.WriteString(`</Delimiter>`)
	}
	buf.WriteString(`<MaxKeys>`)
	buf.Write(strconv.AppendInt(intBuf, int64(maxKeys), 10))
	buf.WriteString(`</MaxKeys>`)
}

func invalidListV2File(file common.FileMetadata) bool {
	// 🛡️ Sentinel: Validate that the metadata fields conform to the project's strict size limits (64 bytes)
	// to protect the XML buffer against oversized payloads or corrupted database inputs (Rule 32).
	return len(file.Name) > 64 || len(file.Hash) > 64
}

func skipListV2Key(key, prefix, resumeKey string, resumePrefixMode bool) bool {
	if prefix != "" && !strings.HasPrefix(key, prefix) {
		return true
	}
	if resumeKey == "" {
		return false
	}
	if resumePrefixMode {
		return strings.HasPrefix(key, resumeKey) || key < resumeKey
	}
	return key <= resumeKey
}

func listV2SubPrefix(key, prefix, delimiter string) (string, bool) {
	relativeKey := key[len(prefix):]
	delimIdx := strings.Index(relativeKey, delimiter)
	if delimIdx == -1 {
		return "", false
	}
	return prefix + relativeKey[:delimIdx+1], true
}

func writeListV2Contents(buf *bytes.Buffer, file common.FileMetadata, key string, fetchOwner bool, intBuf, timeBuf []byte) {
	buf.WriteString(`<Contents>`)
	buf.WriteString(`<Key>`)
	xmlEscape(buf, key)
	buf.WriteString(`</Key>`)
	buf.WriteString(`<LastModified>`)
	// ⚡ Bolt: Eliminate string allocation in formatLastModified by using AppendFormat with a stack-allocated buffer to write directly into the XML builder.
	t := time.Unix(0, file.ModTime).UTC()
	buf.Write(t.AppendFormat(timeBuf, "2006-01-02T15:04:05.000Z"))
	buf.WriteString(`</LastModified>`)
	buf.WriteString(`<ETag>"`)
	xmlEscape(buf, file.Hash)
	buf.WriteString(`"</ETag>`)
	if fetchOwner {
		buf.WriteString(`<Owner>`)
		buf.WriteString(`<ID>momo</ID>`)
		buf.WriteString(`<DisplayName>momo</DisplayName>`)
		buf.WriteString(`</Owner>`)
	}
	buf.WriteString(`<Size>`)
	buf.Write(strconv.AppendInt(intBuf, file.Size, 10))
	buf.WriteString(`</Size>`)
	buf.WriteString(`<StorageClass>STANDARD</StorageClass>`)
	buf.WriteString(`</Contents>`)
}

func writeListV2CommonPrefixes(buf *bytes.Buffer, commonPrefixes map[string]struct{}) {
	// Emit CommonPrefixes in stable (sorted) order for reproducible output.
	sortedPrefixes := make([]string, 0, len(commonPrefixes))
	for cp := range commonPrefixes {
		sortedPrefixes = append(sortedPrefixes, cp)
	}
	sort.Strings(sortedPrefixes)
	for _, cp := range sortedPrefixes {
		buf.WriteString(`<CommonPrefixes>`)
		buf.WriteString(`<Prefix>`)
		xmlEscape(buf, cp)
		buf.WriteString(`</Prefix>`)
		buf.WriteString(`</CommonPrefixes>`)
	}
}

func writeListV2Footer(buf *bytes.Buffer, intBuf []byte, truncated bool, keyCount int, lastKind byte, lastToken string) string {
	buf.WriteString(`<IsTruncated>`)
	if truncated {
		buf.WriteString(`true`)
	} else {
		buf.WriteString(`false`)
	}
	buf.WriteString(`</IsTruncated>`)
	buf.WriteString(`<KeyCount>`)
	buf.Write(strconv.AppendInt(intBuf, int64(keyCount), 10))
	buf.WriteString(`</KeyCount>`)
	if !truncated || lastToken == "" {
		buf.WriteString(`</ListBucketResult>`)
		return ""
	}
	nextToken := encodeContinuationToken(lastKind, lastToken)
	buf.WriteString(`<NextContinuationToken>`)
	xmlEscape(buf, nextToken)
	buf.WriteString(`</NextContinuationToken>`)
	buf.WriteString(`</ListBucketResult>`)
	return nextToken
}

// ⚡ Bolt: Optimize XML escaping by replacing strings.IndexAny with a direct boolean
// array lookup. This avoids the overhead of repeated strings.IndexAny function calls,
// significantly improving performance when escaping strings with special characters.
func xmlEscape(buf *bytes.Buffer, s string) {
	escapeBytes := [256]bool{
		'&':  true,
		'<':  true,
		'>':  true,
		'"':  true,
		'\'': true,
	}

	last := 0
	for i := 0; i < len(s); i++ {
		if escapeBytes[s[i]] {
			buf.WriteString(s[last:i])
			switch s[i] {
			case '&':
				buf.WriteString("&amp;")
			case '<':
				buf.WriteString("&lt;")
			case '>':
				buf.WriteString("&gt;")
			case '"':
				buf.WriteString("&quot;")
			case '\'':
				buf.WriteString("&apos;")
			}
			last = i + 1
		}
	}
	buf.WriteString(s[last:])
}

// s3ErrorCode maps an HTTP status to the S3 XML error Code used in error bodies.
// https://docs.aws.amazon.com/AmazonS3/latest/API/ErrorResponses.html
func s3ErrorCode(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "InvalidArgument"
	case http.StatusForbidden:
		return "AccessDenied"
	case http.StatusNotFound:
		return "NoSuchKey"
	case http.StatusMethodNotAllowed:
		return "MethodNotAllowed"
	case http.StatusConflict:
		return "BucketNotEmpty"
	case http.StatusRequestEntityTooLarge:
		return "EntityTooLarge"
	case http.StatusUnsupportedMediaType:
		return "InvalidRequest"
	case http.StatusInternalServerError:
		return "InternalError"
	case http.StatusServiceUnavailable:
		return "ServiceUnavailable"
	case http.StatusInsufficientStorage:
		return "InsufficientStorage"
	default:
		return "InternalError"
	}
}

// writeS3Error writes an S3-compliant XML <Error> response body with the given
// HTTP status, Code, Message, and optional Resource (bucket/key), followed by a
// Content-Type: application/xml header and Content-Length matching the body.
// It returns the number of bytes written. Callers set the write deadline first.
// s3standardHeaders lists the standard S3 object headers captured on PUT and
// echoed on GET/HEAD (AWS S3 semantics). x-amz-meta-* user headers are captured
// separately. x-amz-server-side-encryption is only ever present here with the
// value AES256 (validateSSEHeaders rejects everything else before capture).
var s3standardHeaders = []string{
	"Content-Type",
	"X-Amz-Tagging",
	"Cache-Control",
	"Content-Disposition",
	s3HeaderContentEncoding,
	"Expires",
	"X-Amz-Server-Side-Encryption",
}

// Supported S3 checksum algorithms (issue #820, Tier P2). Values are stored
// lowercase; S3 header names are case-insensitive on the wire.
const (
	checksumAlgoCRC32c    = "crc32c"
	checksumAlgoCRC64NVME = "crc64nvme"
	checksumAlgoCRC32     = "crc32"
	checksumAlgoSHA1      = "sha1"
	checksumAlgoSHA256    = "sha256"
)

// isSupportedChecksum reports whether algo (lowercase) is a supported checksum.
func isSupportedChecksum(algo string) bool {
	switch algo {
	case checksumAlgoCRC32c, checksumAlgoCRC32, checksumAlgoCRC64NVME, checksumAlgoSHA1, checksumAlgoSHA256:
		return true
	default:
		return false
	}
}

// checksumRequestHeaders pairs each normalized checksum algorithm with its
// canonical request header. The literals are pre-canonicalized on purpose:
// http.Header.Get canonicalizes its argument, and building the name per request
// ("x-amz-checksum-"+algo) allocated a string for every checksum header probed
// (⚡ Bolt, issue #1274).
var checksumRequestHeaders = []struct {
	algo   string
	header string
}{
	{checksumAlgoCRC32c, "X-Amz-Checksum-Crc32c"},
	{checksumAlgoCRC64NVME, "X-Amz-Checksum-Crc64nvme"},
	{checksumAlgoCRC32, "X-Amz-Checksum-Crc32"},
	{checksumAlgoSHA1, "X-Amz-Checksum-Sha1"},
	{checksumAlgoSHA256, "X-Amz-Checksum-Sha256"},
}

// checksumHeaderFor returns the lowercase S3 response header for algo, e.g.
// "x-amz-checksum-sha256".
func checksumHeaderFor(algo string) string {
	return s3ChecksumHeaderPrefix + algo
}

// normalizeChecksumAlgorithm lowercases and validates a checksum algorithm from
// a request header (e.g. "SHA256" -> "sha256"); returns "" when unsupported.
func normalizeChecksumAlgorithm(algo string) string {
	algo = strings.ToLower(strings.TrimSpace(algo))
	if !isSupportedChecksum(algo) {
		return ""
	}
	return algo
}

// newChecksumHasher returns a fresh digest for the given normalized algorithm.
// newChecksumHasher delegates to the protocol-agnostic common.ChecksumHasher
// (issue #903) so the digest factory is shared by the S3 adapter and the core
// ingest verifier instead of being duplicated.
func newChecksumHasher(algo string) hash.Hash {
	return common.ChecksumHasher(algo)
}

// parseChecksum resolves the checksum algorithm and optional expected value from
// a request. It returns (algo, expected, err): algo is "" when no checksum was
// requested; expected is the base64 value when the client supplied one, else ""
// (compute-only). An unsupported or conflicting algorithm returns a descriptive
// error so the caller sends a deterministic 400 InvalidRequest.
func parseChecksum(req *http.Request) (algo, expected string, err error) {
	matched := ""
	for _, h := range checksumRequestHeaders {
		if v := req.Header.Get(h.header); v != "" {
			matched = h.algo
			expected = v
			break
		}
	}
	if explicit := req.Header.Get("X-Amz-Checksum-Algorithm"); explicit != "" {
		e := normalizeChecksumAlgorithm(explicit)
		if e == "" {
			return "", "", fmt.Errorf("unsupported checksum algorithm %q", explicit)
		}
		if matched != "" && matched != e {
			return "", "", fmt.Errorf("conflicting checksum algorithm %q vs %q", explicit, matched)
		}
		return e, expected, nil
	}
	return matched, expected, nil
}

// sanitizeS3HeaderValue bounds and strips CR/LF from a header value to prevent
// HTTP response splitting and oversized metadata (Rule 24).
func sanitizeS3HeaderValue(v string) string {
	if len(v) > 1024 {
		v = v[:1024]
	}
	v = common.ReplaceCRLF(v)
	return strings.TrimSpace(v)
}

// collectS3Headers captures S3 object metadata from a PUT request: the standard
// headers plus every x-amz-meta-* user header. Keys are stored canonicalized
// (lowercase); appendS3MetaHeaders emits them back on GET/HEAD.
func collectS3Headers(req *http.Request) map[string]string {
	var headers map[string]string
	for _, h := range s3standardHeaders {
		if v := req.Header.Get(h); v != "" {
			setS3Header(&headers, strings.ToLower(h), v)
		}
	}
	collectChecksumS3Headers(req, &headers)
	collectMetaS3Headers(req, &headers)
	return headers
}

func setS3Header(headers *map[string]string, key, value string) {
	value = sanitizeS3HeaderValue(value)
	if value == "" {
		return
	}
	if *headers == nil {
		*headers = make(map[string]string)
	}
	(*headers)[key] = value
}

// Issue #820 (Tier P2) / #903: capture integrity checksum headers so a
// supplied checksum is persisted at rest and echoed on GET/HEAD, and the
// algorithm marker is recorded so the centralized verifier
// (ChecksumExpectations) can derive value+algorithm. The marker is set from
// an explicit X-Amz-Checksum-Algorithm if present, else inferred from which
// x-amz-checksum-<algo> value header was supplied.
func collectChecksumS3Headers(req *http.Request, headers *map[string]string) {
	seenAlgo := ""
	for _, h := range checksumRequestHeaders {
		if v := req.Header.Get(h.header); v != "" {
			setS3Header(headers, checksumHeaderFor(h.algo), v)
			if seenAlgo == "" {
				seenAlgo = h.algo
			}
		}
	}
	if v := req.Header.Get("X-Amz-Checksum-Algorithm"); v != "" {
		if norm := normalizeChecksumAlgorithm(v); norm != "" {
			seenAlgo = norm
		}
	}
	if seenAlgo != "" {
		setS3Header(headers, s3HeaderChecksumAlgo, seenAlgo)
	}
}

func collectMetaS3Headers(req *http.Request, headers *map[string]string) {
	for name, values := range req.Header {
		if !strings.HasPrefix(name, "X-Amz-Meta-") {
			continue
		}
		key := "x-amz-meta-" + strings.ToLower(strings.TrimPrefix(name, "X-Amz-Meta-"))
		for _, v := range values {
			setS3Header(headers, key, v)
		}
	}
}

// sseHonestBoundary guides clients on momo's real security model so the emit
// responses below are helpful rather than terse. momo guarantees AES-256-GCM at
// rest for every object when encryption_enabled (EncryptedBlobStore); it has NO
// AWS KMS integration and never stores a customer-provided key. Rejecting
// SSE-C/SSE-KMS is the honest posture (issue #776/#820 P1): fakely accepting
// them would claim a guarantee momo cannot provide, which is what enterprises
// must never silently get.
const sseHonestBoundary = " Objects ARE encrypted at rest with momo AES-256-GCM when encryption_enabled; use SSE-S3 (x-amz-server-side-encryption: AES256) or client-side encryption."

// validateSSEHeaders enforces momo's honest SSE boundary (issue #776, #820 P1).
// The gateway honors the AWS S3 SSE contract at the surface: AES256 is accepted
// (momo encrypts objects at rest with its own AES-256-GCM envelope) and echoed
// on GET/HEAD; SSE-C customer keys and SSE-KMS are rejected with clear errors
// that state momo's real guarantee rather than silently accepting them. No
// customer-provided key is ever stored. On rejection the S3 error is written to
// the connection and a POSIX-mapped error returned.
func (m *S3Communicator) validateSSEHeaders(req *http.Request) error {
	// SSE-C: customer-provided keys are never accepted nor stored.
	for _, h := range []string{
		"X-Amz-Server-Side-Encryption-Customer-Algorithm",
		"X-Amz-Server-Side-Encryption-Customer-Key",
		"X-Amz-Server-Side-Encryption-Customer-Key-MD5",
	} {
		if req.Header.Get(h) != "" {
			m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			writeS3Error(m.conn, http.StatusBadRequest, "InvalidRequest",
				"Server-side encryption with customer-provided keys (SSE-C) is not supported."+sseHonestBoundary, "")
			return fmt.Errorf("SSE-C request rejected: %w", syscall.EINVAL)
		}
	}

	sse := req.Header.Get("X-Amz-Server-Side-Encryption")
	switch {
	case sse == "" && req.Header.Get("X-Amz-Server-Side-Encryption-Aws-Kms-Key-Id") == "":
		// No SSE requested: nothing to honor or echo.
		return nil
	case strings.EqualFold(sse, "aws:kms") || req.Header.Get("X-Amz-Server-Side-Encryption-Aws-Kms-Key-Id") != "":
		m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		writeS3Error(m.conn, http.StatusNotImplemented, "NotImplemented",
			"Server-side encryption with AWS KMS (aws:kms) is not supported — momo has no AWS KMS integration."+sseHonestBoundary, "")
		return fmt.Errorf("SSE-KMS request rejected: %w", syscall.ENOTSUP)
	case strings.EqualFold(sse, "AES256"):
		// Accepted: captured by collectS3Headers and echoed on GET/HEAD.
		return nil
	default:
		m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		writeS3Error(m.conn, http.StatusBadRequest, "InvalidArgument",
			fmt.Sprintf("Unsupported server-side encryption algorithm %q.%s", sse, sseHonestBoundary), "")
		return fmt.Errorf("unsupported SSE algorithm %q: %w", sse, syscall.EINVAL)
	}
}

// headerKeysWithout returns the sorted header keys, excluding content-type
// (emitted explicitly with the resolved value).
func headerKeysWithout(headers map[string]string, exclude string) []string {
	keys := make([]string, 0, len(headers))
	for k := range headers {
		if k != exclude {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// isCompositeChecksum reports whether an S3 checksum value is a composite
// (multipart) checksum. S3 writes those with a "-<partCount>" suffix, and they
// are a checksum of the part checksums, so they can never validate against the
// whole object. Echoing one makes a client abort the download.
func isCompositeChecksum(v string) bool {
	idx := strings.LastIndexByte(v, '-')
	if idx <= 0 || idx == len(v)-1 {
		return false
	}
	for _, c := range v[idx+1:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// checksumModeEnabled reports whether the request asked for checksum headers
// (x-amz-checksum-mode: ENABLED).
func checksumModeEnabled(req *http.Request) bool {
	return strings.EqualFold(req.Header.Get("X-Amz-Checksum-Mode"), "ENABLED")
}

// appendS3MetaHeaders appends Content-Type plus any preserved S3 metadata
// header lines to the response buffer. contentType defaults to
// application/octet-stream when the object carries no stored Content-Type.
func appendS3MetaHeaders(b []byte, headers map[string]string, contentType string, withChecksums bool) []byte {
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	b = append(b, "Content-Type: "...)
	b = append(b, contentType...)
	b = append(b, "\r\n"...)
	for _, k := range headerKeysWithout(headers, s3HeaderContentType) {
		v := headers[k]
		// Checksums are a checksum-mode response header: S3 returns them only
		// when the request asked with x-amz-checksum-mode: ENABLED. Echoing them
		// unsolicited makes a client validate a value it did not request, which
		// fails for multipart objects whose stored checksum is composite
		// ("response checksum header does not match calculated checksum").
		if !withChecksums && strings.HasPrefix(k, s3ChecksumHeaderPrefix) {
			continue
		}
		// A composite checksum describes the parts, not the object: answering
		// with it would make the client fail validation (#1354).
		if strings.HasPrefix(k, s3ChecksumHeaderPrefix) && isCompositeChecksum(v) {
			continue
		}
		if v != "" {
			b = append(b, k...)
			b = append(b, ": "...)
			b = append(b, v...)
			b = append(b, "\r\n"...)
		}
	}
	return b
}

// storedS3Meta retrieves the S3 object headers persisted at rest for key, or
// nil when the store does not support S3 metadata or none was recorded.
func (m *S3Communicator) storedS3Meta(key string) map[string]string {
	sm, ok := m.store.(interface {
		GetS3Meta(string) map[string]string
	})
	if !ok {
		return nil
	}
	return sm.GetS3Meta(key)
}

// persistS3Checksum merges a computed S3 checksum into the object's persisted
// metadata at rest so GET/HEAD echo it (issue #820, Tier P2). It preserves any
// existing S3 metadata and uses the optional store PutS3Meta interface; it is a
// no-op when storage does not support S3 metadata.
func (m *S3Communicator) persistS3Checksum(key, hdr, value, algo string) {
	ps, ok := m.store.(interface {
		PutS3Meta(string, map[string]string) error
	})
	if !ok {
		return
	}
	headers := map[string]string{hdr: value, s3HeaderChecksumAlgo: algo}
	if existing := m.storedS3Meta(key); existing != nil {
		for k, v := range existing {
			if _, dup := headers[k]; !dup {
				headers[k] = v
			}
		}
	}
	if err := ps.PutS3Meta(key, headers); err != nil {
		log.Printf("AUDIT: Error persisting S3 checksum for %s: %v", common.SanitizeLog(key), common.SanitizeLog(err.Error()))
	}
}

// handleCopyObject implements S3 CopyObject (PUT with x-amz-copy-source):
// the destination key becomes a new namespace alias via store.Get -> store.Put
// (CAS dedup at the storage layer), preserving the source's S3 metadata, and
// answers with CopyObjectResult XML. Handled entirely within HandshakeServer.
// aliasCopy stores the source bytes under the destination key and carries the
// source's S3 object metadata onto the new alias (issue #772). Returns the source
// metadata for the response.
func (m *S3Communicator) aliasCopy(key, srcKey string, rc io.Reader) (common.FileMetadata, error) {
	srcMeta, gerr := m.store.GetMeta(srcKey)
	if gerr != nil {
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, _ = writeS3Error(m.conn, http.StatusInternalServerError, "InternalError", s3MsgInternalError, srcKey)
		return common.FileMetadata{}, fmt.Errorf("failed to read source metadata %q: %w", srcKey, gerr)
	}

	// store.Put with the source blob: content-augmented CAS dedups under the
	// existing hash and creates the destination namespace alias.
	if err := m.store.Put(key, srcMeta.Hash, srcMeta.Size, "", rc); err != nil {
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if errors.Is(err, syscall.ENOSPC) {
			_, _ = writeS3Error(m.conn, http.StatusInsufficientStorage, "InsufficientStorage", s3MsgInsufficientStorage, key)
			return srcMeta, fmt.Errorf("failed to copy file %q: %w", key, err)
		}
		_, _ = writeS3Error(m.conn, http.StatusInternalServerError, "InternalError", s3MsgInternalError, key)
		return srcMeta, fmt.Errorf("failed to copy file %q: %w", key, err)
	}

	if srcHeaders := m.storedS3Meta(srcKey); len(srcHeaders) > 0 {
		if ps, ok := m.store.(interface {
			PutS3Meta(string, map[string]string) error
		}); ok {
			if pErr := ps.PutS3Meta(key, srcHeaders); pErr != nil {
				log.Printf("AUDIT: Error persisting S3 metadata for copy %s: %v", common.SanitizeLog(key), common.SanitizeLog(pErr.Error()))
			}
		}
	}
	return srcMeta, nil
}

// copySourceTarget resolves an X-Amz-Copy-Source value to the source object key,
// writing the S3 error and returning ok=false when it is invalid. CopyObject and
// UploadPartCopy share it so the two cannot drift.
func (m *S3Communicator) copySourceTarget(copySource, destKey string) (srcKey string, ok bool) {
	srcPath := copySource
	if decoded, decErr := url.PathUnescape(copySource); decErr == nil {
		srcPath = decoded
	}
	srcPath = strings.TrimPrefix(srcPath, "/")
	if srcPath == "" || strings.Contains(srcPath, "..") || strings.Contains(srcPath, "\\") {
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, _ = writeS3Error(m.conn, http.StatusBadRequest, "InvalidArgument", "Invalid copy source.", copySource)
		return "", false
	}

	// In bucket mode the first segment is the source bucket; in legacy flat mode
	// it is ignored (consistent with GET/HEAD use of the destination key).
	srcBucket := srcPath
	if idx := strings.IndexByte(srcPath, '/'); idx >= 0 {
		srcBucket = srcPath[:idx]
		srcKey = srcPath[idx+1:]
	} else if m.configuredBucket == "" {
		srcKey = srcPath
	}

	if m.configuredBucket != "" && !m.validBucket(srcBucket) {
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, _ = writeS3Error(m.conn, http.StatusNotFound, "NoSuchBucket", s3MsgNoSuchBucket, srcBucket)
		return "", false
	}
	if srcKey == "" {
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, _ = writeS3Error(m.conn, http.StatusBadRequest, "InvalidArgument", "Invalid copy source.", destKey)
		return "", false
	}
	return srcKey, true
}

// fetchCopySource opens a copy source object, answering the S3 error and
// returning ok=false when it cannot be read. Shared by CopyObject and
// UploadPartCopy so the two report failures identically.
func (m *S3Communicator) fetchCopySource(srcKey string) (rc io.ReadCloser, size int64, ok bool) {
	if m.store == nil {
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, _ = writeS3Error(m.conn, http.StatusInternalServerError, "InternalError", s3MsgStoreNotReady, "")
		return nil, 0, false
	}
	rc, meta, err := m.store.Get(srcKey)
	if err != nil {
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		// errors.Is, because a backend may wrap ENOENT (the previous `==`
		// comparison turned a missing object into a 500).
		if errors.Is(err, syscall.ENOENT) || os.IsNotExist(err) {
			_, _ = writeS3Error(m.conn, http.StatusNotFound, "NoSuchKey", "The specified source key does not exist.", srcKey)
			return nil, 0, false
		}
		_, _ = writeS3Error(m.conn, http.StatusInternalServerError, "InternalError", s3MsgInternalError, srcKey)
		return nil, 0, false
	}
	return rc, meta.Size, true
}

// handleUploadPartCopy implements PUT ?uploadId&partNumber with an
// X-Amz-Copy-Source header: the source object's bytes become one part of an
// existing multipart upload, without the client carrying them (issue #1365).
func (m *S3Communicator) handleUploadPartCopy(req *http.Request, bucket, key, copySource string) (requestedMode int, timestamp int64, err error) {
	defer common.RecoverErrClose("S3 handleUploadPartCopy", &err, m.conn)

	q := req.URL.Query()
	uploadID := q.Get("uploadId")
	partNumber, perr := strconv.Atoi(q.Get("partNumber"))
	if perr != nil || partNumber < 1 {
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, _ = writeS3Error(m.conn, http.StatusBadRequest, "InvalidArgument", "Part number must be a positive integer.", "")
		return 0, 0, fmt.Errorf("invalid part number %q: %w", q.Get("partNumber"), syscall.EINVAL)
	}

	muUploads.Lock()
	up, ok := uploads[uploadID]
	muUploads.Unlock()
	if !ok || up.bucket != bucket || up.key != key {
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, _ = writeS3Error(m.conn, http.StatusNotFound, "NoSuchUpload", s3MsgNoSuchUpload, "")
		return 0, 0, ErrRequestHandled
	}

	srcKey, ok := m.copySourceTarget(copySource, key)
	if !ok {
		return 0, 0, ErrRequestHandled
	}
	rc, srcSize, ok := m.fetchCopySource(srcKey)
	if !ok {
		return 0, 0, ErrRequestHandled
	}
	defer func() { _ = rc.Close() }()

	// x-amz-copy-source-range is inclusive on both ends, unlike a normal Range.
	start, length, rerr := parseCopySourceRange(req.Header.Get("X-Amz-Copy-Source-Range"), srcSize)
	if rerr != nil {
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, _ = writeS3Error(m.conn, http.StatusRequestedRangeNotSatisfiable, "InvalidRange",
			"The x-amz-copy-source-range value cannot be satisfied.", srcKey)
		return 0, 0, fmt.Errorf("upload part copy range: %w", syscall.EINVAL)
	}
	body := io.Reader(rc)
	if start > 0 || length != srcSize {
		if _, serr := io.CopyN(io.Discard, rc, start); serr != nil && start > 0 {
			_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			_, _ = writeS3Error(m.conn, http.StatusInternalServerError, "InternalError", s3MsgInternalError, srcKey)
			return 0, 0, fmt.Errorf("upload part copy skip: %w", serr)
		}
		body = io.LimitReader(rc, length)
	}

	dir, derr := m.partSpillDir(up)
	if derr != nil {
		return 0, 0, derr
	}
	partPath := filepath.Join(dir, strconv.Itoa(partNumber)+".part")
	etag, size, werr := spoolReader(body, partPath)
	if werr != nil {
		_ = os.Remove(partPath)
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, _ = writeS3Error(m.conn, http.StatusInternalServerError, "InternalError", "Failed to allocate part storage.", "")
		return 0, 0, werr
	}

	up.mu.Lock()
	up.parts = append(up.parts, multipartPart{partNumber: partNumber, etag: etag, size: size, path: partPath})
	up.mu.Unlock()
	// Issue #1371: make the session survive a restart. Written after the part
	// file is in place so the manifest never advertises bytes we do not have.
	if uploadID != "" {
		writeManifest(uploadID, up)
	}

	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	buf.WriteString(`<CopyPartResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`)
	writeXMLString(&buf, "ETag", `"`+etag+`"`)
	writeXMLString(&buf, "LastModified", time.Now().UTC().Format(http.TimeFormat))
	buf.WriteString(`</CopyPartResult>`)

	_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, _ = writeXMLResponse(m.conn, buf.Bytes())
	return 0, 0, ErrRequestHandled
}

// partSpillDir returns the upload's spill directory, creating it on first use.
func (m *S3Communicator) partSpillDir(up *multipartUpload) (string, error) {
	up.mu.Lock()
	defer up.mu.Unlock()
	if up.spillDir != "" {
		return up.spillDir, nil
	}
	dir, err := createMultipartSpillDir()
	if err != nil {
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, _ = writeS3Error(m.conn, http.StatusInternalServerError, "InternalError", s3MsgPartStorageFailure, "")
		return "", fmt.Errorf("create multipart spill dir: %w", syscall.EIO)
	}
	up.spillDir = dir
	return dir, nil
}

// spoolReader streams r into path, returning the SHA-256 hex ETag and byte count.
func spoolReader(r io.Reader, path string) (etag string, size int64, err error) {
	f, cerr := os.Create(path)
	if cerr != nil {
		return "", 0, fmt.Errorf("create part spill: %w", syscall.EIO)
	}
	hasher := sha256.New()
	written, werr := io.Copy(io.MultiWriter(f, hasher), r)
	if clErr := f.Close(); clErr != nil && werr == nil {
		werr = clErr
	}
	if werr != nil {
		return "", 0, fmt.Errorf("write part spill: %w", syscall.EIO)
	}
	return hex.EncodeToString(hasher.Sum(nil)), written, nil
}

// parseCopySourceRange parses an inclusive x-amz-copy-source-range value against
// the source size. An empty header means the whole object. It also enforces S3's
// 5-byte minimum for a copied part range.
func parseCopySourceRange(value string, size int64) (start, length int64, err error) {
	if value == "" {
		return 0, size, nil
	}
	spec := strings.TrimSpace(value)
	if !strings.HasPrefix(spec, s3CopyRangePrefix) {
		return 0, 0, fmt.Errorf("range must start with %s: %w", s3CopyRangePrefix, syscall.EINVAL)
	}
	span := strings.TrimPrefix(spec, s3CopyRangePrefix)
	first, last, found := strings.Cut(span, "-")
	if !found || first == "" || last == "" {
		return 0, 0, fmt.Errorf("range must be %sstart-end: %w", s3CopyRangePrefix, syscall.EINVAL)
	}
	start, serr := strconv.ParseInt(strings.TrimSpace(first), 10, 64)
	if serr != nil || start < 0 {
		return 0, 0, fmt.Errorf("invalid range start %q: %w", first, syscall.EINVAL)
	}
	end, eerr := strconv.ParseInt(strings.TrimSpace(last), 10, 64)
	if eerr != nil || end < start || end >= size {
		return 0, 0, fmt.Errorf("invalid range end %q: %w", last, syscall.EINVAL)
	}
	length = end - start + 1
	if length < 5 {
		return 0, 0, fmt.Errorf("a copied part range must be at least 5 bytes: %w", syscall.EINVAL)
	}
	return start, length, nil
}

func (m *S3Communicator) handleCopyObject(bucket, key, copySource string) (int, int64, error) {
	// Destination bucket and key validation (mirrors the single-DELETE path).
	if !m.validBucket(bucket) {
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, _ = writeS3Error(m.conn, http.StatusNotFound, "NoSuchBucket", s3MsgNoSuchBucket, bucket)
		return 0, 0, ErrRequestHandled
	}
	if key == "" {
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, _ = writeS3Error(m.conn, http.StatusBadRequest, "InvalidArgument", "Copy source must have a destination object key.", "")
		return 0, 0, ErrRequestHandled
	}

	srcKey, ok := m.copySourceTarget(copySource, key)
	if !ok {
		return 0, 0, ErrRequestHandled
	}

	rc, _, ok := m.fetchCopySource(srcKey)
	if !ok {
		return 0, 0, ErrRequestHandled
	}
	defer func() { _ = rc.Close() }()

	srcMeta, err := m.aliasCopy(key, srcKey, rc)
	if err != nil {
		return 0, 0, err
	}

	xmlBytes := FormatCopyObjectResultXML(srcMeta.Hash, srcMeta.ModTime)
	_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, werr := writeXMLResponse(m.conn, xmlBytes); werr != nil {
		return 0, 0, werr
	}
	return 0, 0, ErrRequestHandled
}

// maxDeleteBodyBytes bounds the DeleteObjects XML payload to prevent XML DoS
// (Rule 24). maxDeleteKeys bounds the per-request object count (AWS limit is 1000).
const (
	maxDeleteBodyBytes = 1 << 20
	maxDeleteKeys      = 1000
)

type s3DeleteObject struct {
	Key string `xml:"Key"`
}

type s3DeletePayload struct {
	Object []s3DeleteObject `xml:"Object"`
}

type s3DeleteError struct {
	Key     string
	Code    string
	Message string
}

// parseDeleteObjectsBody parses an AWS DeleteObjects <Delete> XML payload into
// its keys, capping the number of keys to prevent XML DoS.
func parseDeleteObjectsBody(body []byte) ([]string, error) {
	var payload s3DeletePayload
	if err := xml.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	if len(payload.Object) > maxDeleteKeys {
		return nil, fmt.Errorf("DeleteObjects count %d exceeds limit %d: %w", len(payload.Object), maxDeleteKeys, syscall.E2BIG)
	}
	keys := make([]string, 0, len(payload.Object))
	for _, o := range payload.Object {
		if k := strings.TrimSpace(o.Key); k != "" {
			keys = append(keys, k)
		}
	}
	return keys, nil
}

// handleBatchDelete implements S3 DeleteObjects (POST /{bucket}?delete): each
// key goes through the single-DELETE path (lease -> store.Delete -> scatter-gather)
// and the per-key results are aggregated into DeleteResult XML (AWS returns 200
// even when keys are missing). No momo framing is emitted for the batch itself.
func (m *S3Communicator) handleBatchDelete(bucket string, req *http.Request) (int, int64, error) {
	keys, err := m.readBatchDeleteKeys(bucket, req)
	if err != nil {
		return 0, 0, ErrRequestHandled
	}

	deleted := make([]string, 0, len(keys))
	var errs []s3DeleteError
	var release []func()
	defer func() {
		for _, rel := range release {
			if rel != nil {
				rel()
			}
		}
	}()
	for _, k := range keys {
		ok, delErr, rel := m.deleteBatchKey(bucket, k)
		if rel != nil {
			release = append(release, rel)
		}
		if delErr != nil {
			errs = append(errs, *delErr)
			continue
		}
		if ok {
			deleted = append(deleted, k)
		}
	}
	if m.metricsHook != nil {
		m.metricsHook.IncDeletes()
	}

	xmlBytes := FormatDeleteObjectsResultXML(deleted, errs)
	_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, werr := writeXMLResponse(m.conn, xmlBytes); werr != nil {
		return 0, 0, werr
	}
	return 0, 0, ErrRequestHandled
}

func (m *S3Communicator) readBatchDeleteKeys(bucket string, req *http.Request) ([]string, error) {
	if !m.validBucket(bucket) {
		m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, _ = writeS3Error(m.conn, http.StatusNotFound, "NoSuchBucket", s3MsgNoSuchBucket, bucket)
		return nil, ErrRequestHandled
	}
	body, err := io.ReadAll(io.LimitReader(req.Body, maxDeleteBodyBytes+1))
	if err != nil {
		m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		writeS3Error(m.conn, http.StatusBadRequest, "InvalidRequest", "Error parsing request body:", "")
		return nil, ErrRequestHandled
	}
	req.Body.Close()
	if len(body) > maxDeleteBodyBytes {
		m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		writeS3Error(m.conn, http.StatusBadRequest, "MalformedXML", "The request body is too large.", "")
		return nil, ErrRequestHandled
	}
	keys, err := parseDeleteObjectsBody(body)
	if err != nil {
		m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		writeS3Error(m.conn, http.StatusBadRequest, "MalformedXML", "The XML you provided was not well-formed or did not validate against our published schema.", "")
		return nil, ErrRequestHandled
	}
	return keys, nil
}

func (m *S3Communicator) deleteBatchKey(bucket, k string) (bool, *s3DeleteError, func()) {
	if strings.Contains(k, "..") || strings.Contains(k, "\\") {
		return false, &s3DeleteError{Key: k, Code: "InvalidArgument", Message: "Invalid key."}, nil
	}
	// R5 phase 4: time per-key delete only when histograms are armed.
	var delStart time.Time
	if lr, ok := m.metricsHook.(LatencyRecorder); ok && lr.LatencyEnabled() {
		delStart = time.Now()
	}
	releaseLease, err := m.acquireDeleteLease(k)
	if err != nil {
		return false, &s3DeleteError{Key: k, Code: "ServiceUnavailable", Message: "The request could not be completed because the resource is locked by another request."}, nil
	}
	if delErr := m.store.Delete(k); delErr != nil {
		return false, &s3DeleteError{Key: k, Code: "InternalError", Message: s3MsgInternalError}, releaseLease
	}
	if m.deletePropagator != nil {
		if pErr := m.deletePropagator.PropagateDelete(k, 5*time.Second); pErr != nil {
			log.Printf("P2P delete propagation for %s partially failed: %v", common.SanitizeLog(k), common.SanitizeLog(pErr.Error()))
		}
	}
	// R10 Phase 3 (#938): fire ObjectRemoved notifications per deleted key.
	m.dispatchNotification(bucket, k, "", storage.EventObjectRemovedDelete)
	if !delStart.IsZero() {
		if lr, ok := m.metricsHook.(LatencyRecorder); ok {
			lr.RecordRequestLatency("delete", time.Since(delStart))
		}
	}
	return true, nil, releaseLease
}

// deleteLeaseDuration returns the configured S3 delete lease duration,
// defaulting to 10s (#1636).
func (m *S3Communicator) deleteLeaseDuration() time.Duration {
	if m.deleteLeaseTimeout > 0 {
		return m.deleteLeaseTimeout
	}
	return 10 * time.Second
}

func (m *S3Communicator) acquireDeleteLease(k string) (func(), error) {
	if m.leaseAcquirer == nil {
		return nil, nil
	}
	if err := m.leaseAcquirer.AcquireLease(k, m.deleteLeaseDuration()); err != nil {
		return nil, err
	}
	return func() { _ = m.leaseAcquirer.ReleaseLease(k) }, nil
}

// FormatCopyObjectResultXML constructs the S3 CopyObject Success result body.
func FormatCopyObjectResultXML(etag string, modTime int64) []byte {
	var buf bytes.Buffer
	var timeBuf [32]byte
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?><CopyObjectResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><ETag>"`)
	xmlEscape(&buf, etag)
	buf.WriteString(`"</ETag><LastModified>`)
	// ⚡ Bolt: Eliminate string allocation in formatLastModified by using AppendFormat with a stack-allocated buffer to write directly into the XML builder.
	t := time.Unix(0, modTime).UTC()
	buf.Write(t.AppendFormat(timeBuf[:0], "2006-01-02T15:04:05.000Z"))
	buf.WriteString(`</LastModified></CopyObjectResult>`)
	return buf.Bytes()
}

// FormatDeleteObjectsResultXML constructs the S3 DeleteObjects (DeleteResult)
// response listing per-key Deleted and Error entries.
func FormatDeleteObjectsResultXML(deleted []string, errs []s3DeleteError) []byte {
	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?><DeleteResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`)
	for _, k := range deleted {
		buf.WriteString(`<Deleted><Key>`)
		xmlEscape(&buf, k)
		buf.WriteString(`</Key></Deleted>`)
	}
	for _, e := range errs {
		buf.WriteString(`<Error><Key>`)
		xmlEscape(&buf, e.Key)
		buf.WriteString(`</Key><Code>`)
		xmlEscape(&buf, e.Code)
		buf.WriteString(`</Code><Message>`)
		xmlEscape(&buf, e.Message)
		buf.WriteString(`</Message></Error>`)
	}
	buf.WriteString(`</DeleteResult>`)
	return buf.Bytes()
}

// parseS3Range parses a single AWS S3 Range header value (e.g. "bytes=0-9",
// "bytes=100-", "bytes=-500") against the object size and returns the inclusive
// byte span [start,end]. serveRange=true means the caller must answer with
// 206 Partial Content for that span. unsatisfiable=true means the request must
// be answered with 416 (the span cannot be satisfied for the object size).
// Unknown units and multi-range requests (which AWS S3 answers with the full
// object) return serveRange=false, unsatisfiable=false.
func parseS3Range(rangeHeader string, size int64) (start, end int64, serveRange, unsatisfiable bool) {
	hv := strings.TrimSpace(rangeHeader)
	if !strings.HasPrefix(hv, s3CopyRangePrefix) {
		return 0, 0, false, false // unknown unit: ignore the header, 200 full body
	}
	spec := hv[len(s3CopyRangePrefix):]
	// AWS S3 only supports a single range; multi-range requests receive the full object.
	if strings.Contains(spec, ",") {
		return 0, 0, false, false
	}
	// ⚡ Bolt: scan with strings.IndexByte instead of strings.SplitN so parsing Range header allocates zero heap.
	idx := strings.IndexByte(spec, '-')
	if idx < 0 {
		return 0, 0, false, false // malformed: ignore the header
	}
	startStr, endStr := strings.TrimSpace(spec[:idx]), strings.TrimSpace(spec[idx+1:])
	return resolveS3Range(startStr, endStr, size)
}

func parseS3RangeInt(s string) (int64, bool) {
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseInt(s, 10, 63)
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
}

func resolveS3Range(startStr, endStr string, size int64) (start, end int64, serveRange, unsatisfiable bool) {
	switch {
	case startStr == "" && endStr == "":
		return 0, 0, false, true
	case startStr == "":
		return resolveS3SuffixRange(endStr, size)
	case endStr == "":
		return resolveS3OpenRange(startStr, size)
	default:
		return resolveS3ClosedRange(startStr, endStr, size)
	}
}

func resolveS3SuffixRange(endStr string, size int64) (int64, int64, bool, bool) {
	n, ok := parseS3RangeInt(endStr)
	if !ok || n == 0 || size == 0 {
		return 0, 0, false, true
	}
	if n > size {
		n = size
	}
	return size - n, size - 1, true, false
}

func resolveS3OpenRange(startStr string, size int64) (int64, int64, bool, bool) {
	s, ok := parseS3RangeInt(startStr)
	if !ok || size == 0 || s >= size {
		return 0, 0, false, true
	}
	return s, size - 1, true, false
}

func resolveS3ClosedRange(startStr, endStr string, size int64) (int64, int64, bool, bool) {
	s, ok1 := parseS3RangeInt(startStr)
	e, ok2 := parseS3RangeInt(endStr)
	if !ok1 || !ok2 || s >= size || s > e {
		return 0, 0, false, true
	}
	if e >= size {
		e = size - 1
	}
	return s, e, true, false
}

// etagMatches reports whether the comma-separated entity-tag list in header
// matches the given etag (a raw hash without quotes). "*" matches every object.
// Weak comparison prefixes (W/) and surrounding double quotes are tolerated.
func etagMatches(header, etag string) bool {
	// ⚡ Bolt: scan with strings.IndexByte instead of strings.Split so parsing
	// the comma-separated ETag list allocates nothing on this hot path, which
	// runs on every If-Match / If-None-Match conditional request.
	for len(header) > 0 {
		var item string
		if idx := strings.IndexByte(header, ','); idx == -1 {
			item = header
			header = ""
		} else {
			item = header[:idx]
			header = header[idx+1:]
		}

		item = strings.TrimSpace(item)
		if item == "*" {
			return true
		}
		item = strings.TrimPrefix(item, "W/")
		item = strings.TrimSpace(item)
		item = strings.Trim(item, `"`)
		if item == etag {
			return true
		}
	}
	return false
}

// ifRangeMatches reports whether an If-Range header value (an entity-tag or an
// HTTP-date) still matches the object, permitting a 206 Partial Content reply.
func ifRangeMatches(ifRange, etag string, modTime int64) bool {
	val := strings.TrimSpace(ifRange)
	if strings.HasPrefix(val, `"`) || strings.HasPrefix(val, "W/") {
		return etagMatches(val, etag)
	}
	if t, err := http.ParseTime(val); err == nil {
		// The object is fresh when Last-Modified is not after the If-Range date.
		return !time.Unix(0, modTime).After(t)
	}
	return false
}

// writeRangeNotSatisfiable writes a 416 Range Not Satisfiable response with the
// S3 InvalidRange XML error body and a Content-Range: bytes */size header.
func writeRangeNotSatisfiable(w io.Writer, size int64, key string) (int, error) {
	var bodyBuf bytes.Buffer
	bodyBuf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	bodyBuf.WriteString(`<Error><Code>InvalidRange</Code><Message>The requested range cannot be satisfied.</Message><Resource>`)
	xmlEscape(&bodyBuf, key)
	bodyBuf.WriteString(`</Resource></Error>`)

	var hdrBuf [256]byte
	b := hdrBuf[:0]
	b = append(b, "HTTP/1.1 416 Range Not Satisfiable\r\nContent-Type: application/xml\r\nContent-Length: "...)
	b = strconv.AppendInt(b, int64(bodyBuf.Len()), 10)
	b = append(b, "\r\nContent-Range: bytes */"...)
	b = strconv.AppendInt(b, size, 10)
	b = append(b, s3CRLFConnectionClose...)
	if _, err := w.Write(b); err != nil {
		return 0, fmt.Errorf("failed to write 416 headers: %v: %w", err, syscall.EPIPE)
	}
	if _, err := w.Write(bodyBuf.Bytes()); err != nil {
		return 0, fmt.Errorf("failed to write 416 body: %v: %w", err, syscall.EPIPE)
	}
	return len(b) + bodyBuf.Len(), nil
}

func writeS3Error(w io.Writer, status int, code, message, resource string) (int, error) {
	// 🛡️ Sentinel: Bound attacker-controlled message/resource lengths and strip
	// CR/LF to prevent HTTP response splitting and oversized error bodies (Rule 24).
	if len(message) > 512 {
		message = message[:512]
	}
	message = common.ReplaceCRLF(message)
	if len(resource) > 1024 {
		resource = resource[:1024]
	}

	var bodyBuf bytes.Buffer
	bodyBuf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	bodyBuf.WriteString(`<Error>`)
	bodyBuf.WriteString(`<Code>`)
	xmlEscape(&bodyBuf, code)
	bodyBuf.WriteString(`</Code><Message>`)
	xmlEscape(&bodyBuf, message)
	bodyBuf.WriteString(`</Message>`)
	if resource != "" {
		bodyBuf.WriteString(`<Resource>`)
		xmlEscape(&bodyBuf, resource)
		bodyBuf.WriteString(`</Resource>`)
	}
	bodyBuf.WriteString(`</Error>`)

	var hdrBuf [256]byte
	b := hdrBuf[:0]
	b = append(b, "HTTP/1.1 "...)
	b = strconv.AppendInt(b, int64(status), 10)
	b = append(b, " "...)
	b = append(b, http.StatusText(status)...)
	b = append(b, "\r\nContent-Type: application/xml\r\nContent-Length: "...)
	b = strconv.AppendInt(b, int64(bodyBuf.Len()), 10)
	b = append(b, s3CRLFConnectionClose...)

	if _, err := w.Write(b); err != nil {
		return 0, fmt.Errorf("failed to write S3 error headers: %v: %w", err, syscall.EPIPE)
	}
	if _, err := w.Write(bodyBuf.Bytes()); err != nil {
		return 0, fmt.Errorf("failed to write S3 error body: %v: %w", err, syscall.EPIPE)
	}
	return len(b) + bodyBuf.Len(), nil
}

// ─── Multipart Upload Support (issue #764) ─────────────────────────────────

const (
	// s3MsgChecksumMismatch answers a client-supplied checksum that does not
	// match the bytes we hold (single-part and multipart paths).
	s3MsgChecksumMismatch = "The x-amz-checksum-* value you specified did not match the checksum we calculated."
	// s3MsgPartStorageFailure answers a failure to allocate part storage.
	s3MsgPartStorageFailure = "Failed to allocate part storage."
	// s3MsgPartsUnreadable answers a failure to read the spooled parts back.
	s3MsgPartsUnreadable = "Failed to read the uploaded parts."
	// s3MsgRewindFailed answers a failure to rewind a buffered payload.
	s3MsgRewindFailed = "Failed to rewind buffered streaming payload."
	// s3MsgNoSuchUpload answers a multipart request for an unknown session.
	s3MsgNoSuchUpload = "The specified upload does not exist."
	// s3CopyRangePrefix is the unit prefix of an x-amz-copy-source-range value.
	s3CopyRangePrefix = "bytes="
)

// maxMultipartPartSize bounds a single part (S3's per-part ceiling).
const maxMultipartPartSize = 5 << 30

// isAWSChunkedRequest reports whether the request body carries aws-chunked
// framing (STREAMING-* payloads or an aws-chunked content encoding).
func isAWSChunkedRequest(req *http.Request) bool {
	return isStreamingLiteral(req.Header.Get(s3HeaderAmzContentSha256)) ||
		strings.Contains(req.Header.Get(s3HeaderContentEncoding), s3StreamingContentEncoding)
}

// multipartUpload tracks a single multipart upload session. Parts are spooled to
// disk so a large part never has to fit in memory (issue #1358).
type multipartUpload struct {
	bucket    string
	key       string
	createdAt time.Time
	spillDir  string // created on the first part; removed on complete/abort
	parts     []multipartPart
	mu        sync.Mutex
}

type multipartPart struct {
	partNumber int
	etag       string
	size       int64
	path       string // spooled decoded bytes
}

// openParts opens every part file in order, returning the readers and a closer
// that releases all of them.
func openParts(parts []multipartPart) (io.Reader, func(), error) {
	readers := make([]io.Reader, 0, len(parts))
	files := make([]*os.File, 0, len(parts))
	closeAll := func() {
		for _, f := range files {
			_ = f.Close()
		}
	}
	for _, p := range parts {
		f, err := os.Open(p.path)
		if err != nil {
			closeAll()
			// Nothing was opened by the caller yet, so the release is a no-op.
			return nil, func() { /* nothing to release */ }, fmt.Errorf("open part %d: %w", p.partNumber, err)
		}
		files = append(files, f)
		readers = append(readers, f)
	}
	return io.MultiReader(readers...), closeAll, nil
}

// removeSpill deletes an upload's spooled parts.
func removeSpill(dir string) {
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
}

var (
	muUploads sync.Mutex
	uploads   = map[string]*multipartUpload{} // uploadId → session
)

// generateUploadID returns a unique upload ID string.
func generateUploadID() string {
	var buf [32]byte
	now := time.Now().UnixNano()
	binary.LittleEndian.PutUint64(buf[:8], uint64(now))
	rand.Read(buf[8:])
	return hex.EncodeToString(buf[:])
}

// WriteXMLResponse writes an HTTP 200 XML response to the connection.
func writeXMLResponse(w io.Writer, xmlBody []byte) (int, error) {
	var hdrBuf [256]byte
	b := hdrBuf[:0]
	b = append(b, s3XML200Prefix...)
	b = strconv.AppendInt(b, int64(len(xmlBody)), 10)
	b = append(b, s3CRLFConnectionClose...)
	if _, err := w.Write(b); err != nil {
		return 0, fmt.Errorf("failed to write XML response headers: %v: %w", err, syscall.EPIPE)
	}
	if _, err := w.Write(xmlBody); err != nil {
		return 0, fmt.Errorf("failed to write XML response body: %v: %w", err, syscall.EPIPE)
	}
	return len(b) + len(xmlBody), nil
}

// ─── CreateMultipartUpload ─────────────────────────────────────────────────

func (m *S3Communicator) handleCreateMultipartUpload(bucket, key string) (requestedMode int, timestamp int64, err error) {
	defer common.RecoverErrClose("S3 handleCreateMultipartUpload", &err, m.conn)
	uploadID := generateUploadID()

	muUploads.Lock()
	up := &multipartUpload{
		bucket:    bucket,
		key:       key,
		createdAt: time.Now(),
		parts:     make([]multipartPart, 0),
	}
	uploads[uploadID] = up
	muUploads.Unlock()
	// Issue #1371: give the session a spill directory and manifest immediately, so
	// a restart between create and the first part still recovers it.
	if dir, derr := m.partSpillDir(up); derr == nil {
		_ = dir
		writeManifest(uploadID, up)
	}

	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	buf.WriteString(`<InitiateMultipartUploadResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`)
	writeXMLString(&buf, "Bucket", bucket)
	writeXMLString(&buf, "Key", key)
	writeXMLString(&buf, "UploadId", uploadID)
	buf.WriteString(`</InitiateMultipartUploadResult>`)

	m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	writeXMLResponse(m.conn, buf.Bytes())
	return 0, 0, ErrRequestHandled
}

// ─── UploadPart ────────────────────────────────────────────────────────────

func (m *S3Communicator) handleUploadPart(req *http.Request, bucket, key string) (requestedMode int, timestamp int64, err error) {
	defer common.RecoverErrClose("S3 handleUploadPart", &err, m.conn)
	q := req.URL.Query()
	uploadID := q.Get("uploadId")
	partStr := q.Get("partNumber")
	partNumber, err := strconv.Atoi(partStr)
	if err != nil || partNumber < 1 {
		m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		writeS3Error(m.conn, http.StatusBadRequest, "InvalidArgument", "Part number must be a positive integer.", "")
		return 0, 0, fmt.Errorf("invalid part number %q: %w", partStr, syscall.EINVAL)
	}

	muUploads.Lock()
	up, ok := uploads[uploadID]
	muUploads.Unlock()
	if !ok || up.bucket != bucket || up.key != key {
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, _ = writeS3Error(m.conn, http.StatusNotFound, "NoSuchUpload", s3MsgNoSuchUpload, "")
		return 0, 0, ErrRequestHandled
	}

	up.mu.Lock()
	dir := up.spillDir
	if dir == "" {
		created, mkErr := createMultipartSpillDir()
		if mkErr != nil {
			up.mu.Unlock()
			_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			_, _ = writeS3Error(m.conn, http.StatusInternalServerError, "InternalError", s3MsgPartStorageFailure, "")
			return 0, 0, fmt.Errorf("create multipart spill dir: %w", syscall.EIO)
		}
		up.spillDir = created
		dir = created
	}
	up.mu.Unlock()

	partPath := filepath.Join(dir, strconv.Itoa(partNumber)+".part")
	etag, size, werr := m.spoolPart(req, partPath)
	if werr != nil {
		_ = os.Remove(partPath)
		return 0, 0, werr
	}

	up.mu.Lock()
	up.parts = append(up.parts, multipartPart{partNumber: partNumber, etag: etag, size: size, path: partPath})
	up.mu.Unlock()
	// Issue #1371: make the session survive a restart. Written after the part
	// file is in place so the manifest never advertises bytes we do not have.
	if uploadID != "" {
		writeManifest(uploadID, up)
	}

	m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	var hdrBuf [256]byte
	b := hdrBuf[:0]
	b = append(b, s3PutOKETagPrefix...)
	b = append(b, etag...)
	b = append(b, "\"\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"...)
	if _, err := m.conn.Write(b); err != nil {
		return 0, 0, fmt.Errorf("failed to write UploadPart response: %v: %w", err, syscall.EPIPE)
	}
	return 0, 0, ErrRequestHandled
}

// streamingContext resolves the per-chunk signing material and whether a trailer
// block follows the terminating chunk. Signed modes require SigV4 material;
// unsigned modes de-frame without per-chunk checks (documented posture).
func (m *S3Communicator) streamingContext(mode streamingMode, req *http.Request) (*streamingSigningCtx, bool, error) {
	var ctx *streamingSigningCtx
	if mode == streamingSigned || mode == streamingSignedTrailer {
		ctx = m.sigV4
		if ctx == nil || len(ctx.signingKey) == 0 {
			m.writeStreamingError(http.StatusBadRequest, "InvalidRequest", "Signed aws-chunked streaming requires SigV4 authentication.", "")
			return nil, false, fmt.Errorf("no signing context for signed streaming upload: %w", syscall.EACCES)
		}
	}
	trailers := mode == streamingSignedTrailer || mode == streamingUnsignedTrailer ||
		req.Header.Get(s3StreamingTrailerHeader) != ""
	return ctx, trailers, nil
}

// declaredDecodedLength parses and bounds X-Amz-Decoded-Content-Length,
// returning -1 when the client did not declare one.
func (m *S3Communicator) declaredDecodedLength(req *http.Request, maxAllowed int64) (int64, error) {
	v := req.Header.Get(s3StreamingDecodedContentLength)
	if v == "" {
		return -1, nil
	}
	ev, parseErr := strconv.ParseInt(v, 10, 64)
	if parseErr != nil || ev < 0 {
		m.writeStreamingError(http.StatusBadRequest, "InvalidArgument", "Invalid X-Amz-Decoded-Content-Length.", "")
		return -1, fmt.Errorf("invalid decoded content length %q: %w", v, syscall.EBADMSG)
	}
	if ev > maxAllowed {
		m.writeStreamingError(http.StatusRequestEntityTooLarge, "EntityTooLarge", s3MsgEntityTooLarge, "")
		return -1, fmt.Errorf("decoded content length %d exceeds maximum: %w", ev, syscall.EOVERFLOW)
	}
	return ev, nil
}

// setStreamingReadDeadline bounds how long a streaming upload may take, scaled by
// the declared decoded size (mirrors the server's size-based deadline) so a
// stalled body cannot pin the handler.
func (m *S3Communicator) setStreamingReadDeadline(expected int64) {
	if expected >= 0 {
		_ = m.conn.SetReadDeadline(time.Now().Add(5*time.Minute + time.Duration(expected/(10*1024*1024))*time.Minute))
		return
	}
	_ = m.conn.SetReadDeadline(time.Now().Add(15 * time.Minute))
}

// decodeError answers a de-framing failure with the matching S3 error and
// returns the POSIX-mapped error.
func (m *S3Communicator) decodeError(copyErr error) error {
	switch {
	case errors.Is(copyErr, errStreamingSignatureMismatch):
		m.writeStreamingError(http.StatusForbidden, "SignatureDoesNotMatch", "The chunk signature we calculated does not match the signature you provided.", "")
		return fmt.Errorf("%w: streaming chunk signature mismatch", syscall.EACCES)
	case errors.Is(copyErr, syscall.EOVERFLOW):
		m.writeStreamingError(http.StatusRequestEntityTooLarge, "EntityTooLarge", s3MsgEntityTooLarge, "")
		return fmt.Errorf("streaming payload exceeds maximum size: %w", syscall.EOVERFLOW)
	default:
		m.writeStreamingError(http.StatusBadRequest, "InvalidArgument", "Malformed aws-chunked body.", "")
		return fmt.Errorf("streaming decode failed: %v: %w", copyErr, syscall.EBADMSG)
	}
}

// copyFile copies src to dst, creating dst with 0600.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	out, cerr := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if cerr != nil {
		return cerr
	}
	if _, werr := io.Copy(out, in); werr != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return werr
	}
	return out.Close()
}

// verifyTrailerChecksum validates a trailing x-amz-checksum-<algo> value against
// the decoded bytes. It is a no-op when the client sent no checksum trailer.
func (m *S3Communicator) verifyTrailerChecksum(req *http.Request, dechunker *awsChunkedReader, spill *os.File, decodedSize int64) error {
	name, expected, ok := trailerChecksum(dechunker.TrailerValues())
	if !ok {
		return nil
	}
	algo := strings.TrimPrefix(name, s3ChecksumHeaderPrefix)
	if newChecksumHasher(algo) == nil {
		return m.answerPartFailure(http.StatusBadRequest, "InvalidRequest",
			fmt.Sprintf("Unsupported checksum algorithm: %s", algo), fmt.Errorf("trailer checksum algorithm %q: %w", algo, syscall.EINVAL))
	}
	if _, err := spill.Seek(0, io.SeekStart); err != nil {
		return m.answerPartFailure(http.StatusInternalServerError, "InternalError", s3MsgRewindFailed,
			fmt.Errorf("rewind spill for trailer checksum: %w", syscall.EIO))
	}
	hasher := newChecksumHasher(algo)
	written, cerr := io.Copy(hasher, io.LimitReader(spill, decodedSize))
	if _, err := spill.Seek(0, io.SeekStart); err != nil {
		return m.answerPartFailure(http.StatusInternalServerError, "InternalError", s3MsgRewindFailed,
			fmt.Errorf("rewind spill after trailer checksum: %w", syscall.EIO))
	}
	if cerr != nil {
		return m.answerPartFailure(http.StatusInternalServerError, "InternalError", s3MsgPartsUnreadable,
			fmt.Errorf("hash streamed payload for trailer checksum: %w", cerr))
	}
	_ = written

	computed := base64.StdEncoding.EncodeToString(hasher.Sum(nil))
	if computed != expected {
		return m.answerPartFailure(http.StatusBadRequest, "BadDigest", s3MsgChecksumMismatch,
			fmt.Errorf("trailer checksum mismatch: expected %s got %s: %w", expected, computed, syscall.EBADMSG))
	}
	return nil
}

// trailerChecksum returns the x-amz-checksum-* value the client actually sent in
// the trailer block, or ok=false when it sent none. A trailer merely *declared*
// in X-Amz-Trailer but never delivered is treated as "no checksum": there is
// nothing to verify, and refusing it would reject uploads S3 could not validate
// either.
func trailerChecksum(values map[string]string) (name, value string, ok bool) {
	for k, v := range values {
		if strings.HasPrefix(k, s3ChecksumHeaderPrefix) && v != "" {
			return k, v, true
		}
	}
	return "", "", false
}

// answerPartFailure writes an S3 error for a part-handling failure with a bounded
// write deadline, returning the POSIX-mapped error for the caller.
func (m *S3Communicator) answerPartFailure(status int, code, msg string, mapped error) error {
	_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, _ = writeS3Error(m.conn, status, code, msg, "")
	return mapped
}

// spoolPart de-frames (when needed) and writes one part's decoded bytes to
// path, returning its ETag (SHA-256 hex of the decoded bytes) and size. The body
// is streamed to disk, so a part of any size costs no heap memory (issue #1358).
func (m *S3Communicator) spoolPart(req *http.Request, path string) (etag string, size int64, err error) {
	defer common.RecoverErr("S3 spoolPart", &err)

	if isAWSChunkedRequest(req) {
		// Modern clients frame every part with aws-chunked plus a checksum
		// trailer; storing that framing inflated the object (#1358). The shared
		// decoder already spills the de-framed bytes, so adopt that spill as the
		// part file instead of copying it again.
		if derr := m.decodeStreamingPayloadLimited(req, max(req.ContentLength, 0), m.maxPart()); derr != nil {
			return "", 0, derr
		}
		spill := m.streamingSpill
		m.streamingSpill, m.streamingReader = nil, nil
		if spill == nil {
			return "", 0, fmt.Errorf("decoded part has no spill: %w", syscall.EIO)
		}
		name := spill.Name()

		hasher := sha256.New()
		written, herr := io.Copy(hasher, spill)
		if herr != nil {
			_ = spill.Close()
			_ = os.Remove(name)
			return "", 0, m.answerPartFailure(http.StatusInternalServerError, "InternalError", "Failed to read part body.", fmt.Errorf("upload part read body: %w", herr))
		}
		_ = spill.Close()
		if written > m.maxPart() {
			_ = os.Remove(name)
			m.writeStreamingError(http.StatusRequestEntityTooLarge, "EntityTooLarge", s3MsgEntityTooLarge, "")
			return "", 0, fmt.Errorf("part size %d exceeds maximum %d: %w", written, m.maxPart(), syscall.EFBIG)
		}
		// Adopt by rename when the spill and the part live on one filesystem;
		// otherwise copy, because the decoder spills into the OS temp dir and
		// parts live under the daemon's data dir (EXDEV is expected, not a fault).
		if os.Rename(name, path) != nil {
			if copyFile(name, path) != nil {
				_ = os.Remove(name)
				return "", 0, m.answerPartFailure(http.StatusInternalServerError, "InternalError", s3MsgPartStorageFailure, fmt.Errorf("adopt part spill: %w", syscall.EIO))
			}
			_ = os.Remove(name)
		}
		return hex.EncodeToString(hasher.Sum(nil)), written, nil
	}

	f, cerr := os.Create(path)
	if cerr != nil {
		return "", 0, m.answerPartFailure(http.StatusInternalServerError, "InternalError", s3MsgPartStorageFailure, fmt.Errorf("create part spill: %w", syscall.EIO))
	}
	defer func() {
		if clErr := f.Close(); clErr != nil && err == nil {
			err = fmt.Errorf("close part spill: %w", syscall.EIO)
		}
	}()

	hasher := sha256.New()
	limit := int64(maxMultipartPartSize)
	if p := m.maxPart(); p < limit {
		limit = p
	}
	written, werr := io.Copy(io.MultiWriter(f, hasher), io.LimitReader(req.Body, limit+1))
	if werr != nil {
		return "", 0, m.answerPartFailure(http.StatusInternalServerError, "InternalError", "Failed to read part body.", fmt.Errorf("upload part read body: %w", werr))
	}
	if written > m.maxPart() {
		_ = os.Remove(path)
		m.writeStreamingError(http.StatusRequestEntityTooLarge, "EntityTooLarge", s3MsgEntityTooLarge, "")
		return "", 0, fmt.Errorf("part size %d exceeds maximum %d: %w", written, m.maxPart(), syscall.EFBIG)
	}
	return hex.EncodeToString(hasher.Sum(nil)), written, nil
}

// verifyMultipartChecksumStream validates the client-supplied x-amz-checksum-*
// value over the part files. When the client asked for compute-only, the
// computed checksum is persisted for echo on GET/HEAD.
func (m *S3Communicator) verifyMultipartChecksumStream(req *http.Request, parts []multipartPart, key string) error {
	body, closeBody, oerr := openParts(parts)
	if oerr != nil {
		return m.answerPartFailure(http.StatusInternalServerError, "InternalError", s3MsgPartsUnreadable, oerr)
	}
	defer closeBody()
	return m.verifyChecksumOver(req, body, key)
}

// ─── CompleteMultipartUpload ───────────────────────────────────────────────

func (m *S3Communicator) handleCompleteMultipartUpload(req *http.Request, bucket, key string) (requestedMode int, timestamp int64, err error) {
	defer common.RecoverErrClose("S3 handleCompleteMultipartUpload", &err, m.conn)
	q := req.URL.Query()
	uploadID := q.Get("uploadId")

	muUploads.Lock()
	up, ok := uploads[uploadID]
	if !ok || up.bucket != bucket || up.key != key {
		muUploads.Unlock()
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, _ = writeS3Error(m.conn, http.StatusNotFound, "NoSuchUpload", s3MsgNoSuchUpload, "")
		return 0, 0, fmt.Errorf("upload %s not found: %w", uploadID, syscall.ENOENT)
	}
	delete(uploads, uploadID)
	muUploads.Unlock()

	up.mu.Lock()
	parts := up.parts
	up.mu.Unlock()

	sort.Slice(parts, func(i, j int) bool {
		return parts[i].partNumber < parts[j].partNumber
	})

	defer removeSpill(up.spillDir)

	var finalSize int64
	for _, p := range parts {
		finalSize += p.size
	}
	if finalSize > m.maxObject() {
		defer removeSpill(up.spillDir)
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, _ = writeS3Error(m.conn, http.StatusRequestEntityTooLarge, "EntityTooLarge", s3MsgEntityTooLarge, "")
		return 0, 0, fmt.Errorf("assembled object size %d exceeds maximum %d: %w", finalSize, m.maxObject(), syscall.EFBIG)
	}

	// Hash over the part files (no assembled buffer), then stream them into the
	// store from a second pass (issue #1358: parts must not be held in RAM).
	hashReader, closeHash, oerr := openParts(parts)
	if oerr != nil {
		return 0, 0, m.answerPartFailure(http.StatusInternalServerError, "InternalError", s3MsgPartsUnreadable, oerr)
	}
	hasher := sha256.New()
	_, herr := io.Copy(hasher, hashReader)
	closeHash()
	if herr != nil {
		return 0, 0, m.answerPartFailure(http.StatusInternalServerError, "InternalError", s3MsgPartsUnreadable, fmt.Errorf("hash assembled parts: %w", herr))
	}
	finalHash := hex.EncodeToString(hasher.Sum(nil))

	// R10 Phase 4 (#938): object-lock headers are parsed and version-gated
	// before persisting, so an unhonorable request never writes bytes.
	lockState, lockRequested, lerr := m.multipartLockHeaders(req, bucket, key)
	if lerr != nil {
		return 0, 0, lerr
	}

	// Issue #820 (Tier P2): verify the client-supplied checksum over the
	// assembled bytes before persisting; on mismatch reject 400 BadDigest
	// without calling store.Put.
	if cerr := m.verifyMultipartChecksumStream(req, parts, key); cerr != nil {
		return 0, 0, cerr
	}

	if m.store == nil {
		m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, _ = writeS3Error(m.conn, http.StatusInternalServerError, "InternalError", s3MsgStoreNotReady, "")
		return 0, 0, fmt.Errorf("storage store not initialized")
	}

	m.meta.Name = key
	m.meta.Hash = finalHash
	m.meta.Size = finalSize

	body, closeBody, berr := openParts(parts)
	if berr != nil {
		return 0, 0, m.answerPartFailure(http.StatusInternalServerError, "InternalError", s3MsgPartsUnreadable, berr)
	}
	defer closeBody()

	if err := m.store.Put(key, finalHash, finalSize, "", body); err != nil {
		m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if errors.Is(err, syscall.ENOSPC) {
			_, _ = writeS3Error(m.conn, http.StatusInsufficientStorage, "InsufficientStorage", s3MsgInsufficientStorage, "")
			return 0, 0, fmt.Errorf("store.Put of assembled multipart object: %w", err)
		}
		writeS3Error(m.conn, http.StatusInternalServerError, "InternalError", "Failed to store assembled object.", "")
		return 0, 0, fmt.Errorf("store.Put of assembled multipart object: %w", err)
	}

	// R10 Phase 1 (#938): versioned buckets record a version per completed
	// multipart upload; the response echoes the version id in-gateway.
	versionID := m.recordMultipartVersion(bucket, key, finalHash, finalSize)
	if lockRequested {
		if lerr := m.LockVersion(bucket, key, versionID, lockState); lerr != nil {
			return 0, 0, lerr
		}
		m.writeAuditLog("PutObjectRetention", bucket+"/"+key, "success")
	}

	// R10 Phase 3 (#938): fire ObjectCreated notifications for the assembled object.
	m.dispatchNotification(bucket, key, versionID, storage.EventObjectCreatedMultipart)

	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	buf.WriteString(`<CompleteMultipartUploadResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`)
	writeXMLString(&buf, "Bucket", bucket)
	writeXMLString(&buf, "Key", key)
	buf.WriteString(`<ETag>"`)
	xmlEscape(&buf, finalHash)
	buf.WriteString(`"</ETag>`)
	if versionID != "" {
		writeXMLString(&buf, "VersionId", versionID)
	}
	buf.WriteString(`</CompleteMultipartUploadResult>`)

	m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	writeXMLResponse(m.conn, buf.Bytes())
	return 0, 0, ErrRequestHandled
}

// verifyMultipartChecksum validates the client-supplied x-amz-checksum-* value
// over the assembled bytes, writing the S3 error response and returning a
// non-nil error on rejection. When the client asked for compute-only, the
// computed checksum is persisted for echo on GET/HEAD.
func (m *S3Communicator) verifyMultipartChecksum(req *http.Request, data []byte, key string) error {
	return m.verifyChecksumOver(req, bytes.NewReader(data), key)
}

// verifyChecksumOver validates a client-supplied x-amz-checksum-* value against
// the bytes read from r, persisting the computed digest for GET/HEAD echo.
func (m *S3Communicator) verifyChecksumOver(req *http.Request, r io.Reader, key string) error {
	algo, expected, perr := parseChecksum(req)
	if perr != nil {
		return m.answerPartFailure(http.StatusBadRequest, "InvalidRequest",
			fmt.Sprintf("Unsupported checksum algorithm: %v", perr), fmt.Errorf("s3 checksum parse: %w", perr))
	}
	if algo == "" {
		return nil
	}

	algoHasher := newChecksumHasher(algo)
	if _, cerr := io.Copy(algoHasher, r); cerr != nil {
		return m.answerPartFailure(http.StatusInternalServerError, "InternalError", s3MsgPartsUnreadable,
			fmt.Errorf("checksum object bytes: %w", cerr))
	}
	computed := base64.StdEncoding.EncodeToString(algoHasher.Sum(nil))
	if expected != "" && computed != expected {
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, _ = writeS3Error(m.conn, http.StatusBadRequest, "BadDigest", s3MsgChecksumMismatch, key)
		return fmt.Errorf("s3 multipart checksum mismatch: expected %s got %s: %w", expected, computed, syscall.EBADMSG)
	}
	m.persistS3Checksum(key, checksumHeaderFor(algo), computed, algo)
	return nil
}

// recordMultipartVersion records a version for a completed multipart upload
// when the bucket is versioned, returning the version id ("" when not
// recorded or on failure — the upload itself already succeeded).
func (m *S3Communicator) recordMultipartVersion(bucket, key, hash string, size int64) string {
	if m.versioning == nil {
		return ""
	}
	versioned, verr := m.versioning.IsVersioned(bucket)
	if verr != nil || !versioned {
		return ""
	}
	vid, rerr := m.versioning.RecordVersion(bucket, key, hash, size)
	if rerr != nil {
		log.Printf("AUDIT: failed to record multipart version for %s: %v", common.SanitizeLog(key), common.SanitizeLog(rerr.Error()))
		return ""
	}
	return vid
}

// ─── AbortMultipartUpload ─────────────────────────────────────────────────

func (m *S3Communicator) handleAbortMultipartUpload(uploadID string) (requestedMode int, timestamp int64, err error) {
	defer common.RecoverErrClose("S3 handleAbortMultipartUpload", &err, m.conn)
	muUploads.Lock()
	up := uploads[uploadID]
	delete(uploads, uploadID)
	muUploads.Unlock()
	if up != nil {
		removeSpill(up.spillDir)
	}

	m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	var hdrBuf [256]byte
	b := hdrBuf[:0]
	b = append(b, "HTTP/1.1 204 No Content\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"...)
	if _, err := m.conn.Write(b); err != nil {
		return 0, 0, fmt.Errorf("failed to write AbortMultipartUpload response: %v: %w", err, syscall.EPIPE)
	}
	return 0, 0, ErrRequestHandled
}

// ─── ListParts ─────────────────────────────────────────────────────────────

func (m *S3Communicator) handleListParts(bucket, key, uploadID string) (requestedMode int, timestamp int64, err error) {
	// 🛡️ Rule 37 (Unified Observable Panic Recovery): Catch and log panics, returning mapped syscall error
	defer common.RecoverErrClose("S3 handleListParts", &err, m.conn)
	muUploads.Lock()
	up, ok := uploads[uploadID]
	muUploads.Unlock()
	if !ok || up.bucket != bucket || up.key != key {
		_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, _ = writeS3Error(m.conn, http.StatusNotFound, "NoSuchUpload", s3MsgNoSuchUpload, "")
		return 0, 0, ErrRequestHandled
	}

	up.mu.Lock()
	parts := make([]multipartPart, len(up.parts))
	copy(parts, up.parts)
	up.mu.Unlock()

	sort.Slice(parts, func(i, j int) bool {
		return parts[i].partNumber < parts[j].partNumber
	})

	// 🛡️ Rule 35 (Safe Manual Serialization): Pre-validate input metadata sizes to prevent large buffer attacks
	if len(bucket) > 64 || len(key) > 1024 || len(uploadID) > 128 {
		m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		writeS3Error(m.conn, http.StatusBadRequest, "InvalidArgument", "Invalid upload parameter length.", "")
		return 0, 0, syscall.EINVAL
	}

	var buf bytes.Buffer
	// ⚡ Bolt: Eliminate heap allocations in S3 ListParts XML generation by using
	// a stack-allocated buffer (intBuf) with strconv.AppendInt, instead of strconv.Itoa
	// which creates a new string on the heap per loop iteration.
	var intBuf [32]byte
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	buf.WriteString(`<ListPartsResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`)
	writeXMLString(&buf, "Bucket", bucket)
	writeXMLString(&buf, "Key", key)
	writeXMLString(&buf, "UploadId", uploadID)
	writeXMLString(&buf, "StorageClass", "STANDARD")
	buf.WriteString(`<IsTruncated>false</IsTruncated>`)
	buf.WriteString(`<PartNumberMarker>0</PartNumberMarker>`)
	buf.WriteString(`<NextPartNumberMarker>0</NextPartNumberMarker>`)
	buf.WriteString(`<MaxParts>1000</MaxParts>`)

	// ⚡ Bolt: Eliminate dynamic string allocations and repeated formatting overhead
	var timeBuf [32]byte
	tstr := time.Now().UTC().AppendFormat(timeBuf[:0], time.RFC3339)
	for _, p := range parts {
		buf.WriteString(`<Part>`)
		buf.WriteString(`<PartNumber>`)
		buf.Write(strconv.AppendInt(intBuf[:0], int64(p.partNumber), 10))
		buf.WriteString(`</PartNumber>`)
		buf.WriteString(`<ETag>"`)
		xmlEscape(&buf, p.etag)
		buf.WriteString(`"</ETag>`)
		buf.WriteString(`<Size>`)
		buf.Write(strconv.AppendInt(intBuf[:0], p.size, 10))
		buf.WriteString(`</Size>`)
		buf.WriteString(`<LastModified>`)
		buf.Write(tstr)
		buf.WriteString(`</LastModified>`)
		buf.WriteString(`</Part>`)
	}
	buf.WriteString(`</ListPartsResult>`)

	m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	writeXMLResponse(m.conn, buf.Bytes())
	return 0, 0, ErrRequestHandled
}

// ─── ListMultipartUploads ─────────────────────────────────────────────────

func (m *S3Communicator) handleListMultipartUploads(bucket string) (requestedMode int, timestamp int64, err error) {
	defer common.RecoverErrClose("S3 handleListMultipartUploads", &err, m.conn)
	muUploads.Lock()
	type uploadEntry struct {
		id  string
		key string
		ts  time.Time
	}
	var entries []uploadEntry
	for id, up := range uploads {
		if up.bucket == bucket {
			entries = append(entries, uploadEntry{id: id, key: up.key, ts: up.createdAt})
		}
	}
	muUploads.Unlock()

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].ts.Before(entries[j].ts)
	})

	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	buf.WriteString(`<ListMultipartUploadsResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`)
	writeXMLString(&buf, "Bucket", bucket)
	buf.WriteString(`<IsTruncated>false</IsTruncated>`)
	for _, e := range entries {
		buf.WriteString(`<Upload>`)
		writeXMLString(&buf, "Key", e.key)
		buf.WriteString(`<UploadId>`)
		xmlEscape(&buf, e.id)
		buf.WriteString(`</UploadId>`)
		buf.WriteString(`</Upload>`)
	}
	buf.WriteString(`</ListMultipartUploadsResult>`)

	m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	writeXMLResponse(m.conn, buf.Bytes())
	return 0, 0, ErrRequestHandled
}

// writeXMLString writes an XML element with the given name and escaped value.
func writeXMLString(w *bytes.Buffer, name, value string) {
	w.WriteByte('<')
	w.WriteString(name)
	w.WriteByte('>')
	xmlEscape(w, value)
	w.WriteString("</")
	w.WriteString(name)
	w.WriteByte('>')
}

// resolveTenantToken maps a presented credential to a configured tenant ID, or
// returns "" when the store has no tenant table or the token is not a tenant.
func (m *S3Communicator) resolveTenantToken(token string) string {
	if m.store == nil || token == "" {
		return ""
	}
	ts, ok := m.store.(interface {
		GetTenantIDByAuthToken(string) (string, error)
	})
	if !ok {
		return ""
	}
	tenantID, err := ts.GetTenantIDByAuthToken(token)
	if err != nil {
		return ""
	}
	return tenantID
}

// TenantID returns the authenticated tenant ID for this S3 connection (R8, #936).
// It is exposed so the protocol-agnostic server layer can attribute audited
// writes without importing S3 specifics (optional interface).
func (m *S3Communicator) TenantID() string {
	return m.tenantID
}

// writeAuditLog writes an audit log entry for the current operation. A denied
// outcome is a record the client can induce at will, so it is rate-limited; the
// exact refusal volume is carried by the counters instead (#1321).
func (m *S3Communicator) writeAuditLog(operation, resource, outcome string) {
	if m.tenantID == "" || m.store == nil {
		return
	}
	if outcome == "denied" {
		if m.denialAudit == nil {
			m.denialAudit = newDenialAuditLimiter()
		}
		allowed, suppressed := m.denialAudit.Allow(m.tenantID+"|"+operation+"|"+resource, time.Now())
		if !allowed {
			if suppressed%denialAuditLogEvery == 0 {
				log.Printf("AUDIT: %d denial audit entries suppressed (rate limit)", suppressed)
			}
			return
		}
	}
	entry := &common.AuditLogEntry{
		TenantID:  m.tenantID,
		Identity:  "s3-client",
		Operation: operation,
		Resource:  resource,
		Outcome:   outcome,
		RequestID: fmt.Sprintf("%d", time.Now().UnixNano()),
	}
	// Cast store to interface with WriteAuditLog method
	if auditor, ok := m.store.(interface {
		WriteAuditLog(*common.AuditLogEntry) error
	}); ok {
		if err := auditor.WriteAuditLog(entry); err != nil {
			log.Printf("AUDIT: Failed to write audit log: %v", err)
		}
	}
}
