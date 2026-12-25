package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/middleware"
	"gateai_aicp/apps/backend/internal/pkg/mcptoken"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/httpx"
)

type mcpPersonalTokenPath struct {
	ID string `path:"id"`
}

func resolveHandlerMCPTokenRepo(svcCtx *svc.ServiceContext) repo.MCPPersonalTokenRepository {
	if svcCtx == nil {
		return nil
	}
	if svcCtx.MCPPersonalTokenRepo != nil {
		return svcCtx.MCPPersonalTokenRepo
	}
	if svcCtx.DefaultDB != nil {
		return repo.NewMCPPersonalTokenRepository(svcCtx.DefaultDB)
	}
	return nil
}

func setNoStoreSecretHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
}

// ListMCPPersonalTokensHandler lists the authenticated user's personal MCP tokens
// with redacted prefixes only (never returning plaintext or hash).
func ListMCPPersonalTokensHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, err := logic.GetUserIDFromCtx(r.Context())
		if err != nil || strings.TrimSpace(userID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "authentication is required")
			return
		}
		tokenRepo := resolveHandlerMCPTokenRepo(svcCtx)
		if tokenRepo == nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "mcp token store is unavailable")
			return
		}
		records, err := tokenRepo.ListByUser(r.Context(), strings.TrimSpace(userID))
		if err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", mcptoken.Redact(err.Error()))
			return
		}
		items := make([]types.MCPPersonalTokenItem, 0, len(records))
		for _, rec := range records {
			items = append(items, toMCPPersonalTokenItem(rec))
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, types.MCPPersonalTokenListResponse{
			Items: items,
			Total: len(items),
		})
	}
}

// CreateMCPPersonalTokenHandler issues a new personal MCP token for the authenticated user.
// Plaintext token is returned exactly once in this response.
func CreateMCPPersonalTokenHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, err := logic.GetUserIDFromCtx(r.Context())
		if err != nil || strings.TrimSpace(userID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "authentication is required")
			return
		}
		userID = strings.TrimSpace(userID)
		tokenRepo := resolveHandlerMCPTokenRepo(svcCtx)
		if tokenRepo == nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "mcp token store is unavailable")
			return
		}

		var req types.MCPPersonalTokenCreateRequest
		if err := decodeMCPTokenJSON(r, &req, false); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		name, err := mcptoken.ValidateName(req.Name)
		if err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		spaceIDs, err := mcptoken.NormalizeSpaceIDs(req.SpaceIDs)
		if err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		now := time.Now().UTC()
		expiresAt, err := mcptoken.ResolveExpiresAt(now, req.ExpiresInDays)
		if err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}

		if len(spaceIDs) > 0 {
			isAdmin, userSpaces, resolved, sErr := middleware.ResolveUserAuthorizedSpaces(r.Context(), svcCtx, userID)
			if sErr != nil {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "space authorization unavailable")
				return
			}
			if resolved && !isAdmin {
				for _, sid := range spaceIDs {
					if _, ok := userSpaces[sid]; !ok {
						lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusForbidden, "SPACE_ACCESS_DENIED", "requested space_id is outside user authorized spaces")
						return
					}
				}
			}
		}

		tokenID := uuid.NewString()
		plaintext, prefix, hash, err := mcptoken.Generate(tokenID)
		if err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to generate mcp token")
			return
		}
		rec := &repo.MCPPersonalTokenRecord{
			ID:          tokenID,
			UserID:      userID,
			Name:        name,
			TokenHash:   hash,
			TokenPrefix: prefix,
			SpaceIDs:    spaceIDs,
			Status:      mcptoken.StatusActive,
			ExpiresAt:   expiresAt,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := tokenRepo.Create(r.Context(), rec); err != nil {
			if errors.Is(err, repo.ErrMCPTokenLimitReached) {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "TOKEN_LIMIT_REACHED", err.Error())
				return
			}
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", mcptoken.Redact(err.Error()))
			return
		}
		setNoStoreSecretHeaders(w)
		lifecyclehttp.WriteSuccess(w, r, http.StatusCreated, types.MCPPersonalTokenSecretResponse{
			Item:  toMCPPersonalTokenItem(*rec),
			Token: plaintext,
		})
	}
}

// RotateMCPPersonalTokenHandler atomically revokes an active token owned by the caller
// and issues a replacement token with rotated_from_id lineage. Plaintext is returned once.
func RotateMCPPersonalTokenHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, err := logic.GetUserIDFromCtx(r.Context())
		if err != nil || strings.TrimSpace(userID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "authentication is required")
			return
		}
		userID = strings.TrimSpace(userID)
		var path mcpPersonalTokenPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "id is required")
			return
		}
		tokenRepo := resolveHandlerMCPTokenRepo(svcCtx)
		if tokenRepo == nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "mcp token store is unavailable")
			return
		}

		var req types.MCPPersonalTokenRotateRequest
		if err := decodeMCPTokenJSON(r, &req, true); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		now := time.Now().UTC()
		var expiresAt *time.Time
		if req.ExpiresInDays != 0 {
			exp, err := mcptoken.ResolveExpiresAt(now, req.ExpiresInDays)
			if err != nil {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
				return
			}
			expiresAt = exp
		}

		newTokenID := uuid.NewString()
		plaintext, prefix, hash, err := mcptoken.Generate(newTokenID)
		if err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to generate mcp token")
			return
		}
		oldTokenID := strings.TrimSpace(path.ID)
		created, err := tokenRepo.Rotate(r.Context(), userID, oldTokenID, &repo.MCPPersonalTokenRecord{
			ID:          newTokenID,
			TokenHash:   hash,
			TokenPrefix: prefix,
			ExpiresAt:   expiresAt,
		}, now)
		if err != nil {
			switch {
			case errors.Is(err, repo.ErrMCPTokenNotFound):
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusNotFound, "OBJECT_NOT_FOUND", "mcp token not found")
			case errors.Is(err, repo.ErrMCPTokenNotRotatable):
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "TOKEN_NOT_ROTATABLE", "revoked or expired mcp token cannot be rotated")
			default:
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", mcptoken.Redact(err.Error()))
			}
			return
		}
		setNoStoreSecretHeaders(w)
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, types.MCPPersonalTokenSecretResponse{
			Item:           toMCPPersonalTokenItem(*created),
			Token:          plaintext,
			RevokedTokenID: oldTokenID,
		})
	}
}

// RevokeMCPPersonalTokenHandler revokes a personal MCP token owned by the caller.
// Cross-user attempts return 404 without leaking token existence.
func RevokeMCPPersonalTokenHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, err := logic.GetUserIDFromCtx(r.Context())
		if err != nil || strings.TrimSpace(userID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "authentication is required")
			return
		}
		var path mcpPersonalTokenPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "id is required")
			return
		}
		tokenRepo := resolveHandlerMCPTokenRepo(svcCtx)
		if tokenRepo == nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "mcp token store is unavailable")
			return
		}
		revoked, err := tokenRepo.Revoke(r.Context(), strings.TrimSpace(userID), strings.TrimSpace(path.ID), time.Now().UTC())
		if err != nil {
			if errors.Is(err, repo.ErrMCPTokenNotFound) {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusNotFound, "OBJECT_NOT_FOUND", "mcp token not found")
				return
			}
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", mcptoken.Redact(err.Error()))
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, types.MCPPersonalTokenRevokeResponse{
			ID:        revoked.ID,
			Status:    revoked.Status,
			RevokedAt: revoked.RevokedAt,
		})
	}
}

func toMCPPersonalTokenItem(rec repo.MCPPersonalTokenRecord) types.MCPPersonalTokenItem {
	spaces := rec.SpaceIDs
	if spaces == nil {
		spaces = []string{}
	}
	return types.MCPPersonalTokenItem{
		ID:            rec.ID,
		UserID:        rec.UserID,
		Name:          rec.Name,
		TokenPrefix:   rec.TokenPrefix,
		SpaceIDs:      spaces,
		Status:        rec.Status,
		RotatedFromID: rec.RotatedFromID,
		ExpiresAt:     rec.ExpiresAt,
		RevokedAt:     rec.RevokedAt,
		LastUsedAt:    rec.LastUsedAt,
		CreatedAt:     rec.CreatedAt,
		UpdatedAt:     rec.UpdatedAt,
	}
}

func decodeMCPTokenJSON(r *http.Request, target any, allowEmpty bool) error {
	if r.Body == nil {
		if allowEmpty {
			return nil
		}
		return errors.New("request body is required")
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	err := decoder.Decode(target)
	if errors.Is(err, io.EOF) && allowEmpty {
		return nil
	}
	return err
}
