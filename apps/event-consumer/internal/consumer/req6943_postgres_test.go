package consumer

import (
	"context"
	"errors"
	"fmt"
	"gateai_aicp/apps/event-consumer/internal/builder"
	_ "gateai_aicp/apps/event-consumer/internal/builder/auto"
	"gateai_aicp/apps/event-consumer/internal/model"
	"gateai_aicp/apps/event-consumer/internal/topology"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"path/filepath"
	"testing"
)

func TestREQ6943PostgresMissionArtifactRoutingScope(t *testing.T) {
	dsn := os.Getenv("AGENT_MISSION_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated req6943_test PostgreSQL")
	}
	db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		t.Fatal(e)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	var database string
	db.Raw("SELECT current_database()").Scan(&database)
	if database != "req6943_test" {
		t.Fatal(database)
	}
	loaded, e := topology.LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if e != nil {
		t.Fatal(e)
	}
	match := loaded.MatchRouteForResource("artifact", "POST", "/api/agent/missions/mis-1/artifacts")
	if match == nil {
		t.Fatal("missing route")
	}
	rollback := errors.New("rollback owned fixture schema")
	e = db.Transaction(func(tx *gorm.DB) error {
		schema := "req6943_topology_" + uuid.NewString()[:8]
		if err := tx.Exec("CREATE SCHEMA " + schema).Error; err != nil {
			return err
		}
		if err := tx.Exec("SET LOCAL search_path TO " + schema).Error; err != nil {
			return err
		}
		fixture := `CREATE TABLE task_artifacts(id text,artifact_kind text,source_url text,title text,status text,artifact_type text,format text,mime_type text,size_bytes bigint,storage_object_id text,task_id text,requirement_node_id text,work_item_id text,created_by text,created_at timestamptz,updated_at timestamptz);
 CREATE TABLE users(id text,username text);CREATE TABLE requirement_nodes(id text,requirement_id text);CREATE TABLE requirement_tasks(id text,requirement_id text,requirement_node_id text,work_item_id text);CREATE TABLE requirements(id text,project_id text,business_id text);CREATE TABLE projects(id text,space_id text);CREATE TABLE spaces(id text,name text);CREATE TABLE requirement_business(requirement_id text,business_id text);CREATE TABLE storage_objects(id text,bucket text,object_key text,content_type text,size_bytes bigint,checksum text);
 CREATE TABLE artifacts_owner_bindings(artifact_id text,owner_id text,owner_type text,deleted_at timestamptz);CREATE TABLE missions(id text,space_id text,deleted_at timestamptz);CREATE TABLE mission_business(mission_id text,business_id text,business_type text,deleted_at timestamptz);
 INSERT INTO task_artifacts(id,artifact_kind,source_url,title,status,artifact_type,created_at,updated_at)VALUES('art-1','LINK','https://example.com/link','材料','ACTIVE','DRAFT',now(),now());
 INSERT INTO artifacts_owner_bindings VALUES('art-1','mis-1','mission',NULL);INSERT INTO missions VALUES('mis-1','space-1',NULL);INSERT INTO spaces VALUES('space-1','空间');INSERT INTO mission_business VALUES('mis-1','biz-1','LEAD',NULL),('mis-1','biz-2','COLLABORATION',NULL),('mis-1','hidden','COLLABORATION',now());`
		if err := tx.Exec(fixture).Error; err != nil {
			return err
		}
		params := WriteParams{AggregateID: "art-1", ResourceCfg: match.ResourceCfg, RouteCfg: match.RouteCfg, RequestEvent: model.RequestEvent{ResponseBody: `{"code":0,"data":{"ok":true,"status":"succeeded","action_id":"a","result":{"artifact_id":"art-1"}}}`}}
		base, err := BuildPayloadFromYAML(tx, params)
		if err != nil {
			return err
		}
		payload, err := builder.Build(context.Background(), builder.NewBuilderContext(tx), "artifact", "art-1", "artifact.created", base)
		if err != nil {
			return err
		}
		if payload["targetId"] != "mis-1" || payload["spaceId"] != "space-1" || payload["businessId"] != "biz-1" || payload["fetchAllowed"] != false {
			return fmt.Errorf("mission scope lost: %v", payload)
		}
		if ids, ok := payload["businessIds"].([]string); !ok || len(ids) != 2 {
			return fmt.Errorf("business filters lost: %v", payload["businessIds"])
		}
		if err := tx.Exec("UPDATE missions SET deleted_at=now() WHERE id='mis-1'").Error; err != nil {
			return err
		}
		base, err = BuildPayloadFromYAML(tx, params)
		if err != nil {
			return err
		}
		if _, err = builder.Build(context.Background(), builder.NewBuilderContext(tx), "artifact", "art-1", "artifact.created", base); err == nil {
			return fmt.Errorf("deleted owner lost scope but still emitted")
		}
		return rollback
	})
	if !errors.Is(e, rollback) {
		t.Fatal(e)
	}
}
