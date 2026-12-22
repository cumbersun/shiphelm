// Package agentmcpcatalog 以只读方式把 Agent MCP 的真实工具目录取回来，
// 供个人 MCP 接入中心展示。它只读元数据，不转发任何工具调用，也不传递用户凭证。
//
// 事实源是 agent-mcp 的 GET /agent-mcp/catalog/tools（注册工具实例直接序列化），
// 页面因此不会出现已下线或尚未上线的工具；各环境工具数不同也能如实反映。
package agentmcpcatalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/types"
)

const (
	catalogPath    = "/agent-mcp/catalog/tools"
	requestTimeout = 5 * time.Second
	cacheTTL       = 60 * time.Second
	maxBodyBytes   = 8 << 20
)

// ErrCatalogUnavailable 上游目录不可用；调用方据此返回稳定错误码，让前端提供重试。
var ErrCatalogUnavailable = errors.New("agent mcp catalog unavailable")

type Client struct {
	baseURL string
	http    *http.Client
	now     func() time.Time

	mu       sync.Mutex
	cached   []types.AgentMCPToolItem
	cachedAt time.Time
}

func New(baseURL string) *Client {
	return &Client{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		http:    &http.Client{Timeout: requestTimeout},
		now:     time.Now,
	}
}

// Load 返回当前工具目录；命中缓存时不打上游。
func (c *Client) Load(ctx context.Context) ([]types.AgentMCPToolItem, error) {
	if c == nil || c.baseURL == "" {
		return nil, ErrCatalogUnavailable
	}
	c.mu.Lock()
	if len(c.cached) > 0 && c.now().Sub(c.cachedAt) < cacheTTL {
		cached := append([]types.AgentMCPToolItem(nil), c.cached...)
		c.mu.Unlock()
		return cached, nil
	}
	c.mu.Unlock()

	tools, err := c.fetch(ctx)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.cached = tools
	c.cachedAt = c.now()
	c.mu.Unlock()
	return append([]types.AgentMCPToolItem(nil), tools...), nil
}

func (c *Client) fetch(ctx context.Context) ([]types.AgentMCPToolItem, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+catalogPath, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCatalogUnavailable, err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCatalogUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: upstream status %d", ErrCatalogUnavailable, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCatalogUnavailable, err)
	}
	var payload struct {
		Tools []struct {
			Name                 string          `json:"name"`
			Title                string          `json:"title"`
			Description          string          `json:"description"`
			Domain               string          `json:"domain"`
			Kind                 string          `json:"kind"`
			RequiresConfirmation bool            `json:"requires_confirmation"`
			Logic                string          `json:"logic"`
			InputSchema          json.RawMessage `json:"input_schema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCatalogUnavailable, err)
	}
	if len(payload.Tools) == 0 {
		// 空目录只可能是上游异常：真实注册表始终有工具。缓存它会让页面长期显示 0。
		return nil, fmt.Errorf("%w: empty catalog", ErrCatalogUnavailable)
	}
	tools := make([]types.AgentMCPToolItem, 0, len(payload.Tools))
	for _, tool := range payload.Tools {
		tools = append(tools, types.AgentMCPToolItem{
			Name:                 tool.Name,
			Title:                tool.Title,
			Description:          tool.Description,
			Domain:               tool.Domain,
			Kind:                 tool.Kind,
			RequiresConfirmation: tool.RequiresConfirmation,
			Logic:                tool.Logic,
			Inputs:               flattenInputSchema(tool.InputSchema),
		})
	}
	return tools, nil
}

// flattenInputSchema 把 JSON Schema 拍平成页面可直接渲染的参数表：
// 前端不解析原始 Schema，抽屉里也不展示 JSON。
func flattenInputSchema(raw json.RawMessage) []types.AgentMCPToolInput {
	if len(raw) == 0 {
		return nil
	}
	var schema struct {
		Properties map[string]schemaProperty `json:"properties"`
		Required   []string                  `json:"required"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil || len(schema.Properties) == 0 {
		return nil
	}
	required := make(map[string]struct{}, len(schema.Required))
	for _, name := range schema.Required {
		required[name] = struct{}{}
	}
	inputs := make([]types.AgentMCPToolInput, 0, len(schema.Properties))
	for name := range schema.Properties {
		_, isRequired := required[name]
		inputs = append(inputs, types.AgentMCPToolInput{
			Name:        name,
			Type:        resolveSchemaType(name, schema.Properties, 0),
			Required:    isRequired,
			Description: strings.TrimSpace(schema.Properties[name].Description),
		})
	}
	// map 遍历是随机的：必填在前、其余按名称排序，页面每次打开顺序一致。
	sort.SliceStable(inputs, func(i, j int) bool {
		if inputs[i].Required != inputs[j].Required {
			return inputs[i].Required
		}
		return inputs[i].Name < inputs[j].Name
	})
	return inputs
}

type schemaProperty struct {
	Type        any    `json:"type"`
	Description string `json:"description"`
	Ref         string `json:"$ref"`
}

// resolveSchemaType 解析参数类型。工具 Schema 由 Zod 生成，重复的参数会写成
// `"$ref": "#/properties/space_id"` 这种同文档引用；不跟一层就会把类型显示成 any，
// 页面上等于没说。深度设上限防止 Schema 里出现引用环。
//
// 只跟类型，不继承被引用参数的说明——project_id 引用 space_id 是类型复用，
// 把"空间 ID"的说明挂到 project_id 上会误导读者；宁可不显示说明。
func resolveSchemaType(name string, properties map[string]schemaProperty, depth int) string {
	property, ok := properties[name]
	if !ok {
		return "any"
	}
	typeName := schemaTypeName(property.Type)
	if typeName != "any" || depth >= 5 {
		return typeName
	}
	target, ok := strings.CutPrefix(property.Ref, "#/properties/")
	if !ok || target == name {
		return typeName
	}
	return resolveSchemaType(target, properties, depth+1)
}

func schemaTypeName(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case []any:
		names := make([]string, 0, len(typed))
		for _, item := range typed {
			if name, ok := item.(string); ok && name != "null" {
				names = append(names, name)
			}
		}
		if len(names) > 0 {
			return strings.Join(names, " | ")
		}
	}
	return "any"
}
