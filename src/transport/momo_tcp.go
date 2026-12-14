package transport

import (
	"bytes"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/storage"
)

const hashLength = 64

// momoHandshakeMaxSkew bounds how far a plaintext handshake timestamp may
// deviate from the server clock (replay protection, issue #657). It matches
// the SigV4 skew window so a multi-hop peer-forwarded chain (which relays the
// origin timestamp unchanged) is never rejected by normal intra-cluster clock
// drift, while stale/forged replayed handshakes are dropped.
const momoHandshakeMaxSkew = 15 * time.Minute

// checkHandshakeTimestampFresh reports whether a plaintext handshake timestamp
// (UnixNano, wire format) is within the acceptable skew of the server clock.
// Zero/negative values (garbage or the fixed DummyEpoch sentinel) are stale and
// rejected.
func checkHandshakeTimestampFresh(ts int64) bool {
	now := time.Now().UnixNano()
	d := time.Duration(ts - now)
	if d < 0 {
		d = -d
	}
	return d <= momoHandshakeMaxSkew
}

// MomoTCPCommunicator implements the Communicator interface for the legacy Momo TCP protocol.
type MomoTCPCommunicator struct {
	*common.IdleTimeoutConn
	controlTimeout   time.Duration
	operationTimeout time.Duration
	store            storage.Store
	globalLister     GlobalLister
	leaseAcquirer    LeaseAcquirer
	deletePropagator DeletePropagator
	metricsHook      MetricsHook
	oprfService      OPRFService
	isPeer           bool
	useChallengeResp bool
}

// NewMomoTCPCommunicator creates a new MomoTCPCommunicator wrapping a net.Conn.
func NewMomoTCPCommunicator(conn net.Conn) *MomoTCPCommunicator {
	return newMomoTCPCommunicator(conn, common.DefaultNativeControlTimeout, common.DefaultNativeOperationTimeout, common.DefaultIdleTimeout)
}

func newMomoTCPCommunicator(conn net.Conn, control, operation, idle time.Duration) *MomoTCPCommunicator {
	if control <= 0 {
		control = common.DefaultNativeControlTimeout
	}
	if operation <= 0 {
		operation = common.DefaultNativeOperationTimeout
	}
	if idle <= 0 {
		idle = common.DefaultIdleTimeout
	}
	return &MomoTCPCommunicator{
		IdleTimeoutConn:  common.NewIdleTimeoutConn(conn, idle),
		controlTimeout:   control,
		operationTimeout: operation,
	}
}

func (m *MomoTCPCommunicator) controlTimeoutOrDefault() time.Duration {
	if m.controlTimeout > 0 {
		return m.controlTimeout
	}
	return common.DefaultNativeControlTimeout
}

func (m *MomoTCPCommunicator) operationTimeoutOrDefault() time.Duration {
	if m.operationTimeout > 0 {
		return m.operationTimeout
	}
	return common.DefaultNativeOperationTimeout
}

func (m *MomoTCPCommunicator) setControlWriteDeadline() {
	if m.IdleTimeoutConn != nil {
		_ = m.SetWriteDeadline(time.Now().Add(m.controlTimeoutOrDefault()))
	}
}

func (m *MomoTCPCommunicator) setControlReadDeadline() {
	if m.IdleTimeoutConn != nil {
		_ = m.SetReadDeadline(time.Now().Add(m.controlTimeoutOrDefault()))
	}
}

func (m *MomoTCPCommunicator) setOperationReadDeadline() {
	if m.IdleTimeoutConn != nil {
		_ = m.SetReadDeadline(time.Now().Add(m.operationTimeoutOrDefault()))
	}
}

func (m *MomoTCPCommunicator) clearWriteDeadline() {
	if m.IdleTimeoutConn != nil {
		_ = m.SetWriteDeadline(time.Time{})
	}
}

// SetChallengeResponse enables or disables challenge-response authentication.
// When true, the handshake uses HMAC-SHA256 challenge-response instead of
// sending the auth token in plaintext.
func (m *MomoTCPCommunicator) SetChallengeResponse(enabled bool) {
	m.useChallengeResp = enabled
}

// SetStore attaches the storage backend used for server-side operations
// (OPRF evaluation, metadata lookups).
func (m *MomoTCPCommunicator) SetStore(store storage.Store) {
	m.store = store
}

// writeAuditLog records a native-protocol operation in the tamper-evident audit
// log (R8, #936). TenantID is empty for node/peer operations; the S3 gateway is
// the tenant-authenticated surface. Failures are logged, never fatal.
func (m *MomoTCPCommunicator) writeAuditLog(operation, resource, outcome string) {
	if m.store == nil {
		return
	}
	entry := &common.AuditLogEntry{
		Identity:  "momo-tcp",
		Operation: operation,
		Resource:  resource,
		Outcome:   outcome,
		RequestID: strconv.FormatInt(time.Now().UnixNano(), 10),
	}
	if err := m.store.WriteAuditLog(entry); err != nil {
		log.Printf("AUDIT: Failed to write audit log: %v", err)
	}
}

// SetGlobalLister sets the scatter-gather list capability.
func (m *MomoTCPCommunicator) SetGlobalLister(gl GlobalLister) {
	m.globalLister = gl
}

// SetLeaseAcquirer sets the lease-based consensus capability.
func (m *MomoTCPCommunicator) SetLeaseAcquirer(la LeaseAcquirer) {
	m.leaseAcquirer = la
}

// SetDeletePropagator sets the P2P delete propagation capability.
func (m *MomoTCPCommunicator) SetDeletePropagator(dp DeletePropagator) {
	m.deletePropagator = dp
}

// SetMetricsHook sets the metrics instrumentation hook.
func (m *MomoTCPCommunicator) SetMetricsHook(hook MetricsHook) {
	m.metricsHook = hook
}

// SetOPRFService sets the threshold-OPRF evaluation service used to answer
// ModeOPRFEval requests from clients.
func (m *MomoTCPCommunicator) SetOPRFService(s OPRFService) {
	m.oprfService = s
}

// SendOPRFEval performs a threshold-OPRF evaluation request over Mock-TCP.
// It sends a handshake with mode 'O', the blinded dedup tag, then reads the
// share evaluations returned by the daemon quorum. It never reveals the
// unblinded tag to the server and fails closed when fewer than threshold
// distinct evaluations are returned.
func (m *MomoTCPCommunicator) SendOPRFEval(authToken string, timestamp int64, blinded []byte, threshold int) (results []OPRFEvalResult, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Recovered from panic in SendOPRFEval: %v", r)
			if m != nil {
				m.Close()
			}
			err = fmt.Errorf("panic in SendOPRFEval: %v: %w", r, syscall.EIO)
		}
	}()

	if len(blinded) != 32 {
		return nil, fmt.Errorf("oprf: blinded tag must be 32 bytes: %w", syscall.EINVAL)
	}

	// Manual handshake with mode 'O' (like GET/Download sends literal 'G').
	// Respect challenge-response authentication when enabled.
	if m.useChallengeResp {
		var handshakeBuf [common.TimestampLength + 1]byte
		if err := common.WritePaddedInt(handshakeBuf[:common.TimestampLength], timestamp, common.TimestampLength); err != nil {
			return nil, fmt.Errorf("oprf: failed to format handshake timestamp: %w", err)
		}
		handshakeBuf[common.TimestampLength] = byte(common.ModeOPRFEval)
		if _, err := m.Write(handshakeBuf[:]); err != nil {
			return nil, fmt.Errorf("oprf: failed to send handshake: %v: %w", err, syscall.EIO)
		}
		if err := common.ChallengeResponseClient(m, authToken); err != nil {
			return nil, fmt.Errorf("oprf: challenge-response auth failed: %w", err)
		}
	} else {
		var handshakeBuf [common.AuthTokenLength + common.TimestampLength + 1]byte
		copy(handshakeBuf[:common.AuthTokenLength], common.PadString(authToken, common.AuthTokenLength))
		if err := common.WritePaddedInt(handshakeBuf[common.AuthTokenLength:], timestamp, common.TimestampLength); err != nil {
			return nil, fmt.Errorf("oprf: failed to format handshake timestamp: %w", err)
		}
		handshakeBuf[common.AuthTokenLength+common.TimestampLength] = byte(common.ModeOPRFEval)
		if _, err := m.Write(handshakeBuf[:]); err != nil {
			return nil, fmt.Errorf("oprf: failed to send handshake: %v: %w", err, syscall.EIO)
		}
	}

	if _, err := m.Write(blinded); err != nil {
		return nil, fmt.Errorf("oprf: failed to send blinded tag: %v: %w", err, syscall.EIO)
	}

	var countBuf [4]byte
	if _, err := io.ReadFull(m, countBuf[:]); err != nil {
		return nil, fmt.Errorf("oprf: failed to read result count: %v: %w", err, syscall.EBADMSG)
	}
	count := int(binary.BigEndian.Uint32(countBuf[:]))
	// Fail closed: zero evaluations means the quorum was not met.
	if count == 0 {
		return nil, fmt.Errorf("oprf: no evaluations returned (quorum not met): %w", syscall.EAGAIN)
	}
	if count > 255 {
		return nil, fmt.Errorf("oprf: implausible evaluation count %d: %w", count, syscall.EBADMSG)
	}

	results = make([]OPRFEvalResult, 0, count)
	for i := 0; i < count; i++ {
		var idxBuf [4]byte
		if _, err := io.ReadFull(m, idxBuf[:]); err != nil {
			return nil, fmt.Errorf("oprf: failed to read share index: %v: %w", err, syscall.EBADMSG)
		}
		var lenBuf [4]byte
		if _, err := io.ReadFull(m, lenBuf[:]); err != nil {
			return nil, fmt.Errorf("oprf: failed to read eval length: %v: %w", err, syscall.EBADMSG)
		}
		evalLen := int(binary.BigEndian.Uint32(lenBuf[:]))
		if evalLen > 32 {
			return nil, fmt.Errorf("oprf: implausible eval length %d: %w", evalLen, syscall.EBADMSG)
		}
		eval := make([]byte, evalLen)
		if _, err := io.ReadFull(m, eval); err != nil {
			return nil, fmt.Errorf("oprf: failed to read eval: %v: %w", err, syscall.EBADMSG)
		}
		results = append(results, OPRFEvalResult{
			ShareIndex: int(binary.BigEndian.Uint32(idxBuf[:])),
			Eval:       eval,
		})
	}

	// Fail closed if fewer than threshold distinct evaluations were gathered.
	if len(results) < threshold {
		return nil, fmt.Errorf("oprf: only %d evaluations, need %d: %w", len(results), threshold, syscall.EAGAIN)
	}
	return results, nil
}

// SetAbsoluteDeadline sets a hard deadline for all subsequent operations
// on the connection.
func (m *MomoTCPCommunicator) SetAbsoluteDeadline(t interface{}) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Recovered from panic in SetAbsoluteDeadline: %v", r)
			err = fmt.Errorf("panic in SetAbsoluteDeadline: %v: %w", r, syscall.EIO)
		}
	}()
	deadline, ok := t.(time.Time)
	if !ok {
		return fmt.Errorf("invalid deadline type: expected time.Time")
	}
	m.IdleTimeoutConn.SetAbsoluteDeadline(deadline)
	return nil
}

// HandshakeClient performs the client-side handshake: sends AuthToken +
// Timestamp + RequestedMode and receives the confirmed replication mode.
func (m *MomoTCPCommunicator) HandshakeClient(authToken string, timestamp int64, requestedMode int) (mode int, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Recovered from panic in HandshakeClient: %v", r)
			if m != nil {
				m.Close()
			}
			err = fmt.Errorf("panic in HandshakeClient: %v: %w", r, syscall.EIO)
		}
	}()

	if m.useChallengeResp {
		var handshakeBuf [common.TimestampLength + 1]byte
		if err := common.WritePaddedInt(handshakeBuf[:common.TimestampLength], timestamp, common.TimestampLength); err != nil {
			return 0, fmt.Errorf("failed to format handshake timestamp: %w", err)
		}
		modeByte, err := encodeRequestedModeByte(requestedMode)
		if err != nil {
			return 0, err
		}
		handshakeBuf[common.TimestampLength] = modeByte

		if _, err := m.Write(handshakeBuf[:]); err != nil {
			return 0, fmt.Errorf("failed to send handshake: %v: %w", err, syscall.EIO)
		}

		if err := common.ChallengeResponseClient(m, authToken); err != nil {
			return 0, err
		}
	} else {
		var handshakeBuf [common.AuthTokenLength + common.TimestampLength + 1]byte
		copy(handshakeBuf[0:common.AuthTokenLength], common.PadString(authToken, common.AuthTokenLength))

		if err := common.WritePaddedInt(handshakeBuf[common.AuthTokenLength:], timestamp, common.TimestampLength); err != nil {
			return 0, fmt.Errorf("failed to format handshake timestamp: %w", err)
		}

		modeByte, err := encodeRequestedModeByte(requestedMode)
		if err != nil {
			return 0, err
		}
		handshakeBuf[common.AuthTokenLength+common.TimestampLength] = modeByte

		if _, err := m.Write(handshakeBuf[:]); err != nil {
			return 0, fmt.Errorf("failed to send handshake: %v: %w", err, syscall.EIO)
		}
	}

	var bufferReplicationMode [1]byte
	if _, err := io.ReadFull(io.LimitReader(m, 1), bufferReplicationMode[:]); err != nil {
		return 0, fmt.Errorf("failed to read replication mode response: %v: %w", err, syscall.EBADMSG)
	}

	replicationModeInt64, err := common.SafeParseInt(bufferReplicationMode[:])
	if err != nil {
		return 0, fmt.Errorf("invalid replication mode response: %v: %w", err, syscall.EBADMSG)
	}

	return int(replicationModeInt64), nil
}

// HandshakeServer performs the server-side handshake: receives and validates
// the client credentials, returning the requested mode and timestamp.
func (m *MomoTCPCommunicator) HandshakeServer(expectedAuthToken []byte) (requestedMode int, timestamp int64, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Recovered from panic in HandshakeServer: %v", r)
			if m != nil {
				m.Close()
			}
			err = fmt.Errorf("panic in HandshakeServer: %v: %w", r, syscall.EIO)
		}
	}()

	if m.useChallengeResp {
		var handshakeBuf [common.TimestampLength + 1]byte
		if _, err := io.ReadFull(io.LimitReader(m, common.TimestampLength+1), handshakeBuf[:]); err != nil {
			return 0, 0, fmt.Errorf("failed to read handshake: %v: %w", err, syscall.EBADMSG)
		}

		bufferTimestamp := handshakeBuf[:common.TimestampLength]
		requestedModeByte := handshakeBuf[common.TimestampLength]

		isPeer, authErr := common.ChallengeResponseServerPeer(m, expectedAuthToken)
		if authErr != nil {
			return 0, 0, authErr
		}
		m.isPeer = isPeer

		timestamp, err = common.SafeParseInt(bufferTimestamp)
		if err != nil {
			return 0, 0, fmt.Errorf("failed to parse timestamp: %v: %w", err, syscall.EBADMSG)
		}

		if requestedModeByte == 'L' || requestedModeByte == 'D' || requestedModeByte == 'G' || requestedModeByte == 'O' {
			requestedMode = int(requestedModeByte)
		} else {
			requestedMode = int(requestedModeByte - '0')
			if requestedMode < 0 || requestedMode > 9 {
				return 0, 0, fmt.Errorf("invalid requested mode: %d: %w", requestedMode, syscall.EBADMSG)
			}
		}
	} else {
		var handshakeBuf [common.AuthTokenLength + common.TimestampLength + 1]byte
		if _, err := io.ReadFull(io.LimitReader(m, common.AuthTokenLength+common.TimestampLength+1), handshakeBuf[:]); err != nil {
			return 0, 0, fmt.Errorf("failed to read handshake: %v: %w", err, syscall.EBADMSG)
		}

		if len(handshakeBuf) < common.AuthTokenLength+common.TimestampLength+1 {
			return 0, 0, fmt.Errorf("handshake buffer too small: %w", syscall.EBADMSG)
		}

		bufferAuthToken := handshakeBuf[:common.AuthTokenLength]
		bufferTimestamp := handshakeBuf[common.AuthTokenLength : common.AuthTokenLength+common.TimestampLength]
		requestedModeByte := handshakeBuf[common.AuthTokenLength+common.TimestampLength]

		if subtle.ConstantTimeCompare(bufferAuthToken, expectedAuthToken) == 1 {
			m.isPeer = false
		} else if peerToken := common.DerivePeerToken(expectedAuthToken); subtle.ConstantTimeCompare(bufferAuthToken, peerToken) == 1 {
			m.isPeer = true
		} else {
			return 0, 0, syscall.EACCES
		}

		timestamp, err = common.SafeParseInt(bufferTimestamp)
		if err != nil {
			return 0, 0, fmt.Errorf("failed to parse timestamp: %v: %w", err, syscall.EBADMSG)
		}
		// 🛡️ issue #657: reject replayed handshakes carrying a stale
		// timestamp. The plaintext token+timestamp frame has no other
		// anti-replay mechanism (the challenge-response path already uses a
		// random per-connection challenge).
		if !checkHandshakeTimestampFresh(timestamp) {
			log.Printf("AUDIT: Handshake rejected stale timestamp from %s (freshness)", m.RemoteAddr())
			return 0, 0, fmt.Errorf("handshake timestamp is not fresh: %w", syscall.EACCES)
		}

		if requestedModeByte == 'L' || requestedModeByte == 'D' || requestedModeByte == 'G' || requestedModeByte == 'O' {
			requestedMode = int(requestedModeByte)
		} else {
			requestedMode = int(requestedModeByte - '0')
			if requestedMode < 0 || requestedMode > 9 {
				return 0, 0, fmt.Errorf("invalid requested mode: %d: %w", requestedMode, syscall.EBADMSG)
			}
		}
	}

	// 🛡️ Sentinel: Handle non-replication API queries (LIST, DELETE, GET) natively on Momo-TCP.
	if requestedMode == common.ModeList {
		// 🛡️ CVE-001: Restrict LIST to peer connections only.
		// Direct clients cannot enumerate all files. Peers need LIST for
		// replication (scatter-gather). Clients should track their own files.
		if !m.isPeer {
			m.setControlWriteDeadline()
			var emptyCount [4]byte
			binary.BigEndian.PutUint32(emptyCount[:], 0)
			if _, err := m.Write(emptyCount[:]); err != nil {
				return 0, 0, fmt.Errorf("failed to send empty list count: %v: %w", err, syscall.EIO)
			}
			return 0, 0, ErrRequestHandled
		}
		if m.store == nil {
			return 0, 0, fmt.Errorf("storage store not initialized")
		}
		var files []common.FileMetadata
		if m.globalLister != nil {
			files, err = m.globalLister.GlobalList(m.controlTimeoutOrDefault())
		} else {
			files, err = m.store.List()
		}
		if err != nil {
			return 0, 0, fmt.Errorf("failed to list files: %w", err)
		}

		// Send file count (4 bytes big-endian)
		m.setControlWriteDeadline()
		// ⚡ Bolt: Eliminate binary.Write reflection and allocations.
		var countBuf [4]byte
		binary.BigEndian.PutUint32(countBuf[:], uint32(len(files)))
		if _, err := m.Write(countBuf[:]); err != nil {
			return 0, 0, fmt.Errorf("failed to send file count: %w", err)
		}

		// Send metadata packets (192 bytes each)
		for _, file := range files {
			// 🛡️ Sentinel: Validate length bounds
			if len(file.Hash) > 64 {
				continue
			}
			wireName := file.Name
			if file.RemotePath != "" {
				wireName = file.RemotePath + "/" + file.Name
			}
			if len(wireName) > 64 {
				continue
			}
			var packet [192]byte
			copy(packet[0:64], common.PadString(file.Hash, 64))
			copy(packet[64:128], common.PadString(wireName, 64))
			if err := common.WritePaddedInt(packet[128:], file.Size, 64); err != nil {
				return 0, 0, fmt.Errorf("failed to format file size: %v: %w", err, syscall.EINVAL)
			}

			if _, err := m.Write(packet[:]); err != nil {
				return 0, 0, fmt.Errorf("failed to write metadata packet: %v: %w", err, syscall.EIO)
			}
		}

		m.writeAuditLog("ListObjects", "*", "success")
		return 0, 0, ErrRequestHandled
	}

	if requestedMode == common.ModeDelete {
		if m.store == nil {
			return 0, 0, fmt.Errorf("storage store not initialized")
		}
		// Read 64-byte file name + 64-byte content hash (proof of knowledge)
		m.setControlReadDeadline()
		// R5 phase 4: time the delete only when histograms are armed.
		var deleteStart time.Time
		if lr, ok := m.metricsHook.(LatencyRecorder); ok && lr.LatencyEnabled() {
			deleteStart = time.Now()
		}
		var requestBuf [128]byte
		if _, err := io.ReadFull(m, requestBuf[:]); err != nil {
			return 0, 0, fmt.Errorf("failed to read delete target: %w", err)
		}
		fileName := common.TrimNullBytesString(requestBuf[:64])
		providedHash := common.TrimNullBytesString(requestBuf[64:128])

		// 🛡️ Sentinel: Block path traversal
		if strings.Contains(fileName, "..") || strings.Contains(fileName, "\\") {
			m.setControlWriteDeadline()
			if err := writeStatusByte(m, '1'); err != nil {
				return 0, 0, err
			} // error status
			return 0, 0, fmt.Errorf("invalid delete target traversal: %s: %w", fileName, syscall.EBADMSG)
		}

		// 🛡️ CVE-003: Require proof-of-knowledge (content hash) for DELETE.
		// The client must provide the file's content hash, which is verified
		// against the namespace mapping. This prevents deleting files by
		// name alone without knowing the content hash.
		expectedHash, hashErr := m.store.GetHashForName(fileName)
		if hashErr != nil || expectedHash != providedHash {
			m.setControlWriteDeadline()
			if err := writeStatusByte(m, '1'); err != nil {
				return 0, 0, err
			} // not found / unauthorized
			return 0, 0, ErrRequestHandled
		}

		if m.leaseAcquirer != nil {
			if err := m.leaseAcquirer.AcquireLease(fileName, m.operationTimeoutOrDefault()); err != nil {
				m.setControlWriteDeadline()
				if err := writeStatusByte(m, '1'); err != nil {
					return 0, 0, err
				} // error status
				return 0, 0, fmt.Errorf("failed to acquire lease for delete: %w", err)
			}
			defer m.leaseAcquirer.ReleaseLease(fileName)
		}

		err = m.store.Delete(fileName)
		m.setControlWriteDeadline()
		if err != nil {
			if e := writeStatusByte(m, '1'); e != nil {
				return 0, 0, e
			} // error status
			return 0, 0, fmt.Errorf("failed to delete file: %w", err)
		}

		if m.deletePropagator != nil {
			if pErr := m.deletePropagator.PropagateDelete(fileName, m.controlTimeoutOrDefault()); pErr != nil {
				log.Printf("P2P delete propagation for %s partially failed: %v", common.SanitizeLog(fileName), pErr)
			}
		}

		if m.metricsHook != nil {
			m.metricsHook.IncDeletes()
			// R5 phase 4: record delete latency when histograms are armed.
			if lr, ok := m.metricsHook.(LatencyRecorder); ok && lr.LatencyEnabled() {
				lr.RecordRequestLatency("delete", time.Since(deleteStart))
			}
		}

		if err := writeStatusByte(m, '0'); err != nil {
			return 0, 0, err
		} // success status
		m.writeAuditLog("DeleteObject", fileName, "success")
		return 0, 0, ErrRequestHandled
	}

	if requestedMode == common.ModeGet {
		if m.store == nil {
			return 0, 0, fmt.Errorf("storage store not initialized")
		}
		// Read 64-byte file name + 64-byte content hash (proof of knowledge)
		m.setControlReadDeadline()
		var requestBuf [128]byte
		// R5 phase 4: time the download only when histograms are armed.
		var opStart time.Time
		if lr, ok := m.metricsHook.(LatencyRecorder); ok && lr.LatencyEnabled() {
			opStart = time.Now()
		}
		if _, err := io.ReadFull(m, requestBuf[:]); err != nil {
			return 0, 0, fmt.Errorf("failed to read get target: %w", err)
		}
		fileName := common.TrimNullBytesString(requestBuf[:64])
		providedHash := common.TrimNullBytesString(requestBuf[64:128])

		// 🛡️ Sentinel: Block path traversal
		if strings.Contains(fileName, "..") || strings.Contains(fileName, "\\") {
			m.setControlWriteDeadline()
			if err := writeStatusByte(m, '1'); err != nil {
				return 0, 0, err
			} // error status
			return 0, 0, fmt.Errorf("invalid get target traversal: %s: %w", fileName, syscall.EBADMSG)
		}

		// 🛡️ CVE-009: Require proof-of-knowledge (content hash) for GET.
		// The client must provide the file's content hash, which is verified
		// against the namespace mapping. This prevents downloading files by
		// name alone without knowing the content hash.
		expectedHash, hashErr := m.store.GetHashForName(fileName)
		if hashErr != nil || expectedHash != providedHash {
			m.setControlWriteDeadline()
			if err := writeStatusByte(m, '1'); err != nil {
				return 0, 0, err
			} // not found / unauthorized
			return 0, 0, ErrRequestHandled
		}

		rc, meta, err := m.store.Get(fileName)
		m.setControlWriteDeadline()
		if err != nil {
			if err == syscall.ENOENT || os.IsNotExist(err) {
				if e := writeStatusByte(m, '1'); e != nil {
					return 0, 0, e
				} // file not found
				return 0, 0, ErrRequestHandled
			}
			if e := writeStatusByte(m, '2'); e != nil {
				return 0, 0, e
			} // server error
			return 0, 0, fmt.Errorf("failed to read file: %w", err)
		}
		defer rc.Close()

		// Write '0' (success status) + 64-byte size string
		var respBuf [65]byte
		respBuf[0] = '0'
		if err := common.WritePaddedInt(respBuf[1:], meta.Size, 64); err != nil {
			return 0, 0, fmt.Errorf("failed to format GET file size: %v: %w", err, syscall.EINVAL)
		}
		if _, err := m.Write(respBuf[:]); err != nil {
			return 0, 0, fmt.Errorf("failed to send get ACK: %v: %w", err, syscall.EIO)
		}

		// Payload copy uses the progress-aware idle deadline (#1434).
		m.clearWriteDeadline()

		if _, err := io.Copy(m, rc); err != nil {
			return 0, 0, fmt.Errorf("failed to stream file payload: %w", err)
		}

		if m.metricsHook != nil {
			m.metricsHook.IncDownloads()
			m.metricsHook.AddBytesDownloaded(uint64(meta.Size))
			if !opStart.IsZero() {
				m.metricsHook.(LatencyRecorder).RecordRequestLatency("download", time.Since(opStart))
			}
		}

		m.writeAuditLog("GetObject", fileName, "success")
		return 0, 0, ErrRequestHandled
	}

	// 🛡️ Sentinel: Handle threshold-OPRF evaluation requests natively on Momo-TCP.
	// The client sends a blinded dedup tag; the server gathers share evaluations
	// from the daemon quorum over P2P and returns them, so it never sees the
	// unblinded tag or the derived content key.
	if requestedMode == common.ModeOPRFEval {
		if m.oprfService == nil {
			m.setControlWriteDeadline()
			var zeroCount [4]byte
			m.Write(zeroCount[:])
			return 0, 0, fmt.Errorf("oprf service not configured: %w", syscall.ENOTSUP)
		}

		// Read the blinded dedup tag (fixed-size Ristretto255 group element).
		m.setOperationReadDeadline()
		var blinded [32]byte
		if _, err := io.ReadFull(m, blinded[:]); err != nil {
			return 0, 0, fmt.Errorf("failed to read blinded tag: %v: %w", err, syscall.EBADMSG)
		}

		results, err := m.oprfService.EvaluateOPRF(blinded[:], m.operationTimeoutOrDefault())
		if err != nil {
			// Fail closed: respond with zero evaluations so the client aborts.
			m.setControlWriteDeadline()
			var zeroCount [4]byte
			m.Write(zeroCount[:])
			return 0, 0, fmt.Errorf("oprf evaluation failed: %w", err)
		}

		// Write the evaluation count followed by (shareIndex, evalLen, eval)
		// records, all big-endian.
		m.setControlWriteDeadline()
		var countBuf [4]byte
		binary.BigEndian.PutUint32(countBuf[:], uint32(len(results)))
		if _, err := m.Write(countBuf[:]); err != nil {
			return 0, 0, fmt.Errorf("failed to send oprf result count: %v: %w", err, syscall.EIO)
		}
		for _, r := range results {
			var idxBuf [4]byte
			binary.BigEndian.PutUint32(idxBuf[:], uint32(r.ShareIndex))
			if _, err := m.Write(idxBuf[:]); err != nil {
				return 0, 0, fmt.Errorf("failed to send oprf share index: %v: %w", err, syscall.EIO)
			}
			var lenBuf [4]byte
			binary.BigEndian.PutUint32(lenBuf[:], uint32(len(r.Eval)))
			if _, err := m.Write(lenBuf[:]); err != nil {
				return 0, 0, fmt.Errorf("failed to send oprf eval length: %v: %w", err, syscall.EIO)
			}
			if _, err := m.Write(r.Eval); err != nil {
				return 0, 0, fmt.Errorf("failed to send oprf eval: %v: %w", err, syscall.EIO)
			}
		}

		return 0, 0, ErrRequestHandled
	}

	return requestedMode, timestamp, nil
}

// SendReplicationMode is a helper for HandshakeServer to send the selected mode back.
func (m *MomoTCPCommunicator) SendReplicationMode(mode int) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Recovered from panic in SendReplicationMode: %v", r)
			err = fmt.Errorf("panic in SendReplicationMode: %v: %w", r, syscall.EIO)
		}
	}()

	var repModeBuf [16]byte
	if mode < 0 || mode > 9 {
		return fmt.Errorf("invalid replication mode %d: %w", mode, syscall.EBADMSG)
	}
	repModeBuf[0] = byte(mode + '0')
	if _, err := m.Write(repModeBuf[:1]); err != nil {
		return fmt.Errorf("failed to send replication mode: %v: %w", err, syscall.EIO)
	}
	return nil
}

// SendMetadata writes file metadata (hash, name, size) and returns the
// server's status (send payload or skip).
func (m *MomoTCPCommunicator) SendMetadata(meta *common.FileMetadata) (status int, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Recovered from panic in SendMetadata: %v", r)
			err = fmt.Errorf("panic in SendMetadata: %v: %w", r, syscall.EIO)
		}
	}()

	var metadataBuffer [hashLength + common.FileInfoLength + common.FileInfoLength]byte
	copy(metadataBuffer[0:hashLength], meta.Hash)

	wireName := meta.Name
	if meta.RemotePath != "" {
		normalized, normErr := common.NormalizeVirtualPath(meta.RemotePath)
		if normErr != nil {
			return 0, fmt.Errorf("invalid remote path: %w", normErr)
		}
		wireName = normalized + "/" + meta.Name
	}
	if len(wireName) > common.FileInfoLength {
		return 0, fmt.Errorf("metadata name exceeds limit: %w", syscall.ENAMETOOLONG)
	}

	// 🛡️ Sentinel: Reject carriage returns or line feeds in the path to prevent HTTP Request Smuggling (CRLF Injection).
	if strings.ContainsAny(wireName, "\r\n") {
		return 0, fmt.Errorf("invalid characters in wireName: %w", syscall.EBADMSG)
	}

	// 🛡️ Sentinel: URL-decode wireName to catch URL-encoded path traversal (e.g., ..%2ffile)
	decodedName, err := url.PathUnescape(wireName)
	if err != nil {
		return 0, fmt.Errorf("invalid wireName encoding: %w", syscall.EBADMSG)
	}

	// 🛡️ Sentinel: Validate path traversal on decoded name to catch URL-encoded bypasses.
	// ⚡ Bolt: Eliminate heap allocation by replacing strings.Split with strings.IndexByte
	remName := decodedName
	for {
		i := strings.IndexByte(remName, '/')
		if i == -1 {
			if common.HasPathTraversalChars(remName) {
				return 0, fmt.Errorf("path traversal in wireName: %w", syscall.EBADMSG)
			}
			break
		}
		if common.HasPathTraversalChars(remName[:i]) {
			return 0, fmt.Errorf("path traversal in wireName: %w", syscall.EBADMSG)
		}
		remName = remName[i+1:]
	}
	copy(metadataBuffer[hashLength:hashLength+common.FileInfoLength], common.PadString(wireName, common.FileInfoLength))

	var sizeBuf [common.FileInfoLength]byte
	sizeBytes := strconv.AppendInt(sizeBuf[:0], meta.Size, 10)
	copy(metadataBuffer[hashLength+common.FileInfoLength:], sizeBytes)

	if _, err := m.Write(metadataBuffer[:]); err != nil {
		return 0, fmt.Errorf("failed to send metadata: %v: %w", err, syscall.EIO)
	}

	// ⚡ Bolt: Read the metadata status code (1 byte) to determine if we should send the payload.
	var statusBuf [1]byte
	if _, err := io.ReadFull(io.LimitReader(m, 1), statusBuf[:]); err != nil {
		return 0, fmt.Errorf("failed to read metadata status: %v: %w", err, syscall.EBADMSG)
	}
	return int(statusBuf[0]), nil
}

// ReceiveMetadata reads file metadata sent by the peer.
func (m *MomoTCPCommunicator) ReceiveMetadata() (meta common.FileMetadata, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Recovered from panic in ReceiveMetadata: %v", r)
			if m != nil {
				m.Close() // Explicitly close the connection to prevent zombie sockets (Rule 43)
			}
			err = fmt.Errorf("panic in ReceiveMetadata: %v: %w", r, syscall.EIO)
		}
	}()

	var metadata common.FileMetadata
	var buffer [hashLength + common.FileInfoLength + common.FileInfoLength]byte

	if _, err := io.ReadFull(io.LimitReader(m, hashLength+common.FileInfoLength+common.FileInfoLength), buffer[:]); err != nil {
		return metadata, err
	}

	// 🛡️ Zero-Crash: Verify metadata buffer length bounds before slicing (Rule 4)
	if len(buffer) < hashLength+common.FileInfoLength+common.FileInfoLength {
		return metadata, fmt.Errorf("metadata buffer too small: %w", syscall.EBADMSG)
	}

	// ⚡ Bolt: Use common.TrimNullBytesString to eliminate string allocation overhead
	rawHash := common.TrimNullBytesString(buffer[:hashLength])
	// 🛡️ Sentinel: Reject carriage returns or line feeds to prevent downstream Protocol Injection.
	if strings.ContainsAny(rawHash, "\r\n") {
		return common.FileMetadata{}, fmt.Errorf("invalid hash: contains CRLF: %w", syscall.EBADMSG)
	}
	// 🛡️ Sentinel: Validate hash immediately to prevent path traversal in all downstream consumers.
	// We perform this on the raw extracted string before passing it to sanitization functions.
	if rawHash == "" || common.HasPathTraversalChars(rawHash) {
		return common.FileMetadata{}, fmt.Errorf("invalid hash: %s: %w", rawHash, syscall.EBADMSG)
	}
	metadata.Hash = common.SanitizeLog(rawHash)
	// ⚡ Bolt: Use common.TrimNullBytesString to eliminate string allocation overhead
	metadata.Name = common.TrimNullBytesString(buffer[hashLength : hashLength+common.FileInfoLength])
	// 🛡️ Sentinel: Reject carriage returns or line feeds to prevent downstream Protocol Injection.
	if strings.ContainsAny(metadata.Name, "\r\n") {
		return common.FileMetadata{}, fmt.Errorf("invalid name: contains CRLF: %w", syscall.EBADMSG)
	}

	// 🛡️ Sentinel: Validate name for path traversal (allow virtual directories via /)
	if err := common.ValidatePath(metadata.Name); err != nil {
		return common.FileMetadata{}, fmt.Errorf("invalid name: %w", err)
	}

	size, err := common.SafeParseInt(buffer[hashLength+common.FileInfoLength:])
	if err != nil {
		return metadata, err
	}
	metadata.Size = size

	return metadata, nil
}

// SendMetadataStatus is called by the server after receiving metadata.
func (m *MomoTCPCommunicator) SendMetadataStatus(status int) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Recovered from panic in SendMetadataStatus: %v", r)
			err = fmt.Errorf("panic in SendMetadataStatus: %v: %w", r, syscall.EIO)
		}
	}()

	if _, err := m.Write([]byte{byte(status)}); err != nil {
		return fmt.Errorf("failed to send metadata status: %v: %w", err, syscall.EIO)
	}
	return nil
}

// SendACK sends a server acknowledgment to the client.
func (m *MomoTCPCommunicator) SendACK(serverId int) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Recovered from panic in SendACK: %v", r)
			err = fmt.Errorf("panic in SendACK: %v: %w", r, syscall.EIO)
		}
	}()

	if serverId < 0 || serverId > 255 {
		return fmt.Errorf("invalid server ID %d: %w", serverId, syscall.EBADMSG)
	}

	// Fixed-length ACK: "ACK" + 1-byte server ID (issue #621).
	// This removes the variable-length decimal digits that required a fragile
	// 5ms deadline on the read side and could corrupt the next protocol message
	// when digits arrived in multiple segments.
	var ackBuf [4]byte
	ackBuf[0] = 'A'
	ackBuf[1] = 'C'
	ackBuf[2] = 'K'
	ackBuf[3] = byte(serverId)
	if _, err := m.Write(ackBuf[:]); err != nil {
		return fmt.Errorf("failed to send ACK: %v: %w", err, syscall.EIO)
	}
	return nil
}

// ReceiveACK waits for the server's acknowledgment.
func (m *MomoTCPCommunicator) ReceiveACK() (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Recovered from panic in ReceiveACK: %v", r)
			err = fmt.Errorf("panic in ReceiveACK: %v: %w", r, syscall.EIO)
		}
	}()

	var ackBuffer [4]byte
	if _, err := io.ReadFull(io.LimitReader(m, 4), ackBuffer[:]); err != nil {
		return fmt.Errorf("failed to read ACK: %v: %w", err, syscall.EBADMSG)
	}

	if !bytes.Equal(ackBuffer[:3], []byte("ACK")) {
		return fmt.Errorf("unexpected response: %s: %w", string(ackBuffer[:3]), syscall.EBADMSG)
	}

	return nil
}

// IsExternalClient reports whether the connection is from an external S3
// client rather than a momo-aware peer.
func (m *MomoTCPCommunicator) IsExternalClient() bool {
	return false
}

// ConfiguredBucket returns "" — native TCP/QUIC transports have no bucket
// concept (S3-only, R10 #938).
func (m *MomoTCPCommunicator) ConfiguredBucket() string {
	return ""
}

// IsPeer reports whether the connection was authenticated with the derived
// peer token (Secondary role) rather than the client auth token.
func (m *MomoTCPCommunicator) IsPeer() bool {
	return m.isPeer
}

// OnStorageError handles storage errors (e.g., ENOSPC) during native protocol
// file ingest. It writes the error code to the client and closes the connection.
func (m *MomoTCPCommunicator) OnStorageError(err error) error {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Panic recovered in OnStorageError: %v", r)
		}
	}()

	m.setControlWriteDeadline()
	defer m.clearWriteDeadline()

	if errors.Is(err, syscall.ENOSPC) {
		// Write error code byte for ENOSPC (issue #935, R7)
		if _, werr := m.Write([]byte{byte(syscall.ENOSPC)}); werr != nil {
			return fmt.Errorf("failed to write ENOSPC error: %v: %w", werr, syscall.EIO)
		}
		return err
	}
	return err
}
