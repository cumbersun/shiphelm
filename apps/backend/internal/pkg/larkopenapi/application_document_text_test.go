package larkopenapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestReadApplicationDocumentText(t *testing.T) {
	var tokenRequests, documentRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
			tokenRequests.Add(1)
			var credentials map[string]string
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&credentials) != nil ||
				credentials["app_id"] != "app" || credentials["app_secret"] != "secret" {
				t.Error("tenant token exchange did not use configured application credentials")
			}
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"tenant-token","expire":7200}`)
			return
		}
		documentRequests.Add(1)
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer tenant-token" {
			t.Error("document reads must use the application tenant token")
		}
		switch r.URL.Path {
		case "/open-apis/wiki/v2/spaces/get_node":
			if r.URL.Query().Get("token") != "wiki-token" {
				t.Error("wiki token query missing")
			}
			fmt.Fprint(w, `{"code":0,"data":{"node":{"obj_type":"docx","obj_token":"doc-token"}}}`)
		case "/open-apis/docs/v1/content":
			q := r.URL.Query()
			if q.Get("doc_token") == "forbidden" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if q.Get("doc_token") != "doc-token" || q.Get("doc_type") != "docx" || q.Get("content_type") != "markdown" {
				t.Error("wrong Markdown query")
			}
			fmt.Fprint(w, `{"code":0,"data":{"content":"说明\n<table><tbody><tr><td>**业务**</td><td>**业务线**</td><td>模块</td></tr><tr><td rowspan='2'>交易所</td><td>首页</td><td>APP适配</td></tr><tr><td>现货</td><td>下单</td></tr></tbody></table>\n结尾"}}`)
		case "/open-apis/docx/v1/documents/forbidden/raw_content":
			w.WriteHeader(http.StatusForbidden)
		default:
			t.Errorf("unexpected Lark request: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := NewClient(Config{Enabled: true, BaseURL: server.URL, AppID: "app", AppSecret: "secret"})
	content, err := client.ReadApplicationDocumentText(context.Background(), "wiki", "wiki-token")
	if err != nil || !strings.Contains(content, "【责任表】业务：交易所｜业务线：首页｜模块：APP适配") || !strings.Contains(content, "【责任表】业务：交易所｜业务线：现货｜模块：下单") || !strings.Contains(content, "结尾") {
		t.Fatalf("read Wiki document = %q, %v", content, err)
	}
	if _, err := client.ReadApplicationDocumentText(context.Background(), "docx", "forbidden"); err == nil {
		t.Fatal("expected permission error")
	}
	if tokenRequests.Load() != 1 || documentRequests.Load() != 4 {
		t.Fatalf("token requests = %d, document requests = %d", tokenRequests.Load(), documentRequests.Load())
	}
}

func TestStakeholderTablesKeepColumnAlignment(t *testing.T) {
	header := "<tr><th>业务</th><th>业务线</th><th>模块</th><th>优先级</th></tr>"
	table := "<table>" + header + "<tr><td>交易所</td><td>现货</td><td colspan='2'>本期适配</td></tr></table>"
	if got := stakeholderTableText(table); !strings.Contains(got, "【责任表】业务：交易所｜业务线：现货｜模块：本期适配｜优先级：") {
		t.Fatal(got)
	}
	unrelated := "<table><tr><th>岗位</th></tr><tr><td>QC</td></tr></table>"
	malformed := "<table>" + header + "<tr><td>首页</td></tr></table>"
	for _, doc := range []string{unrelated, malformed, "普通正文"} {
		if got := stakeholderTableText(doc); got != doc {
			t.Fatalf("unexpected rewrite: %q", got)
		}
	}
}
