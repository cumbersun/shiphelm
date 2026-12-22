// Package larkuserdetail 调用 lark-user-detail-api（飞书用户详情），与业务库表解耦，供 userprofile 等复用。
package larkuserdetail

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Config 网关鉴权参数（通常来自 Nacos / 本地 YAML）。
type Config struct {
	BaseURL         string
	Token           string
	SignatureSecret string
	// Timeout 单次 HTTP 超时；为零则使用 DefaultTimeout。
	Timeout time.Duration
}

const DefaultTimeout = 15 * time.Second

// Client 无状态 HTTP 客户端。
type Client struct {
	cfg    Config
	client *http.Client
}

func NewClient(cfg Config) *Client {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	return &Client{
		cfg: cfg,
		client: &http.Client{
			Timeout: timeout,
		},
	}
}

// Ready 是否已配置可发起请求（缺任一敏感项则视为未就绪）。
func (c *Client) Ready() bool {
	if c == nil {
		return false
	}
	return strings.TrimSpace(c.cfg.BaseURL) != "" &&
		strings.TrimSpace(c.cfg.Token) != "" &&
		strings.TrimSpace(c.cfg.SignatureSecret) != ""
}

// BuildSignature 与飞书文档一致：参与签名的键按字典序拼接，不含 signature 本身。
func BuildSignature(secret string, params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		if k == "signature" {
			continue
		}
		if strings.TrimSpace(params[k]) == "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(params[k])
	}
	b.WriteString("&secret=")
	b.WriteString(secret)
	sum := md5.Sum([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// DetailResponse 网关通用外层。
type DetailResponse struct {
	Success bool            `json:"success"`
	Code    string          `json:"code"`
	Message json.RawMessage `json:"message"`
	Data    json.RawMessage `json:"data"`
}

// UserData 与文档 data 字段对齐的子集（落库够用）。
type UserData struct {
	UserID    string     `json:"userId"`
	OpenID    string     `json:"openId"`
	ZhCnName  string     `json:"zhCnName"`
	EnUsName  string     `json:"enUsName"`
	DeptPaths [][]DeptNode `json:"deptPaths"`
}

// DeptNode 飞书部门路径上的单节点。
type DeptNode struct {
	Name             string `json:"name"`
	Level            int    `json:"level"`
	OpenDepartmentID string `json:"openDepartmentId"`
	DepartmentID     string `json:"departmentId"`
}

// GetUserDetail GET {BaseURL}/open-api/lark/user/detail/{userId}；userId 同时参与签名。
func (c *Client) GetUserDetail(ctx context.Context, userID string) (*UserData, error) {
	if !c.Ready() {
		return nil, fmt.Errorf("lark user detail client not configured")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, fmt.Errorf("userId is required")
	}
	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	signParams := map[string]string{
		"userId":    userID,
		"timestamp": ts,
	}
	sig := BuildSignature(c.cfg.SignatureSecret, signParams)

	u, err := url.Parse(strings.TrimRight(c.cfg.BaseURL, "/"))
	if err != nil {
		return nil, fmt.Errorf("lark base url: %w", err)
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/open-api/lark/user/detail/" + url.PathEscape(userID)
	q := u.Query()
	q.Set("timestamp", ts)
	q.Set("signature", sig)
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("token", strings.TrimSpace(c.cfg.Token))
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var outer DetailResponse
	if err := json.Unmarshal(body, &outer); err != nil {
		return nil, fmt.Errorf("lark detail decode: %w", err)
	}
	if !outer.Success || outer.Data == nil || string(outer.Data) == "null" {
		return nil, nil
	}
	var data UserData
	if err := json.Unmarshal(outer.Data, &data); err != nil {
		return nil, fmt.Errorf("lark detail data: %w", err)
	}
	return &data, nil
}
