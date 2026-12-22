package localconversation

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"testing"
)

func TestPermissionSnapshot(t *testing.T) {
	for _, mode := range []string{"ask", "auto", "full", ""} {
		p, e := ResolveRequestContext(context.Background(), "hello", RequestSelection{PermissionMode: mode}, nil)
		if e != nil {
			t.Fatal(e)
		}
		var a map[string]any
		json.Unmarshal(p.Agent, &a)
		want := mode
		if want == "" {
			want = "ask"
		}
		if a["execution_permission_mode"] != want {
			t.Fatalf("permission missing: %s", p.Agent)
		}
		var m struct {
			Selection RequestSelection `json:"selection"`
		}
		json.Unmarshal(p.Meta, &m)
		if m.Selection.PermissionMode != want {
			t.Fatal("missing selection")
		}
	}
	if _, e := ResolveRequestContext(context.Background(), "hello", RequestSelection{PermissionMode: "bad"}, nil); e == nil {
		t.Fatal("invalid mode accepted")
	}
}

func TestPermissionGatewayPostgreSQL(t *testing.T) {
	dsn := os.Getenv("LOCAL_CONVERSATION_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated PostgreSQL required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	defer sqlDB.Close()
	schema := "permission_" + randomHex(t, 6)
	if err := db.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	db.Exec("SET search_path TO " + schema)
	db.Exec("CREATE TABLE local_gateway_devices(id text,revoked_at timestamptz,capabilities jsonb)")
	db.Exec(`INSERT INTO local_gateway_devices VALUES ('g',NULL,'[]')`)
	ask := json.RawMessage(`{"execution_permission_mode":"ask"}`)
	auto := json.RawMessage(`{"execution_permission_mode":"auto"}`)
	if !errors.Is(CheckPermissionGateway(db, "g", ask, "codex"), ErrPermissionGateway) {
		t.Fatal("old gateway accepted")
	}
	db.Exec(`UPDATE local_gateway_devices SET capabilities='["conversation_permissions_v1"]'`)
	if err := CheckPermissionGateway(db, "g", ask, "codex"); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(CheckPermissionGateway(db, "g", auto, "codex"), ErrPermissionGateway) {
		t.Fatal("old CLI auto accepted")
	}
	db.Exec(`UPDATE local_gateway_devices SET capabilities='["conversation_permissions_v1","codex_auto_review_v1"]'`)
	if err := CheckPermissionGateway(db, "g", auto, "codex"); err != nil {
		t.Fatal(err)
	}
	db.Exec(`UPDATE local_gateway_devices SET revoked_at=now()`)
	if !errors.Is(CheckPermissionGateway(db, "g", ask, "codex"), ErrPermissionGateway) {
		t.Fatal("revoked gateway accepted")
	}
}

func TestProviderPermissionCapabilities(t *testing.T) {
	for _, tc := range []struct{ provider, mode, want string }{
		{"codex", "auto", "codex_auto_review_v1"},
		{"cursor", "auto", "cursor_auto_review_v1"},
		{"cursor", "full", "cursor_full_access_v1"},
		{"cursor", "ask", "conversation_permissions_v1"},
	} {
		caps := requiredPermissionCapabilities(tc.provider, tc.mode)
		if caps[len(caps)-1] != tc.want {
			t.Fatalf("%s %s: %v", tc.provider, tc.mode, caps)
		}
	}
}
