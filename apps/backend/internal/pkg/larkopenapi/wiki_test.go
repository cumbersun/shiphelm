package larkopenapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGetWikiNodeReturnsNode(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/open-apis/auth/v3/tenant_access_token/internal"):
			_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"t-test","expire":7200}`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/open-apis/wiki/v2/spaces/get_node"):
			if got := r.Header.Get("Authorization"); got != "Bearer t-test" {
				t.Fatalf("Authorization = %q", got)
			}
			if r.URL.Query().Get("token") != "wikcn123" {
				t.Fatalf("token = %q", r.URL.Query().Get("token"))
			}
			_, _ = w.Write([]byte(`{
				"code":0,
				"msg":"success",
				"data":{
					"node":{
						"space_id":"6946843325487912356",
						"node_token":"wikcn123",
						"obj_token":"bascn456",
						"obj_type":"bitable",
						"parent_node_token":"wikcnParent",
						"node_type":"origin",
						"has_child":false,
						"title":"销售台账",
						"obj_create_time":"1642402428",
						"obj_edit_time":"1642402428",
						"node_create_time":"1642402428",
						"creator":"ou_xxxxx",
						"owner":"ou_yyyyy"
					}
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
	result, err := client.GetWikiNode(context.Background(), GetWikiNodeParams{Token: "wikcn123"})
	if err != nil {
		t.Fatalf("GetWikiNode() error = %v", err)
	}
	node := result.Node
	if node.NodeToken != "wikcn123" || node.ObjToken != "bascn456" || node.ObjType != "bitable" {
		t.Fatalf("node = %+v", node)
	}
	if node.Title != "销售台账" || node.HasChild {
		t.Fatalf("node meta = %+v", node)
	}
}

func TestGetWikiNodeRejectsMissingToken(t *testing.T) {
	t.Parallel()
	client := NewClient(Config{Enabled: true, BaseURL: "https://example.test", AppID: "a", AppSecret: "s"})
	if _, err := client.GetWikiNode(context.Background(), GetWikiNodeParams{}); err == nil {
		t.Fatal("expected error for empty token")
	}
}

func TestGetWikiNodeNotReady(t *testing.T) {
	t.Parallel()
	client := NewClient(Config{})
	if _, err := client.GetWikiNode(context.Background(), GetWikiNodeParams{Token: "wikcn1"}); err == nil {
		t.Fatal("expected not ready error")
	}
}

func TestGetWikiNodeHTTPFailureKeepsNumericCodeWithoutPrivateBody(t *testing.T) {
	const privateMarker = "private-resource-token-and-message"
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":99991672,"msg":"` + privateMarker + `"}`))
	})
	_, err := client.GetWikiNode(context.Background(), GetWikiNodeParams{Token: privateMarker})
	if err == nil || !strings.Contains(err.Error(), "status=400 code=99991672") {
		t.Fatalf("Wiki permission failure must retain its numeric API code: %v", err)
	}
	if strings.Contains(err.Error(), privateMarker) {
		t.Fatal("private upstream body or resource token exposed")
	}
}
