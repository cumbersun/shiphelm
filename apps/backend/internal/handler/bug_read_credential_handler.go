package handler

import (
	"crypto/subtle"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/pkg/agentcredential"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest/httpx"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// BugReadCredentialManagementHandler is mounted separately from personal auth,
// business permissions and response-body capture. Only this key grants issuance.
func BugReadCredentialManagementHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var expected string
		if s != nil {
			expected = strings.TrimSpace(s.Conf().AgentMCP.BugReadToken)
		}
		supplied := strings.TrimSpace(r.Header.Get("X-Bug-Read-Token"))
		// Outer HTTP error logging sees only a redacted header.
		r.Header.Set("X-Bug-Read-Token", "[redacted]")
		if expected == "" || supplied == "" || subtle.ConstantTimeCompare([]byte(expected), []byte(supplied)) != 1 {
			lifecyclehttp.WriteErrorWithStringCode(w, r, 401, "BUG_READ_MANAGEMENT_UNAUTHORIZED", "bug credential management key is invalid")
			return
		}
		switch r.Method {
		case http.MethodPost:
			createBugReadCredential(w, r, s)
		case http.MethodGet:
			listBugReadCredentials(w, r, s)
		case http.MethodDelete:
			revokeBugReadCredential(w, r, s)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}
}

func bugCredentialDB(s *svc.ServiceContext, r *http.Request) *gorm.DB {
	if s == nil || s.DefaultDB == nil {
		return nil
	}
	// Even failed INSERT logs must not contain credential hashes.
	return s.DefaultDB.WithContext(r.Context()).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
}

func bugCredentialError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	lifecyclehttp.WriteErrorWithStringCode(w, r, status, code, message)
}

func createBugReadCredential(w http.ResponseWriter, r *http.Request, s *svc.ServiceContext) {
	var req struct {
		UserID        string `json:"user_id"`
		Name          string `json:"name"`
		ExpiresInDays int    `json:"expires_in_days,omitempty"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	if err := decodeAgentCredentialJSON(r, &req); err != nil {
		bugCredentialError(w, r, 400, "VALIDATION_FAILED", "invalid credential request")
		return
	}
	req.UserID = strings.TrimSpace(req.UserID)
	req.Name = strings.TrimSpace(req.Name)
	if uuid.Validate(req.UserID) != nil || agentcredential.ValidatePersonalCredentialName(req.Name) != nil {
		bugCredentialError(w, r, 400, "VALIDATION_FAILED", "valid user_id and name are required")
		return
	}
	if req.ExpiresInDays == 0 {
		req.ExpiresInDays = agentcredential.DefaultPersonalExpiryDays
	}
	if !agentcredential.IsAllowedPersonalExpiryDays(req.ExpiresInDays) {
		bugCredentialError(w, r, 400, "VALIDATION_FAILED", "expires_in_days must be one of 30, 90, 180")
		return
	}
	db := bugCredentialDB(s, r)
	if db == nil {
		bugCredentialError(w, r, 503, "BACKEND_UNAVAILABLE", "credential storage unavailable")
		return
	}
	var count int64
	if err := db.Table("users").Where("id = ? AND deleted_at IS NULL", req.UserID).Count(&count).Error; err != nil {
		bugCredentialError(w, r, 503, "BACKEND_UNAVAILABLE", "user lookup failed")
		return
	}
	if count != 1 {
		bugCredentialError(w, r, 400, "VALIDATION_FAILED", "recipient user does not exist")
		return
	}
	id := uuid.NewString()
	secret, prefix, err := agentcredential.GenerateSecret(id)
	if err != nil {
		bugCredentialError(w, r, 500, "INTERNAL_ERROR", "credential generation failed")
		return
	}
	now := time.Now().UTC()
	expires := now.AddDate(0, 0, req.ExpiresInDays)
	err = db.Exec(`INSERT INTO agent_api_credentials
 (id,user_id,name,secret_hash,secret_prefix,scopes,allowed_clients,status,expires_at,created_by,credential_type,created_at,updated_at)
 VALUES (?,?,?,?,?,CAST(? AS jsonb),CAST(? AS jsonb),?,?,NULL,?,?,?)`,
		id, req.UserID, req.Name, agentcredential.HashSecret(secret), prefix, `["codrive:bug:read"]`, `[]`, agentcredential.CredentialStatusActive, expires, agentcredential.CredentialTypePersonal, now, now).Error
	if isAgentCredentialUniqueViolation(err) {
		bugCredentialError(w, r, 409, "CREDENTIAL_NAME_DUPLICATED", "credential name already exists")
		return
	}
	if err != nil {
		bugCredentialError(w, r, 503, "BACKEND_UNAVAILABLE", "credential creation failed")
		return
	}
	logBugCredentialManagement(r, "create", id, req.UserID)
	lifecyclehttp.WriteSuccess(w, r, 201, types.AgentAPICredentialSecretResponse{
		Credential: types.AgentAPICredentialItem{ID: id, Name: req.Name, SecretPrefix: prefix, Scopes: []string{agentcredential.ScopeBugRead}, AllowedClients: []string{}, Status: agentcredential.CredentialStatusActive, ExpiresAt: &expires, CreatedAt: now, UpdatedAt: now}, Secret: secret,
	})
}

func listBugReadCredentials(w http.ResponseWriter, r *http.Request, s *svc.ServiceContext) {
	page, size := 1, 50
	for key, target := range map[string]*int{"page": &page, "page_size": &size} {
		if values, ok := r.URL.Query()[key]; ok {
			if len(values) != 1 {
				bugCredentialError(w, r, 400, "VALIDATION_FAILED", "invalid pagination")
				return
			}
			value, err := strconv.Atoi(values[0])
			if err != nil || value < 1 {
				bugCredentialError(w, r, 400, "VALIDATION_FAILED", "invalid pagination")
				return
			}
			*target = value
		}
	}
	if size > 100 || page > 21474836 {
		bugCredentialError(w, r, 400, "VALIDATION_FAILED", "pagination exceeds limit")
		return
	}
	userID := strings.TrimSpace(r.URL.Query().Get("user_id"))
	if userID != "" && uuid.Validate(userID) != nil {
		bugCredentialError(w, r, 400, "VALIDATION_FAILED", "invalid user_id")
		return
	}
	db := bugCredentialDB(s, r)
	if db == nil {
		bugCredentialError(w, r, 503, "BACKEND_UNAVAILABLE", "credential storage unavailable")
		return
	}
	query := db.Table("agent_api_credentials").Where(agentcredential.BugReadScopePredicate).Where("deleted_at IS NULL")
	if userID != "" {
		query = query.Where("user_id = ?", userID)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		bugCredentialError(w, r, 503, "BACKEND_UNAVAILABLE", "credential query failed")
		return
	}
	var rows []agentAPICredentialRecord
	if err := query.Select("id,user_id,name,secret_prefix,scopes,allowed_clients,status,expires_at,last_used_at,created_by,revoked_at,created_at,updated_at").Order("created_at DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		bugCredentialError(w, r, 503, "BACKEND_UNAVAILABLE", "credential query failed")
		return
	}
	type item struct {
		types.AgentAPICredentialItem
		UserID string `json:"user_id"`
	}
	items := make([]item, 0, len(rows))
	for _, row := range rows {
		items = append(items, item{agentCredentialItem(row), row.UserID})
	}
	logBugCredentialManagement(r, "list", "", userID)
	lifecyclehttp.WriteSuccess(w, r, 200, struct {
		Items    []item `json:"items"`
		Total    int64  `json:"total"`
		Page     int    `json:"page"`
		PageSize int    `json:"page_size"`
		HasMore  bool   `json:"has_more"`
	}{items, total, page, size, int64(page*size) < total})
}

func revokeBugReadCredential(w http.ResponseWriter, r *http.Request, s *svc.ServiceContext) {
	var path agentAPICredentialPath
	if httpx.ParsePath(r, &path) != nil || uuid.Validate(path.ID) != nil {
		bugCredentialError(w, r, 400, "VALIDATION_FAILED", "invalid credential id")
		return
	}
	db := bugCredentialDB(s, r)
	if db == nil {
		bugCredentialError(w, r, 503, "BACKEND_UNAVAILABLE", "credential storage unavailable")
		return
	}
	now := time.Now().UTC()
	var revoked struct {
		UserID string `gorm:"column:user_id"`
	}
	result := db.Raw(`UPDATE agent_api_credentials SET status=?, revoked_at=?, deleted_at=?, updated_at=?
 WHERE id=? AND deleted_at IS NULL AND `+agentcredential.BugReadScopePredicate+` RETURNING user_id`,
		agentcredential.CredentialStatusRevoked, now, now, now, path.ID).Scan(&revoked)
	if result.Error != nil {
		bugCredentialError(w, r, 503, "BACKEND_UNAVAILABLE", "credential revocation failed")
		return
	}
	if result.RowsAffected == 0 {
		lookup := db.Table("agent_api_credentials").Select("user_id").Where("id = ?", path.ID).Where(agentcredential.BugReadScopePredicate).Where("status = ?", agentcredential.CredentialStatusRevoked).Scan(&revoked)
		if lookup.Error != nil {
			bugCredentialError(w, r, 503, "BACKEND_UNAVAILABLE", "credential lookup failed")
			return
		}
		if lookup.RowsAffected == 0 {
			bugCredentialError(w, r, 404, "OBJECT_NOT_FOUND", "bug read credential not found")
			return
		}
	}
	logBugCredentialManagement(r, "revoke", path.ID, revoked.UserID)
	lifecyclehttp.WriteSuccess(w, r, 200, types.AgentAPICredentialMutationResponse{ID: path.ID, Status: agentcredential.CredentialStatusRevoked})
}

func logBugCredentialManagement(r *http.Request, action, id, userID string) {
	logx.WithContext(r.Context()).Infof("bug credential management channel=shared_key action=%s credential_id=%s recipient=%s request_id=%q", action, id, userID, r.Header.Get("X-Request-ID"))
}
