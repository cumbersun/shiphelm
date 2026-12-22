package logic

import (
	"context"
	"fmt"
	"os"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Exercise the status reader used by node completion with real SQL rather than
// accepting a mocked projection string. Temporary tables never touch app rows.
func TestAcceptanceNodeCompletionStatusPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_MEMBER_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable acceptance fixture")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var safe bool
	if err := db.Raw(`SELECT current_database() LIKE 'product_acceptance_member_%' AND to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&safe).Error; err != nil || !safe {
		t.Fatal("isolated acceptance fixture required", err)
	}
	for _, reqType := range []string{"text", "uuid"} {
		for _, nodeType := range []string{"text", "uuid"} {
			t.Run(reqType+" requirement and "+nodeType+" node", func(t *testing.T) {
				tx := db.Begin()
				if tx.Error != nil {
					t.Fatal(tx.Error)
				}
				defer tx.Rollback()
				exec := func(query string, args ...any) {
					t.Helper()
					if err := tx.Exec(query, args...).Error; err != nil {
						t.Fatal(err)
					}
				}
				exec(`CREATE TEMP TABLE requirements(id uuid,status text,extra jsonb,template_id uuid,current_visible_node_id uuid,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE roles(id uuid,role_key text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE requirement_phases(id uuid,phase_code text,phase_order int,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE requirement_nodes(id uuid,requirement_id uuid,requirement_phase_id uuid,node_code text,title text,status text,role_id uuid,sort_order int,default_task_rules jsonb,skip_task_generation boolean,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE requirement_template_phases(id uuid,template_id uuid,phase_code text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE requirement_template_nodes(template_phase_id uuid,node_code text,status_text text,deleted_at timestamptz) ON COMMIT DROP;`)
				// Both type names come from the closed test matrix above.
				exec(fmt.Sprintf(`CREATE TEMP TABLE work_items(id uuid,requirement_id %s,requirement_node_id %s,work_item_type text,status text,extra jsonb,deleted_at timestamptz) ON COMMIT DROP`, reqType, nodeType))
				req, template, role, parent, next := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
				exec(`INSERT INTO requirements VALUES (?,'ACTIVE','{}',?,?,NULL)`, req, template, parent)
				exec(`INSERT INTO roles VALUES (?,'PD',NULL)`, role)
				for i, node := range []string{parent, next} {
					phase, tp := uuid.NewString(), uuid.NewString()
					code := fmt.Sprintf("NODE-%d", i)
					exec(`INSERT INTO requirement_phases VALUES (?,?,?,NULL)`, phase, code, i+1)
					exec(`INSERT INTO requirement_template_phases VALUES (?,?,?,NULL)`, tp, template, code)
					exec(`INSERT INTO requirement_template_nodes VALUES (?,?,?,NULL)`, tp, code, []string{"开发中", "测试中"}[i])
					exec(`INSERT INTO requirement_nodes VALUES (?,?,?,?,'active',?,1,NULL,false,NULL)`, node, req, phase, code, role)
				}
				review := uuid.NewString()
				exec(`INSERT INTO work_items VALUES (?,?,?,'review','pending','{"review":{"reviewType":"REQUIREMENT_QUALITY_REVIEW"}}',NULL)`, review, req, parent)
				service := &svc.ServiceContext{DefaultDB: tx}
				check := func(want string) {
					t.Helper()
					got, err := loadEffectiveRequirementStatuses(context.Background(), service, []string{req})
					if err != nil || got[req] != want {
						t.Fatalf("status=%v want=%s err=%v", got, want, err)
					}
				}
				check("开发中") // pre-created review does not activate early
				exec(`UPDATE requirement_nodes SET status='done' WHERE id=?`, parent)
				check("设计中")
				exec(`UPDATE work_items SET status='completed' WHERE id=?`, review)
				check("测试中")
				exec(`UPDATE work_items SET status='pending',deleted_at=now() WHERE id=?`, review)
				check("测试中")
				exec(`UPDATE requirements SET status='DONE' WHERE id=?`, req)
				check("已完成")
				exec(`UPDATE requirements SET status='TERMINATED' WHERE id=?`, req)
				check("已终止")
				var stored string
				if err := tx.Raw(`SELECT current_visible_node_id::text FROM requirements WHERE id=?`, req).Scan(&stored).Error; err != nil || stored != parent {
					t.Fatal("read changed stored node", stored, err)
				}
			})
		}
	}
}
