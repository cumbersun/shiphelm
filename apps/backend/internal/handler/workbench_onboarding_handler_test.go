package handler

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWorkbenchOnboardingHTTPIdentityAndCompletion(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("CREATE TABLE user_workbench_onboarding (user_id TEXT NOT NULL, version INTEGER NOT NULL, completed_at DATETIME NOT NULL, PRIMARY KEY(user_id,version))").Error; err != nil {
		t.Fatal(err)
	}
	handler := WorkbenchOnboardingHandler(&svc.ServiceContext{DefaultDB: db})
	call := func(method, user string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/user/workbench-onboarding", strings.NewReader(`{"userId":"victim"}`))
		r.Header.Set("X-User-Id", "victim")
		if user != "" {
			r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, user))
		}
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}
	if w := call(http.MethodPut, ""); w.Code != 401 {
		t.Fatalf("header bypass: %d", w.Code)
	}
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodPut, http.MethodGet} {
		w := call(method, "actor")
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", method, w.Code, w.Body)
		}
	}
	for user, want := range map[string]bool{"actor": true, "victim": false} {
		w := call(http.MethodGet, user)
		var body struct {
			Data struct {
				Completed bool `json:"completed"`
				Version   int  `json:"version"`
			} `json:"data"`
		}
		if err = json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Data.Completed != want || body.Data.Version != 1 {
			t.Fatalf("%s: %s", user, w.Body)
		}
	}
}
