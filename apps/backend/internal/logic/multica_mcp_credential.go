package logic

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/agentcredential"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const multicaMCPTokenName = "multica-mcp-token"

var ErrMulticaMCPUnauthorized = errors.New("multica mcp credential is invalid")

type multicaMCPCredential struct {
	CredentialID string
	UserID       string
	Secret       string
}

type multicaMCPIdentity struct {
	CredentialID string
	UserID       string
}

type multicaMCPCredentialStore interface {
	GetOrCreate(context.Context, string) (multicaMCPCredential, error)
	Authenticate(context.Context, string) (multicaMCPIdentity, error)
}

type multicaIntegrationMCPRow struct {
	UserID           string         `gorm:"column:user_id"`
	CredentialID     sql.NullString `gorm:"column:aicp_mcp_credential_id"`
	CredentialName   sql.NullString `gorm:"column:aicp_mcp_credential_name"`
	CredentialUserID sql.NullString `gorm:"column:aicp_mcp_credential_user_id"`
	Credential       sql.NullString `gorm:"column:aicp_mcp_credential"`
}

type multicaAgentCredentialRow struct {
	ID         string       `gorm:"column:id"`
	UserID     string       `gorm:"column:user_id"`
	SecretHash string       `gorm:"column:secret_hash"`
	ScopesRaw  []byte       `gorm:"column:scopes"`
	AllowedRaw []byte       `gorm:"column:allowed_clients"`
	Status     string       `gorm:"column:status"`
	ExpiresAt  sql.NullTime `gorm:"column:expires_at"`
}

type dbMulticaMCPCredentialStore struct {
	db              *gorm.DB
	endpointProfile string
}

func newDBMulticaMCPCredentialStore(db *gorm.DB, endpointProfile string) *dbMulticaMCPCredentialStore {
	return &dbMulticaMCPCredentialStore{db: db, endpointProfile: endpointProfile}
}

func (s *dbMulticaMCPCredentialStore) GetOrCreate(ctx context.Context, userID string) (multicaMCPCredential, error) {
	userID = strings.TrimSpace(userID)
	if s == nil || s.db == nil {
		return multicaMCPCredential{}, errors.New("database not configured")
	}
	if userID == "" {
		return multicaMCPCredential{}, errors.New("user id is required")
	}
	var result multicaMCPCredential
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		integration, err := s.lockIntegration(tx, userID)
		if err != nil {
			return err
		}

		linked, linkedErr := s.linkedCredential(tx, integration)
		if linkedErr == nil {
			result = linked
			return nil
		}
		if !errors.Is(linkedErr, gorm.ErrRecordNotFound) && !errors.Is(linkedErr, ErrMulticaMCPUnauthorized) {
			return linkedErr
		}

		credentialRow, err := s.reusableCredential(tx, integration, userID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			credentialRow = multicaAgentCredentialRow{ID: uuid.NewString(), UserID: userID}
		}

		credential, prefix, err := s.generateCredential(credentialRow.ID, userID)
		if err != nil {
			return err
		}
		if err := s.persistAgentCredential(tx, credentialRow, credential, prefix); err != nil {
			return err
		}
		if err := tx.Table("user_integration_credentials").
			Where("user_id = ? AND provider = ? AND endpoint_profile = ?", userID, MulticaProvider, s.endpointProfile).
			Updates(map[string]any{
				"aicp_mcp_credential":         credential.Secret,
				"aicp_mcp_credential_id":      credential.CredentialID,
				"aicp_mcp_credential_name":    multicaMCPTokenName,
				"aicp_mcp_credential_user_id": credential.UserID,
				"updated_at":                  time.Now().UTC(),
			}).Error; err != nil {
			return err
		}
		result = credential
		return nil
	})
	return result, err
}

func (s *dbMulticaMCPCredentialStore) Authenticate(ctx context.Context, secret string) (multicaMCPIdentity, error) {
	secret = strings.TrimSpace(secret)
	credentialID := agentcredential.ParseCredentialID(secret)
	if s == nil || s.db == nil || credentialID == "" {
		return multicaMCPIdentity{}, ErrMulticaMCPUnauthorized
	}
	var row multicaAgentCredentialRow
	err := s.db.WithContext(ctx).Table("agent_api_credentials AS c").
		Select("c.id, c.user_id, c.secret_hash, c.scopes, c.allowed_clients, c.status, c.expires_at").
		Joins("JOIN users u ON u.id = c.user_id AND u.deleted_at IS NULL").
		Where("c.id = ? AND c.name = ? AND c.deleted_at IS NULL", credentialID, multicaMCPTokenName).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return multicaMCPIdentity{}, ErrMulticaMCPUnauthorized
	}
	if err != nil {
		return multicaMCPIdentity{}, err
	}
	if !activeMulticaAgentCredential(row) || !sameSecretHash(row.SecretHash, secret) ||
		!multicaAgentCredentialHasWriteScope(row.ScopesRaw) ||
		!agentcredential.IsAllowedClient(decodeMulticaAgentCredentialStringArray(row.AllowedRaw), "") {
		return multicaMCPIdentity{}, ErrMulticaMCPUnauthorized
	}
	now := time.Now().UTC()
	_ = s.db.WithContext(ctx).Table("agent_api_credentials").Where("id = ?", row.ID).
		Updates(map[string]any{"last_used_at": now, "updated_at": now}).Error
	return multicaMCPIdentity{CredentialID: row.ID, UserID: row.UserID}, nil
}

func (s *dbMulticaMCPCredentialStore) lockIntegration(tx *gorm.DB, userID string) (multicaIntegrationMCPRow, error) {
	var row multicaIntegrationMCPRow
	err := tx.Table("user_integration_credentials").
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("user_id, aicp_mcp_credential_id, aicp_mcp_credential_name, aicp_mcp_credential_user_id, aicp_mcp_credential").
		Where("user_id = ? AND provider = ? AND endpoint_profile = ?", userID, MulticaProvider, s.endpointProfile).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return multicaIntegrationMCPRow{}, ErrCredentialMissing
	}
	return row, err
}

func (s *dbMulticaMCPCredentialStore) linkedCredential(tx *gorm.DB, integration multicaIntegrationMCPRow) (multicaMCPCredential, error) {
	credentialID := strings.TrimSpace(integration.CredentialID.String)
	credentialUserID := strings.TrimSpace(integration.CredentialUserID.String)
	secret := strings.TrimSpace(integration.Credential.String)
	if credentialID == "" || credentialUserID == "" || strings.TrimSpace(integration.CredentialName.String) != multicaMCPTokenName || secret == "" {
		return multicaMCPCredential{}, gorm.ErrRecordNotFound
	}
	var row multicaAgentCredentialRow
	err := tx.Table("agent_api_credentials").
		Select("id, user_id, secret_hash, status, expires_at").
		Where("id = ? AND user_id = ? AND name = ? AND deleted_at IS NULL", credentialID, credentialUserID, multicaMCPTokenName).
		Take(&row).Error
	if err != nil {
		return multicaMCPCredential{}, err
	}
	if !activeMulticaAgentCredential(row) {
		return multicaMCPCredential{}, ErrMulticaMCPUnauthorized
	}
	if !sameSecretHash(row.SecretHash, secret) {
		return multicaMCPCredential{}, ErrMulticaMCPUnauthorized
	}
	return multicaMCPCredential{CredentialID: row.ID, UserID: row.UserID, Secret: secret}, nil
}

func (s *dbMulticaMCPCredentialStore) reusableCredential(tx *gorm.DB, integration multicaIntegrationMCPRow, userID string) (multicaAgentCredentialRow, error) {
	linkedID := strings.TrimSpace(integration.CredentialID.String)
	if linkedID != "" {
		var linked multicaAgentCredentialRow
		err := tx.Table("agent_api_credentials").
			Select("id, user_id, secret_hash, status, expires_at").
			Where("id = ? AND user_id = ? AND name = ? AND deleted_at IS NULL", linkedID, userID, multicaMCPTokenName).
			Take(&linked).Error
		if err == nil {
			return linked, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return multicaAgentCredentialRow{}, err
		}
	}
	var row multicaAgentCredentialRow
	err := tx.Table("agent_api_credentials").
		Select("id, user_id, secret_hash, status, expires_at").
		Where("user_id = ? AND name = ? AND deleted_at IS NULL", userID, multicaMCPTokenName).
		Order("created_at DESC").
		Take(&row).Error
	return row, err
}

func (s *dbMulticaMCPCredentialStore) persistAgentCredential(tx *gorm.DB, existing multicaAgentCredentialRow, credential multicaMCPCredential, prefix string) error {
	scopes, _ := json.Marshal(agentcredential.NormalizeScopes([]string{agentcredential.ScopeCodriveWrite}))
	allowedClients, _ := json.Marshal([]string{})
	now := time.Now().UTC()
	if strings.TrimSpace(existing.ID) == "" {
		return errors.New("credential id is required")
	}
	if strings.TrimSpace(existing.SecretHash) == "" {
		return tx.Exec(`
			INSERT INTO agent_api_credentials (
				id, user_id, name, secret_hash, secret_prefix, scopes, allowed_clients,
				status, expires_at, created_by, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, CAST(? AS jsonb), CAST(? AS jsonb), ?, NULL, ?, ?, ?)
		`, credential.CredentialID, credential.UserID, multicaMCPTokenName, agentcredential.HashSecret(credential.Secret), prefix,
			string(scopes), string(allowedClients), agentcredential.CredentialStatusActive, credential.UserID, now, now).Error
	}
	return tx.Table("agent_api_credentials").
		Where("id = ? AND user_id = ? AND name = ? AND deleted_at IS NULL", existing.ID, credential.UserID, multicaMCPTokenName).
		Updates(map[string]any{
			"secret_hash":     agentcredential.HashSecret(credential.Secret),
			"secret_prefix":   prefix,
			"scopes":          gorm.Expr("CAST(? AS jsonb)", string(scopes)),
			"allowed_clients": gorm.Expr("CAST(? AS jsonb)", string(allowedClients)),
			"status":          agentcredential.CredentialStatusActive,
			"expires_at":      nil,
			"revoked_at":      nil,
			"last_used_at":    nil,
			"updated_at":      now,
		}).Error
}

func (s *dbMulticaMCPCredentialStore) generateCredential(credentialID, userID string) (multicaMCPCredential, string, error) {
	secret, prefix, err := agentcredential.GenerateSecret(credentialID)
	if err != nil {
		return multicaMCPCredential{}, "", err
	}
	return multicaMCPCredential{CredentialID: credentialID, UserID: userID, Secret: secret}, prefix, nil
}

func activeMulticaAgentCredential(row multicaAgentCredentialRow) bool {
	return row.Status == agentcredential.CredentialStatusActive && (!row.ExpiresAt.Valid || row.ExpiresAt.Time.After(time.Now()))
}

func multicaAgentCredentialHasWriteScope(raw []byte) bool {
	for _, scope := range decodeMulticaAgentCredentialStringArray(raw) {
		if strings.TrimSpace(scope) == agentcredential.ScopeCodriveWrite {
			return true
		}
	}
	return false
}

func decodeMulticaAgentCredentialStringArray(raw []byte) []string {
	if len(raw) == 0 {
		return nil
	}
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil
	}
	return values
}

func sameSecretHash(wantHash, secret string) bool {
	want := strings.TrimSpace(wantHash)
	got := agentcredential.HashSecret(secret)
	return len(want) == len(got) && subtle.ConstantTimeCompare([]byte(want), []byte(got)) == 1
}
