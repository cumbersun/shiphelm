package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/alicebob/miniredis/v2"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"strings"
	"testing"
	"time"
)

type dailyScopeCache struct{ values map[string]string }

func (c *dailyScopeCache) GetCtx(_ context.Context, key string) (string, error) {
	return c.values[key], nil
}
func (c *dailyScopeCache) SetexCtx(_ context.Context, key, value string, _ int) error {
	c.values[key] = value
	return nil
}
func (c *dailyScopeCache) DelCtx(_ context.Context, keys ...string) (int, error) {
	for _, key := range keys {
		delete(c.values, key)
	}
	return len(keys), nil
}
func TestDailyHistoryTaskScope(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	cache := &dailyScopeCache{values: map[string]string{}}
	scope := abeeDailyReadScope{UserID: "creator", Environment: "test", AppID: "app", ChatID: "bound-group", Before: now, ExpiresAt: now.Add(time.Minute)}
	data, _ := json.Marshal(scope)
	cache.values[dailyReadScopeKey("turn")] = string(data)
	cards := &dailyReadStore{rows: []repo.AbeeDailyPublishedCard{
		{WindowEnd: now, Content: `{"elements":[{"tag":"div","text":{"content":"old topic"}}]}`},
		{WindowEnd: now.Add(time.Minute), Content: `{"elements":[{"tag":"div","text":{"content":"future topic"}}]}`},
	}}
	rows, err := readDailySummariesForTask(context.Background(), cache, cards, "creator", "turn", "test", "app", "2026-10-01", "2026-10-10", now, nil)
	if err != nil || len(rows) != 1 || cards.chatID != "bound-group" {
		t.Fatalf("rows=%v err=%v group=%s", rows, err, cards.chatID)
	}
	for _, tc := range []struct {
		user, turn, env, app string
		at                   time.Time
	}{
		{"other", "turn", "test", "app", now}, {"creator", "unknown", "test", "app", now},
		{"creator", "turn", "prod", "app", now}, {"creator", "turn", "test", "other", now},
		{"creator", "turn", "test", "app", now.Add(time.Minute)},
	} {
		cards.chatID = ""
		_, err := readDailySummariesForTask(context.Background(), cache, cards, tc.user, tc.turn, tc.env, tc.app, "2026-10-01", "2026-10-10", tc.at, nil)
		if !errors.Is(err, ErrAbeeDailyReadForbidden) || cards.chatID != "" {
			t.Fatalf("unauthorized read: %v %s", err, cards.chatID)
		}
	}
}

func TestDailyHistoryScopeExpiresAndCleansUpAcrossClients(t *testing.T) {
	server := miniredis.RunT(t)
	writer := redis.New(server.Addr())
	reader := redis.New(server.Addr())
	scope := abeeDailyReadScope{UserID: "creator", Environment: "test", AppID: "app", ChatID: "bound-group", Before: time.Now()}
	cleanup, err := registerDailyReadScope(context.Background(), writer, "turn", scope, 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	cards := &dailyReadStore{}
	if _, err = readDailySummariesForTask(context.Background(), reader, cards, "creator", "turn", "test", "app", "2026-10-01", "2026-10-10", time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	cleanup()
	if _, err = readDailySummariesForTask(context.Background(), reader, cards, "creator", "turn", "test", "app", "2026-10-01", "2026-10-10", time.Now(), nil); !errors.Is(err, ErrAbeeDailyReadForbidden) {
		t.Fatalf("scope survived cleanup: %v", err)
	}
	cleanup, err = registerDailyReadScope(context.Background(), writer, "turn2", scope, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	server.FastForward(time.Minute)
	if _, err = readDailySummariesForTask(context.Background(), reader, cards, "creator", "turn2", "test", "app", "2026-10-01", "2026-10-10", time.Now(), nil); !errors.Is(err, ErrAbeeDailyReadForbidden) {
		t.Fatalf("scope survived Redis expiry: %v", err)
	}
}

type dailyScopeAsker func(context.Context, larkabee.AskInput) (string, []map[string]any, error)

func (f dailyScopeAsker) AskWithSnapshot(ctx context.Context, input larkabee.AskInput) (string, []map[string]any, error) {
	return f(ctx, input)
}

func TestDailyProcessorHistoryAvailableDuringGenerationAndRevokedAfter(t *testing.T) {
	start := time.Date(2026, 10, 10, 0, 0, 0, 0, abeeDailyZone)
	server := miniredis.RunT(t)
	cache := redis.New(server.Addr())
	message := larkopenapi.ChatMessage{MessageID: "om_new", ChatID: "oc_1", CreateTime: fmt.Sprint(start.Add(time.Minute).UnixMilli())}
	message.Sender.ID, message.Sender.SenderType, message.Body.Content = "ou_user", "user", `{"text":"昨天说的导出回归，今天已通过，周五发布。"}`
	cards := &dailyReadStore{rows: []repo.AbeeDailyPublishedCard{{WindowEnd: start, Content: `{"elements":[{"tag":"div","text":{"content":"导出尚未验收"}}]}`}}}
	var turnID string
	reads := 0
	asker := dailyScopeAsker(func(ctx context.Context, input larkabee.AskInput) (string, []map[string]any, error) {
		if strings.Contains(input.Prompt, `"mode":"discover_codrive_references"`) {
			return `{"schema_version":"1","references":[]}`, nil, nil
		}
		turnID = larkabee.TurnContextFrom(ctx).TurnID
		rows, err := readDailySummariesForTask(ctx, cache, cards, input.UserID, turnID, "test", "app-1", "2026-10-09", "2026-10-10", time.Now(), nil)
		if err != nil || len(rows) != 1 || cards.chatID != "oc_1" {
			t.Fatalf("history not available during generation: %v %v", rows, err)
		}
		reads++
		return "", []map[string]any{
			{"type": "ai", "tool_calls": []any{map[string]any{"id": "summary-submit", "name": abeeDailySubmitToolName, "args": map[string]any{"decision": "publish", "markdown": "**导出回归已通过**：周五发布。"}}}},
			{"type": "tool", "tool_call_id": "summary-submit", "content": `{"ok":true,"status":"succeeded","result":{"accepted":true},"error":null}`},
		}, larkabee.ErrEmptyAbeeReply
	})
	jobs := &dailyProcessorJobsFake{}
	sender := &dailyProcessorSenderFake{messageID: "om_card"}
	processor := &abeeDailySummaryProcessor{
		threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}}, objectLinkContext: &svc.ServiceContext{Redis: cache}, environment: "test", appID: "app-1", jobs: jobs, intents: &dailyProcessorIntentFake{}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_1"}}, chatWindowItems: func(from, to time.Time) []larkopenapi.ChatMessage {
			if !start.Add(time.Minute).Before(from) && start.Add(time.Minute).Before(to) {
				return []larkopenapi.ChatMessage{message}
			}
			return nil
		}}, summary: asker, sender: sender, issuer: larkabee.SessionIssuerFunc(func(context.Context, larkabee.UserIdentity) (string, error) { return "session", nil })}
	job := repo.AbeeDailySummaryJob{ID: "job", Environment: "test", AppID: "app-1", ChatID: "oc_1", LocalDate: start, RunKind: "debug", WindowStart: start, WindowEnd: start.Add(5 * time.Minute), AttemptCount: 1}
	if err := processor.processOne(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if reads != 1 || sender.calls != 1 || len(jobs.sentSnapshot) == 0 {
		t.Fatalf("missing publication: reads=%d sends=%d", reads, sender.calls)
	}
	if _, err := readDailySummariesForTask(context.Background(), cache, cards, "creator-id", turnID, "test", "app-1", "2026-10-09", "2026-10-10", time.Now(), nil); !errors.Is(err, ErrAbeeDailyReadForbidden) {
		t.Fatalf("scope remained usable after publication: %v", err)
	}
}
