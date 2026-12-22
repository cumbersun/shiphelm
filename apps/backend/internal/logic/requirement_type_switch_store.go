package logic

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/types"
)

type typeSwitchRequirement struct {
	ID                   string    `gorm:"column:id"`
	Status               string    `gorm:"column:status"`
	TemplateID           string    `gorm:"column:template_id"`
	TemplateName         string    `gorm:"column:template_name_snapshot"`
	TemplateVersion      int       `gorm:"column:template_version_snapshot"`
	RequirementType      string    `gorm:"column:requirement_type"`
	CurrentVisibleNodeID string    `gorm:"column:current_visible_node_id"`
	CurrentPhaseCode     string    `gorm:"column:current_phase_code"`
	PmUserID             string    `gorm:"column:pm_user_id"`
	Extra                string    `gorm:"column:extra"`
	UpdatedAt            time.Time `gorm:"column:updated_at"`
}

func (r *typeSwitchRequirement) sourceVersion() string {
	return r.UpdatedAt.UTC().Format(time.RFC3339Nano)
}

func loadTypeSwitchRequirement(db *gorm.DB, requirementID string, forUpdate bool) (*typeSwitchRequirement, error) {
	query := `SELECT id::text, status, COALESCE(template_id::text,'') AS template_id, COALESCE(template_name_snapshot,'') AS template_name_snapshot,
 COALESCE(template_version_snapshot,0) AS template_version_snapshot, COALESCE(requirement_type,'') AS requirement_type,
 COALESCE(current_visible_node_id::text,'') AS current_visible_node_id, COALESCE(current_phase_code,'') AS current_phase_code,
 COALESCE(pm_user_id::text,'') AS pm_user_id, COALESCE(extra::text,'{}') AS extra, updated_at
 FROM requirements WHERE id = ? AND deleted_at IS NULL`
	if forUpdate {
		query += " FOR UPDATE"
	}
	var rows []typeSwitchRequirement
	if err := db.Raw(query, requirementID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("requirement not found")
	}
	return &rows[0], nil
}

type typeSwitchTemplateRow struct {
	ID      string `gorm:"column:id"`
	Name    string `gorm:"column:name"`
	Status  string `gorm:"column:status"`
	Version int    `gorm:"column:version"`
}

type typeSwitchTemplateNodeRow struct {
	PhaseCode          string `gorm:"column:phase_code"`
	PhaseName          string `gorm:"column:phase_name"`
	PhaseOrder         int    `gorm:"column:phase_order"`
	NodeCode           string `gorm:"column:node_code"`
	Title              string `gorm:"column:title"`
	Description        string `gorm:"column:description"`
	NodeType           string `gorm:"column:node_type"`
	RoleID             string `gorm:"column:role_id"`
	RoleKey            string `gorm:"column:role_key"`
	RoleCategory       string `gorm:"column:role_category"`
	SortOrder          int    `gorm:"column:sort_order"`
	CanSkip            bool   `gorm:"column:can_skip"`
	SkipTaskGeneration bool   `gorm:"column:skip_task_generation"`
	RulesJSON          string `gorm:"column:default_task_rules"`
	PromptTemplate     string `gorm:"column:prompt_template"`
	InputContext       string `gorm:"column:input_context"`
	OutputSummary      string `gorm:"column:output_summary"`
	Extra              string `gorm:"column:extra"`
}

func loadTypeSwitchTemplate(db *gorm.DB, templateID string) (*typeSwitchTemplate, string, error) {
	var tpls []typeSwitchTemplateRow
	if err := db.Raw(`SELECT id::text, name, status, version FROM requirement_templates WHERE id = ? AND deleted_at IS NULL`, templateID).Scan(&tpls).Error; err != nil {
		return nil, "", err
	}
	if len(tpls) == 0 {
		return nil, "", fmt.Errorf("需求类型模板 %s 不存在", templateID)
	}
	var rows []typeSwitchTemplateNodeRow
	if err := db.Raw(`SELECT p.phase_code, p.phase_name, p.phase_order, n.node_code, n.title, COALESCE(n.description,'') AS description,
 COALESCE(NULLIF(n.node_type,''),'WORKFLOW_CARD') AS node_type, n.role_id::text AS role_id, COALESCE(r.role_key,'') AS role_key, COALESCE(r.category,'') AS role_category,
 n.sort_order, COALESCE(n.can_skip,true) AS can_skip, COALESCE(n.skip_task_generation,false) AS skip_task_generation,
 COALESCE(n.default_task_rules::text,'null') AS default_task_rules, COALESCE(n.prompt_template,'') AS prompt_template,
 COALESCE(n.input_context::text,'{}') AS input_context, COALESCE(n.output_summary::text,'{}') AS output_summary, COALESCE(n.extra::text,'{}') AS extra
 FROM requirement_template_phases p
 JOIN requirement_template_nodes n ON n.template_phase_id = p.id AND n.deleted_at IS NULL
 LEFT JOIN roles r ON r.id = n.role_id
 WHERE p.template_id = ? AND p.deleted_at IS NULL
 ORDER BY p.phase_order, n.sort_order`, templateID).Scan(&rows).Error; err != nil {
		return nil, "", err
	}
	tpl := &typeSwitchTemplate{ID: tpls[0].ID, Name: tpls[0].Name, Version: tpls[0].Version}
	roleCache := map[string][2]string{}
	for _, row := range rows {
		rules, err := parseTypeSwitchRules(db, row.RulesJSON, roleCache)
		if err != nil {
			return nil, "", err
		}
		tpl.Nodes = append(tpl.Nodes, typeSwitchTemplateNode{
			PhaseCode: row.PhaseCode, PhaseName: row.PhaseName, PhaseOrder: row.PhaseOrder, NodeCode: row.NodeCode, Title: row.Title,
			Description: row.Description, NodeType: row.NodeType, RoleID: row.RoleID, RoleKey: row.RoleKey, RoleCategory: row.RoleCategory,
			SortOrder: row.SortOrder, CanSkip: row.CanSkip, SkipTaskGeneration: row.SkipTaskGeneration, Rules: rules, RulesJSON: row.RulesJSON,
			PromptTemplate: row.PromptTemplate, InputContext: row.InputContext, OutputSummary: row.OutputSummary, Extra: row.Extra,
		})
	}
	return tpl, strings.ToUpper(tpls[0].Status), nil
}

func parseTypeSwitchRules(db *gorm.DB, raw string, roleCache map[string][2]string) ([]typeSwitchRule, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return nil, nil
	}
	var rules []typeSwitchRule
	if err := json.Unmarshal([]byte(raw), &rules); err != nil {
		return nil, fmt.Errorf("default task rules must be an array: %w", err)
	}
	for i := range rules {
		r := &rules[i]
		if r.TaskKind == "operation" && r.TaskSubType == "" {
			r.TaskSubType = "default"
		}
		role, ok := roleCache[r.RoleID]
		if !ok {
			var found []struct {
				RoleKey  string `gorm:"column:role_key"`
				Category string `gorm:"column:category"`
			}
			if err := db.Raw(`SELECT role_key, COALESCE(category,'') AS category FROM roles WHERE id::text = ?`, r.RoleID).Scan(&found).Error; err != nil {
				return nil, err
			}
			if len(found) > 0 {
				role = [2]string{found[0].RoleKey, found[0].Category}
			}
			roleCache[r.RoleID] = role
		}
		r.RoleKey, r.RoleCategory = role[0], role[1]
	}
	return rules, nil
}

// resolveTypeSwitchTemplatePair returns the published regular and quick
// templates. Configured IDs win; otherwise the default template is regular and
// the newest published template named 快速优化需求 or 快速优化 is quick.
func resolveTypeSwitchTemplatePair(db *gorm.DB, conf config.RequirementTypeSwitchConf) (*typeSwitchTemplate, *typeSwitchTemplate, error) {
	regularID := strings.TrimSpace(conf.RegularTemplateID)
	if regularID == "" {
		if err := db.Raw(`SELECT id::text FROM requirement_templates WHERE is_default = true AND status = 'PUBLISHED' AND deleted_at IS NULL LIMIT 1`).Scan(&regularID).Error; err != nil {
			return nil, nil, err
		}
	}
	if regularID == "" {
		return nil, nil, fmt.Errorf("未配置常规需求模板")
	}
	regular, status, err := loadTypeSwitchTemplate(db, regularID)
	if err != nil {
		return nil, nil, err
	}
	if status != "PUBLISHED" {
		return nil, nil, fmt.Errorf("常规需求模板未发布")
	}
	regular.Type = requirementTypeProduct
	if len(regular.Nodes) == 0 {
		return nil, nil, fmt.Errorf("模板 %s 没有流程节点", regular.Name)
	}
	candidates := []string{}
	if id := strings.TrimSpace(conf.QuickTemplateID); id != "" {
		candidates = append(candidates, id)
	} else if err := db.Raw(`SELECT id::text FROM requirement_templates WHERE status = 'PUBLISHED' AND deleted_at IS NULL AND id::text <> ? AND name IN ('快速优化需求','快速优化') ORDER BY updated_at DESC`, regularID).Scan(&candidates).Error; err != nil {
		return nil, nil, err
	}
	var lastErr error = fmt.Errorf("未找到可用的快速优化模板")
	for _, id := range candidates {
		quick, status, err := loadTypeSwitchTemplate(db, id)
		if err != nil {
			lastErr = err
			continue
		}
		if status != "PUBLISHED" {
			lastErr = fmt.Errorf("快速优化模板未发布")
			continue
		}
		quick.Type = requirementTypeQuick
		if len(quick.Nodes) == 0 {
			lastErr = fmt.Errorf("模板 %s 没有流程节点", quick.Name)
			continue
		}
		return regular, quick, nil
	}
	return nil, nil, lastErr
}

func requirementTypeForTemplate(templateID string, regular, quick *typeSwitchTemplate) string {
	switch strings.TrimSpace(templateID) {
	case regular.ID:
		return requirementTypeProduct
	case quick.ID:
		return requirementTypeQuick
	}
	return ""
}

func normalizeRequirementSwitchType(value string) string {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "PRODUCT", "REGULAR", "常规需求", "产品需求":
		return requirementTypeProduct
	case "QUICK_OPT", "QUICK", "快速优化":
		return requirementTypeQuick
	default:
		return strings.ToUpper(strings.TrimSpace(value))
	}
}

func loadTypeSwitchState(db *gorm.DB, row *typeSwitchRequirement, currentType, targetType string) (typeSwitchState, error) {
	state := typeSwitchState{CurrentType: currentType, TargetType: targetType, CurrentNodeID: row.CurrentVisibleNodeID}
	var nodes []struct {
		ID           string `gorm:"column:id"`
		PhaseCode    string `gorm:"column:phase_code"`
		NodeCode     string `gorm:"column:node_code"`
		Title        string `gorm:"column:title"`
		Status       string `gorm:"column:status"`
		RoleKey      string `gorm:"column:role_key"`
		RoleCategory string `gorm:"column:role_category"`
		RulesJSON    string `gorm:"column:default_task_rules"`
		History      bool   `gorm:"column:history"`
	}
	if err := db.Raw(`SELECT n.id::text, p.phase_code, n.node_code, n.title, n.status, COALESCE(r.role_key,'') AS role_key, COALESCE(r.category,'') AS role_category,
 COALESCE(n.default_task_rules::text,'null') AS default_task_rules, n.deleted_at IS NOT NULL AS history
 FROM requirement_nodes n
 JOIN requirement_phases p ON p.id = n.requirement_phase_id
 LEFT JOIN roles r ON r.id = n.role_id
 WHERE n.requirement_id = ? AND (n.deleted_at IS NULL OR n.extra->'typeSwitch' IS NOT NULL)
 ORDER BY p.phase_order, n.sort_order`, row.ID).Scan(&nodes).Error; err != nil {
		return state, err
	}
	roleCache := map[string][2]string{}
	for _, n := range nodes {
		rules, err := parseTypeSwitchRules(db, n.RulesJSON, roleCache)
		if err != nil {
			return state, err
		}
		state.Nodes = append(state.Nodes, typeSwitchNode{ID: n.ID, PhaseCode: n.PhaseCode, NodeCode: n.NodeCode, Title: n.Title, Status: n.Status, RoleKey: n.RoleKey, RoleCategory: n.RoleCategory, Rules: rules, History: n.History})
	}
	var tasks []struct {
		ID               string `gorm:"column:id"`
		NodeID           string `gorm:"column:requirement_node_id"`
		Title            string `gorm:"column:title"`
		Status           string `gorm:"column:status"`
		WorkItemType     string `gorm:"column:work_item_type"`
		ReviewType       string `gorm:"column:review_type"`
		RuleKey          string `gorm:"column:source_task_rule_key"`
		TaskKind         string `gorm:"column:task_kind"`
		TaskSubType      string `gorm:"column:task_sub_type"`
		RoleKey          string `gorm:"column:role_key"`
		RoleCategory     string `gorm:"column:role_category"`
		AssigneeUserID   string `gorm:"column:assignee_user_id"`
		SourceWorkItemID string `gorm:"column:source_work_item_id"`
		Archived         bool   `gorm:"column:archived"`
	}
	if err := db.Raw(`SELECT wi.id::text, wi.requirement_node_id::text, wi.title, wi.status, COALESCE(wi.work_item_type,'') AS work_item_type,
 COALESCE(wi.extra #>> '{review,reviewType}','') AS review_type,
 COALESCE(wi.source_task_rule_key,'') AS source_task_rule_key, COALESCE(wi.task_kind,'') AS task_kind, COALESCE(wi.task_sub_type,'') AS task_sub_type,
 COALESCE(role.role_key,'') AS role_key, COALESCE(role.category,'') AS role_category, COALESCE(wi.assignee_user_id::text,'') AS assignee_user_id,
 COALESCE(wi.source_work_item_id::text,'') AS source_work_item_id,
 wi.deleted_at IS NOT NULL AS archived
 FROM work_items wi
 JOIN requirement_nodes rn ON rn.id::text = wi.requirement_node_id
 LEFT JOIN roles role ON role.id::text = COALESCE((`+taskRoleIDSQL+`), rn.role_id::text)
 WHERE wi.requirement_id = ? AND (wi.deleted_at IS NULL OR wi.extra->'typeSwitch' IS NOT NULL)`, row.ID).Scan(&tasks).Error; err != nil {
		return state, err
	}
	for _, t := range tasks {
		state.Tasks = append(state.Tasks, typeSwitchTask{ID: t.ID, NodeID: t.NodeID, Title: t.Title, Status: t.Status, WorkItemType: t.WorkItemType, ReviewType: t.ReviewType, RuleKey: t.RuleKey,
			TaskKind: t.TaskKind, TaskSubType: t.TaskSubType, RoleKey: t.RoleKey, RoleCategory: t.RoleCategory, AssigneeUserID: t.AssigneeUserID, SourceWorkItemID: t.SourceWorkItemID, Archived: t.Archived})
	}
	var participants []struct {
		ID           string `gorm:"column:id"`
		UserID       string `gorm:"column:user_id"`
		RoleKey      string `gorm:"column:role_key"`
		RoleCategory string `gorm:"column:role_category"`
		MemberType   string `gorm:"column:member_type"`
		Removed      bool   `gorm:"column:removed"`
	}
	if err := db.Raw(`SELECT p.id::text, p.user_id::text, COALESCE(r.role_key,'') AS role_key, COALESCE(r.category,'') AS role_category,
 UPPER(COALESCE(p.member_type,'PARTICIPANT')) AS member_type, p.deleted_at IS NOT NULL AS removed
 FROM requirement_participants p LEFT JOIN roles r ON r.id = p.role_id
 WHERE p.requirement_id = ? AND p.deleted_at IS NULL
 ORDER BY p.sort_order, p.created_at`, row.ID).Scan(&participants).Error; err != nil {
		return state, err
	}
	for _, p := range participants {
		state.Participants = append(state.Participants, typeSwitchParticipant{ID: p.ID, UserID: p.UserID, RoleKey: p.RoleKey, RoleCategory: p.RoleCategory, MemberType: p.MemberType, RemovedBySwitch: p.Removed})
	}
	return state, nil
}

type typeSwitchBatch struct {
	ID       string
	FromType string
	ToType   string
	At       time.Time
}

type typeSwitchGenerateFunc func(nodeID, nodeCode, nodeTitle string, rule typeSwitchRule, userID string) error

type typeSwitchApplyResult struct {
	NodeIDByKey      map[string]string
	CurrentNodeID    string
	CurrentPhaseCode string
}

// applyTypeSwitchPlan persists a plan inside the caller's transaction. Node
// ids are preserved, removed nodes and tasks are soft-deleted with an
// extra.typeSwitch marker so a later switch can restore them. Participants are
// not modified.
func applyTypeSwitchPlan(db *gorm.DB, row *typeSwitchRequirement, plan typeSwitchPlan, target *typeSwitchTemplate, batch typeSwitchBatch, generate typeSwitchGenerateFunc) (*typeSwitchApplyResult, error) {
	now := batch.At.UTC()
	marker := func(kind string) string {
		raw, _ := json.Marshal(map[string]any{"typeSwitch": map[string]any{kind: batch.ID, "at": now.Format(time.RFC3339Nano), "fromType": batch.FromType, "toType": batch.ToType}})
		return string(raw)
	}
	result := &typeSwitchApplyResult{NodeIDByKey: map[string]string{}}

	phaseIDs, err := applyTypeSwitchPhases(db, row.ID, target, now)
	if err != nil {
		return nil, err
	}

	// Free the per-phase sort slots before writing target positions; soft-deleted
	// rows keep occupying unique (phase, sort_order) values.
	if err := db.Exec(`UPDATE requirement_nodes SET sort_order = sort_order + 1000000 WHERE requirement_id = ?`, row.ID).Error; err != nil {
		return nil, err
	}
	if err := db.Exec(`UPDATE requirement_nodes n SET sort_order = 10000 + r.rn FROM (
 SELECT id, ROW_NUMBER() OVER (PARTITION BY requirement_phase_id ORDER BY sort_order, id) AS rn FROM requirement_nodes WHERE requirement_id = ?) r
 WHERE n.id = r.id`, row.ID).Error; err != nil {
		return nil, err
	}
	for _, change := range plan.Nodes {
		switch change.Action {
		case typeSwitchActionArchive:
			if err := db.Exec(`UPDATE requirement_nodes SET deleted_at = ?, updated_at = ?, extra = COALESCE(extra,'{}'::jsonb) || ?::jsonb WHERE id = ? AND deleted_at IS NULL`,
				now, now, marker("archivedBatch"), change.NodeID).Error; err != nil {
				return nil, err
			}
			continue
		}
		t := change.Target
		phaseID := phaseIDs[strings.ToUpper(t.PhaseCode)]
		nodeID := change.NodeID
		if change.Action == typeSwitchActionCreate {
			nodeID = uuid.NewString()
		}
		// A phase can already hold this code on a differently titled or deleted
		// row. Move that code aside so the target node can take it without
		// adopting the other row.
		if err := db.Exec(`UPDATE requirement_nodes SET node_code = 'z' || left(replace(id::text, '-', ''), 15), updated_at = ? WHERE requirement_phase_id = ? AND node_code = ? AND id::text <> ?`,
			now, phaseID, t.NodeCode, nodeID).Error; err != nil {
			return nil, err
		}
		if change.Action == typeSwitchActionCreate {
			if err := db.Exec(`INSERT INTO requirement_nodes(id, requirement_id, requirement_phase_id, role_id, node_code, title, description, node_type, status, sort_order,
 can_skip, skip_task_generation, prompt_template, input_context, output_summary, extra, default_task_rules, created_at, updated_at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?::jsonb,?::jsonb,?::jsonb,?::jsonb,?,?)`,
				nodeID, row.ID, phaseID, t.RoleID, t.NodeCode, t.Title, t.Description, t.NodeType, change.ToStatus, t.SortOrder,
				t.CanSkip, t.SkipTaskGeneration, t.PromptTemplate, jsonOrEmptyObject(t.InputContext), jsonOrEmptyObject(t.OutputSummary), jsonOrEmptyObject(t.Extra), jsonOrNull(t.RulesJSON), now, now).Error; err != nil {
				return nil, err
			}
			result.NodeIDByKey[change.Key] = nodeID
			continue
		}
		if err := db.Exec(`UPDATE requirement_nodes SET requirement_phase_id = ?, role_id = ?, node_code = ?, title = ?, node_type = ?, sort_order = ?, can_skip = ?,
 skip_task_generation = ?, default_task_rules = ?::jsonb, status = ?, deleted_at = NULL, extra = COALESCE(extra,'{}'::jsonb) - 'typeSwitch', updated_at = ?
 WHERE id = ?`,
			phaseID, t.RoleID, t.NodeCode, t.Title, t.NodeType, t.SortOrder, t.CanSkip, t.SkipTaskGeneration, jsonOrNull(t.RulesJSON), change.ToStatus,
			now, nodeID).Error; err != nil {
			return nil, err
		}
		result.NodeIDByKey[change.Key] = nodeID
	}

	if len(plan.ArchiveTaskIDs) > 0 {
		if err := db.Exec(`UPDATE work_items SET deleted_at = ?, updated_at = ?, extra = COALESCE(extra,'{}'::jsonb) || ?::jsonb WHERE id::text IN ? AND deleted_at IS NULL`,
			now, now, marker("archivedBatch"), plan.ArchiveTaskIDs).Error; err != nil {
			return nil, err
		}
	}
	if len(plan.RestoreTaskIDs) > 0 {
		if err := db.Exec(`UPDATE work_items SET deleted_at = NULL, updated_at = ?, extra = COALESCE(extra,'{}'::jsonb) - 'typeSwitch' WHERE id::text IN ?`, now, plan.RestoreTaskIDs).Error; err != nil {
			return nil, err
		}
	}
	taskIDs := make([]string, 0, len(plan.RuleKeyChanges))
	for id := range plan.RuleKeyChanges {
		taskIDs = append(taskIDs, id)
	}
	sort.Strings(taskIDs)
	for _, id := range taskIDs {
		if err := db.Exec(`UPDATE work_items SET source_task_rule_key = NULLIF(?, ''), updated_at = ? WHERE id::text = ?`, plan.RuleKeyChanges[id], now, id).Error; err != nil {
			return nil, err
		}
	}

	extra := lifecycleRequirementExtra{}
	root, err := parseExtraBucket(row.Extra, &extra)
	if err != nil {
		return nil, err
	}
	extra.Cards = rebuildTypeSwitchCards(extra.Cards, plan, result.NodeIDByKey)

	for _, g := range plan.Generate {
		nodeID := result.NodeIDByKey[g.NodeKey]
		if nodeID == "" || generate == nil {
			continue
		}
		var nodeCode, nodeTitle string
		for _, change := range plan.Nodes {
			if change.Key == g.NodeKey && change.Target != nil {
				nodeCode, nodeTitle = change.Target.NodeCode, change.Target.Title
			}
		}
		users := typeSwitchMemberUsers(extra.Members, g.Rule.RoleKey)
		if isReviewTaskSubType(g.Rule.TaskSubType) && len(users) > 1 {
			users = users[:1]
		}
		for _, userID := range users {
			if err := generate(nodeID, nodeCode, nodeTitle, g.Rule, userID); err != nil {
				return nil, err
			}
		}
	}
	if plan.CreateInfoReview {
		assignee := strings.TrimSpace(extra.CreatorID)
		if assignee == "" {
			assignee = strings.TrimSpace(row.PmUserID)
		}
		if err := createTypeSwitchInfoReview(db, row.ID, result.NodeIDByKey[typeSwitchNodeKey("START", review.InfoNodeCode)], assignee, now); err != nil {
			return nil, err
		}
	}

	result.CurrentNodeID = result.NodeIDByKey[plan.TargetCurrentNodeKey]
	matchedPhase := ""
	for _, change := range plan.Nodes {
		if change.Key == plan.TargetCurrentNodeKey && change.Target != nil {
			matchedPhase = strings.ToUpper(change.Target.PhaseCode)
		}
	}
	result.CurrentPhaseCode = typeSwitchCurrentPhaseCode(matchedPhase, row.CurrentPhaseCode)
	extraText, err := writeExtraBucket(root, extra)
	if err != nil {
		return nil, err
	}
	if err := db.Exec(`UPDATE requirements SET template_id = ?, template_name_snapshot = ?, template_version_snapshot = ?, requirement_type = ?, extra = ?::jsonb,
 current_visible_node_id = NULLIF(?, ''), current_phase_code = ?, updated_at = ? WHERE id = ?`,
		target.ID, target.Name, target.Version, target.Type, extraText, result.CurrentNodeID, result.CurrentPhaseCode, now, row.ID).Error; err != nil {
		return nil, err
	}
	return result, nil
}

// typeSwitchCurrentPhaseCode keeps a legal phase code. The column is NOT NULL
// and only accepts the existing phase check list, so an unmatched current node
// clears the node pointer but retains the previous phase code.
func typeSwitchCurrentPhaseCode(matched, previous string) string {
	if phase := strings.ToUpper(strings.TrimSpace(matched)); phase != "" {
		return phase
	}
	return strings.ToUpper(strings.TrimSpace(previous))
}

func createTypeSwitchInfoReview(db *gorm.DB, requirementID, nodeID, assigneeID string, now time.Time) error {
	if strings.TrimSpace(nodeID) == "" {
		return fmt.Errorf("product flow is missing node %s for info review", review.InfoNodeCode)
	}
	extra, err := json.Marshal(review.ReviewExtra{Review: review.WorkItemReviewMeta{
		ReviewType: review.TypeRequirementInfo, SystemManaged: true, DisplayInFlow: true,
		FlowPosition: "AFTER_PARENT_NODE", BlocksNextNode: true,
	}})
	if err != nil {
		return err
	}
	return db.Exec(`INSERT INTO work_items (
		id, requirement_id, requirement_node_id, work_item_type, title,
		assignee_user_id, status, extra, created_at, updated_at, created_by, updated_by
	)
	SELECT ?, ?, ?, 'review', ?, NULLIF(?, ''), 'pending', ?::jsonb, ?, ?, NULLIF(?, ''), NULLIF(?, '')
	WHERE NOT EXISTS (
		SELECT 1 FROM work_items
		WHERE requirement_id = ? AND work_item_type = 'review' AND deleted_at IS NULL
		  AND extra #>> '{review,reviewType}' = ?
	)`, uuid.NewString(), requirementID, nodeID, review.InfoTitle, assigneeID, string(extra), now, now, assigneeID, assigneeID, requirementID, review.TypeRequirementInfo).Error
}

func applyTypeSwitchPhases(db *gorm.DB, requirementID string, target *typeSwitchTemplate, now time.Time) (map[string]string, error) {
	type phaseDef struct {
		Code, Name string
		Order      int
	}
	defs := []phaseDef{}
	seen := map[string]bool{}
	for _, n := range target.Nodes {
		code := strings.ToUpper(n.PhaseCode)
		if seen[code] {
			continue
		}
		seen[code] = true
		defs = append(defs, phaseDef{Code: code, Name: n.PhaseName, Order: n.PhaseOrder})
	}
	var existing []struct {
		ID      string `gorm:"column:id"`
		Code    string `gorm:"column:phase_code"`
		Deleted bool   `gorm:"column:deleted"`
	}
	if err := db.Raw(`SELECT id::text, phase_code, deleted_at IS NOT NULL AS deleted FROM requirement_phases WHERE requirement_id = ?`, requirementID).Scan(&existing).Error; err != nil {
		return nil, err
	}
	// Free unique (requirement, phase_order) slots, then assign target orders.
	// phase_order is smallint, so parked rows stay well below 32767.
	if err := db.Exec(`UPDATE requirement_phases SET phase_order = phase_order + 16000 WHERE requirement_id = ?`, requirementID).Error; err != nil {
		return nil, err
	}
	if err := db.Exec(`UPDATE requirement_phases p SET phase_order = 1000 + r.rn FROM (
 SELECT id, ROW_NUMBER() OVER (ORDER BY phase_order, id) AS rn FROM requirement_phases WHERE requirement_id = ?) r WHERE p.id = r.id`, requirementID).Error; err != nil {
		return nil, err
	}
	byCode := map[string]string{}
	deleted := map[string]bool{}
	for _, p := range existing {
		byCode[strings.ToUpper(p.Code)] = p.ID
		deleted[strings.ToUpper(p.Code)] = p.Deleted
	}
	ids := map[string]string{}
	for _, d := range defs {
		if id, ok := byCode[d.Code]; ok {
			statusSQL := "status"
			if deleted[d.Code] {
				statusSQL = "'PENDING'"
			}
			if err := db.Exec(`UPDATE requirement_phases SET deleted_at = NULL, phase_name = ?, phase_order = ?, status = `+statusSQL+`, updated_at = ? WHERE id = ?`, d.Name, d.Order, now, id).Error; err != nil {
				return nil, err
			}
			ids[d.Code] = id
			continue
		}
		id := uuid.NewString()
		if err := db.Exec(`INSERT INTO requirement_phases(id, requirement_id, phase_code, phase_name, phase_order, status, progress_percent, extra, created_at, updated_at)
 VALUES(?,?,?,?,?,'PENDING',0,'{}'::jsonb,?,?)`, id, requirementID, d.Code, d.Name, d.Order, now, now).Error; err != nil {
			return nil, err
		}
		ids[d.Code] = id
	}
	for code, id := range byCode {
		if seen[code] || deleted[code] {
			continue
		}
		if err := db.Exec(`UPDATE requirement_phases SET deleted_at = ?, updated_at = ? WHERE id = ?`, now, now, id).Error; err != nil {
			return nil, err
		}
	}
	return ids, nil
}

func typeSwitchMemberUsers(groups []types.CreateLifecycleProjectMemberRoleGroup, roleKey string) []string {
	seen := map[string]bool{}
	users := []string{}
	for _, g := range groups {
		if strings.EqualFold(g.MemberType, "WATCHER") || !strings.EqualFold(strings.TrimSpace(g.RoleKey), strings.TrimSpace(roleKey)) {
			continue
		}
		for _, u := range g.Users {
			u = strings.TrimSpace(u)
			if u != "" && !seen[u] {
				seen[u] = true
				users = append(users, u)
			}
		}
	}
	return users
}

func rebuildTypeSwitchCards(cards map[string]types.LifecycleCardState, plan typeSwitchPlan, nodeIDs map[string]string) map[string]types.LifecycleCardState {
	out := map[string]types.LifecycleCardState{}
	targetCodes := map[string]bool{}
	for _, change := range plan.Nodes {
		if change.Target != nil {
			targetCodes[change.Target.NodeCode] = true
		}
	}
	for code, card := range cards {
		if targetCodes[code] {
			out[code] = card
		}
	}
	for _, change := range plan.Nodes {
		if change.Target == nil {
			continue
		}
		t := change.Target
		card := out[t.NodeCode]
		status := types.LifecycleCardStatus(change.ToStatus)
		card.Status = status
		card.StatusText = lifecycleCardStatusText(status)
		card.Title = t.Title
		card.PhaseCode = strings.ToUpper(t.PhaseCode)
		card.PhaseName = t.PhaseName
		card.SortOrder = t.SortOrder
		card.CanSkip = t.CanSkip
		card.SkipTaskGeneration = t.SkipTaskGeneration
		if id := nodeIDs[change.Key]; id != "" {
			card.RequirementNodeID = id
		}
		if status == types.LifecycleCardStatusDone {
			card.RunCompleted = true
		}
		out[t.NodeCode] = card
	}
	return out
}

func jsonOrEmptyObject(raw string) string {
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "null" {
		return "{}"
	}
	return raw
}

func jsonOrNull(raw string) any {
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "null" {
		return nil
	}
	return raw
}
