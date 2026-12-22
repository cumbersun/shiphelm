package logic

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Earlier reads use the binding fake; the commit boundary sees the changed
// ownership in real PostgreSQL temporary tables on its transaction connection.
type acceptanceMovedArtifactRepo struct {
	*fakeMissionArtifactRepo
	db              *sql.DB
	mission, change string
	mutated         bool
}

func (r *acceptanceMovedArtifactRepo) check(ctx context.Context) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE task_artifacts(id uuid PRIMARY KEY,task_id uuid,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE artifacts_owner_bindings(id uuid PRIMARY KEY,artifact_id uuid,owner_type text,owner_id uuid,deleted_at timestamptz) ON COMMIT DROP`); err != nil {
		return err
	}
	var deleted any
	var task any
	owner := r.mission
	if r.change == "moved owner" {
		owner = uuid.NewString()
	}
	if r.change == "changed execution task" {
		task = uuid.NewString()
	}
	if r.change == "deleted artifact" {
		deleted = "2026-11-02T00:00:00Z"
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO task_artifacts(id,task_id,deleted_at) VALUES ($1,$2,$3)`, r.record.ID, task, deleted); err != nil {
		return err
	}
	if r.change != "removed owner" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO artifacts_owner_bindings(id,artifact_id,owner_type,owner_id) VALUES ($1,$2,'mission',$3)`, uuid.NewString(), r.record.ID, owner); err != nil {
			return err
		}
	}
	if err := repo.CheckTaskArtifactWriteScope(ctx, sqladapter.ModelSessionFromTx(tx)); err != nil {
		return err
	}
	r.mutated = true
	return tx.Commit()
}

func (r *acceptanceMovedArtifactRepo) ReplaceContent(ctx context.Context, id string, input repo.CreateArtifactInput) (repo.ArtifactRecord, error) {
	err := r.check(ctx)
	return r.record, err
}

func (r *acceptanceMovedArtifactRepo) Delete(ctx context.Context, id, actor string, events ...repo.ArtifactWebhookContext) error {
	return r.check(ctx)
}

func TestAcceptanceArtifactOwnerChangeRejectedAtCommitPostgres(t *testing.T) {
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
		t.Fatal("isolated fixture missing", err)
	}
	var record productacceptance.Record
	if err := db.Joins("JOIN missions m ON m.id=mission_acceptance_records.mission_id").Where("m.title LIKE '%REQ-PREPARED%' AND role='owner'").Take(&record).Error; err != nil {
		t.Fatal(err)
	}
	for _, operation := range []string{"patch", "delete", "generic overwrite"} {
		for _, change := range []string{"unchanged", "moved owner", "removed owner", "changed execution task", "deleted artifact"} {
			t.Run(operation+"/"+change, func(t *testing.T) {
				artifact := uuid.NewString()
				repository := &acceptanceMovedArtifactRepo{fakeMissionArtifactRepo: &fakeMissionArtifactRepo{record: repo.ArtifactRecord{ID: artifact, FileName: "review.md", Format: "markdown"}}, db: raw, mission: record.MissionID, change: change}
				service := &svc.ServiceContext{DefaultDB: db, TaskArtifactRepo: repository, StorageClient: &uploadTestStorageClient{}}
				service.MissionsModel = model.NewMissionModel(db)
				service.ArtifactOwnerBindingModel = &fakeArtifactOwnerBindingStore{exists: map[string]bool{artifact + ":mission:" + record.MissionID: true}, byArtifact: map[string]*model.ArtifactOwnerBinding{artifact: {OwnerType: "mission", OwnerID: record.MissionID}}}
				ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, record.ReviewerID)
				switch operation {
				case "patch":
					_, err = NewMissionArtifactService(ctx, service).Patch(record.MissionID, artifact, types.PatchArtifactRequest{Format: "markdown", Content: "updated"})
				case "delete":
					err = NewMissionArtifactService(ctx, service).Delete(record.MissionID, artifact)
				case "generic overwrite":
					_, err = NewTaskArtifactLogic(ctx, service).UploadWithRefs(types.UploadArtifactRequest{ArtifactID: artifact, Format: "markdown", ArtifactType: "FINAL"}, newMultipartFileHeader(t, "review.md", "updated"))
				}
				if change == "unchanged" {
					if err != nil || !repository.mutated {
						t.Fatalf("valid existing artifact rejected: %v", err)
					}
				} else if !errors.Is(err, ErrMissionPermissionDenied) || repository.mutated {
					t.Fatalf("stale artifact ownership permitted mutation: mutated=%v err=%v", repository.mutated, err)
				}
			})
		}
	}
	t.Run("artifact and owner locks survive until transaction ends", func(t *testing.T) {
		if err := db.Exec(`CREATE TABLE IF NOT EXISTS task_artifacts(id uuid PRIMARY KEY,task_id uuid,deleted_at timestamptz);
CREATE TABLE IF NOT EXISTS artifacts_owner_bindings(id uuid PRIMARY KEY,artifact_id uuid,owner_type text,owner_id uuid,deleted_at timestamptz)`).Error; err != nil {
			t.Fatal(err)
		}
		artifact, binding := uuid.NewString(), uuid.NewString()
		if err := db.Exec(`INSERT INTO task_artifacts(id) VALUES (?)`, artifact).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO artifacts_owner_bindings(id,artifact_id,owner_type,owner_id) VALUES (?,?,'mission',?)`, binding, artifact, record.MissionID).Error; err != nil {
			t.Fatal(err)
		}
		service := &svc.ServiceContext{DefaultDB: db}
		service.MissionsModel = model.NewMissionModel(db)
		ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, record.ReviewerID)
		writeCtx, scoped, err := NewMissionArtifactService(ctx, service).missionWriteContext(record.MissionID, "", false, artifact)
		if err != nil || !scoped {
			t.Fatal("existing artifact scope", scoped, err)
		}
		tx, err := raw.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if err := repo.CheckTaskArtifactWriteScope(writeCtx, sqladapter.ModelSessionFromTx(tx)); err != nil {
			t.Fatal(err)
		}
		probe := func(query, id string, locked bool) {
			t.Helper()
			other, err := raw.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer other.Rollback()
			var found string
			err = other.QueryRowContext(ctx, query, id).Scan(&found)
			if locked {
				var conflict *pgconn.PgError
				if !errors.As(err, &conflict) || conflict.Code != "55P03" {
					t.Fatalf("expected actual PostgreSQL row lock: %v", err)
				}
			} else if err != nil || found != id {
				t.Fatalf("lock not released after transaction: %s %v", found, err)
			}
		}
		artifactQuery := `SELECT id::text FROM task_artifacts WHERE id=$1 FOR UPDATE NOWAIT`
		bindingQuery := `SELECT id::text FROM artifacts_owner_bindings WHERE id=$1 FOR UPDATE NOWAIT`
		probe(artifactQuery, artifact, true)
		probe(bindingQuery, binding, true)
		if err := tx.Rollback(); err != nil {
			t.Fatal(err)
		}
		probe(artifactQuery, artifact, false)
		probe(bindingQuery, binding, false)
	})
}
