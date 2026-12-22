package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/svc"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"github.com/google/uuid"
)

func WorkflowToolConfigHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if s == nil || s.GatewayDevices == nil || s.DefaultDB == nil {
			http.Error(w, "workflow unavailable", 503)
			return
		}
		device, err := s.GatewayDevices.Authenticate(r.Context(), strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if err != nil || device.Revoked {
			http.Error(w, "unauthorized", 401)
			return
		}
		var input struct {
			RunID string `json:"runId"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil || uuid.Validate(input.RunID) != nil {
			http.Error(w, "invalid run", 400)
			return
		}
		_, err = we.CheckArtifactToolRun(s.DefaultDB.WithContext(r.Context()), input.RunID, device.ID, device.UserID)
		if errors.Is(err, we.ErrArtifactToolNotRequired) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if err != nil {
			http.Error(w, "run unavailable", 403)
			return
		}
		token, err := s.GatewayDevices.IssueWorkflowToolToken(device, input.RunID)
		if err != nil {
			http.Error(w, "credential unavailable", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"token": token})
	}
}
func WorkflowArtifactMCPHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if s == nil || s.GatewayDevices == nil || s.DefaultDB == nil {
			http.Error(w, "workflow unavailable", 503)
			return
		}
		claims, err := s.GatewayDevices.ParseWorkflowToolToken(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if err != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		var count int64
		if err = s.DefaultDB.WithContext(r.Context()).Table("local_gateway_devices").Where("id=? AND user_id=? AND revoked_at IS NULL", claims.GatewayID, claims.Subject).Count(&count).Error; err != nil || count != 1 {
			http.Error(w, "unauthorized", 401)
			return
		}
		node, err := we.CheckArtifactToolRun(s.DefaultDB.WithContext(r.Context()), claims.RunID, claims.GatewayID, claims.Subject)
		if err != nil {
			http.Error(w, "run unavailable", 403)
			return
		}
		serveArtifactMCP(w, r, node, func(ctx context.Context, raw json.RawMessage) (we.ArtifactToolReceipt, error) {
			return we.RegisterArtifact(ctx, s.DefaultDB, claims.RunID, claims.GatewayID, claims.Subject, raw)
		})
	}
}

// Stateless Streamable HTTP MCP. Credentials, task scope and retry state never
// come from tool arguments; business writes remain in workflowexecution.
func serveArtifactMCP(w http.ResponseWriter, r *http.Request, node we.Node, register func(context.Context, json.RawMessage) (we.ArtifactToolReceipt, error)) {
	var request struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Method  string          `json:"method"`
		Params  json.RawMessage `json:"params"`
	}
	w.Header().Set("Content-Type", "application/json")
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 300*1024)).Decode(&request) != nil || request.JSONRPC != "2.0" {
		http.Error(w, "invalid JSON-RPC", 400)
		return
	}
	if len(request.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	reply := func(value any) {
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": value})
	}
	rpcError := func(code int, message string) {
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": map[string]any{"code": code, "message": message}})
	}
	switch request.Method {
	case "initialize":
		reply(map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "workflow-artifacts", "version": "1.0.0"}})
	case "ping":
		reply(map[string]any{})
	case "tools/list":
		ids := []string{}
		for _, d := range node.Outputs {
			if d.Type != "FORM" {
				ids = append(ids, d.ID)
			}
		}
		declarations, _ := json.Marshal(node.Outputs)
		reply(map[string]any{"tools": []any{map[string]any{
			"name":        "platform.register_artifact",
			"description": "登记当前节点的一项完整产物，文件/链接用 materials，JSON 用 data。无需填写任务、节点或版本。每项失败后最多修复两次；成功项不要重复提交。本工具不确认步骤。当前声明：" + string(declarations),
			"inputSchema": map[string]any{"type": "object", "required": []string{"outputId", "type"}, "properties": map[string]any{
				"outputId":  map[string]any{"type": "string", "enum": ids},
				"type":      map[string]any{"type": "string", "enum": []string{"FILE", "JSON", "MARKDOWN", "HTML", "TEXT"}},
				"title":     map[string]any{"type": "string"},
				"materials": map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
				"data":      map[string]any{"type": "object"},
			}, "additionalProperties": false},
		}}})
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(request.Params, &params) != nil || params.Name != "platform.register_artifact" {
			rpcError(-32602, "unknown tool")
			return
		}
		receipt, err := register(r.Context(), params.Arguments)
		if err != nil {
			receipt.Message = "登记暂不可用，请核对执行状态；未收到成功回执不能宣称保存成功"
		}
		data, _ := json.Marshal(receipt)
		reply(map[string]any{"isError": err != nil || !receipt.Saved, "content": []any{map[string]string{"type": "text", "text": string(data)}}})
	default:
		rpcError(-32601, "method not found")
	}
}
