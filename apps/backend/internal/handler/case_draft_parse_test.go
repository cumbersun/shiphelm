package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/pathvar"
)

// 草稿请求解析回归：go-zero 把无 optional 的字段视为必填——CREATE 操作天然没有
// base_version，data 内层（casemerge.CaseData）字段也可能缺省，解析层必须放行
//（内容完整性由 casefield/lifecycle 负责，不在解析层）。
func TestCaseDraftPutParseAllowsCreateWithoutBaseVersion(t *testing.T) {
	body := `{
		"patch": {
			"ops": {
				"tmpc-abc": {"op": "CREATE", "data": {"title": "新用例", "steps": [{"step": "打开", "expected": "成功"}]}},
				"tmpc-def": {"op": "CREATE", "group_id": "tmpg-1", "data": {"title": "只有标题"}},
				"3fa85f64-5717-4562-b3fc-2c963f66afa6": {"op": "UPDATE", "base_version": 3, "data": {"title": "改标题", "tags": ["回归"]}}
			},
			"new_groups": [{"temp_id": "tmpg-1", "name": "分组"}]
		}
	}`
	r := httptest.NewRequest(http.MethodPut, "/api/case-sets/90feeb97-950d-474c-ba1a-b87923e3e398/draft", strings.NewReader(body))
	r = pathvar.WithVars(r, map[string]string{"id": "90feeb97-950d-474c-ba1a-b87923e3e398"})
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	req, ok := caseParse[types.CaseDraftPutReq](rec, r)
	if !ok {
		t.Fatalf("parse rejected: %s", rec.Body.String())
	}
	if len(req.Patch.Ops) != 3 || len(req.Patch.NewGroups) != 1 {
		t.Fatalf("parsed shape: ops=%d groups=%d", len(req.Patch.Ops), len(req.Patch.NewGroups))
	}
	if op := req.Patch.Ops["tmpc-abc"]; op.BaseVersion != 0 || op.Data.Title != "新用例" || len(op.Data.Steps) != 1 {
		t.Fatalf("create op parsed wrong: %+v", op)
	}
	if op := req.Patch.Ops["3fa85f64-5717-4562-b3fc-2c963f66afa6"]; op.BaseVersion != 3 || len(op.Data.Tags) != 1 {
		t.Fatalf("update op parsed wrong: %+v", op)
	}
}

// MCP save 载荷解析：缺 title/expected 的条目走结构化校验（§19-13 宽容写入），解析层放行。
func TestAgentCaseSaveParseTolerant(t *testing.T) {
	body := `{"request_id": "atk-1", "business_id": "b", "set_name": "s", "requirement_id": "r",
		"cases": [{"external_id": "tc-1", "steps": [{"step": "只有步骤"}]}]}`
	r := httptest.NewRequest(http.MethodPost, "/api/agent/case-sets/save", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	req, ok := caseParse[types.AgentCaseSaveReq](rec, r)
	if !ok {
		t.Fatalf("parse rejected: %s", rec.Body.String())
	}
	if len(req.Cases) != 1 || req.Cases[0].Title != "" {
		t.Fatalf("parsed: %+v", req.Cases)
	}
}
