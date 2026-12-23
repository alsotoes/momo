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

// msgSnapshotNotFound is the shared 404 message for a missing snapshot id.
const msgSnapshotNotFound = "The specified snapshot does not exist."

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
		return http.StatusNotFound, "NoSuchSnapshot", msgSnapshotNotFound
	default:
		return http.StatusInternalServerError, "InternalError", "Bucket snapshot operation failed."
	}
}

// writeSnapshotStoreError maps err to an S3 error response and returns err
// wrapped with the operation label.
func (m *S3Communicator) writeSnapshotStoreError(bucket, op string, err error) error {
	status, code, msg := snapshotErrorStatus(err)
	m.setWriteDeadline5()
	_, _ = writeS3Error(m.conn, status, code, msg, bucket)
	return fmt.Errorf("%s: %w", op, err)
}

// writeXMLResult marshals doc with an XML header and writes a 200 response.
func (m *S3Communicator) writeXMLResult(doc any) error {
	body, err := xml.Marshal(doc)
	if err != nil {
		return fmt.Errorf("encode snapshot response: %w: %v", syscall.EIO, err)
	}
	body = append([]byte(xml.Header), body...)
	return m.writeRawResponse(xmlResponseHeaders(len(body)), body, nil)
}

// requireSnapshotID validates a snapshot-id query value and that it names a
// known snapshot; on failure it writes the S3 error and returns it.
func (m *S3Communicator) requireSnapshotID(bucket, id, op string) error {
	if id == "" {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusBadRequest, "InvalidArgument", "Missing snapshot-id.", bucket)
		return fmt.Errorf("%s snapshot: missing snapshot-id: %w", op, syscall.EINVAL)
	}
	if !m.snapshotExists(id) {
		m.setWriteDeadline5()
		_, _ = writeS3Error(m.conn, http.StatusNotFound, "NoSuchSnapshot", msgSnapshotNotFound, bucket)
		return fmt.Errorf("%s snapshot %s: %w", op, common.SanitizeLog(id), syscall.ENOENT)
	}
	return nil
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
	return 0, 0, m.writeXMLResult(doc)
}

// handlePutSnapshot answers PUT /{bucket}?snapshot (#1578): capture the bucket
// namespace as a metadata-only snapshot.
func (m *S3Communicator) handlePutSnapshot(bucket string) (int, int64, error) {
	snap, err := m.snapshots.CreateMetadataSnapshot()
	if err != nil {
		return 0, 0, m.writeSnapshotStoreError(bucket, "create bucket snapshot", err)
	}
	m.writeAuditLog("CreateBucketSnapshot", bucket+"/"+snap.ID, "success")
	return 0, 0, m.writeXMLResult(createSnapshotResultXML{Snapshot: snapshotToXML(snap)})
}

// handlePostRestoreSnapshot answers POST /{bucket}?snapshot-restore&snapshot-id=...
// (#1578): reconcile the bucket namespace to the snapshot's metadata.
func (m *S3Communicator) handlePostRestoreSnapshot(bucket string, q url.Values) (int, int64, error) {
	id := q.Get("snapshot-id")
	if err := m.requireSnapshotID(bucket, id, "restore"); err != nil {
		return 0, 0, err
	}
	restored, err := m.snapshots.RestoreMetadataSnapshot(id)
	if err != nil {
		return 0, 0, m.writeSnapshotStoreError(bucket, "restore bucket snapshot", err)
	}
	m.writeAuditLog("RestoreBucketSnapshot", bucket+"/"+id, "success")
	return 0, 0, m.writeXMLResult(restoreSnapshotResultXML{Restored: restored})
}

// handleDeleteSnapshot answers DELETE /{bucket}?snapshot&snapshot-id=... (#1578).
func (m *S3Communicator) handleDeleteSnapshot(bucket, id string) (int, int64, error) {
	if err := m.requireSnapshotID(bucket, id, "delete"); err != nil {
		return 0, 0, err
	}
	if err := m.snapshots.DeleteMetadataSnapshot(id); err != nil {
		return 0, 0, m.writeSnapshotStoreError(bucket, "delete bucket snapshot", err)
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

// handleSnapshotsRoute dispatches GET/PUT bucket snapshot requests.
func (m *S3Communicator) handleSnapshotsRoute(method string, q url.Values, bucket string) (bool, int, int64, error) {
	_, getList := q["snapshots"]
	_, putCreate := q["snapshot"]
	if method == http.MethodGet && !getList || method == http.MethodPut && !putCreate {
		return false, 0, 0, nil
	}
	if m.snapshots == nil {
		return true, 0, 0, m.rejectSnapshotsUnsupported(bucket)
	}
	var code int
	var ts int64
	var err error
	if method == http.MethodGet {
		code, ts, err = m.handleGetSnapshots(bucket)
	} else {
		code, ts, err = m.handlePutSnapshot(bucket)
	}
	return true, code, ts, err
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
