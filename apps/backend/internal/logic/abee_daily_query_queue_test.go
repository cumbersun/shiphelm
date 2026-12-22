package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"github.com/alicebob/miniredis/v2"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

type directoryAPIFake struct {
	source                             larkopenapi.ChatMessage
	remote                             []larkopenapi.ChatMessage
	members                            []string
	posts                              int
	uuid, body                         string
	lostResponse, historyError, panics bool
}

func (f *directoryAPIFake) GetMessageContents(ctx context.Context, _ string) ([]larkopenapi.ChatMessage, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if f.panics {
		panic("dependency failure")
	}
	return []larkopenapi.ChatMessage{f.source}, nil
}
func (f *directoryAPIFake) ListChatMemberOpenIDs(context.Context, string) ([]string, error) {
	return f.members, nil
}
func (f *directoryAPIFake) ListChatMessages(context.Context, string, time.Time, time.Time) ([]larkopenapi.ChatMessage, error) {
	if f.historyError {
		return nil, errors.New("unavailable")
	}
	return f.remote, nil
}
func (f *directoryAPIFake) ListThreadMessages(context.Context, string) ([]larkopenapi.ChatMessage, error) {
	return f.ListChatMessages(context.Background(), "", time.Time{}, time.Time{})
}
func (f *directoryAPIFake) ReplyMessageWithUUID(_ context.Context, message, kind, body, id string) (string, error) {
	f.posts++
	if f.uuid != "" && (f.uuid != id || f.body != body) {
		return "", errors.New("response changed across retries")
	}
	f.uuid, f.body = id, body
	m := larkopenapi.ChatMessage{MessageID: "om_reply", ChatID: f.source.ChatID, ParentID: message, MsgType: kind}
	m.CreateTime = fmt.Sprint(time.Now().UnixMilli())
	m.Sender.ID = "app"
	m.Sender.SenderType = "app"
	m.Body.Content = body
	f.remote = []larkopenapi.ChatMessage{m}
	if f.lostResponse {
		return "", errors.New("accepted but response lost")
	}
	return m.MessageID, nil
}

type directoryCardsFake struct{ calls int }

func (f *directoryCardsFake) RecentPublishedCards(_ context.Context, env, app, chat string, n int) ([]repo.AbeeDailyPublishedCard, error) {
	f.calls++
	if env != "test" || app != "app" || chat != "oc_group" || n != 10 {
		return nil, errors.New("wrong scope")
	}
	at := time.Now()
	return []repo.AbeeDailyPublishedCard{{MessageID: "om_card", SentAt: &at, Content: `{"header":{"title":{"content":"完整原卡标题"}}}`}}, nil
}
func (*directoryCardsFake) ProcessingOutcomes(context.Context, string, string, string, string, string, time.Time, *repo.AbeeDailyTimeRange) ([]repo.AbeeDailyProcessingOutcome, error) {
	return nil, nil
}

func directoryFixture(t *testing.T) (*dailyDirectoryQueue, *directoryAPIFake, *miniredis.Miniredis, *time.Time) {
	t.Helper()
	server := miniredis.RunT(t)
	now := time.Now()
	m := dailyRefMessage("om_question", "ou_actor", `{"text":"@_user_1 最近10条群内总结记录列出来给我。"}`)
	m.ChatID = "oc_group"
	m.MsgType = "text"
	m.CreateTime = fmt.Sprint(now.UnixMilli())
	api := &directoryAPIFake{source: m, members: []string{"ou_actor"}}
	q := &dailyDirectoryQueue{store: &dailyDirectoryRedisStore{cache: redis.New(server.Addr()), prefix: "test:{directory}:"}, api: api, resolver: dailyVerifyResolverFunc(func(context.Context, string) (larkabee.UserIdentity, error) {
		return larkabee.UserIdentity{UserID: "actor-platform"}, nil
	}), cards: &directoryCardsFake{}, env: "test", app: "app", now: func() time.Time { return now }}
	return q, api, server, &now
}
func claimDirectory(t *testing.T, q *dailyDirectoryQueue) dailyDirectoryRequest {
	t.Helper()
	rows, e := q.store.Claim(context.Background(), q.now())
	if e != nil || len(rows) != 1 {
		t.Fatalf("claims=%d err=%v", len(rows), e)
	}
	return rows[0]
}

func TestDailyDirectoryWholeQuestionReadOnlyBoundary(t *testing.T) {
	for _, s := range []string{"最近10条群内总结记录列出来给我。", "最近几条群总结呢？发了还是没发？啥原因没有？", "最近20张本群日报目录"} {
		if _, ok := parseDailyDirectoryQuestion(s); !ok {
			t.Fatalf("read intent rejected: %s", s)
		}
	}
	for _, s := range []string{"最近5张群总结", "最近30条群总结", "最近0条群总结", "最近10条群总结并创建任务", "把最近10条群总结删除", "原样回放今天03:20–03:30两张", "最近10条群总结全文", "帮我查询最近10条别的群总结", "最近10条群总结，然后更新需求"} {
		if _, ok := parseDailyDirectoryQuestion(s); ok {
			t.Fatalf("unsafe/unsupported request accepted: %s", s)
		}
	}
}

func TestDailyDirectoryAcceptedRequestSurvivesStoreAndWorkerReconstruction(t *testing.T) {
	q, api, server, now := directoryFixture(t)
	if handled, e := q.Accept(context.Background(), "om_question", "oc_group", "ou_actor", "最近10条群内总结记录列出来给我。"); !handled || e != nil {
		t.Fatal(e)
	}
	// Process disappeared before any execution. A different client/worker can
	// claim the durable request without receiving a new human message.
	q.store = &dailyDirectoryRedisStore{cache: redis.New(server.Addr()), prefix: "test:{directory}:"}
	*now = now.Add(time.Second)
	q.process(context.Background(), claimDirectory(t, q))
	if api.posts != 1 || !strings.Contains(api.body, "完整原卡标题") || !strings.Contains(api.body, "目录不代替全文") {
		t.Fatal("accepted read did not complete after restart")
	}
	if h, e := q.Accept(context.Background(), "om_question", "oc_group", "ou_actor", "最近10条群内总结记录列出来给我。"); !h || e != nil {
		t.Fatal(e)
	}
	if rows, e := q.store.Claim(context.Background(), q.now().Add(time.Minute)); e != nil || len(rows) != 0 {
		t.Fatal("duplicate accepted event recreated completed request")
	}
}

func TestDailyDirectoryLostReplyResponseReconcilesBeforeAnyRetry(t *testing.T) {
	q, api, server, now := directoryFixture(t)
	api.lostResponse = true
	_, _ = q.Accept(context.Background(), "om_question", "oc_group", "ou_actor", "最近10条群内总结记录列出来给我。")
	q.process(context.Background(), claimDirectory(t, q))
	if api.posts != 1 {
		t.Fatal("first send missing")
	}
	q.store = &dailyDirectoryRedisStore{cache: redis.New(server.Addr()), prefix: "test:{directory}:"}
	*now = now.Add(6 * time.Second)
	api.historyError = true
	q.process(context.Background(), claimDirectory(t, q))
	if api.posts != 1 {
		t.Fatal("unavailable history caused blind resend")
	}
	*now = now.Add(6 * time.Second)
	api.historyError = false
	q.process(context.Background(), claimDirectory(t, q))
	if api.posts != 1 || q.cards.(*directoryCardsFake).calls != 1 {
		t.Fatal("remote receipt not reconciled or frozen content recomputed")
	}
	if rows, e := q.store.Claim(context.Background(), q.now().Add(time.Minute)); e != nil || len(rows) != 0 {
		t.Fatal("receipt not persisted")
	}
}

func TestDailyDirectoryRevocationAndCancellationNeverBecomeModelOrWriteReplay(t *testing.T) {
	for _, mode := range []string{"left", "different actor", "other group", "deleted", "edited to write", "expired", "cancelled", "panic"} {
		t.Run(mode, func(t *testing.T) {
			q, api, _, now := directoryFixture(t)
			_, _ = q.Accept(context.Background(), "om_question", "oc_group", "ou_actor", "最近10条群内总结记录列出来给我。")
			ctx := context.Background()
			switch mode {
			case "left":
				api.members = nil
			case "different actor":
				api.source.Sender.ID = "other"
			case "other group":
				api.source.ChatID = "other"
			case "deleted":
				api.source.Deleted = true
			case "edited to write":
				api.source.Body.Content = `{"text":"最近10条群总结并新建任务"}`
			case "expired":
				api.source.CreateTime = fmt.Sprint(now.Add(-time.Hour).UnixMilli())
			case "cancelled":
				c, cancel := context.WithCancel(ctx)
				cancel()
				ctx = c
			case "panic":
				api.panics = true
			}
			q.process(ctx, claimDirectory(t, q))
			if api.posts != 0 || q.cards.(*directoryCardsFake).calls != 0 {
				t.Fatal("unauthorized/cancelled request reached publication or send")
			}
			if mode == "cancelled" || mode == "panic" {
				api.panics = false
				*now = now.Add(6 * time.Second)
				q.process(context.Background(), claimDirectory(t, q))
				if api.posts != 1 {
					t.Fatal("dependency failure lost durable request")
				}
			}
		})
	}
}

func TestDailyDirectoryRedisCASAndCapacity(t *testing.T) {
	q, _, _, now := directoryFixture(t)
	ctx := context.Background()
	_, _ = q.Accept(ctx, "om_question", "oc_group", "ou_actor", "最近10条群内总结记录列出来给我。")
	old := claimDirectory(t, q)
	*now = now.Add(31 * time.Second)
	newer := claimDirectory(t, q)
	if old.Claim == newer.Claim {
		t.Fatal("claim not fenced")
	}
	if q.store.Save(ctx, old, q.now(), true) == nil {
		t.Fatal("old process overwrote current claim")
	}
	if e := q.store.Save(ctx, newer, q.now(), true); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 128; i++ {
		if _, e := q.store.Accept(ctx, dailyDirectoryRequest{MessageID: fmt.Sprint(i), ChatID: fmt.Sprint(i), Actor: "actor", ExpiresAt: now.Add(time.Minute)}); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := q.store.Accept(ctx, dailyDirectoryRequest{MessageID: "overflow"}); e == nil {
		t.Fatal("unbounded accepted queue")
	}
	rows, e := q.store.Claim(ctx, q.now())
	if e != nil || len(rows) != 4 {
		t.Fatal("claim batch not bounded", e)
	}
}

func TestDailyDirectoryOneActorCannotFillOtherGroupsCapacity(t *testing.T) {
	q, _, _, _ := directoryFixture(t)
	ctx := context.Background()
	for i := 0; i < 8; i++ {
		if _, e := q.Accept(ctx, fmt.Sprint(i), "oc_group", "actor", "最近10条群总结目录"); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := q.Accept(ctx, "overflow", "oc_group", "actor", "最近10条群总结目录"); e == nil {
		t.Fatal("one actor bypassed per-conversation pending bound")
	}
	if _, e := q.Accept(ctx, "other", "oc_other", "other", "最近10条群总结目录"); e != nil {
		t.Fatal("healthy independent group blocked", e)
	}
}

func TestDailyDirectoryCorruptReceiptDoesNotBlockHealthyClaims(t *testing.T) {
	q, _, server, now := directoryFixture(t)
	ctx := context.Background()
	server.HSet("test:{directory}:jobs", "poison", "broken JSON")
	server.ZAdd("test:{directory}:due", float64(now.UnixMilli()), "poison")
	_, e := q.Accept(ctx, "om_question", "oc_group", "ou_actor", "最近10条群内总结记录列出来给我。")
	if e != nil {
		t.Fatal(e)
	}
	rows, e := q.store.Claim(ctx, q.now())
	if e != nil || len(rows) != 1 || rows[0].MessageID != "om_question" {
		t.Fatal("one invalid receipt blocked healthy request", e)
	}
	if server.HGet("test:{directory}:quarantined", "poison") != "broken JSON" {
		t.Fatal("invalid receipt history discarded")
	}
}

func TestDailyDirectoryFreshPostUsesActualQuestionAndRejectsAttachments(t *testing.T) {
	m := larkopenapi.ChatMessage{MsgType: "post"}
	m.Body.Content = `{"content":[[{"tag":"at","user_id":"bot"},{"tag":"text","text":"最近10条群总结目录"}]]}`
	if _, ok := parseDailyDirectoryQuestion(dailyDirectorySourceText(m)); !ok {
		t.Fatal("bare Lark post question not recognized")
	}
	var body map[string]any
	_ = json.Unmarshal([]byte(m.Body.Content), &body)
	m.Body.Content = `{"content":[[{"tag":"img","image_key":"secret"},{"tag":"text","text":"最近10条群总结目录"}]]}`
	if dailyDirectorySourceText(m) != "" {
		t.Fatal("attached source reused as text-only read")
	}
}

func TestDailyDirectoryReceiptRequiresExactMentionAndUnchangedRemote(t *testing.T) {
	for _, mode := range []string{"mention normalized", "metadata updated unchanged", "changed body", "old", "ambiguous"} {
		t.Run(mode, func(t *testing.T) {
			q, api, _, now := directoryFixture(t)
			r := dailyDirectoryRequest{MessageID: "om_question", ChatID: "oc_group", Actor: "ou_actor", Response: "冻结目录", SendingAt: *now}
			m := larkopenapi.ChatMessage{MessageID: "om_reply", ChatID: r.ChatID, ParentID: r.MessageID, MsgType: "text", CreateTime: fmt.Sprint(now.UnixMilli())}
			m.Sender.SenderType = "app"
			m.Sender.ID = q.app
			m.Body.Content = `{"text":"冻结目录\n@_user_1"}`
			m.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_actor","name":"真实用户"}`)}
			switch mode {
			case "metadata updated unchanged":
				m.Updated = true
			case "changed body":
				m.Updated = true
				m.Body.Content = `{"text":"已改成其他内容\n@_user_1"}`
			case "old":
				m.CreateTime = fmt.Sprint(now.Add(-time.Hour).UnixMilli())
			}
			api.remote = []larkopenapi.ChatMessage{m}
			if mode == "ambiguous" {
				m.MessageID = "om_second"
				api.remote = append(api.remote, m)
			}
			found, err := q.findReceipt(context.Background(), r, api.source)
			if mode == "mention normalized" || mode == "metadata updated unchanged" {
				if err != nil || !found {
					t.Fatal("real Lark mention projection not reconciled", err)
				}
			} else if err == nil && found {
				t.Fatal("changed/old/ambiguous receipt treated as complete")
			}
		})
	}
}

func TestDailyDirectoryUnmappedActorGetsNoticeWithoutReadingOrChangingFrozenResult(t *testing.T) {
	for _, prepared := range []bool{false, true} {
		t.Run(fmt.Sprint(prepared), func(t *testing.T) {
			q, api, server, _ := directoryFixture(t)
			ctx := context.Background()
			q.resolver = dailyVerifyResolverFunc(func(context.Context, string) (larkabee.UserIdentity, error) {
				return larkabee.UserIdentity{}, larkabee.ErrLarkUserNotMapped
			})
			_, _ = q.Accept(ctx, "om_question", "oc_group", "ou_actor", "最近10条群内总结记录列出来给我。")
			r := claimDirectory(t, q)
			if prepared {
				r.Response = "previous frozen result"
				r.SendingAt = q.now()
			}
			q.process(ctx, r)
			if q.cards.(*directoryCardsFake).calls != 0 {
				t.Fatal("unmapped actor read published cards")
			}
			if prepared {
				if api.posts != 0 {
					t.Fatal("frozen response replaced by access notice under same UUID")
				}
			} else if api.posts != 1 || !strings.Contains(api.body, "未找到") {
				t.Fatal("mapping failure silently discarded query")
			}
			data, e := server.Get("test:{directory}:done:om_question")
			if e != nil {
				t.Fatal(e)
			}
			var receipt dailyDirectoryRequest
			if json.Unmarshal([]byte(data), &receipt) != nil {
				t.Fatal("terminal receipt missing")
			}
			if prepared && receipt.Response != "previous frozen result" {
				t.Fatal("unknown frozen body overwritten")
			}
		})
	}
}
