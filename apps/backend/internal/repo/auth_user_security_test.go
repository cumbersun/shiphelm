package repo

import (
	"database/sql"
	"gateai_aicp/apps/backend/internal/model"
	"testing"
)

func TestDeletedAuthUserCannotBecomeActiveLoginIdentity(t *testing.T) {
	user := rowToAuthUser(&model.Users{Id: "test-user", Status: "ACTIVE", DeletedAt: sql.NullTime{Valid: true}})
	if user.Status == "ACTIVE" || user.Status == "" {
		t.Fatal("soft-deleted user can still obtain a new login session")
	}
}
