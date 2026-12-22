package handler

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	we "gateai_aicp/apps/backend/internal/workflowexecution"
)

func TestArtifactMCPProtocolAndInTurnRepair(t *testing.T) {
	calls := 0
	register := func(_ context.Context, raw json.RawMessage) (we.ArtifactToolReceipt, error) {
		calls++
		if calls == 1 {
			return we.ArtifactToolReceipt{Message: "materials 缺失", RemainingRepairs: 2}, nil
		}
		return we.ArtifactToolReceipt{Saved: true, OutputID: "doc"}, nil
	}
	node := we.Node{Outputs: []we.OutputDeclaration{{ID: "doc", Type: "FILE", Name: "任意分类"}}}
	invoke := func(body string) string {
		t.Helper()
		w := httptest.NewRecorder()
		serveArtifactMCP(w, httptest.NewRequest("POST", "/mcp", strings.NewReader(body)), node, register)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	if !strings.Contains(invoke(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`), "protocolVersion") {
		t.Fatal("initialize")
	}
	list := invoke(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if !strings.Contains(list, "platform.register_artifact") || strings.Contains(list, "历史需求") {
		t.Fatal(list)
	}
	for _, expected := range []string{`"isError":true`, `"isError":false`} {
		result := invoke(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"platform.register_artifact","arguments":{"outputId":"doc","type":"FILE"}}}`)
		if !strings.Contains(result, expected) {
			t.Fatal(result)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
	invoke(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"other"}}`)
	if calls != 2 {
		t.Fatal("unknown tool executed")
	}
}
