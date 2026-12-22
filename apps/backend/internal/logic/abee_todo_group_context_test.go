package logic

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type abeeTodoMembershipFake struct {
	status repo.AbeeGroupMembershipStatus
	err    error
}

func (f abeeTodoMembershipFake) Status(context.Context, string, string, string, time.Time, time.Duration) (repo.AbeeGroupMembershipStatus, error) {
	return f.status, f.err
}

type abeeTodoBindingFake struct {
	scope string
	reqs  []repo.AbeeAutoRequirement
	err   error
}

func (f abeeTodoBindingFake) Scope(context.Context, string) (string, error) { return f.scope, f.err }
func (f abeeTodoBindingFake) AutoRequirements(context.Context, string) ([]repo.AbeeAutoRequirement, error) {
	return f.reqs, f.err
}

func TestAbeeTodoGroupContextRequiresFreshJoinedMembership(t *testing.T) {
	now := time.Now()
	for _, state := range []repo.AbeeGroupMembershipState{repo.AbeeGroupUnknown, repo.AbeeGroupLeft} {
		_, err := LoadAbeeTodoGroupContext(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: state}}, abeeTodoBindingFake{scope: "unbound"}, "test", "abee-dev", "oc_group", now, 5*time.Minute)
		if err == nil {
			t.Fatalf("state %s admitted", state)
		}
	}
	_, err := LoadAbeeTodoGroupContext(context.Background(), abeeTodoMembershipFake{err: errors.New("pagination unavailable")}, abeeTodoBindingFake{scope: "unbound"}, "test", "abee-dev", "oc_group", now, 5*time.Minute)
	if err == nil {
		t.Fatal("membership failure admitted")
	}
}

func TestAbeeTodoGroupContextOnlyUsesUniqueAutoRequirement(t *testing.T) {
	now := time.Now()
	joined := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 2}}
	req := repo.AbeeAutoRequirement{ID: "req-id", No: "REQ-6493", Title: "群 TODO"}
	got, err := LoadAbeeTodoGroupContext(context.Background(), joined, abeeTodoBindingFake{scope: "auto_requirement", reqs: []repo.AbeeAutoRequirement{req}}, "test", "abee-dev", "oc_group", now, 5*time.Minute)
	if err != nil || got.GroupRequirement == nil || got.GroupRequirement.ID != req.ID || got.GroupScope != "auto_requirement" || got.MembershipGeneration != 2 {
		t.Fatalf("unique binding context=%+v err=%v", got, err)
	}
	for _, binding := range []abeeTodoBindingFake{
		{scope: "unbound"},
		{scope: "other_binding"},
		{scope: "auto_requirement", reqs: []repo.AbeeAutoRequirement{req, {ID: "another", No: "REQ-6500", Title: "其他"}}},
	} {
		got, err := LoadAbeeTodoGroupContext(context.Background(), joined, binding, "test", "abee-dev", "oc_group", now, 5*time.Minute)
		if err != nil || got.GroupRequirement != nil {
			t.Fatalf("ambiguous/defaultless context=%+v err=%v", got, err)
		}
		if binding.scope == "auto_requirement" && got.GroupScope != "auto_requirement_unresolved" {
			t.Fatalf("ambiguous auto binding lost its scope: %+v", got)
		}
	}
}

func TestAbeeTodoEvidenceFreezesJoinedGroupGeneration(t *testing.T) {
	start, end := todoEvidenceWindow()
	input := AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{todoEvidenceMessage("om_one", "我明天处理")}}
	group := AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "auto_requirement_unresolved", MembershipGeneration: 3}
	evidence, err := BuildAbeeTodoEvidenceForGroup(input, group)
	if err != nil || evidence.MembershipGeneration != 3 || evidence.GroupScope != group.GroupScope {
		t.Fatalf("group evidence=%+v err=%v", evidence, err)
	}
	encoded, err := json.Marshal(evidence)
	if err != nil || !json.Valid(encoded) || !containsAbeeTodoJSONKey(encoded, "membership_generation") {
		t.Fatalf("missing generation in agent evidence: %s %v", encoded, err)
	}
	group.ChatID = "oc_other"
	if _, err := BuildAbeeTodoEvidenceForGroup(input, group); err == nil {
		t.Fatal("cross-group membership context accepted")
	}
	for _, status := range []repo.AbeeGroupMembershipStatus{
		{State: repo.AbeeGroupUnknown},
		{State: repo.AbeeGroupLeft, Generation: 3},
		{State: repo.AbeeGroupJoined, Generation: 4},
	} {
		if err := RequireAbeeTodoGroupGeneration(context.Background(), abeeTodoMembershipFake{status: status}, "test", "abee-dev", evidence, time.Now(), 5*time.Minute); err == nil {
			t.Fatalf("changed membership %+v accepted", status)
		}
	}
	if err := RequireAbeeTodoGroupGeneration(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, "test", "abee-dev", evidence, time.Now(), 5*time.Minute); err != nil {
		t.Fatalf("unchanged membership rejected: %v", err)
	}
	queued := repo.AbeeTodoItem{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", MembershipGeneration: 3}
	if err := RequireAbeeTodoItemGroupGeneration(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 4}}, queued, time.Now(), 5*time.Minute); err == nil {
		t.Fatal("queued item from earlier group generation accepted")
	}
	if err := RequireAbeeTodoItemGroupGeneration(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, queued, time.Now(), 5*time.Minute); err != nil {
		t.Fatalf("current queued item rejected: %v", err)
	}
}

func containsAbeeTodoJSONKey(raw []byte, key string) bool {
	var value map[string]any
	if json.Unmarshal(raw, &value) != nil {
		return false
	}
	_, ok := value[key]
	return ok
}
