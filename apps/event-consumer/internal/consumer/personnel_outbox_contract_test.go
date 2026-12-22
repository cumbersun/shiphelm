package consumer

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	_ "gateai_aicp/apps/event-consumer/internal/builder/auto"
	"gateai_aicp/apps/event-consumer/internal/config"
	"gateai_aicp/apps/event-consumer/internal/model"
	"gateai_aicp/apps/event-consumer/internal/topology"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestPersonnelMutationsProduceCompleteOrderedOutboxFacts(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "personnel.sqlite")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.NexusOutbox{}); err != nil {
		t.Fatal(err)
	}
	exec := func(query string) {
		t.Helper()
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`
CREATE TABLE users (id TEXT, user_key TEXT, username TEXT, avatar_url TEXT, department TEXT, deleted_at DATETIME);
CREATE TABLE roles (id TEXT, role_key TEXT, name TEXT, deleted_at DATETIME);
CREATE TABLE requirements (id TEXT, title TEXT, extra TEXT, updated_at DATETIME);
CREATE TABLE requirement_business (requirement_id TEXT, business_id TEXT);
CREATE TABLE requirement_participants (requirement_id TEXT, user_id TEXT, role_id TEXT, is_primary BOOL, sort_order INTEGER, created_at DATETIME, deleted_at DATETIME);
CREATE TABLE requirement_nodes (id TEXT, requirement_id TEXT, node_code TEXT, title TEXT, status TEXT, node_type TEXT, sort_order INTEGER, can_skip BOOL, estimate_days TEXT, assignee_user_id TEXT, requirement_phase_id TEXT, role_id TEXT, extra TEXT, deleted_at DATETIME);
CREATE TABLE requirement_phases (id TEXT, requirement_id TEXT, phase_code TEXT, phase_name TEXT, phase_order INTEGER, status TEXT, progress_percent REAL, owner_role_id TEXT, deleted_at DATETIME);
CREATE TABLE requirement_tags (requirement_id TEXT, tag_id TEXT, deleted_at DATETIME);
CREATE TABLE tags (id TEXT, name TEXT, code TEXT, kind TEXT, deleted_at DATETIME);
CREATE TABLE missions (id TEXT, title TEXT, created_by TEXT, updated_at DATETIME);
CREATE TABLE mission_business (mission_id TEXT, business_id TEXT, business_type TEXT, deleted_at DATETIME);
CREATE TABLE mission_members (mission_id TEXT, user_id TEXT, member_type TEXT, deleted_at DATETIME);
CREATE TABLE projects (id TEXT, name TEXT, extra TEXT, updated_at DATETIME);
CREATE TABLE project_members (id TEXT, project_id TEXT, user_id TEXT, role_id TEXT, member_type TEXT, is_primary BOOL, joined_at DATETIME, created_at DATETIME, deleted_at DATETIME);
CREATE TABLE project_business (project_id TEXT, business_id TEXT, created_at DATETIME);
CREATE TABLE knowledge_source_mappings (project_id TEXT, skill_id TEXT, wiki_id TEXT, enabled BOOL, updated_at DATETIME);
INSERT INTO users (id,user_key,username) VALUES ('developer','developer','Developer'),('watcher','watcher','Watcher'),('creator','creator','Creator');
INSERT INTO roles VALUES ('role-1','FE','Frontend',NULL);
INSERT INTO requirements VALUES ('req-1','Requirement','{}','2026-11-19T02:00:00.100Z');
INSERT INTO requirement_participants VALUES ('req-1','developer','role-1',false,1,'2026-11-19',NULL),('req-1',NULL,'role-1',false,2,'2026-11-19',NULL);
INSERT INTO tags VALUES ('tag-1','Regression','regression','CUSTOM',NULL);
INSERT INTO requirement_tags VALUES ('req-1','tag-1',NULL);
INSERT INTO missions VALUES ('mission-1','Mission','creator','2026-11-19T02:00:00.100Z');
INSERT INTO mission_members VALUES ('mission-1','developer','OWNER',NULL),('mission-1','watcher','WATCHER',NULL),('mission-1','creator','PARTICIPANT','2026-11-19');
INSERT INTO projects VALUES ('project-1','Project','{}','2026-11-19T02:00:00.100Z');
INSERT INTO project_members VALUES ('member-1','project-1','developer','role-1','PARTICIPANT',false,'2026-11-19','2026-11-19',NULL);
`)
	loaded, err := topology.LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatal(err)
	}
	consumer := New(db, loaded, config.Config{})
	type Member struct {
		RoleKey string   `json:"roleKey"`
		UserID  string   `json:"userId"`
		Users   []Member `json:"users"`
	}
	type Payload struct {
		Members   []Member          `json:"members"`
		Tags      []json.RawMessage `json:"tags"`
		UpdatedAt int64             `json:"updatedAt"`
		OwnerID   string            `json:"ownerUserId"`
	}
	var counter int
	emit := func(method, path, id, event string) (Payload, int64) {
		t.Helper()
		counter++
		match := loaded.MatchRoute(method, path)
		if match == nil {
			t.Fatalf("missing route %s %s", method, path)
		}
		occurred := time.Date(2026, time.November, 19, 2, 0, 1, counter*100_000_000, time.UTC)
		request := model.RequestEvent{Method: method, Path: path, CompletedAt: occurred}
		if err := consumer.processResourceInLane(context.Background(), request, match, "default", false, id); err != nil {
			t.Fatal(err)
		}
		var outbox model.NexusOutbox
		if err := db.Last(&outbox).Error; err != nil {
			t.Fatal(err)
		}
		if outbox.EventType != event || outbox.ObjectID != id {
			t.Fatalf("got (%s, %s), want (%s, %s)", outbox.EventType, outbox.ObjectID, event, id)
		}
		var envelope struct {
			Payload Payload `json:"payload"`
			Object  struct {
				Version int64 `json:"version"`
			} `json:"object"`
		}
		if err := json.Unmarshal([]byte(outbox.Payload), &envelope); err != nil {
			t.Fatal(err)
		}
		if envelope.Object.Version != outbox.AggregateVersion {
			t.Fatalf("wire version %d differs from stored version %d", envelope.Object.Version, outbox.AggregateVersion)
		}
		return envelope.Payload, outbox.AggregateVersion
	}

	req, added := emit("POST", "/api/requirements/req-1/members", "req-1", "requirement.updated")
	if len(req.Members) != 1 || len(req.Members[0].Users) != 1 || req.Members[0].Users[0].UserID != "developer" || len(req.Tags) != 1 {
		t.Fatalf("requirement payload = %#v", req)
	}
	exec("UPDATE requirement_participants SET user_id = 'watcher' WHERE user_id = 'developer'")
	exec("UPDATE requirements SET updated_at = '2026-11-19T02:00:00.150Z'")
	req, patched := emit("PATCH", "/api/requirements/req-1/members", "req-1", "requirement.updated")
	if len(req.Members) != 1 || len(req.Members[0].Users) != 1 || req.Members[0].Users[0].UserID != "watcher" || patched <= added {
		t.Fatalf("requirement patch payload = %#v, version = %d", req, patched)
	}
	exec("UPDATE requirement_participants SET deleted_at = '2026-11-19' WHERE user_id = 'watcher'")
	exec("UPDATE requirements SET updated_at = '2026-11-19T02:00:00.200Z'")
	req, removed := emit("DELETE", "/api/requirements/req-1/members/watcher", "req-1", "requirement.updated")
	if req.Members == nil || len(req.Members) != 0 || removed-added != int64(100*time.Millisecond) {
		t.Fatalf("requirement removal payload = %#v, versions = %d/%d", req, added, removed)
	}
	exec("UPDATE requirement_tags SET deleted_at = '2026-11-19'")
	req, tagsVersion := emit("PUT", "/api/requirements/req-1/tags", "req-1", "requirement.updated")
	if req.Tags == nil || len(req.Tags) != 0 || tagsVersion <= removed {
		t.Fatalf("tag removal payload = %#v, version = %d", req, tagsVersion)
	}

	mission, _ := emit("PATCH", "/api/missions/mission-1", "mission-1", "mission.updated")
	wantMembers := []Member{{RoleKey: "owner", UserID: "developer"}, {RoleKey: "watcher", UserID: "watcher"}, {RoleKey: "creator", UserID: "creator"}}
	if mission.OwnerID != "developer" || !reflect.DeepEqual(mission.Members, wantMembers) {
		t.Fatalf("mission payload = %#v", mission)
	}
	exec("UPDATE mission_members SET deleted_at = '2026-11-19' WHERE user_id = 'watcher'")
	mission, _ = emit("PATCH", "/api/missions/mission-1", "mission-1", "mission.updated")
	if !reflect.DeepEqual(mission.Members, []Member{wantMembers[0], wantMembers[2]}) {
		t.Fatalf("removed Mission member still present: %#v", mission)
	}

	project, joined := emit("POST", "/api/projects/project-1/members", "project-1", "project.members_changed")
	if len(project.Members) != 1 || len(project.Members[0].Users) != 1 || project.Members[0].Users[0].UserID != "developer" {
		t.Fatalf("project membership payload = %#v", project)
	}
	exec("UPDATE project_members SET user_id = 'watcher'")
	exec("UPDATE projects SET updated_at = '2026-11-19T02:00:00.150Z'")
	project, edited := emit("PATCH", "/api/projects/project-1/members", "project-1", "project.members_changed")
	if len(project.Members) != 1 || len(project.Members[0].Users) != 1 || project.Members[0].Users[0].UserID != "watcher" || edited <= joined {
		t.Fatalf("project membership edit payload = %#v, version = %d", project, edited)
	}
	exec("UPDATE project_members SET deleted_at = '2026-11-19'")
	exec("UPDATE projects SET updated_at = '2026-11-19T02:00:00.200Z'")
	project, left := emit("DELETE", "/api/projects/project-1/members/watcher", "project-1", "project.members_changed")
	if project.Members == nil || len(project.Members) != 0 || left-joined != int64(100*time.Millisecond) ||
		project.UpdatedAt != time.Unix(0, left).Unix() {
		t.Fatalf("project removal payload = %#v, versions = %d/%d", project, joined, left)
	}
}
