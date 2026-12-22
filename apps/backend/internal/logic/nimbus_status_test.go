package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
)

func TestNimbusRollbackReason(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"association", ErrNimbusAssociationConflict, "data"},
		{"not found", ErrNimbusObjectNotFound, "data"},
		{"status", ErrNimbusStatusConflict, "data"},
		{"wrapped invalid", fmt.Errorf("bad input: %w", ErrNimbusInvalidRequest), "data"},
		{"database", errors.New("db connection refused"), "infrastructure"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := nimbusRollbackReason(tt.err); got != tt.want {
				t.Fatalf("reason=%q, want %q", got, tt.want)
			}
		})
	}
}

type nimbusActorUsers struct {
	byKey map[string]*model.Users
}

func (m nimbusActorUsers) FindOneByUserKey(_ context.Context, userKey string) (*model.Users, error) {
	if row := m.byKey[userKey]; row != nil {
		return row, nil
	}
	return nil, model.ErrNotFound
}

func TestNimbusTaskTransition(t *testing.T) {
	tests := []struct {
		name       string
		current    string
		remote     string
		wantNext   string
		wantChange bool
		wantErr    bool
	}{
		{name: "submitted starts pending", current: "pending", remote: types.NimbusStatusSubmitted, wantNext: "in_progress", wantChange: true},
		{name: "submitted does not reopen completed", current: "completed", remote: types.NimbusStatusSubmitted, wantNext: "completed"},
		{name: "approved does not mutate", current: "in_progress", remote: types.NimbusStatusApproved, wantNext: "in_progress"},
		{name: "published completes running", current: "in_progress", remote: types.NimbusStatusPublished, wantNext: "completed", wantChange: true},
		{name: "published is idempotent", current: "completed", remote: types.NimbusStatusPublished, wantNext: "completed"},
		{name: "failure does not mutate", current: "in_progress", remote: types.NimbusStatusFailed, wantNext: "in_progress"},
		{name: "cancel does not mutate", current: "pending", remote: types.NimbusStatusCancelled, wantNext: "pending"},
		{name: "unknown rejected", current: "pending", remote: "ROLLING_BACK", wantNext: "pending", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, changed, err := NimbusTaskTransition(tt.current, tt.remote)
			if got != tt.wantNext || changed != tt.wantChange || (err != nil) != tt.wantErr {
				t.Fatalf("transition() = (%q, %v, %v), want (%q, %v, %v)", got, changed, err, tt.wantNext, tt.wantChange, tt.wantErr)
			}
		})
	}
}

func TestNimbusTerminalStatusIsImmutable(t *testing.T) {
	for _, current := range []string{types.NimbusStatusPublished, types.NimbusStatusFailed, types.NimbusStatusCancelled} {
		for _, remote := range []string{types.NimbusStatusSubmitted, types.NimbusStatusApproved, types.NimbusStatusPublished, types.NimbusStatusFailed, types.NimbusStatusCancelled} {
			_, _, duplicate, err := NimbusReleaseStatusTransition(current, remote)
			if remote == current && (err != nil || !duplicate) {
				t.Fatalf("same terminal status %s was not idempotent", current)
			}
			if remote != current && err == nil {
				t.Fatalf("terminal status %s accepted transition to %s", current, remote)
			}
		}
	}
}

func TestNimbusReleaseStatusDoesNotMoveBackward(t *testing.T) {
	_, _, _, err := NimbusReleaseStatusTransition(types.NimbusStatusApproved, types.NimbusStatusSubmitted)
	if err == nil {
		t.Fatal("approved must not move back to submitted")
	}
	next, changed, duplicate, err := NimbusReleaseStatusTransition(types.NimbusStatusSubmitted, types.NimbusStatusApproved)
	if err != nil || next != types.NimbusStatusApproved || !changed || duplicate {
		t.Fatalf("submitted -> approved = (%q, %v, %v, %v)", next, changed, duplicate, err)
	}
}

func TestValidateNimbusReleaseStatusCommandRequiresFeatTask(t *testing.T) {
	err := validateNimbusReleaseStatusCommand(normalizeNimbusReleaseStatusCommand(types.NimbusReleaseStatusCommand{
		TicketNo: "40154", ObjectType: types.NimbusObjectTypeFeat, ObjectID: nimbusTestObjectID, Status: types.NimbusStatusSubmitted,
	}))
	if err == nil {
		t.Fatal("feat without task id must be invalid")
	}
	err = validateNimbusReleaseStatusCommand(normalizeNimbusReleaseStatusCommand(types.NimbusReleaseStatusCommand{
		TicketNo: "40154", ObjectType: types.NimbusObjectTypeBug, ObjectID: nimbusTestBugID, TaskID: "ignored", Status: types.NimbusStatusSubmitted,
	}))
	if err != nil {
		t.Fatalf("bug command = %v", err)
	}
}

func TestValidateNimbusReleaseStatusCommandRejectsInvalidUUID(t *testing.T) {
	err := validateNimbusReleaseStatusCommand(normalizeNimbusReleaseStatusCommand(types.NimbusReleaseStatusCommand{
		TicketNo: "40154", ObjectType: types.NimbusObjectTypeBug, ObjectID: "REQ-123", Status: types.NimbusStatusSubmitted,
	}))
	if !errors.Is(err, ErrNimbusInvalidRequest) {
		t.Fatalf("err = %v", err)
	}
}

func TestNimbusReleaseOrderWhereUsesAssociationIdentity(t *testing.T) {
	feat := types.NimbusReleaseStatusCommand{
		TicketNo: "1349", ObjectType: types.NimbusObjectTypeFeat,
		ObjectID: "618c7f43-8387-4078-81b2-91eaf71a6228", TaskID: "a24d62d9-3ff5-4514-b2f0-acbcd3761370",
	}
	otherRequirement := feat
	otherRequirement.ObjectID = "279b8a2c-05cc-4586-b8d5-d1c5020ac1f8"
	otherRequirement.TaskID = "43b5417e-3e6e-46d8-b044-55e9a05197a0"
	otherTask := feat
	otherTask.TaskID = "6ce90e32-f867-52f9-b673-f4e632f4fea1"
	bug := types.NimbusReleaseStatusCommand{
		TicketNo: "1349", ObjectType: types.NimbusObjectTypeBug, ObjectID: nimbusTestBugID,
	}

	featWhere, featArgs := nimbusReleaseOrderWhere(feat)
	otherWhere, otherArgs := nimbusReleaseOrderWhere(otherRequirement)
	taskWhere, taskArgs := nimbusReleaseOrderWhere(otherTask)
	bugWhere, bugArgs := nimbusReleaseOrderWhere(bug)
	if featWhere == otherWhere && fmt.Sprint(featArgs) == fmt.Sprint(otherArgs) {
		t.Fatal("same ticket on another requirement reused the first association")
	}
	if featWhere == taskWhere && fmt.Sprint(featArgs) == fmt.Sprint(taskArgs) {
		t.Fatal("same requirement with another task reused the first association")
	}
	for _, want := range []string{feat.TicketNo, feat.ObjectType, feat.ObjectID, feat.TaskID} {
		if !strings.Contains(fmt.Sprint(featArgs), want) {
			t.Fatalf("feat lookup args %v missing %s", featArgs, want)
		}
	}
	if !strings.Contains(bugWhere, "work_item_id IS NULL") || strings.Contains(fmt.Sprint(bugArgs), "ignored") {
		t.Fatalf("bug lookup = %s args %v", bugWhere, bugArgs)
	}
}

func TestNimbusReleaseActivityIdentitySeparatesRequirementsAndTasks(t *testing.T) {
	base := types.NimbusReleaseStatusCommand{
		TicketNo: "1349", ObjectType: types.NimbusObjectTypeFeat, Status: types.NimbusStatusSubmitted,
		ObjectID: "618c7f43-8387-4078-81b2-91eaf71a6228", TaskID: "a24d62d9-3ff5-4514-b2f0-acbcd3761370",
	}
	otherRequirement := base
	otherRequirement.ObjectID = "279b8a2c-05cc-4586-b8d5-d1c5020ac1f8"
	otherRequirement.TaskID = "43b5417e-3e6e-46d8-b044-55e9a05197a0"
	otherTask := base
	otherTask.TaskID = "6ce90e32-f867-52f9-b673-f4e632f4fea1"
	cancelled := base
	cancelled.Status = types.NimbusStatusCancelled

	keys := map[string]struct{}{}
	for _, command := range []types.NimbusReleaseStatusCommand{base, otherRequirement, otherTask, cancelled} {
		operationID := nimbusReleaseActivityOperationID(command)
		dedupe := nimbusReleaseActivityDedupeKey(command)
		if operationID == "" || len(operationID) > activityOperationIDMaxLen {
			t.Fatalf("operation id %q", operationID)
		}
		if dedupe == "" || !strings.Contains(dedupe, command.ObjectID) || !strings.Contains(dedupe, command.TaskID) || !strings.Contains(dedupe, strings.ToLower(command.Status)) {
			t.Fatalf("dedupe %q", dedupe)
		}
		keys[dedupe] = struct{}{}
	}
	if len(keys) != 4 {
		t.Fatalf("identities collapsed to %d", len(keys))
	}
	if nimbusReleaseActivityDedupeKey(base) != nimbusReleaseActivityDedupeKey(base) {
		t.Fatal("same association was not stable")
	}
}

func TestNimbusReleaseActivityTargetRecordsDistinguishingFields(t *testing.T) {
	target := nimbusReleaseActivityTarget(types.NimbusReleaseStatusCommand{
		TicketNo:       "40154",
		ObjectType:     types.NimbusObjectTypeFeat,
		CreatorUserKey: "rock",
		AppName:        "gate-aicp",
		AppID:          13155,
	}, "灰度发布-待回调")
	for key, want := range map[string]string{
		"ticketNo":       "40154",
		"objectType":     "feat",
		"workItemTitle":  "灰度发布-待回调",
		"creatorUserkey": "rock",
		"appName":        "gate-aicp",
		"appId":          "13155",
	} {
		if got := activityDetailTargetString(target, key); got != want {
			t.Fatalf("%s=%q, want %q", key, got, want)
		}
	}
}

func TestNimbusTaskStatusFailureNoteKeepsAcceptanceReportError(t *testing.T) {
	note, ok := nimbusTaskStatusFailureNote(errors.New("当前验收节点缺失验收报告"))
	if !ok || note != "当前验收节点缺失验收报告" {
		t.Fatalf("note=%q ok=%v", note, ok)
	}
	if _, ok := nimbusTaskStatusFailureNote(errors.New("database is down")); ok {
		t.Fatal("infrastructure errors must keep retrying")
	}
}

func TestNimbusTaskStatusFailureDescriptionKeepsUnexpectedErrorsVisible(t *testing.T) {
	got := nimbusTaskStatusFailureDescription(errors.New("ERROR: current transaction is aborted"))
	if got != "任务状态更新失败：ERROR: current transaction is aborted" {
		t.Fatalf("description=%q", got)
	}
}

func TestNimbusActivityErrorMessageExcludesStackDetails(t *testing.T) {
	got := nimbusActivityErrorMessage(errors.New("database error\nstack: internal/logic/file.go:42\nmore"))
	if got != "database error" {
		t.Fatalf("message=%q", got)
	}
}

func TestNimbusActivityActorUsesResolvedUser(t *testing.T) {
	got := nimbusActivityActor(context.Background(), nimbusActorUsers{byKey: map[string]*model.Users{
		"rock": {Id: "user-1", Username: "Rock", UserKey: "rock"},
	}}, "rock")
	if got.Type != activityActorUser || got.UserID != "user-1" {
		t.Fatalf("actor = %#v", got)
	}
}

func TestNimbusActivityActorFallsBackWhenUserMissing(t *testing.T) {
	got := nimbusActivityActor(context.Background(), nimbusActorUsers{byKey: map[string]*model.Users{}}, "unknown")
	if got.Type != activityActorSystem || got.SystemKey != "nimbus" {
		t.Fatalf("actor = %#v", got)
	}
}

func TestHydrateNimbusReleaseActorReplacesSystemWithCreator(t *testing.T) {
	event := activityEventDocument{
		EventType: "nimbus_release_submitted",
		Actor:     activityEventActor{Type: activityActorSystem, Name: "云枢", SystemKey: "nimbus"},
		Detail:    &ActivityEventDetailInput{DetailTarget: map[string]any{"creatorUserkey": "rock"}},
	}
	hydrateNimbusReleaseActor(context.Background(), nimbusActorUsers{byKey: map[string]*model.Users{
		"rock": {Id: "user-1", Username: "Rock", UserKey: "rock"},
	}}, &event)
	if event.Actor.Type != activityActorUser || event.Actor.ID != "user-1" || event.Actor.Name != "Rock" {
		t.Fatalf("actor = %#v", event.Actor)
	}
}

func TestActivityActorToResponseKeepsResolvedUserName(t *testing.T) {
	got := activityActorToResponse(activityEventActor{
		Type: activityActorUser, ID: "user-1", Name: "Rock", SystemKey: "nimbus",
	})
	if got.Name != "Rock" {
		t.Fatalf("name=%q, want Rock", got.Name)
	}
}
