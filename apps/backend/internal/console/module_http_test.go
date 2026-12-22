package console

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
)

func TestModuleHandlerRequiresIdentityAndAvailableStore(t *testing.T) {
	h := (&Store{}).ModuleHandler("harness", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("unauthorized request reached upstream")
	}))
	for _, actor := range []string{"", "user"} {
		r := httptest.NewRequest("GET", "/api/ish/admin/api/catalog", nil)
		r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, actor))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		want := http.StatusUnauthorized
		if actor != "" {
			want = http.StatusServiceUnavailable
		}
		if w.Code != want {
			t.Fatalf("actor=%q status=%d", actor, w.Code)
		}
	}
}

func TestPostgresHarnessModuleGuardChecksEveryRequest(t *testing.T) {
	s, ids := fixture(t)
	ctx := context.Background()
	if _, err := s.Bootstrap(ctx, ids[0], false, ""); err != nil {
		t.Fatal(err)
	}
	m, err := s.Save(ctx, ids[0], ids[2], Mutation{Role: "member", Status: "active", ModuleKeys: []string{"help"}}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	called := 0
	h := s.ModuleHandler("harness", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called++; w.WriteHeader(204) }))
	check := func(id string, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/ish/admin/api/drafts/publish-live", nil)
		r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, id))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("status=%d want=%d body=%s", w.Code, want, w.Body)
		}
	}
	check(ids[1], 403) // A product account alone does not grant Console access.
	check(ids[2], 403)
	check(ids[0], 204)
	m, err = s.Save(ctx, ids[0], ids[2], Mutation{Role: "member", Status: "active", ModuleKeys: []string{"harness"}, ExpectedVersion: m.Version}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	check(ids[2], 204)
	_, err = s.Save(ctx, ids[0], ids[2], Mutation{Role: "member", Status: "active", ModuleKeys: []string{}, ExpectedVersion: m.Version}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	check(ids[2], 403)
	if called != 2 {
		t.Fatalf("upstream called=%d", called)
	}
}
