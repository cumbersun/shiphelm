package logic

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Uses a disposable schema; never applies migrations to public or existing tables.
func TestMulticaMissionPostgres(t *testing.T) {
	dsn := os.Getenv("MULTICA_TEST_DSN")
	if dsn == "" {
		t.Skip("set MULTICA_TEST_DSN to an isolated PostgreSQL test database")
	}
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := admin.DB()
	defer raw.Close()
	schema := "req11304_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP SCHEMA " + schema + " CASCADE")
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		u, e := url.Parse(dsn)
		if e != nil {
			t.Fatal(e)
		}
		q := u.Query()
		q.Set("search_path", schema)
		u.RawQuery = q.Encode()
		dsn = u.String()
	} else {
		dsn += " search_path=" + schema
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	defer conn.Close()
	conn.SetMaxOpenConns(8)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	old, err := os.ReadFile("../../sql/migrations/add_multica_integration.sql")
	must(err)
	must(db.Exec(string(old)).Error)
	workspace, agent, owner, node, item := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	insert := func(id string, workItem, nodeID, missionID any, remote any) error {
		return db.Exec(`INSERT INTO work_item_multica_bindings(id,work_item_id,requirement_node_id,mission_id,endpoint_profile,workspace_id,workspace_slug,agent_id,initial_status,state,request_id,created_by,remote_issue_id) VALUES(?,?,?,?,'test',?,'quality',?,'todo','bound',?,?,?)`, id, workItem, nodeID, missionID, workspace, agent, uuid.NewString(), owner, remote).Error
	}
	legacy := uuid.NewString()
	must(db.Exec(`INSERT INTO work_item_multica_bindings(id,work_item_id,requirement_node_id,endpoint_profile,workspace_id,workspace_slug,agent_id,initial_status,state,request_id,created_by) VALUES(?,?,?,'test',?,'quality',?,'todo','bound',?,?)`, legacy, item, node, workspace, agent, uuid.NewString(), owner).Error)
	migration, err := os.ReadFile("../../sql/migrations/add_mission_multica_bindings.sql")
	must(err)
	must(db.Exec(string(migration)).Error)
	must(db.Exec(string(migration)).Error)
	bugMigration, err := os.ReadFile("../../sql/migrations/add_bug_multica_bindings.sql")
	must(err)
	must(db.Exec(string(bugMigration)).Error)
	must(db.Exec(string(bugMigration)).Error)
	bugID := uuid.NewString()
	insertBug := func(mission any) error {
		return db.Exec(`INSERT INTO work_item_multica_bindings(id,bug_id,mission_id,endpoint_profile,workspace_id,workspace_slug,agent_id,initial_status,state,request_id,created_by) VALUES(?,?,?,'test',?,'quality',?,'todo','bound',?,?)`, uuid.NewString(), bugID, mission, workspace, agent, uuid.NewString(), owner).Error
	}
	if insertBug(uuid.NewString()) == nil {
		t.Fatal("accepted mixed bug and mission target")
	}
	must(insertBug(nil))
	if insertBug(nil) == nil {
		t.Fatal("accepted duplicate Bug binding")
	}
	var binding MulticaBinding
	must(db.Table("work_item_multica_bindings").Where("id=?", legacy).Take(&binding).Error)
	if binding.WorkItemID != item || binding.MissionID != "" {
		t.Fatal(binding)
	}
	mission := uuid.NewString()
	remote := uuid.NewString()
	must(insert(uuid.NewString(), nil, nil, mission, remote))
	must(db.Table("work_item_multica_bindings").Where("mission_id=?", mission).Take(&MulticaBinding{}).Error)
	for _, tc := range []struct {
		name                      string
		wi, node, mission, remote any
	}{
		{"no target", nil, nil, nil, nil}, {"mixed", uuid.NewString(), node, uuid.NewString(), nil},
		{"missing node", uuid.NewString(), nil, nil, nil}, {"mission with node", nil, node, uuid.NewString(), nil},
		{"duplicate mission", nil, nil, mission, nil}, {"duplicate work item", item, node, nil, nil},
		{"remote bound to other type", uuid.NewString(), node, nil, remote},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := insert(uuid.NewString(), tc.wi, tc.node, tc.mission, tc.remote); err == nil {
				t.Fatal("database accepted invalid binding")
			}
		})
	}
	t.Run("concurrent unique target", func(t *testing.T) {
		id := uuid.NewString()
		results := make(chan error, 2)
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); results <- insert(uuid.NewString(), nil, nil, id, nil) }()
		}
		wg.Wait()
		close(results)
		successes := 0
		for err := range results {
			if err == nil {
				successes++
			}
		}
		if successes != 1 {
			t.Fatalf("successful inserts=%d", successes)
		}
	})
	t.Run("webhook resolves mission and credential", func(t *testing.T) {
		credential := uuid.NewString()
		must(db.Exec(`INSERT INTO user_integration_credentials(id,user_id,provider,endpoint_profile,token_fingerprint,status,aicp_mcp_credential_id,aicp_mcp_credential_user_id) VALUES(?,?,'multica','test','fingerprint','valid',?,?)`, uuid.NewString(), owner, credential, owner).Error)
		must(db.Exec(`UPDATE work_item_multica_bindings SET remote_identifier='MUL-11304' WHERE mission_id=?`, mission).Error)
		actual, e := (&dbMulticaWebhookBindingStore{db: db}).FindBound(context.Background(), "test", workspace, "MUL-11304")
		must(e)
		if actual.MissionID != mission || actual.WorkItemID != "" || actual.CredentialID != credential || actual.CredentialUserID != owner {
			t.Fatal(fmt.Sprintf("binding=%+v", actual))
		}
	})
}
