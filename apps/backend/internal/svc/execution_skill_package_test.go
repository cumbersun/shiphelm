package svc

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/localconversation"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"testing"
)

type packageObjects struct{ model.StorageObjectsModel }

func (packageObjects) FindOne(_ context.Context, id string) (*model.StorageObject, error) {
	if id != "object" {
		return nil, fmt.Errorf("wrong object %s", id)
	}
	return &model.StorageObject{Id: id, ObjectKey: "fixed.zip", Status: "ACTIVE", SizeBytes: sql.NullInt64{Int64: 3, Valid: true}}, nil
}

type packageStorage struct {
	storage.Client
	reads  int
	signed string
}

func (s *packageStorage) Get(_ context.Context, key string) ([]byte, error) {
	s.reads++
	if key != "fixed.zip" {
		return nil, fmt.Errorf("wrong key")
	}
	return []byte("zip"), nil
}
func (s *packageStorage) SignURL(_ context.Context, key string, _ int) (string, error) {
	s.signed = key
	return "https://storage/fixed.zip", nil
}

func TestExecutionSkillPackageFreezesActualZIPDigest(t *testing.T) {
	conn, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	objects := &packageStorage{}
	s := &ServiceContext{DefaultDB: db, StorageClient: objects}
	s.StorageObjectsModel = packageObjects{}
	mock.ExpectQuery(`SELECT .*package_object_id.*skill_versions.*ORDER BY version_no DESC LIMIT 1`).WithArgs("skill").WillReturnRows(sqlmock.NewRows([]string{"package_object_id", "version_no"}).AddRow("object", 7))
	ref, err := s.ResolveExecutionSkillPackage(context.Background(), "skill")
	if err != nil || ref.Version != "7" || ref.PackageObjectID != "object" || ref.Digest != fmt.Sprintf("%x", sha256.Sum256([]byte("zip"))) {
		t.Fatalf("bad snapshot: %+v %v", ref, err)
	}
	mock.ExpectQuery(`SELECT count\(\*\).*skill_versions.*package_object_id`).WithArgs("skill", "object", "7").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	url, err := s.SignExecutionSkillPackage(context.Background(), protocol.SkillResolvePayload{SkillID: ref.SkillID, Version: ref.Version, Digest: ref.Digest, PackageObjectID: ref.PackageObjectID})
	if err != nil || url == "" || objects.signed != "fixed.zip" || objects.reads != 1 {
		t.Fatalf("bad dispatch: %s %v", url, err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestExecutionSkillPackageRejectsMissingAndUnboundObjects(t *testing.T) {
	conn, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	objects := &packageStorage{}
	s := &ServiceContext{DefaultDB: db, StorageClient: objects}
	s.StorageObjectsModel = packageObjects{}
	mock.ExpectQuery(`SELECT .*package_object_id.*skill_versions`).WithArgs("skill").WillReturnRows(sqlmock.NewRows([]string{"package_object_id", "version_no"}))
	if _, err = s.ResolveExecutionSkillPackage(context.Background(), "skill"); err == nil || objects.reads != 0 {
		t.Fatal("missing package accepted")
	}
	mock.ExpectQuery(`SELECT count\(\*\).*skill_versions.*package_object_id`).WithArgs("skill", "object", "7").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	if _, err = s.SignExecutionSkillPackage(context.Background(), protocol.SkillResolvePayload{SkillID: "skill", Version: "7", Digest: fmt.Sprintf("%x", sha256.Sum256([]byte("zip"))), PackageObjectID: "object"}); err == nil || objects.signed != "" {
		t.Fatal("unbound package signed")
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

type invalidPackageObject struct {
	model.StorageObjectsModel
	object *model.StorageObject
	err    error
}

func (s invalidPackageObject) FindOne(context.Context, string) (*model.StorageObject, error) {
	return s.object, s.err
}

type unreadablePackageStorage struct{ storage.Client }

func (unreadablePackageStorage) Get(context.Context, string) ([]byte, error) {
	return nil, errors.New("storage offline")
}
func TestExecutionSkillPackageFailureReasons(t *testing.T) {
	for _, scenario := range []string{"missing", "deleted", "draft", "empty", "oversize", "read"} {
		t.Run(scenario, func(t *testing.T) {
			conn, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			object := &model.StorageObject{ObjectKey: "fixed.zip", Status: "ACTIVE", SizeBytes: sql.NullInt64{Int64: 3, Valid: true}}
			want := localconversation.ErrSkillPackageInvalid
			switch scenario {
			case "deleted":
				object.DeletedAt.Valid = true
			case "draft":
				object.Status = "DRAFT"
			case "empty":
				object.SizeBytes.Int64 = 0
			case "oversize":
				object.SizeBytes.Int64 = protocol.MaxSkillPackageBytes + 1
			case "missing":
				want = localconversation.ErrSkillPackageMissing
			case "read":
				want = localconversation.ErrSkillPackageRead
			}
			rows := sqlmock.NewRows([]string{"package_object_id", "version_no"})
			if scenario != "missing" {
				rows.AddRow("object", 1)
			}
			mock.ExpectQuery(`SELECT .*package_object_id.*skill_versions`).WithArgs("skill").WillReturnRows(rows)
			s := &ServiceContext{DefaultDB: db, StorageClient: unreadablePackageStorage{}}
			s.StorageObjectsModel = invalidPackageObject{object: object}
			_, err = s.ResolveExecutionSkillPackage(context.Background(), "skill")
			if !errors.Is(err, want) {
				t.Fatal(scenario, err, want)
			}
			if err = mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
