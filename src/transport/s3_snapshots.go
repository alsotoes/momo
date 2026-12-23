package transport

import (
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/storage"
)

// SnapshotStore is the capability interface the S3 gateway needs for bucket
// metadata snapshots (#1578, implemented by *storage.CASStore). The gateway's
// single configured bucket is the daemon namespace (objects are stored under
// their bare keys), so the bucket snapshot maps onto the whole-store metadata
// snapshot API. Declared consumer-side so the gateway never depends on the
// concrete store.
type SnapshotStore interface {
	CreateMetadataSnapshot() (storage.BucketSnapshot, error)
	ListMetadataSnapshots() ([]storage.BucketSnapshot, error)
	RestoreMetadataSnapshot(id string) (int, error)
	DeleteMetadataSnapshot(id string) error
}

// msgSnapshotsUnsupported is the honest-501 message used by snapshot routes on
// stores without the snapshot capability.
const msgSnapshotsUnsupported = "Bucket snapshots are not supported by this storage backend."

// snapshotXML mirrors one <Snapshot> element in the list/create responses.
type snapshotXML struct {
	SnapshotID string `xml:"SnapshotId"`
	Bucket     string `xml:"Bucket,omitempty"`
	CreatedAt  string `xml:"CreatedAt"`
	Objects    int    `xml:"Objects"`
}

type createSnapshotResultXML struct {
	XMLName  xml.Name    `xml:"CreateSnapshotResult"`
	Snapshot snapshotXML `xml:"Snapshot"`
}

type listSnapshotsResultXML struct {
	XMLName   xml.Name      `xml:"ListSnapshotsResult"`
	Snapshots []snapshotXML `xml:"Snapshot"`
}

type restoreSnapshotResultXML struct {
	XMLName  xml.Name `xml:"RestoreSnapshotResult"`
	Restored int      `xml:"Restored"`
}

func snapshotToXML(s storage.BucketSnapshot) snapshotXML {
	return snapshotXML{
		SnapshotID: s.ID,
		Bucket:     s.Bucket,
		CreatedAt:  time.Unix(0, s.CreatedAt).UTC().Format(time.RFC3339),
		Objects:    s.Objects,
	}
}

// snapshotErrorStatus maps a storage snapshot error onto an HTTP status/code.
// EINVAL (bad id, object bound exceeded) is a client error; ENOENT is a
// missing snapshot; everything else is an internal error.
func snapshotErrorStatus(err error) (int, string, string) {
	switch {
	case errors.Is(err, syscall.EINVAL):
		return http.StatusBadRequest, "InvalidArgument", "The bucket snapshot request is invalid."
	case errors.Is(err, syscall.ENOENT):
		return http.StatusNotFound, "NoSuchSnapshot", "The specified snapshot does not exist."
	default:
		return http.StatusInternalServerError, "InternalError", "Bucket snapshot operation failed."
	}
}

// handleGetSnapshots answers GET /{bucket}?snapshots (#1578).
func (m *S3Communicator) handleGetSnapshots(bucket string) (int, int64, error) {
	snaps, err := m.snapshots.ListMetadataSnapshots()
	if err != nil {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusInternalServerError, "InternalError", "Failed to list bucket snapshots.", bucket)
		return 0, 0, fmt.Errorf("failed to list bucket snapshots: %w", err)
	}
	doc := listSnapshotsResultXML{Snapshots: make([]snapshotXML, 0, len(snaps))}
	for _, s := range snaps {
		doc.Snapshots = append(doc.Snapshots, snapshotToXML(s))
	}
	body, merr := xml.Marshal(doc)
	if merr != nil {
		return 0, 0, fmt.Errorf("encode snapshot list: %w: %v", syscall.EIO, merr)
	}
	body = append([]byte(xml.Header), body...)
	return 0, 0, m.writeRawResponse(xmlResponseHeaders(len(body)), body, nil)
}

// handlePutSnapshot answers PUT /{bucket}?snapshot (#1578): capture the bucket
// namespace as a metadata-only snapshot.
func (m *S3Communicator) handlePutSnapshot(bucket string) (int, int64, error) {
	snap, err := m.snapshots.CreateMetadataSnapshot()
	if err != nil {
		status, code, msg := snapshotErrorStatus(err)
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, status, code, msg, bucket)
		return 0, 0, fmt.Errorf("failed to create bucket snapshot: %w", err)
	}
	body, merr := xml.Marshal(createSnapshotResultXML{Snapshot: snapshotToXML(snap)})
	if merr != nil {
		return 0, 0, fmt.Errorf("encode snapshot: %w: %v", syscall.EIO, merr)
	}
	body = append([]byte(xml.Header), body...)
	m.writeAuditLog("CreateBucketSnapshot", bucket+"/"+snap.ID, "success")
	return 0, 0, m.writeRawResponse(xmlResponseHeaders(len(body)), body, nil)
}

// handlePostRestoreSnapshot answers POST /{bucket}?snapshot-restore&snapshot-id=...
// (#1578): reconcile the bucket namespace to the snapshot's metadata.
func (m *S3Communicator) handlePostRestoreSnapshot(bucket string, q url.Values) (int, int64, error) {
	id := q.Get("snapshot-id")
	if id == "" {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusBadRequest, "InvalidArgument", "Missing snapshot-id.", bucket)
		return 0, 0, fmt.Errorf("restore snapshot: missing snapshot-id: %w", syscall.EINVAL)
	}
	if !m.snapshotExists(id) {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusNotFound, "NoSuchSnapshot", "The specified snapshot does not exist.", bucket)
		return 0, 0, fmt.Errorf("restore snapshot %s: %w", common.SanitizeLog(id), syscall.ENOENT)
	}
	restored, err := m.snapshots.RestoreMetadataSnapshot(id)
	if err != nil {
		status, code, msg := snapshotErrorStatus(err)
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, status, code, msg, bucket)
		return 0, 0, fmt.Errorf("failed to restore snapshot %s: %w", common.SanitizeLog(id), err)
	}
	body, merr := xml.Marshal(restoreSnapshotResultXML{Restored: restored})
	if merr != nil {
		return 0, 0, fmt.Errorf("encode restore result: %w: %v", syscall.EIO, merr)
	}
	body = append([]byte(xml.Header), body...)
	m.writeAuditLog("RestoreBucketSnapshot", bucket+"/"+id, "success")
	return 0, 0, m.writeRawResponse(xmlResponseHeaders(len(body)), body, nil)
}

// handleDeleteSnapshot answers DELETE /{bucket}?snapshot&snapshot-id=... (#1578).
func (m *S3Communicator) handleDeleteSnapshot(bucket, id string) (int, int64, error) {
	if id == "" {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusBadRequest, "InvalidArgument", "Missing snapshot-id.", bucket)
		return 0, 0, fmt.Errorf("delete snapshot: missing snapshot-id: %w", syscall.EINVAL)
	}
	if !m.snapshotExists(id) {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusNotFound, "NoSuchSnapshot", "The specified snapshot does not exist.", bucket)
		return 0, 0, fmt.Errorf("delete snapshot %s: %w", common.SanitizeLog(id), syscall.ENOENT)
	}
	if err := m.snapshots.DeleteMetadataSnapshot(id); err != nil {
		status, code, msg := snapshotErrorStatus(err)
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, status, code, msg, bucket)
		return 0, 0, fmt.Errorf("failed to delete snapshot %s: %w", common.SanitizeLog(id), err)
	}
	m.writeAuditLog("DeleteBucketSnapshot", bucket+"/"+id, "success")
	_, _ = m.conn.Write([]byte("HTTP/1.1 204 No Content" + s3ConnClose))
	return 0, 0, ErrRequestHandled
}

// snapshotExists reports whether id is a known bucket snapshot.
func (m *S3Communicator) snapshotExists(id string) bool {
	snaps, err := m.snapshots.ListMetadataSnapshots()
	if err != nil {
		return false
	}
	for _, s := range snaps {
		if s.ID == id {
			return true
		}
	}
	return false
}

// rejectSnapshotsUnsupported answers 501 NotImplemented when the storage backend
// has no snapshot capability.
func (m *S3Communicator) rejectSnapshotsUnsupported(resource string) (err error) {
	defer common.RecoverErr("S3 rejectSnapshotsUnsupported", &err)
	_ = m.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, werr := writeS3Error(m.conn, http.StatusNotImplemented, "NotImplemented", msgSnapshotsUnsupported, resource); werr != nil {
		return fmt.Errorf("failed to write 501 response: %v: %w", werr, syscall.ENOTSUP)
	}
	return fmt.Errorf("snapshot store unavailable: %w", syscall.ENOTSUP)
}
