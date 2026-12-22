package logic

import (
	"context"
	"os"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Run against a disposable database; all fixture tables are transaction-local.
func TestAgentBusinessListPostgresMatchesCreationTree(t *testing.T) {
	dsn := os.Getenv("MCP_REFERENCE_LIST_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated mcp_business_hotfix_test PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	var database string
	if err := db.Raw("SELECT current_database()").Scan(&database).Error; err != nil || database != "mcp_business_hotfix_test" {
		t.Fatalf("requires disposable mcp_business_hotfix_test: database=%q err=%v", database, err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	if err := tx.Exec(`
CREATE TEMP TABLE spaces(id text PRIMARY KEY, name text, description text DEFAULT '', status text DEFAULT 'ACTIVE', is_default boolean DEFAULT false, created_by text, updated_by text, created_at timestamptz DEFAULT now(), updated_at timestamptz DEFAULT now(), deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE business(id text PRIMARY KEY, name text, parent_id text, description text DEFAULT '', status text DEFAULT 'ACTIVE', iteration_mode text DEFAULT 'none', created_by text, updated_by text, created_at timestamptz DEFAULT now(), updated_at timestamptz DEFAULT now(), deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE space_business(space_id text, business_id text, deleted_at timestamptz) ON COMMIT DROP;
INSERT INTO spaces(id,name) VALUES('sec','SEC'),('cex','CEX&DEX&LDT');
INSERT INTO business(id,name,status,parent_id) VALUES('legacy-sec','SEC','INACTIVE',NULL),('appsec','APPSEC','ACTIVE',NULL),('child','APPSEC-child','ACTIVE','appsec'),('sec-appsec','SEC-APPSEC','ACTIVE',NULL);
INSERT INTO space_business VALUES('sec','legacy-sec',NULL),('sec','appsec',NULL),('sec','child',NULL),('cex','sec-appsec',NULL);
`).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids": []string{"sec"}, "authorized_business_ids": []string{"legacy-sec"},
	})
	service := &svc.ServiceContext{DefaultDB: tx, SpaceRepo: repo.NewSpaceRepository(tx), BusinessRepo: repo.NewBusinessRepository(tx), BusinessModuleRepo: emptyBusinessModuleRepo{}}
	agent := NewAgentMCPLogic(ctx, service)
	tree, err := NewLifecycleAPILogic(ctx, service).ListBusinessesTree(&types.LifecycleBusinessesTreeQuery{SpaceID: "sec"})
	if err != nil {
		t.Fatal(err)
	}
	pageIDs := map[string]bool{}
	for _, space := range tree.List {
		for _, business := range space.Businesses {
			pageIDs[business.ID] = true
			for _, child := range business.Children {
				pageIDs[child.ID] = true
			}
		}
	}
	result, err := agent.ListBusinesses(&types.AgentBusinessListRequest{SpaceID: agentReferenceString("sec")})
	if err != nil || result.Total != len(pageIDs) || result.Total != 3 {
		t.Fatalf("page IDs=%v MCP=%+v err=%v", pageIDs, result, err)
	}
	for _, business := range result.Businesses {
		if !pageIDs[business.ID] || business.Space.ID != "sec" || business.Space.Name != "SEC" {
			t.Fatalf("MCP business not in page tree: %+v", business)
		}
		// Match the confirmation card request: an exact business ID, no space_id.
		resolved, err := agent.ResolveEntities(&types.AgentEntityResolveRequest{Query: business.ID, EntityTypes: []string{"business"}, Limit: 2})
		if err != nil || resolved.Resolution != "resolved" || resolved.Entity == nil || resolved.Entity.ID != business.ID || resolved.Entity.DisplayName != business.Name {
			t.Fatalf("listed ID cannot be named for confirmation: business=%+v result=%+v err=%v", business, resolved, err)
		}
	}
	for _, tc := range []struct {
		name string
		req  types.AgentBusinessListRequest
		ids  []string
	}{
		{"keyword", types.AgentBusinessListRequest{Keyword: agentReferenceString("appsec"), Status: agentReferenceString("ACTIVE")}, []string{"appsec", "child"}},
		{"exact ID", types.AgentBusinessListRequest{BusinessID: agentReferenceString("appsec")}, []string{"appsec"}},
		{"parent", types.AgentBusinessListRequest{ParentBusinessID: agentReferenceString("appsec")}, []string{"child"}},
		{"inactive", types.AgentBusinessListRequest{Status: agentReferenceString("INACTIVE")}, []string{"legacy-sec"}},
		{"other space ID", types.AgentBusinessListRequest{BusinessID: agentReferenceString("sec-appsec")}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := agent.ListBusinesses(&tc.req)
			if err != nil || got.Total != len(tc.ids) {
				t.Fatalf("got=%+v want IDs=%v err=%v", got, tc.ids, err)
			}
			for _, business := range got.Businesses {
				if !containsAgentID(tc.ids, business.ID) {
					t.Fatalf("unexpected business %+v", business)
				}
			}
		})
	}
	if _, err := agent.ListBusinesses(&types.AgentBusinessListRequest{SpaceID: agentReferenceString("cex")}); err == nil {
		t.Fatal("must reject an inaccessible space")
	}
	// The selected reference ID is the same ID consumed by Bug creation.
	if err := NewBugLogic(ctx, service).validateBusinessSelectable("appsec"); err != nil {
		t.Fatalf("listed APPSEC cannot be resolved for Bug creation: %v", err)
	}
}
