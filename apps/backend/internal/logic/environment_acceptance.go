package logic

import (
	"encoding/json"
	"errors"
	"html"
	"regexp"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/acceptance"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type environmentAcceptanceRow struct {
	ID                   string     `gorm:"column:id"`
	WorkItemID           string     `gorm:"column:work_item_id"`
	RequirementID        string     `gorm:"column:requirement_id"`
	Environment          string     `gorm:"column:environment"`
	Content              []byte     `gorm:"column:content"`
	Version              int        `gorm:"column:version"`
	SubmissionCount      int        `gorm:"column:submission_count"`
	LastSubmittedAt      *time.Time `gorm:"column:last_submitted_at"`
	SubmitterName        string     `gorm:"column:submitter_name"`
	LastSubmittedContent []byte     `gorm:"column:last_submitted_content"`
	TestSnapshot         []byte     `gorm:"column:test_snapshot"`
	PreReleaseSnapshot   []byte     `gorm:"column:pre_release_snapshot"`
	UpdatedAt            time.Time  `gorm:"column:updated_at"`
}

type environmentAcceptanceContent struct {
	VersionLabel   string `json:"versionLabel"`
	DiffFromTest   *bool  `json:"diffFromTest,omitempty"`
	DifferenceHTML string `json:"differenceHtml"`
	ScopeResults   map[string]struct {
		Passed bool   `json:"passed"`
		Remark string `json:"remark"`
	} `json:"scopeResults"`
	Conclusion string   `json:"conclusion"`
	BugIDs     []string `json:"bugIds"`
}

var differenceHTMLTags = regexp.MustCompile(`<[^>]*>`)

func hasDifferenceDescription(value string) bool {
	if strings.Contains(strings.ToLower(value), "<img") {
		return true
	}
	plainText := html.UnescapeString(differenceHTMLTags.ReplaceAllString(value, ""))
	return strings.TrimSpace(plainText) != ""
}

func defaultEnvironmentContent(stage acceptance.Stage) json.RawMessage {
	value := map[string]any{"schemaVersion": 1, "environment": stage, "versionLabel": "", "scopeResults": map[string]any{}, "conclusion": "", "bugIds": []string{}}
	data, _ := json.Marshal(value)
	return data
}

func (l *AcceptanceReportLogic) loadEnvironmentReport(db *gorm.DB, workItemID string) (*environmentAcceptanceRow, bool, error) {
	var row environmentAcceptanceRow
	result := db.Raw(`SELECT e.id, e.work_item_id, e.requirement_id, e.environment, e.content, e.version,
		e.submission_count, e.last_submitted_at, e.last_submitted_content, e.test_snapshot,
		e.pre_release_snapshot, e.updated_at, COALESCE(u.username, '') AS submitter_name
		FROM public.work_item_environment_acceptances e
		LEFT JOIN public.users u ON u.id = e.last_submitted_by
		WHERE e.work_item_id = ?`, workItemID).Scan(&row)
	return &row, result.RowsAffected > 0, result.Error
}

func (l *AcceptanceReportLogic) submittedTestContent(db *gorm.DB, requirementID string) (json.RawMessage, error) {
	var row struct {
		Content []byte `gorm:"column:content"`
	}
	result := db.Raw(`SELECT r.last_submitted_content AS content
		FROM public.work_item_acceptance_reports r JOIN public.work_items wi ON wi.id = r.work_item_id
		WHERE r.requirement_id = ? AND r.environment = 'test' AND r.submission_count > 0
		AND r.last_submitted_at IS NOT NULL AND wi.deleted_at IS NULL
		ORDER BY r.last_submitted_at DESC LIMIT 1`, requirementID).Scan(&row)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 || !isJSONObject(row.Content) {
		return nil, &AcceptanceReportError{Status: 409, Message: "请先提交测试节点验收报告"}
	}
	return row.Content, nil
}

func (l *AcceptanceReportLogic) submittedPreReleaseContent(db *gorm.DB, requirementID string) (json.RawMessage, error) {
	var row struct {
		Content []byte `gorm:"column:content"`
	}
	result := db.Raw(`SELECT e.last_submitted_content AS content FROM public.work_item_environment_acceptances e
		JOIN public.work_items wi ON wi.id = e.work_item_id
		WHERE e.requirement_id = ? AND e.environment = 'pre_release'
		AND e.submission_count > 0 AND e.last_submitted_at IS NOT NULL AND wi.deleted_at IS NULL
		ORDER BY e.last_submitted_at DESC LIMIT 1`, requirementID).Scan(&row)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, nil
	}
	if !isJSONObject(row.Content) {
		return nil, &AcceptanceReportError{Status: 409, Message: "预发验收报告内容无效"}
	}
	return row.Content, nil
}

func environmentReportView(row *environmentAcceptanceRow, canEdit bool) *acceptance.ReportView {
	content := row.Content
	if !canEdit && row.SubmissionCount > 0 && len(row.LastSubmittedContent) > 0 {
		content = row.LastSubmittedContent
	}
	var submittedAt *string
	if row.LastSubmittedAt != nil {
		value := row.LastSubmittedAt.UTC().Format(time.RFC3339)
		submittedAt = &value
	}
	var bugs struct {
		BugIDs []string `json:"bugIds"`
	}
	_ = json.Unmarshal(content, &bugs)
	if bugs.BugIDs == nil {
		bugs.BugIDs = []string{}
	}
	return &acceptance.ReportView{
		ID: row.ID, WorkItemID: row.WorkItemID, RequirementID: row.RequirementID,
		Environment: acceptance.Stage(row.Environment), Content: content, Version: row.Version,
		SubmissionCount: row.SubmissionCount, LastSubmittedAt: submittedAt, BugIDs: bugs.BugIDs,
		CanEdit: canEdit, SubmittedBy: row.SubmitterName,
		HasDraftChanges: row.SubmissionCount > 0 && row.LastSubmittedAt != nil && row.UpdatedAt.After(*row.LastSubmittedAt),
	}
}

func (l *AcceptanceReportLogic) getEnvironmentReport(item *acceptanceWorkItemRow, stage acceptance.Stage, canEdit bool) (*acceptance.ReportView, error) {
	row, found, err := l.loadEnvironmentReport(l.svcCtx.DefaultDB, item.ID)
	if err != nil {
		return nil, err
	}
	if !found {
		row = &environmentAcceptanceRow{WorkItemID: item.ID, RequirementID: item.RequirementID,
			Environment: string(stage), Content: defaultEnvironmentContent(stage)}
	}
	view := environmentReportView(row, canEdit)
	if !canEdit && found && row.SubmissionCount == 0 {
		view.Content = defaultEnvironmentContent(stage)
		view.BugIDs = []string{}
	}
	if found && row.SubmissionCount > 0 && len(row.TestSnapshot) > 0 {
		view.TestContent = row.TestSnapshot
	} else {
		view.TestContent, err = l.submittedTestContent(l.svcCtx.DefaultDB, item.RequirementID)
		if err != nil {
			var reportErr *AcceptanceReportError
			if errors.As(err, &reportErr) && reportErr.Status == 409 {
				view.CanEdit = false
				return view, nil
			}
			return nil, err
		}
	}
	if stage == acceptance.StageProduction {
		var testReport struct {
			ID string `gorm:"column:id"`
		}
		if err = l.svcCtx.DefaultDB.Raw(`SELECT r.id FROM public.work_item_acceptance_reports r
			JOIN public.work_items wi ON wi.id = r.work_item_id
			WHERE r.requirement_id = ? AND r.environment = 'test' AND r.submission_count > 0
			AND wi.deleted_at IS NULL ORDER BY r.last_submitted_at DESC LIMIT 1`, item.RequirementID).Scan(&testReport).Error; err != nil {
			return nil, err
		}
		view.TestBugIDs, err = l.reportBugIDs(l.svcCtx.DefaultDB, testReport.ID)
		if err != nil {
			return nil, err
		}
	}
	if stage == acceptance.StageProduction {
		var preMeta struct {
			SubmittedAt   *time.Time `gorm:"column:last_submitted_at"`
			SubmitterName string     `gorm:"column:submitter_name"`
		}
		if err = l.svcCtx.DefaultDB.Raw(`SELECT e.last_submitted_at, COALESCE(u.username, '') AS submitter_name
			FROM public.work_item_environment_acceptances e LEFT JOIN public.users u ON u.id = e.last_submitted_by
			WHERE e.requirement_id = ? AND e.environment = 'pre_release' AND e.submission_count > 0
			ORDER BY e.last_submitted_at DESC LIMIT 1`, item.RequirementID).Scan(&preMeta).Error; err != nil {
			return nil, err
		}
		if preMeta.SubmittedAt != nil {
			formatted := preMeta.SubmittedAt.UTC().Format(time.RFC3339)
			view.PreReleaseSubmittedAt = &formatted
		}
		view.PreReleaseSubmittedBy = preMeta.SubmitterName
		view.PreReleaseContent, err = l.submittedPreReleaseContent(l.svcCtx.DefaultDB, item.RequirementID)
		if err != nil {
			return nil, err
		}
		if len(view.PreReleaseContent) == 0 && found && row.SubmissionCount > 0 && isJSONObject(row.PreReleaseSnapshot) {
			view.PreReleaseContent = row.PreReleaseSnapshot
		}
		if found && row.SubmissionCount > 0 {
			view.ProductionContent = row.LastSubmittedContent
		}
	}
	return view, nil
}

func validateEnvironmentSubmission(stage acceptance.Stage, content json.RawMessage, testContent json.RawMessage) error {
	if !isJSONObject(content) {
		return &AcceptanceReportError{Status: 400, Message: "验收内容无效"}
	}
	var value environmentAcceptanceContent
	if err := json.Unmarshal(content, &value); err != nil {
		return &AcceptanceReportError{Status: 400, Message: "验收内容无效"}
	}
	if strings.TrimSpace(value.VersionLabel) == "" {
		return &AcceptanceReportError{Status: 400, Message: "请填写版本号"}
	}
	if stage == acceptance.StagePreRelease && value.DiffFromTest == nil {
		return &AcceptanceReportError{Status: 400, Message: "请选择与测试环境是否有差异"}
	}
	if stage == acceptance.StagePreRelease && value.DiffFromTest != nil && *value.DiffFromTest && !hasDifferenceDescription(value.DifferenceHTML) {
		return &AcceptanceReportError{Status: 400, Message: "请填写与测试环境的差异说明"}
	}
	if value.Conclusion != "passed" && value.Conclusion != "conditional_passed" {
		return &AcceptanceReportError{Status: 400, Message: "请选择验收结论"}
	}
	var source struct {
		Scope map[string]struct {
			Rows []struct {
				ID    string `json:"id"`
				Cells map[string]struct {
					Value string `json:"value"`
				} `json:"cells"`
			} `json:"rows"`
		} `json:"scope"`
	}
	if err := json.Unmarshal(testContent, &source); err != nil {
		return err
	}
	if len(source.Scope) == 0 {
		return &AcceptanceReportError{Status: 409, Message: "测试报告缺少验收范围"}
	}
	itemCount := 0
	for _, table := range source.Scope {
		for _, row := range table.Rows {
			filled := false
			for _, cell := range row.Cells {
				if strings.TrimSpace(cell.Value) != "" {
					filled = true
					break
				}
			}
			if !filled {
				continue
			}
			itemCount++
			result, ok := value.ScopeResults[row.ID]
			if !ok || (!result.Passed && strings.TrimSpace(result.Remark) == "") {
				return &AcceptanceReportError{Status: 400, Message: "请逐条确认验收范围"}
			}
		}
	}
	if itemCount == 0 {
		return &AcceptanceReportError{Status: 409, Message: "测试报告缺少验收范围"}
	}
	for _, bugID := range value.BugIDs {
		if _, err := uuid.Parse(bugID); err != nil {
			return &AcceptanceReportError{Status: 400, Message: "关联 Bug 编号无效"}
		}
	}
	return nil
}

func (l *AcceptanceReportLogic) saveEnvironmentReport(item *acceptanceWorkItemRow, stage acceptance.Stage, request acceptance.SaveReportRequest, actorID string) (*acceptance.ReportView, error) {
	if request.ExpectedVersion < 0 || !isJSONObject(request.Content) {
		return nil, &AcceptanceReportError{Status: 400, Message: "报告内容或版本号无效"}
	}
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Transaction(func(tx *gorm.DB) error {
		row, found, err := l.loadEnvironmentReport(tx, item.ID)
		if err != nil {
			return err
		}
		var testContent json.RawMessage
		if found && row.SubmissionCount > 0 && isJSONObject(row.TestSnapshot) {
			testContent = row.TestSnapshot
		} else {
			testContent, err = l.submittedTestContent(tx, item.RequirementID)
			if err != nil {
				return err
			}
		}
		var preContent json.RawMessage
		if stage == acceptance.StageProduction {
			preContent, err = l.submittedPreReleaseContent(tx, item.RequirementID)
			if err != nil {
				return err
			}
			if len(preContent) == 0 && found && row.SubmissionCount > 0 && isJSONObject(row.PreReleaseSnapshot) {
				preContent = row.PreReleaseSnapshot
			}
		}
		if request.Submit {
			if err = validateEnvironmentSubmission(stage, request.Content, testContent); err != nil {
				return err
			}
		}
		if !found {
			if request.ExpectedVersion != 0 {
				return &AcceptanceReportError{Status: 409, Message: "验收记录版本已变化，请刷新后重试"}
			}
			result := tx.Exec(`INSERT INTO public.work_item_environment_acceptances
				(id, work_item_id, requirement_id, environment, content, version, submission_count,
				last_submitted_at, last_submitted_by, last_submitted_content, test_snapshot, pre_release_snapshot, created_by, updated_by)
				VALUES (?, ?, ?, ?, ?::jsonb, 1, ?, CASE WHEN ? THEN now() END,
				CASE WHEN ? THEN NULLIF(?, '')::uuid END,
				CASE WHEN ? THEN ?::jsonb END, CASE WHEN ? THEN ?::jsonb END,
				CASE WHEN ? THEN NULLIF(?, 'null')::jsonb END, NULLIF(?, '')::uuid, NULLIF(?, '')::uuid)
				ON CONFLICT (work_item_id) DO NOTHING`, uuid.NewString(), item.ID, item.RequirementID, stage,
				string(request.Content), boolInt(request.Submit), request.Submit, request.Submit, actorID, request.Submit, string(request.Content),
				request.Submit, string(testContent), request.Submit && stage == acceptance.StageProduction,
				jsonArgument(preContent), actorID, actorID)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return &AcceptanceReportError{Status: 409, Message: "验收记录版本已变化，请刷新后重试"}
			}
		} else {
			if row.Version != request.ExpectedVersion {
				return &AcceptanceReportError{Status: 409, Message: "验收记录版本已变化，请刷新后重试"}
			}
			result := tx.Exec(`UPDATE public.work_item_environment_acceptances SET content = ?::jsonb,
				version = version + 1, submission_count = submission_count + ?,
				last_submitted_at = CASE WHEN ? THEN now() ELSE last_submitted_at END,
				last_submitted_by = CASE WHEN ? THEN NULLIF(?, '')::uuid ELSE last_submitted_by END,
				last_submitted_content = CASE WHEN ? THEN ?::jsonb ELSE last_submitted_content END,
				test_snapshot = CASE WHEN ? THEN ?::jsonb ELSE test_snapshot END,
				pre_release_snapshot = CASE WHEN ? THEN NULLIF(?, 'null')::jsonb ELSE pre_release_snapshot END,
				updated_at = now(), updated_by = NULLIF(?, '')::uuid
				WHERE work_item_id = ? AND version = ?`, string(request.Content), boolInt(request.Submit),
				request.Submit, request.Submit, actorID, request.Submit, string(request.Content), request.Submit, string(testContent),
				request.Submit && stage == acceptance.StageProduction, jsonArgument(preContent), actorID, item.ID, request.ExpectedVersion)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return &AcceptanceReportError{Status: 409, Message: "验收记录版本已变化，请刷新后重试"}
			}
		}
		_, found, err = l.loadEnvironmentReport(tx, item.ID)
		if err != nil {
			return err
		}
		if !found {
			return errors.New("验收记录保存后读取失败")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if request.Submit {
		completed := "completed"
		if _, err = NewWorkItemService(l.ctx, l.svcCtx).Patch(item.ID, &types.PatchWorkItemRequest{Status: &completed}); err != nil {
			return nil, err
		}
		item.Status = completed
	}
	return l.getEnvironmentReport(item, stage, canEditAcceptanceReport(item, actorID))
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func jsonArgument(value json.RawMessage) string {
	if len(value) == 0 {
		return "null"
	}
	return string(value)
}
