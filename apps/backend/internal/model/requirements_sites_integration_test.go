package model

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// Use an isolated test database; all schema/data changes roll back together.
func TestRequirementSitesMigrationAndPersistenceIntegration(t *testing.T) {
	dsn := os.Getenv("REQ5821_TEST_DSN")
	if dsn == "" {
		t.Skip("REQ5821_TEST_DSN not configured")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	rowType := reflect.TypeOf(Requirements{})
	columns := []string{}
	for i := 0; i < rowType.NumField(); i++ {
		field := rowType.Field(i)
		name := field.Tag.Get("db")
		if name == "info_review_sites" {
			continue
		}
		typ := "text"
		switch field.Type.String() {
		case "time.Time", "sql.NullTime":
			typ = "timestamptz"
		case "bool":
			typ = "boolean"
		case "sql.NullInt64":
			typ = "bigint"
		case "pq.StringArray":
			typ = "text[]"
		}
		if name == "created_at" || name == "updated_at" {
			typ += " DEFAULT now()"
		}
		columns = append(columns, fmt.Sprintf("%s %s", name, typ))
	}
	schema := fmt.Sprintf("req5821_migration_%d", time.Now().UnixNano())
	if _, err := tx.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	table := fmt.Sprintf(`"%s"."requirements"`, schema)
	if _, err := tx.Exec("CREATE TABLE " + table + " (" + strings.Join(columns, ",") + ")"); err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../sql/migrations/20261013_requirement_info_review_sites.sql")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := tx.Exec(strings.ReplaceAll(string(migration), "public.requirements", table)); err != nil {
			t.Fatal(err)
		}
	}
	m := NewRequirementsModel(sqlx.NewSqlConnFromSession(sqlx.NewSessionFromTx(tx))).(*customRequirementsModel)
	m.table = table
	ctx := context.Background()
	row := &Requirements{Id: "req-5821", RequirementNo: "REQ-5821", Title: "Sites", Status: "ACTIVE", Extra: "{}", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if _, err := m.Insert(ctx, row); err != nil {
		t.Fatal(err)
	}
	old, err := m.FindOne(ctx, row.Id)
	if err != nil {
		t.Fatal(err)
	}
	if old.InfoReviewSites != nil {
		t.Fatalf("historical site must remain NULL: %#v", old.InfoReviewSites)
	}
	row.InfoReviewSites = pq.StringArray{"MAIN", "AU"}
	row.InfoReviewClientTypes = pq.StringArray{"web", "BE"}
	row.InfoReviewComplexity = sql.NullString{String: "L3", Valid: true}
	row.InfoReviewRequirementType = sql.NullString{String: "其它", Valid: true}
	sites := []string(row.InfoReviewSites)
	if err := m.Update(ctx, row); err != nil {
		t.Fatal(err)
	}
	clients := []string(row.InfoReviewClientTypes)
	if err := m.UpdateInfoReviewFields(ctx, row.Id, &row.InfoReviewRequirementType.String, &row.InfoReviewComplexity.String, &clients); err != nil {
		t.Fatal(err)
	}
	if err := m.UpdateInfoReviewSites(ctx, row.Id, sites); err != nil {
		t.Fatal(err)
	}
	updated, err := m.FindOneForUpdate(ctx, row.Id)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(updated.InfoReviewSites, row.InfoReviewSites) || !reflect.DeepEqual(updated.InfoReviewClientTypes, row.InfoReviewClientTypes) || updated.InfoReviewComplexity.String != "L3" {
		t.Fatalf("roundtrip=%+v", updated)
	}
	// A late generic save must preserve all independently edited review fields.
	old.InfoReviewComplexity = sql.NullString{String: "L2", Valid: true}
	if err := m.Update(ctx, old); err != nil {
		t.Fatal(err)
	}
	staleSaved, err := m.FindOne(ctx, row.Id)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(staleSaved.InfoReviewSites, pq.StringArray{"MAIN", "AU"}) || staleSaved.InfoReviewComplexity.String != "L3" || !reflect.DeepEqual(staleSaved.InfoReviewClientTypes, row.InfoReviewClientTypes) || staleSaved.InfoReviewRequirementType.String != "其它" {
		t.Fatalf("stale update changed independent fields: %+v", staleSaved)
	}
	empty := ""
	emptyClients := []string{}
	if err := m.UpdateInfoReviewFields(ctx, row.Id, &empty, &empty, &emptyClients); err != nil {
		t.Fatal(err)
	}
	cleared, err := m.FindOne(ctx, row.Id)
	if err != nil {
		t.Fatal(err)
	}
	if !cleared.InfoReviewRequirementType.Valid || cleared.InfoReviewRequirementType.String != "" || !cleared.InfoReviewComplexity.Valid || cleared.InfoReviewComplexity.String != "" || cleared.InfoReviewClientTypes == nil || len(cleared.InfoReviewClientTypes) != 0 || cleared.Title != "Sites" || !reflect.DeepEqual(cleared.InfoReviewSites, pq.StringArray{"MAIN", "AU"}) {
		t.Fatalf("explicit empty/other fields corrupted: %+v", cleared)
	}
	row.InfoReviewSites = pq.StringArray{}
	sites = []string{}
	if err := m.UpdateInfoReviewSites(ctx, row.Id, sites); err != nil {
		t.Fatal(err)
	}
	var siteCount int
	if err := tx.QueryRow("SELECT cardinality(info_review_sites) FROM "+table+" WHERE id=$1", row.Id).Scan(&siteCount); err != nil {
		t.Fatal(err)
	}
	if siteCount != 0 {
		t.Fatal("explicit empty sites must persist as an empty array")
	}
}
