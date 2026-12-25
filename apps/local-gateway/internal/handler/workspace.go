package handler

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"gateai_aicp/apps/local-gateway/internal/logger"
	"gateai_aicp/apps/local-gateway/pkg/types"
)

// WorkspaceHandler 处理 GET/POST /api/workspace 请求。
// 工作目录按卡片 ID 索引，持久化到 ~/.shiphelm-gateway/workspace.json。
type WorkspaceHandler struct {
	mu sync.Mutex
}

func (h *WorkspaceHandler) storeFile() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".shiphelm-gateway", "workspace.json")
}

func (h *WorkspaceHandler) load() (map[string]string, error) {
	data, err := os.ReadFile(h.storeFile())
	if os.IsNotExist(err) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	var m map[string]string
	if err := json.Unmarshal(data, &m); err != nil {
		return map[string]string{}, nil
	}
	return m, nil
}

func (h *WorkspaceHandler) save(m map[string]string) error {
	path := h.storeFile()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// HandleGet 处理 GET /api/workspace?card_id=xxx
func (h *WorkspaceHandler) HandleGet(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	cardID := r.URL.Query().Get("card_id")
	if cardID == "" {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(types.APIError{Code: http.StatusBadRequest, Message: "card_id 参数必填"})
		return
	}

	h.mu.Lock()
	m, err := h.load()
	h.mu.Unlock()

	if err != nil {
		logger.Error(r.Context(), "[workspace] 读取失败 | error=%v", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(types.APIError{Code: 500, Message: "读取工作目录失败"})
		return
	}

	json.NewEncoder(w).Encode(types.APIResp{
		Code:    http.StatusOK,
		Message: "success",
		Data:    types.WorkspaceData{CardID: cardID, WorkingDir: m[cardID]},
	})
}

// HandleSet 处理 POST /api/workspace
func (h *WorkspaceHandler) HandleSet(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	var req types.WorkspaceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(types.APIError{Code: http.StatusBadRequest, Message: "请求体解析失败"})
		return
	}
	if req.CardID == "" {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(types.APIError{Code: http.StatusBadRequest, Message: "card_id 必填"})
		return
	}

	h.mu.Lock()
	m, err := h.load()
	if err == nil {
		if req.WorkingDir == "" {
			delete(m, req.CardID)
		} else {
			m[req.CardID] = req.WorkingDir
		}
		err = h.save(m)
	}
	h.mu.Unlock()

	if err != nil {
		logger.Error(r.Context(), "[workspace] 写入失败 | error=%v", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(types.APIError{Code: 500, Message: "保存工作目录失败"})
		return
	}

	logger.Info(r.Context(), "[workspace] 已保存工作目录 | card_id=%s working_dir=%s", req.CardID, req.WorkingDir)
	json.NewEncoder(w).Encode(types.APIResp{
		Code:    http.StatusOK,
		Message: "success",
		Data:    types.WorkspaceData{CardID: req.CardID, WorkingDir: req.WorkingDir},
	})
}
