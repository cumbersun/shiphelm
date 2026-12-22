package platformclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

const workflowToolInstruction = `
## 当前执行的产物登记通道
本轮已提供 workflow MCP 的 platform.register_artifact 工具，文档产物仅通过此工具登记。文件或链接在创建/取得后调用工具登记，每次提交一个 outputId 的完整材料列表；JSON 产物提交 data。沿用前文产物声明、metadata/display 及文件引用规则，不传 instanceId、stepId、inputRevision，不登记 FORM。
成功仅以工具 saved=true 回执为准，已成功项不要重复提交。失败按具体错误在同一轮修正，remainingRepairs=0 时停止；每项最多两次修复，不重复相同无效请求。缺少真实资料、权限或服务故障不能伪造材料。
本轮通过工具登记后，最终回复只说明成功和未成功项，不附内部登记协议。未调用工具的普通聊天无需登记。工具不会代替用户确认或绕过必交校验。
`

func (c *Client) workflowToolConfig(ctx context.Context, runID string) (*protocol.WorkflowMCPConfig, error) {
	endpoint, err := url.Parse(c.config.BackendURL)
	if err != nil || endpoint == nil {
		return nil, errors.New("Gateway 后端地址无效")
	}
	if err := (&protocol.WorkflowMCPConfig{URL: endpoint.String()}).Validate(); err != nil {
		return nil, fmt.Errorf("Gateway 后端地址配置错误：%w", err)
	}
	endpoint.Path = "/internal/v1/local-gateways/workflow-tool-config"
	endpoint.RawPath = ""
	endpoint.RawQuery = ""
	endpoint.Fragment = ""
	raw, _ := json.Marshal(map[string]string{"runId": runID})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.config.Credentials.DeviceToken)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, errors.New("获取登记工具配置已取消")
		}
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return nil, errors.New("获取登记工具配置超时，请检查 Gateway 到后端的连接")
		}
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) {
			return nil, errors.New("Gateway 后端域名解析失败，请检查网络和后端地址")
		}
		return nil, errors.New("无法连接登记工具配置接口，请检查 Gateway 网络和后端服务")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNoContent {
		return nil, nil
	}
	if res.StatusCode != http.StatusOK {
		reason := "后端返回异常响应"
		switch res.StatusCode {
		case http.StatusUnauthorized:
			reason = "Gateway 设备鉴权失败，请重新连接 Gateway"
		case http.StatusForbidden:
			reason = "当前运行不可用或运行权限/步骤状态校验失败，请检查后端运行日志"
		case http.StatusNotFound:
			reason = "后端未提供登记工具配置接口，请检查后端版本及路由部署"
		case http.StatusServiceUnavailable:
			reason = "后端登记工具服务不可用，请检查服务依赖和令牌配置"
		default:
			if res.StatusCode >= 300 && res.StatusCode < 400 {
				reason = "登记工具配置接口发生重定向，请检查 Gateway 后端地址"
			}
			if res.StatusCode >= 500 {
				reason = "后端登记工具接口异常，请检查后端日志"
			}
		}
		return nil, fmt.Errorf("%s（HTTP %d）", reason, res.StatusCode)
	}
	var body struct {
		Token string `json:"token"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 16384)).Decode(&body) != nil || body.Token == "" {
		return nil, errors.New("登记工具配置响应格式错误或缺少运行令牌，请检查后端版本")
	}
	endpoint.Path = "/internal/v1/workflow-artifacts/mcp"
	config := &protocol.WorkflowMCPConfig{URL: endpoint.String(), Headers: map[string]string{"Authorization": "Bearer " + body.Token}}
	if err := config.Validate(); err != nil {
		return nil, err
	}
	return config, nil
}
