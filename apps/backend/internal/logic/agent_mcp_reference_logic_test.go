package logic

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// 迭代类型只有 week / biweek（internal/iteration.NormalizeType 是唯一判定）。
// 我起初照想象写了 normal/hotfix，实测传 normal 换来 PLATFORM_5XX——
// 枚举必须从代码取，不能猜。
func TestListIterationsRejectsUnknownType(t *testing.T) {
	l := &AgentMCPLogic{}
	for _, bad := range []string{"weekly", "normal", "hotfix", "monthly"} {
		if _, err := l.ListIterations(&types.AgentIterationListRequest{IterationType: bad}); !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("iteration_type %q must be rejected, err=%v", bad, err)
		}
	}
}

// 年份填错只会安静地返回空列表，让模型以为"这一年没有迭代"而不是意识到填错了。
func TestListIterationsRejectsOutOfRangeYear(t *testing.T) {
	l := &AgentMCPLogic{}
	for _, y := range []int{1900, 3000, -1} {
		if _, err := l.ListIterations(&types.AgentIterationListRequest{Year: y}); !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("year %d must be rejected, err=%v", y, err)
		}
	}
}

// 产物时间戳是秒（lifecycle_documents.go 用 .Unix()）。拿 UnixMilli 解析秒不会报错，
// 只会安静地给出 1970 年附近的时间——这条钉住单位。
func TestAgentEpochSecondsParsesSecondsNotMillis(t *testing.T) {
	// 2026-09-02T00:00:00Z
	const sec = int64(1788307200)
	got := agentEpochSeconds(sec)
	if got != "2026-09-02T00:00:00Z" {
		t.Fatalf("agentEpochSeconds(%d)=%q want 2026-09-02T00:00:00Z", sec, got)
	}
	if agentEpochSeconds(0) != "" || agentEpochSeconds(-1) != "" {
		t.Fatal("non-positive timestamps must render as empty, not 1970")
	}
}

func TestListRequirementArtifactsRejectsUnresolvableRequirement(t *testing.T) {
	l, _ := newAgentRequirementRefLogic(t)
	_, err := l.ListRequirementArtifacts(&types.AgentRequirementArtifactsRequest{RequirementID: "不是编号"})
	if !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("unresolvable requirement must be rejected before hitting SQL, err=%v", err)
	}
}

func TestListLarkDocumentBlocksValidatesInput(t *testing.T) {
	l := &AgentMCPLogic{}
	if _, err := l.ListLarkDocumentBlocks(nil); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("nil request err=%v", err)
	}
	if _, err := l.ListLarkDocumentBlocks(&types.AgentLarkDocumentBlocksRequest{}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("missing document_id err=%v", err)
	}
	if _, err := l.ListLarkDocumentBlocks(&types.AgentLarkDocumentBlocksRequest{
		DocumentID: "doxcn1", PageSize: -1,
	}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("negative page_size err=%v", err)
	}
	if _, err := l.ListLarkDocumentBlocks(&types.AgentLarkDocumentBlocksRequest{
		DocumentID: "doxcn1", PageSize: 501,
	}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("oversized page_size err=%v", err)
	}
	badRevision := -2
	if _, err := l.ListLarkDocumentBlocks(&types.AgentLarkDocumentBlocksRequest{
		DocumentID: "doxcn1", DocumentRevisionID: &badRevision,
	}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("bad revision err=%v", err)
	}
	if _, err := l.ListLarkDocumentBlocks(&types.AgentLarkDocumentBlocksRequest{DocumentID: "doxcn1"}); !errors.Is(err, ErrContextSourceUnavailable) {
		t.Fatalf("missing lark client must be SOURCE_UNAVAILABLE, err=%v", err)
	}
}

func TestListLarkSpreadsheetSheetsValidatesInput(t *testing.T) {
	l := &AgentMCPLogic{}
	if _, err := l.ListLarkSpreadsheetSheets(nil); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("nil request err=%v", err)
	}
	if _, err := l.ListLarkSpreadsheetSheets(&types.AgentLarkSpreadsheetSheetsRequest{}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("missing spreadsheet_token err=%v", err)
	}
	if _, err := l.ListLarkSpreadsheetSheets(&types.AgentLarkSpreadsheetSheetsRequest{SpreadsheetToken: "shtcn1"}); !errors.Is(err, ErrContextSourceUnavailable) {
		t.Fatalf("missing lark client must be SOURCE_UNAVAILABLE, err=%v", err)
	}
}

func TestReadLarkSpreadsheetValuesValidatesInput(t *testing.T) {
	l := &AgentMCPLogic{}
	if _, err := l.ReadLarkSpreadsheetValues(nil); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("nil request err=%v", err)
	}
	if _, err := l.ReadLarkSpreadsheetValues(&types.AgentLarkSpreadsheetValuesRequest{}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("missing spreadsheet_token err=%v", err)
	}
	if _, err := l.ReadLarkSpreadsheetValues(&types.AgentLarkSpreadsheetValuesRequest{
		SpreadsheetToken: "shtcn1",
	}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("missing range err=%v", err)
	}
	if _, err := l.ReadLarkSpreadsheetValues(&types.AgentLarkSpreadsheetValuesRequest{
		SpreadsheetToken:  "shtcn1",
		Range:             "sxj5ws!A1:B2",
		ValueRenderOption: "BadOption",
	}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("bad value_render_option err=%v", err)
	}
	if _, err := l.ReadLarkSpreadsheetValues(&types.AgentLarkSpreadsheetValuesRequest{
		SpreadsheetToken: "shtcn1",
		Range:            "sxj5ws!A1:B2",
	}); !errors.Is(err, ErrContextSourceUnavailable) {
		t.Fatalf("missing lark client must be SOURCE_UNAVAILABLE, err=%v", err)
	}
}

func TestSearchLarkBitableRecordsValidatesInput(t *testing.T) {
	l := &AgentMCPLogic{}
	if _, err := l.SearchLarkBitableRecords(nil); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("nil request err=%v", err)
	}
	if _, err := l.SearchLarkBitableRecords(&types.AgentLarkBitableRecordsRequest{}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("missing app_token err=%v", err)
	}
	if _, err := l.SearchLarkBitableRecords(&types.AgentLarkBitableRecordsRequest{
		AppToken: "bas1",
	}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("missing table_id err=%v", err)
	}
	if _, err := l.SearchLarkBitableRecords(&types.AgentLarkBitableRecordsRequest{
		AppToken: "bas1", TableID: "tbl1", PageSize: 501,
	}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("oversized page_size err=%v", err)
	}
	if _, err := l.SearchLarkBitableRecords(&types.AgentLarkBitableRecordsRequest{
		AppToken: "bas1", TableID: "tbl1",
		Filter: &types.AgentLarkBitableFilter{Conjunction: "xor"},
	}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("bad filter conjunction err=%v", err)
	}
	if _, err := l.SearchLarkBitableRecords(&types.AgentLarkBitableRecordsRequest{
		AppToken: "bas1", TableID: "tbl1",
	}); !errors.Is(err, ErrContextSourceUnavailable) {
		t.Fatalf("missing lark client must be SOURCE_UNAVAILABLE, err=%v", err)
	}
}

func TestGetLarkWikiNodeValidatesInput(t *testing.T) {
	l := &AgentMCPLogic{}
	if _, err := l.GetLarkWikiNode(nil); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("nil request err=%v", err)
	}
	if _, err := l.GetLarkWikiNode(&types.AgentLarkWikiNodeRequest{}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("missing token err=%v", err)
	}
	if _, err := l.GetLarkWikiNode(&types.AgentLarkWikiNodeRequest{Token: "wikcn1"}); !errors.Is(err, ErrContextSourceUnavailable) {
		t.Fatalf("missing lark client must be SOURCE_UNAVAILABLE, err=%v", err)
	}
}

func TestListLarkDocumentBlocksUsesMCPAppClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open-apis/auth/v3/tenant_access_token/internal":
			_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"test-token","expire":7200}`))
		case "/open-apis/docx/v1/documents/doxcn1/blocks":
			if r.URL.Query().Get("user_id_type") != "open_id" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"code":99991672,"msg":"contact:user.employee_id:readonly is required"}`))
				return
			}
			if r.Header.Get("Authorization") != "Bearer test-token" {
				t.Error("document read did not use MCP app token")
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"items":[],"has_more":false}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	mcpClient := larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: srv.URL, AppID: "mcp-app", AppSecret: "test-secret"})
	l := &AgentMCPLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{LarkMcpOpenAPIClient: mcpClient}}
	got, err := l.ListLarkDocumentBlocks(&types.AgentLarkDocumentBlocksRequest{DocumentID: "doxcn1"})
	if err != nil || got == nil || got.DocumentID != "doxcn1" {
		t.Fatalf("document read = %+v, err=%v", got, err)
	}
}
