package larkopenapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"
)

// GetWikiNodeParams 对应飞书「获取节点信息」。
// 文档：https://open.larksuite.com/document/server-docs/docs/wiki-v2/space-node/get_node
type GetWikiNodeParams struct {
	Token string // 文档的 wiki token，例如 wikcn...
}

// WikiNode 是知识库节点投影。
type WikiNode struct {
	SpaceID         string `json:"space_id"`
	NodeToken       string `json:"node_token"`
	ObjToken        string `json:"obj_token"`
	ObjType         string `json:"obj_type"`
	ParentNodeToken string `json:"parent_node_token,omitempty"`
	NodeType        string `json:"node_type,omitempty"`
	OriginNodeToken string `json:"origin_node_token,omitempty"`
	OriginSpaceID   string `json:"origin_space_id,omitempty"`
	HasChild        bool   `json:"has_child"`
	Title           string `json:"title,omitempty"`
	ObjCreateTime   string `json:"obj_create_time,omitempty"`
	ObjEditTime     string `json:"obj_edit_time,omitempty"`
	NodeCreateTime  string `json:"node_create_time,omitempty"`
	Creator         string `json:"creator,omitempty"`
	Owner           string `json:"owner,omitempty"`
}

// GetWikiNodeResult 获取节点信息结果。
type GetWikiNodeResult struct {
	Node WikiNode
}

// GetWikiNode 获取知识库节点信息（含 obj_token / obj_type，用于解析 wiki URL 指向的真实文档）。
// 需要应用具备 wiki:wiki 或 wiki:wiki:readonly，且对节点有阅读权限。
func (c *Client) GetWikiNode(ctx context.Context, params GetWikiNodeParams) (*GetWikiNodeResult, error) {
	if !c.Ready() {
		return nil, fmt.Errorf("lark open api client not ready")
	}
	tokenParam := strings.TrimSpace(params.Token)
	if tokenParam == "" {
		return nil, fmt.Errorf("token is required")
	}

	accessToken, err := c.ensureToken(ctx)
	if err != nil {
		return nil, fmt.Errorf("get tenant_access_token: %w", err)
	}

	query := url.Values{}
	query.Set("token", tokenParam)
	reqURL := fmt.Sprintf("%s/open-apis/wiki/v2/spaces/get_node?%s",
		strings.TrimRight(c.cfg.BaseURL, "/"),
		query.Encode(),
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("lark get wiki node request: %w", &larkTransportError{cause: err})
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("lark get wiki node read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		var failure struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
		}
		if json.Unmarshal(body, &failure) == nil && failure.Code != 0 {
			return nil, fmt.Errorf("lark get wiki node status=%d code=%d reason=%s", resp.StatusCode, failure.Code, classifyWikiNodeError(failure.Msg))
		}
		return nil, fmt.Errorf("lark get wiki node status=%d", resp.StatusCode)
	}

	var result struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Node WikiNode `json:"node"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("lark get wiki node unmarshal: %w", err)
	}
	if result.Code != 0 {
		reason := classifyWikiNodeError(result.Msg)
		logx.WithContext(ctx).Errorf("[larkopenapi] get wiki node code=%d reason=%s", result.Code, reason)
		return nil, fmt.Errorf("lark get wiki node code=%d reason=%s", result.Code, reason)
	}

	return &GetWikiNodeResult{Node: result.Data.Node}, nil
}

// classifyWikiNodeError uses the upstream message only inside the backend and
// returns a safe category. The original message and wiki token never leave the
// Lark client boundary.
func classifyWikiNodeError(message string) string {
	message = strings.ToLower(message)
	switch {
	case strings.Contains(message, "permission"), strings.Contains(message, "access denied"),
		strings.Contains(message, "tenant needs read"):
		return "permission_denied"
	case strings.Contains(message, "not found"), strings.Contains(message, "does not exist"),
		strings.Contains(message, "deleted"), strings.Contains(message, "token not found"),
		strings.Contains(message, "不存在"), strings.Contains(message, "已删除"):
		return "not_found"
	case strings.Contains(message, "timeout"), strings.Contains(message, "deadline exceeded"),
		strings.Contains(message, "etimedout"):
		return "timeout"
	default:
		return "upstream_error"
	}
}
