package consumer

import (
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/event-consumer/internal/model"
	"gateai_aicp/apps/event-consumer/internal/topology"
)

// agentBugBatchResponse 是 POST /api/agent/bugs:batch 的真实响应形状：
// 外层 {code, data} 是平台统一信封，data 里是 Agent 的动作信封，
// 批量结果在 data.result.created 数组里，每条带自己的 id。
const agentBugBatchResponse = `{
  "code": 201,
  "message": "success",
  "data": {
    "ok": true,
    "status": "succeeded",
    "action_id": "act_1",
    "result": {
      "import_batch_id": "batch-1",
      "total": 3,
      "created": [
        {"id": "bug-1", "bug_no": "BUG-1", "title": "第一条"},
        {"id": "bug-2", "bug_no": "BUG-2", "title": "第二条"},
        {"id": "bug-3", "bug_no": "BUG-3", "title": "第三条"}
      ]
    }
  }
}`

func agentBugResource() *topology.ResourceConfig {
	return &topology.ResourceConfig{Extractor: &topology.ExtractorConfig{
		Rules: []topology.ExtractorRule{
			{From: "path", Param: "id"},
			{From: "response", Path: "$.data.id"},
			{From: "response", Path: "$.id"},
			{From: "response", Path: "$.data.result.id"},
			{From: "response", Path: "$.data.result.created[*].id"},
		},
		Target: "aggregateId",
	}}
}

// TestExtractResourceIDsFansOutBatchCreate：批量建单一次请求造出 N 个对象，
// 抽取器要把 N 个 id 全部交出来，消费端才能一条条排队发 N 条事件。
func TestExtractResourceIDsFansOutBatchCreate(t *testing.T) {
	event := model.RequestEvent{
		Method:       "POST",
		Path:         "/api/agent/bugs:batch",
		ResponseBody: agentBugBatchResponse,
	}
	got, err := ExtractResourceIDsWithDB(nil, event, &topology.RouteConfig{
		Pattern: "POST /api/agent/bugs:batch",
	}, agentBugResource())
	if err != nil {
		t.Fatalf("ExtractResourceIDsWithDB() error = %v", err)
	}
	if want := []string{"bug-1", "bug-2", "bug-3"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("批量 id = %v, want %v", got, want)
	}
}

// TestExtractResourceIDSingleObjectUnchanged：单对象路由必须仍然只拿到一个 id，
// 且优先命中排在前面的规则——批量规则不能把既有行为带偏。
func TestExtractResourceIDSingleObjectUnchanged(t *testing.T) {
	for _, testCase := range []struct {
		name     string
		event    model.RequestEvent
		pattern  string
		want     string
		wantOnly bool
	}{
		{
			name: "agent 单条新建走 data.result.id",
			event: model.RequestEvent{
				Method:       "POST",
				Path:         "/api/agent/bugs",
				ResponseBody: `{"code":201,"data":{"ok":true,"result":{"id":"bug-9","bug_no":"BUG-9"}}}`,
			},
			pattern: "POST /api/agent/bugs",
			want:    "bug-9",
		},
		{
			name: "人工路径仍走 data.id，不受新规则影响",
			event: model.RequestEvent{
				Method:       "POST",
				Path:         "/api/bugs",
				ResponseBody: `{"code":201,"data":{"id":"bug-human"}}`,
			},
			pattern: "POST /api/bugs",
			want:    "bug-human",
		},
		{
			name: "带路径参数时优先取路径，不去读响应体",
			event: model.RequestEvent{
				Method:       "PATCH",
				Path:         "/api/bugs/bug-path",
				ResponseBody: `{"code":200,"data":{"id":"bug-body"}}`,
			},
			pattern: "PATCH /api/bugs/{id}",
			want:    "bug-path",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := ExtractResourceIDsWithDB(nil, testCase.event,
				&topology.RouteConfig{Pattern: testCase.pattern}, agentBugResource())
			if err != nil {
				t.Fatalf("ExtractResourceIDsWithDB() error = %v", err)
			}
			if len(got) != 1 || got[0] != testCase.want {
				t.Fatalf("id = %v, want 恰好一个 %q", got, testCase.want)
			}
		})
	}
}

// TestExtractAllFromJSONRejectsPartialBatch：整批里有一条抽不出 id 就整体报错并重试，
// 宁可整批重来，也不要静悄悄少发一条事件——那正是本需求要根治的病。
func TestExtractAllFromJSONRejectsPartialBatch(t *testing.T) {
	body := `{"data":{"result":{"created":[{"id":"bug-1"},{"bug_no":"BUG-2"}]}}}`
	if _, err := extractAllFromJSON(body, "$.data.result.created[*].id"); err == nil {
		t.Fatal("整批里缺一条 id 时应当报错，不能只发出能抽到的那部分")
	}
}

func TestExtractAllFromJSONGuardsMalformedPaths(t *testing.T) {
	body := `{"data":{"result":{"created":[{"id":"bug-1"}],"id":"batch-1"}}}`
	for _, testCase := range []struct {
		name string
		path string
		want string
	}{
		{name: "只允许一个 [*]", path: "$.data.result.created[*].tags[*].id", want: "only one [*]"},
		{name: "目标不是数组", path: "$.data.result.id[*].x", want: "expected array"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := extractAllFromJSON(body, testCase.path)
			if err == nil || !strings.Contains(err.Error(), testCase.want) {
				t.Fatalf("err = %v, want 包含 %q", err, testCase.want)
			}
		})
	}
}
