package consumer

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	_ "gateai_aicp/apps/event-consumer/internal/builder/auto"
	"gateai_aicp/apps/event-consumer/internal/config"
	"gateai_aicp/apps/event-consumer/internal/model"
	"gateai_aicp/apps/event-consumer/internal/topology"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestResourcePoolBusinessSnapshot(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "pool.sqlite")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.NexusOutbox{}); err != nil {
		t.Fatal(err)
	}
	exec := func(q string) {
		t.Helper()
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`
CREATE TABLE users(id TEXT, user_key TEXT, username TEXT, status TEXT, deleted_at DATETIME);
CREATE TABLE resource_pool_profiles(user_id TEXT, version INTEGER, updated_at DATETIME, in_sync_scope BOOL, employment_status TEXT, is_owner BOOL);
CREATE TABLE resource_pool_businesses(user_id TEXT, business_id TEXT, space_id TEXT, updated_by TEXT);
CREATE TABLE resource_pool_business_owners(user_id TEXT, business_id TEXT);
CREATE TABLE resource_pool_profile_modules(user_id TEXT, module_id TEXT, position INTEGER);
CREATE TABLE user_roles(user_id TEXT, role_id TEXT, deleted_at DATETIME);
CREATE TABLE roles(id TEXT, role_key TEXT, status TEXT, deleted_at DATETIME);
INSERT INTO users VALUES ('ek','ek-fe','EK','ACTIVE',NULL);
INSERT INTO resource_pool_profiles VALUES ('ek',7,'2026-11-20T03:20:00.100Z',true,'ACTIVE',true);
INSERT INTO resource_pool_businesses VALUES ('ek','market','space-1','editor'),('ek','trade','space-2',NULL);
INSERT INTO resource_pool_business_owners VALUES ('ek','market');
INSERT INTO resource_pool_profile_modules VALUES ('ek','module',0);
INSERT INTO roles VALUES ('role','FE','ACTIVE',NULL);
INSERT INTO user_roles VALUES ('ek','role',NULL);
`)
	topology, err := topology.LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatal(err)
	}
	consumer := New(db, topology, config.Config{})
	request := model.RequestEvent{Method: "PATCH", Path: "/api/resource-pool/people/ek", CompletedAt: time.Date(2026, 11, 20, 3, 20, 1, 0, time.UTC), RequestBody: `{"businessIds":["market","trade"]}`}
	check := func(version int64, want, wantReads int, event, status string) {
		t.Helper()
		if err := consumer.ProcessEvent(context.Background(), request); err != nil {
			t.Fatal(err)
		}
		var row model.NexusOutbox
		if err := db.Last(&row).Error; err != nil {
			t.Fatal(err)
		}
		var data struct {
			Payload struct {
				UserID               string            `json:"userId"`
				BusinessRevision     int64             `json:"businessRevision"`
				Status               string            `json:"status"`
				ReadBusinessBindings []json.RawMessage `json:"readBusinessBindings"`
				RoleKeys             []string          `json:"roleKeys"`
				ModuleIDs            []string          `json:"moduleIds"`
				OwnerBusinessIDs     []string          `json:"ownerBusinessIds"`
				BusinessBindings     []struct {
					BusinessID string `json:"businessId"`
					SpaceID    string `json:"spaceId"`
				} `json:"businessBindings"`
			} `json:"payload"`
		}
		if err := json.Unmarshal([]byte(row.Payload), &data); err != nil {
			t.Fatal(err)
		}
		if row.EventType != event || row.ObjectID != "ek" || data.Payload.UserID != "ek" || data.Payload.BusinessRevision != version || data.Payload.BusinessBindings == nil || len(data.Payload.BusinessBindings) != want {
			t.Fatalf("unexpected outbox row: %s", row.Payload)
		}
		p := data.Payload
		if p.Status != status || p.ReadBusinessBindings == nil || len(p.ReadBusinessBindings) != wantReads ||
			len(p.RoleKeys) != 1 || p.RoleKeys[0] != "FE" || len(p.ModuleIDs) != 1 || p.ModuleIDs[0] != "module" ||
			len(p.OwnerBusinessIDs) != 1 || p.OwnerBusinessIDs[0] != "market" {
			t.Fatalf("unexpected person metadata: %s", row.Payload)
		}
		if want > 0 && (data.Payload.BusinessBindings[0].BusinessID != "market" || data.Payload.BusinessBindings[0].SpaceID != "space-1") {
			t.Fatal(row.Payload)
		}
	}
	check(7, 2, 1, "resource_pool.businesses_changed", "active")
	exec("DELETE FROM resource_pool_businesses WHERE user_id='ek'")
	exec("UPDATE resource_pool_profiles SET version=8, updated_at='2026-11-20T03:20:00.200Z'")
	request.RequestBody = `{"businessIds":[]}`
	request.CompletedAt = request.CompletedAt.Add(100 * time.Millisecond)
	check(8, 0, 0, "resource_pool.businesses_changed", "active")
	request.RequestBody = `{"moduleIds":["module"]}`
	request.CompletedAt = request.CompletedAt.Add(100 * time.Millisecond)
	check(8, 0, 0, "resource_pool.person_changed", "active")

	exec("INSERT INTO resource_pool_businesses VALUES ('ek','market','space-1','editor')")
	exec("UPDATE resource_pool_profiles SET version=9, updated_at='2026-11-20T03:20:00.250Z', in_sync_scope=false, employment_status='INACTIVE'")
	request = model.RequestEvent{Method: "POST", Path: "/internal/v1/resource-pool/people/ek/snapshot", StatusCode: 200,
		CompletedAt: request.CompletedAt.Add(100 * time.Millisecond)}
	check(9, 1, 0, "resource_pool.person_changed", "inactive")
}
