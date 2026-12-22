/**
 * @file apps/event-consumer/internal/topology/mission_routes_test.go
 * @module event-consumer/topology
 * @description 钉住临时任务 mission 的 request_events 路由与 payload 声明，避免误伤 topic missions 或嵌套 tasks。
 * @owner totoro-wbe
 */
package topology

import (
	"path/filepath"
	"testing"
)

func TestMissionResourceRoutesFeedNexusOutbox(t *testing.T) {
	loaded, err := LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatalf("LoadFromDir() error = %v", err)
	}

	mission := loaded.Resources["mission"]
	if mission == nil {
		t.Fatal("mission resource is missing")
	}
	if mission.Table != "missions" {
		t.Fatalf("table = %q, want missions", mission.Table)
	}
	if mission.EntityType != "mission" {
		t.Fatalf("entityType = %q, want mission", mission.EntityType)
	}

	wantEvents := map[string]string{
		"created":       "mission.created",
		"updated":       "mission.updated",
		"statusChanged": "mission.status_changed",
		"deleted":       "mission.deleted",
	}
	for alias, eventType := range wantEvents {
		if got := mission.Events[alias]; got != eventType {
			t.Fatalf("events[%s] = %q, want %q", alias, got, eventType)
		}
	}

	create := loaded.MatchRouteForResource("mission", "POST", "/api/missions")
	if create == nil {
		t.Fatal("POST /api/missions route is missing")
	}

	patch := loaded.MatchRouteForResource("mission", "PATCH", "/api/missions/285ae23c-dc96-4789-bd04-76f17311e78f")
	if patch == nil {
		t.Fatal("PATCH /api/missions/{id} route is missing")
	}
	if patch.RouteCfg.EventSelector == nil {
		t.Fatal("PATCH /api/missions/{id} is missing status eventSelector")
	}
	if patch.RouteCfg.EventSelector.Field != "status" || patch.RouteCfg.EventSelector.Source != "request" {
		t.Fatalf("eventSelector = %+v, want field=status source=request", patch.RouteCfg.EventSelector)
	}
	if patch.RouteCfg.EventSelector.WhenPresent != "statusChanged" || patch.RouteCfg.EventSelector.Default != "updated" {
		t.Fatalf("eventSelector fallback = %+v, want whenPresent=statusChanged default=updated", patch.RouteCfg.EventSelector)
	}

	del := loaded.MatchRouteForResource("mission", "DELETE", "/api/missions/285ae23c-dc96-4789-bd04-76f17311e78f")
	if del == nil {
		t.Fatal("DELETE /api/missions/{id} route is missing")
	}
	if del.RouteCfg.PayloadProfile != "deleted" {
		t.Fatalf("DELETE payloadProfile = %q, want deleted", del.RouteCfg.PayloadProfile)
	}
}

func TestMissionRoutesDoNotCaptureTopicOrNestedWrites(t *testing.T) {
	loaded, err := LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatalf("LoadFromDir() error = %v", err)
	}

	if match := loaded.MatchRouteForResource("mission", "POST", "/api/topic/missions"); match != nil {
		t.Fatal("POST /api/topic/missions must not match mission resource")
	}
	if match := loaded.MatchRouteForResource("mission", "POST", "/api/missions/285ae23c-dc96-4789-bd04-76f17311e78f/tasks"); match != nil {
		t.Fatal("POST /api/missions/{id}/tasks must not match mission resource")
	}
	if match := loaded.MatchRouteForResource("mission", "POST", "/api/missions/285ae23c-dc96-4789-bd04-76f17311e78f/artifacts"); match != nil {
		t.Fatal("POST /api/missions/{id}/artifacts must not match mission resource")
	}
}

func TestMissionPayloadLooksUpSpaceBusinessAndOwner(t *testing.T) {
	loaded, err := LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatalf("LoadFromDir() error = %v", err)
	}

	mission := loaded.Resources["mission"]
	if mission == nil {
		t.Fatal("mission resource is missing")
	}

	hasSpaceID := false
	for _, column := range mission.Payload.Columns {
		if column.Name == "spaceId" && column.From == "space_id" {
			hasSpaceID = true
			break
		}
	}
	if !hasSpaceID {
		t.Fatal("mission payload is missing spaceId from missions.space_id")
	}

	wantLookups := map[string]bool{
		"spaces":           false,
		"mission_business": false,
		"mission_members":  false,
	}
	for _, lookup := range mission.Payload.Lookups {
		if _, ok := wantLookups[lookup.Table]; ok {
			wantLookups[lookup.Table] = true
		}
	}
	for table, found := range wantLookups {
		if !found {
			t.Fatalf("mission payload is missing lookup on %s", table)
		}
	}
}
