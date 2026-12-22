package mission

import (
	"gateai_aicp/apps/backend/internal/queryengine"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
)

func TestAcceptanceQueryPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated acceptance fixture")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	defer raw.Close()
	var marker bool
	if err := db.Raw(`SELECT to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&marker).Error; err != nil || !marker {
		t.Fatal("isolated fixture marker missing")
	}
	tx := db.Begin()
	defer tx.Rollback()
	if err := tx.Exec(`CREATE TEMP TABLE missions(id int,task_type text,deleted_at timestamptz) ON COMMIT DROP;CREATE TEMP TABLE mission_acceptance_records(mission_id int,result text) ON COMMIT DROP;CREATE TEMP TABLE product_acceptance_selections(id int,mission_id int) ON COMMIT DROP;
 INSERT INTO missions VALUES (1,'normal',null),(2,'acceptance',null),(3,'acceptance',null),(4,'acceptance',null),(5,'acceptance',now());INSERT INTO mission_acceptance_records VALUES (2,'passed'),(4,'failed'),(5,'passed');INSERT INTO product_acceptance_selections VALUES (99,null);`).Error; err != nil {
		t.Fatal(err)
	}
	expressions := map[string]string{}
	for _, field := range MissionFields {
		if field.Key == "task_type" || field.Key == "acceptance_result" {
			resolved, err := field.Resolver.Resolve(queryengine.ResolveContext{ResourceAlias: "m"})
			if err != nil {
				t.Fatal(err)
			}
			expressions[field.Key] = resolved.Expression
		}
	}
	result := expressions["acceptance_result"]
	if strings.Contains(result, "selections") || strings.Contains(result, "candidates") {
		t.Fatal("query reads unpublished decisions")
	}
	var count int64
	if err := tx.Table("missions m").Where("m.deleted_at IS NULL AND "+result+"=?", "passed").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("passed filter count %d %v", count, err)
	}
	if err := tx.Table("missions m").Where("m.deleted_at IS NULL AND "+result+"=?", "unselected").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("unselected filter count %d %v", count, err)
	}
	var groups []struct {
		Value *string
		Count int64
	}
	if err := tx.Raw("SELECT " + result + " AS value,count(*) AS count FROM missions m WHERE m.deleted_at IS NULL GROUP BY 1 ORDER BY 1").Scan(&groups).Error; err != nil || len(groups) != 4 {
		t.Fatalf("public grouping %+v %v", groups, err)
	}
	if err := tx.Table("missions m").Where("m.deleted_at IS NULL AND "+expressions["task_type"]+"=?", "acceptance").Count(&count).Error; err != nil || count != 3 {
		t.Fatalf("acceptance public count %d %v", count, err)
	}
}
