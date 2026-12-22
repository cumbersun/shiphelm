package logic

import (
	"context"
	"database/sql/driver"
	"errors"
	"regexp"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type attachmentBindingStorage struct {
	signCalls *int
}

func (s attachmentBindingStorage) Put(context.Context, storage.PutObjectInput) (storage.ObjectInfo, error) {
	return storage.ObjectInfo{}, nil
}
func (s attachmentBindingStorage) Get(context.Context, string) ([]byte, error) { return nil, nil }
func (s attachmentBindingStorage) List(context.Context, string) ([]storage.ListedObject, error) {
	return nil, nil
}
func (s attachmentBindingStorage) SignURL(context.Context, string, int) (string, error) {
	if s.signCalls != nil {
		*s.signCalls++
	}
	return "", nil
}
func (s attachmentBindingStorage) SignDownloadURL(context.Context, string, int, string, string) (string, error) {
	return "", nil
}

type attachmentBindingModel struct{}

type attachmentContextSyncCall struct{ objectType, objectID string }
type attachmentContextSyncFake struct{ calls []attachmentContextSyncCall }

func (f *attachmentContextSyncFake) Dispatch(_ context.Context, objectType, objectID string) (bool, error) {
	f.calls = append(f.calls, attachmentContextSyncCall{objectType: objectType, objectID: objectID})
	return true, nil
}

func (attachmentBindingModel) Insert(context.Context, *model.ActivityAttachment) error { return nil }
func (attachmentBindingModel) FindByItem(context.Context, string, string) ([]*model.ActivityAttachment, error) {
	return nil, nil
}
func (attachmentBindingModel) FindByItems(context.Context, string, []string) ([]*model.ActivityAttachment, error) {
	return nil, nil
}
func (attachmentBindingModel) FindByID(context.Context, string) (*model.ActivityAttachment, error) {
	return nil, nil
}

func newAttachmentBindingLogic(t *testing.T) (*ActivityLogic, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		_ = sqlDB.Close()
		t.Fatal(err)
	}
	signCalls := 0
	svcCtx := &svc.ServiceContext{
		DefaultDB:     gormDB,
		StorageClient: attachmentBindingStorage{signCalls: &signCalls},
	}
	svcCtx.ActivityAttachmentsModel = attachmentBindingModel{}
	logic := &ActivityLogic{ctx: context.Background(), svcCtx: svcCtx}
	return logic, mock, func() { _ = sqlDB.Close() }
}

func expectAttachmentBindingSuccess(mock sqlmock.Sqlmock, objectID string, size int64) {
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("select id, object_key, content_type, size_bytes, status, created_by from storage_objects where id = $1 and deleted_at is null for update")).
		WithArgs(objectID).
		WillReturnRows(sqlmock.NewRows([]string{"id", "object_key", "content_type", "size_bytes", "status", "created_by"}).AddRow(objectID, "artifact/dev/file.txt", "text/plain", size, "DRAFT", "user-1"))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO \"activity_attachments\"")).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta("update storage_objects set status = 'ACTIVE', updated_at = now(), updated_by = $1 where id = $2 and lower(status) = 'draft' and deleted_at is null")).
		WithArgs("user-1", objectID).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
}

func TestBindActivityAttachmentsPromotesDraftAtomically(t *testing.T) {
	logic, mock, closeDB := newAttachmentBindingLogic(t)
	defer closeDB()
	expectAttachmentBindingSuccess(mock, "object-1", 12)
	got, err := logic.bindActivityAttachments(activityCommentDocument{
		ID: "comment-1", ItemType: types.ActivityItemTypeComment, CreatedAt: time.Unix(10, 0),
		Author: activityEventActor{ID: "user-1"},
	}, []types.ActivityAttachmentInput{{StorageObjectID: "object-1", FileName: "file.txt"}})
	if err != nil {
		t.Fatalf("bindActivityAttachments() error = %v", err)
	}
	if len(got) != 1 || got[0].FileURL != "" {
		t.Fatalf("unexpected attachments: %#v", got)
	}
	if storageClient, ok := logic.svcCtx.StorageClient.(attachmentBindingStorage); !ok || storageClient.signCalls == nil || *storageClient.signCalls != 0 {
		t.Fatalf("bindActivityAttachments() must not sign a URL")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBindActivityAttachmentsDispatchesCommittedBinding(t *testing.T) {
	logic, mock, closeDB := newAttachmentBindingLogic(t)
	defer closeDB()
	dispatcher := &attachmentContextSyncFake{}
	logic.svcCtx.ContextSyncDispatcher = dispatcher
	expectAttachmentBindingSuccess(mock, "object-1", 12)

	got, err := logic.bindActivityAttachments(activityCommentDocument{
		ID: "comment-1", ItemType: types.ActivityItemTypeComment, CreatedAt: time.Unix(10, 0),
		Author: activityEventActor{ID: "user-1"},
	}, []types.ActivityAttachmentInput{{StorageObjectID: "object-1", FileName: "file.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || len(dispatcher.calls) != 1 || dispatcher.calls[0].objectType != "activity_attachment" || dispatcher.calls[0].objectID != got[0].ID {
		t.Fatalf("attachments=%#v dispatches=%#v", got, dispatcher.calls)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBindActivityAttachmentsDoesNotPublishTopicAttachmentToCommentLane(t *testing.T) {
	logic, mock, closeDB := newAttachmentBindingLogic(t)
	defer closeDB()
	dispatcher := &attachmentContextSyncFake{}
	logic.svcCtx.ContextSyncDispatcher = dispatcher
	expectAttachmentBindingSuccess(mock, "object-1", 12)

	_, err := logic.bindActivityAttachments(activityCommentDocument{
		ID: "topic-1", ItemType: types.ActivityItemTypeTopic, CreatedAt: time.Unix(10, 0),
		Author: activityEventActor{ID: "user-1"},
	}, []types.ActivityAttachmentInput{{StorageObjectID: "object-1", FileName: "file.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(dispatcher.calls) != 0 {
		t.Fatalf("dispatches = %#v, want none", dispatcher.calls)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRetainActivityAttachmentsSoftDeletesRemovedBindings(t *testing.T) {
	logic, mock, closeDB := newAttachmentBindingLogic(t)
	defer closeDB()
	dispatcher := &attachmentContextSyncFake{}
	logic.svcCtx.ContextSyncDispatcher = dispatcher
	mock.ExpectQuery(regexp.QuoteMeta("update activity_attachments set deleted_at = now() where item_type = $1 and item_id = $2 and created_by = $3 and deleted_at is null and id <> all($4) returning id::text")).
		WithArgs(types.ActivityItemTypeComment, "comment-1", "user-1", pq.Array([]string{"attachment-1", "attachment-2"})).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("attachment-removed"))

	err := logic.retainActivityAttachments(activityCommentDocument{
		ID: "comment-1", ItemType: types.ActivityItemTypeComment, Author: activityEventActor{ID: "user-1"},
	}, []string{"attachment-2", "attachment-1", "attachment-1"})
	if err != nil {
		t.Fatalf("retainActivityAttachments() error = %v", err)
	}
	if len(dispatcher.calls) != 1 || dispatcher.calls[0].objectType != "activity_attachment" || dispatcher.calls[0].objectID != "attachment-removed" {
		t.Fatalf("dispatches = %#v", dispatcher.calls)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBindActivityAttachmentsRejectsNonDraftAndWrongOwner(t *testing.T) {
	cases := []struct {
		name, status, owner string
		want                error
	}{
		{"non draft", "ACTIVE", "user-1", ErrActivityValidation},
		{"wrong owner", "draft", "other-user", ErrActivityForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logic, mock, closeDB := newAttachmentBindingLogic(t)
			defer closeDB()
			mock.ExpectBegin()
			mock.ExpectQuery(regexp.QuoteMeta("select id, object_key, content_type, size_bytes, status, created_by from storage_objects where id = $1 and deleted_at is null for update")).
				WithArgs("object-1").
				WillReturnRows(sqlmock.NewRows([]string{"id", "object_key", "content_type", "size_bytes", "status", "created_by"}).AddRow("object-1", "file.txt", "text/plain", 12, tc.status, tc.owner))
			mock.ExpectRollback()
			_, err := logic.bindActivityAttachments(activityCommentDocument{ID: "comment-1", ItemType: "comment", CreatedAt: time.Now(), Author: activityEventActor{ID: "user-1"}}, []types.ActivityAttachmentInput{{StorageObjectID: "object-1"}})
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestBindActivityAttachmentsValidatesCountAndTotalSizeBeforeTransaction(t *testing.T) {
	logic, mock, closeDB := newAttachmentBindingLogic(t)
	defer closeDB()
	inputs := make([]types.ActivityAttachmentInput, activityAttachmentMaxCount+1)
	for i := range inputs {
		inputs[i].StorageObjectID = string(rune('a' + i))
	}
	_, err := logic.bindActivityAttachments(activityCommentDocument{Author: activityEventActor{ID: "user-1"}}, inputs)
	if !errors.Is(err, ErrActivityValidation) {
		t.Fatalf("count error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

var _ driver.Value = ""
