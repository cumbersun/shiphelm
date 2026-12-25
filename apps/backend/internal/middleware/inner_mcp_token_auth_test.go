package middleware

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/mcptoken"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

type stubMCPTokenRepo struct {
	mu      sync.Mutex
	records map[string]*mcptoken.MCPPersonalTokenAuthRecord
	touched map[string]time.Time
}

func newStubMCPTokenRepo() *stubMCPTokenRepo {
	return &stubMCPTokenRepo{
		records: make(map[string]*mcptoken.MCPPersonalTokenAuthRecord),
		touched: make(map[string]time.Time),
	}
}

func (s *stubMCPTokenRepo) seed(t *testing.T, tokenID, userID string, spaceIDs []string, status string, expiresAt, revokedAt *time.Time, userActive bool) string {
	t.Helper()
	plain, prefix, hash, err := mcptoken.Generate(tokenID)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[tokenID] = &mcptoken.MCPPersonalTokenAuthRecord{
		Token: mcptoken.MCPPersonalTokenRecord{
			ID:          tokenID,
			UserID:      userID,
			Name:        "test-token",
			TokenHash:   hash,
			TokenPrefix: prefix,
			SpaceIDs:    spaceIDs,
			Status:      status,
			ExpiresAt:   expiresAt,
			RevokedAt:   revokedAt,
			CreatedAt:   now,
			UpdatedAt:   now,
		},
		UserActive: userActive,
	}
	return plain
}

func (s *stubMCPTokenRepo) Create(context.Context, *mcptoken.MCPPersonalTokenRecord) error { return nil }
func (s *stubMCPTokenRepo) ListByUser(context.Context, string) ([]mcptoken.MCPPersonalTokenRecord, error) {
	return nil, nil
}
func (s *stubMCPTokenRepo) FindByIDForUser(context.Context, string, string) (*mcptoken.MCPPersonalTokenRecord, error) {
	return nil, mcptoken.ErrMCPTokenNotFound
}
func (s *stubMCPTokenRepo) FindAuthByID(_ context.Context, tokenID string) (*mcptoken.MCPPersonalTokenAuthRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.records[tokenID]
	if !ok {
		return nil, mcptoken.ErrMCPTokenNotFound
	}
	cp := *rec
	return &cp, nil
}
func (s *stubMCPTokenRepo) Rotate(context.Context, string, string, *mcptoken.MCPPersonalTokenRecord, time.Time) (*mcptoken.MCPPersonalTokenRecord, error) {
	return nil, mcptoken.ErrMCPTokenNotFound
}
func (s *stubMCPTokenRepo) Revoke(context.Context, string, string, time.Time) (*mcptoken.MCPPersonalTokenRecord, error) {
	return nil, mcptoken.ErrMCPTokenNotFound
}
func (s *stubMCPTokenRepo) TouchLastUsed(_ context.Context, tokenID string, usedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.touched[tokenID] = usedAt
	return nil
}

type stubSpaceIDQueryRepo struct {
	taskSpaces map[string]string
}

func (s stubSpaceIDQueryRepo) GetSpaceIDByUserGroupID(context.Context, string) (string, error) {
	return "", nil
}
func (s stubSpaceIDQueryRepo) GetSpaceIDByBusinessID(context.Context, string) (string, error) {
	return "", nil
}
func (s stubSpaceIDQueryRepo) GetSpaceIDByPermissionGroupID(context.Context, string) (string, error) {
	return "", nil
}
func (s stubSpaceIDQueryRepo) GetSpaceIDByTaskID(_ context.Context, taskID string) (string, error) {
	return s.taskSpaces[taskID], nil
}

type stubSkillsModel struct {
	model.SkillsModel
	byID map[string]*model.Skills
}

func (s stubSkillsModel) FindOne(_ context.Context, id string) (*model.Skills, error) {
	if row, ok := s.byID[id]; ok {
		return row, nil
	}
	return nil, model.ErrNotFound
}
func (s stubSkillsModel) FindOneBySkillKey(_ context.Context, key string) (*model.Skills, error) {
	if row, ok := s.byID[key]; ok {
		return row, nil
	}
	return nil, model.ErrNotFound
}

func TestInnerMCPTokenAuthMiddlewareSuccessAndRejectionCases(t *testing.T) {
	tokenRepo := newStubMCPTokenRepo()
	future := time.Now().UTC().Add(24 * time.Hour)
	past := time.Now().UTC().Add(-1 * time.Hour)
	revokedAt := time.Now().UTC().Add(-10 * time.Minute)

	activeToken := tokenRepo.seed(t, "11111111-1111-4111-8111-111111111111", "user-a", []string{"space-a"}, mcptoken.StatusActive, &future, nil, true)
	expiredToken := tokenRepo.seed(t, "22222222-2222-4222-8222-222222222222", "user-a", []string{"space-a"}, mcptoken.StatusActive, &past, nil, true)
	revokedToken := tokenRepo.seed(t, "33333333-3333-4333-8333-333333333333", "user-a", []string{"space-a"}, mcptoken.StatusRevoked, &future, &revokedAt, true)
	inactiveUserToken := tokenRepo.seed(t, "44444444-4444-4444-8444-444444444444", "user-disabled", []string{"space-a"}, mcptoken.StatusActive, &future, nil, false)

	svcCtx := &svc.ServiceContext{
		MCPPersonalTokenRepo: tokenRepo,
		SpaceIDQueryRepo: stubSpaceIDQueryRepo{
			taskSpaces: map[string]string{
				"task-a": "space-a",
				"task-b": "space-b",
			},
		},
		ModelStores: svc.ModelStores{
			SkillsModel: stubSkillsModel{
				byID: map[string]*model.Skills{
					"skill-a":      {Id: "skill-a", SpaceId: sql.NullString{String: "space-a", Valid: true}},
					"skill-b":      {Id: "skill-b", SpaceId: sql.NullString{String: "space-b", Valid: true}},
					"skill-global": {Id: "skill-global", SpaceId: sql.NullString{Valid: false}},
				},
			},
		},
	}
	svcCtx.Config.Mode = "dev"
	svcCtx.Config.Auth.DisableMiddleware = true // Must NEVER bypass Inner MCP token auth!
	svcCtx.Config.Auth.HookUserId = "dev-hook-user"

	mw := NewInnerMCPTokenAuthMiddleware(svcCtx)

	t.Run("valid token passes and derives user and space scope", func(t *testing.T) {
		var gotUserID string
		var gotAuth ctxkey.MCPTokenAuth
		var downstreamAuthHeader string
		h := mw(func(w http.ResponseWriter, r *http.Request) {
			gotUserID, _ = r.Context().Value(ctxkey.UserIDKey).(string)
			gotAuth, _ = ctxkey.GetMCPTokenAuth(r.Context())
			downstreamAuthHeader = r.Header.Get("Authorization")
			w.WriteHeader(http.StatusOK)
		})
		req := httptest.NewRequest(http.MethodGet, "/internal/v1/tasks/task-a", nil)
		req = pathvar.WithVars(req, map[string]string{"task_id": "task-a"})
		req.Header.Set("Authorization", "Bearer "+activeToken)
		rec := httptest.NewRecorder()

		h(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
		if gotUserID != "user-a" || gotAuth.UserID != "user-a" || gotAuth.TokenID != "11111111-1111-4111-8111-111111111111" {
			t.Fatalf("unexpected context identity: user=%q auth=%#v", gotUserID, gotAuth)
		}
		if downstreamAuthHeader != "[redacted]" {
			t.Fatalf("expected downstream Authorization header to be redacted, got %q", downstreamAuthHeader)
		}
		if _, touched := tokenRepo.touched[gotAuth.TokenID]; !touched {
			t.Fatal("expected last_used_at to be updated")
		}
	})

	tamperedSuffix := "0"
	if strings.HasSuffix(activeToken, "0") {
		tamperedSuffix = "1"
	}
	tamperedToken := activeToken[:len(activeToken)-1] + tamperedSuffix

	unauthCases := []struct {
		name   string
		header map[string]string
	}{
		{name: "missing credentials"},
		{name: "web session cookie only", header: map[string]string{"Cookie": "aicp_token=web-session-cookie-value"}},
		{name: "legacy amcp credential", header: map[string]string{"Authorization": "Bearer amcp_11111111111141118111111111111111_0123456789abcdef0123456789abcdef0123456789abcdef"}},
		{name: "gateway jwt token", header: map[string]string{"Authorization": "Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ1c2VyLWEifQ.signature"}},
		{name: "expired token", header: map[string]string{"Authorization": "Bearer " + expiredToken}},
		{name: "revoked token", header: map[string]string{"Authorization": "Bearer " + revokedToken}},
		{name: "inactive user token", header: map[string]string{"Authorization": "Bearer " + inactiveUserToken}},
		{name: "tampered secret hash mismatch", header: map[string]string{"Authorization": "Bearer " + tamperedToken}},
	}
	for _, tc := range unauthCases {
		t.Run("401_"+tc.name, func(t *testing.T) {
			called := false
			h := mw(func(w http.ResponseWriter, r *http.Request) {
				called = true
				w.WriteHeader(http.StatusOK)
			})
			req := httptest.NewRequest(http.MethodGet, "/internal/v1/tasks/task-a", nil)
			req = pathvar.WithVars(req, map[string]string{"task_id": "task-a"})
			for k, v := range tc.header {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			h(rec, req)
			if rec.Code != http.StatusUnauthorized || called {
				t.Fatalf("status=%d called=%v body=%s", rec.Code, called, rec.Body.String())
			}
		})
	}

	t.Run("403 cross-space task access", func(t *testing.T) {
		called := false
		h := mw(func(w http.ResponseWriter, r *http.Request) {
			called = true
			w.WriteHeader(http.StatusOK)
		})
		req := httptest.NewRequest(http.MethodGet, "/internal/v1/tasks/task-b", nil)
		req = pathvar.WithVars(req, map[string]string{"task_id": "task-b"})
		req.Header.Set("Authorization", "Bearer "+activeToken)
		rec := httptest.NewRecorder()
		h(rec, req)
		if rec.Code != http.StatusForbidden || called {
			t.Fatalf("status=%d called=%v body=%s", rec.Code, called, rec.Body.String())
		}
	})

	t.Run("403 cross-space skill access and 200 global skill", func(t *testing.T) {
		h := mw(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})
		reqB := httptest.NewRequest(http.MethodGet, "/internal/v1/skills/skill-b/content", nil)
		reqB = pathvar.WithVars(reqB, map[string]string{"skill_id": "skill-b"})
		reqB.Header.Set("Authorization", "Bearer "+activeToken)
		recB := httptest.NewRecorder()
		h(recB, reqB)
		if recB.Code != http.StatusForbidden {
			t.Fatalf("cross-space skill status=%d, want 403", recB.Code)
		}

		reqG := httptest.NewRequest(http.MethodGet, "/internal/v1/skills/skill-global/content", nil)
		reqG = pathvar.WithVars(reqG, map[string]string{"skill_id": "skill-global"})
		reqG.Header.Set("Authorization", "Bearer "+activeToken)
		recG := httptest.NewRecorder()
		h(recG, reqG)
		if recG.Code != http.StatusOK {
			t.Fatalf("global skill status=%d, want 200", recG.Code)
		}
	})

	spoofCases := []struct {
		name   string
		method string
		url    string
		header string
		body   string
	}{
		{name: "header X-User-Id", method: http.MethodGet, url: "/internal/v1/tasks/task-a", header: "user-b"},
		{name: "query user_id", method: http.MethodGet, url: "/internal/v1/tasks/task-a?user_id=user-b"},
		{name: "json body user_id", method: http.MethodPost, url: "/internal/v1/tasks/task-a/status", body: `{"status":"running","user_id":"user-b"}`},
	}
	for _, tc := range spoofCases {
		t.Run("403_spoof_"+tc.name, func(t *testing.T) {
			called := false
			h := mw(func(w http.ResponseWriter, r *http.Request) {
				called = true
				w.WriteHeader(http.StatusOK)
			})
			req := httptest.NewRequest(tc.method, tc.url, strings.NewReader(tc.body))
			req = pathvar.WithVars(req, map[string]string{"task_id": "task-a"})
			req.Header.Set("Authorization", "Bearer "+activeToken)
			if tc.header != "" {
				req.Header.Set("X-User-Id", tc.header)
			}
			rec := httptest.NewRecorder()
			h(rec, req)
			if rec.Code != http.StatusForbidden || called {
				t.Fatalf("status=%d called=%v body=%s", rec.Code, called, rec.Body.String())
			}
		})
	}
}

func TestInnerMCPTokenNeverLeaksInLogsOrRequestDump(t *testing.T) {
	tokenRepo := newStubMCPTokenRepo()
	future := time.Now().UTC().Add(24 * time.Hour)
	secretToken := tokenRepo.seed(t, "55555555-5555-4555-8555-555555555555", "user-a", []string{"space-a"}, mcptoken.StatusActive, &future, nil, true)

	var logBuf bytes.Buffer
	oldWriter := logx.Reset()
	logx.SetWriter(logx.NewWriter(&logBuf))
	defer logx.SetWriter(oldWriter)

	svcCtx := &svc.ServiceContext{
		MCPPersonalTokenRepo: tokenRepo,
		SpaceIDQueryRepo:     stubSpaceIDQueryRepo{taskSpaces: map[string]string{"task-b": "space-b"}},
	}
	mw := NewInnerMCPTokenAuthMiddleware(svcCtx)
	h := mw(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/internal/v1/tasks/task-b", nil)
	req = pathvar.WithVars(req, map[string]string{"task_id": "task-b"})
	req.Header.Set("Authorization", "Bearer "+secretToken)
	req.Header.Set("X-User-Id", "spoofed-user")
	rec := httptest.NewRecorder()

	h(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status=%d, want 403", rec.Code)
	}
	dump, err := httputil.DumpRequest(req, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(dump), secretToken) {
		t.Fatal("outer request dump leaked plaintext mcp token")
	}
	if strings.Contains(rec.Body.String(), secretToken) {
		t.Fatal("error response leaked plaintext mcp token")
	}
	if strings.Contains(logBuf.String(), secretToken) {
		t.Fatal("log output leaked plaintext mcp token")
	}
}
