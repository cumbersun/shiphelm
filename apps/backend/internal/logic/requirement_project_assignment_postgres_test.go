package logic

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func assignmentPostgresDB(t *testing.T) (*gorm.DB, string) {
	t.Helper()
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	var name string
	if err := db.Raw("SELECT current_database()").Scan(&name).Error; err != nil || !strings.HasSuffix(name, "_test") {
		t.Fatal("refusing non-test database")
	}
	schema := fmt.Sprintf("req13538_%d", time.Now().UnixNano())
	if err := db.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec("DROP SCHEMA " + schema + " CASCADE") })
	if err := db.Exec("CREATE TABLE " + schema + ".projects(id text PRIMARY KEY,status text,deleted_at timestamptz); INSERT INTO " + schema + ".projects VALUES ('target','executing',NULL)").Error; err != nil {
		t.Fatal(err)
	}
	return db, schema
}

func assignmentTx(t *testing.T, db *gorm.DB, schema string) *gorm.DB {
	t.Helper()
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	t.Cleanup(func() { tx.Rollback() })
	if err := tx.Exec("SET LOCAL search_path TO " + schema).Error; err != nil {
		t.Fatal(err)
	}
	return tx
}

func TestRequirementProjectAssignmentPostgres(t *testing.T) {
	db, schema := assignmentPostgresDB(t)
	tx := assignmentTx(t, db, schema)
	l := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{DefaultDB: tx})
	for _, status := range []string{"executing", "pending_closure", "closed", "cancelled", "terminated", "completed", "done"} {
		if err := tx.Exec("UPDATE projects SET status=? WHERE id='target'", status).Error; err != nil {
			t.Fatal(err)
		}
		err := l.validateRequirementProjectAssignment("old", "target")
		wantErr := status != "executing" && status != "pending_closure"
		if (err != nil) != wantErr {
			t.Fatalf("status %s err=%v", status, err)
		}
		if err := l.validateRequirementProjectAssignment("target", "target"); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Exec("UPDATE projects SET status='executing',deleted_at=now()").Error; err != nil {
		t.Fatal(err)
	}
	if err := l.validateRequirementProjectAssignment("old", "target"); err == nil {
		t.Fatal("soft deleted project accepted")
	}
	if err := l.validateRequirementProjectAssignment("target", "target"); err != nil {
		t.Fatal(err)
	}
}

func TestRequirementProjectAssignmentSerializesConcurrentClosure(t *testing.T) {
	for _, update := range []string{"status='closed'", "deleted_at=now()"} {
		t.Run(update, func(t *testing.T) {
			db, schema := assignmentPostgresDB(t)
			closing := assignmentTx(t, db, schema)
			if err := closing.Exec("UPDATE projects SET " + update + " WHERE id='target'").Error; err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			assigning := assignmentTx(t, db.WithContext(ctx), schema)
			result := make(chan error, 1)
			go func() {
				result <- NewLifecycleAPILogic(ctx, &svc.ServiceContext{DefaultDB: assigning}).validateRequirementProjectAssignment("old", "target")
			}()
			select {
			case err := <-result:
				t.Fatalf("assignment did not wait for status transaction: %v", err)
			case <-time.After(100 * time.Millisecond):
			}
			if err := closing.Commit().Error; err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-result:
				if err == nil {
					t.Fatal("assignment ignored committed closure/deletion")
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		})
	}
}

func TestRequirementProjectAssignmentLocksUntilCommit(t *testing.T) {
	db, schema := assignmentPostgresDB(t)
	assigning := assignmentTx(t, db, schema)
	if err := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{DefaultDB: assigning}).validateRequirementProjectAssignment("old", "target"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	closing := assignmentTx(t, db.WithContext(ctx), schema)
	result := make(chan error, 1)
	go func() { result <- closing.Exec("UPDATE projects SET status='closed' WHERE id='target'").Error }()
	select {
	case err := <-result:
		t.Fatalf("closure did not wait for assignment transaction: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if err := assigning.Commit().Error; err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
