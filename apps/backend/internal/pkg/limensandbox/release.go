// Package limensandbox owns Codrive's business-side Sandbox cleanup.
// Limen prewarms expert Pods but leaves them to its idle reaper. Business callers
// must release their session after consuming all results (including artifact files).
package limensandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
)

// Session must match the identity sent to Limen, not the Codrive space or Lark
// chat ID. Limen uses default for an absent X-Gate-Account-Id.
type Session struct {
	AccountID string `json:"account_id"`
	UserID    string `json:"user_id"`
	ThreadID  string `json:"thread_id"`
}

// Eligible limits cleanup to Codrive-owned experts with verified run boundaries.
// 其他专家接入时复用 Release：在业务调用结束且文件下载完成后调用，
// 补齐最终出口测试再扩展此白名单，不要在提示词里依赖模型自觉回收。
// 这项业务侧兜底不可因 Limen 已有 normal Pod 回收而移除：expert Pod 会被跳过。
func Eligible(expert string) bool {
	switch expert {
	case "codrive_abee", "codrive_abee_daily_summary", "codrive_abee_daily_verify", "codrive_req_check",
		"codrive_abee_todo_extract", "codrive_abee_todo_review",
		"codrive_abee_todo_extract_text", "codrive_abee_todo_review_text",
		"codrive_abee_lark_todo_query", "codrive_abee_daily_ordinary_summary", "codrive_abee_daily_editor":
		return true
	default:
		return false
	}
}

// Release is best effort: callers must not replace their business result with
// its error. Never use force=true: disconnected runs may still execute remotely.
// A cancelled caller needs a separate bounded cleanup context. No retries on 409;
// the platform idle reaper remains the fallback for busy or unavailable sessions.
// baseURL is Limen.SandboxBaseURL from each environment's Nacos, never Limen.BaseURL.
func Release(ctx context.Context, baseURL, expert string, session Session) error {
	if strings.TrimSpace(baseURL) == "" || !Eligible(expert) || strings.TrimSpace(session.UserID) == "" || strings.TrimSpace(session.ThreadID) == "" {
		return nil
	}
	if session.AccountID == "" {
		session.AccountID = "default"
	}
	// Sandbox 的 Foreground 删除最多等待 30 秒，客户端留出响应余量。
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 35*time.Second)
	defer cancel()
	body, _ := json.Marshal(struct {
		Session Session `json:"session"`
		Force   bool    `json:"force"`
	}{session, false})
	req, err := http.NewRequestWithContext(cleanupCtx, http.MethodDelete, strings.TrimRight(baseURL, "/")+"/limen/sandbox/v1/k8s/session/pod", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("invalid Sandbox URL")
	}
	req.Header.Set("Content-Type", "application/json")
	// Sandbox is a separate service: never forward Codrive user credentials or
	// Limen business tokens to it. Its documented K8s route has no auth middleware.
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("Sandbox cleanup transport failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Sandbox cleanup HTTP %d", response.StatusCode)
	}
	var result struct {
		Code *int `json:"code"`
		Data struct {
			Status string `json:"status"`
			Reason string `json:"reason"`
		} `json:"data"`
	}
	if json.NewDecoder(response.Body).Decode(&result) != nil || result.Code == nil {
		return fmt.Errorf("invalid Sandbox cleanup response")
	}
	if *result.Code != 0 {
		return fmt.Errorf("Sandbox cleanup code %d", *result.Code)
	}
	logx.WithContext(ctx).Infof("[limen-sandbox] released expert=%s thread=%s code=%d", expert, session.ThreadID, *result.Code)
	return nil
}

// ReleaseAndLog keeps cleanup failures observable without changing the run result.
func ReleaseAndLog(ctx context.Context, baseURL, expert string, session Session) {
	if err := Release(ctx, baseURL, expert, session); err != nil {
		logx.WithContext(ctx).Errorf("[limen-sandbox] release failed expert=%s thread=%s error=%s", expert, session.ThreadID, err)
	}
}
