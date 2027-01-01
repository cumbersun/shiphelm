package logic

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAcceptanceAlertScopeReadsLiveRecipient(t *testing.T) {
	service := &svc.ServiceContext{}
	scope, err := acceptanceAlertScope(service)
	if err != nil || scope.AlertRecipientUserKey != "Hankin-BE" {
		t.Fatalf("default alert recipient: %+v %v", scope, err)
	}
	updated := service.Config
	updated.ProductAcceptanceReview.AlertRecipientUserKey = " another-user "
	updated.ProductAcceptanceReview.Schedule = "invalid" // Alerts must survive scheduling errors.
	service.SetLiveConfig(&updated)
	scope, err = acceptanceAlertScope(service)
	if err != nil || scope.AlertRecipientUserKey != "another-user" {
		t.Fatalf("live alert recipient ignored: %+v %v", scope, err)
	}
}

type acceptanceNoticeUsers struct {
	model.UsersModel
	user *model.Users
}

func (f acceptanceNoticeUsers) FindOne(context.Context, string) (*model.Users, error) {
	return f.user, nil
}

type acceptanceNoticeClient struct {
	calls                      int
	recipient, kind, body, key string
}

func (c *acceptanceNoticeClient) SendMessageWithUUID(_ context.Context, recipient, recipientType, kind, body, key string) (string, error) {
	c.calls++
	c.recipient = recipient
	c.kind = kind
	c.body = body
	c.key = key
	if recipientType != "open_id" {
		panic("unexpected receive type")
	}
	return "om-notice", nil
}
func TestAcceptanceNotificationReusesMissionCardAndStableIdentity(t *testing.T) {
	cfg := &config.Config{}
	cfg.LarkNotify.BoardBaseURL = "https://codrive.test"
	client := &acceptanceNoticeClient{}
	sender := acceptanceNotificationSender{users: acceptanceNoticeUsers{user: &model.Users{Id: "reviewer", Status: "ACTIVE", Extra: `{"feishu_open_id":"ou_reviewer"}`}}, client: client, config: cfg}
	payload := productacceptance.DeliveryPayload{MissionID: "mission", MissionNo: "123", Title: "【产品验收复核】REQ-1", SpaceID: "space", RequirementID: "req", RequirementURL: "https://codrive.test/board/req", AssignmentState: "pending_pmo", PlannedEndAt: time.Date(2026, 11, 14, 0, 0, 0, 0, time.FixedZone("Shanghai", 8*60*60)), NotificationFormat: "mission"}
	raw, _ := json.Marshal(payload)
	delivery := productacceptance.Delivery{ID: "durable-delivery", MissionID: "mission", RecipientID: "reviewer", Payload: raw}
	for i := 0; i < 2; i++ {
		id, err := sender.Send(context.Background(), delivery)
		if err != nil || id != "om-notice" {
			t.Fatalf("send %s %v", id, err)
		}
	}
	if client.calls != 2 || client.key != "durable-delivery" || client.kind != "interactive" || client.recipient != "ou_reviewer" {
		t.Fatalf("wrong message transport %+v", client)
	}
	var content struct{ Text string }
	if err := json.Unmarshal([]byte(client.body), &content); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"2026-11-13", "5 个工作日", "不阻塞上线", "先转派", "independentTask=mission", "https://codrive.test/board/req"} {
		if !strings.Contains(client.body, want) {
			t.Fatalf("message missing %s: %s", want, client.body)
		}
	}
	payload.MissionID = "other"
	delivery.Payload, _ = json.Marshal(payload)
	if _, err := sender.Send(context.Background(), delivery); err == nil || client.calls != 2 {
		t.Fatal("mismatched published task was sent")
	}
}
func TestAcceptanceNotificationRejectsInactiveRecipient(t *testing.T) {
	client := &acceptanceNoticeClient{}
	cfg := &config.Config{}
	cfg.LarkNotify.BoardBaseURL = "https://codrive.test"
	sender := acceptanceNotificationSender{users: acceptanceNoticeUsers{user: &model.Users{Id: "reviewer", Status: "INACTIVE"}}, client: client, config: cfg}
	raw, _ := json.Marshal(productacceptance.DeliveryPayload{MissionID: "mission", Title: "task", RequirementURL: "https://codrive.test/board/req"})
	if _, err := sender.Send(context.Background(), productacceptance.Delivery{ID: "intent", MissionID: "mission", RecipientID: "reviewer", Payload: raw}); err == nil || !strings.Contains(err.Error(), "inactive") || client.calls != 0 {
		t.Fatal("inactive recipient was sent")
	}
}

func TestAcceptanceNotificationUsesPersistedWorkingDays(t *testing.T) {
	for _, tc := range []struct {
		name string
		days int
		want string
	}{{"mandatory", 3, "3 个工作日"}, {"random", 5, "5 个工作日"}, {"legacy intent", 0, "5 个工作日"}} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.Config{}
			cfg.LarkNotify.BoardBaseURL = "https://codrive.test"
			client := &acceptanceNoticeClient{}
			sender := acceptanceNotificationSender{users: acceptanceNoticeUsers{user: &model.Users{Id: "reviewer", Status: "ACTIVE", Extra: `{"feishu_open_id":"ou_reviewer"}`}}, client: client, config: cfg}
			raw, _ := json.Marshal(productacceptance.DeliveryPayload{MissionID: "mission", Title: "review", RequirementURL: "https://codrive.test/board/req", WorkingDays: tc.days, NotificationFormat: "mission"})
			if _, err := sender.Send(context.Background(), productacceptance.Delivery{ID: "intent", MissionID: "mission", RecipientID: "reviewer", Payload: raw}); err != nil {
				t.Fatal(err)
			}
			var body struct{ Text string }
			if err := json.Unmarshal([]byte(client.body), &body); err != nil || !strings.Contains(client.body, tc.want) || !strings.Contains(client.body, "不阻塞上线") {
				t.Fatalf("incorrect review deadline message: %s %v", client.body, err)
			}
		})
	}
}

func TestAcceptanceAlertNotificationContainsNoPrivateSourceOrCounts(t *testing.T) {
	cfg := &config.Config{}
	cfg.LarkNotify.BoardBaseURL = "https://codrive.test"
	client := &acceptanceNoticeClient{}
	sender := acceptanceAlertSender{users: acceptanceNoticeUsers{user: &model.Users{Id: "manager", Status: "ACTIVE", Extra: `{"feishu_open_id":"ou_manager"}`}}, client: client, config: cfg}
	notice := productacceptance.AlertNotice{ID: "stable-alert-uuid", RecipientID: "manager", HasActive: true, HasResolved: true}
	for i := 0; i < 2; i++ {
		message, err := sender.Send(context.Background(), notice)
		if err != nil || message != "om-notice" {
			t.Fatalf("send %s %v", message, err)
		}
	}
	if client.calls != 2 || client.key != notice.ID || client.kind != "text" || client.recipient != "ou_manager" {
		t.Fatalf("transport %+v", client)
	}
	var body struct{ Text string }
	if err := json.Unmarshal([]byte(client.body), &body); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"需人工处理", "状态已更新", "核查复核配置及后台日志", "任务列表（查看已生成任务）", "https://codrive.test/project-space/tasks"} {
		if !strings.Contains(body.Text, want) {
			t.Fatalf("missing %s: %s", want, body.Text)
		}
	}
	for _, bad := range []string{"产品验收复核管理", "管理入口", "REQ-", "TASK-", "业务线", "抽中", "候选", "批次", "条异常", "1 条", "2 条"} {
		if strings.Contains(body.Text, bad) {
			t.Fatalf("private detail in outbound text: %s", body.Text)
		}
	}
	notice.HasActive = false
	notice.HasResolved = false
	if _, err := sender.Send(context.Background(), notice); err == nil || client.calls != 2 {
		t.Fatal("empty event was sent")
	}
}

func TestAcceptanceResolvedAlertDoesNotRequestManualAction(t *testing.T) {
	cfg := &config.Config{}
	cfg.LarkNotify.BoardBaseURL = "https://codrive.test"
	client := &acceptanceNoticeClient{}
	sender := acceptanceAlertSender{users: acceptanceNoticeUsers{user: &model.Users{Id: "manager", Status: "ACTIVE", Extra: `{"feishu_open_id":"ou_manager"}`}}, client: client, config: cfg}
	_, err := sender.Send(context.Background(), productacceptance.AlertNotice{ID: "resolved-alert", RecipientID: "manager", HasResolved: true})
	if err != nil {
		t.Fatal(err)
	}
	var body struct{ Text string }
	if err := json.Unmarshal([]byte(client.body), &body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body.Text, "异常状态已更新") || strings.Contains(body.Text, "请核查") || strings.Contains(body.Text, "产品验收复核管理") {
		t.Fatalf("recovery notice requests unavailable or unnecessary action: %s", body.Text)
	}
}

func TestAcceptanceAlertExplainsFailureAndNextStep(t *testing.T) {
	cfg := &config.Config{}
	cfg.LarkNotify.BoardBaseURL = "https://codrive.test"
	client := &acceptanceNoticeClient{}
	sender := acceptanceAlertSender{users: acceptanceNoticeUsers{user: &model.Users{Id: "manager", Status: "ACTIVE", Extra: `{"feishu_open_id":"ou_manager"}`}}, client: client, config: cfg}
	var notice productacceptance.AlertNotice
	if err := json.Unmarshal([]byte(`{"ID":"alert-trace-123","RecipientID":"manager","Environment":"test","HasActive":true,"Details":[{"Stage":"generation","ReasonCode":"requirement_pmo_unavailable"},{"Stage":"notification","ReasonCode":"notification_failed"},{"Stage":"unknown-secret","ReasonCode":"password=secret"}]}`), &notice); err != nil {
		t.Fatal(err)
	}
	if _, err := sender.Send(context.Background(), notice); err != nil {
		t.Fatal(err)
	}
	var body struct{ Text string }
	if err := json.Unmarshal([]byte(client.body), &body); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"运行环境：测试", "任务创建", "需求 PMO 缺失或不唯一", "唯一有效的 PMO", "通知发送", "飞书通知发送失败", "通知编号：alert-trace-123"} {
		if !strings.Contains(body.Text, want) {
			t.Fatalf("missing actionable detail %q: %s", want, body.Text)
		}
	}
	for _, bad := range []string{"password=secret", "unknown-secret", "产品验收复核管理"} {
		if strings.Contains(body.Text, bad) {
			t.Fatalf("raw or unavailable detail in notice: %s", body.Text)
		}
	}
}

func TestAcceptanceAlertNotificationRejectsInvalidRecipientAndLink(t *testing.T) {
	for _, tc := range []struct {
		name string
		user *model.Users
		base string
	}{
		{"inactive", &model.Users{Id: "manager", Status: "INACTIVE"}, "https://codrive.test"},
		{"missing identity", &model.Users{Id: "manager", Status: "ACTIVE"}, "https://codrive.test"},
		{"other user", &model.Users{Id: "other", Status: "ACTIVE", Extra: `{"feishu_open_id":"ou_other"}`}, "https://codrive.test"},
		{"missing user", nil, "https://codrive.test"},
		{"missing origin", &model.Users{Id: "manager", Status: "ACTIVE"}, ""},
		{"invalid scheme", &model.Users{Id: "manager", Status: "ACTIVE"}, "javascript:alert(1)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.Config{}
			cfg.LarkNotify.BoardBaseURL = tc.base
			client := &acceptanceNoticeClient{}
			sender := acceptanceAlertSender{users: acceptanceNoticeUsers{user: tc.user}, client: client, config: cfg}
			if _, err := sender.Send(context.Background(), productacceptance.AlertNotice{ID: "id", RecipientID: "manager", HasActive: true}); err == nil || client.calls != 0 {
				t.Fatalf("invalid destination sent: %v", err)
			}
		})
	}
}

func TestAcceptanceScheduleFailureNoticeIncludesShanghaiTimeWithoutRetiredEntry(t *testing.T) {
	cfg := &config.Config{}
	cfg.LarkNotify.BoardBaseURL = "https://codrive.test"
	client := &acceptanceNoticeClient{}
	sender := acceptanceAlertSender{users: acceptanceNoticeUsers{user: &model.Users{Id: "manager", Status: "ACTIVE", Extra: `{"feishu_open_id":"ou_manager"}`}}, client: client, config: cfg}
	notice := productacceptance.AlertNotice{ID: "schedule-notice", RecipientID: "manager", Environment: "production", ScheduledAt: time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC), HasActive: true, Details: []productacceptance.AlertNoticeDetail{{Stage: "schedule", ReasonCode: "worker_busy"}}}
	if _, err := sender.Send(context.Background(), notice); err != nil {
		t.Fatal(err)
	}
	var body struct{ Text string }
	if err := json.Unmarshal([]byte(client.body), &body); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"2026-11-06 17:00", "后台执行日志", "任务列表"} {
		if !strings.Contains(body.Text, want) {
			t.Fatalf("missing schedule context %q: %s", want, body.Text)
		}
	}
	for _, retired := range []string{"漏跑处置", "漏跑记录"} {
		if strings.Contains(body.Text, retired) {
			t.Fatalf("notice points to retired entry: %s", body.Text)
		}
	}
}

func TestAcceptanceNotificationLegacyRetryPreservesMessage(t *testing.T) {
	cfg := &config.Config{}
	cfg.LarkNotify.BoardBaseURL = "https://codrive.test"
	client := &acceptanceNoticeClient{}
	sender := acceptanceNotificationSender{users: acceptanceNoticeUsers{user: &model.Users{Id: "reviewer", Status: "ACTIVE", Extra: `{"feishu_open_id":"ou_reviewer"}`}}, client: client, config: cfg}
	payload := productacceptance.DeliveryPayload{MissionID: "mission", MissionNo: "123", Title: "复检任务", SpaceID: "space", RequirementURL: "https://codrive.test/board/req", WorkingDays: 3}
	raw, _ := json.Marshal(payload)
	delivery := productacceptance.Delivery{ID: "original-uuid", MissionID: "mission", RecipientID: "reviewer", Payload: raw}
	if _, err := sender.Send(context.Background(), delivery); err != nil {
		t.Fatal(err)
	}
	expected := payload.Title + " · " + formatMissionNo(payload.MissionNo) + "\n请在创建日起 3 个工作日内完成，不阻塞上线。\n任务：https://codrive.test/project-space/tasks?spaceId=space&independentTask=mission\n需求：https://codrive.test/board/req"
	expectedBody, _ := json.Marshal(map[string]string{"text": expected})
	if client.kind != "text" || client.key != delivery.ID || client.body != string(expectedBody) {
		t.Fatalf("legacy retry content/identity changed: %+v", client)
	}
}

type fakeAcceptanceNotificationStore struct {
	refreshCalls       int
	deliveryCalls      int
	alertDeliveryCalls int
	lastScope          productacceptance.AlertScope
}

func (f *fakeAcceptanceNotificationStore) RefreshAlerts(_ context.Context, scope productacceptance.AlertScope) (productacceptance.AlertRefreshResult, error) {
	f.refreshCalls++
	f.lastScope = scope
	return productacceptance.AlertRefreshResult{}, nil
}

func (f *fakeAcceptanceNotificationStore) ProcessDelivery(_ context.Context, _ string, _ productacceptance.DeliverySender) (bool, error) {
	f.deliveryCalls++
	return false, nil
}

func (f *fakeAcceptanceNotificationStore) ProcessAlertDelivery(_ context.Context, _ string, scopeFn func() (productacceptance.AlertScope, error), _ productacceptance.AlertSender) (bool, error) {
	f.alertDeliveryCalls++
	if scopeFn != nil {
		if scope, err := scopeFn(); err == nil {
			f.lastScope = scope
		}
	}
	return false, nil
}

type forbidQueryConnector struct {
	queries *atomic.Int64
}

func (c forbidQueryConnector) Connect(context.Context) (driver.Conn, error) {
	c.queries.Add(1)
	return nil, errors.New("unexpected database query while ProductAcceptanceReview is disabled")
}

func (c forbidQueryConnector) Driver() driver.Driver {
	return nil
}

func TestAcceptanceNotificationWorkerDefaultDisabledPerformsZeroDBQueries(t *testing.T) {
	var queries atomic.Int64
	sqlDB := sql.OpenDB(forbidQueryConnector{queries: &queries})
	defer sqlDB.Close()

	gormDB, err := gorm.Open(postgres.New(postgres.Config{
		Conn:                 sqlDB,
		PreferSimpleProtocol: true,
	}), &gorm.Config{
		SkipDefaultTransaction: true,
		DisableAutomaticPing:   true,
	})
	if err != nil {
		t.Fatalf("open spy gorm db: %v", err)
	}

	dmEnabled := true
	service := &svc.ServiceContext{
		Config: config.Config{
			// ProductAcceptanceReview defaults to Enabled=false.
			LarkNotify: config.LarkNotifyConf{
				Enabled:   true,
				DMEnabled: &dmEnabled,
			},
		},
		DefaultDB:         gormDB,
		LarkOpenAPIClient: larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: "https://example.invalid", AppID: "test-app", AppSecret: "test-secret"}),
	}
	service.UsersModel = acceptanceNoticeUsers{user: &model.Users{Id: "reviewer", Status: "ACTIVE"}}

	var lastAlertRefresh time.Time
	now := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	store := productacceptance.NewStore(service.DefaultDB)
	runProductAcceptanceNotificationStep(context.Background(), service, store, "owner-disabled", &lastAlertRefresh, func() time.Time { return now })

	workerCtx, cancel := context.WithCancel(context.Background())
	StartProductAcceptanceNotificationWorker(workerCtx, service)
	time.Sleep(50 * time.Millisecond)
	cancel()

	if queries.Load() != 0 {
		t.Fatalf("expected zero DB queries when ProductAcceptanceReview is disabled, got %d", queries.Load())
	}
	if !lastAlertRefresh.IsZero() {
		t.Fatalf("expected lastAlertRefresh to remain zero while disabled, got %v", lastAlertRefresh)
	}
}

func TestAcceptanceNotificationWorkerDynamicToggleAndLarkSwitch(t *testing.T) {
	dmTrue := true
	dmFalse := false

	service := &svc.ServiceContext{
		Config: config.Config{
			LarkNotify: config.LarkNotifyConf{
				Enabled:   true,
				DMEnabled: &dmTrue,
			},
		},
		LarkOpenAPIClient: larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: "https://example.invalid", AppID: "test-app", AppSecret: "test-secret"}),
	}
	service.UsersModel = acceptanceNoticeUsers{user: &model.Users{Id: "reviewer", Status: "ACTIVE"}}
	store := &fakeAcceptanceNotificationStore{}
	var lastAlertRefresh time.Time
	currentTime := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	now := func() time.Time { return currentTime }

	// 1. Default unconfigured (ProductAcceptanceReview.Enabled=false): no refresh, no delivery even if Lark is enabled.
	runProductAcceptanceNotificationStep(context.Background(), service, store, "owner-1", &lastAlertRefresh, now)
	if store.refreshCalls != 0 || store.deliveryCalls != 0 || store.alertDeliveryCalls != 0 {
		t.Fatalf("disabled worker should not query or deliver: %+v", store)
	}

	// 2. Dynamically enable ProductAcceptanceReview while LarkNotify.Enabled=false: refresh runs, delivery stays off.
	cfgLarkOff := service.Config
	cfgLarkOff.ProductAcceptanceReview.Enabled = true
	cfgLarkOff.ProductAcceptanceReview.AlertRecipientUserKey = "ops-admin"
	cfgLarkOff.LarkNotify.Enabled = false
	service.SetLiveConfig(&cfgLarkOff)

	runProductAcceptanceNotificationStep(context.Background(), service, store, "owner-1", &lastAlertRefresh, now)
	if store.refreshCalls != 1 || store.deliveryCalls != 0 || store.alertDeliveryCalls != 0 {
		t.Fatalf("enabled with LarkNotify off should refresh alerts only: %+v", store)
	}
	if store.lastScope.AlertRecipientUserKey != "ops-admin" {
		t.Fatalf("unexpected alert scope recipient: %+v", store.lastScope)
	}

	// 3. LarkNotify.Enabled=true but DMEnabled=false: refresh runs after interval, delivery still blocked by DM switch.
	cfgDMOff := cfgLarkOff
	cfgDMOff.LarkNotify.Enabled = true
	cfgDMOff.LarkNotify.DMEnabled = &dmFalse
	service.SetLiveConfig(&cfgDMOff)
	currentTime = currentTime.Add(16 * time.Second)

	runProductAcceptanceNotificationStep(context.Background(), service, store, "owner-1", &lastAlertRefresh, now)
	if store.refreshCalls != 2 || store.deliveryCalls != 0 || store.alertDeliveryCalls != 0 {
		t.Fatalf("LarkNotify.DMEnabled=false must still block delivery: %+v", store)
	}

	// 4. Both ProductAcceptanceReview and LarkNotify DM enabled: deliveries run, refresh obeys 15s throttle.
	cfgAllOn := cfgDMOff
	cfgAllOn.LarkNotify.DMEnabled = &dmTrue
	service.SetLiveConfig(&cfgAllOn)
	currentTime = currentTime.Add(1 * time.Second)

	runProductAcceptanceNotificationStep(context.Background(), service, store, "owner-1", &lastAlertRefresh, now)
	if store.refreshCalls != 2 || store.deliveryCalls != 1 || store.alertDeliveryCalls != 1 {
		t.Fatalf("enabled worker should process deliveries and respect 15s refresh interval: %+v", store)
	}

	// 5. After 15s, both alert refresh and deliveries execute.
	currentTime = currentTime.Add(15 * time.Second)
	runProductAcceptanceNotificationStep(context.Background(), service, store, "owner-1", &lastAlertRefresh, now)
	if store.refreshCalls != 3 || store.deliveryCalls != 2 || store.alertDeliveryCalls != 2 {
		t.Fatalf("expected refresh and delivery after 15s interval: %+v", store)
	}

	// 6. Dynamically disable ProductAcceptanceReview: both alert refresh and deliveries stop immediately.
	cfgDisabledAgain := cfgAllOn
	cfgDisabledAgain.ProductAcceptanceReview.Enabled = false
	service.SetLiveConfig(&cfgDisabledAgain)
	currentTime = currentTime.Add(20 * time.Second)

	runProductAcceptanceNotificationStep(context.Background(), service, store, "owner-1", &lastAlertRefresh, now)
	if store.refreshCalls != 3 || store.deliveryCalls != 2 || store.alertDeliveryCalls != 2 {
		t.Fatalf("dynamically disabled worker must perform zero refresh/delivery: %+v", store)
	}
	if !lastAlertRefresh.IsZero() {
		t.Fatalf("expected lastAlertRefresh reset when disabled, got %v", lastAlertRefresh)
	}

	// 7. Dynamically re-enable ProductAcceptanceReview: resumes immediately on next poll.
	service.SetLiveConfig(&cfgAllOn)
	currentTime = currentTime.Add(1 * time.Second)

	runProductAcceptanceNotificationStep(context.Background(), service, store, "owner-1", &lastAlertRefresh, now)
	if store.refreshCalls != 4 || store.deliveryCalls != 3 || store.alertDeliveryCalls != 3 {
		t.Fatalf("re-enabled worker should immediately resume refresh and delivery: %+v", store)
	}
}
