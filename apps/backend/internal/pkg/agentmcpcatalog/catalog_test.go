package agentmcpcatalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const sampleCatalog = `{
  "summary": {"total_tools": 2, "read_tools": 1, "write_tools": 1},
  "tools": [
    {
      "name": "codrive.requirement.list",
      "title": "需求 · 查询列表",
      "description": "按条件查询需求",
      "kind": "read",
      "requires_confirmation": false,
      "logic": "转发 backend 需求搜索",
      "input_schema": {
        "type": "object",
        "properties": {
          "space_id": {"type": "string", "description": "空间 ID"},
          "limit": {"type": "integer"}
        },
        "required": ["space_id"]
      }
    },
    {
      "name": "codrive.bug.save",
      "title": "Bug · 保存",
      "description": "新建或更新 Bug",
      "kind": "write",
      "requires_confirmation": true,
      "logic": "写入前需用户确认",
      "input_schema": {"type": "object", "properties": {"title": {"type": "string"}}}
    }
  ]
}`

func newStub(t *testing.T, status int, body string) (*httptest.Server, *int32) {
	t.Helper()
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		if r.URL.Path != "/agent-mcp/catalog/tools" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server, &calls
}

func TestLoadFlattensInputSchema(t *testing.T) {
	server, _ := newStub(t, http.StatusOK, sampleCatalog)
	tools, err := New(server.URL).Load(context.Background())
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(tools) != 2 {
		t.Fatalf("tools=%d", len(tools))
	}
	first := tools[0]
	if first.Name != "codrive.requirement.list" || first.Kind != "read" || first.RequiresConfirmation {
		t.Fatalf("unexpected tool %+v", first)
	}
	if len(first.Inputs) != 2 {
		t.Fatalf("inputs=%+v", first.Inputs)
	}
	// 必填参数排前面，其余按名称排序，避免 map 随机顺序让页面每次刷新都跳。
	if first.Inputs[0].Name != "space_id" || !first.Inputs[0].Required || first.Inputs[0].Type != "string" {
		t.Fatalf("first input=%+v", first.Inputs[0])
	}
	if first.Inputs[0].Description != "空间 ID" {
		t.Fatalf("description lost: %+v", first.Inputs[0])
	}
	if first.Inputs[1].Name != "limit" || first.Inputs[1].Required {
		t.Fatalf("second input=%+v", first.Inputs[1])
	}
	if !tools[1].RequiresConfirmation || tools[1].Kind != "write" {
		t.Fatalf("write tool=%+v", tools[1])
	}
}

func TestLoadCachesWithinTTL(t *testing.T) {
	server, calls := newStub(t, http.StatusOK, sampleCatalog)
	client := New(server.URL)
	for i := 0; i < 3; i++ {
		if _, err := client.Load(context.Background()); err != nil {
			t.Fatalf("load %d: %v", i, err)
		}
	}
	if got := *calls; got != 1 {
		t.Fatalf("upstream calls=%d, want 1 (cached)", got)
	}
}

func TestLoadRefreshesAfterTTL(t *testing.T) {
	server, calls := newStub(t, http.StatusOK, sampleCatalog)
	client := New(server.URL)
	now := time.Now()
	client.now = func() time.Time { return now }
	if _, err := client.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * cacheTTL)
	if _, err := client.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := *calls; got != 2 {
		t.Fatalf("upstream calls=%d, want 2 after TTL", got)
	}
}

func TestLoadFailsOnUpstreamError(t *testing.T) {
	server, _ := newStub(t, http.StatusBadGateway, `{}`)
	if _, err := New(server.URL).Load(context.Background()); err == nil {
		t.Fatal("expected error on upstream 502")
	}
}

func TestLoadFailsOnInvalidPayload(t *testing.T) {
	server, _ := newStub(t, http.StatusOK, `not-json`)
	if _, err := New(server.URL).Load(context.Background()); err == nil {
		t.Fatal("expected error on invalid payload")
	}
}

// 上游返回空目录时不能当成"成功但没有工具"缓存下来，否则页面会长期显示 0。
func TestLoadFailsOnEmptyCatalog(t *testing.T) {
	server, _ := newStub(t, http.StatusOK, `{"tools": []}`)
	if _, err := New(server.URL).Load(context.Background()); err == nil {
		t.Fatal("expected error on empty catalog")
	}
}

// 工具 Schema 由 Zod 生成，重复参数写成同文档 $ref；不跟一层类型就会全变成 any。
func TestLoadResolvesSchemaRefs(t *testing.T) {
	body := `{"tools":[{"name":"codrive.requirement.list","kind":"read","input_schema":{
		"type":"object",
		"properties":{
			"space_id":{"type":"string","description":"空间 ID"},
			"project_id":{"$ref":"#/properties/space_id"},
			"self_ref":{"$ref":"#/properties/self_ref"},
			"scoped":{"$ref":"#/properties/space_id","description":"限定项目"}
		}}}]}`
	server, _ := newStub(t, http.StatusOK, body)
	tools, err := New(server.URL).Load(context.Background())
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	byName := map[string]struct {
		Type        string
		Description string
	}{}
	for _, input := range tools[0].Inputs {
		byName[input.Name] = struct {
			Type        string
			Description string
		}{input.Type, input.Description}
	}
	// 只继承类型：被引用参数的说明是另一个参数的语义，挂过来会误导。
	if got := byName["project_id"]; got.Type != "string" || got.Description != "" {
		t.Fatalf("project_id=%+v, want type from $ref and no inherited description", got)
	}
	if got := byName["scoped"]; got.Type != "string" || got.Description != "限定项目" {
		t.Fatalf("scoped=%+v, own description must win", got)
	}
	if got := byName["self_ref"]; got.Type != "any" {
		t.Fatalf("self reference must not loop: %+v", got)
	}
}
