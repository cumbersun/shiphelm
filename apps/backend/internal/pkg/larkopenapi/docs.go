package larkopenapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type WikiSpace struct {
	SpaceID   string `json:"space_id"`
	Name      string `json:"name"`
	SpaceType string `json:"space_type"`
}

type LarkWikiNode struct {
	SpaceID    string `json:"space_id"`
	NodeToken  string `json:"node_token"`
	ObjToken   string `json:"obj_token"`
	ObjType    string `json:"obj_type"`
	HasChild   bool   `json:"has_child"`
	Title      string `json:"title"`
	ParentNode string `json:"parent_node_token"`
}

type WikiSearchHit struct {
	Token   string
	DocType string
	URL     string
}

type DocxLink struct {
	URL string `json:"url,omitempty"`
}

type DocxTextStyle struct {
	Link            *DocxLink `json:"link,omitempty"`
	Bold            bool      `json:"bold,omitempty"`
	Italic          bool      `json:"italic,omitempty"`
	Underline       bool      `json:"underline,omitempty"`
	Strikethrough   bool      `json:"strikethrough,omitempty"`
	InlineCode      bool      `json:"inline_code,omitempty"`
	TextColor       string    `json:"text_color,omitempty"`
	BackgroundColor string    `json:"background_color,omitempty"`
}

type DocxTextRun struct {
	Content string         `json:"content"`
	Style   *DocxTextStyle `json:"text_element_style,omitempty"`
}

type DocxTextElement struct {
	TextRun *DocxTextRun `json:"text_run,omitempty"`
	raw     map[string]json.RawMessage
}

func (e *DocxTextElement) UnmarshalJSON(b []byte) error {
	e.raw = map[string]json.RawMessage{}
	if err := json.Unmarshal(b, &e.raw); err != nil {
		return err
	}
	if tr, ok := e.raw["text_run"]; ok {
		var run DocxTextRun
		if err := json.Unmarshal(tr, &run); err != nil {
			return err
		}
		e.TextRun = &run
	}
	return nil
}

func (e DocxTextElement) MarshalJSON() ([]byte, error) {
	if e.TextRun == nil {
		if len(e.raw) == 0 {
			return []byte("{}"), nil
		}
		return json.Marshal(e.raw)
	}
	out := make(map[string]any, len(e.raw)+1)
	for k, v := range e.raw {
		if k == "text_run" {
			continue
		}
		out[k] = v
	}
	out["text_run"] = e.TextRun
	return json.Marshal(out)
}

type DocxBlock struct {
	BlockID  string
	Elements []DocxTextElement
}

type larkCodeResp struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
}

func (c *Client) ListWikiSpaces(ctx context.Context) ([]WikiSpace, error) {
	if !c.Ready() {
		return nil, fmt.Errorf("lark open api client not ready")
	}
	var out []WikiSpace
	pageToken := ""
	for {
		params := url.Values{}
		params.Set("page_size", "50")
		if pageToken != "" {
			params.Set("page_token", pageToken)
		}
		reqURL := fmt.Sprintf("%s/open-apis/wiki/v2/spaces?%s", strings.TrimRight(c.cfg.BaseURL, "/"), params.Encode())
		var resp struct {
			larkCodeResp
			Data struct {
				Items     []WikiSpace `json:"items"`
				PageToken string      `json:"page_token"`
				HasMore   bool        `json:"has_more"`
			} `json:"data"`
		}
		if err := c.doJSON(ctx, http.MethodGet, reqURL, nil, &resp); err != nil {
			return nil, fmt.Errorf("lark list wiki spaces: %w", err)
		}
		if resp.Code != 0 {
			return nil, fmt.Errorf("lark list wiki spaces code=%d msg=%s", resp.Code, resp.Msg)
		}
		for _, item := range resp.Data.Items {
			if !strings.EqualFold(strings.TrimSpace(item.SpaceType), "team") {
				continue
			}
			out = append(out, item)
		}
		next, ok := advancePage(pageToken, resp.Data.HasMore, resp.Data.PageToken)
		if !ok {
			break
		}
		pageToken = next
	}
	return out, nil
}

func (c *Client) ListWikiNodes(ctx context.Context, spaceID, parentNodeToken string) ([]LarkWikiNode, error) {
	if !c.Ready() {
		return nil, fmt.Errorf("lark open api client not ready")
	}
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		return nil, fmt.Errorf("lark list wiki nodes: space_id is required")
	}
	var out []LarkWikiNode
	pageToken := ""
	for {
		params := url.Values{}
		params.Set("page_size", "50")
		if parent := strings.TrimSpace(parentNodeToken); parent != "" {
			params.Set("parent_node_token", parent)
		}
		if pageToken != "" {
			params.Set("page_token", pageToken)
		}
		reqURL := fmt.Sprintf("%s/open-apis/wiki/v2/spaces/%s/nodes?%s",
			strings.TrimRight(c.cfg.BaseURL, "/"), url.PathEscape(spaceID), params.Encode())
		var resp struct {
			larkCodeResp
			Data struct {
				Items     []LarkWikiNode `json:"items"`
				PageToken string         `json:"page_token"`
				HasMore   bool           `json:"has_more"`
			} `json:"data"`
		}
		if err := c.doJSON(ctx, http.MethodGet, reqURL, nil, &resp); err != nil {
			return nil, fmt.Errorf("lark list wiki nodes: %w", err)
		}
		if resp.Code != 0 {
			return nil, fmt.Errorf("lark list wiki nodes code=%d msg=%s", resp.Code, resp.Msg)
		}
		out = append(out, resp.Data.Items...)
		next, ok := advancePage(pageToken, resp.Data.HasMore, resp.Data.PageToken)
		if !ok {
			break
		}
		pageToken = next
	}
	return out, nil
}

func (c *Client) GetLarkWikiNode(ctx context.Context, token string) (LarkWikiNode, error) {
	var empty LarkWikiNode
	if !c.Ready() {
		return empty, fmt.Errorf("lark open api client not ready")
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return empty, fmt.Errorf("lark get wiki node: token is required")
	}
	params := url.Values{}
	params.Set("obj_type", "wiki")
	params.Set("token", token)
	reqURL := fmt.Sprintf("%s/open-apis/wiki/v2/spaces/get_node?%s",
		strings.TrimRight(c.cfg.BaseURL, "/"), params.Encode())
	var resp struct {
		larkCodeResp
		Data struct {
			Node LarkWikiNode `json:"node"`
		} `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodGet, reqURL, nil, &resp); err != nil {
		return empty, fmt.Errorf("lark get wiki node: %w", err)
	}
	if resp.Code != 0 {
		return empty, fmt.Errorf("lark get wiki node code=%d msg=%s", resp.Code, resp.Msg)
	}
	return resp.Data.Node, nil
}

func (c *Client) SubscribeFile(ctx context.Context, fileToken, fileType string) error {
	if !c.Ready() {
		return fmt.Errorf("lark open api client not ready")
	}
	fileToken = strings.TrimSpace(fileToken)
	fileType = strings.TrimSpace(fileType)
	if fileToken == "" {
		return fmt.Errorf("lark subscribe file: file_token is required")
	}
	if fileType == "" {
		fileType = "docx"
	}
	reqURL := fmt.Sprintf("%s/open-apis/drive/v1/files/%s/subscribe?file_type=%s",
		strings.TrimRight(c.cfg.BaseURL, "/"), url.PathEscape(fileToken), url.QueryEscape(fileType))
	var resp larkCodeResp
	if err := c.doJSON(ctx, http.MethodPost, reqURL, map[string]any{}, &resp); err != nil {
		return fmt.Errorf("lark subscribe file: %w", err)
	}
	if resp.Code != 0 {
		return fmt.Errorf("lark subscribe file code=%d msg=%s", resp.Code, resp.Msg)
	}
	return nil
}

func (c *Client) SearchWikiDocs(ctx context.Context, spaceIDs []string, createdAfter time.Time) ([]WikiSearchHit, error) {
	if !c.Ready() {
		return nil, fmt.Errorf("lark open api client not ready")
	}
	var out []WikiSearchHit
	pageToken := ""
	for {
		// query 空：按 create_time 扫新建页，不用关键字 "docx"（空白新页搜不到）。
		payload := map[string]any{
			"query":     "",
			"page_size": 20,
			"wiki_filter": map[string]any{
				"doc_types": []string{"DOCX"},
				"space_ids": spaceIDs,
				"sort_type": "CREATE_TIME",
				"create_time": map[string]any{
					"start": createdAfter.Unix(),
					"end":   time.Now().Add(time.Minute).Unix(),
				},
			},
		}
		if pageToken != "" {
			payload["page_token"] = pageToken
		}
		reqURL := fmt.Sprintf("%s/open-apis/search/v2/doc_wiki/search", strings.TrimRight(c.cfg.BaseURL, "/"))
		var resp struct {
			larkCodeResp
			Data struct {
				ResUnits []struct {
					ResultMeta struct {
						Token    string `json:"token"`
						DocTypes string `json:"doc_types"`
						URL      string `json:"url"`
					} `json:"result_meta"`
				} `json:"res_units"`
				PageToken string `json:"page_token"`
				HasMore   bool   `json:"has_more"`
			} `json:"data"`
		}
		if err := c.doJSON(ctx, http.MethodPost, reqURL, payload, &resp); err != nil {
			return nil, fmt.Errorf("lark search wiki docs: %w", err)
		}
		if resp.Code != 0 {
			return nil, fmt.Errorf("lark search wiki docs code=%d msg=%s", resp.Code, resp.Msg)
		}
		for _, unit := range resp.Data.ResUnits {
			out = append(out, WikiSearchHit{
				Token:   strings.TrimSpace(unit.ResultMeta.Token),
				DocType: strings.TrimSpace(unit.ResultMeta.DocTypes),
				URL:     strings.TrimSpace(unit.ResultMeta.URL),
			})
		}
		next, ok := advancePage(pageToken, resp.Data.HasMore, resp.Data.PageToken)
		if !ok {
			break
		}
		pageToken = next
	}
	return out, nil
}

type DocxBlockUpdate struct {
	BlockID  string
	Elements []DocxTextElement
}

func (c *Client) ListDocxBlocks(ctx context.Context, documentID string) ([]DocxBlock, error) {
	blocks, _, err := c.ListDocxDocument(ctx, documentID)
	return blocks, err
}

func (c *Client) ListDocxDocument(ctx context.Context, documentID string) ([]DocxBlock, int64, error) {
	if !c.Ready() {
		return nil, 0, fmt.Errorf("lark open api client not ready")
	}
	documentID = strings.TrimSpace(documentID)
	if documentID == "" {
		return nil, 0, fmt.Errorf("lark list docx blocks: document_id is required")
	}
	var out []DocxBlock
	revisionID := int64(-1)
	pageToken := ""
	for {
		params := url.Values{}
		params.Set("page_size", "500")
		params.Set("document_revision_id", "-1")
		if pageToken != "" {
			params.Set("page_token", pageToken)
		}
		reqURL := fmt.Sprintf("%s/open-apis/docx/v1/documents/%s/blocks?%s",
			strings.TrimRight(c.cfg.BaseURL, "/"), url.PathEscape(documentID), params.Encode())
		var resp struct {
			larkCodeResp
			Data struct {
				Items              []json.RawMessage `json:"items"`
				PageToken          string            `json:"page_token"`
				HasMore            bool              `json:"has_more"`
				DocumentRevisionID int64             `json:"document_revision_id"`
			} `json:"data"`
		}
		if err := c.doJSON(ctx, http.MethodGet, reqURL, nil, &resp); err != nil {
			return nil, 0, fmt.Errorf("lark list docx blocks: %w", err)
		}
		if resp.Code != 0 {
			return nil, 0, fmt.Errorf("lark list docx blocks code=%d msg=%s", resp.Code, resp.Msg)
		}
		if resp.Data.DocumentRevisionID != 0 {
			revisionID = resp.Data.DocumentRevisionID
		}
		for _, raw := range resp.Data.Items {
			block, ok := parseDocxBlock(raw)
			if ok {
				out = append(out, block)
			}
		}
		next, ok := advancePage(pageToken, resp.Data.HasMore, resp.Data.PageToken)
		if !ok {
			break
		}
		pageToken = next
	}
	return out, revisionID, nil
}

func (c *Client) BatchUpdateDocxBlocks(ctx context.Context, documentID string, revisionID int64, clientToken string, updates []DocxBlockUpdate) error {
	if !c.Ready() {
		return fmt.Errorf("lark open api client not ready")
	}
	if len(updates) == 0 {
		return nil
	}
	documentID = strings.TrimSpace(documentID)
	if documentID == "" {
		return fmt.Errorf("lark batch update docx blocks: document_id is required")
	}
	if revisionID == 0 {
		revisionID = -1
	}
	params := url.Values{}
	params.Set("document_revision_id", fmt.Sprintf("%d", revisionID))
	if token := strings.TrimSpace(clientToken); token != "" {
		if len(token) > 64 {
			token = token[:64]
		}
		params.Set("client_token", token)
	}
	requests := make([]map[string]any, 0, len(updates))
	for _, item := range updates {
		blockID := strings.TrimSpace(item.BlockID)
		if blockID == "" {
			continue
		}
		requests = append(requests, map[string]any{
			"block_id":             blockID,
			"update_text_elements": map[string]any{"elements": item.Elements},
		})
	}
	if len(requests) == 0 {
		return nil
	}
	reqURL := fmt.Sprintf("%s/open-apis/docx/v1/documents/%s/blocks/batch_update?%s",
		strings.TrimRight(c.cfg.BaseURL, "/"), url.PathEscape(documentID), params.Encode())
	payload := map[string]any{"requests": requests}
	var resp larkCodeResp
	if err := c.doJSON(ctx, http.MethodPatch, reqURL, payload, &resp); err != nil {
		return fmt.Errorf("lark batch update docx blocks: %w", err)
	}
	if resp.Code != 0 {
		return fmt.Errorf("lark batch update docx blocks code=%d msg=%s", resp.Code, resp.Msg)
	}
	return nil
}

func advancePage(current string, hasMore bool, next string) (string, bool) {
	next = strings.TrimSpace(next)
	if !hasMore || next == "" || next == current {
		return "", false
	}
	return next, true
}

func (c *Client) PatchDocxBlock(ctx context.Context, documentID, blockID string, elements []DocxTextElement) error {
	if !c.Ready() {
		return fmt.Errorf("lark open api client not ready")
	}
	documentID = strings.TrimSpace(documentID)
	blockID = strings.TrimSpace(blockID)
	if documentID == "" || blockID == "" {
		return fmt.Errorf("lark patch docx block: document_id and block_id are required")
	}
	reqURL := fmt.Sprintf("%s/open-apis/docx/v1/documents/%s/blocks/%s",
		strings.TrimRight(c.cfg.BaseURL, "/"), url.PathEscape(documentID), url.PathEscape(blockID))
	payload := map[string]any{
		"update_text_elements": map[string]any{"elements": elements},
	}
	var resp larkCodeResp
	if err := c.doJSON(ctx, http.MethodPatch, reqURL, payload, &resp); err != nil {
		return fmt.Errorf("lark patch docx block: %w", err)
	}
	if resp.Code != 0 {
		return fmt.Errorf("lark patch docx block code=%d msg=%s", resp.Code, resp.Msg)
	}
	return nil
}

func parseDocxBlock(raw json.RawMessage) (DocxBlock, bool) {
	var head struct {
		BlockID string `json:"block_id"`
	}
	if err := json.Unmarshal(raw, &head); err != nil || strings.TrimSpace(head.BlockID) == "" {
		return DocxBlock{}, false
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return DocxBlock{}, false
	}
	for key, val := range obj {
		if key == "block_id" || key == "block_type" || key == "parent_id" || key == "children" {
			continue
		}
		var holder struct {
			Elements []DocxTextElement `json:"elements"`
		}
		if err := json.Unmarshal(val, &holder); err != nil || len(holder.Elements) == 0 {
			continue
		}
		return DocxBlock{BlockID: head.BlockID, Elements: holder.Elements}, true
	}
	return DocxBlock{}, false
}
