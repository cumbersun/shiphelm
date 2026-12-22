package migrations

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
)

// The supplied server is test-only; each run creates and removes its own database.
func TestWorkflowFormReferenceMigrationPostgres(t *testing.T) {
	rawDSN := os.Getenv("WORKFLOW_FORM_MIGRATION_TEST_DSN")
	if rawDSN == "" {
		t.Skip("WORKFLOW_FORM_MIGRATION_TEST_DSN is not set")
	}
	parsed, err := url.Parse(rawDSN)
	if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") {
		t.Fatal("test DSN must be a PostgreSQL URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := sql.Open("postgres", rawDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	name := "workflow_form_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.ExecContext(ctx, `CREATE DATABASE "`+name+`"`); err != nil {
		t.Fatal(err)
	}
	var db *sql.DB
	t.Cleanup(func() {
		if db != nil {
			_ = db.Close()
		}
		if _, err := admin.Exec(`DROP DATABASE "` + name + `"`); err != nil {
			t.Errorf("remove disposable test database: %v", err)
		}
	})
	parsed.Path = "/" + name
	db, err = sql.Open("postgres", parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile(workflowFormReferenceMigration)
	if err != nil {
		t.Fatal(err)
	}
	runMigration := func() {
		t.Helper()
		if _, err := db.ExecContext(ctx, string(migration)); err != nil {
			t.Fatal(err)
		}
	}
	// Fresh installations may not have the workflows table yet.
	runMigration()
	if _, err := db.ExecContext(ctx, `
		CREATE TABLE public.workflows (id text PRIMARY KEY, graph jsonb, status text, updated_at timestamptz);
		CREATE TABLE public.workflow_publications (id text PRIMARY KEY, graph jsonb);
	`); err != nil {
		t.Fatal(err)
	}
	fixtures := []struct{ id, before, after string }{
		{
			"work-item",
			`{"nodes":[{"id":"work-item","outputSchema":{"mode":"ENTITY_FIELDS","targetType":"WORK_ITEM","aiSuggestions":true,"fields":[{"key":"plannedStartAt","label":"旧开始","type":"DATE","aiSuggestions":true},{"key":"plannedEndAt","label":"旧结束","aiSuggestions":false},{"key":"estimateDays","aiSuggestions":true},{"key":"description","label":"旧描述"}]}}],"edges":[]}`,
			`{"nodes":[{"id":"work-item","outputSchema":{"mode":"ENTITY_FIELDS","targetType":"WORK_ITEM","aiSuggestions":true,"fields":[{"key":"work_item_planned_start_at","aiSuggestions":true},{"key":"work_item_planned_end_at","aiSuggestions":false},{"key":"estimate_days","aiSuggestions":true},{"key":"description"}]}}],"edges":[]}`,
		},
		{
			"requirement",
			`{"nodes":[{"id":"requirement","outputSchema":{"mode":"ENTITY_FIELDS","targetType":"REQUIREMENT","fields":[{"key":"needsTranslation","aiSuggestions":false},{"key":"expectedGoLive"},{"key":"plannedStartAt","aiSuggestions":true},{"key":"plannedEndAt"}]}}],"edges":[]}`,
			`{"nodes":[{"id":"requirement","outputSchema":{"mode":"ENTITY_FIELDS","targetType":"REQUIREMENT","fields":[{"key":"requires_translation","aiSuggestions":false},{"key":"expected_release_at"},{"key":"planned_start_at","aiSuggestions":true},{"key":"planned_end_at"}]}}],"edges":[]}`,
		},
		{
			"mixed-nodes",
			`{"nodes":[{"id":"first","outputSchema":{"mode":"ENTITY_FIELDS","targetType":"MISSION","fields":[{"key":"plannedEndAt","aiSuggestions":false}]}},{"id":"second","outputSchema":{"mode":"SCENARIO_FIELDS","profile":"ABEE_BASIC_INFO","fields":[{"key":"title","label":"需求标题","aiSuggestions":true}]}},{"id":"third","outputSchema":{"title":"自定义表单","fields":[{"key":"custom","label":"自定义","type":"TEXT"}]}}],"edges":[{"source":"first","target":"second"}]}`,
			`{"nodes":[{"id":"first","outputSchema":{"mode":"ENTITY_FIELDS","targetType":"MISSION","fields":[{"key":"planned_end_at","aiSuggestions":false}]}},{"id":"second","outputSchema":{"mode":"SCENARIO_FIELDS","profile":"ABEE_BASIC_INFO","fields":[{"key":"title","label":"需求标题","aiSuggestions":true}]}},{"id":"third","outputSchema":{"title":"自定义表单","fields":[{"key":"custom","label":"自定义","type":"TEXT"}]}}],"edges":[{"source":"first","target":"second"}]}`,
		},
		{"already-normalized", `{"nodes":[{"outputSchema":{"mode":"ENTITY_FIELDS","targetType":"WORK_ITEM","fields":[{"key":"work_item_planned_end_at","aiSuggestions":false}]}}],"edges":[]}`, ""},
		{"no-fields", `{"nodes":[{"outputSchema":{"mode":"ENTITY_FIELDS","fields":null}}],"edges":[]}`, `{"nodes":[{"outputSchema":{"mode":"ENTITY_FIELDS","fields":[]}}],"edges":[]}`},
		{"empty-nodes", `{"nodes":[],"edges":[]}`, ""},
		{"no-nodes", `{"description":"legacy workflow"}`, ""},
		{"invalid-nodes", `{"nodes":{}}`, ""},
	}
	const updatedAt = "2026-10-01T01:02:03Z"
	for _, fixture := range fixtures {
		if _, err := db.ExecContext(ctx, `INSERT INTO public.workflows VALUES ($1,$2::jsonb,'PUBLISHED',$3::timestamptz)`, fixture.id, fixture.before, updatedAt); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO public.workflow_publications VALUES ($1,$2::jsonb)`, fixture.id, fixture.before); err != nil {
			t.Fatal(err)
		}
	}
	runMigration()
	versions := map[string]string{}
	for _, fixture := range fixtures {
		t.Run(fixture.id, func(t *testing.T) {
			expected := fixture.after
			if expected == "" {
				expected = fixture.before
			}
			var matches, statusPreserved, timestampPreserved, snapshotPreserved bool
			var actual, version string
			err := db.QueryRowContext(ctx, `SELECT graph=$2::jsonb, status='PUBLISHED', updated_at=$3::timestamptz, graph::text, xmin::text FROM public.workflows WHERE id=$1`, fixture.id, expected, updatedAt).
				Scan(&matches, &statusPreserved, &timestampPreserved, &actual, &version)
			if err != nil {
				t.Fatal(err)
			}
			if !matches || !statusPreserved || !timestampPreserved {
				t.Fatalf("unexpected normalization or modified lifecycle metadata: graph=%s status=%v timestamp=%v", actual, statusPreserved, timestampPreserved)
			}
			if err := db.QueryRowContext(ctx, `SELECT graph=$2::jsonb FROM public.workflow_publications WHERE id=$1`, fixture.id, fixture.before).Scan(&snapshotPreserved); err != nil || !snapshotPreserved {
				t.Fatalf("published snapshot changed: %v", err)
			}
			versions[fixture.id] = version
		})
	}
	runMigration()
	for _, fixture := range fixtures {
		var version string
		if err := db.QueryRowContext(ctx, `SELECT xmin::text FROM public.workflows WHERE id=$1`, fixture.id).Scan(&version); err != nil {
			t.Fatal(err)
		}
		if version != versions[fixture.id] {
			t.Errorf("second migration rewrote %s; migration must be idempotent", fixture.id)
		}
	}
	for _, table := range []string{"agent_field_bindings", "field_proposals"} {
		var absent bool
		if err := db.QueryRowContext(ctx, `SELECT to_regclass($1) IS NULL`, "public."+table).Scan(&absent); err != nil || !absent {
			t.Errorf("unexpected execution table %s: %v", table, err)
		}
	}
}
