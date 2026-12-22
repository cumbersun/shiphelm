package larkopenapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"
)

// ListDocumentBlocksParams 对应飞书「获取文档所有块」查询参数。
// 文档：https://open.larksuite.com/document/server-docs/docs/docs/docx-v1/document/list
type ListDocumentBlocksParams struct {
	DocumentID         string
	PageSize           int
	PageToken          string
	DocumentRevisionID int // -1 表示最新版本
	UserIDType         string
}

// DocumentBlock 是 Agent / 平台侧使用的块投影：保留结构与可读正文，去掉样式树。
type DocumentBlock struct {
	BlockID   string   `json:"block_id"`
	ParentID  string   `json:"parent_id,omitempty"`
	Children  []string `json:"children,omitempty"`
	BlockType int      `json:"block_type"`
	Text      string   `json:"text,omitempty"`
}

// ListDocumentBlocksResult 是单页块列表结果。
type ListDocumentBlocksResult struct {
	Items     []DocumentBlock
	PageToken string
	HasMore   bool
}

const (
	defaultDocumentBlocksPageSize = 100
	maxDocumentBlocksPageSize     = 500
)

// ListDocumentBlocks 分页拉取新版文档（docx）的全部块。
// 需要应用具备 docx:document 或 docx:document:readonly，且文档对 tenant_access_token 可见。
func (c *Client) ListDocumentBlocks(ctx context.Context, params ListDocumentBlocksParams) (*ListDocumentBlocksResult, error) {
	if !c.Ready() {
		return nil, fmt.Errorf("lark open api client not ready")
	}
	documentID := strings.TrimSpace(params.DocumentID)
	if documentID == "" {
		return nil, fmt.Errorf("document_id is required")
	}

	token, err := c.ensureToken(ctx)
	if err != nil {
		return nil, fmt.Errorf("get tenant_access_token: %w", err)
	}

	pageSize := params.PageSize
	if pageSize <= 0 {
		pageSize = defaultDocumentBlocksPageSize
	}
	if pageSize > maxDocumentBlocksPageSize {
		pageSize = maxDocumentBlocksPageSize
	}
	revisionID := params.DocumentRevisionID
	// 0 是 Go 零值，按飞书默认语义视为最新版本（-1）。
	if revisionID == 0 || revisionID < -1 {
		revisionID = -1
	}
	userIDType := strings.TrimSpace(params.UserIDType)
	if userIDType == "" {
		userIDType = c.cfg.DefaultUserIDType
	}

	query := url.Values{}
	query.Set("page_size", strconv.Itoa(pageSize))
	query.Set("document_revision_id", strconv.Itoa(revisionID))
	query.Set("user_id_type", userIDType)
	if pageToken := strings.TrimSpace(params.PageToken); pageToken != "" {
		query.Set("page_token", pageToken)
	}

	reqURL := fmt.Sprintf("%s/open-apis/docx/v1/documents/%s/blocks?%s",
		strings.TrimRight(c.cfg.BaseURL, "/"),
		url.PathEscape(documentID),
		query.Encode(),
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("lark list document blocks request: %w", &larkTransportError{cause: err})
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("lark list document blocks read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("lark list document blocks status=%d", resp.StatusCode)
	}

	var result struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Items     []json.RawMessage `json:"items"`
			PageToken string            `json:"page_token"`
			HasMore   bool              `json:"has_more"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("lark list document blocks unmarshal: %w", err)
	}
	if result.Code != 0 {
		logx.WithContext(ctx).Errorf("[larkopenapi] list document blocks code=%d document_id=%s",
			result.Code, documentID)
		return nil, fmt.Errorf("lark list document blocks code=%d", result.Code)
	}

	items := make([]DocumentBlock, 0, len(result.Data.Items))
	for _, raw := range result.Data.Items {
		block, err := projectDocumentBlock(raw)
		if err != nil {
			return nil, fmt.Errorf("lark list document blocks project item: %w", err)
		}
		items = append(items, block)
	}
	return &ListDocumentBlocksResult{
		Items:     items,
		PageToken: result.Data.PageToken,
		HasMore:   result.Data.HasMore,
	}, nil
}

func projectDocumentBlock(raw json.RawMessage) (DocumentBlock, error) {
	var envelope struct {
		BlockID   string   `json:"block_id"`
		ParentID  string   `json:"parent_id"`
		Children  []string `json:"children"`
		BlockType int      `json:"block_type"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return DocumentBlock{}, err
	}
	var asMap map[string]json.RawMessage
	_ = json.Unmarshal(raw, &asMap)
	return DocumentBlock{
		BlockID:   envelope.BlockID,
		ParentID:  envelope.ParentID,
		Children:  envelope.Children,
		BlockType: envelope.BlockType,
		Text:      extractBlockPlainText(asMap),
	}, nil
}

// extractBlockPlainText 从块载荷里抽出可读文本（text_run / equation / mention title），
// 忽略样式与嵌套控件，避免把完整飞书响应树塞进 Agent 上下文。
func extractBlockPlainText(asMap map[string]json.RawMessage) string {
	if len(asMap) == 0 {
		return ""
	}
	var parts []string
	var walk func(node any)
	walk = func(node any) {
		switch typed := node.(type) {
		case map[string]any:
			if run, ok := typed["text_run"].(map[string]any); ok {
				if content, ok := run["content"].(string); ok {
					if trimmed := strings.TrimSpace(content); trimmed != "" {
						parts = append(parts, trimmed)
					}
				}
			}
			if eq, ok := typed["equation"].(map[string]any); ok {
				if content, ok := eq["content"].(string); ok {
					if trimmed := strings.TrimSpace(content); trimmed != "" {
						parts = append(parts, trimmed)
					}
				}
			}
			if mention, ok := typed["mention_doc"].(map[string]any); ok {
				if title, ok := mention["title"].(string); ok {
					if trimmed := strings.TrimSpace(title); trimmed != "" {
						parts = append(parts, trimmed)
					}
				}
			}
			for key, value := range typed {
				switch key {
				case "block_id", "parent_id", "children", "block_type",
					"text_element_style", "style", "comment_ids":
					continue
				default:
					walk(value)
				}
			}
		case []any:
			for _, item := range typed {
				walk(item)
			}
		}
	}

	for key, raw := range asMap {
		switch key {
		case "block_id", "parent_id", "children", "block_type":
			continue
		default:
			var value any
			if err := json.Unmarshal(raw, &value); err != nil {
				continue
			}
			walk(value)
		}
	}
	return strings.Join(parts, " ")
}

// GetDocxBlockText returns concatenated text_run content for a docx block (user_access_token).
func (c *Client) GetDocxBlockText(ctx context.Context, userAccessToken, documentID, blockID string) (string, error) {
	userAccessToken = strings.TrimSpace(userAccessToken)
	documentID = strings.TrimSpace(documentID)
	blockID = strings.TrimSpace(blockID)
	if userAccessToken == "" || documentID == "" || blockID == "" {
		return "", fmt.Errorf("document_id, block_id and user token are required")
	}
	reqURL := fmt.Sprintf("%s/open-apis/docx/v1/documents/%s/blocks/%s",
		strings.TrimRight(c.cfg.BaseURL, "/"), url.PathEscape(documentID), url.PathEscape(blockID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+userAccessToken)
	resp, err := c.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("lark get block http: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	var result struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("lark get block decode: %w", err)
	}
	if result.Code != 0 {
		return "", fmt.Errorf("lark get block code=%d msg=%s", result.Code, result.Msg)
	}
	return extractDocxBlockText(result.Data), nil
}

// PatchDocxBlockText replaces a block's text elements with a single text_run (user_access_token).
func (c *Client) PatchDocxBlockText(ctx context.Context, userAccessToken, documentID, blockID, text string) error {
	userAccessToken = strings.TrimSpace(userAccessToken)
	documentID = strings.TrimSpace(documentID)
	blockID = strings.TrimSpace(blockID)
	if userAccessToken == "" || documentID == "" || blockID == "" {
		return fmt.Errorf("document_id, block_id and user token are required")
	}
	payload := map[string]any{
		"update_text_elements": map[string]any{
			"elements": []any{
				map[string]any{
					"text_run": map[string]any{"content": text},
				},
			},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	reqURL := fmt.Sprintf("%s/open-apis/docx/v1/documents/%s/blocks/%s",
		strings.TrimRight(c.cfg.BaseURL, "/"), url.PathEscape(documentID), url.PathEscape(blockID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, reqURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+userAccessToken)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("lark patch block http: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	var result struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return fmt.Errorf("lark patch block decode: %w body=%s", err, string(respBody))
	}
	if result.Code != 0 {
		return fmt.Errorf("lark patch block code=%d msg=%s", result.Code, result.Msg)
	}
	return nil
}

func extractDocxBlockText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var wrapper struct {
		Block json.RawMessage `json:"block"`
	}
	_ = json.Unmarshal(raw, &wrapper)
	target := raw
	if len(wrapper.Block) > 0 {
		target = wrapper.Block
	}
	var collected []string
	var walk func(node any)
	walk = func(node any) {
		switch typed := node.(type) {
		case map[string]any:
			if textRun, ok := typed["text_run"].(map[string]any); ok {
				if content, ok := textRun["content"].(string); ok && content != "" {
					collected = append(collected, content)
				}
			}
			for _, value := range typed {
				walk(value)
			}
		case []any:
			for _, item := range typed {
				walk(item)
			}
		}
	}
	var decoded any
	if err := json.Unmarshal(target, &decoded); err != nil {
		return ""
	}
	walk(decoded)
	return strings.Join(collected, "")
}
