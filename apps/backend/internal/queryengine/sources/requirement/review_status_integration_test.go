package requirement

import (
	"fmt"
	"gateai_aicp/apps/backend/internal/queryengine"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
)

func TestReviewStatusProjectionIntegration(t *testing.T) {
	dsn := os.Getenv("REQ3436_REVIEW_TEST_DSN")
	if dsn == "" {
		t.Skip("REQ3436_REVIEW_TEST_DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	defer raw.Close()
	tx := db.Begin()
	defer tx.Rollback()
	exec := func(q string, args ...any) {
		t.Helper()
		if err := tx.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TEMP TABLE requirements(id uuid,status text,extra jsonb,template_id uuid,current_visible_node_id uuid,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE roles(id uuid,role_key text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_phases(id uuid,phase_code text,phase_order int,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_nodes(id uuid,requirement_id uuid,requirement_phase_id uuid,node_code text,title text,status text,role_id uuid,sort_order int,default_task_rules jsonb,skip_task_generation boolean,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_template_phases(id uuid,template_id uuid,phase_code text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_template_nodes(template_phase_id uuid,node_code text,status_text text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE work_items(id uuid,requirement_id text,requirement_node_id text,work_item_type text,status text,extra jsonb,deleted_at timestamptz) ON COMMIT DROP;`)
	indexes, err := os.ReadFile("../../../../sql/migrations/20260916_requirement_review_status_indexes.sql")
	if err != nil {
		t.Fatal(err)
	}
	// Temp-table transaction uses the deployment index definitions without CONCURRENTLY/public.
	exec(strings.ReplaceAll(strings.ReplaceAll(string(indexes), "CONCURRENTLY", ""), "public.", ""))
	req, tmpl, role := uuid.NewString(), uuid.NewString(), uuid.NewString()
	nodes := []string{uuid.NewString(), uuid.NewString(), uuid.NewString()}
	exec("INSERT INTO roles VALUES(?,'PD',NULL)", role)
	exec("INSERT INTO requirements VALUES(?,'ACTIVE','{}',?,?,NULL)", req, tmpl, nodes[2])
	for i, code := range []string{"START", "RESEARCH", "REVIEW"} {
		phase, tp := uuid.NewString(), uuid.NewString()
		exec("INSERT INTO requirement_phases VALUES(?,?,?,NULL)", phase, code, i+1)
		exec("INSERT INTO requirement_template_phases VALUES(?,?,?,NULL)", tp, tmpl, code)
		exec("INSERT INTO requirement_template_nodes VALUES(?,?,?,NULL)", tp, code, []string{"需求新建", "需求设计", "待评审"}[i])
		exec("INSERT INTO requirement_nodes VALUES(?,?,?,?, 'pending',?,1,NULL,false,NULL)", nodes[i], req, phase, code, role)
	}
	for i, typ := range []string{"REQUIREMENT_INFO_REVIEW", "REQUIREMENT_QUALITY_REVIEW", "REQUIREMENT_QUALITY_REVIEW"} {
		anchor := nodes[1]
		if i == 0 {
			anchor = nodes[0]
		}
		exec("INSERT INTO work_items VALUES(?,?,?,'review','pending',jsonb_build_object('review',jsonb_build_object('reviewType',?::text,'blocksNextNode',false)),NULL)", uuid.NewString(), req, anchor, typ)
	}
	resolved, err := (CurrentVisibleNodeResolver{}).Resolve(queryengine.ResolveContext{ResourceAlias: "r"})
	if err != nil {
		t.Fatal(err)
	}
	from := " FROM requirements r"
	for _, j := range resolved.Joins {
		from += " " + j.Type + " JOIN " + j.Table + " " + j.Alias + " ON " + j.On
	}
	check := func(want string) {
		t.Helper()
		var got string
		if err := tx.Raw("SELECT COALESCE(" + resolved.Expression + ",'')" + from).Scan(&got).Error; err != nil || got != want {
			t.Fatalf("status=%s want=%s err=%v", got, want, err)
		}
		var count int64
		if err := tx.Raw("SELECT COUNT(*)"+from+" WHERE COALESCE("+resolved.Expression+", '') = ?", want).Scan(&count).Error; err != nil || count != 1 {
			t.Fatalf("filter count=%d err=%v", count, err)
		}
		var groups []struct {
			Status string
			Count  int64
		}
		if err := tx.Raw("SELECT " + resolved.Expression + " AS status, COUNT(*) AS count" + from + " GROUP BY " + resolved.Expression).Scan(&groups).Error; err != nil || len(groups) != 1 || groups[0].Status != want {
			t.Fatalf("groups=%v err=%v", groups, err)
		}
	}
	check("需求新建") // future reviews must not override an unfinished new node.
	exec("UPDATE requirement_nodes SET status='done' WHERE id=?", nodes[0])
	check("设计中")
	exec("UPDATE work_items SET status='completed' WHERE requirement_node_id=?", nodes[0])
	check("设计中")
	exec("UPDATE requirement_nodes SET status='done' WHERE id=?", nodes[1])
	check("设计中")
	exec("UPDATE work_items SET status='completed' WHERE id=(SELECT id FROM work_items WHERE requirement_node_id=? LIMIT 1)", nodes[1])
	check("设计中")
	exec("UPDATE work_items SET status='completed'")
	check("待评审")
	exec("UPDATE requirements SET current_visible_node_id=?", nodes[0])
	check("待评审") // stale stored parent after completion.
	exec("UPDATE requirement_nodes SET status='active' WHERE id=?", nodes[0])
	check("需求新建")
	exec("UPDATE requirements SET status='DONE'")
	check("completed")
	exec("UPDATE requirements SET status='TERMINATED'")
	check("terminated")
	exec("UPDATE requirements SET status='ACTIVE'")
	exec("UPDATE requirement_nodes SET status='done' WHERE id=?", nodes[0])
	exec("UPDATE work_items SET status='pending' WHERE requirement_node_id=?", nodes[1])
	check("设计中")
	exec("UPDATE work_items SET deleted_at=now() WHERE requirement_node_id=?", nodes[1])
	check("待评审")
	exec("UPDATE requirement_nodes SET status='active' WHERE id=?", nodes[1])
	check("设计中")
	exec(`UPDATE requirements SET extra='{"lifecycle":{"enabledRoleKeys":["DEV"]}}'`)
	check("")
	exec("UPDATE requirements SET extra='{}'")
	exec("UPDATE requirement_nodes SET status='done' WHERE id=?", nodes[1])
	exec("UPDATE work_items SET deleted_at=NULL, status='pending' WHERE requirement_node_id=?", nodes[1])
	var storedNode string
	if err := tx.Raw("SELECT current_visible_node_id::text FROM requirements WHERE id=?", req).Scan(&storedNode).Error; err != nil || storedNode != nodes[0] {
		t.Fatalf("reads must preserve historical projection: stored=%s err=%v", storedNode, err)
	}
	exec("CREATE TEMP TABLE projection_seed AS SELECT md5(i::text)::uuid id FROM generate_series(1,1000) i")
	exec("INSERT INTO requirements SELECT id,'ACTIVE','{}',?::uuid,NULL,NULL FROM projection_seed", tmpl)
	exec("INSERT INTO requirement_nodes SELECT md5(s.id::text||n.id::text)::uuid,s.id,n.requirement_phase_id,n.node_code,n.status,n.role_id,n.sort_order,n.default_task_rules,n.skip_task_generation,NULL FROM projection_seed s CROSS JOIN requirement_nodes n WHERE n.requirement_id=?", req)
	exec("INSERT INTO work_items SELECT md5(s.id::text||w.id::text)::uuid,s.id::text,md5(s.id::text||w.requirement_node_id)::uuid::text,w.work_item_type,w.status,w.extra,w.deleted_at FROM projection_seed s CROSS JOIN work_items w WHERE w.requirement_id=?", req)
	exec("ANALYZE requirement_nodes; ANALYZE work_items; ANALYZE requirements")
	var plan string
	if err := tx.Raw("EXPLAIN (ANALYZE, FORMAT JSON) SELECT " + resolved.Expression + ",COUNT(*)" + from + " GROUP BY " + resolved.Expression).Scan(&plan).Error; err != nil {
		t.Fatal(err)
	}
	t.Logf("1001-requirement grouped projection plan: %s", plan)

	if !strings.Contains(resolved.Expression, "completed") {
		t.Fatal("terminal mapping missing")
	}
}

// 回归：节点自身角色未启用、仅靠 default_task_rules 里的角色带出时，
// 有效节点投影必须能定位到它，需求状态才能取到该节点的 status_text。
// 只认自身 role_id 会让"流程图里可见"的规则节点在状态投影里消失，
// 需求状态只能回退成节点标题/进行中。
func TestEffectiveNodeRuleRoleProjectionIntegration(t *testing.T) {
	dsn := os.Getenv("REQ3436_REVIEW_TEST_DSN")
	if dsn == "" {
		t.Skip("REQ3436_REVIEW_TEST_DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	defer raw.Close()
	tx := db.Begin()
	defer tx.Rollback()
	exec := func(q string, args ...any) {
		t.Helper()
		if err := tx.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TEMP TABLE requirements(id uuid,status text,extra jsonb,template_id uuid,current_visible_node_id uuid,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE roles(id uuid,role_key text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE requirement_phases(id uuid,phase_code text,phase_order int,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE requirement_nodes(id uuid,requirement_id uuid,requirement_phase_id uuid,node_code text,title text,status text,role_id uuid,sort_order int,default_task_rules jsonb,skip_task_generation boolean,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE requirement_template_phases(id uuid,template_id uuid,phase_code text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE requirement_template_nodes(template_phase_id uuid,node_code text,status_text text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE work_items(id uuid,requirement_id text,requirement_node_id text,work_item_type text,status text,extra jsonb,deleted_at timestamptz) ON COMMIT DROP;`)

	req, tmpl := uuid.NewString(), uuid.NewString()
	startPhase, testPhase := uuid.NewString(), uuid.NewString()
	startTP, testTP := uuid.NewString(), uuid.NewString()
	startNode, testNode := uuid.NewString(), uuid.NewString()
	startRole, ruleRole := uuid.NewString(), uuid.NewString()

	exec("INSERT INTO roles VALUES(?,'PD',NULL)", startRole)
	exec("INSERT INTO roles VALUES(?,'DEV',NULL)", ruleRole)
	exec(`INSERT INTO requirements VALUES(?,'ACTIVE','{"lifecycle":{"enabledRoleKeys":["DEV"]}}',?,NULL,NULL)`, req, tmpl)

	exec("INSERT INTO requirement_phases VALUES(?,?,?,NULL)", startPhase, "START", 1)
	exec("INSERT INTO requirement_phases VALUES(?,?,?,NULL)", testPhase, "TEST", 2)
	exec("INSERT INTO requirement_template_phases VALUES(?,?,?,NULL)", startTP, tmpl, "START")
	exec("INSERT INTO requirement_template_phases VALUES(?,?,?,NULL)", testTP, tmpl, "TEST")
	exec("INSERT INTO requirement_template_nodes VALUES(?,?,?,NULL)", startTP, "START", "需求新建")
	exec("INSERT INTO requirement_template_nodes VALUES(?,?,?,NULL)", testTP, "TEST", "测试中")

	exec("INSERT INTO requirement_nodes VALUES(?,?,?,?, 'done',?,1,NULL,false,NULL)", startNode, req, startPhase, "START", startRole)
	rules := fmt.Sprintf(`[{"ruleKey":"dev-test","title":"测试验证","roleId":"%s","taskKind":"delivery"}]`, ruleRole)
	exec("INSERT INTO requirement_nodes VALUES(?,?,?,?, 'active',?,1,?::jsonb,false,NULL)", testNode, req, testPhase, "TEST", startRole, rules)

	resolved, err := (CurrentVisibleNodeResolver{}).Resolve(queryengine.ResolveContext{ResourceAlias: "r"})
	if err != nil {
		t.Fatal(err)
	}
	from := " FROM requirements r"
	for _, j := range resolved.Joins {
		from += " " + j.Type + " JOIN " + j.Table + " " + j.Alias + " ON " + j.On
	}
	var got string
	if err := tx.Raw("SELECT COALESCE(" + resolved.Expression + ",'')" + from).Scan(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got != "测试中" {
		t.Fatalf("规则角色带出的节点应参与有效节点投影，status=%q want=测试中", got)
	}
}
