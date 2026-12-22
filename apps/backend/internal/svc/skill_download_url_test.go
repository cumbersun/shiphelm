package svc

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/storage"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type skillDownloadStorageObjects struct {
	row *model.StorageObject
}

func (s skillDownloadStorageObjects) Insert(context.Context, *model.StorageObject) error {
	return errors.New("not implemented")
}

func (s skillDownloadStorageObjects) FindOne(_ context.Context, id string) (*model.StorageObject, error) {
	if s.row == nil || s.row.Id != id {
		return nil, model.ErrNotFound
	}
	return s.row, nil
}

func (skillDownloadStorageObjects) FindOneByBucketKey(context.Context, string, string) (*model.StorageObject, error) {
	return nil, errors.New("not implemented")
}

func (skillDownloadStorageObjects) FindActiveByBucketKeyPrefix(context.Context, string, string) ([]*model.StorageObject, error) {
	return nil, errors.New("not implemented")
}

func (skillDownloadStorageObjects) FindDraftBefore(context.Context, time.Time, int) ([]*model.StorageObject, error) {
	return nil, errors.New("not implemented")
}

func (skillDownloadStorageObjects) CountDraftsByCreatorAndExtraKey(context.Context, string, string, time.Time) (int, error) {
	return 0, nil
}

func (skillDownloadStorageObjects) MarkDeleted(context.Context, string) error {
	return errors.New("not implemented")
}

func (skillDownloadStorageObjects) UpdateStatus(context.Context, string, string) error {
	return errors.New("not implemented")
}

type skillDownloadStorage struct {
	signedKey string
}

func (*skillDownloadStorage) Put(context.Context, storage.PutObjectInput) (storage.ObjectInfo, error) {
	return storage.ObjectInfo{}, errors.New("not implemented")
}

func (*skillDownloadStorage) Get(context.Context, string) ([]byte, error) {
	return nil, errors.New("not implemented")
}

func (*skillDownloadStorage) List(context.Context, string) ([]storage.ListedObject, error) {
	return nil, errors.New("not implemented")
}

func (s *skillDownloadStorage) SignURL(_ context.Context, key string, _ int) (string, error) {
	s.signedKey = key
	return "https://download.example/skill.zip", nil
}

func (*skillDownloadStorage) SignDownloadURL(context.Context, string, int, string, string) (string, error) {
	return "", errors.New("not implemented")
}

func TestGetSkillDownloadURLFallsBackToLegacySkillPackage(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("gorm.Open() error = %v", err)
	}

	mock.ExpectQuery(`select coalesce\(`).
		WithArgs("skill-architect", "skill-architect").
		WillReturnRows(sqlmock.NewRows([]string{"package_object_id"}).AddRow("package-object-1"))

	storageClient := &skillDownloadStorage{}
	svcCtx := &ServiceContext{
		DefaultDB: db,
		ModelStores: ModelStores{
			StorageObjectsModel: skillDownloadStorageObjects{row: &model.StorageObject{
				Id:        "package-object-1",
				ObjectKey: "skills/architect.zip",
			}},
		},
		StorageClient: storageClient,
	}

	got := svcCtx.GetSkillDownloadURL(context.Background(), "skill-architect")
	if got != "https://download.example/skill.zip" {
		t.Fatalf("GetSkillDownloadURL() = %q", got)
	}
	if storageClient.signedKey != "skills/architect.zip" {
		t.Fatalf("signed key = %q", storageClient.signedKey)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}
