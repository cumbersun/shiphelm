package logic

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/acceptance"
)

func TestNewDefaultAcceptanceReportContent(t *testing.T) {
	content := newDefaultContent([]byte(`{"schemaVersion":1,"groups":[{"id":"flow","title":"流程","items":[]}]}`), acceptance.StageTest)
	var decoded map[string]any
	if err := json.Unmarshal(content, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["environment"] != string(acceptance.StageTest) {
		t.Fatalf("environment = %#v", decoded["environment"])
	}
	scope := decoded["scope"].(map[string]any)
	coreFlow := scope["coreFlow"].(map[string]any)
	if len(coreFlow["rows"].([]any)) != 3 {
		t.Fatalf("default rows = %#v", coreFlow["rows"])
	}
	checklist := decoded["checklist"].(map[string]any)
	if len(checklist["groups"].([]any)) != 1 {
		t.Fatalf("checklist was not copied: %#v", checklist)
	}
}

func TestAcceptanceReportDocumentListView(t *testing.T) {
	submittedAt := time.Date(2026, time.October, 8, 9, 30, 0, 0, time.FixedZone("CST", 8*60*60))
	updatedAt := submittedAt.Add(5 * time.Minute)
	view := acceptanceReportDocumentListView([]acceptanceReportDocumentRow{{
		ID: "report-1", WorkItemID: "work-item-1", RequirementID: "req-1", Title: "产品验收报告",
		Environment: string(acceptance.StageProduction), LastSubmittedAt: &submittedAt, UpdatedAt: updatedAt,
	}})
	if len(view.Reports) != 1 {
		t.Fatalf("reports = %#v", view.Reports)
	}
	report := view.Reports[0]
	if report.DocumentType != "ACCEPTANCE_REPORT" || report.WorkItemID != "work-item-1" || report.Environment != acceptance.StageProduction {
		t.Fatalf("unexpected document projection: %#v", report)
	}
	if report.LastSubmittedAt != "2026-10-08T01:30:00Z" || report.UpdatedAt != "2026-10-08T01:35:00Z" {
		t.Fatalf("timestamps must be UTC: %#v", report)
	}
}

func TestAcceptanceReportStageUsesPDTaskOnAcceptanceNode(t *testing.T) {
	if stage, ok := acceptanceStageForWorkItem(&acceptanceWorkItemRow{Title: "自定义任务", NodeTitle: "测试验证", IsPDAssignee: true}); !ok || stage != acceptance.StageTest {
		t.Fatalf("PD task on test node = %q, %v", stage, ok)
	}
	if _, ok := acceptanceStageForWorkItem(&acceptanceWorkItemRow{Title: "自定义任务", NodeTitle: "测试验证", IsPDAssignee: false}); ok {
		t.Fatal("non-PD task on an acceptance node must not open a report")
	}
	if stage, ok := acceptanceStageForWorkItem(&acceptanceWorkItemRow{Title: "PD预发验收", NodeTitle: "自定义节点", IsPDAssignee: false}); !ok || stage != acceptance.StagePreRelease {
		t.Fatalf("fixed acceptance task title = %q, %v", stage, ok)
	}
}

func TestSubmittedAcceptanceReportRequiresSubmission(t *testing.T) {
	submittedAt := time.Now()
	if isSubmittedAcceptanceReport(&acceptanceReportRow{SubmissionCount: 0, LastSubmittedAt: &submittedAt}) {
		t.Fatal("draft report must not be inherited")
	}
	if isSubmittedAcceptanceReport(&acceptanceReportRow{SubmissionCount: 1}) {
		t.Fatal("report without submission timestamp must not be inherited")
	}
	if !isSubmittedAcceptanceReport(&acceptanceReportRow{SubmissionCount: 1, LastSubmittedAt: &submittedAt}) {
		t.Fatal("submitted report must be eligible for inheritance")
	}
}

func TestAcceptanceWorkItemCompletionRequiresSubmittedReport(t *testing.T) {
	acceptanceItem := &acceptanceWorkItemRow{Title: "PD验收"}
	if err := validateAcceptanceWorkItemCompletion(acceptanceItem, nil); !errors.Is(err, ErrAcceptanceReportRequiredForCompletion) {
		t.Fatalf("missing report error = %v", err)
	}
	if err := validateAcceptanceWorkItemCompletion(acceptanceItem, &acceptanceReportRow{SubmissionCount: 1}); !errors.Is(err, ErrAcceptanceReportRequiredForCompletion) {
		t.Fatalf("draft report error = %v", err)
	}
	submittedAt := time.Now()
	if err := validateAcceptanceWorkItemCompletion(acceptanceItem, &acceptanceReportRow{SubmissionCount: 1, LastSubmittedAt: &submittedAt}); err != nil {
		t.Fatalf("submitted report must allow completion: %v", err)
	}
	if err := validateAcceptanceWorkItemCompletion(&acceptanceWorkItemRow{Title: "普通任务"}, nil); err != nil {
		t.Fatalf("non-acceptance task must not be constrained: %v", err)
	}
}

func TestQuickOptimizationTestCompletionDoesNotRequireReport(t *testing.T) {
	for _, name := range []string{"快速优化", "快速优化需求", "快速需求"} {
		item := &acceptanceWorkItemRow{Title: "PD验收", NodeTitle: "测试验证", TemplateName: name}
		for _, report := range []*acceptanceReportRow{nil, {SubmissionCount: 0}} {
			if err := validateAcceptanceWorkItemCompletion(item, report); err != nil {
				t.Errorf("%s test verification with missing/draft report: %v", name, err)
			}
		}
	}
}

func TestReportExemptionIsLimitedToQuickOptimizationRequirements(t *testing.T) {
	for _, item := range []*acceptanceWorkItemRow{
		{Title: "PD验收", NodeTitle: "测试验证", TemplateName: "常规需求"},
		{Title: "PD验收", NodeTitle: "测试验证", TemplateName: "自定义需求"},
		{Title: "PD线上验收", NodeTitle: "生产发布", TemplateName: "常规需求"},
	} {
		if err := validateAcceptanceWorkItemCompletion(item, nil); !errors.Is(err, ErrAcceptanceReportRequiredForCompletion) {
			t.Errorf("%+v must still require a report, got %v", item, err)
		}
	}
}

func TestAcceptanceReportViewExposesEditorPermission(t *testing.T) {
	view := acceptanceReportView(&acceptanceReportRow{}, true)
	if !view.CanEdit {
		t.Fatal("task assignee must receive an editable report view")
	}
	if acceptanceReportView(&acceptanceReportRow{}).CanEdit {
		t.Fatal("viewer report must default to read-only")
	}
}

func TestCompletedAcceptanceWorkItemCannotBeEdited(t *testing.T) {
	if canEditAcceptanceReport(&acceptanceWorkItemRow{Status: "completed", AssigneeUserID: acceptanceReportTestPtr("user-1")}, "user-1") {
		t.Fatal("completed acceptance task must be read-only")
	}
	if !canEditAcceptanceReport(&acceptanceWorkItemRow{Status: "in_progress", AssigneeUserID: acceptanceReportTestPtr("user-1")}, "user-1") {
		t.Fatal("in-progress task assignee must be allowed to edit")
	}
}

func TestAcceptanceReportViewMarksPostSubmissionDraft(t *testing.T) {
	submittedAt := time.Date(2026, time.October, 13, 10, 0, 0, 0, time.UTC)
	view := acceptanceReportView(&acceptanceReportRow{SubmissionCount: 1, LastSubmittedAt: &submittedAt, UpdatedAt: submittedAt.Add(time.Minute)})
	if !view.HasDraftChanges {
		t.Fatal("a draft saved after submission must be marked")
	}
	view = acceptanceReportView(&acceptanceReportRow{SubmissionCount: 1, LastSubmittedAt: &submittedAt, UpdatedAt: submittedAt})
	if view.HasDraftChanges {
		t.Fatal("the submitted snapshot itself must not be marked as a draft")
	}
}

func TestAcceptanceReportHidesDraftContentFromReadOnlyViewer(t *testing.T) {
	submittedAt := time.Date(2026, time.October, 14, 10, 0, 0, 0, time.UTC)
	report := &acceptanceReportRow{
		Content:              []byte(`{"conclusion":"草稿内容"}`),
		LastSubmittedContent: []byte(`{"conclusion":"已提交内容"}`),
		SubmissionCount:      1,
		LastSubmittedAt:      &submittedAt,
	}

	if got := string(acceptanceReportContentForDisplay(report, false)); got != `{"conclusion":"已提交内容"}` {
		t.Fatalf("read-only viewer content = %s, want latest submitted content", got)
	}
	if got := string(acceptanceReportContentForDisplay(report, true)); got != `{"conclusion":"草稿内容"}` {
		t.Fatalf("task assignee content = %s, want draft content", got)
	}
	if !shouldShowPersistedAcceptanceReport(report, false) {
		t.Fatal("read-only viewer must see a submitted report")
	}
	if shouldShowPersistedAcceptanceReport(&acceptanceReportRow{Content: []byte(`{"conclusion":"草稿内容"}`)}, false) {
		t.Fatal("read-only viewer must fall back to an empty template when no report was submitted")
	}
}

func acceptanceReportTestPtr(value string) *string { return &value }

func TestTransientAcceptanceReportIsNotPersistedAndStartsAtVersionZero(t *testing.T) {
	item := &acceptanceWorkItemRow{ID: "work-item-1", RequirementID: "requirement-1"}
	content := []byte(`{"environment":"pre_release","resultHtml":"from-test"}`)
	sourceWorkItemID := "test-work-item"
	sourceVersion := 4

	report := newTransientAcceptanceReport(item, acceptance.StagePreRelease, content, 2, &sourceWorkItemID, &sourceVersion)
	view := acceptanceReportView(report)

	if view.ID != "" || view.Version != 0 || view.SubmissionCount != 0 {
		t.Fatalf("transient report must not look persisted: %#v", view)
	}
	if view.WorkItemID != item.ID || view.RequirementID != item.RequirementID || view.Environment != acceptance.StagePreRelease {
		t.Fatalf("unexpected transient report identity: %#v", view)
	}
	if view.SourceWorkItemID == nil || *view.SourceWorkItemID != sourceWorkItemID || view.SourceReportVersion == nil || *view.SourceReportVersion != sourceVersion {
		t.Fatalf("source metadata = %#v", view)
	}
}

func TestQuickOnlineAcceptanceDoesNotRequireReport(t *testing.T) {
	for _, title := range []string{"线上验收", "PD线上验收"} {
		item := &acceptanceWorkItemRow{Title: title, NodeTitle: "生产发布", TemplateName: "快速优化需求", IsPDAssignee: true}
		if err := validateAcceptanceWorkItemCompletion(item, nil); err != nil {
			t.Fatalf("%s completion: %v", title, err)
		}
	}
}

func TestQuickRequirementsNeverRequireAcceptanceReport(t *testing.T) {
	for _, template := range []string{"快速优化", "快速优化需求", "快速需求", "常规需求"} {
		for _, task := range []struct{ title, node string }{{"发布", "生产发布"}, {"PD预发验收", "预发验证"}, {"PD验收", "自定义节点"}} {
			item := &acceptanceWorkItemRow{Title: task.title, NodeTitle: task.node, TemplateName: template, IsPDAssignee: true}
			err := validateAcceptanceWorkItemCompletion(item, nil)
			if template == "常规需求" {
				if !errors.Is(err, ErrAcceptanceReportRequiredForCompletion) {
					t.Errorf("regular %s gate changed: %v", task.title, err)
				}
			} else if err != nil {
				t.Errorf("%s %s completion: %v", template, task.title, err)
			}
		}
	}
}
