package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/local-gateway/internal/logger"
	"gateai_aicp/apps/local-gateway/pkg/types"
)

const (
	maxDepth  = 3
	defaultLimit = 1000
)

// FSHandler 文件系统浏览 handler。
type FSHandler struct{}

// HandleList 处理 POST /api/fs/ls 请求。
func (h *FSHandler) HandleList(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	var req types.FSListRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		logger.Warn(r.Context(), "[fs/ls] 请求体解析失败 | error=%v", err)
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusBadRequest,
			Message: "请求体解析失败：" + err.Error(),
		})
		return
	}

	if req.Path == "" {
		logger.Warn(r.Context(), "[fs/ls] 参数校验失败：path 为空")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusBadRequest,
			Message: "path 参数必填",
		})
		return
	}

	// 展开 ~ 为用户家目录
	path := req.Path
	if strings.HasPrefix(path, "~") {
		home, err := os.UserHomeDir()
		if err != nil {
			logger.Error(r.Context(), "[fs/ls] 获取用户家目录失败 | error=%v", err)
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(types.APIError{
				Code:    http.StatusBadRequest,
				Message: "无法解析用户家目录",
			})
			return
		}
		if path == "~" {
			path = home
		} else if strings.HasPrefix(path, "~/") {
			path = filepath.Join(home, path[2:])
		}
	}

	// 路径规范化与穿越防护
	cleanPath := filepath.Clean(path)
	if strings.Contains(cleanPath, "..") {
		logger.Warn(r.Context(), "[fs/ls] 拒绝路径穿越 | path=%s", req.Path)
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusBadRequest,
			Message: "非法路径",
		})
		return
	}

	depth := req.Depth
	if depth <= 0 {
		depth = 1
	}
	if depth > maxDepth {
		depth = maxDepth
	}

	limit := req.Limit
	if limit <= 0 {
		limit = defaultLimit
	}

	logger.Info(r.Context(), "[fs/ls] 请求目录列表 | path=%s depth=%d sort=%s limit=%d all=%v",
		req.Path, depth, req.Sort, limit, req.All)

	children, err := h.listDir(cleanPath, depth, req.Sort, limit, req.All)
	if err != nil {
		h.handleError(w, r.Context(), err, req.Path)
		return
	}

	resp := types.FSListData{
		CWD:      cleanPath,
		Count:    len(children),
		Children: children,
	}

	json.NewEncoder(w).Encode(types.APIResp{
		Code:    http.StatusOK,
		Message: "success",
		Data:    resp,
	})
}

// listDir 递归读取目录内容。
func (h *FSHandler) listDir(dirPath string, depth int, sortField string, limit int, showAll bool) ([]*types.FSEntry, error) {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return nil, err
	}

	var items []*types.FSEntry
	for _, entry := range entries {
		// 过滤隐藏文件
		if !showAll && strings.HasPrefix(entry.Name(), ".") {
			continue
		}

		info, err := entry.Info()
		if err != nil {
			continue
		}

		fullPath := filepath.Join(dirPath, entry.Name())
		item := &types.FSEntry{
			Name:  entry.Name(),
			MTime: info.ModTime().UTC().Format(time.RFC3339),
			Mode:  formatMode(info.Mode()),
			Path:  fullPath,
		}

		if entry.Type().IsRegular() {
			item.Type = "file"
		} else if entry.Type().IsDir() {
			item.Type = "dir"
		} else if entry.Type()&os.ModeSymlink != 0 {
			item.Type = "symlink"
			target, _ := os.Readlink(fullPath)
			item.Target = target
		}

		// 递归子目录
		if entry.IsDir() && depth > 1 {
			children, err := h.listDir(fullPath, depth-1, sortField, limit, showAll)
			if err == nil {
				item.Children = children
			}
		}

		items = append(items, item)
	}

	// 排序
	sortEntries(items, sortField)

	// 限制数量
	if len(items) > limit {
		items = items[:limit]
	}

	return items, nil
}

// sortEntries 按指定字段排序，目录始终优先。
func sortEntries(items []*types.FSEntry, field string) {
	sort.SliceStable(items, func(i, j int) bool {
		// 目录优先
		if items[i].Type == "dir" && items[j].Type != "dir" {
			return true
		}
		if items[i].Type != "dir" && items[j].Type == "dir" {
			return false
		}

		switch field {
		case "time":
			ti, _ := time.Parse(time.RFC3339, items[i].MTime)
			tj, _ := time.Parse(time.RFC3339, items[j].MTime)
			return ti.After(tj)
		case "type":
			return items[i].Type < items[j].Type
		case "name":
			fallthrough
		default:
			return items[i].Name < items[j].Name
		}
	})
}

// formatMode 将 os.FileMode 格式化为 ls -l 风格的权限字符串。
func formatMode(mode os.FileMode) string {
	var b strings.Builder

	switch {
	case mode.IsDir():
		b.WriteByte('d')
	case mode&os.ModeSymlink != 0:
		b.WriteByte('l')
	default:
		b.WriteByte('-')
	}

	for _, perm := range []struct {
		bit   os.FileMode
		chars string
	}{
		{0400, "r"}, {0200, "w"}, {0100, "x"},
		{0040, "r"}, {0020, "w"}, {0010, "x"},
		{0004, "r"}, {0002, "w"}, {0001, "x"},
	} {
		if mode&perm.bit != 0 {
			b.WriteString(perm.chars)
		} else {
			b.WriteByte('-')
		}
	}

	return b.String()
}

// handleError 根据错误类型返回合适的 HTTP 响应。
func (h *FSHandler) handleError(w http.ResponseWriter, ctx context.Context, err error, path string) {
	if os.IsNotExist(err) {
		logger.Warn(ctx, "[fs/ls] 目录不存在 | path=%s", path)
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusNotFound,
			Message: "目录不存在：" + path,
		})
		return
	}

	if os.IsPermission(err) {
		logger.Warn(ctx, "[fs/ls] 权限不足 | path=%s", path)
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusForbidden,
			Message: "无权限访问：" + path,
		})
		return
	}

	logger.Error(ctx, "[fs/ls] 未知错误 | path=%s error=%v", path, err)
	w.WriteHeader(http.StatusInternalServerError)
	json.NewEncoder(w).Encode(types.APIError{
		Code:    http.StatusInternalServerError,
		Message: "内部错误",
	})
}
