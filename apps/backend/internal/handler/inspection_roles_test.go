package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/testutil/inspectionstore"
	"gateai_aicp/apps/backend/internal/types"
)

// Uses the real repository DDL in an isolated PostgreSQL schema; credentials are fake.
func TestInspectionRolesCreateReplaceAndList(t *testing.T) {
	db := inspectionPostgres(t)
	if err := db.Exec(`INSERT INTO roles (role_key,name,status) VALUES
        ('QC','测试','ACTIVE'),('BE','后端','ACTIVE'),('PD','产品','INACTIVE'),('UI','设计','ACTIVE')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE roles SET deleted_at=now() WHERE role_key='UI'`).Error; err != nil {
		t.Fatal(err)
	}
	credentials, _, _ := inspectionstore.New()
	s := &svc.ServiceContext{DefaultDB: db, InspectionCredentials: credentials}
	put := PutInspectionUserHandler(s)
	var previous types.InspectionUserResult
	for i, payload := range []string{
		`{"displayName":"role probe","roleKey":"QC"}`,
		`{"displayName":"role probe","roleKey":"BE"}`,
		`{"displayName":"role probe"}`,
		`{"displayName":"role probe","roleKey":"QC"}`,
	} {
		w := callInspectionUser(put, "roles", payload)
		want := 200
		if i == 0 {
			want = 201
		}
		if w.Code != want {
			t.Fatalf("step %d status=%d", i, w.Code)
		}
		var envelope struct {
			Data types.InspectionUserResult `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		if i > 0 && (envelope.Data.UserID != previous.UserID || envelope.Data.CredentialID != previous.CredentialID || envelope.Data.Token == previous.Token) {
			t.Fatal("rotation changed identity or retained token")
		}
		previous = envelope.Data
	}
	var count int64
	db.Table("user_roles").Where("user_id = ? AND deleted_at IS NULL", previous.UserID).Count(&count)
	if count != 1 {
		t.Fatalf("expected one role, got %d", count)
	}
	for _, role := range []string{"missing", "PD", "UI", "OWNER", "SYSTEM_ADMIN"} {
		body, _ := json.Marshal(map[string]any{"displayName": "invalid probe", "roleKey": role})
		if w := callInspectionUser(put, "invalid", string(body)); w.Code != 400 {
			t.Fatalf("role %s status=%d", role, w.Code)
		}
	}
	db.Table("users").Where("user_key = 'inspection:invalid'").Count(&count)
	if count != 0 {
		t.Fatal("invalid roles left a user behind")
	}
	// Changes through other entry points must be reflected even when credentials are cached.
	if err := db.Exec(`UPDATE roles SET status='INACTIVE' WHERE role_key='BE'`).Error; err != nil {
		t.Fatal(err)
	}
	for _, filter := range []string{"", "?enabled=true", "?enabled=false"} {
		w := httptest.NewRecorder()
		ListInspectionCredentialsHandler(s)(w, httptest.NewRequest("GET", "/internal/v1/inspection/credentials"+filter, nil))
		var envelope struct {
			Data types.InspectionCredentialList `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		if w.Code != 200 {
			t.Fatalf("list status=%d", w.Code)
		}
		if filter == "?enabled=false" {
			if envelope.Data.Total != 0 {
				t.Fatal("disabled filter ignored")
			}
			continue
		}
		if len(envelope.Data.Items) != 1 || len(envelope.Data.Items[0].Roles) != 1 || envelope.Data.Items[0].Roles[0].RoleKey != "QC" || envelope.Data.Items[0].Roles[0].RoleName != "测试" {
			t.Fatal("list did not read current active roles")
		}
	}
}

func TestInspectionRolesBackfillAndRejectWithoutRotating(t *testing.T) {
	db := inspectionPostgres(t)
	if err := db.Exec(`INSERT INTO roles (role_key,name,status) VALUES ('QC','测试','ACTIVE'),('BE','后端','ACTIVE')`).Error; err != nil {
		t.Fatal(err)
	}
	credentials, _, _ := inspectionstore.New()
	s := &svc.ServiceContext{DefaultDB: db, InspectionCredentials: credentials}
	put := PutInspectionUserHandler(s)
	if w := callInspectionUser(put, "legacy", `{"displayName":"legacy probe"}`); w.Code != 201 {
		t.Fatalf("create status=%d", w.Code)
	}
	if w := callInspectionUser(put, "legacy", `{"displayName":"legacy probe","roleKey":"QC"}`); w.Code != 200 {
		t.Fatalf("backfill status=%d", w.Code)
	}
	before, err := credentials.List(t.Context(), nil)
	if err != nil || len(before) != 1 {
		t.Fatal("missing credential")
	}
	if w := callInspectionUser(put, "legacy", `{"displayName":"legacy probe","roleKey":"missing"}`); w.Code != 400 {
		t.Fatalf("invalid append status=%d", w.Code)
	}
	after, err := credentials.List(t.Context(), nil)
	if err != nil || len(after) != 1 || before[0].Token != after[0].Token {
		t.Fatal("failed role replacement rotated token")
	}
	var count int64
	if err := db.Table("user_roles").Where("user_id = ? AND deleted_at IS NULL", before[0].UserID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatal("failed replacement did not roll back role bindings")
	}
}

func TestInspectionUpdateWithoutTokenRotation(t *testing.T) {
	db := inspectionPostgres(t)
	if err := db.Exec(`INSERT INTO roles (role_key,name,status) VALUES ('QC','测试','ACTIVE')`).Error; err != nil {
		t.Fatal(err)
	}
	credentials, _, _ := inspectionstore.New()
	s := &svc.ServiceContext{DefaultDB: db, InspectionCredentials: credentials}
	put := PutInspectionUserHandler(s)
	if w := callInspectionUser(put, "missing", `{"displayName":"missing","updateToken":false}`); w.Code != 404 {
		t.Fatalf("missing status=%d", w.Code)
	}
	var count int64
	db.Table("users").Where("user_key = 'inspection:missing'").Count(&count)
	if count != 0 {
		t.Fatal("false created a new user")
	}
	w := callInspectionUser(put, "rename", `{"displayName":"before"}`)
	if w.Code != 201 {
		t.Fatal("create failed")
	}
	var before struct {
		Data types.InspectionUserResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &before); err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{false, true} {
		if _, err := credentials.SetEnabled(t.Context(), before.Data.CredentialID, enabled); err != nil {
			t.Fatal(err)
		}
		w = callInspectionUser(put, "rename", `{"displayName":"after","roleKey":"QC","updateToken":false}`)
		var after struct {
			Data types.InspectionUserResult `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &after); err != nil {
			t.Fatal(err)
		}
		if w.Code != 200 || after.Data.Token != "" || after.Data.TokenHash != before.Data.TokenHash || after.Data.Enabled != enabled || after.Data.Created || after.Data.DisplayName != "after" || after.Data.CredentialID != before.Data.CredentialID {
			t.Fatal("non-rotating PUT changed credentials")
		}
	}
	var name string
	if err := db.Table("users").Select("username").Where("id = ?", before.Data.UserID).Scan(&name).Error; err != nil || name != "after" {
		t.Fatal("PostgreSQL name not updated")
	}
	rows, err := credentials.List(t.Context(), nil)
	if err != nil || len(rows) != 1 || rows[0].DisplayName != "after" {
		t.Fatal("credential name not synchronized")
	}
	if _, err := credentials.Authenticate(t.Context(), before.Data.Token); err != nil {
		t.Fatal("original token invalidated")
	}
	w = callInspectionUser(put, "rename", `{"displayName":"rollback","roleKey":"missing","updateToken":false}`)
	if w.Code != 400 {
		t.Fatal("invalid role accepted")
	}
	if err := db.Table("users").Select("username").Where("id = ?", before.Data.UserID).Scan(&name).Error; err != nil || name != "after" {
		t.Fatal("invalid role did not roll back name")
	}
	w = callInspectionUser(put, "rename", `{"displayName":"rotated","updateToken":true}`)
	var rotated struct {
		Data types.InspectionUserResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &rotated); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || rotated.Data.Token == before.Data.Token || rotated.Data.DisplayName != "rotated" {
		t.Fatal("explicit rotation failed")
	}
}

func TestInspectionRoleReplacementPreservesOwner(t *testing.T) {
	db := inspectionPostgres(t)
	if err := db.Exec(`INSERT INTO roles (role_key,name,status) VALUES ('QC','测试','ACTIVE'),('BE','后端','ACTIVE'),('PD','产品','ACTIVE'),('OWNER','负责人','ACTIVE')`).Error; err != nil {
		t.Fatal(err)
	}
	credentials, _, _ := inspectionstore.New()
	put := PutInspectionUserHandler(&svc.ServiceContext{DefaultDB: db, InspectionCredentials: credentials})
	w := callInspectionUser(put, "single", `{"displayName":"single","roleKey":"QC"}`)
	if w.Code != 201 {
		t.Fatal("create failed")
	}
	var result struct {
		Data types.InspectionUserResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO user_roles(user_id,role_id) SELECT ?,id FROM roles WHERE role_key IN ('BE','OWNER')`, result.Data.UserID).Error; err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{"displayName":"single","roleKey":""}`, `{"displayName":"single","roleKeys":["QC"]}`} {
		if w := callInspectionUser(put, "single", body); w.Code != 400 {
			t.Fatal("invalid role input accepted")
		}
	}
	if w := callInspectionUser(put, "single", `{"displayName":"single","updateToken":false}`); w.Code != 200 {
		t.Fatal("omission failed")
	}
	var count int64
	if err := db.Table("user_roles").Where("user_id = ? AND deleted_at IS NULL", result.Data.UserID).Count(&count).Error; err != nil || count != 3 {
		t.Fatal("omission modified roles")
	}
	for i := 0; i < 2; i++ {
		if w := callInspectionUser(put, "single", `{"displayName":"single","roleKey":"PD","updateToken":false}`); w.Code != 200 {
			t.Fatal("replacement failed")
		}
	}
	var keys []string
	if err := db.Table("user_roles ur").Joins("JOIN roles r ON r.id=ur.role_id").Where("ur.user_id=? AND ur.deleted_at IS NULL", result.Data.UserID).Order("r.role_key").Pluck("r.role_key", &keys).Error; err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0] != "OWNER" || keys[1] != "PD" {
		t.Fatalf("replacement roles=%v", keys)
	}
}
