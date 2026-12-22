package larkopenapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// ReadApplicationDocumentText resolves Wiki nodes and reads text as the configured Lark application.
func (c *Client) ReadApplicationDocumentText(ctx context.Context, kind, token string) (string, error) {
	if c == nil || !c.Ready() || strings.TrimSpace(token) == "" {
		return "", fmt.Errorf("Lark application document reader unavailable")
	}
	accessToken, err := c.ensureToken(ctx)
	if err != nil {
		return "", fmt.Errorf("Lark application document authorization failed: %w", err)
	}
	if kind == "wiki" {
		var result struct {
			Node struct {
				Token string `json:"obj_token"`
				Kind  string `json:"obj_type"`
			} `json:"node"`
		}
		if err := c.getApplicationDocumentJSON(ctx, accessToken, "/open-apis/wiki/v2/spaces/get_node?"+url.Values{"token": {token}}.Encode(), &result); err != nil {
			return "", err
		}
		kind, token = result.Node.Kind, result.Node.Token
	}
	if token == "" || strings.ContainsAny(token, "/\\?#") {
		return "", fmt.Errorf("invalid Lark document identity")
	}
	var path string
	switch kind {
	case "docx":
		var markdown struct {
			Content string `json:"content"`
		}
		query := url.Values{"doc_token": {token}, "doc_type": {"docx"}, "content_type": {"markdown"}}
		if err := c.getApplicationDocumentJSON(ctx, accessToken, "/open-apis/docs/v1/content?"+query.Encode(), &markdown); err == nil && strings.TrimSpace(markdown.Content) != "" {
			return stakeholderTableText(markdown.Content), nil
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		// Older app configurations can read raw content without Markdown export scope.
		path = "/open-apis/docx/v1/documents/" + url.PathEscape(token) + "/raw_content"
	case "doc", "docs":
		path = "/open-apis/doc/v2/" + url.PathEscape(token) + "/raw_content"
	default:
		return "", fmt.Errorf("unsupported Lark document type")
	}
	var result struct {
		Content string `json:"content"`
	}
	if err := c.getApplicationDocumentJSON(ctx, accessToken, path, &result); err != nil {
		return "", err
	}
	return result.Content, nil
}

func (c *Client) getApplicationDocumentJSON(ctx context.Context, accessToken, path string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.cfg.BaseURL, "/")+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(accessToken))
	client := *c.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("Lark document request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Lark document HTTP %d", resp.StatusCode)
	}
	const maxResponse = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(raw) > maxResponse {
		return fmt.Errorf("Lark document response unreadable or too large")
	}
	var envelope struct {
		Code *int            `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.Code == nil || *envelope.Code != 0 || len(envelope.Data) == 0 {
		return fmt.Errorf("Lark document access or response failed")
	}
	return json.Unmarshal(envelope.Data, dst)
}
