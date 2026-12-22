package larkopenapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOwnMessageChangesUseExactLarkRequests(t *testing.T) {
	var got []string
	refuse := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "tenant_access_token") {
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"t","expire":7200}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(body))
		if refuse {
			fmt.Fprint(w, `{"code":230099,"msg":"private"}`)
			return
		}
		fmt.Fprint(w, `{"code":0}`)
	}))
	defer srv.Close()
	c := NewClient(Config{Enabled: true, AppID: "a", AppSecret: "s", BaseURL: srv.URL})
	ctx := context.Background()
	if err := c.UpdateCard(ctx, "om_1", `{"elements":[]}`); err != nil {
		t.Fatal(err)
	}
	if err := c.RecallMessage(ctx, "om_1"); err != nil {
		t.Fatal(err)
	}
	want := `PATCH /open-apis/im/v1/messages/om_1 {"content":"{\"elements\":[]}"}|DELETE /open-apis/im/v1/messages/om_1 `
	if strings.Join(got, "|") != want {
		t.Fatalf("requests=%q", got)
	}
	refuse = true
	if err := c.UpdateCard(ctx, "om_1", `{}`); err == nil || strings.Contains(err.Error(), "private") || !strings.Contains(err.Error(), "230099") {
		t.Fatalf("refusal=%v", err)
	}
	before := len(got)
	if c.UpdateCard(ctx, "om_1", `{`) == nil || c.RecallMessage(ctx, "") == nil || len(got) != before {
		t.Fatal("invalid request reached Lark")
	}
}
