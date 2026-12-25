package handler

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/middleware"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/mcptoken"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

type inMemoryMCPTokenRepo struct {
	mu      sync.Mutex
	records map[string]*mcptoken.MCPPersonalTokenRecord
}

func newInMemoryMCPTokenRepo() *inMemoryMCPTokenRepo {
	return &inMemoryMCPTokenRepo{records: make(map[string]*mcptoken.MCPPersonalTokenRecord)}
}

func (r *inMemoryMCPTokenRepo) Create(_ context.Context, rec *mcptoken.MCPPersonalTokenRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *rec
	r.records[rec.ID] = &cp
	return nil
}

func (r *inMemoryMCPTokenRepo) ListByUser(_ context.Context, userID string) ([]mcptoken.MCPPersonalTokenRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []mcptoken.MCPPersonalTokenRecord
	for _, rec := range r.records {
		if rec.UserID == userID {
			out = append(out, *rec)
		}
	}
	return out, nil
}

func (r *inMemoryMCPTokenRepo) FindByIDForUser(_ context.Context, userID, tokenID string) (*mcptoken.MCPPersonalTokenRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.records[tokenID]
	if !ok || rec.UserID != userID {
		return nil, mcptoken.ErrMCPTokenNotFound
	}
	cp := *rec
	return &cp, nil
}

func (r *inMemoryMCPTokenRepo) FindAuthByID(_ context.Context, tokenID string) (*mcptoken.MCPPersonalTokenAuthRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.records[tokenID]
	if !ok {
		return nil, mcptoken.ErrMCPTokenNotFound
	}
	cp := *rec
	return &mcptoken.MCPPersonalTokenAuthRecord{Token: cp, UserActive: true}, nil
}

func (r *inMemoryMCPTokenRepo) Rotate(_ context.Context, userID, oldTokenID string, newRec *mcptoken.MCPPersonalTokenRecord, now time.Time) (*mcptoken.MCPPersonalTokenRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	oldRec, ok := r.records[oldTokenID]
	if !ok || oldRec.UserID != userID {
		return nil, mcptoken.ErrMCPTokenNotFound
	}
	if oldRec.Status != mcptoken.StatusActive || oldRec.RevokedAt != nil {
		return nil, mcptoken.ErrMCPTokenNotRotatable
	}
	if oldRec.ExpiresAt != nil && !oldRec.ExpiresAt.After(now) {
		return nil, mcptoken.ErrMCPTokenNotRotatable
	}
	oldRec.Status = mcptoken.StatusRevoked
	oldRec.RevokedAt = &now
	oldRec.UpdatedAt = now

	created := *newRec
	created.UserID = oldRec.UserID
	created.Name = oldRec.Name
	created.SpaceIDs = append([]string(nil), oldRec.SpaceIDs...)
	created.Status = mcptoken.StatusActive
	created.RotatedFromID = oldRec.ID
	if created.ExpiresAt == nil && oldRec.ExpiresAt != nil {
		exp := *oldRec.ExpiresAt
		created.ExpiresAt = &exp
	}
	created.CreatedAt = now
	created.UpdatedAt = now
	r.records[created.ID] = &created
	cp := created
	return &cp, nil
}

func (r *inMemoryMCPTokenRepo) Revoke(_ context.Context, userID, tokenID string, revokedAt time.Time) (*mcptoken.MCPPersonalTokenRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.records[tokenID]
	if !ok || rec.UserID != userID {
		return nil, mcptoken.ErrMCPTokenNotFound
	}
	rec.Status = mcptoken.StatusRevoked
	rec.RevokedAt = &revokedAt
	rec.UpdatedAt = revokedAt
	cp := *rec
	return &cp, nil
}

func (r *inMemoryMCPTokenRepo) TouchLastUsed(_ context.Context, tokenID string, usedAt time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if rec, ok := r.records[tokenID]; ok {
		rec.LastUsedAt = &usedAt
	}
	return nil
}

type stubMCPSpaceIDQueryRepo struct {
	taskSpaces map[string]string
}

func (s stubMCPSpaceIDQueryRepo) GetSpaceIDByUserGroupID(context.Context, string) (string, error) {
	return "", nil
}
func (s stubMCPSpaceIDQueryRepo) GetSpaceIDByBusinessID(context.Context, string) (string, error) {
	return "", nil
}
func (s stubMCPSpaceIDQueryRepo) GetSpaceIDByPermissionGroupID(context.Context, string) (string, error) {
	return "", nil
}
func (s stubMCPSpaceIDQueryRepo) GetSpaceIDByTaskID(_ context.Context, taskID string) (string, error) {
	return s.taskSpaces[taskID], nil
}

type stubMCPBusinessScopeRepo struct {
	userSpaces map[string][]string
}

func (s stubMCPBusinessScopeRepo) GetAllBusinessIDs(context.Context) ([]string, error) { return nil, nil }
func (s stubMCPBusinessScopeRepo) GetAllSpaceIDs(context.Context) ([]string, error)    { return nil, nil }
func (s stubMCPBusinessScopeRepo) GetManagedSpaceIDs(_ context.Context, userID string) ([]string, error) {
	return s.userSpaces[userID], nil
}
func (s stubMCPBusinessScopeRepo) GetBusinessIDsBySpaceIDs(context.Context, []string) ([]string, error) {
	return nil, nil
}
func (s stubMCPBusinessScopeRepo) GetBusinessIDsByUserID(context.Context, string) ([]string, error) {
	return nil, nil
}
func (s stubMCPBusinessScopeRepo) GetSpaceIDsByBusinessIDs(context.Context, []string) ([]string, error) {
	return nil, nil
}
func (s stubMCPBusinessScopeRepo) GetDefaultSpaceIDs(context.Context) ([]string, error) { return nil, nil }

type stubMCPSkillsModel struct {
	model.SkillsModel
	byID map[string]*model.Skills
}

func (s stubMCPSkillsModel) FindOne(_ context.Context, id string) (*model.Skills, error) {
	if row, ok := s.byID[id]; ok {
		return row, nil
	}
	return nil, model.ErrNotFound
}
func (s stubMCPSkillsModel) FindOneBySkillKey(_ context.Context, key string) (*model.Skills, error) {
	if row, ok := s.byID[key]; ok {
		return row, nil
	}
	return nil, model.ErrNotFound
}

func TestMCPPersonalTokenLifecycleAndFourInnerRoutesEndToEnd(t *testing.T) {
	// Prepare a temporary skill file inside a temp working directory for GetSkillContent.
	tmpDir := t.TempDir()
	skillRel := filepath.Join("testdata", "skill.md")
	if err := os.MkdirAll(filepath.Join(tmpDir, "testdata"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, skillRel), []byte("# ShipHelm Skill"), 0o644); err != nil {
		t.Fatal(err)
	}
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	svcCtx, taskRepo := newTaskTestServiceContext()
	mustSeedTask(t, taskRepo, types.Task{ID: "task-a", Status: "created", BusinessContext: &types.TaskBusinessContext{SpaceID: "space-a"}})
	mustSeedTask(t, taskRepo, types.Task{ID: "task-b", Status: "created", BusinessContext: &types.TaskBusinessContext{SpaceID: "space-b"}})

	tokenRepo := newInMemoryMCPTokenRepo()
	svcCtx.MCPPersonalTokenRepo = tokenRepo
	svcCtx.SpaceIDQueryRepo = stubMCPSpaceIDQueryRepo{
		taskSpaces: map[string]string{"task-a": "space-a", "task-b": "space-b"},
	}
	svcCtx.BusinessScopeRepo = stubMCPBusinessScopeRepo{
		userSpaces: map[string][]string{"user-a": {"space-a"}, "user-b": {"space-b"}},
	}
	svcCtx.SkillsModel = stubMCPSkillsModel{
		byID: map[string]*model.Skills{
			"skill-a": {
				Id:       "skill-a",
				SkillKey: "skill-a",
				SpaceId:  sql.NullString{String: "space-a", Valid: true},
				Extra:    `{"source":"testdata/skill.md"}`,
			},
		},
	}

	// 1. User A cannot create a token scoped to unauthorized space-b -> 403.
	createForbiddenReq := httptest.NewRequest(http.MethodPost, "/api/mcp/tokens", strings.NewReader(`{"name":"Cross Space","space_ids":["space-b"]}`))
	createForbiddenReq = createForbiddenReq.WithContext(context.WithValue(createForbiddenReq.Context(), ctxkey.UserIDKey, "user-a"))
	createForbiddenRec := httptest.NewRecorder()
	CreateMCPPersonalTokenHandler(svcCtx).ServeHTTP(createForbiddenRec, createForbiddenReq)
	if createForbiddenRec.Code != http.StatusForbidden {
		t.Fatalf("create unauthorized space status=%d body=%s", createForbiddenRec.Code, createForbiddenRec.Body.String())
	}

	// 2. User A creates a valid personal MCP token for space-a -> 201 with plaintext returned once.
	createReq := httptest.NewRequest(http.MethodPost, "/api/mcp/tokens", strings.NewReader(`{"name":"Local IDE","space_ids":["space-a"],"expires_in_days":30}`))
	createReq = createReq.WithContext(context.WithValue(createReq.Context(), ctxkey.UserIDKey, "user-a"))
	createRec := httptest.NewRecorder()
	CreateMCPPersonalTokenHandler(svcCtx).ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", createRec.Code, createRec.Body.String())
	}
	if createRec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected Cache-Control: no-store, got %q", createRec.Header().Get("Cache-Control"))
	}
	var createEnv struct {
		Data types.MCPPersonalTokenSecretResponse `json:"data"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &createEnv); err != nil {
		t.Fatal(err)
	}
	tokenV1 := createEnv.Data.Token
	tokenIDV1 := createEnv.Data.Item.ID
	if !mcptoken.HasPrefix(tokenV1) || tokenIDV1 == "" {
		t.Fatalf("invalid created token payload: %+v", createEnv.Data)
	}

	// 3. Listing returns redacted prefix ONLY (never plaintext).
	listReq := httptest.NewRequest(http.MethodGet, "/api/mcp/tokens", nil)
	listReq = listReq.WithContext(context.WithValue(listReq.Context(), ctxkey.UserIDKey, "user-a"))
	listRec := httptest.NewRecorder()
	ListMCPPersonalTokensHandler(svcCtx).ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", listRec.Code, listRec.Body.String())
	}
	if strings.Contains(listRec.Body.String(), tokenV1) {
		t.Fatal("list response leaked plaintext token")
	}
	if !strings.Contains(listRec.Body.String(), createEnv.Data.Item.TokenPrefix) {
		t.Fatalf("list response missing token_prefix: %s", listRec.Body.String())
	}

	// 4. Mount real Inner routes and verify ALL FOUR MCP endpoints with Bearer tokenV1.
	innerServer := rest.MustNewServer(rest.RestConf{Host: "127.0.0.1", Port: 0})
	defer innerServer.Stop()
	RegisterInnerRoutes(innerServer, svcCtx)
	innerRouter := middleware.NewInternalAdminRouter()
	for _, route := range innerServer.Routes() {
		if err := innerRouter.Handle(route.Method, route.Path, route.Handler); err != nil {
			t.Fatal(err)
		}
	}

	callInner := func(method, path, body, bearer, cookie, spoofHeader string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		if spoofHeader != "" {
			req.Header.Set("X-User-Id", spoofHeader)
		}
		rec := httptest.NewRecorder()
		innerRouter.ServeHTTP(rec, req)
		return rec
	}

	if rec := callInner(http.MethodGet, "/internal/v1/tasks/task-a", "", tokenV1, "", ""); rec.Code != http.StatusOK {
		t.Fatalf("GET task-a status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := callInner(http.MethodPost, "/internal/v1/tasks/task-a/status", `{"status":"running","note":"started"}`, tokenV1, "", ""); rec.Code != http.StatusOK {
		t.Fatalf("POST task-a/status status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := callInner(http.MethodPost, "/internal/v1/tasks/task-a/result", `{"result_text":"done","summary":"ok"}`, tokenV1, "", ""); rec.Code != http.StatusOK {
		t.Fatalf("POST task-a/result status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := callInner(http.MethodGet, "/internal/v1/skills/skill-a/content", "", tokenV1, "", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ShipHelm Skill") {
		t.Fatalf("GET skill-a/content status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 5. Security negative checks on Inner routes:
	// - No token / Web Cookie only -> 401
	if rec := callInner(http.MethodGet, "/internal/v1/tasks/task-a", "", "", "aicp_token=web-cookie", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("cookie-only status=%d, want 401", rec.Code)
	}
	// - Cross-space task-b -> 403
	if rec := callInner(http.MethodGet, "/internal/v1/tasks/task-b", "", tokenV1, "", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-space task-b status=%d, want 403", rec.Code)
	}
	// - Spoofed X-User-Id -> 403
	if rec := callInner(http.MethodGet, "/internal/v1/tasks/task-a", "", tokenV1, "", "user-b"); rec.Code != http.StatusForbidden {
		t.Fatalf("spoofed X-User-Id status=%d, want 403", rec.Code)
	}

	// 6. Cross-user revoke/rotate by user-b -> 404 (denied without leaking existence).
	crossRevokeReq := httptest.NewRequest(http.MethodPost, "/api/mcp/tokens/"+tokenIDV1+"/revoke", nil)
	crossRevokeReq = crossRevokeReq.WithContext(context.WithValue(crossRevokeReq.Context(), ctxkey.UserIDKey, "user-b"))
	crossRevokeReq = pathvar.WithVars(crossRevokeReq, map[string]string{"id": tokenIDV1})
	crossRevokeRec := httptest.NewRecorder()
	RevokeMCPPersonalTokenHandler(svcCtx).ServeHTTP(crossRevokeRec, crossRevokeReq)
	if crossRevokeRec.Code != http.StatusNotFound {
		t.Fatalf("cross-user revoke status=%d, want 404", crossRevokeRec.Code)
	}

	// 7. Rotate tokenV1 -> tokenV2; tokenV1 immediately becomes 401, tokenV2 works!
	rotateReq := httptest.NewRequest(http.MethodPost, "/api/mcp/tokens/"+tokenIDV1+"/rotate", strings.NewReader(`{}`))
	rotateReq = rotateReq.WithContext(context.WithValue(rotateReq.Context(), ctxkey.UserIDKey, "user-a"))
	rotateReq = pathvar.WithVars(rotateReq, map[string]string{"id": tokenIDV1})
	rotateRec := httptest.NewRecorder()
	RotateMCPPersonalTokenHandler(svcCtx).ServeHTTP(rotateRec, rotateReq)
	if rotateRec.Code != http.StatusOK {
		t.Fatalf("rotate status=%d body=%s", rotateRec.Code, rotateRec.Body.String())
	}
	var rotateEnv struct {
		Data types.MCPPersonalTokenSecretResponse `json:"data"`
	}
	if err := json.Unmarshal(rotateRec.Body.Bytes(), &rotateEnv); err != nil {
		t.Fatal(err)
	}
	tokenV2 := rotateEnv.Data.Token
	tokenIDV2 := rotateEnv.Data.Item.ID
	if tokenV2 == tokenV1 || rotateEnv.Data.Item.RotatedFromID != tokenIDV1 || rotateEnv.Data.RevokedTokenID != tokenIDV1 {
		t.Fatalf("unexpected rotate response: %+v", rotateEnv.Data)
	}
	if rec := callInner(http.MethodGet, "/internal/v1/tasks/task-a", "", tokenV1, "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("rotated-out tokenV1 status=%d, want 401", rec.Code)
	}
	if rec := callInner(http.MethodGet, "/internal/v1/tasks/task-a", "", tokenV2, "", ""); rec.Code != http.StatusOK {
		t.Fatalf("new tokenV2 status=%d, want 200", rec.Code)
	}

	// 8. Revoke tokenV2 -> immediately 401 on Inner routes!
	revokeReq := httptest.NewRequest(http.MethodPost, "/api/mcp/tokens/"+tokenIDV2+"/revoke", nil)
	revokeReq = revokeReq.WithContext(context.WithValue(revokeReq.Context(), ctxkey.UserIDKey, "user-a"))
	revokeReq = pathvar.WithVars(revokeReq, map[string]string{"id": tokenIDV2})
	revokeRec := httptest.NewRecorder()
	RevokeMCPPersonalTokenHandler(svcCtx).ServeHTTP(revokeRec, revokeReq)
	if revokeRec.Code != http.StatusOK {
		t.Fatalf("revoke status=%d body=%s", revokeRec.Code, revokeRec.Body.String())
	}
	if rec := callInner(http.MethodGet, "/internal/v1/tasks/task-a", "", tokenV2, "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked tokenV2 status=%d, want 401", rec.Code)
	}
}
