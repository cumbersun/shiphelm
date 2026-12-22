package logic

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/alicebob/miniredis/v2"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

func TestRequirementTypeNoticeCardUsesStoredChineseTypeAndMarkdownLink(t *testing.T) {
	card := requirementTypeNoticeCard(requirementTypeNoticeView{
		SpaceName: "Gate-RDJ", RequirementNo: "24910026", Title: "万象划转3.0侧改动适配",
		DetailURL: "https://example.test/board/req", LeadBusiness: "RDJ-交易/统一账户",
		CreatorName: "Luca-UTA-BE-RDJ", CreatorOpenID: "ou_luca", RequirementType: "资产/资金/账户/支付/法币",
	})
	var parsed struct {
		Elements []struct {
			Content  string `json:"content"`
			Elements []struct {
				Content string `json:"content"`
			} `json:"elements"`
			Text struct {
				Content string `json:"content"`
			} `json:"text"`
		} `json:"elements"`
	}
	if err := json.Unmarshal([]byte(card), &parsed); err != nil {
		t.Fatal(err)
	}
	var text string
	for _, element := range parsed.Elements {
		text += element.Content + element.Text.Content
		for _, child := range element.Elements {
			text += child.Content
		}
	}
	for _, want := range []string{
		"Gate-RDJ · 需求 · #24910026",
		"[万象划转3.0侧改动适配](https://example.test/board/req) 创建成功",
		"**名称:** 万象划转3.0侧改动适配",
		"**主导业务线:** RDJ-交易/统一账户",
		`<at id="ou_luca">Luca-UTA-BE-RDJ</at>`,
		"**价值类型:** 资产/资金/账户/支付/法币",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %s in %s", want, text)
		}
	}
}

func TestRequirementTypeNoticeSendsToEachEnabledWebhook(t *testing.T) {
	enabled := true
	disabled := false
	poster := &requirementTypeWebhookRecorder{}
	sendRequirementTypeNotices(context.Background(), poster, nil, "req-1", []config.LarkNotifyRequirementTypeGroupConf{
		{Enabled: &enabled, Name: "PRCM PD", WebHook: "https://example.test/hook/prcm", ChatID: "oc_prcm"},
		{Enabled: &disabled, Name: "关闭群", WebHook: "https://example.test/hook/off", ChatID: "oc_off"},
		{Name: "扩展群", WebHook: "https://example.test/hook/more"},
		{Name: "重复群", WebHook: "https://example.test/hook/prcm", ChatID: "oc_dup"},
		{Name: "缺地址", WebHook: " ", ChatID: "oc_blank"},
	}, `{"elements":[]}`)
	if len(poster.calls) != 2 || poster.calls[0].url != "https://example.test/hook/prcm" || poster.calls[1].url != "https://example.test/hook/more" {
		t.Fatalf("calls=%v", poster.calls)
	}
	for _, call := range poster.calls {
		var payload struct {
			MsgType string          `json:"msg_type"`
			Card    json.RawMessage `json:"card"`
		}
		if err := json.Unmarshal([]byte(call.body), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.MsgType != "interactive" || len(payload.Card) == 0 || payload.Card[0] != '{' {
			t.Fatalf("webhook payload=%s", call.body)
		}
	}
}

func TestRequirementTypeNoticeSendsAfterRequestContextCanceled(t *testing.T) {
	sent := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = r.Method == http.MethodPost
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"msg":"success"}`))
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	logic := &LifecycleAPILogic{ctx: ctx, svcCtx: &svc.ServiceContext{
		Config: config.Config{LarkNotify: config.LarkNotifyConf{
			Enabled: true, TimeoutSeconds: 15,
			RequirementTypeGroups: []config.LarkNotifyRequirementTypeGroupConf{{
				Name: "Totoro临时群", WebHook: server.URL, ChatID: "oc_48b63431d4f1ddb38acf41590c4890df",
			}},
		}},
	}}
	logic.deliverRequirementTypeNotice(requirementTypeNotice{
		RequirementNo: "24910026", Title: "万象划转", RequirementType: "资产/资金/账户/支付/法币",
	})
	if !sent {
		t.Fatal("canceled request context blocked the webhook")
	}
}

func TestRequirementTypeNoticeIgnoresTopLevelWebhookSwitch(t *testing.T) {
	sent := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = true
		_, _ = w.Write([]byte(`{"code":0}`))
	}))
	defer server.Close()
	disabled := false
	logic := &LifecycleAPILogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{
		Config: config.Config{LarkNotify: config.LarkNotifyConf{
			Enabled: true, WebhookEnabled: &disabled,
			RequirementTypeGroups: []config.LarkNotifyRequirementTypeGroupConf{{
				Name: "Totoro临时群", WebHook: server.URL,
			}},
		}},
	}}
	logic.deliverRequirementTypeNotice(requirementTypeNotice{
		RequirementNo: "24910026", Title: "万象划转", RequirementType: "资产/资金/账户/支付/法币",
	})
	if !sent {
		t.Fatal("top-level WebhookEnabled blocked requirement type groups")
	}
}

func TestRequirementTypeNoticeContinuesAfterGroupFailure(t *testing.T) {
	poster := &requirementTypeWebhookFailingPoster{}
	sendRequirementTypeNotices(context.Background(), poster, nil, "req-1", []config.LarkNotifyRequirementTypeGroupConf{
		{Name: "失败群", WebHook: "https://example.test/hook/bad"},
		{Name: "正常群", WebHook: "https://example.test/hook/ok"},
		{Name: "异常群", WebHook: "https://example.test/hook/panic"},
		{Name: "后续群", WebHook: "https://example.test/hook/last"},
	}, `{"elements":[]}`)
	if strings.Join(poster.calls, ",") != "https://example.test/hook/bad,https://example.test/hook/ok,https://example.test/hook/panic,https://example.test/hook/last" {
		t.Fatalf("calls=%v", poster.calls)
	}
}

type requirementTypeWebhookCall struct {
	url  string
	body string
}

type requirementTypeWebhookRecorder struct {
	calls []requirementTypeWebhookCall
}

func (s *requirementTypeWebhookRecorder) PostWebhook(_ context.Context, webhookURL string, body []byte) error {
	s.calls = append(s.calls, requirementTypeWebhookCall{url: webhookURL, body: string(body)})
	return nil
}

type requirementTypeWebhookFailingPoster struct {
	calls []string
}

func TestRequirementTypeNoticeSendsOncePerGroupAndRequirement(t *testing.T) {
	poster := &requirementTypeWebhookRecorder{}
	store := &requirementTypeNoticeMemoryStore{}
	groups := []config.LarkNotifyRequirementTypeGroupConf{
		{Name: "甲群", WebHook: "https://example.test/hook/a"},
		{Name: "乙群", WebHook: "https://example.test/hook/b"},
	}
	sendRequirementTypeNotices(context.Background(), poster, store, "req-1", groups, `{"elements":[]}`)
	sendRequirementTypeNotices(context.Background(), poster, store, "req-1", groups, `{"elements":[]}`)
	sendRequirementTypeNotices(context.Background(), poster, store, "req-2", groups, `{"elements":[]}`)
	if len(poster.calls) != 4 {
		t.Fatalf("calls=%v", poster.calls)
	}
	if len(store.marks) != 4 {
		t.Fatalf("marks=%v", store.marks)
	}
	for _, key := range store.marks {
		if strings.Contains(key, "example.test") || strings.Contains(key, "hook/") {
			t.Fatalf("webhook url stored in %s", key)
		}
	}
}

func TestRequirementTypeNoticeRecordsOnlySuccessfulGroup(t *testing.T) {
	poster := &requirementTypeWebhookFailingPoster{}
	store := &requirementTypeNoticeMemoryStore{}
	groups := []config.LarkNotifyRequirementTypeGroupConf{
		{Name: "失败群", WebHook: "https://example.test/hook/bad"},
		{Name: "正常群", WebHook: "https://example.test/hook/ok"},
		{Name: "异常群", WebHook: "https://example.test/hook/panic"},
	}
	sendRequirementTypeNotices(context.Background(), poster, store, "req-1", groups, `{"elements":[]}`)
	if strings.Join(poster.calls, ",") != "https://example.test/hook/bad,https://example.test/hook/ok,https://example.test/hook/panic" {
		t.Fatalf("calls=%v", poster.calls)
	}
	if len(store.marks) != 1 || strings.Contains(store.marks[0], "hook/") {
		t.Fatalf("marks=%v", store.marks)
	}
	sendRequirementTypeNotices(context.Background(), poster, store, "req-1", groups, `{"elements":[]}`)
	if strings.Join(poster.calls, ",") != "https://example.test/hook/bad,https://example.test/hook/ok,https://example.test/hook/panic,https://example.test/hook/bad,https://example.test/hook/panic" {
		t.Fatalf("retry calls=%v", poster.calls)
	}
}

func TestRequirementTypeNoticeRedisExpiresAfterOneMonth(t *testing.T) {
	mr := miniredis.RunT(t)
	store := requirementTypeNoticeRedisStore{redis: redis.New(mr.Addr())}
	poster := &requirementTypeWebhookRecorder{}
	groups := []config.LarkNotifyRequirementTypeGroupConf{{Name: "甲群", WebHook: "https://example.test/hook/a"}}
	failing := &requirementTypeWebhookFailingPoster{}
	sendRequirementTypeNotices(context.Background(), failing, store, "req-1", []config.LarkNotifyRequirementTypeGroupConf{{Name: "失败群", WebHook: "https://example.test/hook/bad"}}, `{"elements":[]}`)
	if keys := mr.Keys(); len(keys) != 0 {
		t.Fatalf("failed send stored %v", keys)
	}
	sendRequirementTypeNotices(context.Background(), poster, store, "req-1", groups, `{"elements":[]}`)
	sendRequirementTypeNotices(context.Background(), poster, store, "req-1", groups, `{"elements":[]}`)
	if len(poster.calls) != 1 {
		t.Fatalf("calls=%d", len(poster.calls))
	}
	keys := mr.Keys()
	if len(keys) != 1 {
		t.Fatalf("keys=%v", keys)
	}
	ttl := mr.TTL(keys[0])
	if ttl < 30*24*time.Hour || ttl > 32*24*time.Hour {
		t.Fatalf("ttl=%s", ttl)
	}
}

type requirementTypeNoticeMemoryStore struct {
	sent  map[string]bool
	marks []string
}

func (s *requirementTypeNoticeMemoryStore) AlreadySent(_ context.Context, key string) (bool, error) {
	return s.sent[key], nil
}

func (s *requirementTypeNoticeMemoryStore) MarkSent(_ context.Context, key string) error {
	if s.sent == nil {
		s.sent = map[string]bool{}
	}
	s.sent[key] = true
	s.marks = append(s.marks, key)
	return nil
}

func (s *requirementTypeWebhookFailingPoster) PostWebhook(_ context.Context, webhookURL string, _ []byte) error {
	s.calls = append(s.calls, webhookURL)
	if strings.HasSuffix(webhookURL, "/bad") {
		return errors.New("webhook rejected")
	}
	if strings.HasSuffix(webhookURL, "/panic") {
		panic("group send panicked")
	}
	return nil
}
