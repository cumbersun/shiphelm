package logic

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"strconv"
	"testing"
	"time"
)

type todoProgressReader struct {
	messages []larkopenapi.ChatMessage
	err      error
}

func (r todoProgressReader) ListChatMessages(context.Context, string, time.Time, time.Time) ([]larkopenapi.ChatMessage, error) {
	return r.messages, r.err
}
func TestTodoLatestProgressAcrossFrozenWindow(t *testing.T) {
	start, end := todoEvidenceWindow()
	m := todoEvidenceMessage("om_one", "请验收导出功能")
	e, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}})
	if err != nil {
		t.Fatal(err)
	}
	item := repo.AbeeTodoItem{ID: "item", ChatID: "oc_group", SourceMessageID: "om_one", SourceVersion: e.Sources[0].Version, AssigneeOpenID: m.Sender.ID, Summary: "验收导出功能"}
	reply := todoEvidenceMessage("om_reply", "已经验收完了哈")
	reply.ParentID = m.MessageID
	reply.RootID = m.MessageID
	reply.CreateTime = strconv.FormatInt(end.Add(5*time.Second).UnixMilli(), 10)
	for _, tc := range []struct {
		name, answer, code string
		messages           []larkopenapi.ChatMessage
		readErr            error
	}{
		{"completed next window", `{"schema_version":"1","decision":"closed","progress_message_id":"om_reply","evidence_quote":"已经验收完了哈","reason":"负责人已回复验收完成"}`, "PROGRESS_REPORTED_COMPLETE", []larkopenapi.ChatMessage{reply}, nil},
		{"partial work remains", `{"schema_version":"1","decision":"active","reason":"只完成Web，仍需验收iOS"}`, "", []larkopenapi.ChatMessage{reply}, nil},
		{"wrapped active", "```json\n" + `{"schema_version":"1","decision":"active","reason":"本项仍需执行"}` + "\n```", "", []larkopenapi.ChatMessage{reply}, nil},
		{"wrapped invented closure", "```json\n" + `{"schema_version":"1","decision":"closed","progress_message_id":"om_wrong","evidence_quote":"已经验收完了哈","reason":"完成"}` + "\n```", "PROGRESS_REVIEW_UNAVAILABLE", []larkopenapi.ChatMessage{reply}, nil},
		{"wrapped extra data", "```json\n" + `{"schema_version":"1","decision":"active","reason":"仍需执行"}` + "\n{}\n```", "PROGRESS_REVIEW_UNAVAILABLE", []larkopenapi.ChatMessage{reply}, nil},
		{"unrelated reply needs no LLM", "invalid", "", nil, nil},
		{"unread latest history", "", "PROGRESS_READ_UNAVAILABLE", nil, errors.New("timeout")},
		{"model unavailable", "not JSON", "PROGRESS_REVIEW_UNAVAILABLE", []larkopenapi.ChatMessage{reply}, nil},
		{"invented closure source", `{"schema_version":"1","decision":"closed","progress_message_id":"om_wrong","evidence_quote":"已经验收完了哈","reason":"完成"}`, "PROGRESS_REVIEW_UNAVAILABLE", []larkopenapi.ChatMessage{reply}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &abeeTodoAgentFake{reply: tc.answer}
			err := RequireAbeeTodoLatestProgress(context.Background(), item, e, todoProgressReader{tc.messages, tc.readErr}, a, func() time.Time { return end.Add(time.Minute) })
			var gate *abeeTodoProgressGateError
			code := ""
			if err != nil {
				if !errors.As(err, &gate) {
					t.Fatal(err)
				}
				code = gate.Code
			}
			if code != tc.code {
				t.Fatalf("code=%s want=%s err=%v", code, tc.code, err)
			}
			if tc.messages == nil && tc.readErr == nil && a.prompt != "" {
				t.Fatal("unrelated traffic invoked LLM")
			}
		})
	}
}

// Runs the actual durable retry/block CAS and creation boundary against a
// disposable PostgreSQL, with only the remote Task transport replaced.
func TestTodoProgressGatePostgresKeepsHealthyTaskAndRetry(t *testing.T) {
	db := tasklistPipelineDB(t)
	store := repo.NewAbeeTodoRepository(db)
	ctx := context.Background()
	start, end := todoEvidenceWindow()
	m := todoEvidenceMessage("om_progress", "请验收导出功能")
	m.MessagePosition = "12"
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"closed", "transient", "healthy"} {
		item := repo.AbeeTodoItem{Environment: "test", AppID: "progress-app", ChatID: "oc_group", SourceMessageID: m.MessageID, SourceItemKey: name, SourceVersion: evidence.Sources[0].Version, MembershipGeneration: 3, RunKind: "daily", Summary: "验收导出功能", AssigneeOpenID: "ou_sender", DueDate: "2026-10-28", RecognizedAt: time.Now().Add(-time.Hour), CreateAfter: time.Now().Add(-time.Minute)}
		if ok, e := store.Enqueue(ctx, item); e != nil || !ok {
			t.Fatal(ok, e)
		}
		var id string
		db.Raw(`SELECT id::text FROM lark_abee_group_todos WHERE app_id=? AND source_item_key=?`, item.AppID, name).Scan(&id)
		if e := db.Exec(`UPDATE lark_abee_group_todos SET status='PRECHECKING',revision=1,locked_until=now()+interval '2 minutes' WHERE id=?::uuid`, id).Error; e != nil {
			t.Fatal(e)
		}
		item, _, err = store.Load(ctx, id, item.Environment, item.AppID)
		if err != nil {
			t.Fatal(err)
		}
		token := item.CreateToken
		sender := &abeeTodoTaskCreatorFake{}
		check := func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) {
			if name == "closed" {
				return AbeeTodoEvidence{}, &abeeTodoProgressGateError{"PROGRESS_REPORTED_COMPLETE", "om_reply: 已验收"}
			}
			if name == "transient" {
				return AbeeTodoEvidence{}, &abeeTodoProgressGateError{"PROGRESS_READ_UNAVAILABLE", "timeout"}
			}
			return evidence, nil
		}
		_, err = RunAbeeTodoClaimedCreate(ctx, store, sender, item, check, "applink.larksuite.com", 120)
		got, found, e := store.Load(ctx, id, item.Environment, item.AppID)
		if e != nil || !found {
			t.Fatal(e)
		}
		switch name {
		case "closed":
			if err == nil || got.Status != "PRECHECK_BLOCKED" || got.LastErrorCode != "PROGRESS_REPORTED_COMPLETE" || sender.calls != 0 {
				t.Fatalf("closed: %+v %v calls=%d", got, err, sender.calls)
			}
		case "transient":
			if err == nil || got.Status != "PENDING" || !got.CreateAfter.After(time.Now()) || got.CreateToken != token || sender.calls != 0 {
				t.Fatalf("retry: %+v %v", got, err)
			}
			if ok, e := store.DeferProgressClaim(ctx, item, "PROGRESS_READ_UNAVAILABLE"); e != nil || ok {
				t.Fatal("stale claim accepted", ok, e)
			}
		case "healthy":
			if err != nil || got.Status != "CREATED" || sender.calls != 1 {
				t.Fatalf("healthy blocked: %+v %v", got, err)
			}
		}
	}
}

type todoProgressThreadReader struct {
	todoProgressReader
	thread []larkopenapi.ChatMessage
}

func (r todoProgressThreadReader) ListThreadMessages(context.Context, string) ([]larkopenapi.ChatMessage, error) {
	return r.thread, nil
}
func TestTodoLatestProgressReadsReplyOnlyInThread(t *testing.T) {
	start, end := todoEvidenceWindow()
	m := todoEvidenceMessage("om_one", "请验收导出")
	m.ThreadID = "omt_one"
	e, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}})
	if err != nil {
		t.Fatal(err)
	}
	reply := todoEvidenceMessage("om_reply", "已验收完")
	reply.ThreadID = m.ThreadID
	reply.ParentID = m.MessageID
	reply.CreateTime = strconv.FormatInt(end.Add(time.Second).UnixMilli(), 10)
	a := &abeeTodoAgentFake{reply: `{"schema_version":"1","decision":"closed","progress_message_id":"om_reply","evidence_quote":"已验收完","reason":"负责人明确完成"}`}
	err = RequireAbeeTodoLatestProgress(context.Background(), repo.AbeeTodoItem{ChatID: m.ChatID, SourceMessageID: m.MessageID, SourceVersion: e.Sources[0].Version, AssigneeOpenID: m.Sender.ID}, e, todoProgressThreadReader{thread: []larkopenapi.ChatMessage{reply}}, a, func() time.Time { return end.Add(time.Minute) })
	var gate *abeeTodoProgressGateError
	if !errors.As(err, &gate) || gate.Code != "PROGRESS_REPORTED_COMPLETE" {
		t.Fatalf("thread-only closure missed: %v", err)
	}
}

func TestTodoLatestProgressIncludesSameWindowReassignment(t *testing.T) {
	start, end := todoEvidenceWindow()
	m := todoEvidenceMessage("om_original", "请甲验收需求")
	e, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: m.ChatID, WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}})
	if err != nil {
		t.Fatal(err)
	}
	reply := todoEvidenceMessage("om_correction", "这项改由乙验收")
	reply.ParentID = m.MessageID
	reply.RootID = m.MessageID
	reply.CreateTime = strconv.FormatInt(end.Add(-time.Minute).UnixMilli(), 10)
	agent := &abeeTodoAgentFake{reply: `{"schema_version":"1","decision":"changed","progress_message_id":"om_correction","evidence_quote":"这项改由乙验收","reason":"原委派人同话题明确变更验收人"}`}
	err = RequireAbeeTodoLatestProgress(context.Background(), repo.AbeeTodoItem{ChatID: m.ChatID, SourceMessageID: m.MessageID, SourceVersion: e.Sources[0].Version, AssigneeOpenID: "ou_first"}, e, todoProgressReader{messages: []larkopenapi.ChatMessage{reply}}, agent, func() time.Time { return end.Add(time.Minute) })
	var gate *abeeTodoProgressGateError
	if !errors.As(err, &gate) || gate.Code != "PROGRESS_ASSIGNMENT_CHANGED" {
		t.Fatalf("same-window correction ignored: %v", err)
	}
}

func TestSharedTodoProgressDoesNotTreatOneOwnerAsAllDone(t *testing.T) {
	start, end := todoEvidenceWindow()
	m := todoEvidenceMessage("om_one", "请两人共同验收")
	ev, e := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}})
	if e != nil {
		t.Fatal(e)
	}
	item := repo.AbeeTodoItem{ID: "shared", ChatID: "oc_group", SourceMessageID: m.MessageID, SourceVersion: ev.Sources[0].Version, AssigneeOpenID: "ou_a", AssigneeOpenIDs: repo.AbeeTodoOwners{"ou_a", "ou_b"}, Summary: "共同验收"}
	a := todoEvidenceMessage("om_a", "我已完成验收")
	a.Sender.ID = "ou_a"
	a.ParentID = m.MessageID
	a.RootID = m.MessageID
	a.CreateTime = strconv.FormatInt(end.Add(time.Second).UnixMilli(), 10)
	b := a
	b.MessageID = "om_b"
	b.Sender.ID = "ou_b"
	for _, full := range []bool{false, true} {
		proof := `[{"message_id":"om_a","quote":"我已完成验收"}]`
		if full {
			proof = `[{"message_id":"om_a","quote":"我已完成验收"},{"message_id":"om_b","quote":"我已完成验收"}]`
		}
		agent := &abeeTodoAgentFake{reply: `{"schema_version":"1","decision":"closed","closure_kind":"completed","owner_completions":` + proof + `,"progress_message_id":"om_a","evidence_quote":"我已完成验收","reason":"完成声明"}`}
		err := RequireAbeeTodoLatestProgress(context.Background(), item, ev, todoProgressReader{messages: []larkopenapi.ChatMessage{a, b}}, agent, func() time.Time { return end.Add(time.Minute) })
		var gate *abeeTodoProgressGateError
		if !full && err != nil {
			t.Fatalf("partial completion blocked remaining work: %v", err)
		}
		if full && (!errors.As(err, &gate) || gate.Code != "PROGRESS_REPORTED_COMPLETE") {
			t.Fatalf("full completion not verified: %v", err)
		}
	}
}

// The exact example supplied to the model must round-trip through the actual
// receipt gate. A numeric version in the example previously caused valid active
// replies to be rejected on every attempt although all assignment fields held.
func TestTodoProgressPublishedExampleRoundTrips(t *testing.T) {
	start, end := todoEvidenceWindow()
	m := todoEvidenceMessage("om_one", "我来整理文案说明")
	e, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}})
	if err != nil {
		t.Fatal(err)
	}
	item := repo.AbeeTodoItem{ChatID: "oc_group", SourceMessageID: m.MessageID, SourceVersion: e.Sources[0].Version, AssigneeOpenID: m.Sender.ID, Summary: "整理文案说明"}
	reply := todoEvidenceMessage("om_reply", "好的，筛选不在这次范围")
	reply.ParentID = m.MessageID
	reply.RootID = m.MessageID
	reply.CreateTime = strconv.FormatInt(end.Add(5*time.Second).UnixMilli(), 10)
	reader := todoProgressReader{messages: []larkopenapi.ChatMessage{reply}}
	a := &abeeTodoAgentFake{reply: `{"schema_version":"1","decision":"active","reason":"仍需执行"}`}
	clock := func() time.Time { return end.Add(time.Minute) }
	if err = RequireAbeeTodoLatestProgress(context.Background(), item, e, reader, a, clock); err != nil {
		t.Fatal(err)
	}
	a.reply = a.input.OutputExample
	if a.reply == "" {
		t.Fatal("missing final example")
	}
	if err = RequireAbeeTodoLatestProgress(context.Background(), item, e, reader, a, clock); err != nil {
		t.Fatalf("published model example rejected: %v", err)
	}
}
