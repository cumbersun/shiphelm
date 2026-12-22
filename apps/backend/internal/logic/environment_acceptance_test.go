package logic

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/acceptance"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestResubmittedEnvironmentReportKeepsHistoricalTestScope(t *testing.T) {
	for _, stage := range []acceptance.Stage{acceptance.StagePreRelease, acceptance.StageProduction} {
		t.Run(string(stage), func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			historical := []byte(`{"scope":{"coreFlow":{"rows":[{"id":"old-row","cells":{"content":{"value":"历史范围"}}}]},"keyMetrics":{"rows":[]}}}`)
			payload := json.RawMessage(`{"versionLabel":"v2","diffFromTest":false,"scopeResults":{"old-row":{"passed":true}},"conclusion":"passed","bugIds":[]}`)
			mock.ExpectBegin()
			mock.ExpectQuery("FROM public.work_item_environment_acceptances e").WithArgs("item-1").WillReturnRows(
				sqlmock.NewRows([]string{"work_item_id", "requirement_id", "environment", "content", "version", "submission_count", "test_snapshot"}).
					AddRow("item-1", "req-1", string(stage), payload, 2, 1, historical),
			)
			if stage == acceptance.StageProduction {
				mock.ExpectQuery("SELECT e.last_submitted_content AS content FROM public.work_item_environment_acceptances e").WithArgs("req-1").WillReturnRows(
					sqlmock.NewRows([]string{"content"}).AddRow([]byte(`{"versionLabel":"pre"}`)),
				)
			}
			stop := errors.New("stop after scope validation")
			mock.ExpectExec("UPDATE public.work_item_environment_acceptances SET content").WillReturnError(stop)
			mock.ExpectRollback()
			logic := NewAcceptanceReportLogic(context.Background(), &svc.ServiceContext{DefaultDB: db})
			_, err = logic.saveEnvironmentReport(&acceptanceWorkItemRow{ID: "item-1", RequirementID: "req-1"}, stage,
				acceptance.SaveReportRequest{Content: payload, ExpectedVersion: 2, Submit: true}, "")
			if !errors.Is(err, stop) {
				t.Fatalf("expected validation to reach update, got %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestEnvironmentReportWithoutTestSubmissionIsReadOnly(t *testing.T) {
	for _, stage := range []acceptance.Stage{acceptance.StagePreRelease, acceptance.StageProduction} {
		t.Run(string(stage), func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectQuery("FROM public.work_item_environment_acceptances e").WithArgs("item-1").WillReturnRows(sqlmock.NewRows([]string{"id"}))
			mock.ExpectQuery("FROM public.work_item_acceptance_reports r JOIN public.work_items wi").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"content"}))
			logic := NewAcceptanceReportLogic(context.Background(), &svc.ServiceContext{DefaultDB: db})
			view, err := logic.getEnvironmentReport(&acceptanceWorkItemRow{ID: "item-1", RequirementID: "req-1"}, stage, true)
			if err != nil {
				t.Fatalf("opening report: %v", err)
			}
			if view.CanEdit || len(view.TestContent) != 0 {
				t.Fatalf("expected empty read-only report, got %+v", view)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestProductionReportUsesLatestSubmittedPreReleaseContent(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery("FROM public.work_item_environment_acceptances e").WithArgs("production-item").WillReturnRows(
		sqlmock.NewRows([]string{"work_item_id", "requirement_id", "environment", "content", "last_submitted_content", "test_snapshot", "pre_release_snapshot", "submission_count"}).
			AddRow("production-item", "req-1", "production", []byte(`{"versionLabel":"draft"}`), []byte(`{"versionLabel":"production-latest"}`), []byte(`{"scope":{}}`), []byte(`{"versionLabel":"pre-release-old"}`), 1),
	)
	mock.ExpectQuery("SELECT r.id FROM public.work_item_acceptance_reports r").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	submittedAt := time.Date(2026, 10, 26, 10, 0, 0, 0, time.UTC)
	mock.ExpectQuery("SELECT e.last_submitted_at, COALESCE").WithArgs("req-1").WillReturnRows(
		sqlmock.NewRows([]string{"last_submitted_at", "submitter_name"}).AddRow(submittedAt, "pre-release-owner"),
	)
	mock.ExpectQuery("SELECT e.last_submitted_content AS content FROM public.work_item_environment_acceptances e").WithArgs("req-1").WillReturnRows(
		sqlmock.NewRows([]string{"content"}).AddRow([]byte(`{"versionLabel":"pre-release-latest"}`)),
	)
	logic := NewAcceptanceReportLogic(context.Background(), &svc.ServiceContext{DefaultDB: db})
	view, err := logic.getEnvironmentReport(&acceptanceWorkItemRow{ID: "production-item", RequirementID: "req-1"}, acceptance.StageProduction, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(view.PreReleaseContent); got != `{"versionLabel":"pre-release-latest"}` {
		t.Fatalf("pre-release content = %s", got)
	}
	if got := string(view.ProductionContent); got != `{"versionLabel":"production-latest"}` {
		t.Fatalf("production content = %s", got)
	}
	if got := string(view.Content); got != `{"versionLabel":"draft"}` {
		t.Fatalf("editable report content = %s", got)
	}
	if view.PreReleaseSubmittedAt == nil || *view.PreReleaseSubmittedAt != submittedAt.Format(time.RFC3339) || view.PreReleaseSubmittedBy != "pre-release-owner" {
		t.Fatalf("pre-release metadata = %v, %q", view.PreReleaseSubmittedAt, view.PreReleaseSubmittedBy)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestProductionReportWithoutPreReleaseSubmissionRemainsEditable(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery("FROM public.work_item_environment_acceptances e").WithArgs("production-item").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery("FROM public.work_item_acceptance_reports r JOIN public.work_items wi").WithArgs("req-1").WillReturnRows(
		sqlmock.NewRows([]string{"content"}).AddRow([]byte(`{"scope":{"coreFlow":{"rows":[]}}}`)),
	)
	mock.ExpectQuery("SELECT r.id FROM public.work_item_acceptance_reports r").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery("SELECT e.last_submitted_at, COALESCE").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"last_submitted_at", "submitter_name"}))
	mock.ExpectQuery("SELECT e.last_submitted_content AS content FROM public.work_item_environment_acceptances e").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"content"}))
	logic := NewAcceptanceReportLogic(context.Background(), &svc.ServiceContext{DefaultDB: db})
	view, err := logic.getEnvironmentReport(&acceptanceWorkItemRow{ID: "production-item", RequirementID: "req-1"}, acceptance.StageProduction, true)
	if err != nil {
		t.Fatal(err)
	}
	if !view.CanEdit || len(view.PreReleaseContent) != 0 {
		t.Fatalf("production view without pre-release = %+v", view)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestProductionSubmissionWithoutPreReleaseUsesTestReport(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	testReport := []byte(`{"scope":{"coreFlow":{"rows":[{"id":"flow-1","cells":{"content":{"value":"核心流程"}}}]},"keyMetrics":{"rows":[]}}}`)
	payload := json.RawMessage(`{"versionLabel":"production","scopeResults":{"flow-1":{"passed":true}},"conclusion":"passed","bugIds":[]}`)
	mock.ExpectBegin()
	mock.ExpectQuery("FROM public.work_item_environment_acceptances e").WithArgs("production-item").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery("FROM public.work_item_acceptance_reports r JOIN public.work_items wi").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"content"}).AddRow(testReport))
	mock.ExpectQuery("SELECT e.last_submitted_content AS content FROM public.work_item_environment_acceptances e").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"content"}))
	stop := errors.New("reached production insert")
	mock.ExpectExec("INSERT INTO public.work_item_environment_acceptances").WillReturnError(stop)
	mock.ExpectRollback()
	logic := NewAcceptanceReportLogic(context.Background(), &svc.ServiceContext{DefaultDB: db})
	_, err = logic.saveEnvironmentReport(&acceptanceWorkItemRow{ID: "production-item", RequirementID: "req-1"}, acceptance.StageProduction,
		acceptance.SaveReportRequest{Content: payload, Submit: true}, "")
	if !errors.Is(err, stop) {
		t.Fatalf("expected production insert, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestProductionSubmissionWithoutTestReportIsStillRejected(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectBegin()
	mock.ExpectQuery("FROM public.work_item_environment_acceptances e").WithArgs("production-item").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery("FROM public.work_item_acceptance_reports r JOIN public.work_items wi").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"content"}))
	mock.ExpectRollback()
	logic := NewAcceptanceReportLogic(context.Background(), &svc.ServiceContext{DefaultDB: db})
	_, err = logic.saveEnvironmentReport(&acceptanceWorkItemRow{ID: "production-item", RequirementID: "req-1"}, acceptance.StageProduction,
		acceptance.SaveReportRequest{Content: json.RawMessage(`{"versionLabel":"production"}`), Submit: true}, "")
	var reportErr *AcceptanceReportError
	if !errors.As(err, &reportErr) || reportErr.Status != 409 || reportErr.Message != "请先提交测试节点验收报告" {
		t.Fatalf("expected test submission requirement, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestEnvironmentAcceptanceSubmissionUsesTestScopeWithoutInheritance(t *testing.T) {
	testReport := json.RawMessage(`{"scope":{"coreFlow":{"rows":[{"id":"flow-1","cells":{"content":{"value":"核心流程"}}},{"id":"blank","cells":{"content":{"value":" "}}}]},"keyMetrics":{"rows":[{"id":"metric-1","cells":{"content":{"value":"关键指标"}}}]}}}`)
	base := `{"versionLabel":"v1.2.0-rc.3","scopeResults":{"flow-1":{"passed":true,"remark":""},"metric-1":{"passed":false,"remark":"已核对差异"}},"conclusion":"passed","bugIds":[]}`
	if err := validateEnvironmentSubmission(acceptance.StageProduction, json.RawMessage(base), testReport); err != nil {
		t.Fatalf("production confirmation should pass without diff selection: %v", err)
	}
	if err := validateEnvironmentSubmission(acceptance.StagePreRelease, json.RawMessage(base), testReport); err == nil {
		t.Fatal("pre-release must ask for the test environment difference")
	}
	withDiff := `{"versionLabel":"v1.2.0-rc.3","diffFromTest":false,"scopeResults":{"flow-1":{"passed":true,"remark":""},"metric-1":{"passed":false,"remark":"已核对差异"}},"conclusion":"passed","bugIds":[]}`
	if err := validateEnvironmentSubmission(acceptance.StagePreRelease, json.RawMessage(withDiff), testReport); err != nil {
		t.Fatalf("pre-release confirmation should pass: %v", err)
	}
	withDifference := `{"versionLabel":"v1.2.0-rc.3","diffFromTest":true,"scopeResults":{"flow-1":{"passed":true},"metric-1":{"passed":true}},"conclusion":"passed"}`
	if err := validateEnvironmentSubmission(acceptance.StagePreRelease, json.RawMessage(withDifference), testReport); err == nil {
		t.Fatal("pre-release differences require a description")
	}
	for _, description := range []string{"<p><br></p>", "<p>&nbsp;</p>"} {
		var value map[string]any
		_ = json.Unmarshal([]byte(withDifference), &value)
		value["differenceHtml"] = description
		payload, _ := json.Marshal(value)
		if err := validateEnvironmentSubmission(acceptance.StagePreRelease, payload, testReport); err == nil {
			t.Fatalf("blank rich text difference %q should fail", description)
		}
	}
	withDifference = `{"versionLabel":"v1.2.0-rc.3","diffFromTest":true,"differenceHtml":"<p>预发配置有差异</p>","scopeResults":{"flow-1":{"passed":true},"metric-1":{"passed":true}},"conclusion":"passed"}`
	if err := validateEnvironmentSubmission(acceptance.StagePreRelease, json.RawMessage(withDifference), testReport); err != nil {
		t.Fatalf("pre-release described difference should pass: %v", err)
	}
	missingRow := `{"versionLabel":"v1.2.0","scopeResults":{"flow-1":{"passed":true,"remark":""}},"conclusion":"passed"}`
	if err := validateEnvironmentSubmission(acceptance.StageProduction, json.RawMessage(missingRow), testReport); err == nil {
		t.Fatal("each test scope row must be confirmed")
	}
}

func TestEnvironmentAcceptanceSubmissionAllowsBlankTestKeyMetrics(t *testing.T) {
	testReport := json.RawMessage(`{"scope":{"coreFlow":{"rows":[{"id":"flow-1","cells":{"content":{"value":"核心流程"}}}]},"keyMetrics":{"rows":[{"id":"metric-1","cells":{"content":{"value":" "}}}]}}}`)
	for _, stage := range []acceptance.Stage{acceptance.StagePreRelease, acceptance.StageProduction} {
		t.Run(string(stage), func(t *testing.T) {
			payload := json.RawMessage(`{"versionLabel":"测试环境 App v1","diffFromTest":false,"scopeResults":{"flow-1":{"passed":true}},"conclusion":"passed","bugIds":[]}`)
			if err := validateEnvironmentSubmission(stage, payload, testReport); err != nil {
				t.Fatalf("blank key metrics should not block environment submission: %v", err)
			}
		})
	}
}

func TestEnvironmentReportViewShowsOnlySubmittedSnapshotToReaders(t *testing.T) {
	row := &environmentAcceptanceRow{Environment: "production", Content: []byte(`{"versionLabel":"draft"}`), LastSubmittedContent: []byte(`{"versionLabel":"submitted"}`), SubmissionCount: 1}
	if got := string(environmentReportView(row, false).Content); got != `{"versionLabel":"submitted"}` {
		t.Fatalf("reader content = %s", got)
	}
	if got := string(environmentReportView(row, true).Content); got != `{"versionLabel":"draft"}` {
		t.Fatalf("editor content = %s", got)
	}
}

func TestEnvironmentAcceptanceOptionalSnapshotUsesValidJSONArgument(t *testing.T) {
	if got := jsonArgument(nil); got != "null" {
		t.Fatalf("empty snapshot SQL argument = %q", got)
	}
}
