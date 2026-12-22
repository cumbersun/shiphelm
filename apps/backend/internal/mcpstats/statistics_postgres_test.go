package mcpstats

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestEffectiveChanges(t *testing.T) {
	r := types.AgentActionResponse{Result: map[string]any{"title": "changed", "bug_no": "BUG-1"}, ChangeRecords: []types.AgentChangeRecord{
		{Field: "bug.status", Before: "new", After: "done"}, {Field: "bug.description", Before: "old body", After: "new body"}, {Field: "bug.title", Before: "same", After: "same"}}}
	e, known := Effects("BUG", "a", "bug.update", "AGENT_BUG_UPDATE", &r)
	if !known || len(e) != 1 || len(e[0].Fields) != 2 || e[0].Fields[0].Before != "new" || e[0].Fields[1].Before != nil {
		t.Fatal(e)
	}
	r.ChangeRecords = r.ChangeRecords[2:]
	if e, known = Effects("BUG", "a", "bug.update", "AGENT_BUG_UPDATE", &r); !known || len(e) != 0 {
		t.Fatal(e)
	}
}
func TestReportAndProjection(t *testing.T) {
	dsn := os.Getenv("MCP_STATS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL with the platform schema and MCP statistics migration")
	}
	db, err := gorm.Open(postgres.Open(dsn))
	if err != nil {
		t.Fatal(err)
	}
	rollback := errors.New("test rollback")
	err = db.Transaction(func(tx *gorm.DB) error {
		ctx := context.Background()
		start := time.Date(2025, 2, 2, 5, 0, 0, 0, time.UTC)
		c := Call{CallID: uuid.NewString(), Instance: uuid.NewString(), Started: start, Client: "codex", Tool: "codrive.bug.save", Outcome: "success", User: uuid.NewString()}
		d := int64(200)
		c.Duration = &d
		if e := Save(ctx, tx, Batch{Calls: []Call{c}}); e != nil {
			return e
		}
		actor := c.User
		const avatar = "/avatars/stats-test.png"
		if err := tx.Exec("INSERT INTO users(id,user_key,username,status,avatar_url) VALUES (?,?,?,'ACTIVE',?)", actor, actor, "统计用户", avatar).Error; err != nil {
			return err
		}
		action := uuid.NewString()
		id := uuid.NewString()
		audit := uuid.NewString()
		evidence := map[string]any{"mcpOrigin": "external", "mcpCallId": c.CallID, "actionId": action, "objectEffects": []Effect{{Scope: "platform", Type: "BUG", ID: id, Operation: "edit", Fields: []types.AgentChangeRecord{}}}}
		payload, _ := json.Marshal(evidence)
		if e := tx.Exec("INSERT INTO audit_logs(id,resource_type,resource_id,action_type,actor_id,context,created_at) VALUES (?,'BUG',?,'AGENT_BUG_UPDATE',?,?::jsonb,?)", audit, id, actor, string(payload), start).Error; e != nil {
			return e
		}
		if e := Process(ctx, tx); e != nil {
			return e
		}
		if e := tx.Exec("UPDATE audit_logs SET mcp_stats_state='pending' WHERE id=?", audit).Error; e != nil {
			return e
		}
		if e := Process(ctx, tx); e != nil {
			return e
		}
		var count int64
		tx.Table("mcp_stat_object_changes").Where("audit_id=?", audit).Count(&count)
		if count != 1 {
			t.Fatalf("duplicate projection: %d", count)
		}
		for view := range views {
			req := httptest.NewRequest("GET", "/?from=2025-02-02&to=2025-02-02&view="+view+"&primary=codex&user="+actor, nil)
			rec := httptest.NewRecorder()
			Query(tx)(rec, req)
			if rec.Code != 200 {
				t.Errorf("%s: %d %s", view, rec.Code, rec.Body.String())
				break
			}
			switch view {
			case "users", "active", "primary-users", "actors", "changes", "calls", "slow":
				var result struct {
					Data struct {
						Items []struct {
							AvatarURL string `json:"avatar_url"`
						}
					}
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || len(result.Data.Items) != 1 || result.Data.Items[0].AvatarURL != avatar {
					t.Errorf("%s: expected the user avatar", view)
				}
			}
			if view == "summary" {
				var v struct {
					Data struct {
						Items []struct{ Calls, Users, Failures, P95 int }
					}
				}
				json.Unmarshal(rec.Body.Bytes(), &v)
				if len(v.Data.Items) != 1 || v.Data.Items[0].Calls != 1 || v.Data.Items[0].Users != 1 || v.Data.Items[0].P95 != 200 {
					t.Fatal(v)
				}
			}
		}
		if e := reconcile(ctx, tx); e != nil {
			return e
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}

func TestReportRejectsMalformedUserFilter(t *testing.T) {
	rec := httptest.NewRecorder()
	Query(&gorm.DB{})(rec, httptest.NewRequest("GET", "/?from=2026-12-03&to=2026-12-03&view=users&user=invalid", nil))
	if rec.Code != 400 {
		t.Fatal(rec.Code)
	}
}

func TestCoverageRequiresEveryProducer(t *testing.T) {
	dsn := os.Getenv("MCP_STATS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MCP_STATS_EXPECTED_PRODUCERS", "2")
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	hour := time.Now().UTC().Truncate(time.Hour).Add(-36 * time.Hour)
	first := Heartbeat{Instance: uuid.NewString(), Hour: hour, Expected: 0, Final: true}
	second := first
	second.Instance = uuid.NewString()
	check := func(h Heartbeat, want string) {
		t.Helper()
		if err := Save(context.Background(), tx, Batch{Coverage: []Heartbeat{h}}); err != nil {
			t.Fatal(err)
		}
		if err := reconcile(context.Background(), tx); err != nil {
			t.Fatal(err)
		}
		var status string
		if err := tx.Raw("SELECT status FROM mcp_stat_coverage WHERE scope='all' AND stream='calls' AND hour_start=?", hour).Scan(&status).Error; err != nil || status != want {
			t.Fatalf("coverage %s, want %s (%v)", status, want, err)
		}
	}
	check(first, "unknown")
	check(second, "complete")
	second.Expected = 1
	second.Dropped = 1
	check(second, "gap")
}

// Old producers omit titles. Their retries must not erase the latest human-readable name.
func TestCatalogTitleInReports(t *testing.T) {
	dsn := os.Getenv("MCP_STATS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn))
	if err != nil {
		t.Fatal(err)
	}
	tx := db.Begin()
	defer tx.Rollback()
	key := "codrive.test." + uuid.NewString()
	now := time.Now()
	ms := int64(10)
	c := Call{Duration: &ms, CallID: uuid.NewString(), Instance: uuid.NewString(), Started: now, Tool: key, Client: "codex", Outcome: "failed", Error: "TEST", User: uuid.NewString()}
	for _, title := range []string{"旧名称", "查询测试工具", ""} {
		b := Batch{Calls: []Call{c}, Version: "test", Catalog: []Tool{{Key: key, Domain: "test", Kind: "read", Title: title}}}
		if err := Save(context.Background(), tx, b); err != nil {
			t.Fatal(err)
		}
	}
	day := now.In(time.FixedZone("UTC+8", 8*3600)).Format("2006-01-02")
	for _, view := range []string{"tools", "errors", "performance", "calls", "slow"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/?from="+day+"&to="+day+"&tool="+key+"&q=查询测试工具&view="+view, nil)
		Query(tx)(rec, req)
		var out struct {
			Data struct{ Items []map[string]any }
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Data.Items) != 1 || out.Data.Items[0]["tool_title"] != "查询测试工具" {
			t.Fatalf("%s: %s", view, rec.Body.String())
		}
	}
}

func TestUserDurationReports(t *testing.T) {
	dsn := os.Getenv("MCP_STATS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn))
	if err != nil {
		t.Fatal(err)
	}
	tx := db.Begin()
	defer tx.Rollback()
	user := uuid.NewString()
	start := time.Date(2025, 2, 2, 15, 59, 59, 0, time.UTC)
	first, second := int64(2300), int64(700)
	var calls []Call
	for i, duration := range []*int64{&first, &second, nil, nil, &first} {
		c := Call{CallID: uuid.NewString(), Instance: uuid.NewString(), Started: start, User: user, Tool: "codrive.bug.get", Client: "codex", Outcome: "success", Duration: duration}
		switch i {
		case 1:
			c.Outcome = "failed"
		case 2:
			c.Outcome = "unknown"
		case 3:
			c.Started = start.Add(time.Minute)
			c.Outcome = "unknown"
		case 4:
			c.User = uuid.NewString()
		}
		calls = append(calls, c)
	}
	if err := Save(context.Background(), tx, Batch{Calls: calls}); err != nil {
		t.Fatal(err)
	}
	for _, view := range []string{"summary", "users", "daily", "tools"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/?from=2025-02-02&to=2025-02-04&view="+view+"&user="+user, nil)
		Query(tx)(rec, req)
		var out struct {
			Data struct {
				Items []struct {
					Day   string
					Total *int64 `json:"total_duration_ms"`
					Timed int
					Calls int
				}
			}
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Data.Items) == 0 {
			t.Fatalf("%s: %s", view, rec.Body)
		}
		rows := out.Data.Items
		if rows[0].Total == nil || *rows[0].Total != 3000 || rows[0].Timed != 2 {
			t.Errorf("%s: want 3000 ms from 2 timed calls, got %+v", view, rows[0])
		}
		if view == "daily" && (len(rows) != 3 || rows[0].Day != "2025-02-02" || rows[0].Calls != 3 || rows[1].Calls != 1 || rows[1].Total != nil || rows[2].Calls != 0) {
			t.Errorf("daily buckets or missing samples: %+v", rows)
		}
	}
}

// Operations belong to the audited object. Writing a comment or an artifact edits its owner.
func TestEffectOperationBelongsToTheAuditedObject(t *testing.T) {
	for _, c := range []struct{ kind, intent, action, want, title string }{
		{"MISSION", "mission.create", "AGENT_MISSION_CREATE", "create", "名称"},
		{"WORK_ITEM", "work_item.delete", "AGENT_WORK_ITEM_DELETE", "delete", "名称"},
		{"MISSION", "activity.create", "AGENT_ACTIVITY_CREATE", "edit", ""},
		{"REQUIREMENT", "artifact.delete", "AGENT_REQUIREMENT_ARTIFACT_DELETE", "edit", ""},
		{"TOPIC", "topic.save", "AGENT_TOPIC_CREATE", "create", "名称"},
		{"TOPIC", "document.save", "AGENT_TOPIC_DOCUMENT_CREATE", "edit", ""},
	} {
		r := types.AgentActionResponse{Result: map[string]any{"title": "名称"}, ChangeRecords: []types.AgentChangeRecord{}}
		if c.intent == "document.save" {
			r.ChangeRecords = []types.AgentChangeRecord{{Field: "content", After: "x"}}
		}
		e, known := Effects(c.kind, "id", c.intent, c.action, &r)
		if !known || len(e) != 1 || e[0].Operation != c.want || e[0].Title != c.title {
			t.Errorf("%s on %s: got %+v (known=%v), want %s", c.intent, c.kind, e, known, c.want)
		}
	}
}

func TestEffectNumberMatchesTheObjectType(t *testing.T) {
	r := types.AgentActionResponse{Result: map[string]any{"title": "x", "requirement_no": "REQ-1", "bug_no": "BUG-2"}}
	for kind, want := range map[string]string{"BUG": "BUG-2", "REQUIREMENT": "REQ-1", "WORK_ITEM": ""} {
		e, _ := Effects(kind, "id", strings.ToLower(kind)+".create", "", &r)
		if len(e) != 1 || e[0].Number != want {
			t.Errorf("%s: %+v", kind, e)
		}
	}
}

func TestReportRejectsUnusableText(t *testing.T) {
	for _, q := range []string{"q=%00", "tool=%ff", "user=urn:uuid:32d1f423-f48c-4a03-a0f9-a803ab33019f", "page=abc", "size=-1"} {
		rec := httptest.NewRecorder()
		Query(&gorm.DB{})(rec, httptest.NewRequest("GET", "/?from=2026-12-03&to=2026-12-03&view=users&"+q, nil))
		if rec.Code != 400 {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}
}

func TestReportSearchErrorsAndObjectNames(t *testing.T) {
	dsn := os.Getenv("MCP_STATS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn))
	if err != nil {
		t.Fatal(err)
	}
	tx := db.Begin()
	defer tx.Rollback()
	start := time.Date(2025, 3, 3, 4, 0, 0, 0, time.UTC)
	user := uuid.NewString()
	var calls []Call
	for i, code := range []string{"A", "A", "B", ""} {
		c := Call{CallID: uuid.NewString(), Instance: uuid.NewString(), Started: start.Add(time.Duration(i) * time.Minute), User: user, Tool: "codrive.bug.get", Client: "codex", Outcome: "failed", Error: code}
		if code == "" {
			c.Outcome = "success"
		}
		calls = append(calls, c)
	}
	if err := Save(context.Background(), tx, Batch{Calls: calls}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec("INSERT INTO users(id,user_key,username,status) VALUES (?,?,'百分比100%用户','ACTIVE')", user, user).Error; err != nil {
		t.Fatal(err)
	}
	for i, title := range []string{"真实名称", ""} {
		if err := tx.Exec("INSERT INTO mcp_stat_object_changes(action_id,scope_key,object_type,object_id,call_id,audit_id,actor_id,changed_at,operation,object_number,title_at_change) VALUES (?,'platform','MISSION','m',?,?,?,?,'edit','',?)", uuid.NewString(), uuid.NewString(), uuid.NewString(), user, start.Add(time.Duration(i)*time.Minute), title).Error; err != nil {
			t.Fatal(err)
		}
	}
	get := func(params string) []map[string]any {
		t.Helper()
		rec := httptest.NewRecorder()
		Query(tx)(rec, httptest.NewRequest("GET", "/?from=2025-03-03&to=2025-03-03&"+params, nil))
		var out struct {
			Data struct{ Items []map[string]any }
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: %s", params, rec.Body)
		}
		return out.Data.Items
	}
	for q, want := range map[string]int{"%25": 1, "100%25": 1, "_": 0} {
		if rows := get("view=users&q=" + q); len(rows) != want {
			t.Errorf("search %s matched %d users, want %d", q, len(rows), want)
		}
	}
	if err := tx.Exec("INSERT INTO business(id,name,status) VALUES (?,'增长%线','ACTIVE'),(?,'交易线','ACTIVE')", uuid.NewString(), uuid.NewString()).Error; err != nil {
		t.Fatal(err)
	}
	if rows := get("view=business&q=%25"); len(rows) != 1 || rows[0]["name"] != "增长%线" {
		t.Errorf("business search: %v", rows)
	}
	rows := get("view=errors")
	if len(rows) != 2 || rows[0]["error_code"] != "A" || rows[0]["failures"] != 2.0 || rows[0]["calls"] != 4.0 {
		t.Errorf("errors: %v", rows)
	}
	// Narrowing to one error group keeps its own counts.
	if rows = get("view=errors&error=B"); len(rows) != 1 || rows[0]["failures"] != 1.0 {
		t.Errorf("filtered errors: %v", rows)
	}
	if rows = get("view=objects"); len(rows) != 1 || rows[0]["name"] != "真实名称" {
		t.Errorf("objects: %v", rows)
	}
}

// The migration carries no trigger, so Process itself must pick up freshly written audits.
func TestProcessClaimsNewAudits(t *testing.T) {
	dsn := os.Getenv("MCP_STATS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL with the platform schema and MCP statistics migration")
	}
	db, err := gorm.Open(postgres.Open(dsn))
	if err != nil {
		t.Fatal(err)
	}
	rollback := errors.New("test rollback")
	err = db.Transaction(func(tx *gorm.DB) error {
		insert := func(resource, evidence string) string {
			id := uuid.NewString()
			if e := tx.Exec("INSERT INTO audit_logs(id,resource_type,resource_id,action_type,actor_id,context,created_at) VALUES (?,?,?,'AGENT_BUG_UPDATE',?,?::jsonb,now())", id, resource, uuid.NewString(), uuid.NewString(), evidence).Error; e != nil {
				t.Fatal(e)
			}
			return id
		}
		effect := `[{"scope_key":"platform","object_type":"BUG","object_id":"` + uuid.NewString() + `","operation":"edit","field_changes":[]}]`
		evidence := func(effects string) string {
			return `{"mcpOrigin":"external","mcpCallId":"` + uuid.NewString() + `","actionId":"` + uuid.NewString() + `"` + effects + `}`
		}
		good := insert("BUG", evidence(`,"objectEffects":`+effect))
		unknown := insert("BUG", evidence(""))
		internal := insert("BUG", `{"actionId":"x"}`)
		receipt := insert("FEEDBACK", `{"mcpOrigin":"external","mcpCallId":"`+uuid.NewString()+`","recordKind":"feedback_mutation","idempotencyKey":"`+uuid.NewString()+`"}`)
		for range 2 {
			if e := Process(context.Background(), tx); e != nil {
				t.Fatal(e)
			}
		}
		for id, want := range map[string]string{good: "complete", unknown: "repair", internal: "", receipt: ""} {
			var got string
			tx.Raw("SELECT coalesce(mcp_stats_state,'') FROM audit_logs WHERE id=?", id).Scan(&got)
			if got != want {
				t.Errorf("state=%q want %q", got, want)
			}
		}
		var n int64
		tx.Table("mcp_stat_object_changes").Where("audit_id=?", good).Count(&n)
		if n != 1 {
			t.Errorf("projected %d changes", n)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
