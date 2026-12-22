package requirement

import (
	"gateai_aicp/apps/backend/internal/queryengine"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestRequirementStatusSortPostgres(t *testing.T) {
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL test database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var database string
	if err := db.Raw("SELECT current_database()").Scan(&database).Error; err != nil || !strings.HasSuffix(database, "_test") {
		t.Fatal("refusing non-test database")
	}
	tx := db.Begin()
	defer tx.Rollback()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(tx.Exec(`CREATE TEMP TABLE requirements(id uuid,status text,extra jsonb,template_id uuid,current_visible_node_id uuid,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE roles(id uuid,role_key text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_phases(id uuid,phase_code text,phase_order int,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_nodes(id uuid,requirement_id uuid,requirement_phase_id uuid,node_code text,title text,status text,role_id uuid,sort_order int,default_task_rules jsonb,skip_task_generation boolean,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_template_phases(id uuid,template_id uuid,phase_code text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_template_nodes(template_phase_id uuid,node_code text,status_text text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE work_items(id uuid,requirement_id text,requirement_node_id text,work_item_type text,status text,extra jsonb,deleted_at timestamptz) ON COMMIT DROP;`).Error)
	completed, terminated, empty := uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(tx.Exec("INSERT INTO requirements(id,status,extra) VALUES(?,'DONE','{}'),(?,'TERMINATED','{}')", completed, terminated).Error)
	// 故意打乱插入顺序，节点顺序相同，证明排序取决于固定状态顺序。
	states := []string{"发布中", "测试中", "新建", "开发中", "待评审", "预发测试中", "排期中", "设计中", "自定义状态", "UI设计中", "需求新建", "需求设计", "需求开发", "需求测试", "需求验收", "线上验收"}
	idsByState := map[string]string{}
	for _, status := range states {
		id, phase, template, templatePhase := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
		idsByState[status] = id
		must(tx.Exec("INSERT INTO requirements(id,status,extra,template_id) VALUES(?,'ACTIVE','{}',?)", id, template).Error)
		must(tx.Exec("INSERT INTO requirement_phases(id,phase_code,phase_order) VALUES(?,'phase',1)", phase).Error)
		must(tx.Exec("INSERT INTO requirement_nodes(id,requirement_id,requirement_phase_id,node_code,status,sort_order,skip_task_generation) VALUES(?,?,?,'node','pending',1,true)", uuid.NewString(), id, phase).Error)
		must(tx.Exec("INSERT INTO requirement_template_phases(id,template_id,phase_code) VALUES(?,?,'phase')", templatePhase, template).Error)
		must(tx.Exec("INSERT INTO requirement_template_nodes(template_phase_id,node_code,status_text) VALUES(?,'node',?)", templatePhase, status).Error)
	}
	must(tx.Exec("INSERT INTO requirements(id,status,extra) VALUES(?,'ACTIVE','{}')", empty).Error)
	// The instance-only follow-up has no template row and can use a collision-safe code.
	followupID := idsByState["自定义状态"]
	must(tx.Exec("UPDATE requirements SET extra=jsonb_build_object('lifecycle',jsonb_build_object('developmentFlow',jsonb_build_object('templateId',template_id,'manualCard','follow_1','skipped',true))) WHERE id=?", followupID).Error)
	must(tx.Exec("INSERT INTO requirement_nodes(id,requirement_id,requirement_phase_id,node_code,title,status,sort_order,skip_task_generation) SELECT ?,requirement_id,requirement_phase_id,'follow_1','进行中','pending',0,true FROM requirement_nodes WHERE requirement_id=?", uuid.NewString(), followupID).Error)
	resolved, err := (CurrentVisibleNodeResolver{}).Resolve(queryengine.ResolveContext{ResourceAlias: "r"})
	must(err)
	from := " FROM requirements r"
	for _, join := range resolved.Joins {
		from += " " + join.Type + " JOIN " + join.Table + " " + join.Alias + " ON " + join.On
	}
	assertStatus := func(want string) {
		t.Helper()
		var grouped []struct {
			Value string
			Count int
		}
		must(tx.Raw("SELECT "+resolved.Expression+" AS value, count(*) AS count"+from+" WHERE r.id=? GROUP BY 1", followupID).Scan(&grouped).Error)
		if len(grouped) != 1 || grouped[0].Value != want || grouped[0].Count != 1 {
			t.Fatalf("grouped status=%+v want=%q", grouped, want)
		}
		var matched []string
		must(tx.Raw("SELECT r.id"+from+" WHERE "+resolved.Expression+"=?", want).Scan(&matched).Error)
		if !reflect.DeepEqual(matched, []string{followupID}) {
			t.Fatalf("filter %q matched %v", want, matched)
		}
	}
	assertStatus("进行中")
	must(tx.Exec("UPDATE requirement_nodes SET deleted_at=now() WHERE requirement_id=? AND node_code='follow_1'", followupID).Error)
	must(tx.Exec("UPDATE requirements SET extra=jsonb_set(extra,'{lifecycle,developmentFlow,skipped}','false') WHERE id=?", followupID).Error)
	assertStatus("自定义状态")
	idsByState["completed"], idsByState["terminated"] = completed, terminated
	for _, direction := range []string{"ASC", "DESC"} {
		resolved, err := (CurrentVisibleNodeResolver{}).Resolve(queryengine.ResolveContext{ResourceAlias: "r", SortDirection: direction})
		must(err)
		from := " FROM requirements r"
		for _, join := range resolved.Joins {
			from += " " + join.Type + " JOIN " + join.Table + " " + join.Alias + " ON " + join.On
		}
		var ids []string
		must(tx.Raw("SELECT r.id" + from + " ORDER BY " + resolved.Expression + " " + direction + " NULLS LAST,r.id " + direction).Scan(&ids).Error)
		// 两套模板按表中的状态统一排序；旧模板的验收归入测试，线上验收归入发布。
		groups := [][]string{
			{"新建", "需求新建"},
			{"设计中", "需求设计", "UI设计中"},
			{"待评审"},
			{"排期中"},
			{"开发中", "需求开发"},
			{"测试中", "需求测试", "需求验收"},
			{"预发测试中"},
			{"发布中", "线上验收"},
			{"自定义状态"},
			{"completed"},
			{"terminated"},
		}
		var want []string
		for i := range groups {
			index := i
			if direction == "DESC" {
				index = len(groups) - 1 - i
			}
			var groupIDs []string
			for _, status := range groups[index] {
				groupIDs = append(groupIDs, idsByState[status])
			}
			// 与 Search 一致，相同状态以主键按请求方向兜底。
			sort.Strings(groupIDs)
			if direction == "DESC" {
				sort.Sort(sort.Reverse(sort.StringSlice(groupIDs)))
			}
			want = append(want, groupIDs...)
		}
		want = append(want, empty)
		if !reflect.DeepEqual(ids, want) {
			t.Fatalf("%s sort=%v want=%v", direction, ids, want)
		}
	}
}
