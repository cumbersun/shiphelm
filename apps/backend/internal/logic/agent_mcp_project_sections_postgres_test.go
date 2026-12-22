package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"testing"
)

func TestV2ProjectMaterialsPostgresBoundedMetadata(t *testing.T) {
	dsn := os.Getenv("AGENT_MISSION_TEST_DSN")
	if dsn == "" {
		t.Skip("requires dedicated req6943_test")
	}
	db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		t.Fatal(e)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	var name string
	db.Raw("SELECT current_database()").Scan(&name)
	if name != "req6943_test" {
		t.Fatal("test database required")
	}
	tx := db.Begin()
	defer tx.Rollback()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(tx.Exec(`CREATE TABLE requirements(id uuid PRIMARY KEY,project_id uuid,deleted_at timestamptz);
 CREATE TABLE requirement_phases(id uuid PRIMARY KEY,requirement_id uuid,deleted_at timestamptz);
 CREATE TABLE requirement_nodes(id uuid PRIMARY KEY,requirement_phase_id uuid,deleted_at timestamptz);
 CREATE TABLE requirement_tasks(id uuid PRIMARY KEY,requirement_node_id uuid,deleted_at timestamptz);
 CREATE TABLE documents(id uuid PRIMARY KEY,biz_type text,biz_id uuid,title text,storage_object_id uuid,deleted_at timestamptz);`).Error)
	project, other, visible, hidden := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(tx.Exec("INSERT INTO requirements(id,project_id) VALUES(?,?),(?,?)", visible, project, hidden, project).Error)
	doc, secretDoc, art, secretArt := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(tx.Exec("INSERT INTO documents(id,biz_type,biz_id,title) VALUES(?,'REQUIREMENT',?,'visible document'),(?,'REQUIREMENT',?,'SECRET document')", doc, visible, secretDoc, hidden).Error)
	must(tx.Exec("INSERT INTO task_artifacts(id,requirement_id,status,artifact_kind,artifact_type,title,mime_type) VALUES(?,?,'ACTIVE','LINK','FINAL','visible ART','text/uri-list'),(?,?,'ACTIVE','LINK','FINAL','SECRET ART','text/uri-list')", art, visible, secretArt, hidden).Error)
	for i, p := range []string{project, project, other} {
		must(tx.Exec(`INSERT INTO storage_objects(id,status,object_key,content_type,size_bytes,extra) VALUES(?,'ACTIVE',?,'application/pdf',10,jsonb_build_object('projectId',?::text,'title',?::text,'fileName','a.pdf'))`, uuid.NewString(), uuid.NewString(), p, []string{"one", "two", "SECRET file"}[i]).Error)
	}
	l := NewAgentMCPLogic(context.Background(), &svc.ServiceContext{DefaultDB: tx, StorageClient: &v2DocumentStorage{}})
	ids := tx.Table("requirements").Select("id").Where("id=?", visible)
	options, e := normalizeAgentProjectSectionOptions(project, "actor", AgentProjectSectionOptions{Limit: 2})
	must(e)
	seen := map[string]bool{}
	for page := 0; page < 5; page++ {
		result, e := l.loadAgentProjectMaterials(project, ids, options)
		must(e)
		if len(result.Items) > 2 {
			t.Fatal("unbounded material page")
		}
		for _, item := range result.Items {
			if item.ID == secretArt || item.ID == secretDoc || item.Title == "SECRET file" || seen[item.MaterialKind+item.ID] {
				t.Fatal("leaked or duplicate material", item)
			}
			seen[item.MaterialKind+item.ID] = true
		}
		if !result.HasMore {
			break
		}
		options, e = normalizeAgentProjectSectionOptions(project, "actor", AgentProjectSectionOptions{Limit: 2, MaterialsCursor: result.NextCursor})
		must(e)
	}
	if len(seen) != 4 {
		t.Fatalf("got %d visible typed materials, want 4", len(seen))
	}
	t.Log("actual union SQL: two pages, native files + legacy document + ART, hidden requirement and foreign project excluded")
}
