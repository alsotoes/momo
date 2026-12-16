package transport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/quic-go/quic-go"
)

var (
	// ErrRequestHandled indicates the request was completely handled at the gateway layer
	// and requires no further replication payload sequence in the server daemon.
	ErrRequestHandled = errors.New("request handled gracefully")
	// ErrOPRFUnsupported indicates the connection (e.g. an external S3 client)
	// cannot perform threshold-OPRF evaluation.
	ErrOPRFUnsupported = errors.New("oprf evaluation not supported on this connection")
)

const (
	// MetadataStatusSendPayload indicates the client should proceed with file transfer.
	MetadataStatusSendPayload = 1
	// MetadataStatusSkipPayload indicates the server already has the content (deduplication).
	MetadataStatusSkipPayload = 2
)

// encodeRequestedModeByte encodes the handshake requested-mode field (issue #622).
// Numeric replication modes (0-9) are sent as their ASCII digit; letter modes
// (ModeList 'L', ModeDelete 'D', ModeGet 'G', ModeOPRFEval 'O') are sent as the
// raw byte so the server's letter-mode decoder can match them.
func encodeRequestedModeByte(requestedMode int) (byte, error) {
	switch requestedMode {
	case common.ModeList, common.ModeDelete, common.ModeGet, common.ModeOPRFEval, common.ModeReplicationFeedback:
		return byte(requestedMode), nil
	}
	if requestedMode < 0 || requestedMode > 9 {
		return 0, fmt.Errorf("invalid requested mode %d: %w", requestedMode, syscall.EBADMSG)
	}
	return byte(requestedMode + '0'), nil
}

// UploadFeedbackSink records trusted native-client PrimarySplay end-to-end
// upload feedback (#1474). It is attached only to authenticated native
// communicators; S3/external surfaces never receive one.
type UploadFeedbackSink interface {
	RecordUploadFeedback(fb common.UploadFeedback) error
}

// UploadFeedbackSender is an optional Communicator capability for trusted
// native clients to report a PrimarySplay upload outcome.
type UploadFeedbackSender interface {
	SendUploadFeedback(authToken string, timestamp int64, fb common.UploadFeedback) error
}

// GlobalLister enables scatter-gather list queries across the cluster.
// When set on a Communicator, list operations aggregate results from all peers.
type GlobalLister interface {
	// GlobalList aggregates file metadata from all cluster peers within the timeout.
	GlobalList(timeout time.Duration) ([]common.FileMetadata, error)
}

// LeaseAcquirer enables lease-based consensus for destructive operations.
// When set on a Communicator, delete operations acquire a lease before proceeding.
type LeaseAcquirer interface {
	// AcquireLease requests an exclusive lease for the key within the timeout.
	AcquireLease(key string, timeout time.Duration) error
	// ReleaseLease releases a previously acquired lease for the key.
	ReleaseLease(key string) error
}

// DeletePropagator enables P2P propagation of delete operations across the cluster.
// When set on a Communicator, delete operations fan out to all peers.
type DeletePropagator interface {
	// PropagateDelete fans out a delete operation for the key to all cluster peers.
	PropagateDelete(key string, timeout time.Duration) error
}

// MetricsHook enables metrics instrumentation in the transport layer.
// When set on a Communicator, download/delete/error counters are incremented
// directly at the point of operation, without requiring the server daemon
// to plumb the collector through every code path.
type MetricsHook interface {
	// IncDownloads increments the download counter.
	IncDownloads()
	// IncDeletes increments the delete counter.
	IncDeletes()
	// AddBytesDownloaded adds n bytes to the downloaded-byte counter.
	AddBytesDownloaded(n uint64)
	// IncReplication increments the replication counter.
	IncReplication()
	// IncErrors increments the error counter.
	IncErrors()
}

// DenialReporter is the optional hook for refusals, which by definition complete
// no operation and therefore never reach the success counters (#1319). Hooks that
// do not implement it are simply not counted.
type DenialReporter interface {
	// IncAuthzDenial records an authorization refusal.
	IncAuthzDenial()
	// IncQuotaRefusal records a refusal caused by a tenant quota.
	IncQuotaRefusal()
}

// LatencyRecorder is the optional R5 phase 4 histogram hook implemented by the
// MetricsCollector. Communicators must type-assert before capturing time.Now()
// so disabled histograms carry zero timing overhead (#933).
type LatencyRecorder interface {
	// LatencyEnabled reports whether latency histograms are enabled.
	LatencyEnabled() bool
	// RecordRequestLatency records a request latency observation for the operation.
	RecordRequestLatency(op string, d time.Duration)
}

// OPRFEvalResult is one daemon's share evaluation returned to a client that
// requested a threshold-OPRF evaluation. The client combines evaluations from
// `threshold` distinct shares and unblinds them to derive the content key.
type OPRFEvalResult struct {
	// ShareIndex is the Shamir evaluation point (daemon index + 1) used.
	ShareIndex int
	// Eval is the encoded group element result of the share evaluation.
	Eval []byte
}

// OPRFService evaluates a blinded dedup tag across the daemon quorum over the
// P2P transport. When set on a Communicator, the server handles ModeOPRFEval
// requests by delegating to this service. It fails closed by returning an
// error when fewer than the configured threshold evaluations are available.
type OPRFService interface {
	// EvaluateOPRF evaluates a blinded dedup tag across the daemon quorum and
	// returns the collected share evaluations within the timeout.
	EvaluateOPRF(blinded []byte, timeout time.Duration) ([]OPRFEvalResult, error)
}

// ChecksumProvider lets an ingest surface expose additive integrity checksum
// expectations and encode a verification failure to its client. The shared
// ingest path (getFile) verifies the expectations centrally, so the protocol
// stays a pure adapter (issue #903). Surfaces without additive checksums may
// simply return nil expectations and a no-op mismatch hook.
type ChecksumProvider interface {
	// ChecksumExpectations returns the additive integrity checksum expectations
	// for the current ingest, or nil when none are present.
	ChecksumExpectations() []common.ChecksumRef
	// OnIntegrityChecksumMismatch encodes a verification failure to the client.
	OnIntegrityChecksumMismatch() error
}

// Communicator defines a transport-agnostic interface for Momo protocol operations.
// It encapsulates the handshake, metadata exchange, and file transfer logic.
type Communicator interface {
	io.ReadWriteCloser

	// SetAbsoluteDeadline sets a hard deadline for all subsequent operations.
	SetAbsoluteDeadline(t interface{}) error

	// HandshakeClient performs the client-side handshake: sends AuthToken + Timestamp + RequestedMode,
	// and receives the confirmed replication mode from the server.
	HandshakeClient(authToken string, timestamp int64, requestedMode int) (replicationMode int, err error)

	// HandshakeServer performs the server-side handshake: receives AuthToken + Timestamp + RequestedMode,
	// validates the token, and returns the timestamp and requested mode.
	HandshakeServer(expectedAuthToken []byte) (replicationMode int, timestamp int64, err error)

	// SendReplicationMode sends the chosen replication mode back to the client.
	SendReplicationMode(mode int) error

	// SendMetadata sends file metadata (Hash, Name, Size) to the peer
	// and returns a status code (MetadataStatusSendPayload or MetadataStatusSkipPayload).
	SendMetadata(meta *common.FileMetadata) (int, error)

	// ReceiveMetadata receives file metadata from the peer.
	ReceiveMetadata() (common.FileMetadata, error)

	// SendMetadataStatus sends the status code back to the client after receiving metadata.
	SendMetadataStatus(status int) error

	// SendACK sends a server acknowledgment to the client.
	SendACK(serverId int) error

	// ReceiveACK waits for a server acknowledgment.
	ReceiveACK() error

	// RemoteAddr returns the address of the remote peer.
	RemoteAddr() net.Addr

	// IsExternalClient returns true if the connection is from an external S3 client
	// (e.g., aws-cli) that does not understand the momo protocol. The server uses
	// this to determine if client-side replication modes should be downgraded.
	IsExternalClient() bool

	// ConfiguredBucket returns the single S3 bucket name this gateway exposes
	// ("" in legacy flat-namespace mode). Used by the ingest hook that records
	// object versions (R10, #938).
	ConfiguredBucket() string

	// IsPeer returns true if the connection was authenticated using the derived
	// peer token rather than the client auth token. The server uses this to
	// distinguish peer-to-peer connections (Secondary role) from direct client
	// connections (Primary role), replacing the insecure timestamp-based check.
	IsPeer() bool

	// SendOPRFEval performs a threshold-OPRF evaluation request on this
	// connection: it sends a blinded dedup tag and returns the share
	// evaluations collected from the daemon quorum. The caller combines and
	// unblinds them to derive the content key, so no daemon ever sees the
	// unblinded tag. It fails closed (returns an error) when fewer than
	// threshold distinct evaluations are available.
	SendOPRFEval(authToken string, timestamp int64, blinded []byte, threshold int) ([]OPRFEvalResult, error)

	// OnStorageError is invoked when the server encounters a storage error
	// (e.g., ENOSPC) during a file ingest operation. It should encode the
	// error to the client and close the connection appropriately.
	// Returns the error to signal that the operation failed.
	OnStorageError(err error) error
}

// MomoListener defines a transport-agnostic interface for accepting new Momo connections.
type MomoListener interface {
	// Accept waits for and returns the next Momo connection.
	Accept() (Communicator, error)
	// Close closes the listener.
	Close() error
	// Addr returns the listener's network address.
	Addr() net.Addr
}

// TCPListener wraps a standard net.Listener to implement the MomoListener interface.
// It adapts accepted net.Conn values into Communicators via the ProtocolFactory.
type TCPListener struct {
	net.Listener
	factory *ProtocolFactory
}

// Accept waits for and returns the next Momo connection, adapting the
// underlying net.Conn into a Communicator.
func (l *TCPListener) Accept() (Communicator, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	comm, err := l.factory.NewCommunicator(conn)
	if err != nil {
		conn.Close()
		return nil, err
	}
	return comm, nil
}

// QUICListener wraps a quic.Listener to implement the MomoListener interface.
// It accepts a stream on each connection and adapts it into a Communicator.
type QUICListener struct {
	*quic.Listener
	factory       *ProtocolFactory
	acceptTimeout time.Duration
}

func (l *QUICListener) acceptTimeoutOrDefault() time.Duration {
	if l.acceptTimeout > 0 {
		return l.acceptTimeout
	}
	if l.factory != nil {
		return l.factory.cfg.QUICAcceptTimeout()
	}
	return common.DefaultQUICAcceptTimeout
}

func (l *QUICListener) s3HeaderTimeout() time.Duration {
	if l.factory != nil {
		return l.factory.cfg.S3ReadHeaderTimeout()
	}
	return common.DefaultS3ReadHeaderTimeout
}

const (
	// quicCloseGracePeriod gives the peer time to drain stream data before the
	// underlying QUIC connection is torn down (issue #623). It runs synchronously
	// in Close so it always executes, unlike the previous fire-and-forget goroutine.
	quicCloseGracePeriod = 100 * time.Millisecond
)

// Accept waits for and returns the next Momo connection, adapting the
// accepted QUIC stream into a Communicator.
func (l *QUICListener) Accept() (Communicator, error) {
	acceptTimeout := l.acceptTimeoutOrDefault()
	ctx, cancel := context.WithTimeout(context.Background(), acceptTimeout)
	defer cancel()
	conn, err := l.Listener.Accept(ctx)
	if err != nil {
		return nil, err
	}
	streamCtx, streamCancel := context.WithTimeout(context.WithoutCancel(ctx), acceptTimeout)
	defer streamCancel()
	stream, err := conn.AcceptStream(streamCtx)
	if err != nil {
		conn.CloseWithError(0, "accept stream timeout")
		return nil, err
	}
	if l.factory.cfg.Global.Protocol == "s3-quic" {
		return newS3Communicator(NewQUICNetConn(stream, conn), l.s3HeaderTimeout()), nil
	}
	m := newMomoQUICCommunicator(stream, conn, l.factory.cfg.NativeControlTimeout(), l.factory.cfg.NativeOperationTimeout(), l.factory.cfg.IdleTimeout())
	m.SetChallengeResponse(l.factory.useChallengeResp)
	return m, nil
}
