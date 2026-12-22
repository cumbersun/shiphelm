package logic

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"context"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/types"
)

// The fixture schema copies the real table definitions (CHECK and UNIQUE
// constraints included) from public, so phase/node slot reuse is exercised
// against the production constraint shape.
type typeSwitchFixture struct {
	t        *testing.T
	db       *gorm.DB
	schema   string
	roles    map[string]string
	regular  string
	quick    string
	reqID    string
	nodeIDs  map[string]string
	taskIDs  map[string]string
	userIDs  map[string]string
	partIDs  map[string]string
	phaseIDs map[string]string
}

func newTypeSwitchFixture(t *testing.T) *typeSwitchFixture {
	dsn := os.Getenv("TYPE_SWITCH_TEST_DSN")
	if dsn == "" {
		t.Skip("TYPE_SWITCH_TEST_DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	f := &typeSwitchFixture{t: t, db: db, schema: "type_switch_" + strings.ReplaceAll(uuid.NewString()[:8], "-", ""),
		roles: map[string]string{}, nodeIDs: map[string]string{}, taskIDs: map[string]string{}, userIDs: map[string]string{}, partIDs: map[string]string{}, phaseIDs: map[string]string{}}
	if err := db.Exec("CREATE SCHEMA " + f.schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Exec("DROP SCHEMA " + f.schema + " CASCADE")
		if raw, err := db.DB(); err == nil {
			raw.Close()
		}
	})
	f.tx(func(tx *gorm.DB) error {
		for _, table := range []string{"roles", "requirement_templates", "requirement_template_phases", "requirement_template_nodes", "requirements", "requirement_phases", "requirement_nodes", "work_items", "requirement_participants"} {
			if err := tx.Exec(fmt.Sprintf("CREATE TABLE %s (LIKE public.%s INCLUDING ALL)", table, table)).Error; err != nil {
				return err
			}
		}
		return nil
	})
	f.seed()
	return f
}

func (f *typeSwitchFixture) tx(fn func(*gorm.DB) error) {
	f.t.Helper()
	if err := f.txErr(fn); err != nil {
		f.t.Fatal(err)
	}
}

func (f *typeSwitchFixture) txErr(fn func(*gorm.DB) error) error {
	return f.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL search_path TO " + f.schema).Error; err != nil {
			return err
		}
		return fn(tx)
	})
}

type fixtureTemplateNode struct {
	phase      string
	phaseOrder int
	code       string
	title      string
	role       string
	rules      []fixtureRule
}

type fixtureRule struct{ key, title, role, kind, subType string }

func (f *typeSwitchFixture) rulesJSON(rules []fixtureRule) string {
	items := []map[string]any{}
	for _, r := range rules {
		item := map[string]any{"ruleKey": r.key, "title": r.title, "roleId": f.roles[r.role], "taskKind": r.kind}
		if r.subType != "" {
			item["taskSubType"] = r.subType
		}
		items = append(items, item)
	}
	raw, _ := json.Marshal(items)
	return string(raw)
}

var fixtureRegularNodes = []fixtureTemplateNode{
	{"START", 1, "start_1", "新建", "PD", nil},
	{"RESEARCH", 2, "research_1", "需求设计", "PD", []fixtureRule{{"research_1", "产品方案设计", "PD", "delivery", ""}, {"research_2", "UI设计", "UI", "delivery", ""}}},
	{"REVIEW", 3, "review_1", "需求外审", "PD", []fixtureRule{{"review_1", "需求外审", "PD", "operation", "review"}}},
	{"SCHEDULING", 4, "scheduling_1", "评估排期", "PMO", []fixtureRule{{"scheduling_1", "评估排期", "PMO", "operation", "default"}}},
	{"IMPLEMENT", 5, "implement_1", "开发联调", "DEV", []fixtureRule{{"implement_1", "开发联调", "DEV", "delivery", ""}}},
	{"TEST", 6, "test_1", "测试验证", "QC", []fixtureRule{{"test_1", "测试验证", "QC", "delivery", ""}, {"test_2", "PD验收", "PD", "operation", "default"}, {"test_3", "UI验收", "UI", "operation", "default"}, {"sec_1", "SEC验证", "SEC", "delivery", ""}}},
	{"PRE_RELEASE", 7, "pre_release_1", "预发验证", "PD", []fixtureRule{{"pre_1", "PD预发验收", "PD", "delivery", ""}}},
	{"RELEASE", 8, "release_1", "生产发布", "DEV", []fixtureRule{{"release_1", "发布", "DEV", "operation", "release"}, {"release_2", "线上验收", "QC", "operation", "release"}, {"release_pd", "PD生产验收", "PD", "delivery", ""}}},
}

var fixtureQuickNodes = []fixtureTemplateNode{
	{"START", 1, "start_1", "新建", "PD", nil},
	{"IMPLEMENT", 2, "implement_1", "开发联调", "DEV", []fixtureRule{{"implement_1", "开发联调", "DEV", "delivery", ""}}},
	{"TEST", 3, "test_1", "测试验证", "QC", []fixtureRule{{"test_1", "测试验证", "QC", "delivery", ""}}},
	{"RELEASE", 4, "release_1", "生产发布", "DEV", []fixtureRule{{"release_1", "发布", "DEV", "operation", "default"}, {"release_2", "线上验收", "QC", "operation", "default"}}},
}

func (f *typeSwitchFixture) seedTemplate(tx *gorm.DB, key, name string, isDefault bool, nodes []fixtureTemplateNode) (string, error) {
	id := uuid.NewString()
	if err := tx.Exec(`INSERT INTO requirement_templates(id, template_key, name, status, is_default) VALUES(?,?,?,'PUBLISHED',?)`, id, key, name, isDefault).Error; err != nil {
		return "", err
	}
	phases := map[string]string{}
	for _, n := range nodes {
		if _, ok := phases[n.phase]; !ok {
			phases[n.phase] = uuid.NewString()
			if err := tx.Exec(`INSERT INTO requirement_template_phases(id, template_id, phase_code, phase_name, phase_order) VALUES(?,?,?,?,?)`, phases[n.phase], id, n.phase, n.phase+"阶段", n.phaseOrder).Error; err != nil {
				return "", err
			}
		}
		if err := tx.Exec(`INSERT INTO requirement_template_nodes(id, template_phase_id, role_id, node_code, title, series, sort_order, node_type, default_task_rules) VALUES(?,?,?,?,?,'flow',1,'WORKFLOW_CARD',?::jsonb)`,
			uuid.NewString(), phases[n.phase], f.roles[n.role], n.code, n.title, f.rulesJSON(n.rules)).Error; err != nil {
			return "", err
		}
	}
	return id, nil
}

func (f *typeSwitchFixture) seed() {
	f.tx(func(tx *gorm.DB) error {
		for _, r := range [][2]string{{"PD", "PD"}, {"UI", "UI"}, {"DEV", "DEV"}, {"BE", "DEV"}, {"QC", "QC"}, {"SEC", "SEC"}, {"PMO", "PM"}} {
			f.roles[r[0]] = uuid.NewString()
			if err := tx.Exec(`INSERT INTO roles(id, role_key, name, status, category) VALUES(?,?,?,'ACTIVE',?)`, f.roles[r[0]], r[0], r[0], r[1]).Error; err != nil {
				return err
			}
		}
		var err error
		if f.regular, err = f.seedTemplate(tx, "regular", "常规需求", true, fixtureRegularNodes); err != nil {
			return err
		}
		if f.quick, err = f.seedTemplate(tx, "quick", "快速优化", false, fixtureQuickNodes); err != nil {
			return err
		}
		for _, u := range []string{"pm", "pd", "ui", "be", "qc", "sec", "watch"} {
			f.userIDs[u] = uuid.NewString()
		}
		members := []types.CreateLifecycleProjectMemberRoleGroup{
			{RoleKey: "PMO", MemberType: "PARTICIPANT", Users: []string{f.userIDs["pm"]}},
			{RoleKey: "PD", MemberType: "PARTICIPANT", Users: []string{f.userIDs["pd"]}},
			{RoleKey: "UI", MemberType: "PARTICIPANT", Users: []string{f.userIDs["ui"]}},
			{RoleKey: "BE", MemberType: "PARTICIPANT", Users: []string{f.userIDs["be"]}},
			{RoleKey: "QC", MemberType: "PARTICIPANT", Users: []string{f.userIDs["qc"]}},
			{RoleKey: "SEC", MemberType: "PARTICIPANT", Users: []string{f.userIDs["sec"]}},
			{RoleKey: "UI", MemberType: "WATCHER", Users: []string{f.userIDs["watch"]}},
		}
		cards := map[string]types.LifecycleCardState{}
		for _, n := range fixtureRegularNodes {
			cards[n.code] = types.LifecycleCardState{Status: types.LifecycleCardStatusPending, Title: n.title}
		}
		extra, _ := json.Marshal(map[string]any{"lifecycle": map[string]any{"members": members, "enabledRoleKeys": []string{"PMO", "PD", "UI", "BE", "QC", "SEC"}, "cards": cards}, "other": "kept"})
		f.reqID = uuid.NewString()
		if err := tx.Exec(`INSERT INTO requirements(id, requirement_no, project_id, title, description, priority, status, current_phase_code, template_id, template_name_snapshot, template_version_snapshot, requirement_type, pm_user_id, extra)
 VALUES(?,?,?,?,'','P1','ACTIVE','TEST',?,'常规需求',1,'PRODUCT',?,?::jsonb)`, f.reqID, "REQ-"+f.reqID[:8], uuid.NewString(), "类型切换", f.regular, f.userIDs["pm"], string(extra)).Error; err != nil {
			return err
		}
		status := "done"
		for i, n := range fixtureRegularNodes {
			if _, ok := f.phaseIDs[n.phase]; !ok {
				f.phaseIDs[n.phase] = uuid.NewString()
				if err := tx.Exec(`INSERT INTO requirement_phases(id, requirement_id, phase_code, phase_name, phase_order, status) VALUES(?,?,?,?,?,'PENDING')`, f.phaseIDs[n.phase], f.reqID, n.phase, n.phase+"阶段", n.phaseOrder).Error; err != nil {
					return err
				}
			}
			if n.code == "test_1" {
				status = "active"
			}
			f.nodeIDs[n.code] = uuid.NewString()
			if err := tx.Exec(`INSERT INTO requirement_nodes(id, requirement_id, requirement_phase_id, role_id, node_code, title, node_type, status, sort_order, default_task_rules, extra)
 VALUES(?,?,?,?,?,?,'WORKFLOW_CARD',?,?,?::jsonb,'{"schedules":[{"start":"2026-11-01"}]}'::jsonb)`, f.nodeIDs[n.code], f.reqID, f.phaseIDs[n.phase], f.roles[n.role], n.code, n.title, status, 1+i%1, f.rulesJSON(n.rules)).Error; err != nil {
				return err
			}
			if status == "active" {
				status = "pending"
			}
		}
		if err := tx.Exec(`UPDATE requirements SET current_visible_node_id = ? WHERE id = ?`, f.nodeIDs["test_1"], f.reqID).Error; err != nil {
			return err
		}
		parts := [][3]string{{"pm", "PMO", "PARTICIPANT"}, {"pd", "PD", "PARTICIPANT"}, {"ui", "UI", "PARTICIPANT"}, {"be", "BE", "PARTICIPANT"}, {"qc", "QC", "PARTICIPANT"}, {"sec", "SEC", "PARTICIPANT"}, {"watch", "UI", "WATCHER"}}
		for _, p := range parts {
			f.partIDs[p[0]] = uuid.NewString()
			if err := tx.Exec(`INSERT INTO requirement_participants(id, requirement_id, user_id, role_id, member_type) VALUES(?,?,?,?,?)`, f.partIDs[p[0]], f.reqID, f.userIDs[p[0]], f.roles[p[1]], p[2]).Error; err != nil {
				return err
			}
		}
		tasks := []struct{ name, node, title, status, rule, kind, sub, user, itemType string }{
			{"info-review", "start_1", "信息审查", "completed", "", "", "", "pd", "review"},
			{"design", "research_1", "产品方案设计", "completed", "research_1", "delivery", "", "pd", "requirement"},
			{"ui-design", "research_1", "UI设计", "in_progress", "research_2", "delivery", "", "ui", "requirement"},
			{"qc", "test_1", "测试验证", "in_progress", "test_1", "delivery", "", "qc", "requirement"},
			{"pd-accept", "test_1", "PD验收", "completed", "test_2", "operation", "default", "pd", "requirement"},
			{"ui-accept", "test_1", "UI验收", "pending", "test_3", "operation", "default", "ui", "requirement"},
			{"sec", "test_1", "SEC验证", "pending", "sec_1", "delivery", "", "sec", "requirement"},
			{"release", "release_1", "发布", "pending", "release_1", "operation", "release", "be", "requirement"},
			{"release-pd", "release_1", "PD生产验收", "pending", "release_pd", "delivery", "", "pd", "requirement"},
		}
		for _, task := range tasks {
			f.taskIDs[task.name] = uuid.NewString()
			extra := "{}"
			if task.name == "info-review" {
				extra = `{"review":{"reviewType":"REQUIREMENT_INFO_REVIEW","systemManaged":true,"displayInFlow":true,"flowPosition":"AFTER_PARENT_NODE","blocksNextNode":true}}`
			}
			if err := tx.Exec(`INSERT INTO work_items(id, requirement_id, requirement_node_id, work_item_type, title, assignee_user_id, status, source_task_rule_key, task_kind, task_sub_type, extra)
 VALUES(?,?,?,?,?,?,?,NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),?::jsonb)`,
				f.taskIDs[task.name], f.reqID, f.nodeIDs[task.node], task.itemType, task.title, f.userIDs[task.user], task.status, task.rule, task.kind, task.sub, extra).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

type generatedTask struct{ nodeCode, ruleKey, user string }

func (f *typeSwitchFixture) switchTo(target string, generate typeSwitchGenerateFunc) (*typeSwitchApplyResult, typeSwitchPlan, error) {
	var result *typeSwitchApplyResult
	var plan typeSwitchPlan
	err := f.txErr(func(tx *gorm.DB) error {
		row, err := loadTypeSwitchRequirement(tx, f.reqID, true)
		if err != nil {
			return err
		}
		regular, quick, err := resolveTypeSwitchTemplatePair(tx, config.RequirementTypeSwitchConf{QuickTemplateID: f.quick})
		if err != nil {
			return err
		}
		current := requirementTypeForTemplate(row.TemplateID, regular, quick)
		tpl := quick
		if target == requirementTypeProduct {
			tpl = regular
		}
		state, err := loadTypeSwitchState(tx, row, current, target)
		if err != nil {
			return err
		}
		if plan, err = buildTypeSwitchPlan(state, *tpl); err != nil {
			return err
		}
		result, err = applyTypeSwitchPlan(tx, row, plan, tpl, typeSwitchBatch{ID: uuid.NewString(), FromType: current, ToType: target, At: time.Now()}, generate)
		return err
	})
	return result, plan, err
}

func (f *typeSwitchFixture) activeNodes() map[string]string {
	var rows []struct {
		ID, NodeCode, Status string
	}
	f.tx(func(tx *gorm.DB) error {
		return tx.Raw(`SELECT id::text AS id, node_code, status FROM requirement_nodes WHERE requirement_id = ? AND deleted_at IS NULL`, f.reqID).Scan(&rows).Error
	})
	out := map[string]string{}
	for _, r := range rows {
		out[r.NodeCode] = r.ID + "|" + r.Status
	}
	return out
}

func (f *typeSwitchFixture) activeTaskNames() []string {
	var ids []string
	f.tx(func(tx *gorm.DB) error {
		return tx.Raw(`SELECT id::text FROM work_items WHERE requirement_id = ? AND deleted_at IS NULL`, f.reqID).Scan(&ids).Error
	})
	return f.taskNames(ids)
}

func (f *typeSwitchFixture) taskNames(ids []string) []string {
	byID := map[string]string{}
	for name, id := range f.taskIDs {
		byID[id] = name
	}
	out := []string{}
	for _, id := range ids {
		if name, ok := byID[id]; ok {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func (f *typeSwitchFixture) activeParticipants() []string {
	var ids []string
	f.tx(func(tx *gorm.DB) error {
		return tx.Raw(`SELECT id::text FROM requirement_participants WHERE requirement_id = ? AND deleted_at IS NULL`, f.reqID).Scan(&ids).Error
	})
	byID := map[string]string{}
	for name, id := range f.partIDs {
		byID[id] = name
	}
	out := []string{}
	for _, id := range ids {
		out = append(out, byID[id])
	}
	sort.Strings(out)
	return out
}

func (f *typeSwitchFixture) requirementSnapshot() (templateID, reqType, nodeID, phase string, extra lifecycleRequirementExtra, root map[string]json.RawMessage) {
	var row struct {
		TemplateID, RequirementType, CurrentVisibleNodeID, CurrentPhaseCode, Extra string
	}
	f.tx(func(tx *gorm.DB) error {
		return tx.Raw(`SELECT template_id::text AS template_id, requirement_type, COALESCE(current_visible_node_id::text,'') AS current_visible_node_id, current_phase_code, extra::text AS extra FROM requirements WHERE id = ?`, f.reqID).Scan(&row).Error
	})
	root, err := parseExtraBucket(row.Extra, &extra)
	if err != nil {
		f.t.Fatal(err)
	}
	return row.TemplateID, row.RequirementType, row.CurrentVisibleNodeID, row.CurrentPhaseCode, extra, root
}

func TestTypeSwitchStoreRoundTripIntegration(t *testing.T) {
	f := newTypeSwitchFixture(t)

	var generated []generatedTask
	record := func(nodeID, nodeCode, nodeTitle string, rule typeSwitchRule, userID string) error {
		generated = append(generated, generatedTask{nodeCode, rule.RuleKey, userID})
		return nil
	}
	if _, _, err := f.switchTo(requirementTypeQuick, record); err != nil {
		t.Fatalf("regular -> quick: %v", err)
	}
	nodes := f.activeNodes()
	if len(nodes) != 4 {
		t.Fatalf("quick flow must have four active nodes, got %v", nodes)
	}
	for _, code := range []string{"start_1", "implement_1", "test_1", "release_1"} {
		if !strings.HasPrefix(nodes[code], f.nodeIDs[code]+"|") {
			t.Fatalf("node %s must keep its id: %v", code, nodes)
		}
	}
	var archivedNodes int64
	f.tx(func(tx *gorm.DB) error {
		return tx.Raw(`SELECT COUNT(*) FROM requirement_nodes WHERE requirement_id = ? AND deleted_at IS NOT NULL AND extra->'typeSwitch'->>'archivedBatch' IS NOT NULL AND extra->'schedules' IS NOT NULL`, f.reqID).Scan(&archivedNodes).Error
	})
	if archivedNodes != 4 {
		t.Fatalf("design/review/scheduling/pre-release must be archived with schedules intact, got %d", archivedNodes)
	}
	if got, want := f.activeTaskNames(), []string{"qc", "release"}; !equalStrings(got, want) {
		t.Fatalf("active tasks = %v, want %v", got, want)
	}
	var infoArchived bool
	f.tx(func(tx *gorm.DB) error {
		return tx.Raw(`SELECT deleted_at IS NOT NULL AND extra->'typeSwitch'->>'archivedBatch' IS NOT NULL FROM work_items WHERE id = ?`, f.taskIDs["info-review"]).Scan(&infoArchived).Error
	})
	if !infoArchived {
		t.Fatal("info review on the shared start node must be archived when switching to quick")
	}
	var pdAcceptStatus string
	f.tx(func(tx *gorm.DB) error {
		return tx.Raw(`SELECT status FROM work_items WHERE id = ?`, f.taskIDs["pd-accept"]).Scan(&pdAcceptStatus).Error
	})
	if pdAcceptStatus != "completed" {
		t.Fatalf("archived tasks keep their status, got %q", pdAcceptStatus)
	}
	if got, want := f.activeParticipants(), []string{"be", "pd", "pm", "qc", "sec", "ui", "watch"}; !equalStrings(got, want) {
		t.Fatalf("participants must be left untouched, got %v want %v", got, want)
	}
	templateID, reqType, currentNode, phase, extra, root := f.requirementSnapshot()
	if templateID != f.quick || reqType != requirementTypeQuick || currentNode != f.nodeIDs["test_1"] || phase != "TEST" {
		t.Fatalf("requirement row = %s %s %s %s", templateID, reqType, currentNode, phase)
	}
	if _, ok := root["other"]; !ok {
		t.Fatal("unrelated extra keys must be preserved")
	}
	if len(extra.Members) != 7 || !equalStrings(extra.EnabledRoleKeys, []string{"PMO", "PD", "UI", "BE", "QC", "SEC"}) {
		t.Fatalf("members and enabled roles must stay unchanged: %+v / %v", extra.Members, extra.EnabledRoleKeys)
	}
	if len(extra.Cards) != 4 || extra.Cards["research_1"].Title != "" {
		t.Fatalf("cards must follow the target flow: %v", extra.Cards)
	}
	// 保留的发布任务子类型是 release，盖不住快速模板里 subType=default 的线上验收。
	if len(generated) != 1 || generated[0].nodeCode != "release_1" || generated[0].ruleKey != "release_2" {
		t.Fatalf("quick flow should only fill the uncovered release_2 task, got %v", generated)
	}

	generated = nil
	if _, _, err := f.switchTo(requirementTypeProduct, record); err != nil {
		t.Fatalf("quick -> regular: %v", err)
	}
	nodes = f.activeNodes()
	if len(nodes) != 8 {
		t.Fatalf("regular flow must have eight active nodes, got %v", nodes)
	}
	for code, want := range map[string]string{"research_1": "done", "review_1": "done", "scheduling_1": "done", "test_1": "active", "pre_release_1": "pending"} {
		if nodes[code] != f.nodeIDs[code]+"|"+want {
			t.Fatalf("node %s = %s, want original id with %s", code, nodes[code], want)
		}
	}
	if got, want := f.activeTaskNames(), []string{"design", "info-review", "pd-accept", "qc", "release", "release-pd", "sec", "ui-accept", "ui-design"}; !equalStrings(got, want) {
		t.Fatalf("switch-archived tasks must come back, got %v want %v", got, want)
	}
	if got, want := f.activeParticipants(), []string{"be", "pd", "pm", "qc", "sec", "ui", "watch"}; !equalStrings(got, want) {
		t.Fatalf("switching back must leave participants untouched, got %v", got)
	}
	var phases []struct {
		Code  string `gorm:"column:phase_code"`
		Order int    `gorm:"column:phase_order"`
		ID    string `gorm:"column:id"`
	}
	f.tx(func(tx *gorm.DB) error {
		return tx.Raw(`SELECT id::text AS id, phase_code, phase_order FROM requirement_phases WHERE requirement_id = ? AND deleted_at IS NULL ORDER BY phase_order`, f.reqID).Scan(&phases).Error
	})
	if len(phases) != 8 || phases[0].Order != 1 || phases[7].Code != "RELEASE" || phases[7].Order != 8 || phases[1].ID != f.phaseIDs["RESEARCH"] {
		t.Fatalf("phases must be restored in template order with original ids: %+v", phases)
	}
	gen := map[string]bool{}
	for _, g := range generated {
		gen[g.nodeCode+"/"+g.ruleKey+"/"+g.user] = true
	}
	if !gen["pre_release_1/pre_1/"+f.userIDs["pd"]] || !gen["release_1/release_2/"+f.userIDs["qc"]] {
		t.Fatalf("new pre-release acceptance and uncovered release acceptance must be generated, got %v", generated)
	}
	for _, key := range []string{"release_1/release_pd/" + f.userIDs["pd"], "test_1/test_2/" + f.userIDs["pd"], "test_1/test_3/" + f.userIDs["ui"], "test_1/sec_1/" + f.userIDs["sec"]} {
		if gen[key] {
			t.Fatalf("restored tasks must not be generated again: %s in %v", key, generated)
		}
	}
	templateID, reqType, currentNode, phase, extra, _ = f.requirementSnapshot()
	if templateID != f.regular || reqType != requirementTypeProduct || currentNode != f.nodeIDs["test_1"] || phase != "TEST" || len(extra.Cards) != 8 {
		t.Fatalf("requirement row after switching back = %s %s %s %s cards=%d", templateID, reqType, currentNode, phase, len(extra.Cards))
	}
}

func TestTypeSwitchStoreCreatesInfoReviewForNativeQuickIntegration(t *testing.T) {
	f := newTypeSwitchFixture(t)
	f.tx(func(tx *gorm.DB) error {
		return tx.Exec(`DELETE FROM work_items WHERE id = ?`, f.taskIDs["info-review"]).Error
	})
	delete(f.taskIDs, "info-review")
	if _, _, err := f.switchTo(requirementTypeQuick, func(string, string, string, typeSwitchRule, string) error { return nil }); err != nil {
		t.Fatalf("regular -> quick: %v", err)
	}
	if _, _, err := f.switchTo(requirementTypeProduct, func(string, string, string, typeSwitchRule, string) error { return nil }); err != nil {
		t.Fatalf("quick -> regular: %v", err)
	}
	var created struct {
		Title, Status, ReviewType, NodeCode string
	}
	f.tx(func(tx *gorm.DB) error {
		return tx.Raw(`SELECT wi.title, wi.status, wi.extra #>> '{review,reviewType}' AS review_type, n.node_code
 FROM work_items wi JOIN requirement_nodes n ON n.id::text = wi.requirement_node_id
 WHERE wi.requirement_id = ? AND wi.deleted_at IS NULL AND wi.work_item_type = 'review'
   AND wi.extra #>> '{review,reviewType}' = 'REQUIREMENT_INFO_REVIEW'`, f.reqID).Scan(&created).Error
	})
	if created.Title != "需求信息审查" || created.Status != "pending" || created.ReviewType != "REQUIREMENT_INFO_REVIEW" || created.NodeCode != "start_1" {
		t.Fatalf("native quick switch must create a pending info review on start_1, got %+v", created)
	}
}

func TestTypeSwitchStoreRollsBackOnFailureIntegration(t *testing.T) {
	f := newTypeSwitchFixture(t)
	beforeNodes, beforeTasks, beforeParts := f.activeNodes(), f.activeTaskNames(), f.activeParticipants()
	_, _, err := f.switchTo(requirementTypeQuick, func(string, string, string, typeSwitchRule, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	// Switching back generates tasks; a failure there must undo every write.
	boom := errors.New("generate failed")
	afterQuickNodes, afterQuickTasks, afterQuickParts := f.activeNodes(), f.activeTaskNames(), f.activeParticipants()
	if _, _, err := f.switchTo(requirementTypeProduct, func(string, string, string, typeSwitchRule, string) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("expected generate failure, got %v", err)
	}
	if templateID, _, _, _, _, _ := f.requirementSnapshot(); templateID != f.quick {
		t.Fatalf("failed switch must leave the template unchanged, got %s", templateID)
	}
	if !equalStringMaps(f.activeNodes(), afterQuickNodes) || !equalStrings(f.activeTaskNames(), afterQuickTasks) || !equalStrings(f.activeParticipants(), afterQuickParts) {
		t.Fatal("failed switch must not leave partial node, task or participant changes")
	}
	if len(beforeNodes) != 8 || len(beforeTasks) == 0 || len(beforeParts) != 7 {
		t.Fatalf("fixture sanity: %v %v %v", beforeNodes, beforeTasks, beforeParts)
	}
}

func TestTypeSwitchPermissionIntegration(t *testing.T) {
	f := newTypeSwitchFixture(t)
	cases := []struct {
		name    string
		userID  string
		admin   bool
		allowed bool
	}{
		{"requirement owner", f.userIDs["pm"], false, true},
		{"PD participant", f.userIDs["pd"], false, true},
		{"BE participant", f.userIDs["be"], false, false},
		{"UI watcher", f.userIDs["watch"], false, false},
		{"outsider", uuid.NewString(), false, false},
		{"system admin", uuid.NewString(), true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, tc.userID)
			if tc.admin {
				ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
			}
			l := &LifecycleAPILogic{ctx: ctx}
			err := f.txErr(func(tx *gorm.DB) error {
				row, err := loadTypeSwitchRequirement(tx, f.reqID, false)
				if err != nil {
					return err
				}
				return l.ensureRequirementTypeSwitchPermission(tx, row)
			})
			if tc.allowed && err != nil {
				t.Fatalf("expected allowed, got %v", err)
			}
			if !tc.allowed && !errors.Is(err, ErrPermRequirementTypeSwitch) {
				t.Fatalf("expected permission error, got %v", err)
			}
		})
	}
	f.tx(func(tx *gorm.DB) error {
		return tx.Exec(`UPDATE requirements SET pm_user_id = NULL WHERE id = ?`, f.reqID).Error
	})
	err := f.txErr(func(tx *gorm.DB) error {
		row, err := loadTypeSwitchRequirement(tx, f.reqID, false)
		if err != nil {
			return err
		}
		return (&LifecycleAPILogic{ctx: context.WithValue(context.Background(), ctxkey.UserIDKey, f.userIDs["pm"])}).ensureRequirementTypeSwitchPermission(tx, row)
	})
	if err != nil {
		t.Fatalf("PMO participant must be allowed without owning the requirement: %v", err)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalStringMaps(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
