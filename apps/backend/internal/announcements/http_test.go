package announcements

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPostgresHTTPContract(t *testing.T) {
	s, ids := fixture(t)
	a := draft(t, s, ids[0])
	call := func(actor, action, method, path, body string, vars map[string]string) (int, map[string]any) {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, actor))
		r = pathvar.WithVars(r, vars)
		w := httptest.NewRecorder()
		s.Handler(action)(w, r)
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("cache header")
		}
		var response map[string]any
		if e := json.Unmarshal(w.Body.Bytes(), &response); e != nil {
			t.Fatal(e)
		}
		return w.Code, response
	}
	for _, action := range []string{"list", "users", "audits", "get", "recipients"} {
		code, _ := call(ids[2], action, http.MethodGet, "/?page=1&pageSize=2", "", map[string]string{"id": a.ID})
		if code != 200 {
			t.Fatalf("%s: %d", action, code)
		}
	}
	code, _ := call(ids[1], "get", "GET", "/", "", map[string]string{"id": a.ID})
	if code != 403 {
		t.Fatal(code)
	}
	code, _ = call(ids[0], "preview", "POST", "/", `{"expectedVersion":1,"unknown":true}`, map[string]string{"id": a.ID})
	if code != 400 {
		t.Fatal(code)
	}
	code, _ = call(ids[0], "list", "GET", "/?page=-1", "", nil)
	if code != 400 {
		t.Fatal(code)
	}
	for _, path := range []string{"/?from=bad", "/?action=member.created", "/?resourceId=bad"} {
		code, _ = call(ids[2], "audits", "GET", path, "", nil)
		if code != 400 {
			t.Fatalf("invalid audit filter %s accepted: %d", path, code)
		}
	}
	code, filtered := call(ids[2], "audits", "GET", "/?action=announcement.withdraw", "", nil)
	if code != 200 || filtered["data"].(map[string]any)["total"].(float64) != 0 {
		t.Fatal("audit action filter ignored", filtered)
	}

	// Module audit lookup must not reveal the bootstrap/access record.
	var auditID string
	s.DB.Table("console_audit_logs").Where("module_key='access'").Limit(1).Pluck("id", &auditID)
	code, _ = call(ids[2], "audit", "GET", "/", "", map[string]string{"id": auditID})
	if code != 404 {
		t.Fatal(code)
	}
	code, _ = call(ids[0], "get", "GET", "/", "", map[string]string{"id": uuid.NewString()})
	if code != 404 {
		t.Fatal(code)
	}
}
