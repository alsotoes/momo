package transport

import (
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/storage"
)

// PinStore is the capability interface the S3 gateway needs for GC pinning
// (#1577, implemented by *storage.CASStore). Pins protect blobs from GC and
// orphan deletion; they sit below Object Lock, which stays authoritative for
// locked versions.
type PinStore interface {
	Pin(hash, identity, reason string, expiresAt time.Time) error
	Unpin(hash, identity string) error
	PinInfo(hash string) (storage.PinRecord, error)
}

// msgPinsUnsupported is the honest-501 message used by pin routes on stores
// without the pin capability.
const msgPinsUnsupported = "Object pinning is not supported by this storage backend."

// Headers carrying optional pin attributes on PUT ?pin.
const (
	headerPinReason  = "X-Momo-Pin-Reason"
	headerPinExpiry  = "X-Momo-Pin-Expiry"
	pinDefaultReason = "s3-pin"
)

type pinInfoResultXML struct {
	XMLName   xml.Name `xml:"PinInfoResult"`
	Hash      string   `xml:"Hash"`
	Identity  string   `xml:"Identity"`
	Reason    string   `xml:"Reason"`
	CreatedAt string   `xml:"CreatedAt"`
	ExpiresAt string   `xml:"ExpiresAt,omitempty"`
}

// pinIdentity names the caller recorded on the pin: the authenticated tenant
// when multi-tenancy resolved one, else the gateway's generic identity.
func (m *S3Communicator) pinIdentity() string {
	if m.tenantID != "" {
		return m.tenantID
	}
	return "s3-client"
}

// resolvePinHash resolves key to its current object hash, writing a 404 when
// the object does not exist.
func (m *S3Communicator) resolvePinHash(key string) (string, error) {
	meta, err := m.store.GetMeta(key)
	if err == nil && meta.Hash != "" {
		return meta.Hash, nil
	}
	m.setWriteDeadline5()
	_, _ = writeS3Error(m.conn, http.StatusNotFound, "NoSuchKey", "The specified key does not exist.", key)
	if err == nil {
		err = syscall.ENOENT
	}
	return "", fmt.Errorf("pin target %s: %w", common.SanitizeLog(key), err)
}

// pinErrorStatus maps a storage pin error onto an HTTP status/code.
func pinErrorStatus(err error) (int, string, string) {
	if errors.Is(err, syscall.EINVAL) {
		return http.StatusBadRequest, "InvalidArgument", "The pin request is invalid."
	}
	return http.StatusInternalServerError, "InternalError", "Pin operation failed."
}

// pinInfoXML converts a PinRecord into its response form.
func pinInfoXML(rec storage.PinRecord) pinInfoResultXML {
	out := pinInfoResultXML{
		Hash:      rec.Hash,
		Identity:  rec.Identity,
		Reason:    rec.Reason,
		CreatedAt: time.Unix(0, rec.CreatedAt).UTC().Format(time.RFC3339),
	}
	if rec.ExpiresAt > 0 {
		out.ExpiresAt = time.Unix(0, rec.ExpiresAt).UTC().Format(time.RFC3339)
	}
	return out
}

// handlePutPin answers PUT /{bucket}/{key}?pin (#1577): pin the object's
// current hash. Optional X-Momo-Pin-Reason and X-Momo-Pin-Expiry (RFC3339)
// headers carry the reason and an expiry.
func (m *S3Communicator) handlePutPin(req *http.Request, bucket, key string) (int, int64, error) {
	if m.pins == nil {
		return 0, 0, m.rejectPinsUnsupported(key)
	}
	hash, err := m.resolvePinHash(key)
	if err != nil {
		return 0, 0, err
	}
	reason := req.Header.Get(headerPinReason)
	if reason == "" {
		reason = pinDefaultReason
	}
	var expiresAt time.Time
	if raw := req.Header.Get(headerPinExpiry); raw != "" {
		parsed, perr := time.Parse(time.RFC3339, raw)
		if perr != nil {
			m.setWriteDeadline5()
			_, _ = writeS3Error(m.conn, http.StatusBadRequest, "InvalidArgument", "X-Momo-Pin-Expiry must be an RFC3339 timestamp.", key)
			return 0, 0, fmt.Errorf("invalid pin expiry %q: %w", common.SanitizeLog(raw), syscall.EINVAL)
		}
		expiresAt = parsed
	}
	if err := m.pins.Pin(hash, m.pinIdentity(), reason, expiresAt); err != nil {
		status, code, msg := pinErrorStatus(err)
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, status, code, msg, key)
		return 0, 0, fmt.Errorf("pin %s: %w", common.SanitizeLog(key), err)
	}
	rec, ierr := m.pins.PinInfo(hash)
	if ierr != nil {
		status, code, msg := pinErrorStatus(ierr)
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, status, code, msg, key)
		return 0, 0, fmt.Errorf("read pin %s: %w", common.SanitizeLog(key), ierr)
	}
	m.writeAuditLog("PinObject", bucket+"/"+key, "success")
	return 0, 0, m.writeXMLResult(pinInfoXML(rec))
}

// handleGetPin answers GET /{bucket}/{key}?pin (#1577): report the active pin.
func (m *S3Communicator) handleGetPin(bucket, key string) (int, int64, error) {
	if m.pins == nil {
		return 0, 0, m.rejectPinsUnsupported(key)
	}
	hash, err := m.resolvePinHash(key)
	if err != nil {
		return 0, 0, err
	}
	rec, err := m.pins.PinInfo(hash)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			m.setWriteDeadline5()
			_, _ = writeS3Error(m.conn, http.StatusNotFound, "NoSuchPin", "The specified object has no active pin.", key)
			return 0, 0, fmt.Errorf("object %s is not pinned: %w", common.SanitizeLog(key), err)
		}
		status, code, msg := pinErrorStatus(err)
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, status, code, msg, key)
		return 0, 0, fmt.Errorf("read pin %s: %w", common.SanitizeLog(key), err)
	}
	return 0, 0, m.writeXMLResult(pinInfoXML(rec))
}

// handleDeletePin answers DELETE /{bucket}/{key}?pin (#1577): release the pin.
func (m *S3Communicator) handleDeletePin(bucket, key string) (int, int64, error) {
	if m.pins == nil {
		return 0, 0, m.rejectPinsUnsupported(key)
	}
	hash, err := m.resolvePinHash(key)
	if err != nil {
		return 0, 0, err
	}
	if err := m.pins.Unpin(hash, m.pinIdentity()); err != nil {
		status, code, msg := pinErrorStatus(err)
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, status, code, msg, key)
		return 0, 0, fmt.Errorf("unpin %s: %w", common.SanitizeLog(key), err)
	}
	m.writeAuditLog("UnpinObject", bucket+"/"+key, "success")
	_, _ = m.conn.Write([]byte("HTTP/1.1 204 No Content" + s3ConnClose))
	return 0, 0, ErrRequestHandled
}

// rejectPinsUnsupported answers 501 NotImplemented when the storage backend
// has no pin capability.
func (m *S3Communicator) rejectPinsUnsupported(resource string) (err error) {
	defer common.RecoverErr("S3 rejectPinsUnsupported", &err)
	_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, werr := writeS3Error(m.conn, http.StatusNotImplemented, "NotImplemented", msgPinsUnsupported, resource); werr != nil {
		return fmt.Errorf("failed to write 501 response: %v: %w", werr, syscall.ENOTSUP)
	}
	return fmt.Errorf("pin store unavailable: %w", syscall.ENOTSUP)
}
