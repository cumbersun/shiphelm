package larkopenapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestGetDocumentTitle(t *testing.T) {
	var documentRequests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open-apis/auth/v3/tenant_access_token/internal":
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"test-token","expire":7200}`)
		case "/open-apis/docx/v1/documents/doc123":
			documentRequests++
			if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer test-token" {
				t.Errorf("unexpected document request: method=%s authorization=%q", r.Method, r.Header.Get("Authorization"))
			}
			fmt.Fprint(w, `{"code":0,"data":{"document":{"title":"Review notes"}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewClient(Config{Enabled: true, BaseURL: server.URL, AppID: "app", AppSecret: "secret"})
	title, err := client.GetDocumentTitle(context.Background(), "doc123")
	if err != nil || title != "Review notes" || documentRequests != 1 {
		t.Fatalf("GetDocumentTitle() = %q, %v; requests=%d", title, err, documentRequests)
	}
}

func TestGetDocumentTitleAPIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open-apis/auth/v3/tenant_access_token/internal":
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"test-token","expire":7200}`)
		default:
			fmt.Fprint(w, `{"code":1770002,"msg":"not found"}`)
		}
	}))
	defer server.Close()

	client := NewClient(Config{Enabled: true, BaseURL: server.URL, AppID: "app", AppSecret: "secret"})
	if _, err := client.GetDocumentTitle(context.Background(), "missing"); err == nil {
		t.Fatal("expected Lark API error")
	}
}

func TestClientReady(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		cfg  Config
		want bool
	}{
		{"all empty", Config{}, false},
		{"enabled but no url", Config{Enabled: true, AppID: "a", AppSecret: "s"}, false},
		{"enabled full", Config{Enabled: true, BaseURL: "https://open.larksuite.com", AppID: "a", AppSecret: "s"}, true},
		{"disabled full", Config{Enabled: false, BaseURL: "https://open.larksuite.com", AppID: "a", AppSecret: "s"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewClient(tt.cfg)
			if got := c.Ready(); got != tt.want {
				t.Errorf("Ready() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNewClientDefaults(t *testing.T) {
	t.Parallel()

	c := NewClient(Config{Enabled: true, BaseURL: "https://x.com", AppID: "a", AppSecret: "s"})
	if c.cfg.MaxPageSize != 50 {
		t.Errorf("MaxPageSize = %d, want 50", c.cfg.MaxPageSize)
	}
	if c.cfg.DefaultDeptIDType != "department_id" {
		t.Errorf("DefaultDeptIDType = %q, want department_id", c.cfg.DefaultDeptIDType)
	}
	if c.cfg.DefaultUserIDType != "user_id" {
		t.Errorf("DefaultUserIDType = %q, want user_id", c.cfg.DefaultUserIDType)
	}
	if c.cfg.RenewBeforeSeconds != 600 {
		t.Errorf("RenewBeforeSeconds = %d, want 600", c.cfg.RenewBeforeSeconds)
	}
}

func TestDeptCache_HitAndExpire(t *testing.T) {
	t.Parallel()

	c := NewClient(Config{Enabled: true, BaseURL: "https://x.com", AppID: "a", AppSecret: "s"})

	// 缓存为空时返回 nil
	if got := c.getDeptCache("dept1"); got != nil {
		t.Fatalf("expected nil for empty cache, got %v", got)
	}

	// 写入缓存
	items := []DepartmentUser{{Name: "alice"}, {Name: "bob"}}
	c.setDeptCache("dept1", items)

	// 命中缓存
	cached := c.getDeptCache("dept1")
	if len(cached) != 2 {
		t.Fatalf("expected 2 items from cache, got %d", len(cached))
	}
	if cached[0].Name != "alice" || cached[1].Name != "bob" {
		t.Fatalf("cache content mismatch: %+v", cached)
	}

	// 修改原 slice 不影响缓存（copy 隔离）
	items[0].Name = "changed"
	cached2 := c.getDeptCache("dept1")
	if cached2[0].Name != "alice" {
		t.Fatalf("cache should be isolated from original slice, got %q", cached2[0].Name)
	}

	// 模拟过期
	c.deptMu.Lock()
	c.deptCache["dept1"].expires = time.Now().Add(-1 * time.Second)
	c.deptMu.Unlock()

	if got := c.getDeptCache("dept1"); got != nil {
		t.Fatalf("expected nil for expired cache, got %v", got)
	}
}
