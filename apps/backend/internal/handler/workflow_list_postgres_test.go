package handler

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// A fresh disposable database verifies real PostgreSQL count/filter/order/page semantics.
func TestWorkflowListPagingAndUsagePostgres(t *testing.T) {
	dsn := os.Getenv("WORKFLOW_TEST_DSN")
	if dsn == "" {
		t.Skip("WORKFLOW_TEST_DSN not configured")
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	name := "workflow_list_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = admin.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP DATABASE " + name + " WITH (FORCE)")
	db, err := gorm.Open(postgres.Open(dsn+" dbname="+name), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	defer conn.Close()
	must := func(query string, args ...any) {
		t.Helper()
		if err := db.Exec(query, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	must(`CREATE TABLE users(id text PRIMARY KEY, username text, avatar_url text, deleted_at timestamptz);
CREATE TABLE workflows(id text PRIMARY KEY,name text,description text,scope_type text,scene text,status text,owner_user_id text,graph jsonb,call_count bigint DEFAULT 0,created_at timestamptz,updated_at timestamptz,deleted_at timestamptz);
CREATE TABLE workflow_publications(id text PRIMARY KEY,workflow_id text,version int,graph jsonb);
CREATE TABLE workflow_node_bindings(id text,workflow_id text,template_id text,template_name text,node_id text,node_name text,is_default bool,created_at timestamptz);
CREATE TABLE requirement_templates(id text PRIMARY KEY,name text,deleted_at timestamptz);
CREATE TABLE requirement_template_phases(id text PRIMARY KEY,template_id text,deleted_at timestamptz);
CREATE TABLE requirement_template_nodes(id text PRIMARY KEY,template_phase_id text,title text,default_task_rules jsonb,deleted_at timestamptz);
CREATE TABLE workflow_favorites(workflow_id text,user_id text,PRIMARY KEY(workflow_id,user_id));
CREATE TABLE work_items(id text PRIMARY KEY,workflow_publication_id text,deleted_at timestamptz);
CREATE TABLE workflow_execution_instances(id text PRIMARY KEY,work_item_id text,status text);
CREATE TABLE workflow_execution_steps(id text PRIMARY KEY,instance_id text,input_revision int);
CREATE TABLE local_conversations(id text PRIMARY KEY,workflow_step_id text,status text);
CREATE TABLE local_conversation_runs(id text PRIMARY KEY,conversation_id text,workflow_input_revision int,status text);
CREATE TABLE workflow_execution_confirmations(id text PRIMARY KEY,instance_id text);
INSERT INTO users VALUES ('alice','Alice','avatar',NULL),('bob','Bob','',NULL);`)
	for i := 0; i < 23; i++ {
		must(`INSERT INTO workflows VALUES (?,?,'description','PERSONAL','需求设计','PUBLISHED','alice','{"nodes":[],"edges":[]}',0,?,?,NULL)`, fmt.Sprint(i), fmt.Sprintf("流程%02d", i), time.Now(), time.Date(2026, 10, 23, 10, 0, 0, 0, time.UTC))
	}
	must(`UPDATE workflows SET owner_user_id='bob',scope_type='ORGANIZATION' WHERE id='22';
INSERT INTO workflows VALUES ('hidden','private','','PERSONAL','质量测试','DRAFT','bob','{"nodes":[],"edges":[]}',0,now(),now(),NULL);
INSERT INTO workflow_publications VALUES ('p1','0',1,'{}'),('p2','0',2,'{}');
INSERT INTO work_items VALUES ('t1','p1',NULL),('t2','p2',now()),('t3','p2',NULL);
INSERT INTO workflow_execution_instances VALUES ('i1','t1','ACTIVE'),('i2','t2','CANCELLED'),('i3','t3','ACTIVE');
INSERT INTO workflow_execution_steps VALUES ('s1','i1',3),('s2','i1',1),('s3','i3',1);
INSERT INTO local_conversations VALUES ('c1','s1','archived'),('c2','s2','active'),('empty','s3','active');
INSERT INTO local_conversation_runs VALUES ('r1','c1',1,'failed'),('r2','c1',2,'completed'),('r3','c2',1,'queued');
INSERT INTO workflow_execution_confirmations VALUES ('confirm1','i1'),('confirm2','i2');
INSERT INTO workflow_favorites VALUES ('0','alice'),('0','bob'),('22','alice');`)
	sc := &svc.ServiceContext{DefaultDB: db}
	get := func(query string) (rows []workflowResponse, total int64, page int) {
		t.Helper()
		rec := httptest.NewRecorder()
		ListWorkflowsHandler(sc)(rec, workflowRequest(http.MethodGet, "/api/workflows"+query, "", "alice"))
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", query, rec.Code, rec.Body.String())
		}
		var body struct {
			Data struct {
				List  []workflowResponse `json:"list"`
				Total int64              `json:"total"`
				Page  int                `json:"page"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Data.List, body.Data.Total, body.Data.Page
	}
	rows, total, page := get("?page=1&pageSize=10&sortBy=callCount&sortOrder=desc")
	if len(rows) != 10 || total != 23 || page != 1 || rows[0].ID != "0" || rows[0].CallCount != 2 {
		t.Fatalf("page1 count=%d total=%d page=%d first=%+v", len(rows), total, page, rows[0])
	}
	rows, total, page = get("?page=99&pageSize=10")
	if len(rows) != 3 || total != 23 || page != 3 {
		t.Fatalf("clamped: %d %d %d", len(rows), total, page)
	}
	rows, total, _ = get("?page=1&pageSize=10&view=favorites&sortBy=favoriteCount&sortOrder=desc")
	if len(rows) != 2 || total != 2 || rows[0].ID != "0" || rows[0].FavoriteCount != 2 || !rows[0].IsFavorited {
		t.Fatalf("favorites: %+v total=%d", rows, total)
	}
	_, total, _ = get("?page=1&pageSize=10&view=mine")
	if total != 22 {
		t.Fatalf("mine=%d", total)
	}
	_, total, _ = get("?page=1&pageSize=10&scopeType=ORGANIZATION")
	if total != 1 {
		t.Fatalf("scope=%d", total)
	}
	rows, total, page = get("?page=3&pageSize=10&q=流程02")
	if total != 1 || page != 1 || rows[0].ID != "2" {
		t.Fatalf("search=%+v %d %d", rows, total, page)
	}
	rows, total, _ = get("?page=1&pageSize=10&q=%25")
	if len(rows) != 0 || total != 0 {
		t.Fatal("literal percent treated as wildcard")
	}
	rows, total, _ = get("?page=1&pageSize=10&scene=质量测试")
	if len(rows) != 0 || total != 0 {
		t.Fatal("permission/filter leak")
	}
	first, _, _ := get("?page=1&pageSize=10&sortBy=callCount&sortOrder=asc")
	second, _, _ := get("?page=2&pageSize=10&sortBy=callCount&sortOrder=asc")
	seen := map[string]bool{}
	for _, r := range append(first, second...) {
		if seen[r.ID] {
			t.Fatal("unstable page duplicate")
		}
		seen[r.ID] = true
	}
	// Rolled-back execution requests cannot contribute to the aggregate.
	_ = db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec(`INSERT INTO local_conversation_runs VALUES ('rollback','empty',1,'queued')`).Error; e != nil {
			t.Fatal(e)
		}
		return fmt.Errorf("abort")
	})
	rows, _, _ = get("?page=1&pageSize=10&sortBy=callCount&sortOrder=desc")
	if rows[0].CallCount != 2 {
		t.Fatal("rollback counted")
	}
	rows, _, _ = get("")
	if len(rows) != 23 {
		t.Fatalf("legacy selector truncated: %d", len(rows))
	}
	rec := httptest.NewRecorder()
	req := pathvar.WithVars(workflowRequest(http.MethodGet, "/api/workflows/0", "", "alice"), map[string]string{"id": "0"})
	GetWorkflowHandler(sc)(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"callCount":2`) {
		t.Fatalf("detail usage drift: %s", rec.Body.String())
	}
	// Usage is derived from current task rules, not stale reverse bindings.
	must(`INSERT INTO requirement_templates VALUES ('t1','模板一',NULL),('t2','模板二',NULL),('deleted','已删除',now());
INSERT INTO requirement_template_phases VALUES ('p1','t1',NULL),('p2','t2',NULL),('pd','deleted',NULL);
INSERT INTO requirement_template_nodes VALUES
 ('n1','p1','设计','[{"workflowId":"0"},{"workflowId":"0"},{"workflowId":"1"}]',NULL),
 ('n2','p2','开发','[{"workflowId":"0"}]',NULL),
 ('nd','pd','隐藏','[{"workflowId":"0"}]',NULL),
 ('empty','p1','空配置','null',NULL);
INSERT INTO workflow_node_bindings VALUES ('old','0','t1','错误模板','gone','旧节点',true,now());`)
	usage := []workflowRow{{ID: "0"}, {ID: "1"}}
	if err := hydrateWorkflowPublicationMetadata(db, usage); err != nil {
		t.Fatal(err)
	}
	if len(usage[0].Bindings) != 2 || len(usage[1].Bindings) != 1 || strings.Contains(usage[0].BindingSummary, "旧节点") {
		t.Fatalf("incorrect task-rule usage: %+v", usage)
	}
	must(`UPDATE requirement_template_nodes SET default_task_rules='[]' WHERE id='n1'`)
	usage = []workflowRow{{ID: "0"}, {ID: "1"}}
	if err := hydrateWorkflowPublicationMetadata(db, usage); err != nil {
		t.Fatal(err)
	}
	if len(usage[0].Bindings) != 1 || len(usage[1].Bindings) != 0 {
		t.Fatalf("stale usage: %+v", usage)
	}

}
