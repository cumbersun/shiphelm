package larkopenapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestListDocumentBlocksProjectsTextAndPaginates(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/open-apis/auth/v3/tenant_access_token/internal"):
			_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"t-test","expire":7200}`))
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/open-apis/docx/v1/documents/doxcn123/blocks"):
			if got := r.Header.Get("Authorization"); got != "Bearer t-test" {
				t.Fatalf("Authorization = %q", got)
			}
			if r.URL.Query().Get("page_size") != "50" {
				t.Fatalf("page_size = %q", r.URL.Query().Get("page_size"))
			}
			if r.URL.Query().Get("document_revision_id") != "-1" {
				t.Fatalf("document_revision_id = %q", r.URL.Query().Get("document_revision_id"))
			}
			_, _ = w.Write([]byte(`{
				"code":0,
				"msg":"success",
				"data":{
					"has_more":true,
					"page_token":"next-token",
					"items":[{
						"block_id":"b1",
						"parent_id":"page",
						"children":[],
						"block_type":2,
						"text":{
							"elements":[{
								"text_run":{"content":"hello world"}
							}]
						}
					}]
				}
			}`))
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	t.Cleanup(server.Close)

	client := NewClient(Config{
		Enabled: true, BaseURL: server.URL, AppID: "app", AppSecret: "secret",
	})
	result, err := client.ListDocumentBlocks(context.Background(), ListDocumentBlocksParams{
		DocumentID: "doxcn123",
		PageSize:   50,
	})
	if err != nil {
		t.Fatalf("ListDocumentBlocks() error = %v", err)
	}
	if !result.HasMore || result.PageToken != "next-token" {
		t.Fatalf("pagination = %+v", result)
	}
	if len(result.Items) != 1 {
		t.Fatalf("items len = %d", len(result.Items))
	}
	item := result.Items[0]
	if item.BlockID != "b1" || item.BlockType != 2 || item.Text != "hello world" {
		t.Fatalf("item = %+v", item)
	}
}

func TestListDocumentBlocksRejectsMissingDocumentID(t *testing.T) {
	t.Parallel()
	client := NewClient(Config{Enabled: true, BaseURL: "https://example.test", AppID: "a", AppSecret: "s"})
	if _, err := client.ListDocumentBlocks(context.Background(), ListDocumentBlocksParams{}); err == nil {
		t.Fatal("expected error for empty document_id")
	}
}

func TestListDocumentBlocksNotReady(t *testing.T) {
	t.Parallel()
	client := NewClient(Config{})
	if _, err := client.ListDocumentBlocks(context.Background(), ListDocumentBlocksParams{DocumentID: "x"}); err == nil {
		t.Fatal("expected not ready error")
	}
}

func TestExtractBlockPlainTextIgnoresStyleNoise(t *testing.T) {
	t.Parallel()
	raw := json.RawMessage(`{
		"block_id":"b1",
		"block_type":3,
		"heading1":{
			"elements":[{
				"text_run":{"content":"Title","text_element_style":{"bold":true}},
				"mention_doc":{"title":"Linked Doc"}
			}]
		}
	}`)
	block, err := projectDocumentBlock(raw)
	if err != nil {
		t.Fatal(err)
	}
	if block.Text != "Title Linked Doc" {
		t.Fatalf("text = %q", block.Text)
	}
}
