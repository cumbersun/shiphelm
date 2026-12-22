package larkopenapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"
)

// 自动拉群（REQ-3933）用到的 im/v1 群相关接口。

// CreateChatRequest 创建群的入参。UserIDType 决定 UserIDList / OwnerID 的 ID 形态，
// 一次请求内必须一致（当前落地固定用 user_id，取 users.user_key）。
type CreateChatRequest struct {
	Name       string
	OwnerID    string
	UserIDType string
	UserIDList []string
	// BotIDList 创建时邀请的机器人 app_id，最多 5 个；调用方自身的应用会自动入群，不要重复传。
	BotIDList []string
}

type CreateChatResult struct {
	ChatID string `json:"chat_id"`
	Name   string `json:"name"`
	// InvalidUserIDList 飞书未能识别的成员，调用方据此归入 skipped，不整体失败。
	InvalidUserIDList []string `json:"invalid_user_id_list"`
	InvalidBotIDList  []string `json:"invalid_bot_id_list"`
}

type createChatResponse struct {
	Code int              `json:"code"`
	Msg  string           `json:"msg"`
	Data CreateChatResult `json:"data"`
}

const maxChatBotInvites = 5

// CreateChat POST /open-apis/im/v1/chats
func (c *Client) CreateChat(ctx context.Context, in CreateChatRequest) (CreateChatResult, error) {
	var empty CreateChatResult
	if !c.Ready() {
		return empty, fmt.Errorf("lark open api client not ready")
	}
	if strings.TrimSpace(in.Name) == "" {
		return empty, fmt.Errorf("lark create chat: name is required")
	}
	if len(in.UserIDList) == 0 {
		return empty, fmt.Errorf("lark create chat: user_id_list is empty")
	}
	if len(in.BotIDList) > maxChatBotInvites {
		return empty, fmt.Errorf("lark create chat: at most %d bots", maxChatBotInvites)
	}

	idType := strings.TrimSpace(in.UserIDType)
	if idType == "" {
		idType = "user_id"
	}
	payload := map[string]any{
		"name":         in.Name,
		"user_id_list": in.UserIDList,
		"chat_mode":    "group",
		"chat_type":    "private",
	}
	if owner := strings.TrimSpace(in.OwnerID); owner != "" {
		payload["owner_id"] = owner
	}
	if len(in.BotIDList) > 0 {
		payload["bot_id_list"] = in.BotIDList
	}

	reqURL := fmt.Sprintf("%s/open-apis/im/v1/chats?user_id_type=%s&set_bot_manager=true",
		strings.TrimRight(c.cfg.BaseURL, "/"), url.QueryEscape(idType))

	var out createChatResponse
	if err := c.doJSON(ctx, http.MethodPost, reqURL, payload, &out); err != nil {
		var apiErr *chatAPIError
		if errors.As(err, &apiErr) {
			exposeCreateChatMessage(ctx, apiErr)
		}
		return empty, fmt.Errorf("lark create chat: %w", err)
	}
	if out.Code != 0 {
		apiErr := &chatAPIError{Code: out.Code, Msg: out.Msg, text: fmt.Sprintf("lark create chat code=%d", out.Code)}
		exposeCreateChatMessage(ctx, apiErr)
		return empty, apiErr
	}
	return out.Data, nil
}

// exposeCreateChatMessage 建群失败时把飞书原始 msg 写入日志并带回给调用方：
// 只有错误码无法判断是哪位成员不可见、IP 被拒还是机器人问题。
// 仅限建群接口，其他飞书接口仍按脱敏口径只输出错误码。
func exposeCreateChatMessage(ctx context.Context, apiErr *chatAPIError) {
	msg := strings.TrimSpace(apiErr.Msg)
	logx.WithContext(ctx).Errorf("[larkopenapi] CreateChat status=%d code=%d msg=%s", apiErr.statusCode, apiErr.Code, msg)
	if msg != "" {
		apiErr.text = fmt.Sprintf("%s msg=%s", apiErr.text, msg)
	}
}

type chatTab struct {
	TabName    string          `json:"tab_name,omitempty"`
	TabType    string          `json:"tab_type"`
	TabContent *chatTabContent `json:"tab_content,omitempty"`
}

type chatTabContent struct {
	URL string `json:"url,omitempty"`
}

type listChatTabsResponse struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data struct {
		ChatTabs []chatTab `json:"chat_tabs"`
	} `json:"data"`
}

type createChatTabsResponse struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
}

// EnsureChatURLTab 在群里挂一个链接标签页；同 URL 已存在则跳过。
// 返回值表示本次是否真的创建了标签页。
func (c *Client) EnsureChatURLTab(ctx context.Context, chatID, tabName, targetURL string) (bool, error) {
	if !c.Ready() {
		return false, fmt.Errorf("lark open api client not ready")
	}
	chatID = strings.TrimSpace(chatID)
	targetURL = strings.TrimSpace(targetURL)
	if chatID == "" || targetURL == "" {
		return false, fmt.Errorf("lark chat tab: chat_id and url are required")
	}

	base := fmt.Sprintf("%s/open-apis/im/v1/chats/%s/chat_tabs",
		strings.TrimRight(c.cfg.BaseURL, "/"), url.PathEscape(chatID))

	// 拉取标签页是 /chat_tabs/list_tabs，创建才是 /chat_tabs，两者路径不同
	var listed listChatTabsResponse
	if err := c.doJSON(ctx, http.MethodGet, base+"/list_tabs", nil, &listed); err != nil {
		return false, fmt.Errorf("lark list chat tabs: %w", err)
	}
	if listed.Code != 0 {
		return false, fmt.Errorf("lark list chat tabs code=%d", listed.Code)
	}
	for _, tab := range listed.Data.ChatTabs {
		if tab.TabContent != nil && strings.EqualFold(strings.TrimSpace(tab.TabContent.URL), targetURL) {
			return false, nil
		}
	}

	payload := map[string]any{"chat_tabs": []chatTab{{
		TabName:    truncateTabName(tabName),
		TabType:    "url",
		TabContent: &chatTabContent{URL: targetURL},
	}}}
	var created createChatTabsResponse
	if err := c.doJSON(ctx, http.MethodPost, base, payload, &created); err != nil {
		return false, fmt.Errorf("lark create chat tab: %w", err)
	}
	if created.Code != 0 {
		return false, fmt.Errorf("lark create chat tab code=%d", created.Code)
	}
	return true, nil
}

// truncateTabName 飞书标签名上限 30 字符，按 rune 截断。
func truncateTabName(name string) string {
	runes := []rune(strings.TrimSpace(name))
	if len(runes) <= 30 {
		return string(runes)
	}
	return string(runes[:30])
}

// doJSON 统一处理 token、请求体编码与响应解码。
func (c *Client) doJSON(ctx context.Context, method, reqURL string, payload any, out any) error {
	return c.doJSONWithSendGate(ctx, method, reqURL, payload, out, nil)
}

// Gate the actual request after authentication. Reserving before token refresh
// can release all waiting readers together when the shared token becomes ready.
func (c *Client) doJSONWithSendGate(ctx context.Context, method, reqURL string, payload any, out any, gate func(context.Context) error) error {
	token, err := c.ensureToken(ctx)
	if err != nil {
		return fmt.Errorf("get tenant_access_token: %w", err)
	}

	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("marshal: %w", err)
		}
		body = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, reqURL, body)
	if err != nil {
		return fmt.Errorf("new request: %w", &larkTransportError{cause: err})
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}

	if gate != nil {
		if err := gate(ctx); err != nil {
			return err
		}
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("http: %w", &larkTransportError{cause: err})
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusTooManyRequests {
			var apiErr chatAPIError
			if json.Unmarshal(raw, &apiErr) == nil {
				apiErr.statusCode = resp.StatusCode
				apiErr.retryAfterSeconds = todoRateLimitDelay(resp.Header)
				apiErr.text = fmt.Sprintf("status=%d code=%d", resp.StatusCode, apiErr.Code)
				return &apiErr
			}
		}
		return fmt.Errorf("status=%d", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("unmarshal: %w", err)
	}
	return nil
}

// maxChatMembersPerCall 飞书加成员接口单次上限。
const maxChatMembersPerCall = 50

type addChatMembersResponse struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data struct {
		InvalidIDList    []string `json:"invalid_id_list"`
		NotExistedIDList []string `json:"not_existed_id_list"`
	} `json:"data"`
}

// AddChatMembers POST /open-apis/im/v1/chats/{chat_id}/members
// 超过单次上限自动分批；已在群内的人飞书直接忽略，天然幂等。
// 返回飞书未能加入的 ID（invalid + not_existed 合并）。
func (c *Client) AddChatMembers(ctx context.Context, chatID, memberIDType string, idList []string) ([]string, error) {
	result, err := c.AddChatMembersWithVisibilityRetry(ctx, chatID, memberIDType, idList)
	return append(result.RejectedIDs, result.ExcludedIDs...), err
}

// AddChatMembersWithVisibilityRetry 按失败批次剔除不可见用户后最多重试一次。
// 无名单的 232024 权限错误改为逐人邀请，每人只请求一次以隔离受限成员。
// 权限受限用户仅记录日志；其余无效账号单独返回，供对账保留重试。
func (c *Client) AddChatMembersWithVisibilityRetry(ctx context.Context, chatID, memberIDType string, idList []string) (AddChatMembersResult, error) {
	var result AddChatMembersResult
	if !c.Ready() {
		return result, fmt.Errorf("lark open api client not ready")
	}
	chatID = strings.TrimSpace(chatID)
	if chatID == "" {
		return result, fmt.Errorf("lark add chat members: chat_id is required")
	}
	if len(idList) == 0 {
		return result, nil
	}
	if strings.TrimSpace(memberIDType) == "" {
		memberIDType = "user_id"
	}

	reqURL := fmt.Sprintf("%s/open-apis/im/v1/chats/%s/members?member_id_type=%s",
		strings.TrimRight(c.cfg.BaseURL, "/"), url.PathEscape(chatID), url.QueryEscape(memberIDType))
	invite := func(ids []string) (addChatMembersResponse, error) {
		var out addChatMembersResponse
		err := c.doJSON(ctx, http.MethodPost, reqURL, map[string]any{"id_list": ids}, &out)
		if err != nil {
			err = fmt.Errorf("lark add chat members: %w", err)
		} else if out.Code != 0 {
			err = &chatAPIError{Code: out.Code, Msg: out.Msg, text: fmt.Sprintf("lark add chat members code=%d", out.Code)}
		}
		return out, err
	}
	recordRejected := func(out addChatMembersResponse) {
		result.RejectedIDs = append(result.RejectedIDs, out.Data.InvalidIDList...)
		result.RejectedIDs = append(result.RejectedIDs, out.Data.NotExistedIDList...)
	}

	for start := 0; start < len(idList); start += maxChatMembersPerCall {
		end := start + maxChatMembersPerCall
		if end > len(idList) {
			end = len(idList)
		}
		batch := idList[start:end]
		for attempt := 0; attempt < 2; attempt++ {
			out, err := invite(batch)
			if err == nil {
				recordRejected(out)
				break
			}
			if memberIDType != "app_id" && isUnnamedMemberPermissionError(err) {
				logx.WithContext(ctx).Infof("[lark-chat] invite individually chat_id=%s count=%d err=%v", chatID, len(batch), err)
				for _, id := range batch {
					single, singleErr := out, err
					if len(batch) > 1 {
						single, singleErr = invite([]string{id})
					}
					if singleErr == nil {
						recordRejected(single)
						continue
					}
					_, excluded := ExcludeInvisibleUsers(singleErr, []string{id})
					if isUnnamedMemberPermissionError(singleErr) || len(excluded) > 0 {
						result.ExcludedIDs = append(result.ExcludedIDs, id)
						logx.WithContext(ctx).Infof("[lark-chat] skip invisible members chat_id=%s ids=%v err=%v", chatID, []string{id}, singleErr)
						continue
					}
					return result, singleErr
				}
				break
			}
			if attempt == 0 && memberIDType != "app_id" {
				kept, excluded := ExcludeInvisibleUsers(err, batch)
				if len(excluded) > 0 {
					logx.WithContext(ctx).Infof("[lark-chat] skip invisible members chat_id=%s ids=%v err=%v", chatID, excluded, err)
					result.ExcludedIDs = append(result.ExcludedIDs, excluded...)
					batch = kept
					if len(batch) == 0 {
						break
					}
					continue
				}
			}
			return result, err
		}
	}
	return result, nil
}

// ChatSummary 搜群 / 群信息的公共结构。
type ChatSummary struct {
	ChatID      string `json:"chat_id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Avatar      string `json:"avatar,omitempty"`
	OwnerID     string `json:"owner_id,omitempty"`
}

type ChatListPage struct {
	Items     []ChatSummary
	PageToken string
	HasMore   bool
}

// ListChatsPage returns one page of chats visible to the current app identity.
func (c *Client) ListChatsPage(ctx context.Context, pageToken string) (ChatListPage, error) {
	var empty ChatListPage
	if !c.Ready() {
		return empty, fmt.Errorf("lark open api client not ready")
	}
	params := url.Values{}
	params.Set("page_size", "100")
	if pageToken = strings.TrimSpace(pageToken); pageToken != "" {
		params.Set("page_token", pageToken)
	}
	reqURL := fmt.Sprintf("%s/open-apis/im/v1/chats?%s", strings.TrimRight(c.cfg.BaseURL, "/"), params.Encode())
	var out struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data *struct {
			Items     []ChatSummary `json:"items"`
			PageToken string        `json:"page_token"`
			HasMore   bool          `json:"has_more"`
		} `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodGet, reqURL, nil, &out); err != nil {
		return empty, fmt.Errorf("lark list chats: %w", err)
	}
	if out.Code != 0 {
		return empty, fmt.Errorf("lark list chats code=%d", out.Code)
	}
	if out.Data == nil {
		return empty, fmt.Errorf("lark list chats: missing data")
	}
	if out.Data.HasMore && strings.TrimSpace(out.Data.PageToken) == "" {
		return empty, fmt.Errorf("lark list chats: has_more without page_token")
	}
	items := out.Data.Items
	if items == nil {
		items = []ChatSummary{}
	}
	return ChatListPage{Items: items, PageToken: out.Data.PageToken, HasMore: out.Data.HasMore}, nil
}

// ListChats reads the complete chat list for the current identity. Any page
// failure or repeated cursor discards the partial result so callers cannot
// mistake an incomplete membership snapshot for an authoritative one.
func (c *Client) ListChats(ctx context.Context) ([]ChatSummary, error) {
	var items []ChatSummary
	pageToken := ""
	seen := map[string]bool{"": true}
	for {
		page, err := c.ListChatsPage(ctx, pageToken)
		if err != nil {
			return nil, err
		}
		items = append(items, page.Items...)
		if !page.HasMore {
			return items, nil
		}
		if seen[page.PageToken] {
			return nil, fmt.Errorf("lark list chats: repeated page_token")
		}
		seen[page.PageToken] = true
		pageToken = page.PageToken
	}
}

type searchChatsResponse struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data struct {
		Items []ChatSummary `json:"items"`
	} `json:"data"`
}

// SearchChats GET /open-apis/im/v1/chats/search
// 用 tenant_access_token 时只能搜到本应用已在的群；搜不到时前端引导用户先把机器人拉进群。
func (c *Client) SearchChats(ctx context.Context, keyword string, pageSize int) ([]ChatSummary, error) {
	if !c.Ready() {
		return nil, fmt.Errorf("lark open api client not ready")
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	params := url.Values{}
	if kw := strings.TrimSpace(keyword); kw != "" {
		params.Set("query", kw)
	}
	params.Set("page_size", fmt.Sprintf("%d", pageSize))

	reqURL := fmt.Sprintf("%s/open-apis/im/v1/chats/search?%s",
		strings.TrimRight(c.cfg.BaseURL, "/"), params.Encode())

	var out searchChatsResponse
	if err := c.doJSON(ctx, http.MethodGet, reqURL, nil, &out); err != nil {
		return nil, fmt.Errorf("lark search chats: %w", err)
	}
	if out.Code != 0 {
		return nil, fmt.Errorf("lark search chats code=%d", out.Code)
	}
	return out.Data.Items, nil
}

type getChatResponse struct {
	Code int         `json:"code"`
	Msg  string      `json:"msg"`
	Data ChatSummary `json:"data"`
}

// GetChat GET /open-apis/im/v1/chats/{chat_id}，绑定现有群时校验群存在并取群名。
func (c *Client) GetChat(ctx context.Context, chatID string) (ChatSummary, error) {
	var empty ChatSummary
	if !c.Ready() {
		return empty, fmt.Errorf("lark open api client not ready")
	}
	chatID = strings.TrimSpace(chatID)
	if chatID == "" {
		return empty, fmt.Errorf("lark get chat: chat_id is required")
	}
	reqURL := fmt.Sprintf("%s/open-apis/im/v1/chats/%s",
		strings.TrimRight(c.cfg.BaseURL, "/"), url.PathEscape(chatID))

	var out getChatResponse
	if err := c.doJSON(ctx, http.MethodGet, reqURL, nil, &out); err != nil {
		return empty, fmt.Errorf("lark get chat: %w", err)
	}
	if out.Code != 0 {
		return empty, fmt.Errorf("lark get chat code=%d", out.Code)
	}
	if strings.TrimSpace(out.Data.ChatID) == "" {
		out.Data.ChatID = chatID
	}
	return out.Data, nil
}
