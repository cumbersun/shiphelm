package logic

import (
	"context"
	"database/sql"
	"errors"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
	"time"
)

// This marked disposable fixture commits a minimal review task so the upload
// and repository authorization boundaries can use separate real connections.
func acceptanceUploadFixture(t *testing.T, db *gorm.DB) productacceptance.Record {
	t.Helper()
	var record productacceptance.Record
	if err := db.Joins("JOIN missions m ON m.id=mission_acceptance_records.mission_id").Where("m.title LIKE '%REQ-PREPARED%' AND role='owner'").Find(&record).Error; err != nil {
		t.Fatal(err)
	}
	if record.MissionID != "" {
		return record
	}
	record = productacceptance.Record{MissionID: uuid.NewString(), SelectionID: uuid.NewString(), RequirementID: uuid.NewString(), ReviewerID: uuid.NewString(), ExecutionPDID: uuid.NewString()}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`INSERT INTO missions(id,title,task_type,status,created_at,updated_at) VALUES (?,'REQ-PREPARED upload fixture','acceptance','pending',now(),now())`, record.MissionID).Error; err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO mission_members(id,mission_id,user_id,member_type) VALUES (?,?,?,'OWNER')`, uuid.NewString(), record.MissionID, record.ReviewerID).Error; err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO product_acceptance_claims(requirement_id,source) VALUES (?,'manual')`, record.RequirementID).Error; err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,reviewer_id,assignment_state,mission_id,state) VALUES (?,?,1,'owner','manual','{}','{}',?,'assigned',?,'created')`, record.SelectionID, record.RequirementID, record.ReviewerID, record.MissionID).Error; err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO mission_acceptance_records(mission_id,selection_id,requirement_id,role,reviewer_id,execution_pd_id,assignment_state,snapshot_ids) VALUES (?,?,?,'owner',?,?,'assigned','[]')`, record.MissionID, record.SelectionID, record.RequirementID, record.ReviewerID, record.ExecutionPDID).Error
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Where("mission_id=?", record.MissionID).Take(&record).Error; err != nil {
		t.Fatal(err)
	}
	return record
}

type acceptanceScopeCheckingRepo struct {
	*fakeMissionArtifactRepo
	db       *sql.DB
	mission  string
	writeErr error
	onReject func()
}

type acceptanceLookupFailureRepo struct {
	*acceptanceScopeCheckingRepo
	lookupErr error
}

func (r *acceptanceLookupFailureRepo) Find(ctx context.Context, id string) (repo.ArtifactRecord, error) {
	if r.lookupErr != nil {
		return repo.ArtifactRecord{}, r.lookupErr
	}
	return r.fakeMissionArtifactRepo.Find(ctx, id)
}

func TestAcceptanceOverwritePrewriteFailureCleansNewObjectPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated acceptance fixture")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var name string
	var marker bool
	if err := db.Raw(`SELECT current_database(),to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&name, &marker); err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_") {
		t.Fatal("isolated acceptance fixture missing", err)
	}
	if err := db.Exec(`CREATE TABLE IF NOT EXISTS storage_objects(id uuid PRIMARY KEY,bucket text,object_key text)`).Error; err != nil {
		t.Fatal(err)
	}
	record := acceptanceUploadFixture(t, db)
	lookupFailure := errors.New("artifact lookup unavailable after upload")
	for _, failure := range []error{repo.ErrTaskNotFound, lookupFailure} {
		t.Run(failure.Error(), func(t *testing.T) {
			artifact := uuid.NewString()
			original := "artifacts/unknown/missions/" + record.MissionID + "/published.md"
			repository := &acceptanceLookupFailureRepo{acceptanceScopeCheckingRepo: &acceptanceScopeCheckingRepo{db: raw, fakeMissionArtifactRepo: &fakeMissionArtifactRepo{record: repo.ArtifactRecord{ID: artifact, FileName: "published.md", Format: "markdown", ObjectKey: original}}}}
			client := &acceptanceRevokingStorage{objects: map[string]string{original: "original published bytes"}, revoke: func() error {
				repository.lookupErr = failure
				return nil
			}}
			service := &svc.ServiceContext{Config: config.Config{ObjectStorage: config.ObjectStorageConf{Bucket: "bucket-1"}}, DefaultDB: db, TaskArtifactRepo: repository, StorageClient: client}
			service.MissionsModel = model.NewMissionModel(db)
			service.ArtifactOwnerBindingModel = &fakeArtifactOwnerBindingStore{byArtifact: map[string]*model.ArtifactOwnerBinding{artifact: {OwnerType: "mission", OwnerID: record.MissionID}}}
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, record.ReviewerID)
			_, err := NewTaskArtifactLogic(ctx, service).UploadWithRefs(types.UploadArtifactRequest{ArtifactID: artifact, Format: "markdown", ArtifactType: "FINAL"}, newMultipartFileHeader(t, "published.md", "new unpublished bytes"))
			if !errors.Is(err, failure) || repository.replaceCalled {
				t.Fatalf("prewrite failure changed or repository wrote: err=%v replaced=%v", err, repository.replaceCalled)
			}
			if client.putKey == "" || client.putKey == original || client.objects[original] != "original published bytes" {
				t.Fatal("test did not preserve the original upload")
			}
			if _, exists := client.objects[client.putKey]; exists {
				t.Fatal("prewrite rejection leaked the new unpublished object")
			}
		})
	}
}

func (r *acceptanceScopeCheckingRepo) Create(ctx context.Context, input repo.CreateArtifactInput) (repo.ArtifactRecord, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return repo.ArtifactRecord{}, err
	}
	defer tx.Rollback()
	if err := repo.CheckTaskArtifactWriteScope(ctx, sqladapter.ModelSessionFromTx(tx)); err != nil {
		if rollbackErr := tx.Rollback(); rollbackErr != nil {
			return repo.ArtifactRecord{}, rollbackErr
		}
		if r.onReject != nil {
			r.onReject()
		}
		return repo.ArtifactRecord{}, err
	}
	if r.writeErr != nil {
		return repo.ArtifactRecord{}, r.writeErr
	}
	return repo.ArtifactRecord{ID: uuid.NewString(), ObjectKey: input.Object.Key}, tx.Commit()
}

func (r *acceptanceScopeCheckingRepo) ReplaceContent(ctx context.Context, id string, input repo.CreateArtifactInput) (repo.ArtifactRecord, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return repo.ArtifactRecord{}, err
	}
	defer tx.Rollback()
	// This repository is the persistence dependency boundary. Its temporary
	// ownership rows represent the unchanged target seen at commit time.
	if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE task_artifacts(id uuid PRIMARY KEY,task_id uuid,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE artifacts_owner_bindings(id uuid PRIMARY KEY,artifact_id uuid,owner_type text,owner_id uuid,deleted_at timestamptz) ON COMMIT DROP`); err != nil {
		return repo.ArtifactRecord{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO task_artifacts(id) VALUES ($1)`, id); err != nil {
		return repo.ArtifactRecord{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO artifacts_owner_bindings(id,artifact_id,owner_type,owner_id) VALUES ($1,$2,'mission',$3)`, uuid.NewString(), id, r.mission); err != nil {
		return repo.ArtifactRecord{}, err
	}
	if err := repo.CheckTaskArtifactWriteScope(ctx, sqladapter.ModelSessionFromTx(tx)); err != nil {
		if rollbackErr := tx.Rollback(); rollbackErr != nil {
			return repo.ArtifactRecord{}, rollbackErr
		}
		if r.onReject != nil {
			r.onReject()
		}
		return repo.ArtifactRecord{}, err
	}
	if r.writeErr != nil {
		return repo.ArtifactRecord{}, r.writeErr
	}
	value, err := r.fakeMissionArtifactRepo.ReplaceContent(ctx, id, input)
	if err != nil {
		return value, err
	}
	return value, tx.Commit()
}

type acceptanceRevokingStorage struct {
	uploadTestStorageClient
	objects                        map[string]string
	putKey                         string
	deleteErr                      error
	beforeDelete                   func(context.Context) error
	deletedKeys                    []string
	revoke                         func() error
	basePath                       string
	scopeBucket, scopeBaseOverride string
}

func (s *acceptanceRevokingStorage) ArtifactCleanupScope() (string, string) {
	bucket := s.scopeBucket
	if bucket == "" {
		bucket = "bucket-1"
	}
	base := s.basePath
	if s.scopeBaseOverride != "" {
		base = s.scopeBaseOverride
	}
	return bucket, base
}

func (s *acceptanceRevokingStorage) Put(ctx context.Context, input storage.PutObjectInput) (storage.ObjectInfo, error) {
	if s.basePath != "" && !strings.HasPrefix(input.Key, s.basePath+"/") {
		input.Key = s.basePath + "/" + input.Key
	}
	s.putKey = input.Key
	s.objects[input.Key] = string(input.Body)
	if err := s.revoke(); err != nil {
		return storage.ObjectInfo{}, err
	}
	info, err := s.uploadTestStorageClient.Put(ctx, input)
	info.BasePath = s.basePath
	return info, err
}

func (s *acceptanceRevokingStorage) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.deletedKeys = append(s.deletedKeys, key)
	if s.beforeDelete != nil {
		if err := s.beforeDelete(ctx); err != nil {
			return err
		}
	}
	if s.deleteErr != nil {
		return s.deleteErr
	}
	delete(s.objects, key)
	return nil
}

func TestAcceptanceArtifactStorageRevocationDoesNotOverwriteOldBytesPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated acceptance fixture")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var marker bool
	if err := db.Raw(`SELECT to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&marker).Error; err != nil || !marker {
		t.Fatal("isolated fixture missing")
	}
	if err := db.Exec(`CREATE TABLE IF NOT EXISTS storage_objects(id uuid PRIMARY KEY,bucket text,object_key text)`).Error; err != nil {
		t.Fatal(err)
	}
	record := acceptanceUploadFixture(t, db)
	var originalStatus string
	if err := db.Table("missions").Select("status").Where("id=?", record.MissionID).Scan(&originalStatus).Error; err != nil {
		t.Fatal(err)
	}

	defer func() {
		if err := db.Exec(`UPDATE missions SET status=? WHERE id=?`, originalStatus, record.MissionID).Error; err != nil {
			t.Error(err)
		}
	}()

	unknown := errors.New("commit outcome unknown")
	for _, operation := range []string{"patch", "manual upload", "generic overwrite"} {
		for _, tc := range []struct {
			name                       string
			revoke                     bool
			writeErr, deleteErr        error
			wantCleanup, wantRemaining bool
			cancelRequest              bool
			withoutDelete, bucketDrift bool
			prefixed, prefixDrift      bool
		}{
			{name: "known permission rejection", revoke: true, wantCleanup: true},
			{name: "request canceled after rejection", revoke: true, cancelRequest: true, wantCleanup: true},
			{name: "cleanup failure preserves permission error", revoke: true, deleteErr: errors.New("storage unavailable"), wantCleanup: true, wantRemaining: true},
			{name: "unknown commit outcome", writeErr: unknown, wantRemaining: true},
			{name: "successful publication", wantRemaining: true},
			{name: "delete support unavailable", revoke: true, withoutDelete: true, wantRemaining: true},
			{name: "client bucket differs from upload", revoke: true, bucketDrift: true, wantRemaining: true},
			{name: "S3 BasePath cleanup", revoke: true, prefixed: true, wantCleanup: true},
			{name: "S3 BasePath changed after upload", revoke: true, prefixed: true, prefixDrift: true, wantRemaining: true},
		} {
			t.Run(operation+"/"+tc.name, func(t *testing.T) {
				defer func() {
					if err := db.Exec(`UPDATE missions SET status=? WHERE id=?`, originalStatus, record.MissionID).Error; err != nil {
						t.Error(err)
					}
				}()
				ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, record.ReviewerID)
				ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
				original := "artifacts/unknown/missions/" + record.MissionID + "/review.md"
				artifact := uuid.NewString()
				repository := &acceptanceScopeCheckingRepo{fakeMissionArtifactRepo: &fakeMissionArtifactRepo{record: repo.ArtifactRecord{ID: artifact, FileName: "review.md", Format: "markdown", ObjectKey: original}}, db: raw, mission: record.MissionID, writeErr: tc.writeErr}
				if tc.cancelRequest {
					repository.onReject = cancel
				}
				storageClient := &acceptanceRevokingStorage{objects: map[string]string{original: "published evidence"}, deleteErr: tc.deleteErr, beforeDelete: func(ctx context.Context) error {
					return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
						if err := tx.Exec(`SELECT id FROM missions WHERE id=? FOR UPDATE NOWAIT`, record.MissionID).Error; err != nil {
							return err
						}
						return tx.Exec(`SELECT mission_id FROM mission_acceptance_records WHERE mission_id=? FOR UPDATE NOWAIT`, record.MissionID).Error
					})
				}, revoke: func() error {
					if !tc.revoke {
						return nil
					}
					// Document access follows ordinary membership, so reassignment
					// alone does not revoke it. Cancellation forbids publication.
					return db.WithContext(ctx).Exec(`UPDATE missions SET status='canceled' WHERE id=?`, record.MissionID).Error
				}}
				service := &svc.ServiceContext{Config: config.Config{ObjectStorage: config.ObjectStorageConf{Bucket: "bucket-1"}}, DefaultDB: db, TaskArtifactRepo: repository, StorageClient: storageClient}
				if tc.prefixed {
					storageClient.basePath = "uploads/test"
				}
				if tc.prefixDrift {
					storageClient.scopeBaseOverride = "uploads/other"
				}
				if tc.withoutDelete {
					service.StorageClient = struct{ storage.Client }{storageClient}
				}
				if tc.bucketDrift {
					storageClient.scopeBucket = "different-bucket"
				}
				service.MissionsModel = model.NewMissionModel(db)
				service.ArtifactOwnerBindingModel = &fakeArtifactOwnerBindingStore{exists: map[string]bool{artifact + ":mission:" + record.MissionID: true}, byArtifact: map[string]*model.ArtifactOwnerBinding{artifact: {OwnerType: "mission", OwnerID: record.MissionID}}}
				var err error
				switch operation {
				case "patch":
					_, err = NewMissionArtifactService(ctx, service).Patch(record.MissionID, artifact, types.PatchArtifactRequest{Format: "markdown", Content: "new evidence"})
				case "manual upload":
					_, err = NewMissionArtifactService(ctx, service).Upload(record.MissionID, types.UploadArtifactRequest{Format: "markdown", ArtifactType: "FINAL"}, newMultipartFileHeader(t, "review.md", "new evidence"))
				case "generic overwrite":
					_, err = NewTaskArtifactLogic(ctx, service).UploadWithRefs(types.UploadArtifactRequest{ArtifactID: artifact, Format: "markdown", ArtifactType: "FINAL"}, newMultipartFileHeader(t, "review.md", "new evidence"))
				}
				if tc.revoke {
					if !errors.Is(err, ErrMissionPermissionDenied) || repository.replaceCalled {
						t.Fatalf("revoked publication: %v replaced=%v", err, repository.replaceCalled)
					}
				} else if !errors.Is(err, tc.writeErr) {
					t.Fatalf("publication error changed: got=%v want=%v", err, tc.writeErr)
				}
				if storageClient.putKey == original || storageClient.objects[original] != "published evidence" {
					t.Fatal("old published bytes were changed")
				}
				_, remains := storageClient.objects[storageClient.putKey]
				if remains != tc.wantRemaining || (len(storageClient.deletedKeys) > 0) != tc.wantCleanup {
					t.Fatalf("unsafe cleanup: remaining=%v deleted=%v", remains, storageClient.deletedKeys)
				}
				for _, key := range storageClient.deletedKeys {
					if key != storageClient.putKey {
						t.Fatalf("deleted non-attempt object %s", key)
					}
				}
			})
		}

	}
}

// The binding model represents the earlier readable snapshot; the temporary
// SQL table represents ownership at the repository's commit boundary.
type acceptanceDetachedTaskDeleteRepo struct {
	*fakeMissionArtifactRepo
	db      *sql.DB
	deleted bool
}

func (r *acceptanceDetachedTaskDeleteRepo) Delete(ctx context.Context, id, actor string, events ...repo.ArtifactWebhookContext) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE task_owner_bindings(task_id uuid,owner_type text,owner_id uuid,deleted_at timestamptz) ON COMMIT DROP`); err != nil {
		return err
	}
	if err := repo.CheckTaskArtifactWriteScope(ctx, sqladapter.ModelSessionFromTx(tx)); err != nil {
		return err
	}
	r.deleted = true
	return tx.Commit()
}

func TestAcceptanceArtifactDeleteRechecksExecutionTaskOwnershipPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated acceptance fixture")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var marker bool
	if err := db.Raw(`SELECT to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&marker).Error; err != nil || !marker {
		t.Fatal("isolated fixture missing")
	}
	record := acceptanceUploadFixture(t, db)
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, record.ReviewerID)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	taskID, artifactID := uuid.NewString(), uuid.NewString()
	repository := &acceptanceDetachedTaskDeleteRepo{db: raw, fakeMissionArtifactRepo: &fakeMissionArtifactRepo{record: repo.ArtifactRecord{ID: artifactID, TaskID: taskID}}}
	service := &svc.ServiceContext{DefaultDB: db, TaskArtifactRepo: repository}
	service.MissionsModel = model.NewMissionModel(db)
	service.ArtifactOwnerBindingModel = &fakeArtifactOwnerBindingStore{}
	service.TaskOwnerBindingModel = &fakeTaskOwnerBindingStore{exists: map[string]bool{taskID + ":mission:" + record.MissionID: true}}
	err = NewMissionArtifactService(ctx, service).Delete(record.MissionID, artifactID)
	if !errors.Is(err, ErrMissionPermissionDenied) || repository.deleted {
		t.Fatalf("detached execution artifact deleted: deleted=%v error=%v", repository.deleted, err)
	}
}
