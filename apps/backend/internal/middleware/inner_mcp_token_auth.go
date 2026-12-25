package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/mcptoken"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

// NewInnerMCPTokenAuthMiddleware enforces independent personal MCP token (shmcp_)
// authentication, anti-spoofing, and space-level authorization on Inner /internal/v1/*
// MCP tool routes. It rejects Web session cookies, Gateway device tokens, and legacy
// amcp_ API credentials, and never honors LocalAuthBypass/DisableMiddleware.
func NewInnerMCPTokenAuthMiddleware(svcCtx *svc.ServiceContext) rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// Redact sensitive headers on the outer request before any downstream handler
			// or go-zero error logger can inspect or dump it.
			var authRequest *http.Request
			for _, header := range []string{"Authorization", "Cookie", agentMCPServiceTokenHeader} {
				if len(r.Header.Values(header)) == 0 {
					continue
				}
				if authRequest == nil {
					authRequest = r.Clone(r.Context())
				}
				r.Header.Set(header, "[redacted]")
			}
			if authRequest != nil {
				r = authRequest
			}

			tokenRepo := resolveMCPTokenRepo(svcCtx)
			if tokenRepo == nil {
				writeInnerMCPError(r, w, http.StatusServiceUnavailable, "mcp token authentication unavailable")
				return
			}

			bearer := readBearerToken(r)
			if bearer == "" || !mcptoken.HasPrefix(bearer) {
				writeInnerMCPError(r, w, http.StatusUnauthorized, "valid personal mcp bearer token is required")
				return
			}
			tokenID := mcptoken.ParseTokenID(bearer)
			if tokenID == "" {
				writeInnerMCPError(r, w, http.StatusUnauthorized, "mcp token is invalid")
				return
			}

			authRec, err := tokenRepo.FindAuthByID(r.Context(), tokenID)
			if err != nil {
				if errors.Is(err, mcptoken.ErrMCPTokenNotFound) {
					writeInnerMCPError(r, w, http.StatusUnauthorized, "mcp token is invalid")
					return
				}
				logx.WithContext(r.Context()).Errorf("[inner-mcp-auth] token lookup failed token_id=%s err=%s", tokenID, mcptoken.Redact(err.Error()))
				writeInnerMCPError(r, w, http.StatusServiceUnavailable, "mcp token verification failed")
				return
			}

			now := nowUTC()
			if authRec == nil || !authRec.UserActive {
				writeInnerMCPError(r, w, http.StatusUnauthorized, "mcp token is invalid")
				return
			}
			tok := authRec.Token
			if strings.TrimSpace(tok.Status) != mcptoken.StatusActive || tok.RevokedAt != nil {
				writeInnerMCPError(r, w, http.StatusUnauthorized, "mcp token has been revoked")
				return
			}
			if tok.ExpiresAt != nil && !tok.ExpiresAt.After(now) {
				writeInnerMCPError(r, w, http.StatusUnauthorized, "mcp token has expired")
				return
			}
			if !mcptoken.VerifyHash(tok.TokenHash, bearer) {
				writeInnerMCPError(r, w, http.StatusUnauthorized, "mcp token is invalid")
				return
			}

			verifiedUserID := strings.TrimSpace(tok.UserID)
			if verifiedUserID == "" {
				writeInnerMCPError(r, w, http.StatusUnauthorized, "mcp token is invalid")
				return
			}

			// Anti-spoofing: reject mismatched X-User-Id header, query user_id, or top-level JSON body user_id.
			if spoofed, source := detectInnerMCPSpoofedUserID(r, verifiedUserID); spoofed {
				logx.WithContext(r.Context()).Errorf("[security] inner mcp user_id spoof attempt: source=%s token_id=%s user=%s path=%s", source, tok.ID, verifiedUserID, r.URL.Path)
				writeInnerMCPError(r, w, http.StatusForbidden, "forbidden: caller identity mismatch")
				return
			}

			// Enforce space-level isolation for task and skill routes.
			if status, msg := authorizeInnerMCPResource(r, svcCtx, verifiedUserID, tok.SpaceIDs); status != 0 {
				writeInnerMCPError(r, w, status, msg)
				return
			}

			// Best-effort last_used_at update; never log plaintext token.
			if err := tokenRepo.TouchLastUsed(r.Context(), tok.ID, now); err != nil {
				logx.WithContext(r.Context()).Errorf("[inner-mcp-auth] touch last_used_at failed token_id=%s err=%s", tok.ID, mcptoken.Redact(err.Error()))
			}

			// Defense-in-depth: also redact sensitive headers on the cloned request
			// passed to downstream handlers/middlewares so plaintext credentials never propagate.
			for _, header := range []string{"Authorization", "Cookie", agentMCPServiceTokenHeader} {
				if len(r.Header.Values(header)) > 0 {
					r.Header.Set(header, "[redacted]")
				}
			}

			ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, verifiedUserID)
			ctx = context.WithValue(ctx, ctxkey.MCPTokenAuthKey, ctxkey.MCPTokenAuth{
				TokenID:  tok.ID,
				UserID:   verifiedUserID,
				SpaceIDs: tok.SpaceIDs,
			})
			next(w, r.WithContext(ctx))
		}
	}
}

// ResolveUserAuthorizedSpaces computes the user's live authorized spaces using
// RoleAssignmentsModel and BusinessScopeRepo. When RBAC repositories are not
// configured (e.g., isolated unit tests), resolved is false.
func ResolveUserAuthorizedSpaces(ctx context.Context, svcCtx *svc.ServiceContext, userID string) (isSystemAdmin bool, spaces map[string]struct{}, resolved bool, err error) {
	if svcCtx == nil {
		return false, nil, false, nil
	}
	if svcCtx.RoleAssignmentsModel != nil {
		admin, rErr := svcCtx.RoleAssignmentsModel.IsSystemAdmin(ctx, userID)
		if rErr != nil {
			return false, nil, false, rErr
		}
		isSystemAdmin = admin
	}
	if isSystemAdmin {
		return true, nil, true, nil
	}
	if svcCtx.BusinessScopeRepo == nil {
		return false, nil, false, nil
	}

	spaces = make(map[string]struct{})
	addSpaces := func(ids []string) {
		for _, id := range ids {
			if trimmed := strings.TrimSpace(id); trimmed != "" {
				spaces[trimmed] = struct{}{}
			}
		}
	}

	if managed, mErr := svcCtx.BusinessScopeRepo.GetManagedSpaceIDs(ctx, userID); mErr != nil {
		return false, nil, false, mErr
	} else {
		addSpaces(managed)
	}
	if bizIDs, bErr := svcCtx.BusinessScopeRepo.GetBusinessIDsByUserID(ctx, userID); bErr != nil {
		return false, nil, false, bErr
	} else if len(bizIDs) > 0 {
		if memberSpaces, sErr := svcCtx.BusinessScopeRepo.GetSpaceIDsByBusinessIDs(ctx, bizIDs); sErr != nil {
			return false, nil, false, sErr
		} else {
			addSpaces(memberSpaces)
		}
	}
	if defaultSpaces, dErr := svcCtx.BusinessScopeRepo.GetDefaultSpaceIDs(ctx); dErr == nil {
		addSpaces(defaultSpaces)
	}
	return false, spaces, true, nil
}

func resolveEffectiveMCPSpaces(ctx context.Context, svcCtx *svc.ServiceContext, userID string, tokenSpaceIDs []string) (allowAll bool, allowed map[string]struct{}, err error) {
	isAdmin, userSpaces, rbacResolved, err := ResolveUserAuthorizedSpaces(ctx, svcCtx, userID)
	if err != nil {
		return false, nil, err
	}

	// Token explicitly restricts spaces: never exceed tokenSpaceIDs, and if RBAC
	// is available for a non-admin user, intersect with live user spaces so revoked
	// space memberships take effect immediately.
	if len(tokenSpaceIDs) > 0 {
		allowed = make(map[string]struct{}, len(tokenSpaceIDs))
		for _, raw := range tokenSpaceIDs {
			sid := strings.TrimSpace(raw)
			if sid == "" {
				continue
			}
			if rbacResolved && !isAdmin {
				if _, ok := userSpaces[sid]; !ok {
					continue
				}
			}
			allowed[sid] = struct{}{}
		}
		return false, allowed, nil
	}

	// Token has no explicit space restriction: derive from live user authorization.
	if isAdmin {
		return true, nil, nil
	}
	if rbacResolved {
		return false, userSpaces, nil
	}
	// Fail closed if neither token spaces nor RBAC scope can be determined.
	return false, map[string]struct{}{}, nil
}

func authorizeInnerMCPResource(r *http.Request, svcCtx *svc.ServiceContext, userID string, tokenSpaceIDs []string) (int, string) {
	allowAll, allowedSpaces, err := resolveEffectiveMCPSpaces(r.Context(), svcCtx, userID, tokenSpaceIDs)
	if err != nil {
		logx.WithContext(r.Context()).Errorf("[inner-mcp-auth] resolve space scope failed user=%s err=%s", userID, mcptoken.Redact(err.Error()))
		return http.StatusServiceUnavailable, "space authorization unavailable"
	}

	vars := pathvar.Vars(r)
	if taskID := strings.TrimSpace(vars["task_id"]); taskID != "" {
		return authorizeInnerMCPTask(r.Context(), svcCtx, taskID, allowAll, allowedSpaces)
	}
	if skillID := strings.TrimSpace(vars["skill_id"]); skillID != "" {
		return authorizeInnerMCPSkill(r.Context(), svcCtx, skillID, allowAll, allowedSpaces)
	}
	return 0, ""
}

func authorizeInnerMCPTask(ctx context.Context, svcCtx *svc.ServiceContext, taskID string, allowAll bool, allowedSpaces map[string]struct{}) (int, string) {
	if allowAll {
		return 0, ""
	}
	var taskSpaceID string
	if svcCtx != nil && svcCtx.SpaceIDQueryRepo != nil {
		sid, err := svcCtx.SpaceIDQueryRepo.GetSpaceIDByTaskID(ctx, taskID)
		if err != nil {
			logx.WithContext(ctx).Errorf("[inner-mcp-auth] task space lookup failed task_id=%s err=%s", taskID, mcptoken.Redact(err.Error()))
			return http.StatusServiceUnavailable, "task space authorization unavailable"
		}
		taskSpaceID = strings.TrimSpace(sid)
	}
	if taskSpaceID == "" && svcCtx != nil && svcCtx.TaskRepo != nil {
		t, err := svcCtx.TaskRepo.Get(ctx, taskID)
		if err != nil {
			if errors.Is(err, repo.ErrTaskNotFound) {
				// Let handler return canonical 404.
				return 0, ""
			}
			return 0, ""
		}
		if t.BusinessContext != nil {
			taskSpaceID = strings.TrimSpace(t.BusinessContext.SpaceID)
		}
	}
	if taskSpaceID == "" {
		// If SpaceIDQueryRepo returned empty and TaskRepo is nil or task has no space,
		// fail closed for space-scoped tokens.
		if svcCtx != nil && svcCtx.TaskRepo != nil {
			if _, err := svcCtx.TaskRepo.Get(ctx, taskID); errors.Is(err, repo.ErrTaskNotFound) {
				return 0, ""
			}
		}
		return http.StatusForbidden, "forbidden: task is outside authorized space scope"
	}
	if _, ok := allowedSpaces[taskSpaceID]; !ok {
		return http.StatusForbidden, "forbidden: task is outside authorized space scope"
	}
	return 0, ""
}

func authorizeInnerMCPSkill(ctx context.Context, svcCtx *svc.ServiceContext, skillID string, allowAll bool, allowedSpaces map[string]struct{}) (int, string) {
	if allowAll || svcCtx == nil || svcCtx.SkillsModel == nil {
		return 0, ""
	}
	row, err := svcCtx.SkillsModel.FindOne(ctx, skillID)
	if errors.Is(err, model.ErrNotFound) {
		row, err = svcCtx.SkillsModel.FindOneBySkillKey(ctx, skillID)
	}
	if errors.Is(err, model.ErrNotFound) {
		// Let handler return canonical 404.
		return 0, ""
	}
	if err != nil {
		logx.WithContext(ctx).Errorf("[inner-mcp-auth] skill lookup failed skill_id=%s err=%s", skillID, mcptoken.Redact(err.Error()))
		return http.StatusServiceUnavailable, "skill authorization unavailable"
	}
	if row == nil || !row.SpaceId.Valid || strings.TrimSpace(row.SpaceId.String) == "" {
		// Global skills (space_id IS NULL) are accessible to any authenticated MCP user.
		return 0, ""
	}
	skillSpaceID := strings.TrimSpace(row.SpaceId.String)
	if _, ok := allowedSpaces[skillSpaceID]; !ok {
		return http.StatusForbidden, "forbidden: skill is outside authorized space scope"
	}
	return 0, ""
}

func detectInnerMCPSpoofedUserID(r *http.Request, verifiedUserID string) (bool, string) {
	if spoofed, _ := checkIdentitySpoof(r, verifiedUserID); spoofed {
		return true, "header:X-User-Id"
	}
	if qUID := strings.TrimSpace(r.URL.Query().Get("user_id")); qUID != "" && qUID != verifiedUserID {
		return true, "query:user_id"
	}
	if r.Body != nil && (r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch) {
		raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err == nil {
			r.Body = io.NopCloser(bytes.NewReader(raw))
			if len(bytes.TrimSpace(raw)) > 0 {
				var obj map[string]any
				if json.Unmarshal(raw, &obj) == nil {
					if rawUID, exists := obj["user_id"]; exists {
						if bodyUID, ok := rawUID.(string); !ok || strings.TrimSpace(bodyUID) != verifiedUserID {
							return true, "body:user_id"
						}
					}
				}
			}
		}
	}
	return false, ""
}

func resolveMCPTokenRepo(svcCtx *svc.ServiceContext) mcptoken.MCPPersonalTokenRepository {
	if svcCtx == nil {
		return nil
	}
	if svcCtx.MCPPersonalTokenRepo != nil {
		return svcCtx.MCPPersonalTokenRepo
	}
	if svcCtx.DefaultDB != nil {
		return mcptoken.NewMCPPersonalTokenRepository(svcCtx.DefaultDB)
	}
	return nil
}

func writeInnerMCPError(r *http.Request, w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"code":    status,
		"message": mcptoken.Redact(message),
		"data":    nil,
	})
	_ = lifecyclehttp.WriteError // keep package usage consistent if extended
}
