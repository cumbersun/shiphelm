package logic

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"net/http"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
)

func TestMissionAgentErrorsAreActionable(t *testing.T) {
	for _, tc := range []struct {
		err    error
		code   string
		status int
	}{
		{ErrMissionPermissionDenied, "PERMISSION_DENIED", http.StatusForbidden},
		{ErrMissionInvalidInput, "VALIDATION_FAILED", http.StatusBadRequest},
		{model.ErrMissionNotFound, "OBJECT_NOT_FOUND", http.StatusNotFound},
	} {
		got := ClassifyAgentMCPError(tc.err)
		if got.Code != tc.code || got.Status != tc.status {
			t.Errorf("%v: got %+v", tc.err, got)
		}
	}
}

func TestMissionActivityTypeAccepted(t *testing.T) {
	if _, err := normalizeAgentActivityObjectType("mission"); err != nil {
		t.Fatal(err)
	}
}

func TestMissionPatchDefaultsAndPartialUpdates(t *testing.T) {
	actor := "11111111-1111-4111-8111-111111111111"
	biz := "22222222-2222-4222-8222-222222222222"
	other := "33333333-3333-4333-8333-333333333333"
	decode := func(raw string) agentMissionFields {
		var f agentMissionFields
		if err := json.Unmarshal([]byte(raw), &f); err != nil {
			t.Fatal(err)
		}
		return f
	}
	create, clear, err := prepareAgentMissionPatch(decode(`{"title":"验收","lead_business_id":"`+biz+`","planned_start_at":"2026-11-06","planned_end_at":"2026-11-08"}`), nil, actor)
	if err != nil || clear || create.EstimateDays == nil || *create.EstimateDays != 3 || (*create.Members)[0].UserID != actor {
		t.Fatalf("create defaults: %+v %v %v", create, clear, err)
	}
	current := &types.MissionData{Title: "原始", Status: "pending", IterationID: other, Members: []types.LifecycleProjectRoleUser{{UserID: actor, MemberType: "OWNER"}, {UserID: other, MemberType: "WATCHER"}}, Businesses: []types.MissionBusinessData{{BusinessID: biz, BusinessType: "LEAD"}}}
	patch, _, err := prepareAgentMissionPatch(decode(`{"priority":"P1"}`), current, actor)
	if err != nil || patch.Title != nil || patch.Members != nil || patch.Businesses != nil || patch.IterationID != nil {
		t.Fatalf("partial update overwrites untouched fields: %+v %v", patch, err)
	}
	patch, _, err = prepareAgentMissionPatch(decode(`{"assignee_user_id":"`+other+`"}`), current, actor)
	if err != nil || len(*patch.Members) != 2 || (*patch.Members)[1].MemberType != "WATCHER" {
		t.Fatalf("owner update loses watcher: %+v %v", patch, err)
	}
	patch, _, err = prepareAgentMissionPatch(decode(`{"lead_business_id":"`+other+`"}`), current, actor)
	if err != nil || patch.IterationID == nil || *patch.IterationID != "" {
		t.Fatal("changing business must clear old iteration", err)
	}
	patch, clear, err = prepareAgentMissionPatch(decode(`{"estimate_days":null}`), current, actor)
	if err != nil || !clear || patch.EstimateDays != nil {
		t.Fatal("null must explicitly clear estimate", err)
	}
	for _, raw := range []string{`{"title":""}`, `{"assignee_user_id":""}`, `{"planned_start_at":"2026-11-06"}`, `{"estimate_days":-1}`, `{"estimate_days":0.05}`, `{"status":"canceled"}`, `{"member_changes":[{"operation":"oops","member_type":"WATCHER","user_ids":[]}]}`} {
		if _, _, err := prepareAgentMissionPatch(decode(raw), current, actor); err == nil {
			t.Errorf("accepted invalid patch %s", raw)
		}
	}
	current.Status = "completed"
	if _, _, err := prepareAgentMissionPatch(decode(`{"status":"pending"}`), current, actor); err == nil {
		t.Fatal("reopened completed mission")
	}
}

func TestMissionListScopeAndStatisticsContracts(t *testing.T) {
	space := "22222222-2222-4222-8222-222222222222"
	ctx := context.WithValue(context.Background(), ctxkey.CallerSpaceIDKey, space)
	l := NewAgentMCPLogic(ctx, &svc.ServiceContext{})
	now := time.Date(2026, 11, 6, 15, 59, 0, 0, time.UTC)
	q, err := l.normalizeMissionList(&AgentMissionListRequest{View: "participating"}, now)
	if err != nil || q.SpaceID != space || q.PageSize != 10 {
		t.Fatalf("defaults %+v %v", q, err)
	}
	for _, r := range []AgentMissionListRequest{{SpaceID: space, AllVisibleSpaces: true}, {SummaryOnly: true, Cursor: "x"}, {GroupBy: []string{"status"}}, {SummaryOnly: true, GroupBy: []string{"unknown"}}, {SummaryOnly: true, Trend: &AgentMissionTrend{Field: "updated_at", Bucket: "day", From: "2026-11-01", To: "2026-11-06"}}, {Risk: "made_up"}} {
		if _, err := l.normalizeMissionList(&r, now); err == nil {
			t.Fatalf("accepted invalid query %+v", r)
		}
	}
	raw, _ := json.Marshal(q.Filter)
	if !strings.Contains(string(raw), "mine_participated") {
		t.Fatal("relation not applied", string(raw))
	}
	for _, risk := range []string{"overdue", "due_today", "due_next_7_days", "unscheduled", "unassigned", "open"} {
		if _, err := missionRiskFilter(risk, now); err != nil {
			t.Fatal(err)
		}
	}
}
