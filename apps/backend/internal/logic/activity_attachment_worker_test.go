package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
)

type cleanupStorage struct {
	deleted []string
	err     error
}

func (s *cleanupStorage) Put(context.Context, storage.PutObjectInput) (storage.ObjectInfo, error) {
	return storage.ObjectInfo{}, nil
}
func (s *cleanupStorage) Get(context.Context, string) ([]byte, error) { return nil, nil }
func (s *cleanupStorage) List(context.Context, string) ([]storage.ListedObject, error) {
	return nil, nil
}
func (s *cleanupStorage) SignURL(context.Context, string, int) (string, error) { return "", nil }
func (s *cleanupStorage) SignDownloadURL(context.Context, string, int, string, string) (string, error) {
	return "", nil
}
func (s *cleanupStorage) Delete(_ context.Context, key string) error {
	if s.err == nil {
		s.deleted = append(s.deleted, key)
	}
	return s.err
}

type cleanupObjects struct {
	rows    []*model.StorageObject
	marked  []string
	findErr error
	markErr error
}

func (m *cleanupObjects) Insert(context.Context, *model.StorageObject) error { return nil }
func (m *cleanupObjects) FindOne(context.Context, string) (*model.StorageObject, error) {
	return nil, model.ErrNotFound
}
func (m *cleanupObjects) FindOneByBucketKey(context.Context, string, string) (*model.StorageObject, error) {
	return nil, model.ErrNotFound
}
func (m *cleanupObjects) FindActiveByBucketKeyPrefix(context.Context, string, string) ([]*model.StorageObject, error) {
	return nil, nil
}
func (m *cleanupObjects) CountDraftsByCreatorAndExtraKey(context.Context, string, string, time.Time) (int, error) {
	return 0, nil
}

func (m *cleanupObjects) FindDraftBefore(context.Context, time.Time, int) ([]*model.StorageObject, error) {
	return m.rows, m.findErr
}
func (m *cleanupObjects) MarkDeleted(_ context.Context, id string) error {
	if m.markErr == nil {
		m.marked = append(m.marked, id)
	}
	return m.markErr
}
func (m *cleanupObjects) UpdateStatus(context.Context, string, string) error { return nil }

func (m *cleanupObjects) CleanupDraft(ctx context.Context, id string, _ time.Time, remove func(context.Context, string) error) (bool, error) {
	for _, row := range m.rows {
		if row == nil || row.Id != id || row.Status == "ACTIVE" || row.DeletedAt.Valid {
			continue
		}
		if err := remove(ctx, row.ObjectKey); err != nil {
			return false, err
		}
		if err := m.MarkDeleted(ctx, id); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

func TestCleanupOrphanStorageObjectsDoesNotDeleteNewlyActivatedObject(t *testing.T) {
	storageClient := &cleanupStorage{}
	objects := &cleanupObjects{rows: []*model.StorageObject{{Id: "object-1", ObjectKey: "active-file", Status: "ACTIVE"}}}
	service := &svc.ServiceContext{StorageClient: storageClient}
	service.StorageObjectsModel = objects
	cleanupOrphanStorageObjects(context.Background(), service, time.Now().UTC())
	if len(storageClient.deleted) != 0 || len(objects.marked) != 0 {
		t.Fatal("stale draft listing deleted an activated file")
	}
}

func TestCleanupOrphanStorageObjectsDeletesBytesBeforeMetadata(t *testing.T) {
	storageClient := &cleanupStorage{}
	objects := &cleanupObjects{rows: []*model.StorageObject{{Id: "object-1", ObjectKey: "artifact/dev/orphan.txt"}}}
	svcCtx := &svc.ServiceContext{StorageClient: storageClient}
	svcCtx.StorageObjectsModel = objects
	cleanupOrphanStorageObjects(context.Background(), svcCtx, time.Now().UTC())
	if len(storageClient.deleted) != 1 || storageClient.deleted[0] != "artifact/dev/orphan.txt" {
		t.Fatalf("deleted = %#v", storageClient.deleted)
	}
	if len(objects.marked) != 1 || objects.marked[0] != "object-1" {
		t.Fatalf("marked = %#v", objects.marked)
	}
}

func TestCleanupOrphanStorageObjectsKeepsMetadataWhenDeleteFails(t *testing.T) {
	storageClient := &cleanupStorage{err: errors.New("delete failed")}
	objects := &cleanupObjects{rows: []*model.StorageObject{{Id: "object-1", ObjectKey: "artifact/dev/orphan.txt"}}}
	svcCtx := &svc.ServiceContext{StorageClient: storageClient}
	svcCtx.StorageObjectsModel = objects
	cleanupOrphanStorageObjects(context.Background(), svcCtx, time.Now().UTC())
	if len(objects.marked) != 0 {
		t.Fatalf("metadata marked after failed delete: %#v", objects.marked)
	}
}

func TestCleanupOrphanStorageObjectsSkipsStorageWithoutDelete(t *testing.T) {
	objects := &cleanupObjects{rows: []*model.StorageObject{{Id: "object-1", ObjectKey: "artifact/dev/orphan.txt"}}}
	svcCtx := &svc.ServiceContext{StorageClient: attachmentBindingStorage{}}
	svcCtx.StorageObjectsModel = objects
	cleanupOrphanStorageObjects(context.Background(), svcCtx, time.Now().UTC())
	if len(objects.marked) != 0 {
		t.Fatalf("metadata marked for non-deleter: %#v", objects.marked)
	}
}
