package larkopenapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchBitableRecordsReturnsItems(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/open-apis/auth/v3/tenant_access_token/internal"):
			_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"t-test","expire":7200}`))
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/open-apis/bitable/v1/apps/bascn123/tables/tbl456/records/search"):
			if got := r.Header.Get("Authorization"); got != "Bearer t-test" {
				t.Fatalf("Authorization = %q", got)
			}
			if r.URL.Query().Get("page_size") != "50" {
				t.Fatalf("page_size = %q", r.URL.Query().Get("page_size"))
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Fatalf("read body: %v", err)
			}
			var payload map[string]interface{}
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Fatalf("unmarshal body: %v", err)
			}
			if payload["view_id"] != "vew1" {
				t.Fatalf("view_id = %#v", payload["view_id"])
			}
			_, _ = w.Write([]byte(`{
				"code":0,
				"msg":"success",
				"data":{
					"has_more":true,
					"page_token":"next-token",
					"total":2,
					"items":[{
						"record_id":"rec1",
						"fields":{"职位":"初级销售员","销售额":10000.0}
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
	result, err := client.SearchBitableRecords(context.Background(), SearchBitableRecordsParams{
		AppToken:  "bascn123",
		TableID:   "tbl456",
		PageSize:  50,
		ViewID:    "vew1",
		FieldNames: []string{"职位", "销售额"},
		Filter: &BitableFilter{
			Conjunction: "and",
			Conditions: []BitableCondition{{
				FieldName: "职位",
				Operator:  "is",
				Value:     []string{"初级销售员"},
			}},
		},
	})
	if err != nil {
		t.Fatalf("SearchBitableRecords() error = %v", err)
	}
	if !result.HasMore || result.PageToken != "next-token" || result.Total != 2 {
		t.Fatalf("pagination = %+v", result)
	}
	if len(result.Items) != 1 || result.Items[0].RecordID != "rec1" {
		t.Fatalf("items = %+v", result.Items)
	}
	if result.Items[0].Fields["职位"] != "初级销售员" {
		t.Fatalf("fields = %+v", result.Items[0].Fields)
	}
}

func TestSearchBitableRecordsRejectsMissingParams(t *testing.T) {
	t.Parallel()
	client := NewClient(Config{Enabled: true, BaseURL: "https://example.test", AppID: "a", AppSecret: "s"})
	if _, err := client.SearchBitableRecords(context.Background(), SearchBitableRecordsParams{}); err == nil {
		t.Fatal("expected error for empty params")
	}
	if _, err := client.SearchBitableRecords(context.Background(), SearchBitableRecordsParams{AppToken: "bas"}); err == nil {
		t.Fatal("expected error for empty table_id")
	}
}

func TestSearchBitableRecordsNotReady(t *testing.T) {
	t.Parallel()
	client := NewClient(Config{})
	if _, err := client.SearchBitableRecords(context.Background(), SearchBitableRecordsParams{
		AppToken: "bas", TableID: "tbl",
	}); err == nil {
		t.Fatal("expected not ready error")
	}
}
