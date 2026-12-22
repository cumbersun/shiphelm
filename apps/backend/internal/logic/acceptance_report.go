package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/acceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type AcceptanceReportLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

type AcceptanceReportError struct {
	Status  int
	Message string
}

func (e *AcceptanceReportError) Error() string { return e.Message }

var ErrAcceptanceReportRequiredForCompletion = errors.New("当前验收节点缺失验收报告")

type acceptanceWorkItemRow struct {
	ID             string  `gorm:"column:id"`
	RequirementID  string  `gorm:"column:requirement_id"`
	Title          string  `gorm:"column:title"`
	NodeTitle      string  `gorm:"column:node_title"`
	Status         string  `gorm:"column:status"`
	AssigneeUserID *string `gorm:"column:assignee_user_id"`
	IsPDAssignee   bool    `gorm:"column:is_pd_assignee"`
	TemplateName   string  `gorm:"column:template_name"`
}

type acceptanceReportRow struct {
	ID                       string     `gorm:"column:id"`
	WorkItemID               string     `gorm:"column:work_item_id"`
	RequirementID            string     `gorm:"column:requirement_id"`
	Environment              string     `gorm:"column:environment"`
	Content                  []byte     `gorm:"column:content"`
	ChecklistTemplateVersion int        `gorm:"column:checklist_template_version"`
	SourceWorkItemID         *string    `gorm:"column:source_work_item_id"`
	SourceReportVersion      *int       `gorm:"column:source_report_version"`
	Version                  int        `gorm:"column:version"`
	SubmissionCount          int        `gorm:"column:submission_count"`
	LastSubmittedAt          *time.Time `gorm:"column:last_submitted_at"`
	LastSubmittedContent     []byte     `gorm:"column:last_submitted_content"`
	UpdatedAt                time.Time  `gorm:"column:updated_at"`
}

type acceptanceReportDocumentRow struct {
	ID              string     `gorm:"column:id"`
	WorkItemID      string     `gorm:"column:work_item_id"`
	RequirementID   string     `gorm:"column:requirement_id"`
	Title           string     `gorm:"column:title"`
	Environment     string     `gorm:"column:environment"`
	LastSubmittedAt *time.Time `gorm:"column:last_submitted_at"`
	UpdatedAt       time.Time  `gorm:"column:updated_at"`
}

func NewAcceptanceReportLogic(ctx context.Context, svcCtx *svc.ServiceContext) *AcceptanceReportLogic {
	return &AcceptanceReportLogic{ctx: ctx, svcCtx: svcCtx}
}

func (l *AcceptanceReportLogic) Get(workItemID string) (*acceptance.ReportView, error) {
	item, stage, err := l.loadWorkItem(workItemID)
	if err != nil {
		return nil, err
	}
	if err = NewLifecycleAPILogic(l.ctx, l.svcCtx).EnsureRequirementReadable(item.RequirementID); err != nil {
		return nil, &AcceptanceReportError{Status: 403, Message: "无权查看该验收报告"}
	}
	actorID, _ := GetUserIDFromCtx(l.ctx)
	canEdit := canEditAcceptanceReport(item, actorID)
	if stage != acceptance.StageTest {
		view, err := l.getEnvironmentReport(item, stage, canEdit)
		if err != nil {
			return nil, err
		}
		view.CanCompleteWithoutReport, err = l.canCompleteAfterSkippedTest(item, false)
		return view, err
	}
	row, found, err := l.loadReport(l.svcCtx.DefaultDB, item.ID)
	if err != nil {
		return nil, err
	}
	if found && shouldShowPersistedAcceptanceReport(row, canEdit) {
		row.Content = acceptanceReportContentForDisplay(row, canEdit)
		view := acceptanceReportView(row, canEdit)
		if view.BugIDs, err = l.reportBugIDs(l.svcCtx.DefaultDB, row.ID); err != nil {
			return nil, err
		}
		return view, nil
	}

	content, templateVersion, sourceID, sourceVersion, err := l.initialContent(l.svcCtx.DefaultDB, item, stage)
	if err != nil {
		return nil, err
	}
	// 未保存的报告只作为页面回填数据返回，不能因查看而落库；这样预发/生产
	// 在用户首次保存前，每次进入都能从上一阶段最新的已提交快照重新回填。
	return acceptanceReportView(newTransientAcceptanceReport(item, stage, content, templateVersion, sourceID, sourceVersion), canEdit), nil
}

func (l *AcceptanceReportLogic) Save(workItemID string, request acceptance.SaveReportRequest) (*acceptance.ReportView, error) {
	if request.ExpectedVersion < 0 || !isJSONObject(request.Content) {
		return nil, &AcceptanceReportError{Status: 400, Message: "报告内容或版本号无效"}
	}
	item, stage, err := l.loadWorkItem(workItemID)
	if err != nil {
		return nil, err
	}
	if err = NewLifecycleAPILogic(l.ctx, l.svcCtx).EnsureRequirementReadable(item.RequirementID); err != nil {
		return nil, &AcceptanceReportError{Status: 403, Message: "无权编辑该验收报告"}
	}
	actorID, _ := GetUserIDFromCtx(l.ctx)
	if !canEditAcceptanceReport(item, actorID) {
		return nil, &AcceptanceReportError{Status: 403, Message: "仅任务负责人可以编辑验收报告"}
	}
	if stage != acceptance.StageTest {
		return l.saveEnvironmentReport(item, stage, request, actorID)
	}
	var updated *acceptanceReportRow
	err = l.svcCtx.DefaultDB.WithContext(l.ctx).Transaction(func(tx *gorm.DB) error {
		// Keep task/report edits atomic and recheck permissions under the task row lock.
		var lockedID string
		locked := tx.Raw(`SELECT id::text FROM work_items WHERE id=? AND deleted_at IS NULL FOR UPDATE`, workItemID).Scan(&lockedID)
		if locked.Error != nil {
			return locked.Error
		}
		if locked.RowsAffected == 0 {
			return &AcceptanceReportError{Status: 404, Message: "验收任务不存在"}
		}
		current, currentStage, err := l.loadWorkItemFromDB(tx, workItemID)
		if err != nil {
			return err
		}
		if current.RequirementID != item.RequirementID || currentStage != stage {
			return &AcceptanceReportError{Status: 409, Message: "验收任务归属已变化，请刷新后重试"}
		}
		if !canEditAcceptanceReport(current, actorID) {
			return &AcceptanceReportError{Status: 403, Message: "任务已完成或负责人已变化，请刷新后重试"}
		}
		item = current
		setSubmission := 0
		if request.Submit {
			setSubmission = 1
		}
		_, exists, loadErr := l.loadReport(tx, workItemID)
		if loadErr != nil {
			return loadErr
		}
		if !exists {
			if request.ExpectedVersion != 0 {
				return &AcceptanceReportError{Status: 409, Message: "报告尚未保存，请刷新后重试"}
			}
			_, templateVersion, sourceID, sourceVersion, initErr := l.initialContent(tx, item, stage)
			if initErr != nil {
				return initErr
			}
			result := tx.Exec(`INSERT INTO public.work_item_acceptance_reports
                (id, work_item_id, requirement_id, environment, content, checklist_template_version,
                 source_work_item_id, source_report_version, initialized_at, version, submission_count,
				 last_submitted_at, last_submitted_content, last_submitted_by, created_by, updated_by)
				VALUES (?, ?, ?, ?, ?::jsonb, ?, ?, ?, now(), 1, ?,
					CASE WHEN ? = 1 THEN now() ELSE NULL END,
					CASE WHEN ? = 1 THEN ?::jsonb ELSE NULL END,
					CASE WHEN ? = 1 THEN NULLIF(?, '')::uuid ELSE NULL END,
                    NULLIF(?, '')::uuid, NULLIF(?, '')::uuid)
				ON CONFLICT (work_item_id) DO NOTHING`,
				uuid.NewString(), item.ID, item.RequirementID, stage, string(request.Content), templateVersion,
				sourceID, sourceVersion, setSubmission, setSubmission, setSubmission, string(request.Content), setSubmission, actorID, actorID, actorID)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return &AcceptanceReportError{Status: 409, Message: "报告已被其他人更新，请刷新后重试"}
			}
		} else {
			result := tx.Exec(`UPDATE public.work_item_acceptance_reports
            SET content = ?::jsonb,
                version = version + 1,
				submission_count = submission_count + ?,
				last_submitted_at = CASE WHEN ? = 1 THEN now() ELSE last_submitted_at END,
				last_submitted_content = CASE WHEN ? = 1 THEN ?::jsonb ELSE last_submitted_content END,
				last_submitted_by = CASE WHEN ? = 1 THEN NULLIF(?, '')::uuid ELSE last_submitted_by END,
                updated_at = now(), updated_by = NULLIF(?, '')::uuid
			WHERE work_item_id = ? AND version = ?`,
				string(request.Content), setSubmission, setSubmission, setSubmission, string(request.Content), setSubmission, actorID, actorID, workItemID, request.ExpectedVersion)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return &AcceptanceReportError{Status: 409, Message: "报告已被其他人更新，请刷新后重试"}
			}
		}
		var reportID string
		if err := tx.Raw(`SELECT id FROM public.work_item_acceptance_reports WHERE work_item_id = ?`, workItemID).Scan(&reportID).Error; err != nil {
			return err
		}
		if err := tx.Exec(`DELETE FROM public.work_item_acceptance_report_bugs WHERE report_id = ?`, reportID).Error; err != nil {
			return err
		}
		for index, bugID := range uniqueNonBlank(request.BugIDs) {
			if _, parseErr := uuid.Parse(bugID); parseErr != nil {
				return &AcceptanceReportError{Status: 400, Message: "关联 Bug 编号无效"}
			}
			if err := tx.Exec(`INSERT INTO public.work_item_acceptance_report_bugs (report_id, bug_id, sort_order, created_by) VALUES (?, ?, ?, NULLIF(?, '')::uuid)`, reportID, bugID, index+1, actorID).Error; err != nil {
				return err
			}
		}
		row, found, loadErr := l.loadReport(tx, workItemID)
		if loadErr != nil || !found {
			if loadErr != nil {
				return loadErr
			}
			return errors.New("验收报告保存后读取失败")
		}
		updated = row
		return nil
	})
	if err != nil {
		return nil, err
	}
	if request.Submit {
		completed := "completed"
		if _, err = NewWorkItemService(l.ctx, l.svcCtx).Patch(workItemID, &types.PatchWorkItemRequest{Status: &completed}); err != nil {
			return nil, err
		}
	}
	view := acceptanceReportView(updated, true)
	view.BugIDs, err = l.reportBugIDs(l.svcCtx.DefaultDB, updated.ID)
	if err != nil {
		return nil, err
	}
	return view, nil
}

// ListSubmittedForRequirement exposes submitted reports to the requirement
// document panel without turning them into file artifacts.
func (l *AcceptanceReportLogic) ListSubmittedForRequirement(requirementID string) (*acceptance.ReportDocumentListView, error) {
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil, &AcceptanceReportError{Status: 400, Message: "缺少需求 ID"}
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, errors.New("验收报告服务不可用")
	}
	if err := NewLifecycleAPILogic(l.ctx, l.svcCtx).EnsureRequirementReadable(requirementID); err != nil {
		return nil, &AcceptanceReportError{Status: 403, Message: "无权查看该验收报告"}
	}
	var rows []acceptanceReportDocumentRow
	result := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`SELECT e.id, e.work_item_id, e.requirement_id,
		'产品验收报告' AS title, e.environment, e.last_submitted_at, e.updated_at
		FROM public.work_item_environment_acceptances e
		JOIN public.work_items wi ON wi.id = e.work_item_id
		WHERE e.requirement_id = ? AND e.environment = 'production'
		AND e.submission_count > 0 AND e.last_submitted_at IS NOT NULL
		AND LOWER(BTRIM(wi.status)) = 'completed' AND wi.deleted_at IS NULL
		ORDER BY e.last_submitted_at DESC LIMIT 1`, requirementID).Scan(&rows)
	if result.Error != nil {
		return nil, result.Error
	}
	return acceptanceReportDocumentListView(rows), nil
}

func (l *AcceptanceReportLogic) loadWorkItem(workItemID string) (*acceptanceWorkItemRow, acceptance.Stage, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, "", errors.New("验收报告服务不可用")
	}
	return l.loadWorkItemFromDB(l.svcCtx.DefaultDB, workItemID)
}

func (l *AcceptanceReportLogic) loadWorkItemFromDB(db *gorm.DB, workItemID string) (*acceptanceWorkItemRow, acceptance.Stage, error) {
	var item acceptanceWorkItemRow
	result := db.WithContext(l.ctx).Raw(`SELECT wi.id, wi.requirement_id, wi.title, wi.status, wi.assignee_user_id,
        COALESCE(rn.title, '') AS node_title,
        COALESCE(r.template_name_snapshot, '') AS template_name,
        EXISTS (
            SELECT 1
            FROM public.requirement_participants rp
            JOIN public.roles role ON role.id = rp.role_id AND role.deleted_at IS NULL
            WHERE rp.requirement_id::text = wi.requirement_id::text
              AND rp.user_id::text = wi.assignee_user_id::text
              AND rp.deleted_at IS NULL
              AND upper(trim(role.role_key)) = 'PD'
              AND upper(coalesce(rp.member_type, 'PARTICIPANT')) IN ('OWNER', 'PARTICIPANT')
        ) AS is_pd_assignee
        FROM public.work_items wi
        LEFT JOIN public.requirements r ON r.id::text = wi.requirement_id::text AND r.deleted_at IS NULL
        LEFT JOIN public.requirement_nodes rn ON rn.id::text = wi.requirement_node_id::text AND rn.deleted_at IS NULL
        WHERE wi.id = ? AND wi.deleted_at IS NULL`, workItemID).Scan(&item)
	if result.Error != nil {
		return nil, "", result.Error
	}
	if result.RowsAffected == 0 {
		return nil, "", &AcceptanceReportError{Status: 404, Message: "验收任务不存在"}
	}
	stage, ok := acceptanceStageForWorkItem(&item)
	if !ok {
		return nil, "", &AcceptanceReportError{Status: 404, Message: "当前任务不是 PD 验收任务"}
	}
	return &item, stage, nil
}

func acceptanceStageForWorkItem(item *acceptanceWorkItemRow) (acceptance.Stage, bool) {
	if item == nil {
		return "", false
	}
	if stage, ok := acceptance.StageForTitle(item.Title); ok {
		return stage, true
	}
	if !item.IsPDAssignee {
		return "", false
	}
	return acceptance.StageForNodeTitle(item.NodeTitle)
}

func (l *AcceptanceReportLogic) loadReport(db *gorm.DB, workItemID string) (*acceptanceReportRow, bool, error) {
	var row acceptanceReportRow
	result := db.Raw(`SELECT id, work_item_id, requirement_id, environment, content, checklist_template_version,
		 source_work_item_id, source_report_version, version, submission_count, last_submitted_at, last_submitted_content, updated_at
        FROM public.work_item_acceptance_reports
		WHERE work_item_id = ?
		ORDER BY updated_at DESC LIMIT 1`, workItemID).Scan(&row)
	if result.Error != nil {
		return nil, false, result.Error
	}
	return &row, result.RowsAffected > 0, nil
}

func (l *AcceptanceReportLogic) reportBugIDs(db *gorm.DB, reportID string) ([]string, error) {
	if strings.TrimSpace(reportID) == "" {
		return []string{}, nil
	}
	var bugIDs []string
	result := db.Raw(`SELECT bug_id::text FROM public.work_item_acceptance_report_bugs WHERE report_id = ? ORDER BY sort_order ASC, bug_id ASC`, reportID).Scan(&bugIDs)
	if result.Error != nil {
		return nil, result.Error
	}
	if bugIDs == nil {
		return []string{}, nil
	}
	return bugIDs, nil
}

func (l *AcceptanceReportLogic) initialContent(db *gorm.DB, item *acceptanceWorkItemRow, stage acceptance.Stage) ([]byte, int, *string, *int, error) {
	var template struct {
		Version int    `gorm:"column:version"`
		Content []byte `gorm:"column:content"`
	}
	result := db.Raw(`SELECT version, content FROM public.acceptance_checklist_templates WHERE status = 'PUBLISHED' ORDER BY version DESC LIMIT 1`).Scan(&template)
	if result.Error != nil {
		return nil, 0, nil, nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, 0, nil, nil, &AcceptanceReportError{Status: 409, Message: "尚未发布验收 Checklist 模板"}
	}

	return newDefaultContent(template.Content, stage), template.Version, nil, nil, nil
}

func acceptanceReportView(row *acceptanceReportRow, editable ...bool) *acceptance.ReportView {
	if row == nil {
		return nil
	}
	var lastSubmittedAt *string
	if row.LastSubmittedAt != nil {
		value := row.LastSubmittedAt.UTC().Format(time.RFC3339)
		lastSubmittedAt = &value
	}
	canEdit := len(editable) > 0 && editable[0]
	hasDraftChanges := row.SubmissionCount > 0 && row.LastSubmittedAt != nil && row.UpdatedAt.After(*row.LastSubmittedAt)
	return &acceptance.ReportView{ID: row.ID, WorkItemID: row.WorkItemID, RequirementID: row.RequirementID,
		Environment: acceptance.Stage(row.Environment), Content: append([]byte(nil), row.Content...),
		ChecklistTemplateVersion: row.ChecklistTemplateVersion, SourceWorkItemID: row.SourceWorkItemID,
		SourceReportVersion: row.SourceReportVersion, Version: row.Version, SubmissionCount: row.SubmissionCount,
		LastSubmittedAt: lastSubmittedAt, HasDraftChanges: hasDraftChanges, CanEdit: canEdit}
}

func shouldShowPersistedAcceptanceReport(row *acceptanceReportRow, canReadDraft bool) bool {
	return row != nil && (canReadDraft || (isSubmittedAcceptanceReport(row) && len(row.LastSubmittedContent) > 0))
}

func acceptanceReportContentForDisplay(row *acceptanceReportRow, canReadDraft bool) []byte {
	if row != nil && !canReadDraft && isSubmittedAcceptanceReport(row) && len(row.LastSubmittedContent) > 0 {
		return append([]byte(nil), row.LastSubmittedContent...)
	}
	if row == nil {
		return nil
	}
	return append([]byte(nil), row.Content...)
}

func canEditAcceptanceReport(item *acceptanceWorkItemRow, actorID string) bool {
	return item != nil && !isCompletedAcceptanceWorkItem(item.Status) && item.AssigneeUserID != nil && strings.TrimSpace(actorID) != "" && actorID == *item.AssigneeUserID
}

func isCompletedAcceptanceWorkItem(status string) bool {
	return strings.EqualFold(strings.TrimSpace(status), "completed")
}

func isSubmittedAcceptanceReport(row *acceptanceReportRow) bool {
	return row != nil && row.SubmissionCount > 0 && row.LastSubmittedAt != nil
}

// validateAcceptanceWorkItemCompletion keeps the completion gate aligned with
// the same title/PD-on-acceptance-node recognition used by report access.
func validateAcceptanceWorkItemCompletion(item *acceptanceWorkItemRow, report *acceptanceReportRow) error {
	if item != nil && isQuickOptimizationTemplate(item.TemplateName) {
		return nil
	}
	if _, isAcceptanceTask := acceptanceStageForWorkItem(item); !isAcceptanceTask {
		return nil
	}
	if !isSubmittedAcceptanceReport(report) {
		return ErrAcceptanceReportRequiredForCompletion
	}
	return nil
}

func isQuickOptimizationDirectCompletion(item *acceptanceWorkItemRow) bool {
	if item == nil {
		return false
	}
	return isQuickOptimizationTemplate(item.TemplateName) && (strings.TrimSpace(item.NodeTitle) == "测试验证" ||
		strings.TrimSpace(item.Title) == "PD验收" || strings.TrimSpace(item.Title) == "PD预发验收" || strings.TrimSpace(item.Title) == "PD线上验收" ||
		(strings.TrimSpace(item.NodeTitle) == "生产发布" && strings.TrimSpace(item.Title) == "线上验收"))
}

func isQuickOptimizationTemplate(name string) bool {
	switch strings.TrimSpace(name) {
	case "快速优化", "快速优化需求", "快速需求":
		return true
	default:
		return false
	}
}

// ensureAcceptanceWorkItemCanComplete is called by the canonical work item
// status mutation, so direct API calls cannot bypass the report requirement.
func ensureAcceptanceWorkItemCanComplete(ctx context.Context, svcCtx *svc.ServiceContext, workItemID string) error {
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		return nil
	}
	reportLogic := NewAcceptanceReportLogic(ctx, svcCtx)
	item, stage, err := reportLogic.loadWorkItem(workItemID)
	if err != nil {
		var reportErr *AcceptanceReportError
		if errors.As(err, &reportErr) && reportErr.Status == 404 && reportErr.Message == "当前任务不是 PD 验收任务" {
			return nil
		}
		return err
	}
	if item != nil && isQuickOptimizationTemplate(item.TemplateName) {
		return nil
	}
	if stage == acceptance.StageProduction {
		allowed, err := reportLogic.canCompleteAfterSkippedTest(item, true)
		if err != nil || allowed {
			return err
		}
	}
	if stage != acceptance.StageTest {
		report, found, err := reportLogic.loadEnvironmentReport(svcCtx.DefaultDB, workItemID)
		if err != nil {
			return err
		}
		if !found || report.SubmissionCount == 0 || report.LastSubmittedAt == nil {
			return ErrAcceptanceReportRequiredForCompletion
		}
		return nil
	}
	report, found, err := reportLogic.loadReport(svcCtx.DefaultDB, workItemID)
	if err != nil {
		return err
	}
	if !found {
		report = nil
	}
	return validateAcceptanceWorkItemCompletion(item, report)
}

// Completion and restoring the development flow serialize on the same requirement row.
func (l *AcceptanceReportLogic) canCompleteAfterSkippedTest(item *acceptanceWorkItemRow, lock bool) (bool, error) {
	if strings.TrimSpace(item.Title) != "PD生产验收" || strings.TrimSpace(item.NodeTitle) != "生产发布" || !item.IsPDAssignee {
		return false, nil
	}
	query := `SELECT template_id, extra #> '{lifecycle,developmentFlow}' AS snapshot FROM requirements
		WHERE id=? AND deleted_at IS NULL AND extra #> '{lifecycle,developmentFlow}' IS NOT NULL`
	if lock {
		query += " FOR UPDATE"
	}
	var row struct {
		TemplateID string
		Snapshot   []byte
	}
	db := l.svcCtx.DefaultDB.WithContext(l.ctx)
	if err := db.Raw(query, item.RequirementID).Scan(&row).Error; err != nil {
		return false, err
	}
	if len(row.Snapshot) == 0 {
		return false, nil
	}
	var flow lifecycleDevelopmentFlow
	if err := json.Unmarshal(row.Snapshot, &flow); err != nil {
		return false, err
	}
	if flow.TemplateID != row.TemplateID || !flow.isSkipped() || len(flow.CardIDs) == 0 {
		return false, nil
	}

	// The production task must still belong to a retained release node. Check
	// the persisted test nodes so a partial scope or a completed test keeps its report gate.
	var allowed bool
	err := db.Raw(`SELECT EXISTS (
		SELECT 1 FROM work_items w JOIN requirement_nodes n ON n.id::text=w.requirement_node_id::text
		JOIN requirement_phases p ON p.id=n.requirement_phase_id
		WHERE w.id=? AND w.work_item_type='requirement' AND p.phase_code='RELEASE'
		  AND n.status NOT IN ('skipped','terminated') AND n.deleted_at IS NULL AND p.deleted_at IS NULL
	) AND COALESCE((
		SELECT bool_and(n.status='skipped' AND n.node_code IN ?)
		FROM requirement_nodes n JOIN requirement_phases p ON p.id=n.requirement_phase_id
		WHERE n.requirement_id=? AND p.phase_code='TEST' AND n.node_code<>?
		  AND n.deleted_at IS NULL AND p.deleted_at IS NULL
	),false)`, item.ID, flow.CardIDs, item.RequirementID, flow.ManualCard).Scan(&allowed).Error
	return allowed, err
}

func newTransientAcceptanceReport(item *acceptanceWorkItemRow, stage acceptance.Stage, content []byte, templateVersion int, sourceWorkItemID *string, sourceReportVersion *int) *acceptanceReportRow {
	row := &acceptanceReportRow{
		WorkItemID:               item.ID,
		RequirementID:            item.RequirementID,
		Environment:              string(stage),
		Content:                  append([]byte(nil), content...),
		ChecklistTemplateVersion: templateVersion,
		Version:                  0,
		SubmissionCount:          0,
	}
	row.SourceWorkItemID = sourceWorkItemID
	row.SourceReportVersion = sourceReportVersion
	return row
}

func acceptanceReportDocumentListView(rows []acceptanceReportDocumentRow) *acceptance.ReportDocumentListView {
	view := &acceptance.ReportDocumentListView{Reports: make([]acceptance.ReportDocumentListItem, 0, len(rows))}
	for _, row := range rows {
		if row.LastSubmittedAt == nil {
			continue
		}
		view.Reports = append(view.Reports, acceptance.ReportDocumentListItem{
			ID: row.ID, DocumentType: "ACCEPTANCE_REPORT", WorkItemID: row.WorkItemID,
			RequirementID: row.RequirementID, Title: row.Title, Environment: acceptance.Stage(row.Environment),
			LastSubmittedAt: row.LastSubmittedAt.UTC().Format(time.RFC3339), UpdatedAt: row.UpdatedAt.UTC().Format(time.RFC3339),
		})
	}
	return view
}

func newDefaultContent(template []byte, stage acceptance.Stage) []byte {
	var checklist any
	_ = json.Unmarshal(template, &checklist)
	content := map[string]any{
		"schemaVersion": 1,
		"environment":   stage,
		"basicInfo":     map[string]any{"acceptanceDate": time.Now().Format("2006-01-02")},
		"scope": map[string]any{
			"coreFlow":   defaultScopeTable(),
			"keyMetrics": defaultScopeTable(),
		},
		"checklist":       checklist,
		"resultHtml":      "",
		"conclusion":      "",
		"remainingIssues": "",
	}
	data, _ := json.Marshal(content)
	return data
}

func defaultScopeTable() map[string]any {
	return map[string]any{
		"columns": []map[string]any{{"id": "content", "title": "内容"}},
		"rows": []map[string]any{
			{"id": uuid.NewString(), "cells": map[string]any{"content": map[string]any{"value": "", "type": "text"}}},
			{"id": uuid.NewString(), "cells": map[string]any{"content": map[string]any{"value": "", "type": "text"}}},
			{"id": uuid.NewString(), "cells": map[string]any{"content": map[string]any{"value": "", "type": "text"}}},
		},
	}
}

func isJSONObject(value json.RawMessage) bool {
	var object map[string]any
	return len(value) > 0 && json.Unmarshal(value, &object) == nil && object != nil
}

func uniqueNonBlank(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func acceptanceErrorDetails(err error) (int, string) {
	var typed *AcceptanceReportError
	if errors.As(err, &typed) {
		return typed.Status, typed.Message
	}
	return 500, fmt.Sprintf("验收报告处理失败: %v", err)
}
