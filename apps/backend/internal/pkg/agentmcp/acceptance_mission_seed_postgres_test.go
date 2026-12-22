package agentmcp

import (
	"database/sql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"os"
	"testing"
)

func TestAcceptanceMissionPermissionSeedPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_AGENT_SEED_TEST_DSN")
	if dsn == "" {
		t.Skip("requires dedicated empty PostgreSQL fixture")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM information_schema.tables WHERE table_schema='public'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("requires empty isolated schema: %d %v", count, err)
	}
	_, err = db.Exec(`CREATE TABLE permission_items(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),item_key text UNIQUE,name text,api_path text,http_method text,resource_type text,operation_type text,description text,deleted_at timestamptz,updated_at timestamptz,UNIQUE(api_path,http_method));
 CREATE TABLE permission_group_items(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),permission_item_id uuid,deleted_at timestamptz,updated_at timestamptz);
 CREATE TABLE audit_rules(method text,path_pattern text,enabled boolean,resource_type text,action_type text,description text,priority int,field_extractors jsonb,display_fields jsonb,prev_state_config jsonb,updated_at timestamptz,UNIQUE(method,path_pattern));`)
	if err != nil {
		t.Fatal(err)
	}
	seed, err := os.ReadFile("../../../sql/seeds/configure_agent_mcp_permissions_and_audit.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(seed)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO permission_group_items(permission_item_id) SELECT id FROM permission_items WHERE item_key IN ('AGENT_MISSION_GET','AGENT_MISSION_RESULT','AGENT_MISSION_ACTION'); UPDATE permission_items SET deleted_at=now(),name='stale' WHERE item_key='AGENT_MISSION_GET'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(seed)); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM permission_items WHERE item_key='AGENT_MISSION_GET' AND api_path='/api/agent/missions/*' AND http_method='GET' AND operation_type='READ' AND deleted_at IS NULL AND name<>'stale'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("seed projection count=%d err=%v", count, err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM permission_group_items pgi JOIN permission_items pi ON pi.id=pgi.permission_item_id WHERE pi.item_key IN ('AGENT_MISSION_GET','AGENT_MISSION_RESULT','AGENT_MISSION_ACTION') AND pgi.deleted_at IS NULL`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("independent grants retained: %d %v", count, err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM audit_rules WHERE action_type IN ('AGENT_MISSION_RESULT','AGENT_MISSION_ACTION') AND enabled`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("missing write audit contracts: %d %v", count, err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM audit_rules WHERE action_type='AGENT_MISSION_GET'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("read adapter creates write audit: %d %v", count, err)
	}
}
