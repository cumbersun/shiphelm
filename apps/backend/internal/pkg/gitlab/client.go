package gitlab

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client 封装自托管 GitLab REST API 调用（Personal Access Token 认证）。
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// NewClient 创建 GitLab 客户端。baseURL 须不含尾部斜杠（如 https://gitlab.example.com）。
func NewClient(baseURL, token string, timeoutSeconds int) *Client {
	if timeoutSeconds <= 0 {
		timeoutSeconds = 10
	}
	return &Client{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		token:   strings.TrimSpace(token),
		http:    &http.Client{Timeout: time.Duration(timeoutSeconds) * time.Second},
	}
}

// TestConnection 验证 GitLab 实例可达且 token 有效（调用 GET /api/v4/user）。
func (c *Client) TestConnection(ctx context.Context) error {
	resp, err := c.doGet(ctx, "/api/v4/user")
	if err != nil {
		return fmt.Errorf("gitlab connection failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return fmt.Errorf("gitlab token invalid or expired (401)")
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("gitlab returned unexpected status %d", resp.StatusCode)
	}
	return nil
}

// ListTree 递归列出仓库目录树。
// projectPath 为 URL 形式的 namespace/repo（如 team/acme-docs），不含 .git 后缀。
func (c *Client) ListTree(ctx context.Context, projectPath, ref string) ([]TreeEntry, error) {
	return c.listTree(ctx, projectPath, ref, "")
}

// ListTreeAtPath 递归列出仓库指定子目录。
func (c *Client) ListTreeAtPath(ctx context.Context, projectPath, ref, treePath string) ([]TreeEntry, error) {
	return c.listTree(ctx, projectPath, ref, treePath)
}

// GetBranch 返回仓库指定分支信息，包含 HEAD commit。
func (c *Client) GetBranch(ctx context.Context, projectPath, branch string) (Branch, error) {
	encodedProject := url.PathEscape(normalizeProjectPath(projectPath))
	encodedBranch := url.PathEscape(strings.TrimSpace(branch))
	apiPath := fmt.Sprintf("/api/v4/projects/%s/repository/branches/%s", encodedProject, encodedBranch)
	resp, err := c.doGet(ctx, apiPath)
	if err != nil {
		return Branch{}, fmt.Errorf("gitlab get branch: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return Branch{}, fmt.Errorf("gitlab branch not found: %s", branch)
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return Branch{}, fmt.Errorf("gitlab get branch returned %d: %s", resp.StatusCode, string(body))
	}
	var result Branch
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return Branch{}, fmt.Errorf("gitlab get branch decode: %w", err)
	}
	return result, nil
}

func (c *Client) listTree(ctx context.Context, projectPath, ref, treePath string) ([]TreeEntry, error) {
	encodedPath := url.PathEscape(normalizeProjectPath(projectPath))
	allEntries := make([]TreeEntry, 0, 128)
	page := 1
	pathQuery := ""
	if strings.TrimSpace(treePath) != "" {
		pathQuery = "&path=" + url.QueryEscape(strings.Trim(strings.TrimSpace(treePath), "/"))
	}
	for {
		apiPath := fmt.Sprintf("/api/v4/projects/%s/repository/tree?recursive=true&per_page=100&page=%d&ref=%s%s",
			encodedPath, page, url.QueryEscape(ref), pathQuery)
		resp, err := c.doGet(ctx, apiPath)
		if err != nil {
			return nil, fmt.Errorf("gitlab list tree: %w", err)
		}
		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			resp.Body.Close()
			return nil, fmt.Errorf("gitlab list tree returned %d: %s", resp.StatusCode, string(body))
		}
		var entries []TreeEntry
		if err := json.NewDecoder(resp.Body).Decode(&entries); err != nil {
			resp.Body.Close()
			return nil, fmt.Errorf("gitlab list tree decode: %w", err)
		}
		nextPage := parseGitLabNextPage(resp.Header.Get("X-Next-Page"))
		resp.Body.Close()
		allEntries = append(allEntries, entries...)
		if nextPage == 0 {
			break
		}
		page = nextPage
	}
	return allEntries, nil
}

// GetFileContent 返回仓库中指定路径文件的原始内容。
func (c *Client) GetFileContent(ctx context.Context, projectPath, filePath, ref string) ([]byte, error) {
	encodedProject := url.PathEscape(normalizeProjectPath(projectPath))
	encodedFile := url.PathEscape(filePath)
	apiPath := fmt.Sprintf("/api/v4/projects/%s/repository/files/%s/raw?ref=%s",
		encodedProject, encodedFile, url.QueryEscape(ref))
	resp, err := c.doGet(ctx, apiPath)
	if err != nil {
		return nil, fmt.Errorf("gitlab get file: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("gitlab file not found: %s", filePath)
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("gitlab get file returned %d: %s", resp.StatusCode, string(body))
	}
	return io.ReadAll(resp.Body)
}

func (c *Client) doGet(ctx context.Context, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("PRIVATE-TOKEN", c.token)
	return c.http.Do(req)
}

// normalizeProjectPath 去除 .git 后缀并去除首尾斜杠。
func normalizeProjectPath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.TrimSuffix(p, ".git")
	p = strings.Trim(p, "/")
	return p
}

func parseGitLabNextPage(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	page, err := strconv.Atoi(raw)
	if err != nil || page <= 0 {
		return 0
	}
	return page
}
