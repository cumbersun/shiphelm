package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"testing"
)

func TestQualityReviewKeepsDesignVisibleIntegration(t *testing.T) {
	dsn := os.Getenv("REQ3436_REVIEW_TEST_DSN")
	if dsn == "" {
		t.Skip("REQ3436_REVIEW_TEST_DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	defer raw.Close()
	tx := db.Begin()
	defer tx.Rollback()
	exec := func(q string) {
		t.Helper()
		if err := tx.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TEMP TABLE requirements(id text,extra jsonb,current_visible_node_id text,updated_at timestamptz,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE roles(id text,role_key text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_phases(id text,phase_order int,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_nodes(id text,requirement_id text,requirement_phase_id text,node_code text,status text,role_id text,sort_order int,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE work_items(id text,requirement_id text,requirement_node_id text,work_item_type text,status text,extra jsonb,deleted_at timestamptz) ON COMMIT DROP;
 INSERT INTO requirements VALUES('req','{}','external',now(),NULL);
 INSERT INTO roles VALUES('pd','PD',NULL);
 INSERT INTO requirement_phases VALUES('design',1,NULL),('external',2,NULL);
 INSERT INTO requirement_nodes VALUES('design','req','design','research_1','done','pd',1,NULL),('external','req','external','external_1','pending','pd',1,NULL);
 INSERT INTO work_items VALUES('review1','req','design','review','in_progress','{"review":{"reviewType":"REQUIREMENT_QUALITY_REVIEW","blocksNextNode":false}}',NULL),('review2','req','design','review','pending','{"review":{"reviewType":"REQUIREMENT_QUALITY_REVIEW","blocksNextNode":false}}',NULL);`)
	check := func(want string) {
		t.Helper()
		got := refreshCurrentVisibleNode(context.Background(), &svc.ServiceContext{DefaultDB: tx}, "req")
		if got != want {
			t.Fatalf("visible=%s, want=%s", got, want)
		}
		var stored string
		if err := tx.Raw("SELECT current_visible_node_id FROM requirements WHERE id='req'").Scan(&stored).Error; err != nil || stored != want {
			t.Fatalf("stored=%s err=%v", stored, err)
		}
	}
	check("design")
	exec("UPDATE work_items SET status='completed' WHERE id='review1'")
	check("design")
	exec("UPDATE work_items SET status='completed' WHERE id='review2'")
	qualityLogic := &RequirementQualityReviewLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{DefaultDB: tx}}
	qualityLogic.autoCompleteRequirementAfterQualityReview(context.Background(), "review2")
	var afterCompletion string
	if err := tx.Raw("SELECT current_visible_node_id FROM requirements WHERE id='req'").Scan(&afterCompletion).Error; err != nil || afterCompletion != "external" {
		t.Fatalf("quality completion must refresh projection: got=%s err=%v", afterCompletion, err)
	}
	check("external")
	exec("UPDATE work_items SET status='in_progress' WHERE id='review1'")
	check("design")
	exec("UPDATE work_items SET deleted_at=now() WHERE id='review1'")
	check("external")
}
