package logic

import (
	"context"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"path"
	"strings"
	"testing"
	"time"
)

func TestAcceptanceArtifactCommitScopePostgres(t *testing.T) {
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
	var record productacceptance.Record
	if err := db.Joins("JOIN missions m ON m.id=mission_acceptance_records.mission_id").Where("m.title LIKE '%REQ-PREPARED%' AND role='owner'").Take(&record).Error; err != nil {
		t.Fatal(err)
	}
	var originalStatus string
	if err := db.Table("missions").Select("status").Where("id=?", record.MissionID).Scan(&originalStatus).Error; err != nil {
		t.Fatal(err)
	}
	restore := func() {
		if err := db.Exec(`UPDATE missions SET status=? WHERE id=?`, originalStatus, record.MissionID).Error; err != nil {
			t.Error(err)
		}
		if err := db.Exec(`UPDATE mission_acceptance_records SET reviewer_id=? WHERE mission_id=?`, record.ReviewerID, record.MissionID).Error; err != nil {
			t.Error(err)
		}
	}
	defer restore()
	actorContext := context.WithValue(context.Background(), ctxkey.UserIDKey, record.ReviewerID)
	service := &svc.ServiceContext{DefaultDB: db, Config: config.Config{}}
	service.MissionsModel = model.NewMissionModel(db)
	makeScope := func() context.Context {
		ctx, scoped, err := NewMissionArtifactService(actorContext, service).missionWriteContext(record.MissionID, "", true)
		if err != nil || !scoped {
			t.Fatalf("scope unavailable: %v", err)
		}
		return ctx
	}
	for _, change := range []string{"transfer", "completed", "canceled"} {
		t.Run(change, func(t *testing.T) {
			restore()
			ctx := makeScope()
			if change == "transfer" {
				err = db.Exec(`UPDATE mission_acceptance_records SET reviewer_id=? WHERE mission_id=?`, uuid.NewString(), record.MissionID).Error
			} else {
				err = db.Exec(`UPDATE missions SET status=? WHERE id=?`, change, record.MissionID).Error
			}
			if err != nil {
				t.Fatal(err)
			}
			tx, err := raw.BeginTx(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			scopeErr := repo.CheckTaskArtifactWriteScope(ctx, sqladapter.ModelSessionFromTx(tx))
			if change == "transfer" {
				if scopeErr != nil {
					t.Fatalf("ordinary task document edit rejected: %v", scopeErr)
				}
			} else if !errors.Is(scopeErr, ErrMissionPermissionDenied) {
				t.Fatalf("terminal task document edit: %v", scopeErr)
			}
		})
	}
	restore()
	t.Run("execution task binding is rechecked", func(t *testing.T) {
		task := uuid.NewString()
		ctx, scoped, err := NewMissionArtifactService(actorContext, service).missionWriteContext(record.MissionID, task, false)
		if err != nil || !scoped {
			t.Fatalf("task scope: %v", err)
		}
		tx, err := raw.BeginTx(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		session := sqladapter.ModelSessionFromTx(tx)
		if _, err := session.ExecCtx(context.Background(), `CREATE TEMP TABLE task_owner_bindings(task_id uuid,owner_type text,owner_id uuid,deleted_at timestamptz) ON COMMIT DROP`); err != nil {
			t.Fatal(err)
		}
		if _, err := session.ExecCtx(context.Background(), `INSERT INTO task_owner_bindings(task_id,owner_type,owner_id) VALUES ($1,'mission',$2)`, task, record.MissionID); err != nil {
			t.Fatal(err)
		}
		if err := repo.CheckTaskArtifactWriteScope(ctx, session); err != nil {
			t.Fatal(err)
		}
		if _, err := session.ExecCtx(context.Background(), `DELETE FROM task_owner_bindings WHERE task_id=$1`, task); err != nil {
			t.Fatal(err)
		}
		if err := repo.CheckTaskArtifactWriteScope(ctx, session); !errors.Is(err, ErrMissionPermissionDenied) {
			t.Fatalf("missing execution binding accepted: %v", err)
		}
	})
	t.Run("binding and lock stay in metadata transaction", func(t *testing.T) {
		ctx := makeScope()
		deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		tx, err := raw.BeginTx(deadline, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		session := sqladapter.ModelSessionFromTx(tx)
		if err := repo.CheckTaskArtifactWriteScope(ctx, session); err != nil {
			t.Fatal(err)
		}
		// A temporary owner-binding table is the database dependency fixture;
		// the production callback executes unchanged against PostgreSQL.
		if _, err := session.ExecCtx(deadline, `CREATE TEMP TABLE artifacts_owner_bindings(id uuid,artifact_id uuid,owner_type text,owner_id uuid,created_by uuid,updated_by uuid,created_at timestamptz,updated_at timestamptz) ON COMMIT DROP`); err != nil {
			t.Fatal(err)
		}
		id := uuid.NewString()
		if err := repo.BindTaskArtifactWriteScope(ctx, session, id); err != nil {
			t.Fatal(err)
		}
		var count int64
		if err := session.QueryRowCtx(deadline, &count, `SELECT count(*) FROM artifacts_owner_bindings WHERE artifact_id=$1 AND owner_id=$2 AND owner_type='mission' AND created_by=$3`, id, record.MissionID, record.ReviewerID); err != nil || count != 1 {
			t.Fatalf("owner binding mismatch: %d %v", count, err)
		}
		marker := "artifact_commit_" + strings.ReplaceAll(uuid.NewString(), "-", "")
		finished := make(chan error, 1)
		go func() {
			_, err := raw.ExecContext(deadline, fmt.Sprintf(`/* %s */ UPDATE missions SET status='completed' WHERE id=$1`, marker), record.MissionID)
			finished <- err
		}()
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		blocked := false
		for !blocked {
			select {
			case err := <-finished:
				t.Fatalf("task completion passed held document commit lock: %v", err)
			case <-deadline.Done():
				t.Fatal("concurrent completion did not reach the lock")
			case <-ticker.C:
				if err := raw.QueryRowContext(deadline, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND query LIKE $1 AND wait_event_type='Lock')`, "%"+marker+"%").Scan(&blocked); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		if err := <-finished; err != nil {
			t.Fatal(err)
		}
	})
}

func TestAcceptanceArtifactStagingKeysDoNotOverwritePublishedBytes(t *testing.T) {
	original := "artifacts/unknown/missions/mission/review.md"
	first, second := acceptanceArtifactObjectKey(original), acceptanceArtifactObjectKey(original)
	if first == original || second == original || first == second || path.Base(first) != "review.md" || !strings.HasPrefix(first, path.Dir(original)+"/") {
		t.Fatalf("unsafe staging keys %q %q", first, second)
	}
}
