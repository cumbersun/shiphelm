package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/pkg/agentcredential"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest/httpx"
	"gorm.io/gorm"
)

type agentAPICredentialPath struct {
	ID string `path:"id"`
}

type agentAPICredentialRecord struct {
	ID           string         `gorm:"column:id"`
	UserID       string         `gorm:"column:user_id"`
	Name         string         `gorm:"column:name"`
	SecretPrefix string         `gorm:"column:secret_prefix"`
	ScopesRaw    []byte         `gorm:"column:scopes"`
	AllowedRaw   []byte         `gorm:"column:allowed_clients"`
	Status       string         `gorm:"column:status"`
	ExpiresAt    sql.NullTime   `gorm:"column:expires_at"`
	LastUsedAt   sql.NullTime   `gorm:"column:last_used_at"`
	CreatedBy    sql.NullString `gorm:"column:created_by"`
	RevokedAt    sql.NullTime   `gorm:"column:revoked_at"`
	CreatedAt    time.Time      `gorm:"column:created_at"`
	UpdatedAt    time.Time      `gorm:"column:updated_at"`
	DeletedAt    sql.NullTime   `gorm:"column:deleted_at"`
	SecretHash   string         `gorm:"column:secret_hash"`
}

var (
	errPersonalCredentialLimitReached = errors.New("personal api credential limit reached")
	errPersonalCredentialExpired      = errors.New("personal api credential has expired")
)

func CreateAgentAPICredentialHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, err := logic.GetUserIDFromCtx(r.Context())
		if err != nil || strings.TrimSpace(userID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "authentication is required")
			return
		}
		userID = strings.TrimSpace(userID)
		var req types.AgentAPICredentialCreateRequest
		if err := decodeAgentCredentialJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		name := strings.TrimSpace(req.Name)
		if err := agentcredential.ValidatePersonalCredentialName(name); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		if err := agentcredential.ValidateScopes(req.Scopes); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		// 有效期由服务端算：req.ExpiresAt / req.AllowedClients 是旧前端的遗留字段，一律忽略。
		expiresInDays := req.ExpiresInDays
		if expiresInDays == 0 {
			expiresInDays = agentcredential.DefaultPersonalExpiryDays
		}
		if !agentcredential.IsAllowedPersonalExpiryDays(expiresInDays) {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "expires_in_days must be one of 30, 90, 180")
			return
		}
		now := time.Now().UTC()
		expiresAt := now.AddDate(0, 0, expiresInDays)
		credentialID := newAgentCredentialID()
		secret, prefix, err := agentcredential.GenerateSecret(credentialID)
		if err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		scopes := agentcredential.NormalizeScopes(req.Scopes)
		scopesJSON, _ := json.Marshal(scopes)

		// 上限不能只靠前端：同一事务里先锁属主行让同一用户的创建请求串行，再数、再插。
		err = svcCtx.DefaultDB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec(`SELECT id FROM users WHERE id = ? FOR UPDATE`, userID).Error; err != nil {
				return err
			}
			// 上限只管新规则下建的凭证：老的永久凭证（expires_at IS NULL）照常列出、
			// 可管理，但不占这 5 个额度——否则光是存量就能把人的额度吃满。
			var existing int64
			if err := tx.Table("agent_api_credentials").
				Where("user_id = ? AND deleted_at IS NULL AND expires_at IS NOT NULL", userID).
				Where("NOT (" + agentcredential.BugReadScopePredicate + ")").
				Count(&existing).Error; err != nil {
				return err
			}
			if existing >= agentcredential.MaxPersonalCredentials {
				return errPersonalCredentialLimitReached
			}
			return tx.Exec(`
			INSERT INTO agent_api_credentials (
				id, user_id, name, secret_hash, secret_prefix, scopes, allowed_clients,
				status, expires_at, created_by, credential_type, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, CAST(? AS jsonb), CAST(? AS jsonb), ?, ?, ?, ?, ?, ?)
		`,
				credentialID,
				userID,
				name,
				agentcredential.HashSecret(secret),
				prefix,
				string(scopesJSON),
				"[]",
				agentcredential.CredentialStatusActive,
				expiresAt,
				userID,
				agentcredential.CredentialTypePersonal,
				now,
				now,
			).Error
		})
		switch {
		case errors.Is(err, errPersonalCredentialLimitReached):
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "CREDENTIAL_LIMIT_REACHED",
				"personal api credential limit reached, delete an unused credential first")
			return
		case isAgentCredentialUniqueViolation(err):
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "CREDENTIAL_NAME_DUPLICATED", "credential name already exists")
			return
		case err != nil:
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		item := types.AgentAPICredentialItem{
			ID:             credentialID,
			Name:           name,
			SecretPrefix:   prefix,
			Scopes:         scopes,
			AllowedClients: []string{},
			Status:         agentcredential.CredentialStatusActive,
			ExpiresAt:      &expiresAt,
			CreatedBy:      userID,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusCreated, types.AgentAPICredentialSecretResponse{Credential: item, Secret: secret})
	}
}

// Recognize pgx/libpq SQLSTATE and GORM translated errors consistently.
// Callers map duplicate names to their public conflict response.
func isAgentCredentialUniqueViolation(err error) bool {
	var state interface{ SQLState() string }
	return errors.Is(err, gorm.ErrDuplicatedKey) ||
		(errors.As(err, &state) && state.SQLState() == "23505") ||
		(err != nil && strings.Contains(err.Error(), "SQLSTATE 23505"))
}

func ListAgentAPICredentialsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, err := logic.GetUserIDFromCtx(r.Context())
		if err != nil || strings.TrimSpace(userID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "authentication is required")
			return
		}
		items, err := listAgentAPICredentialItems(r, svcCtx, strings.TrimSpace(userID))
		if err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, types.AgentAPICredentialListResponse{Items: items, Total: len(items)})
	}
}

func DisableAgentAPICredentialHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return mutateAgentAPICredentialHandler(svcCtx, func(r *http.Request, userID, credentialID string) (any, error) {
		updates := map[string]any{
			"status":     agentcredential.CredentialStatusDisabled,
			"updated_at": time.Now().UTC(),
		}
		return updateAgentCredentialState(r, svcCtx, userID, credentialID, updates)
	})
}

// RenameAgentAPICredentialHandler 只改名字：权限与有效期创建后不可编辑。
func RenameAgentAPICredentialHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return mutateAgentAPICredentialHandler(svcCtx, func(r *http.Request, userID, credentialID string) (any, error) {
		var req types.AgentAPICredentialRenameRequest
		if err := decodeAgentCredentialJSON(r, &req); err != nil {
			return nil, errAgentCredentialValidation{message: err.Error()}
		}
		name := strings.TrimSpace(req.Name)
		if err := agentcredential.ValidatePersonalCredentialName(name); err != nil {
			return nil, errAgentCredentialValidation{message: err.Error()}
		}
		updates := map[string]any{
			"name":       name,
			"updated_at": time.Now().UTC(),
		}
		return updateAgentCredentialState(r, svcCtx, userID, credentialID, updates)
	})
}

// EnableAgentAPICredentialHandler 重新启用未过期的个人凭证；已过期的只能删除重建。
func EnableAgentAPICredentialHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return mutateAgentAPICredentialHandler(svcCtx, func(r *http.Request, userID, credentialID string) (any, error) {
		var row struct {
			ID        string       `gorm:"column:id"`
			Status    string       `gorm:"column:status"`
			ExpiresAt sql.NullTime `gorm:"column:expires_at"`
		}
		result := svcCtx.DefaultDB.WithContext(r.Context()).Raw(`
			SELECT id, status, expires_at FROM agent_api_credentials
			WHERE id = ? AND user_id = ? AND deleted_at IS NULL
            AND NOT (scopes @> '["codrive:bug:read"]'::jsonb)
		`, credentialID, userID).Scan(&row)
		if result.Error != nil {
			return nil, result.Error
		}
		if result.RowsAffected == 0 || strings.TrimSpace(row.ID) == "" {
			return nil, sql.ErrNoRows
		}
		if row.ExpiresAt.Valid && !row.ExpiresAt.Time.After(time.Now().UTC()) {
			return nil, errPersonalCredentialExpired
		}
		updates := map[string]any{
			"status":     agentcredential.CredentialStatusActive,
			"revoked_at": nil,
			"updated_at": time.Now().UTC(),
		}
		return updateAgentCredentialState(r, svcCtx, userID, credentialID, updates)
	})
}

// RotateAgentAPICredentialHandler 是兼容保留的旧路由：新接入中心没有"替换 Secret"入口，
// 需要换 Secret 的用户删除后重建。这里打一条调用日志，观察一个版本后再决定是否下线。
func RotateAgentAPICredentialHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return mutateAgentAPICredentialHandler(svcCtx, func(r *http.Request, userID, credentialID string) (any, error) {
		logx.Infof("[agent-credential] deprecated rotate called user=%s credential=%s ua=%q referer=%q",
			userID, credentialID, r.UserAgent(), r.Referer())
		secret, prefix, err := agentcredential.GenerateSecret(credentialID)
		if err != nil {
			return nil, err
		}
		now := time.Now().UTC()
		updates := map[string]any{
			"secret_hash":   agentcredential.HashSecret(secret),
			"secret_prefix": prefix,
			"status":        agentcredential.CredentialStatusActive,
			"revoked_at":    nil,
			"last_used_at":  nil,
			"updated_at":    now,
		}
		item, err := updateAgentCredentialState(r, svcCtx, userID, credentialID, updates)
		if err != nil {
			return nil, err
		}
		return types.AgentAPICredentialSecretResponse{Credential: item.(types.AgentAPICredentialItem), Secret: secret}, nil
	})
}

func DeleteAgentAPICredentialHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return mutateAgentAPICredentialHandler(svcCtx, func(r *http.Request, userID, credentialID string) (any, error) {
		now := time.Now().UTC()
		result := svcCtx.DefaultDB.WithContext(r.Context()).Table("agent_api_credentials").
			Where("id = ? AND user_id = ? AND deleted_at IS NULL", credentialID, userID).
			Where("NOT (" + agentcredential.BugReadScopePredicate + ")").
			Updates(map[string]any{
				"status":     agentcredential.CredentialStatusRevoked,
				"revoked_at": now,
				"deleted_at": now,
				"updated_at": now,
			})
		if result.Error != nil {
			return nil, result.Error
		}
		if result.RowsAffected == 0 {
			return nil, sql.ErrNoRows
		}
		return types.AgentAPICredentialMutationResponse{ID: credentialID, Status: agentcredential.CredentialStatusRevoked}, nil
	})
}

func mutateAgentAPICredentialHandler(svcCtx *svc.ServiceContext, mutate func(r *http.Request, userID, credentialID string) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, err := logic.GetUserIDFromCtx(r.Context())
		if err != nil || strings.TrimSpace(userID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "authentication is required")
			return
		}
		var path agentAPICredentialPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "id is required")
			return
		}
		result, err := mutate(r, strings.TrimSpace(userID), strings.TrimSpace(path.ID))
		var validationErr errAgentCredentialValidation
		switch {
		case errors.Is(err, sql.ErrNoRows):
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusNotFound, "OBJECT_NOT_FOUND", "api credential not found")
			return
		case errors.As(err, &validationErr):
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", validationErr.message)
			return
		case errors.Is(err, errPersonalCredentialExpired):
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "CREDENTIAL_EXPIRED", "expired credential cannot be enabled, delete it and create a new one")
			return
		case isAgentCredentialUniqueViolation(err):
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "CREDENTIAL_NAME_DUPLICATED", "credential name already exists")
			return
		}
		if err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func updateAgentCredentialState(r *http.Request, svcCtx *svc.ServiceContext, userID, credentialID string, updates map[string]any) (any, error) {
	result := svcCtx.DefaultDB.WithContext(r.Context()).Table("agent_api_credentials").
		Where("id = ? AND user_id = ? AND deleted_at IS NULL", credentialID, userID).
		Where("NOT (" + agentcredential.BugReadScopePredicate + ")").
		Updates(updates)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, sql.ErrNoRows
	}
	items, err := listAgentAPICredentialItems(r, svcCtx, userID, credentialID)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, sql.ErrNoRows
	}
	return items[0], nil
}

type errAgentCredentialValidation struct {
	message string
}

func (e errAgentCredentialValidation) Error() string { return e.message }

// 列表返回该用户名下全部未删除凭证：不再按 system/personal 分类，
// 老凭证（永久）与新建凭证一起统一管理，页面靠有效期区分。
func listAgentAPICredentialItems(r *http.Request, svcCtx *svc.ServiceContext, userID string, credentialIDs ...string) ([]types.AgentAPICredentialItem, error) {
	return queryAgentAPICredentialItems(r, svcCtx, userID, "", credentialIDs...)
}

func queryAgentAPICredentialItems(r *http.Request, svcCtx *svc.ServiceContext, userID, credentialType string, credentialIDs ...string) ([]types.AgentAPICredentialItem, error) {
	query := svcCtx.DefaultDB.WithContext(r.Context()).Table("agent_api_credentials").
		Select("id, user_id, name, secret_prefix, scopes, allowed_clients, status, expires_at, last_used_at, created_by, revoked_at, created_at, updated_at, deleted_at")
	if strings.TrimSpace(credentialType) == "" {
		query = query.Where("user_id = ? AND deleted_at IS NULL", userID)
	} else {
		query = query.Where("user_id = ? AND credential_type = ? AND deleted_at IS NULL", userID, credentialType)
	}
	query = query.Where("NOT (" + agentcredential.BugReadScopePredicate + ")").Order("created_at DESC").Limit(100)

	if len(credentialIDs) > 0 {
		query = query.Where("id IN ?", credentialIDs)
	}
	var rows []agentAPICredentialRecord
	if err := query.Scan(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]types.AgentAPICredentialItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, agentCredentialItem(row))
	}
	return items, nil
}

func agentCredentialItem(row agentAPICredentialRecord) types.AgentAPICredentialItem {
	return types.AgentAPICredentialItem{
		ID:             strings.TrimSpace(row.ID),
		Name:           strings.TrimSpace(row.Name),
		SecretPrefix:   strings.TrimSpace(row.SecretPrefix),
		Scopes:         decodeAgentCredentialStringArray(row.ScopesRaw),
		AllowedClients: decodeAgentCredentialStringArray(row.AllowedRaw),
		Status:         strings.TrimSpace(row.Status),
		ExpiresAt:      nullTimePtr(row.ExpiresAt),
		LastUsedAt:     nullTimePtr(row.LastUsedAt),
		CreatedBy:      strings.TrimSpace(row.CreatedBy.String),
		RevokedAt:      nullTimePtr(row.RevokedAt),
		CreatedAt:      row.CreatedAt,
		UpdatedAt:      row.UpdatedAt,
	}
}

func decodeAgentCredentialJSON(r *http.Request, target any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

func decodeAgentCredentialStringArray(raw []byte) []string {
	if len(raw) == 0 {
		return nil
	}
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil
	}
	return values
}

func nullTimePtr(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	t := value.Time.UTC()
	return &t
}

func newAgentCredentialID() string {
	return uuid.NewString()
}
