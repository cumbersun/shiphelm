package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"testing"
)

func TestV3NodeSnapshotPostgresBindsUserTargetAndMemberState(t *testing.T) {
	dsn := os.Getenv("AGENT_MISSION_TEST_DSN")
	if dsn == "" {
		t.Skip("requires dedicated req6943_test")
	}
	db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		t.Fatal(e)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	var name string
	db.Raw("SELECT current_database()").Scan(&name)
	if name != "req6943_test" {
		t.Fatal("dedicated DB required")
	}
	tx := db.Begin()
	defer tx.Rollback()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(tx.Exec(`CREATE TABLE requirements(id uuid PRIMARY KEY,extra jsonb DEFAULT '{}',updated_at timestamptz DEFAULT now(),deleted_at timestamptz);
 CREATE TABLE requirement_phases(id uuid PRIMARY KEY,requirement_id uuid,deleted_at timestamptz);
 CREATE TABLE requirement_nodes(id uuid PRIMARY KEY,requirement_phase_id uuid,status text,updated_at timestamptz DEFAULT now(),deleted_at timestamptz);
 CREATE TABLE work_items(id uuid PRIMARY KEY,requirement_id text,status text,updated_at timestamptz DEFAULT now(),deleted_at timestamptz);
 CREATE TABLE requirement_tasks(id uuid PRIMARY KEY,requirement_id uuid,status text,updated_at timestamptz DEFAULT now(),deleted_at timestamptz);
 CREATE TABLE requirement_node_members(id uuid PRIMARY KEY,requirement_node_id uuid,part_status text,deleted_at timestamptz);`).Error)
	req, phase, node, member, actor := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(tx.Exec("INSERT INTO requirements(id) VALUES(?)", req).Error)
	must(tx.Exec("INSERT INTO requirement_phases(id,requirement_id) VALUES(?,?)", phase, req).Error)
	must(tx.Exec("INSERT INTO requirement_nodes(id,requirement_phase_id,status) VALUES(?,?,'active')", node, phase).Error)
	must(tx.Exec("INSERT INTO requirement_node_members(id,requirement_node_id,part_status) VALUES(?,?,'pending')", member, node).Error)
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	l := NewAgentMCPLogic(ctx, &svc.ServiceContext{DefaultDB: tx})
	first, e := l.agentNodeSnapshotVersion(req, "design")
	must(e)
	other, e := l.agentNodeSnapshotVersion(req, "qa")
	must(e)
	if first == other {
		t.Fatal("target not bound")
	}
	must(tx.Exec("UPDATE requirement_node_members SET part_status='completed' WHERE id=?", member).Error)
	changed, e := l.agentNodeSnapshotVersion(req, "design")
	must(e)
	if changed == first {
		t.Fatal("member state omitted from token")
	}
	t.Log("real PostgreSQL snapshot token changes with target and member completion")
}
