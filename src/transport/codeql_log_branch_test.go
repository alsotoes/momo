package transport

import (
	"errors"
	"io"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/storage"
)

type metaPutFailStore struct{ *mockStore }

func (metaPutFailStore) PutS3Meta(string, map[string]string) error { return errors.New("meta failed") }

type versionFailStore struct{ VersioningStore }

func (versionFailStore) IsVersioned(string) (bool, error) { return true, nil }
func (versionFailStore) RecordVersion(string, string, string, int64) (string, error) {
	return "", errors.New("version failed")
}

type notificationFailStore struct{ NotificationStore }

func (notificationFailStore) DispatchNotification(string, string, string, storage.EventType, time.Time, int) (storage.NotificationOutcome, error) {
	return storage.NotificationOutcome{}, errors.New("dispatch failed")
}

func TestS3CommunicatorLogBranches(t *testing.T) {
	comm := newDirectS3(io.Discard, &tenantAuthStore{mockStore: &mockStore{}, quotaErr: errors.New("quota failed")})
	comm.tenantID = "tenant"
	comm.releaseTenantQuota("key\nline", 1)

	comm.SetDeletePropagator(ctrlPropagator{err: errors.New("prop failed")})
	comm.propagateDelete("key\nline")

	comm.SetStore(metaPutFailStore{&mockStore{}})
	comm.persistS3Checksum("key\nline", "hdr", "val", "algo")

	comm.versioning = versionFailStore{}
	if vid := comm.recordMultipartVersion("bucket", "key\nline", "hash", 1); vid != "" {
		t.Fatalf("expected empty version id, got %q", vid)
	}

	comm.notification = notificationFailStore{}
	comm.dispatchNotification("bucket", "key\nline", "", storage.EventObjectCreatedPut)
}

func TestWriteManifestMarshalFailureLogs(t *testing.T) {
	orig := marshalMultipartManifest
	marshalMultipartManifest = func(any) ([]byte, error) { return nil, errors.New("marshal failed") }
	defer func() { marshalMultipartManifest = orig }()
	writeManifest("upload\nid", &multipartUpload{spillDir: t.TempDir(), bucket: "b", key: "k", createdAt: time.Now()})
}
