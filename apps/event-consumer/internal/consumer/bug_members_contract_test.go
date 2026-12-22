package consumer

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"gateai_aicp/apps/event-consumer/internal/builder"
	_ "gateai_aicp/apps/event-consumer/internal/builder/auto"
	"gateai_aicp/apps/event-consumer/internal/model"
	"gateai_aicp/apps/event-consumer/internal/topology"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestBugPersonnelEventContract(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "bug.sqlite")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	exec := func(query string) {
		t.Helper()
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`
CREATE TABLE bugs (id TEXT PRIMARY KEY, space_id TEXT, project_id TEXT, created_by TEXT, assignee_user_id TEXT,
  watchers TEXT, iteration_id TEXT, resolution TEXT, retrospective TEXT, note TEXT, resolved_at TEXT, closed_at TEXT, updated_at DATETIME);
CREATE TABLE bug_business (bug_id TEXT, business_id TEXT, created_at TEXT);
CREATE TABLE bug_work_items (bug_id TEXT, work_item_id TEXT);
CREATE TABLE work_items (id TEXT, assignee_user_id TEXT, deleted_at TEXT);
CREATE TABLE users (id TEXT, username TEXT, deleted_at TEXT);
CREATE TABLE spaces (id TEXT, name TEXT);
CREATE TABLE bug_tags (bug_id TEXT, tag_id TEXT, deleted_at TEXT);
CREATE TABLE tags (id TEXT, name TEXT, code TEXT, kind TEXT, deleted_at TEXT);
INSERT INTO bugs VALUES ('bug-1', 'space-1', NULL, 'stella', 'tony', '["watcher"]', 'iteration-1',
  '{"reason":"fixed","fixerId":"tony"}', '{"improvement":"add coverage"}', 'root cause', '2026-11-19T01:00:00Z', NULL, '2026-11-19T02:00:00.100Z');
INSERT INTO users (id, username) VALUES ('stella','Stella'), ('tony','Tony'), ('ek','EK'), ('watcher','Watcher');
INSERT INTO work_items VALUES ('wi-tony','tony',NULL), ('wi-ek','ek',NULL), ('wi-ek-duplicate','ek',NULL);
INSERT INTO bug_work_items VALUES ('bug-1','wi-tony'), ('bug-1','wi-ek'), ('bug-1','wi-ek-duplicate');
INSERT INTO tags VALUES ('tag-1','Regression','regression','SYSTEM',NULL), ('tag-2','Removed',NULL,'CUSTOM','2026-11-19');
INSERT INTO bug_tags VALUES ('bug-1','tag-1',NULL), ('bug-1','tag-2',NULL);
`)
	loaded, err := topology.LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatal(err)
	}

	type eventPayload struct {
		AssigneeUserID  string   `json:"assigneeUserId"`
		AssigneeName    string   `json:"assigneeName"`
		AssigneeUserIDs []string `json:"assigneeUserIds"`
		IterationID     string   `json:"iterationId"`
		Note            string   `json:"note"`
		ResolvedAt      string   `json:"resolvedAt"`
		ClosedAt        *string  `json:"closedAt"`
		SourceTimeMs    int64    `json:"sourceTimeMs"`
		Tags            []struct {
			ID string `json:"id"`
		} `json:"tags"`
		Resolution struct {
			Reason string `json:"reason"`
		} `json:"resolution"`
		Retrospective struct {
			Improvement string `json:"improvement"`
		} `json:"retrospective"`
		Members []struct {
			RoleKey string `json:"roleKey"`
			Users   []struct {
				UserID   string `json:"userId"`
				Username string `json:"username"`
			} `json:"users"`
		} `json:"members"`
	}
	build := func(method, path, response string, wantAssignees, wantTags []string, wantSourceTime int64) {
		t.Helper()
		match := loaded.MatchRoute(method, path)
		if match == nil {
			t.Fatalf("missing route %s %s", method, path)
		}
		request := model.RequestEvent{ResponseBody: response}
		payload, err := BuildPayloadFromYAML(db, WriteParams{AggregateID: "bug-1", ResourceCfg: match.ResourceCfg, RouteCfg: match.RouteCfg, RequestEvent: request})
		if err != nil {
			t.Fatal(err)
		}
		eventType := DetermineEventType(method, match.RouteCfg, match.ResourceCfg)
		payload, err = builder.Build(context.Background(), builder.NewBuilderContext(db), match.ResourceCfg.Payload.Builder, "bug-1", eventType, payload)
		if err != nil {
			t.Fatal(err)
		}
		ApplyFinalPayloadConfig(payload, match.ResourceCfg, match.RouteCfg)
		normalizePayloadValues(payload)
		envelope := buildEnvelope("event-1", eventType, "bug", "bug-1", "bug", "bug-1", 1, time.Unix(1, 0), "test", payload, match.ResourceCfg, request)
		raw, err := json.Marshal(envelope.Payload)
		if err != nil {
			t.Fatal(err)
		}
		var got eventPayload
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		roles := make(map[string][]string)
		for _, group := range got.Members {
			for _, user := range group.Users {
				roles[group.RoleKey] = append(roles[group.RoleKey], user.UserID)
				if user.Username == "" {
					t.Errorf("%s missing username", user.UserID)
				}
			}
		}
		wantRoles := map[string][]string{"creator": {"stella"}, "watcher": {"watcher"}}
		if len(wantAssignees) > 0 {
			wantRoles["assignee"] = wantAssignees
		}
		if !reflect.DeepEqual(roles, wantRoles) || !reflect.DeepEqual(got.AssigneeUserIDs, wantAssignees) {
			t.Fatalf("personnel = %s, want roles %v", raw, wantRoles)
		}
		if got.AssigneeUserID != "tony" || got.AssigneeName != "Tony" {
			t.Fatalf("legacy assignee = %q/%q", got.AssigneeUserID, got.AssigneeName)
		}
		if got.IterationID != "iteration-1" || got.Note != "root cause" || got.Resolution.Reason != "fixed" ||
			got.Retrospective.Improvement != "add coverage" || got.ResolvedAt != "2026-11-19T01:00:00Z" || got.ClosedAt != nil {
			t.Fatalf("Bug detail fields missing: %s", raw)
		}
		gotTags := make([]string, 0, len(got.Tags))
		for _, tag := range got.Tags {
			gotTags = append(gotTags, tag.ID)
		}
		if got.Tags == nil || !reflect.DeepEqual(gotTags, wantTags) || got.SourceTimeMs != wantSourceTime {
			t.Fatalf("tags or version missing: %s, want tags %v and source time %d", raw, wantTags, wantSourceTime)
		}
	}

	version := time.Date(2026, time.November, 19, 2, 0, 0, 100_000_000, time.UTC).UnixMilli()
	build("PATCH", "/api/bugs/bug-1", `{"data":{"id":"bug-1","assigneeUserIds":["tony"],"watchers":[{"id":"stale"}]}}`, []string{"tony", "ek"}, []string{"tag-1"}, version)
	exec("UPDATE work_items SET deleted_at = '2026-11-19' WHERE assignee_user_id = 'ek'")
	exec("UPDATE bugs SET updated_at = '2026-11-19T02:00:00.200Z' WHERE id = 'bug-1'")
	build("PATCH", "/api/bugs/bug-1", `{"data":{"id":"bug-1","assigneeUserIds":["ek","tony"]}}`, []string{"tony"}, []string{"tag-1"}, version+100)
	build("PUT", "/api/bugs/bug-1/status", "", []string{"tony"}, []string{"tag-1"}, version+100)
	exec("UPDATE bug_tags SET deleted_at = '2026-11-19' WHERE tag_id = 'tag-1'")
	build("PUT", "/api/bugs/bug-1/tags", "", []string{"tony"}, []string{}, 0)
	exec("UPDATE work_items SET deleted_at = '2026-11-19' WHERE assignee_user_id = 'tony'")
	build("PATCH", "/api/bugs/bug-1", "", []string{}, []string{}, version+100)
	exec("DELETE FROM bug_work_items")
	build("PATCH", "/api/bugs/bug-1", "", []string{"tony"}, []string{}, version+100)
}
