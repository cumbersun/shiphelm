package logic

import (
	"context"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAgentReleaseNonemptyPostgresReconciliation(t *testing.T) {
	dsn := os.Getenv("AGENT_RELEASE_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated req6943_release_test")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	defer raw.Close()
	var name string
	if err := db.Raw("SELECT current_database()").Scan(&name).Error; err != nil || name != "req6943_release_test" {
		t.Fatal("isolated release DB required", err)
	}
	tx := db.Begin()
	defer tx.Rollback()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(tx.Exec(`CREATE TABLE public.spaces(id uuid,name text,deleted_at timestamptz);
 CREATE TABLE public.projects(id uuid,space_id uuid,deleted_at timestamptz);
 CREATE TABLE public.business(id uuid,name text,parent_id uuid,deleted_at timestamptz);
 CREATE TABLE public.space_business(space_id uuid,business_id uuid,deleted_at timestamptz);
 CREATE TABLE public.requirement_templates(id uuid,name text,version integer,deleted_at timestamptz);
 CREATE TABLE public.users(id uuid,username text,avatar_url text,deleted_at timestamptz);
 CREATE TABLE public.roles(id uuid,role_key text,deleted_at timestamptz);
 CREATE TABLE public.requirement_participants(requirement_id uuid,role_id uuid,user_id uuid,sort_order integer,deleted_at timestamptz);
 CREATE TABLE public.requirements(id uuid,requirement_no text,title text,priority text,status text,released_date date,released_at timestamptz,lead_business_id uuid,project_id uuid,template_id uuid,template_name_snapshot text,template_version_snapshot integer,info_review_client_types text[],pm_user_id uuid,deleted_at timestamptz);`).Error)
	space, foreign, project, foreignProject, business := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(tx.Exec("INSERT INTO spaces(id,name) VALUES(?,'REQ6943 own'),(?,'REQ6943 foreign')", space, foreign).Error)
	must(tx.Exec("INSERT INTO projects(id,space_id) VALUES(?,?),(?,?)", project, space, foreignProject, foreign).Error)
	must(tx.Exec("INSERT INTO business(id,name) VALUES(?,'REQ6943 line')", business).Error)
	must(tx.Exec("INSERT INTO space_business(space_id,business_id) VALUES(?,?)", space, business).Error)
	today := "2026-11-10"
	expectedIDs := map[string]bool{}
	insert := func(index int, status string, date any, p string) string {
		t.Helper()
		id := uuid.NewString()
		must(tx.Exec("INSERT INTO requirements(id,requirement_no,title,priority,status,released_date,released_at,lead_business_id,project_id,info_review_client_types) VALUES(?,?,?,'P1',?,?::date,'2000-01-01',?,?,ARRAY['APP','IOS','ANDROID','WEB'])", id, fmt.Sprint(index), "REQ6943 nonempty", status, date, business, p).Error)
		return id
	}
	for i := 0; i < 23; i++ {
		status := "ACTIVE"
		if i == 0 {
			status = "DONE"
		}
		expectedIDs[insert(i, status, today, project)] = true
	}
	insert(30, "ACTIVE", "2026-11-09", project)
	insert(31, "ACTIVE", nil, project)
	insert(32, "ACTIVE", "2026-12-01", project)
	insert(33, "TERMINATED", today, project)
	insert(34, "ACTIVE", today, foreignProject)
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, uuid.NewString())
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"managed_space_ids": []string{space}})
	l := NewAgentMCPLogic(ctx, &svc.ServiceContext{DefaultDB: tx})
	l.now = func() time.Time { return time.Date(2026, 11, 10, 12, 0, 0, 0, releaseDashboardLocation) }
	call := func(req AgentReleaseQueryRequest) map[string]any {
		t.Helper()
		r, e := l.QueryAgentReleases(&req)
		must(e)
		return r.(map[string]any)
	}
	overview := call(AgentReleaseQueryRequest{Mode: "overview", SpaceIDs: []string{space}, Keyword: "REQ6943 nonempty"})
	metrics := overview["metrics"].(map[string]any)
	explicitEmpty := call(AgentReleaseQueryRequest{Mode: "overview", SpaceIDs: []string{space}, BusinessIDs: []string{}, Keyword: "REQ6943 nonempty"})
	t.Logf("omitted business filter=%v; explicit empty=%v", metrics["todayPlannedCount"], explicitEmpty["metrics"].(map[string]any)["todayPlannedCount"])
	if metrics["todayPlannedCount"] != float64(23) || metrics["todayCompletedCount"] != float64(1) {
		t.Fatalf("wrong nonempty day metrics %+v", metrics)
	}
	platforms := metrics["todayPlatformCounts"].([]any)
	if len(platforms) != 2 {
		t.Fatalf("platform aliases were not normalized: %+v", platforms)
	}
	for _, v := range platforms {
		if v.(map[string]any)["count"] != float64(23) {
			t.Fatal("platform membership count drift", platforms)
		}
	}
	seen := map[string]bool{}
	for page := 1; page <= 2; page++ {
		day := call(AgentReleaseQueryRequest{Mode: "day", Date: today, SpaceIDs: []string{space}, Page: page, PageSize: 20})
		if day["pagination"].(map[string]any)["totalItems"] != float64(23) {
			t.Fatal("wrong day total", day)
		}
		for _, v := range day["list"].([]any) {
			id := v.(map[string]any)["id"].(string)
			if seen[id] || !expectedIDs[id] {
				t.Fatal("duplicate or foreign day row", id)
			}
			seen[id] = true
		}
	}
	if len(seen) != 23 {
		t.Fatal("incomplete day traversal", len(seen))
	}
	anomalies := call(AgentReleaseQueryRequest{Mode: "anomalies", SpaceIDs: []string{space}, PageSize: 20})
	if anomalies["pagination"].(map[string]any)["totalItems"] != float64(1) {
		t.Fatal("missing date anomaly", anomalies)
	}
	if !strings.Contains(overview["date_basis"].(string), "r.released_date") {
		t.Fatal("planned/actual date basis lost")
	}
	if _, err := l.QueryAgentReleases(&AgentReleaseQueryRequest{Mode: "overview", SpaceIDs: []string{foreign}}); !errors.Is(err, ErrReleaseDashboardForbidden) {
		t.Fatalf("foreign scope accepted: %v", err)
	}
}
