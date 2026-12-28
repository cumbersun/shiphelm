package logic

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/cache"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type feedbackNotifyUsers struct{ model.UsersModel }

func (feedbackNotifyUsers) FindByIDs(context.Context, []string) ([]*model.Users, error) {
	return []*model.Users{{Id: "qc", Username: "Dorothy", Status: "ACTIVE", Extra: `{"feishu_open_id":"ou_qc"}`}, {Id: "creator", Username: "Jane", Status: "ACTIVE", Extra: `{"feishu_open_id":"ou_creator"}`}}, nil
}

type feedbackNotifyScope struct {
	repo.BusinessScopeRepo
	allowed    bool
	allAllowed bool
}

func (s *feedbackNotifyScope) GetAllSpaceIDs(context.Context) ([]string, error) {
	if s.allAllowed {
		return []string{"s"}, nil
	}
	return nil, nil
}

func (s *feedbackNotifyScope) GetManagedSpaceIDs(context.Context, string) ([]string, error) {
	return nil, nil
}
func (s *feedbackNotifyScope) GetDefaultSpaceIDs(context.Context) ([]string, error) {
	if s.allowed {
		return []string{"s"}, nil
	}
	return nil, nil
}
func (s *feedbackNotifyScope) GetBusinessIDsByUserID(context.Context, string) ([]string, error) {
	return nil, nil
}
func (s *feedbackNotifyScope) GetSpaceIDsByBusinessIDs(context.Context, []string) ([]string, error) {
	return nil, nil
}

type feedbackNotifyRoles struct{ model.RoleAssignmentsModel }

func (feedbackNotifyRoles) IsSystemAdmin(context.Context, string) (bool, error) { return false, nil }

type feedbackNotifyRepo struct{ repo.FeedbackRepository }

func (feedbackNotifyRepo) FindOne(context.Context, string) (*repo.FeedbackTicketRecord, error) {
	return &repo.FeedbackTicketRecord{ID: "f", SpaceID: "s", CreatedBy: "creator"}, nil
}
func (feedbackNotifyRepo) Participants(context.Context, string) ([]repo.FeedbackParticipantRecord, error) {
	return []repo.FeedbackParticipantRecord{{UserID: "qc", RoleCode: "QC"}}, nil
}

func TestFeedbackNotificationDeliveryChecksCurrentSpaceAndReusesUUID(t *testing.T) {
	var keys []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "tenant_access_token") {
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"test","expire":7200}`)
			return
		}
		var payload map[string]string
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if payload["receive_id"] != "ou_qc" || r.URL.Query().Get("receive_id_type") != "open_id" {
			t.Errorf("wrong identity: %v", payload)
		}
		keys = append(keys, payload["uuid"])
		if len(keys) == 1 {
			w.WriteHeader(503)
			fmt.Fprint(w, `{"code":1}`)
			return
		}
		fmt.Fprint(w, `{"code":0,"data":{"message_id":"om_fixture"}}`)
	}))
	defer server.Close()
	scope := &feedbackNotifyScope{allowed: true}
	service := &svc.ServiceContext{ModelStores: svc.ModelStores{UsersModel: feedbackNotifyUsers{}}, RoleAssignmentsModel: feedbackNotifyRoles{}, FeedbackRepo: feedbackNotifyRepo{}, BusinessScopeRepo: scope, LarkOpenAPIClient: larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: server.URL, AppID: "test", AppSecret: "test"}), Config: config.Config{LarkNotify: config.LarkNotifyConf{BoardBaseURL: "https://board.example.test"}}}
	command := CreateActivityEventCommand{ObjectType: "feedback", ObjectID: "f", DedupeKey: "f:2:accept", FeedbackNotification: &FeedbackNotification{SpaceID: "s", Action: "accept", FeedbackNo: "FB-1", RecipientIDs: []string{"qc"}}}
	if err := deliverFeedbackNotification(context.Background(), service, command); err == nil {
		t.Fatal("send failure ignored")
	}
	if err := deliverFeedbackNotification(context.Background(), service, command); err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0] == "" || keys[0] != keys[1] {
		t.Fatalf("retry changed provider uuid: %v", keys)
	}
	scope.allowed = false
	if err := deliverFeedbackNotification(context.Background(), service, command); err != nil || len(keys) != 2 {
		t.Fatal("permission revoked but still sent", err, keys)
	}
}

func TestFeedbackNotificationTargetsByActionAndCurrentStep(t *testing.T) {
	people := []repo.FeedbackParticipantRecord{{RoleCode: "PD", UserID: "pd"}, {RoleCode: "QC", UserID: "qc"}, {RoleCode: "TS", UserID: "ts"}, {RoleCode: "TSCheck", UserID: "check"}, {RoleCode: "PD", UserID: "pd"}}
	row := &repo.FeedbackTicketRecord{ID: "f", FeedbackNo: "FB-1", SpaceID: "s", FeedbackType: "suggestion", CurrentStep: "suggestion_evaluation", CreatedBy: "creator"}
	for _, test := range []struct{ action, step, kind, want string }{{"accept", "suggestion_evaluation", "suggestion", "pd"}, {"confirm_pass", "ts_review", "issue", "check"}, {"return_processing", "issue_evaluation", "issue", "qc"}, {"close", "closed", "issue", "creator,ts"}, {"save", "ts_confirmation", "issue", ""}} {
		row.CurrentStep, row.FeedbackType = test.step, test.kind
		notice := feedbackNotificationForAction(row, test.action, "operator", people)
		if test.want == "" {
			if notice != nil {
				t.Fatal(notice)
			}
			continue
		}
		if notice == nil || strings.Join(notice.RecipientIDs, ",") != test.want || notice.SpaceID != "s" {
			t.Fatalf("%s: %+v", test.action, notice)
		}
	}
}

func TestFeedbackNotificationIncludesOperatorWhoOwnsNextStep(t *testing.T) {
	for _, tc := range []struct{ action, step, kind, role string }{
		{"create", "acceptance", "issue", "QC"},
		{"accept", "issue_evaluation", "issue", "QC"},
		{"submit_processing", "ts_confirmation", "suggestion", "TS"},
		{"confirm_pass", "ts_review", "issue", "TSCheck"},
		{"return_processing", "suggestion_evaluation", "suggestion", "PD"},
		{"return_confirmation", "ts_confirmation", "issue", "TS"},
		{"close", "closed", "issue", "TS"},
		{"suspend", "ts_confirmation", "issue", "TS"},
		{"resume", "ts_confirmation", "issue", "TS"},
	} {
		t.Run(tc.action, func(t *testing.T) {
			row := &repo.FeedbackTicketRecord{ID: "f", CreatedBy: "actor", CurrentStep: tc.step, FeedbackType: tc.kind}
			notice := feedbackNotificationForAction(row, tc.action, "actor", []repo.FeedbackParticipantRecord{{RoleCode: tc.role, UserID: "actor"}})
			if notice == nil || strings.Join(notice.RecipientIDs, ",") != "actor" {
				t.Fatalf("responsible operator lost notification: %+v", notice)
			}
		})
	}
}

func TestFeedbackNotificationUsesSameConfiguredReadScopeAsWeb(t *testing.T) {
	scope := &feedbackNotifyScope{allAllowed: true}
	service := &svc.ServiceContext{BusinessScopeRepo: scope, RoleAssignmentsModel: feedbackNotifyRoles{}}
	// A configured development/demo bypass is also used by PermissionMiddleware.
	// It does not turn users into global role administrators in storage.
	service.Config.Auth.DisableMiddleware = true
	if allowed, err := feedbackRecipientCanRead(context.Background(), service, "qc", "s"); err != nil || !allowed {
		t.Fatalf("web-readable feedback was suppressed: %v %v", allowed, err)
	}
	service.Config.Auth.DisableMiddleware = false
	if allowed, err := feedbackRecipientCanRead(context.Background(), service, "qc", "s"); err != nil || allowed {
		t.Fatalf("normal revoked access must remain denied: %v %v", allowed, err)
	}
	service.Config.Auth.DisableMiddleware = true
	if allowed, err := feedbackRecipientCanRead(context.Background(), service, "qc", "deleted-space"); err != nil || allowed {
		t.Fatalf("missing space became readable: %v %v", allowed, err)
	}
}

func TestFeedbackNotificationUnavailableClientRetainsOutboxForRetry(t *testing.T) {
	command := CreateActivityEventCommand{ObjectType: "feedback", ObjectID: "f", EventType: "feedback_accept", ActionType: "accept", DedupeKey: "f:2:accept", FeedbackNotification: &FeedbackNotification{SpaceID: "s", Action: "accept", RecipientIDs: []string{"qc"}}}
	payload, _ := json.Marshal(command)
	outbox := &activityOutboxWorkerTestRepo{record: repo.ActivityOutboxRecord{ID: "o", EventPayload: payload, Status: repo.ActivityOutboxStatusPending}}
	service := &svc.ServiceContext{ActivityOutboxRepo: outbox}
	write := func(context.Context, *svc.ServiceContext, CreateActivityEventCommand) error { return nil }
	audit := func(context.Context, *svc.ServiceContext, CreateActivityAuditLogCommand) error { return nil }
	dispatchActivityOutboxWithNotification(context.Background(), service, 10, write, audit, deliverFeedbackNotification)
	if outbox.done != 0 || outbox.record.Status != repo.ActivityOutboxStatusPending || outbox.record.RetryCount != 1 {
		t.Fatalf("unavailable bot discarded notice: %+v", outbox)
	}
}

func TestFeedbackNotificationCardUsesPRDStage(t *testing.T) {
	var received string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "tenant_access_token") {
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"test","expire":7200}`)
			return
		}
		var payload map[string]string
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if payload["msg_type"] != "interactive" {
			t.Errorf("feedback must reuse interactive card: %s", payload["msg_type"])
		}
		received = payload["content"]
		fmt.Fprint(w, `{"code":0,"data":{"message_id":"om_fixture"}}`)
	}))
	defer server.Close()
	service := &svc.ServiceContext{ModelStores: svc.ModelStores{UsersModel: feedbackNotifyUsers{}}, RoleAssignmentsModel: feedbackNotifyRoles{}, FeedbackRepo: feedbackNotifyRepo{}, BusinessScopeRepo: &feedbackNotifyScope{allowed: true}, Config: config.Config{LarkNotify: config.LarkNotifyConf{BoardBaseURL: "https://board.example.test"}}, LarkOpenAPIClient: larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: server.URL, AppID: "test", AppSecret: "test"})}
	for _, tc := range []struct{ action, want string }{{"accept", "受理中"}, {"submit_issue_evaluation", "确认中"}, {"submit_processing", "确认中"}, {"auto_advance", "确认中"}, {"confirm_pass", "审核中"}, {"return_processing", "受理中"}, {"return_confirmation", "确认中"}, {"close", "已关闭"}, {"suspend", "已挂起"}} {
		command := CreateActivityEventCommand{ObjectType: "feedback", ObjectID: "f", DedupeKey: "f:" + tc.action, FeedbackNotification: &FeedbackNotification{SpaceID: "s", Action: tc.action, FeedbackNo: "FB-1", Title: "测试反馈", HandlerIDs: []string{"qc"}, BaseURL: "https://board.example.test", RecipientIDs: []string{"qc"}}}
		if err := deliverFeedbackNotification(context.Background(), service, command); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Jane", "Dorothy", "查看反馈", "https://board.example.test"} {
			if !strings.Contains(received, want) {
				t.Errorf("missing card field %s in %s", want, received)
			}
		}
		if !strings.Contains(received, tc.want) {
			t.Errorf("%s: want PRD state %s in %q", tc.action, tc.want, received)
		}
	}
}

func TestFeedbackNotificationFailureRetriesOutboxAndStableDeliveryKey(t *testing.T) {
	command := CreateActivityEventCommand{ObjectType: "feedback", ObjectID: "f", EventType: "feedback_accept", ActionType: "accept", DedupeKey: "feedback:f:2:accept", FeedbackNotification: &FeedbackNotification{SpaceID: "s", FeedbackNo: "FB-1", Action: "accept", RecipientIDs: []string{"qc"}}}
	payload, _ := json.Marshal(command)
	outbox := &activityOutboxWorkerTestRepo{record: repo.ActivityOutboxRecord{ID: "o", EventPayload: payload, Status: repo.ActivityOutboxStatusPending}}
	service := &svc.ServiceContext{ActivityOutboxRepo: outbox}
	event := func(context.Context, *svc.ServiceContext, CreateActivityEventCommand) error { return nil }
	audit := func(context.Context, *svc.ServiceContext, CreateActivityAuditLogCommand) error { return nil }
	calls := 0
	deliver := func(_ context.Context, _ *svc.ServiceContext, c CreateActivityEventCommand) error {
		calls++
		if c.DedupeKey != command.DedupeKey || c.FeedbackNotification.RecipientIDs[0] != "qc" {
			t.Fatal(c)
		}
		if calls == 1 {
			return errors.New("temporary notification failure")
		}
		return nil
	}
	dispatchActivityOutboxWithNotification(context.Background(), service, 10, event, audit, deliver)
	if outbox.done != 0 || outbox.record.RetryCount != 1 {
		t.Fatalf("failure lost retry: %+v", outbox)
	}
	dispatchActivityOutboxWithNotification(context.Background(), service, 10, event, audit, deliver)
	if outbox.done != 1 || calls != 2 {
		t.Fatalf("retry did not finish: %+v", outbox)
	}
	dispatchActivityOutboxWithNotification(context.Background(), service, 10, event, audit, deliver)
	if calls != 2 {
		t.Fatal("done notification repeated")
	}
}

func TestFeedbackNotificationOriginRejectsUntrustedHosts(t *testing.T) {
	for _, tc := range []struct{ origin, want string }{
		{"https://board.example.test", "https://board.example.test"},
		{"http://board.example.test", ""}, {"https://user@board.example.test", ""},
		{"https://board.example.test/path", ""}, {"https://board.example.test?token=x", ""},
	} {
		if got := trustedFeedbackNotificationOrigin(tc.origin); got != tc.want {
			t.Errorf("%s: got %s", tc.origin, got)
		}
	}
}

type feedbackNotifyDefaultCrossScope struct{ feedbackNotifyScope }

func (s *feedbackNotifyDefaultCrossScope) GetBusinessIDsBySpaceIDs(context.Context, []string) ([]string, error) {
	return []string{"public-biz"}, nil
}
func TestFeedbackNotificationMatchesWebDefaultBusinessCrossSpaceScope(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.ValueConverterOption(feedbackNotifyArrayConverter{}))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery("SELECT DISTINCT p.space_id::text").WithArgs(sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"space_id"}).AddRow("cross-space"))
	scope := &feedbackNotifyDefaultCrossScope{feedbackNotifyScope: feedbackNotifyScope{allowed: true}}
	service := &svc.ServiceContext{BusinessScopeRepo: scope, RoleAssignmentsModel: feedbackNotifyRoles{}, CrossSpaceCache: cache.NewCrossSpaceCache(gdb)}
	allowed, err := feedbackRecipientCanRead(context.Background(), service, "qc", "cross-space")
	if err != nil || !allowed {
		t.Fatalf("Web-readable cross-space feedback was suppressed: %v %v", allowed, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// Match the PostgreSQL driver's array handling at the mocked SQL boundary.
type feedbackNotifyArrayConverter struct{}

func (feedbackNotifyArrayConverter) ConvertValue(v any) (driver.Value, error) {
	if values, ok := v.([]string); ok {
		return "{" + strings.Join(values, ",") + "}", nil
	}
	return driver.DefaultParameterConverter.ConvertValue(v)
}

func TestFeedbackLinkedNotificationDedupesTimezoneRepresentations(t *testing.T) {
	var keys []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "tenant_access_token") {
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"test","expire":7200}`)
			return
		}
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		keys = append(keys, payload["uuid"])
		fmt.Fprint(w, `{"code":0,"data":{"message_id":"om_fixture"}}`)
	}))
	defer server.Close()
	service := &svc.ServiceContext{ModelStores: svc.ModelStores{UsersModel: feedbackNotifyUsers{}}, RoleAssignmentsModel: feedbackNotifyRoles{}, FeedbackRepo: feedbackNotifyRepo{}, BusinessScopeRepo: &feedbackNotifyScope{allowed: true}, Config: config.Config{LarkNotify: config.LarkNotifyConf{BoardBaseURL: "https://board.example.test"}}, LarkOpenAPIClient: larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: server.URL, AppID: "test", AppSecret: "test"})}
	instant, _ := time.Parse(time.RFC3339Nano, "2026-10-19T08:27:30.902837Z")
	send := func(at time.Time, generation int64, status string) {
		targets := []repo.FeedbackDependency{{ID: "bug", Kind: "bug", Status: status, UpdatedAt: at}}
		command := CreateActivityEventCommand{ObjectType: "feedback", ObjectID: "f", ActionType: "linked_status_changed", DedupeKey: fmt.Sprintf("feedback:f:%d:codrive-state:%s:linked_status_changed", generation, feedbackDependencyRevision(targets)), FeedbackNotification: &FeedbackNotification{SpaceID: "s", FeedbackNo: "FB-246", Action: "linked_status_changed", Stage: "processing", RecipientIDs: []string{"qc"}}, Detail: &ActivityEventDetailInput{DetailTarget: map[string]any{"processing_generation": generation, "dependencies": targets}}}
		// Exercise decoding as the worker does for both new and legacy intents.
		raw, _ := json.Marshal(command)
		_ = json.Unmarshal(raw, &command)
		if err := deliverFeedbackNotification(context.Background(), service, command); err != nil {
			t.Fatal(err)
		}
	}
	send(instant, 2, "reopened")
	send(instant.In(time.FixedZone("CST", 8*3600)), 2, "reopened")
	if len(keys) != 2 || keys[0] != keys[1] {
		t.Fatalf("one transition produced different provider UUIDs: %v", keys)
	}
	send(instant.Add(time.Second), 2, "resolved")
	send(instant.Add(2*time.Second), 2, "reopened")
	send(instant, 3, "reopened")
	unique := map[string]bool{}
	for _, key := range keys {
		unique[key] = true
	}
	if len(unique) != 4 {
		t.Fatalf("different committed transitions/generations were merged: %v", keys)
	}
}

func TestFeedbackNotificationContextDiscardsRequestOrigin(t *testing.T) {
	ctx := WithFeedbackNotificationOrigin(context.Background(), "https://evil.example")
	if got := feedbackNotificationOrigin(ctx); got != "" {
		t.Fatalf("request origin retained: %q", got)
	}
}
