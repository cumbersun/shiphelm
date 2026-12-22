package logic

import (
	"context"
	"database/sql"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"reflect"
	"testing"
)

func TestWorkflowReviewFollowersPostgres(t *testing.T) {
	dsn := os.Getenv("WORKFLOW_TEST_DSN")
	if dsn == "" {
		t.Skip("WORKFLOW_TEST_DSN not configured")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	conn.SetMaxOpenConns(1)
	defer conn.Close()
	schema := "workflow_fields_" + uuid.NewString()[:8]
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.Exec("CREATE SCHEMA " + schema).Error)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	must(db.Exec("SET search_path TO " + schema).Error)
	must(db.Exec(`CREATE TABLE users(id uuid PRIMARY KEY, deleted_at timestamptz);
 CREATE TABLE roles(id uuid PRIMARY KEY,status text,deleted_at timestamptz);
 CREATE TABLE user_roles(user_id uuid,role_id uuid,created_at timestamptz,deleted_at timestamptz);
 CREATE TABLE requirement_participants(id uuid PRIMARY KEY,requirement_id uuid,user_id uuid,role_id uuid,member_type text,is_primary bool,sort_order int,joined_at timestamptz,created_at timestamptz,updated_at timestamptz,deleted_at timestamptz,created_by uuid,updated_by uuid,extra jsonb);`).Error)
	req, user, other, role := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(db.Exec("INSERT INTO users VALUES (?,NULL),(?,NULL)", user, other).Error)
	must(db.Exec("INSERT INTO roles VALUES (?,'ACTIVE',NULL)", role).Error)
	must(db.Exec("INSERT INTO user_roles VALUES (?,?,now(),NULL),(?,?,now(),NULL)", user, role, other, role).Error)
	must(db.Exec("INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,member_type,sort_order) VALUES (?,?,?,?,'OWNER',1),(?,?,?,?,'WATCHER',2)", uuid.NewString(), req, user, role, uuid.NewString(), req, other, role).Error)
	write := func(values we.Values) error {
		return db.Transaction(func(tx *gorm.DB) error {
			l := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{DefaultDB: tx})
			return l.writeWorkflowRequirementValues(req, user, values)
		})
	}
	must(write(we.Values{"follower_user_ids": []string{user}}))
	var active []struct{ UserID, MemberType string }
	must(db.Table("requirement_participants").Where("deleted_at IS NULL").Order("member_type").Find(&active).Error)
	if len(active) != 2 || active[0].MemberType != "OWNER" || active[1].MemberType != "WATCHER" || active[1].UserID != user {
		t.Fatalf("role loss: %+v", active)
	}
	l := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{DefaultDB: db})
	values, err := l.readWorkflowRequirementValues(&model.Requirements{Id: req, Extra: `{"lifecycle":{"actualProposer":"需求人"}}`, InfoReviewComplexity: sql.NullString{String: "L2", Valid: true}, InfoReviewClientTypes: pq.StringArray{"APP"}, InfoReviewSites: pq.StringArray{"NONE"}})
	must(err)
	if values["actual_proposer"] != "需求人" || !reflect.DeepEqual(values["info_review_client_types"], []any{"APP"}) || !reflect.DeepEqual(values["follower_user_ids"], []any{user}) {
		t.Fatalf("invalid persisted form values: %v", values)
	}
	if err = write(we.Values{"follower_user_ids": []string{uuid.NewString()}}); err == nil {
		t.Fatal("missing user accepted")
	}
	var count int64
	must(db.Table("requirement_participants").Where("member_type='WATCHER' AND deleted_at IS NULL AND user_id=?", user).Count(&count).Error)
	if count != 1 {
		t.Fatal("failed save changed watchers")
	}
	must(write(we.Values{"follower_user_ids": []string{}}))
	must(db.Table("requirement_participants").Where("deleted_at IS NULL").Count(&count).Error)
	if count != 1 {
		t.Fatal("clear watchers removed owner")
	}
}
