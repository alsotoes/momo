package transport

import (
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/storage"
)

// nativeControlDeps holds the shared dependencies of the native TCP/QUIC
// control handlers.
type nativeControlDeps struct {
	store            storage.Store
	globalLister     GlobalLister
	leaseAcquirer    LeaseAcquirer
	deletePropagator DeletePropagator
	metricsHook      MetricsHook
	oprfService      OPRFService
	feedbackSink     UploadFeedbackSink
	isPeer           bool
}

type nativeControlConn interface {
	io.Reader
	io.Writer
	writeAuditLog(operation, resource, outcome string)
	setControlWriteDeadline()
	setControlReadDeadline()
	setOperationReadDeadline()
	clearWriteDeadline()
	controlTimeoutOrDefault() time.Duration
	operationTimeoutOrDefault() time.Duration
}

func serveNativeControl(conn nativeControlConn, deps *nativeControlDeps, mode int) error {
	switch mode {
	case common.ModeList:
		return serveNativeList(conn, deps)
	case common.ModeDelete:
		return serveNativeDelete(conn, deps)
	case common.ModeGet:
		return serveNativeGet(conn, deps)
	case common.ModeOPRFEval:
		return serveNativeOPRF(conn, deps)
	case common.ModeReplicationFeedback:
		return serveNativeFeedback(conn, deps)
	default:
		return fmt.Errorf("unsupported native control mode: %d: %w", mode, syscall.EBADMSG)
	}
}

func serveNativeList(conn nativeControlConn, deps *nativeControlDeps) error {
	// CVE-001: Restrict LIST to peer connections only.
	if !deps.isPeer {
		conn.setControlWriteDeadline()
		var emptyCount [4]byte
		binary.BigEndian.PutUint32(emptyCount[:], 0)
		if _, err := conn.Write(emptyCount[:]); err != nil {
			return fmt.Errorf("failed to send empty list count: %v: %w", err, syscall.EIO)
		}
		return ErrRequestHandled
	}
	if deps.store == nil {
		return fmt.Errorf("storage store not initialized")
	}
	var files []common.FileMetadata
	var err error
	if deps.globalLister != nil {
		files, err = deps.globalLister.GlobalList(conn.controlTimeoutOrDefault())
	} else {
		files, err = deps.store.List()
	}
	if err != nil {
		return fmt.Errorf("failed to list files: %w", err)
	}

	conn.setControlWriteDeadline()
	var countBuf [4]byte
	binary.BigEndian.PutUint32(countBuf[:], uint32(len(files)))
	if _, err := conn.Write(countBuf[:]); err != nil {
		return fmt.Errorf("failed to send file count: %w", err)
	}
	if err := writeNativeListEntries(conn, files); err != nil {
		return err
	}
	conn.writeAuditLog("ListObjects", "*", "success")
	return ErrRequestHandled
}

func writeNativeListEntries(conn io.Writer, files []common.FileMetadata) error {
	for _, file := range files {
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
			return fmt.Errorf("failed to format file size: %v: %w", err, syscall.EINVAL)
		}
		if _, err := conn.Write(packet[:]); err != nil {
			return fmt.Errorf("failed to write metadata packet: %v: %w", err, syscall.EIO)
		}
	}
	return nil
}

func serveNativeDelete(conn nativeControlConn, deps *nativeControlDeps) error {
	if deps.store == nil {
		return fmt.Errorf("storage store not initialized")
	}
	conn.setControlReadDeadline()
	var deleteStart time.Time
	if lr, ok := deps.metricsHook.(LatencyRecorder); ok && lr.LatencyEnabled() {
		deleteStart = time.Now()
	}
	fileName, err := validateNativeDeleteTarget(conn, deps)
	if err != nil {
		return err
	}
	release, err := acquireNativeDeleteLease(conn, deps, fileName)
	if err != nil {
		return err
	}
	if release != nil {
		defer release()
	}
	if err := deleteNativeBlob(conn, deps, fileName); err != nil {
		return err
	}
	propagateNativeDelete(conn, deps, fileName)
	recordNativeDeleteMetrics(deps, deleteStart)
	if err := writeStatusByte(conn, '0'); err != nil {
		return err
	}
	conn.writeAuditLog("DeleteObject", fileName, "success")
	return ErrRequestHandled
}

func validateNativeDeleteTarget(conn nativeControlConn, deps *nativeControlDeps) (string, error) {
	fileName, providedHash, err := readNativeTarget(conn, "delete")
	if err != nil {
		return "", err
	}
	if strings.Contains(fileName, "..") || strings.Contains(fileName, "\\") {
		conn.setControlWriteDeadline()
		if err := writeStatusByte(conn, '1'); err != nil {
			return "", err
		}
		return "", fmt.Errorf("invalid delete target traversal: %s: %w", fileName, syscall.EBADMSG)
	}
	expectedHash, hashErr := deps.store.GetHashForName(fileName)
	if hashErr != nil || expectedHash != providedHash {
		conn.setControlWriteDeadline()
		if err := writeStatusByte(conn, '1'); err != nil {
			return "", err
		}
		return "", ErrRequestHandled
	}
	return fileName, nil
}

func deleteNativeBlob(conn nativeControlConn, deps *nativeControlDeps, fileName string) error {
	err := deps.store.Delete(fileName)
	conn.setControlWriteDeadline()
	if err == nil {
		return nil
	}
	if e := writeStatusByte(conn, '1'); e != nil {
		return e
	}
	return fmt.Errorf("failed to delete file: %w", err)
}

func propagateNativeDelete(conn nativeControlConn, deps *nativeControlDeps, fileName string) {
	if deps.deletePropagator == nil {
		return
	}
	if pErr := deps.deletePropagator.PropagateDelete(fileName, conn.controlTimeoutOrDefault()); pErr != nil {
		log.Printf("P2P delete propagation for %s partially failed: %v", common.SanitizeLog(fileName), pErr)
	}
}

func recordNativeDeleteMetrics(deps *nativeControlDeps, start time.Time) {
	if deps.metricsHook == nil {
		return
	}
	deps.metricsHook.IncDeletes()
	if lr, ok := deps.metricsHook.(LatencyRecorder); ok && lr.LatencyEnabled() {
		lr.RecordRequestLatency("delete", time.Since(start))
	}
}

func acquireNativeDeleteLease(conn nativeControlConn, deps *nativeControlDeps, fileName string) (func(), error) {
	if deps.leaseAcquirer == nil {
		return nil, nil
	}
	if err := deps.leaseAcquirer.AcquireLease(fileName, conn.operationTimeoutOrDefault()); err != nil {
		conn.setControlWriteDeadline()
		if e := writeStatusByte(conn, '1'); e != nil {
			return nil, e
		}
		return nil, fmt.Errorf("failed to acquire lease for delete: %w", err)
	}
	return func() { _ = deps.leaseAcquirer.ReleaseLease(fileName) }, nil
}

func serveNativeGet(conn nativeControlConn, deps *nativeControlDeps) error {
	if deps.store == nil {
		return fmt.Errorf("storage store not initialized")
	}
	conn.setControlReadDeadline()
	var downloadStart time.Time
	if lr, ok := deps.metricsHook.(LatencyRecorder); ok && lr.LatencyEnabled() {
		downloadStart = time.Now()
	}
	fileName, providedHash, err := readNativeTarget(conn, "get")
	if err != nil {
		return err
	}
	if strings.Contains(fileName, "..") || strings.Contains(fileName, "\\") {
		conn.setControlWriteDeadline()
		if err := writeStatusByte(conn, '1'); err != nil {
			return err
		}
		return fmt.Errorf("invalid get target traversal: %s: %w", fileName, syscall.EBADMSG)
	}
	expectedHash, hashErr := deps.store.GetHashForName(fileName)
	if hashErr != nil || expectedHash != providedHash {
		conn.setControlWriteDeadline()
		if err := writeStatusByte(conn, '1'); err != nil {
			return err
		}
		return ErrRequestHandled
	}
	return streamNativeGet(conn, deps, fileName, downloadStart)
}

func readNativeTarget(conn io.Reader, op string) (string, string, error) {
	var requestBuf [128]byte
	if _, err := io.ReadFull(conn, requestBuf[:]); err != nil {
		return "", "", fmt.Errorf("failed to read %s target: %w", op, err)
	}
	return common.TrimNullBytesString(requestBuf[:64]), common.TrimNullBytesString(requestBuf[64:128]), nil
}

func streamNativeGet(conn nativeControlConn, deps *nativeControlDeps, fileName string, downloadStart time.Time) error {
	rc, meta, err := deps.store.Get(fileName)
	conn.setControlWriteDeadline()
	if err != nil {
		if err == syscall.ENOENT || os.IsNotExist(err) {
			if e := writeStatusByte(conn, '1'); e != nil {
				return e
			}
			return ErrRequestHandled
		}
		if e := writeStatusByte(conn, '2'); e != nil {
			return e
		}
		return fmt.Errorf("failed to read file: %w", err)
	}
	defer func() { _ = rc.Close() }()

	var respBuf [65]byte
	respBuf[0] = '0'
	if err := common.WritePaddedInt(respBuf[1:], meta.Size, 64); err != nil {
		return fmt.Errorf("failed to format GET file size: %v: %w", err, syscall.EINVAL)
	}
	if _, err := conn.Write(respBuf[:]); err != nil {
		return fmt.Errorf("failed to send get ACK: %v: %w", err, syscall.EIO)
	}
	conn.clearWriteDeadline()
	if _, err := io.Copy(conn, rc); err != nil {
		return fmt.Errorf("failed to stream file payload: %w", err)
	}
	if deps.metricsHook != nil {
		deps.metricsHook.IncDownloads()
		deps.metricsHook.AddBytesDownloaded(uint64(meta.Size))
		if !downloadStart.IsZero() {
			deps.metricsHook.(LatencyRecorder).RecordRequestLatency("download", time.Since(downloadStart))
		}
	}
	conn.writeAuditLog("GetObject", fileName, "success")
	return ErrRequestHandled
}

func serveNativeOPRF(conn nativeControlConn, deps *nativeControlDeps) error {
	if deps.oprfService == nil {
		conn.setControlWriteDeadline()
		var zeroCount [4]byte
		_, _ = conn.Write(zeroCount[:])
		return fmt.Errorf("oprf service not configured: %w", syscall.ENOTSUP)
	}
	conn.setOperationReadDeadline()
	var blinded [32]byte
	if _, err := io.ReadFull(conn, blinded[:]); err != nil {
		return fmt.Errorf("failed to read blinded tag: %v: %w", err, syscall.EBADMSG)
	}
	results, err := deps.oprfService.EvaluateOPRF(blinded[:], conn.operationTimeoutOrDefault())
	if err != nil {
		conn.setControlWriteDeadline()
		var zeroCount [4]byte
		_, _ = conn.Write(zeroCount[:])
		return fmt.Errorf("oprf evaluation failed: %w", err)
	}
	if err := writeNativeOPRFResults(conn, results); err != nil {
		return err
	}
	return ErrRequestHandled
}

func writeNativeOPRFResults(conn nativeControlConn, results []OPRFEvalResult) error {
	conn.setControlWriteDeadline()
	var countBuf [4]byte
	binary.BigEndian.PutUint32(countBuf[:], uint32(len(results)))
	if _, err := conn.Write(countBuf[:]); err != nil {
		return fmt.Errorf("failed to send oprf result count: %v: %w", err, syscall.EIO)
	}
	for _, r := range results {
		var idxBuf [4]byte
		binary.BigEndian.PutUint32(idxBuf[:], uint32(r.ShareIndex))
		if _, err := conn.Write(idxBuf[:]); err != nil {
			return fmt.Errorf("failed to send oprf share index: %v: %w", err, syscall.EIO)
		}
		var lenBuf [4]byte
		binary.BigEndian.PutUint32(lenBuf[:], uint32(len(r.Eval)))
		if _, err := conn.Write(lenBuf[:]); err != nil {
			return fmt.Errorf("failed to send oprf eval length: %v: %w", err, syscall.EIO)
		}
		if _, err := conn.Write(r.Eval); err != nil {
			return fmt.Errorf("failed to send oprf eval: %v: %w", err, syscall.EIO)
		}
	}
	return nil
}
