package logic

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
	"strings"
	"testing"
	"time"
)

func TestSharedTodoReviewedPlanKeepsOneActionAndAllOwners(t *testing.T) {
	start, end := todoEvidenceWindow()
	msg := todoEvidenceMessage("om_one", "@_user_1 和 @_user_2 共同整理登录问题，cc @_user_3")
	msg.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_a","name":"甲"}`), json.RawMessage(`{"key":"@_user_2","id":"ou_b","name":"乙"}`), json.RawMessage(`{"key":"@_user_3","id":"ou_c","name":"丙"}`)}
	ev, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{msg}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	raw := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"共同整理登录问题","action":"整理登录问题","decision":"create","assignee_kind":"mention","assignee_refs":["@_user_2","@_user_1"]}]}`
	ex, err := ValidateAbeeTodoExtraction(ev, []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	rvraw := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"共同整理登录问题","reason":"共同负责一个行动；cc不负责","assignee_refs":["@_user_1","@_user_2"]}]}`
	rv, err := ValidateAbeeTodoReview(ev, ex, []byte(rvraw))
	if err != nil {
		t.Fatal(err)
	}
	rv.ResultDigest = strings.Repeat("a", 64)
	rv.RecognizedAt = end.Add(time.Minute)
	plan, err := PlanAbeeTodoReviewedRun(ev, rv, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"})
	if err != nil || len(plan) != 1 {
		t.Fatalf("plan=%+v err=%v", plan, err)
	}
	if got := strings.Join(plan[0].Item.OwnerIDs(), ","); got != "ou_a,ou_b" {
		t.Fatalf("owners=%s", got)
	}
	for _, bad := range []string{strings.Replace(rvraw, `,"assignee_refs":["@_user_1","@_user_2"]`, "", 1), strings.Replace(rvraw, `"@_user_2"`, `"@_user_3"`, 1)} {
		if _, err := ValidateAbeeTodoReview(ev, ex, []byte(bad)); err == nil {
			t.Fatal("missing/conflicting independent owners accepted")
		}
	}
	if _, err := ValidateAbeeTodoExtraction(ev, []byte(strings.Replace(raw, `"@_user_2"`, `"ou_b"`, 1))); err == nil {
		t.Fatal("untrusted owner accepted")
	}
}

func TestSharedTodoRemoteOwnershipRequiresExactAllMode(t *testing.T) {
	now := time.Now().UTC()
	item := repo.AbeeTodoItem{ID: "item", TaskGUID: "guid", SourceURL: "https://example.test/source", AssigneeOpenID: "ou_b", AssigneeOpenIDs: repo.AbeeTodoOwners{"ou_b", "ou_c"}}
	task := doneFixtureTask("todo", now.Add(-time.Minute), nil)
	c, kind, role, mode := "ou_c", "user", "assignee", 1
	task.Members = append(task.Members, &larktask.Member{Id: &c, Type: &kind, Role: &role})
	task.Mode = &mode
	if _, _, err := requireAbeeTodoCompletionOwnership(item, task, now); err != nil {
		t.Fatal(err)
	}
	mode = 2
	if _, _, err := requireAbeeTodoCompletionOwnership(item, task, now); err == nil {
		t.Fatal("any-owner completion mode accepted")
	}
	mode = 1
	c = "ou_outsider"
	if _, _, err := requireAbeeTodoCompletionOwnership(item, task, now); err == nil {
		t.Fatal("reassigned shared task accepted")
	}
}

type sharedMembersReader struct{ ids []string }

func (r sharedMembersReader) ListChatMemberOpenIDs(context.Context, string) ([]string, error) {
	return r.ids, nil
}
func TestSharedTodoAllMembersMustStillExist(t *testing.T) {
	item := repo.AbeeTodoItem{ChatID: "oc_group", AssigneeOpenID: "ou_a", AssigneeOpenIDs: repo.AbeeTodoOwners{"ou_a", "ou_b"}}
	if e := requireAbeeTodoSharedMembers(context.Background(), sharedMembersReader{[]string{"ou_a"}}, item); e == nil {
		t.Fatal("missing co-owner accepted")
	}
	if e := requireAbeeTodoSharedMembers(context.Background(), sharedMembersReader{[]string{"ou_a", "ou_b"}}, item); e != nil {
		t.Fatal(e)
	}
}
