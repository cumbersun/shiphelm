package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"testing"
	"time"
)

type restrictedTodoPlannerFake struct {
	plan     string
	snapshot []map[string]any
	input    larkabee.AskInput
	calls    int
	onAsk    func()
}

func (f *restrictedTodoPlannerFake) AskWithSnapshot(_ context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	f.input = in
	f.calls++
	if f.onAsk != nil {
		f.onAsk()
	}
	return f.plan, f.snapshot, nil
}

func TestAbeeTodoRestrictedQueryUsesLiveScopeAndNeverGivesModelTaskData(t *testing.T) {
	now := time.Now()
	for _, scenario := range []string{"group", "group_wrapped", "wrapped_identity", "wrapped_trailing", "private", "wrong_actor", "wrong_chat", "private_all", "extra_identity", "write", "tool_drift", "no_trace", "revoked", "revoked_after_plan", "edited_after_plan", "trailing_json", "expired"} {
		t.Run(scenario, func(t *testing.T) {
			f := &todoQueryScopeFake{message: larkabee.LarkMessage{ChatID: "oc_here", SenderID: "ou_me", SenderIDType: "open_id", SenderType: "user", CreatedAt: now, MsgType: "text", Content: `{"text":"我的待办怎么样了？"}`}, mode: "group", fresh: true, groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_here", Generation: 1}}, members: map[string][]string{"oc_here": {"ou_me"}}}
			planner := &restrictedTodoPlannerFake{plan: `{"schema_version":"1","action":"read","view":"mine","status":"all"}`, snapshot: []map[string]any{{"type": "ai"}}}
			rows := &todoQueryRowsFake{items: []repo.AbeeTodoItem{{ID: "one", Environment: "test", AppID: "app", ChatID: "oc_here", MembershipGeneration: 1, AssigneeOpenID: "ou_me", RecognizedAt: now.Add(-time.Minute), RunKind: "daily", Status: "CANCELLED", Summary: "private-task-must-not-reach-model"}}}
			actor, chat := "ou_me", "oc_here"
			switch scenario {
			case "group_wrapped":
				planner.plan = "```json\n" + planner.plan + "\n```"
			case "wrapped_identity":
				planner.plan = "```json\n" + `{"schema_version":"1","action":"read","view":"mine","status":"all","actor":"ou_admin"}` + "\n```"
			case "wrapped_trailing":
				planner.plan = "```json\n" + planner.plan + "\n```\n{}"
			case "private":
				f.mode = "p2p"
			case "wrong_actor":
				actor = "ou_other"
			case "wrong_chat":
				chat = "oc_other"
			case "private_all":
				f.mode = "p2p"
				planner.plan = `{"schema_version":"1","action":"read","view":"current_group","status":"all"}`
			case "extra_identity":
				planner.plan = `{"schema_version":"1","action":"read","view":"mine","status":"all","actor":"ou_admin"}`
			case "write":
				planner.plan = `{"schema_version":"1","action":"delete","view":"mine","status":"all"}`
			case "tool_drift":
				planner.snapshot = []map[string]any{{"type": "ai", "tool_calls": []any{map[string]any{"name": "codrive.requirement.list"}}}}
			case "no_trace":
				planner.snapshot = nil
			case "revoked":
				f.members = nil
			case "revoked_after_plan":
				planner.onAsk = func() { f.members = nil }
			case "edited_after_plan":
				planner.onAsk = func() { f.message.Content = `{"text":"another question"}` }
			case "trailing_json":
				planner.plan += `{}`
			case "expired":
				f.message.CreatedAt = now.Add(-31 * time.Minute)
			}
			got, err := runAbeeTodoRestrictedQuery(context.Background(), planner, f, f, f, rows, &todoQueryRemoteFake{}, "test", "app", "om_ask", chat, actor, []byte("local-disposable-test-key"), 2*time.Minute)
			if scenario == "group" || scenario == "group_wrapped" || scenario == "private" {
				if err != nil || !strings.Contains(got, "已取消") {
					t.Fatalf("reply=%s err=%v", got, err)
				}
				if planner.input.SessionToken != "" || planner.input.ConversationID != "" || !strings.HasPrefix(planner.input.UserID, "codrive-abee-lark-todo-") || strings.Contains(planner.input.Prompt, "private-task-must-not-reach-model") {
					t.Fatal("model obtained task data, human credential or shared conversation")
				}
			} else if err == nil || got != "" {
				t.Fatalf("unsafe result %s %v", got, err)
			}
		})
	}
}

type restrictedPagesReader struct {
	first, second repo.AbeeTodoItem
	seen          []repo.AbeeTodoStatusCursor
}

func (r *restrictedPagesReader) ListQueryCandidates(_ context.Context, f repo.AbeeTodoQueryFilter) ([]repo.AbeeTodoItem, repo.AbeeTodoStatusCursor, bool, error) {
	r.seen = append(r.seen, f.After)
	if f.After.ID == "" {
		return []repo.AbeeTodoItem{r.first}, repo.AbeeTodoStatusCursor{ID: r.first.ID, RecognizedAt: r.first.RecognizedAt}, true, nil
	}
	return []repo.AbeeTodoItem{r.second}, repo.AbeeTodoStatusCursor{}, false, nil
}

type restrictedMessages struct {
	rows map[string]larkabee.LarkMessage
}

func (m restrictedMessages) GetMessage(_ context.Context, id string) (larkabee.LarkMessage, error) {
	return m.rows[id], nil
}

type restrictedProfiles struct{}

func (restrictedProfiles) GetUserProfile(context.Context, string) (larkabee.LarkUserProfile, error) {
	return larkabee.LarkUserProfile{Name: "真实姓名"}, nil
}
func TestAbeeTodoRestrictedContinuationBindsActorChatAndLiveQuestion(t *testing.T) {
	for _, scenario := range []string{"next", "other_actor", "other_chat", "expired", "original_recalled", "original_edited", "rejoined", "next_name_generation", "next_name_private_removed", "next_name_original_recalled", "next_name_current_edited"} {
		t.Run(scenario, func(t *testing.T) {
			now := time.Now()
			m := restrictedMessages{rows: map[string]larkabee.LarkMessage{}}
			for _, id := range []string{"om_first", "om_next"} {
				m.rows[id] = larkabee.LarkMessage{ChatID: "oc_here", SenderID: "ou_me", SenderIDType: "open_id", SenderType: "user", CreatedAt: now, MsgType: "text", Content: `{"text":"下一页"}`}
			}
			f := &todoQueryScopeFake{mode: "group", fresh: true, groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_here", Generation: 1}}, members: map[string][]string{"oc_here": {"ou_me", "ou_other"}}}
			if scenario == "next_name_private_removed" {
				f.mode = "p2p"
			}
			first := repo.AbeeTodoItem{ID: "00000000-0000-4000-8000-000000000001", Environment: "test", AppID: "app", ChatID: "oc_here", MembershipGeneration: 1, AssigneeOpenID: "ou_me", RecognizedAt: now.Add(-time.Minute), RunKind: "daily", Status: "PENDING", Summary: "第一页"}
			second := first
			second.ID = "00000000-0000-4000-8000-000000000002"
			second.Summary = "第二页"
			r := &restrictedPagesReader{first: first, second: second}
			pages := &abeeTodoRestrictedPages{}
			opts := abeeTodoRestrictedOptions{pages: pages, profiles: restrictedProfiles{}}
			planner := &restrictedTodoPlannerFake{plan: `{"schema_version":"1","action":"read","view":"mine","status":"all"}`, snapshot: []map[string]any{{"type": "ai"}}}
			key := []byte("local-disposable-test-key")
			got, err := runAbeeTodoRestrictedQuery(context.Background(), planner, m, f, f, r, &todoQueryRemoteFake{}, "test", "app", "om_first", "oc_here", "ou_me", key, time.Minute, opts)
			if err != nil || !strings.Contains(got, "第一页") || !strings.Contains(got, "真实姓名") || !strings.Contains(got, "下一页") {
				t.Fatalf("first=%s %v", got, err)
			}
			actor, chat := "ou_me", "oc_here"
			switch scenario {
			case "other_actor":
				actor = "ou_other"
				q := m.rows["om_next"]
				q.SenderID = actor
				m.rows["om_next"] = q
			case "other_chat":
				chat = "oc_other"
				q := m.rows["om_next"]
				q.ChatID = chat
				m.rows["om_next"] = q
			case "expired":
				for k, p := range pages.items {
					p.expires = now.Add(-time.Second)
					pages.items[k] = p
				}
			case "original_recalled":
				q := m.rows["om_first"]
				q.Deleted = true
				m.rows["om_first"] = q
			case "original_edited":
				q := m.rows["om_first"]
				q.Content = "changed"
				m.rows["om_first"] = q
			case "rejoined":
				f.groups[0].Generation = 2
			case "next_name_generation", "next_name_private_removed", "next_name_original_recalled", "next_name_current_edited":
				opts.profiles = restrictedRevokingProfiles{revoke: func() {
					switch scenario {
					case "next_name_generation":
						f.groups[0].Generation++
					case "next_name_private_removed":
						f.groups = nil
					case "next_name_original_recalled":
						q := m.rows["om_first"]
						q.Deleted = true
						m.rows["om_first"] = q
					case "next_name_current_edited":
						q := m.rows["om_next"]
						q.Content = "changed during name lookup"
						m.rows["om_next"] = q
					}
				}}
			}
			planner.plan = `{"schema_version":"1","action":"continue","view":"mine","status":"all"}`
			got, err = runAbeeTodoRestrictedQuery(context.Background(), planner, m, f, f, r, &todoQueryRemoteFake{}, "test", "app", "om_next", chat, actor, key, time.Minute, opts)
			if scenario == "next" {
				if err != nil || !strings.Contains(got, "第二页") || strings.Contains(got, "第一页") || len(r.seen) != 2 || r.seen[1].ID != first.ID {
					t.Fatalf("next=%s err=%v seen=%+v", got, err, r.seen)
				}
			} else if strings.HasPrefix(scenario, "next_name_") {
				if got != "" || err == nil || len(r.seen) != 2 {
					t.Fatalf("revoked continuation leaked task: %s err=%v reads=%d", got, err, len(r.seen))
				}
			} else if strings.Contains(got, "第二页") || len(r.seen) != 1 {
				t.Fatalf("unsafe continuation=%s err=%v seen=%d", got, err, len(r.seen))
			}
		})
	}
}

type restrictedRevokingProfiles struct{ revoke func() }

func (p restrictedRevokingProfiles) GetUserProfile(context.Context, string) (larkabee.LarkUserProfile, error) {
	p.revoke()
	return larkabee.LarkUserProfile{Name: "已经失去权限的人"}, nil
}
func TestAbeeTodoRestrictedRejectsScopeChangeDuringNameLookup(t *testing.T) {
	for _, kind := range []string{"generation", "private_group_removed"} {
		t.Run(kind, func(t *testing.T) {
			now := time.Now()
			f := &todoQueryScopeFake{message: larkabee.LarkMessage{ChatID: "oc_here", SenderID: "ou_me", SenderIDType: "open_id", SenderType: "user", CreatedAt: now, MsgType: "text", Content: `{"text":"我的任务"}`}, mode: "group", fresh: true, groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_here", Generation: 1}}, members: map[string][]string{"oc_here": {"ou_me"}}}
			if kind == "private_group_removed" {
				f.mode = "p2p"
			}
			profiles := restrictedRevokingProfiles{revoke: func() {
				if kind == "generation" {
					f.groups[0].Generation++
				} else {
					f.groups = nil
				}
			}}
			planner := &restrictedTodoPlannerFake{plan: `{"schema_version":"1","action":"read","view":"mine","status":"all"}`, snapshot: []map[string]any{{"type": "ai"}}}
			rows := &todoQueryRowsFake{items: []repo.AbeeTodoItem{{ID: "one", Environment: "test", AppID: "app", ChatID: "oc_here", MembershipGeneration: 1, AssigneeOpenID: "ou_me", RecognizedAt: now.Add(-time.Minute), RunKind: "daily", Status: "PENDING", Summary: "forbidden-after-profile-lookup"}}}
			got, err := runAbeeTodoRestrictedQuery(context.Background(), planner, f, f, f, rows, &todoQueryRemoteFake{}, "test", "app", "om_ask", "oc_here", "ou_me", []byte("local-disposable-test-key"), time.Minute, abeeTodoRestrictedOptions{profiles: profiles})
			if err == nil || got != "" {
				t.Fatalf("revoked scope leaked task: %s err=%v", got, err)
			}
		})
	}
}
