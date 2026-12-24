package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

// QC oracle: an out-of-window topic returned by seconds rounding must not
// become a dependency of a healthy current window. Only the HTTP dependency
// and membership index are simulated; the SDK pagination and collectors run.
type qcBoundaryHTTPHistory struct{ *larkopenapi.Client }

func (qcBoundaryHTTPHistory) ListChats(context.Context) ([]larkopenapi.ChatSummary, error) {
	return []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, nil
}

func TestQCAdversarialEditedRootStillCollectsCurrentHumanReply(t *testing.T) {
	start := time.Date(2026, 10, 28, 23, 50, 0, 0, abeeDailyZone)
	end := start.Add(10 * time.Minute)
	healthy := todoEvidenceMessage("om_healthy", "我提交独立健康报告")
	healthy.ChatID, healthy.CreateTime = "oc_group", millis(start.Add(time.Minute).UnixMilli())
	edited := todoEvidenceMessage("om_changed", "新版本：截止改为周五，不能假装这是原窗内容")
	edited.ChatID, edited.ThreadID = "oc_group", "omt_changed"
	edited.CreateTime, edited.UpdateTime = millis(start.Add(2*time.Minute).UnixMilli()), millis(end.Add(time.Minute).UnixMilli())
	for _, ordinary := range []bool{false, true} {
		t.Run(fmt.Sprintf("ordinary=%t", ordinary), func(t *testing.T) {
			reply := todoEvidenceMessage("om_reply", "我独立提交此话题的验收记录")
			reply.ChatID, reply.ThreadID, reply.CreateTime = "oc_group", edited.ThreadID, millis(start.Add(3*time.Minute).UnixMilli())
			reader := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{healthy, edited}, threadItems: map[string][]larkopenapi.ChatMessage{edited.ThreadID: {edited, reply}}}
			job := repo.AbeeDailySummaryJob{Environment: "test", AppID: "local-qc", ChatID: "oc_group", RunKind: "daily", WindowStart: start, WindowEnd: end, MembershipJoinedAt: &start, MembershipGeneration: 3}
			var got AbeeDailyCollection
			var err error
			if ordinary {
				job.GroupScope = "unbound"
				got, err = CollectAbeeOrdinaryDailyJobMessages(context.Background(), reader, &ordinaryCollectionIndexFake{qualified: true}, job, 5*time.Minute)
			} else {
				got, err = CollectAbeeDailyJobMessages(context.Background(), reader, &abeeDailyThreadIndexFake{ready: true}, job)
			}
			if err != nil || len(got.Messages) != 2 || len(got.Warnings) != 1 {
				t.Fatalf("later root edit erased current human reply or became false old-version evidence: %+v err=%v", got, err)
			}
			for _, m := range got.Messages {
				if m.MessageID == edited.MessageID {
					t.Fatal("post-window root version was used as original window evidence")
				}
			}
			reader.threadError = errors.New("current topic may contain unread human replies")
			if partial, e := collectAbeeDailyMessagesWithEditIsolation(context.Background(), reader, job.ChatID, start, end, nil); e == nil || len(partial.Messages) != 0 {
				t.Fatal("incomplete current topic was falsely declared complete")
			}
			reader.threadError = nil
			reader.threadItems = map[string][]larkopenapi.ChatMessage{"omt_changed": {edited}}
			got, err = collectAbeeDailyMessagesWithEditIsolation(context.Background(), reader, job.ChatID, end, end.Add(10*time.Minute), nil)
			if err != nil || len(got.Messages) != 1 || got.Messages[0].MessageID != edited.MessageID || len(got.Warnings) != 0 {
				t.Fatalf("next window lost the actual edited version: %+v err=%v", got, err)
			}
		})
	}
}

func TestQCAdversarialRoundedFutureTopicCannotBlockCurrentWindow(t *testing.T) {
	for _, hour := range []int{11, 23} {
		for _, route := range []string{"requirement", "ordinary", "todo"} {
			t.Run(fmt.Sprintf("hour%d/%s", hour, route), func(t *testing.T) {
				start := time.Date(2026, 10, 28, hour, 50, 0, 569000000, abeeDailyZone)
				end := start.Truncate(time.Second).Add(10 * time.Minute)
				msg := func(id string, at time.Time) larkopenapi.ChatMessage {
					m := todoEvidenceMessage(id, "我提交独立健康报告")
					m.ChatID, m.MsgType, m.CreateTime = "oc_group", "text", millis(at.UnixMilli())
					return m
				}
				current := msg("om_current", start.Add(time.Minute))
				future := msg("om_future", end.Add(755*time.Millisecond))
				future.ThreadID = "omt_future"
				var futureReads atomic.Int32
				var failFuture atomic.Bool
				failFuture.Store(true)
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
						fmt.Fprint(w, `{"code":0,"tenant_access_token":"local-qc-token","expire":7200}`)
						return
					}
					if r.URL.Path == "/open-apis/bot/v3/info" {
						if r.Method != http.MethodGet {
							t.Errorf("unexpected bot info method: %s", r.Method)
						}
						fmt.Fprint(w, `{"code":0,"bot":{"open_id":"ou_local_qc_bot"}}`)
						return
					}
					q := r.URL.Query()
					if q.Get("container_id_type") == "thread" {
						futureReads.Add(1)
						if failFuture.Load() {
							fmt.Fprint(w, `{"code":99991672,"msg":"future topic unavailable"}`)
						} else {
							_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"items": []larkopenapi.ChatMessage{future}, "has_more": false}})
						}
						return
					}
					from, e1 := strconv.ParseInt(q.Get("start_time"), 10, 64)
					to, e2 := strconv.ParseInt(q.Get("end_time"), 10, 64)
					if e1 != nil || e2 != nil || from >= to {
						t.Errorf("unexpected seconds range: %v", q)
					}
					var matches []larkopenapi.ChatMessage
					for _, m := range []larkopenapi.ChatMessage{current, future} {
						at, _ := parseAbeeMessageTime(m.CreateTime)
						if at.Unix() >= from && at.Unix() <= to {
							matches = append(matches, m)
						}
					}
					data := map[string]any{"items": matches, "has_more": true, "page_token": "page2"}
					if q.Get("page_token") == "page2" {
						// A repeated item across complete pages must not create a
						// second source or turn an unrelated future error fatal.
						if len(matches) > 1 {
							matches = matches[:1]
						}
						data = map[string]any{"items": matches, "has_more": false}
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": data})
				}))
				defer server.Close()
				reader := qcBoundaryHTTPHistory{larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: server.URL, AppID: "local-qc", AppSecret: "local-qc", TimeoutSeconds: 2})}
				collect := func(from, to time.Time) ([]string, error) {
					job := repo.AbeeDailySummaryJob{Environment: "test", AppID: "local-qc", ChatID: "oc_group", RunKind: "debug", DebugRunID: "qc-boundary", WindowStart: from, WindowEnd: to, MembershipJoinedAt: &start, MembershipGeneration: 3}
					var ids []string
					var err error
					if route == "todo" {
						in := AbeeTodoWindowCollectionInput{Environment: "test", AppID: "local-qc", Group: AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}, WindowStart: from, WindowEnd: to, CoverageComplete: true, MembershipMaxAge: 5 * time.Minute}
						var got AbeeTodoEvidence
						got, err = CollectAbeeTodoWindowEvidence(context.Background(), reader, abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, in, func() time.Time { return to.Add(time.Minute) })
						if err == nil && len(got.Sources) > 0 && got.BotOpenID != "ou_local_qc_bot" {
							t.Errorf("expected bound bot open_id ou_local_qc_bot, got %q", got.BotOpenID)
						}
						for _, m := range got.Sources {
							ids = append(ids, m.Handle)
						}
					} else {
						var got AbeeDailyCollection
						if route == "ordinary" {
							job.GroupScope = "unbound"
							got, err = CollectAbeeOrdinaryDailyJobMessages(context.Background(), reader, &ordinaryCollectionIndexFake{qualified: true}, job, 5*time.Minute)
						} else {
							got, err = CollectAbeeDailyJobMessages(context.Background(), reader, &abeeDailyThreadIndexFake{ready: true}, job)
						}
						for _, m := range got.Messages {
							ids = append(ids, m.MessageID)
						}
					}
					return ids, err
				}
				ids, err := collect(start, end)
				if err != nil || len(ids) != 1 || ids[0] != "om_current" || futureReads.Load() != 0 {
					t.Fatalf("healthy current window acquired an unrelated future dependency: sources=%v future_reads=%d err=%v", ids, futureReads.Load(), err)
				}
				failFuture.Store(false)
				ids, err = collect(end, end.Add(10*time.Minute))
				if err != nil || len(ids) != 1 || ids[0] != "om_future" || futureReads.Load() != 1 {
					t.Fatalf("next window lost its legitimate topic or duplicated overlapping pages: sources=%v future_reads=%d err=%v", ids, futureReads.Load(), err)
				}
			})
		}
	}
}

func TestQCAdversarialIncompletePagesDoNotAdvanceAndNextCallRecovers(t *testing.T) {
	for _, failure := range []string{"second-page-error", "repeated-cursor"} {
		t.Run(failure, func(t *testing.T) {
			start := time.Date(2026, 10, 28, 23, 50, 0, 0, abeeDailyZone)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
					fmt.Fprint(w, `{"code":0,"tenant_access_token":"local-qc-token","expire":7200}`)
					return
				}
				q := r.URL.Query()
				from, _ := strconv.ParseInt(q.Get("start_time"), 10, 64)
				if from == start.Unix() && q.Get("page_token") == "page2" {
					if failure == "second-page-error" {
						fmt.Fprint(w, `{"code":99991672,"msg":"second page denied"}`)
					} else {
						fmt.Fprint(w, `{"code":0,"data":{"items":[],"has_more":true,"page_token":"page2"}}`)
					}
					return
				}
				m := todoEvidenceMessage("om_partial", "我提交当前报告")
				if from != start.Unix() {
					m.MessageID = "om_healthy_next"
				}
				m.ChatID, m.CreateTime = "oc_group", millis(time.Unix(from, 0).Add(time.Minute).UnixMilli())
				data := map[string]any{"items": []larkopenapi.ChatMessage{m}, "has_more": true, "page_token": "page2"}
				if q.Get("page_token") == "page2" {
					data["has_more"] = false
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": data})
			}))
			defer server.Close()
			reader := qcBoundaryHTTPHistory{larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: server.URL, AppID: "local-qc", AppSecret: "local-qc", TimeoutSeconds: 2})}
			job := repo.AbeeDailySummaryJob{Environment: "test", AppID: "local-qc", ChatID: "oc_group", RunKind: "daily", WindowStart: start, WindowEnd: start.Add(10 * time.Minute)}
			failed := &abeeDailyThreadIndexFake{ready: true}
			got, err := CollectAbeeDailyJobMessages(context.Background(), reader, failed, job)
			if err == nil || len(got.Messages) != 0 || failed.marked || len(failed.remembered) != 0 {
				t.Fatalf("partial pages were promoted to a complete window: %+v index=%+v err=%v", got, failed, err)
			}
			job.WindowStart, job.WindowEnd = job.WindowEnd, job.WindowEnd.Add(10*time.Minute)
			healthy := &abeeDailyThreadIndexFake{ready: true}
			got, err = CollectAbeeDailyJobMessages(context.Background(), reader, healthy, job)
			if err != nil || len(got.Messages) != 1 || got.Messages[0].MessageID != "om_healthy_next" || !healthy.marked {
				t.Fatalf("failed client request poisoned independent next window: %+v index=%+v err=%v", got, healthy, err)
			}
		})
	}
}
