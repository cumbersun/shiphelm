package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
)

func TestFeedbackNotificationDeliveryPostgresOldWorkerCannotCompleteCreationGroupCard(t *testing.T) {
	db := feedbackProgressionTestDB(t)
	ctx := context.Background()
	if err := db.Exec("TRUNCATE activity_outbox").Error; err != nil {
		t.Fatal(err)
	}
	var groupSends []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "tenant_access_token") {
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"test","expire":7200}`)
			return
		}
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if r.URL.Query().Get("receive_id_type") == "chat_id" {
			if payload["receive_id"] != "oc_fixture" || payload["msg_type"] != "interactive" {
				t.Errorf("unexpected group send: %v", payload)
			}
			groupSends = append(groupSends, payload["uuid"])
			if len(groupSends) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				fmt.Fprint(w, `{"code":1}`)
				return
			}
			fmt.Fprint(w, `{"code":0,"data":{"message_id":"om_group_card"}}`)
			return
		}
		fmt.Fprint(w, `{"code":0,"data":{"message_id":"om_private_card"}}`)
	}))
	defer server.Close()
	service := &svc.ServiceContext{DefaultDB: db, ModelStores: svc.ModelStores{UsersModel: feedbackNotifyUsers{}}, FeedbackRepo: feedbackNotifyRepo{}, BusinessScopeRepo: &feedbackNotifyScope{allowed: true}, RoleAssignmentsModel: feedbackNotifyRoles{}, LarkOpenAPIClient: larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: server.URL, AppID: "test", AppSecret: "test"})}
	const baseURL = "https://gate-codriver-test.gatexsecurity.com"
	command := CreateActivityEventCommand{ObjectType: "feedback", ObjectID: "f", ActionType: "create", DedupeKey: "feedback:f:1:feedback_create", FeedbackNotification: &FeedbackNotification{
		Action: "create", Stage: "pending_acceptance", SpaceID: "s", BaseURL: baseURL, RecipientIDs: []string{"qc"},
		CollaborationGroups: []types.FeedbackCollaborationGroup{{ChatID: "oc_fixture"}}, CreationCard: &larknotify.FeedbackCreationCard{FeedbackNo: "FB-1", Title: "新反馈"},
	}}
	raw, err := json.Marshal(command)
	if err != nil {
		t.Fatal(err)
	}
	row, err := repo.NewActivityOutboxRepository(db).Create(ctx, repo.CreateActivityOutboxInput{OperationID: uuid.NewString(), EventPayload: raw})
	if err != nil {
		t.Fatal(err)
	}
	// Reproduce the old worker's claim predicate and private-only completion.
	old := db.Exec(`UPDATE activity_outbox SET event_payload=jsonb_set(event_payload,'{feedbackDelivery}',
        '{"status":"done","receipts":{"qc":"om_old_private"}}'::jsonb)
        WHERE id=? AND COALESCE(event_payload#>>'{feedbackCardNotification,stage}',event_payload#>>'{feedbackNotification,stage}') IS NOT NULL`, row.ID)
	if old.Error != nil || old.RowsAffected != 0 {
		t.Fatalf("old worker claimed the group-card task: rows=%d error=%v", old.RowsAffected, old.Error)
	}
	// Completing the activity does not acknowledge the group's Lark send.
	if err := db.Exec("UPDATE activity_outbox SET status='done' WHERE id=?", row.ID).Error; err != nil {
		t.Fatal(err)
	}
	store := repo.FeedbackNotificationDeliveryRepository{DB: db}
	if base, err := store.LatestBaseURL(ctx, "f"); err != nil || base != baseURL {
		t.Fatalf("new creation intent lost test origin: %q, %v", base, err)
	}
	readDelivery := func() (status, group, private string) {
		t.Helper()
		var state struct{ Status, GroupReceipt, PrivateReceipt string }
		if err := db.Raw(`SELECT event_payload#>>'{feedbackDelivery,status}' AS status,
            event_payload#>>'{feedbackDelivery,receipts,chat:oc_fixture}' AS group_receipt,
            event_payload#>>'{feedbackDelivery,receipts,qc}' AS private_receipt FROM activity_outbox WHERE id=?`, row.ID).Scan(&state).Error; err != nil {
			t.Fatal(err)
		}
		return state.Status, state.GroupReceipt, state.PrivateReceipt
	}
	dispatchFeedbackNotifications(ctx, service, 1)
	if status, group, private := readDelivery(); status != "pending" || group != "" || private != "" {
		t.Fatalf("failed group send completed the job: %q %q %q", status, group, private)
	}
	if err := db.Exec(`UPDATE activity_outbox SET event_payload=jsonb_set(event_payload,'{feedbackDelivery,retryAt}','0') WHERE id=?`, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	dispatchFeedbackNotifications(ctx, service, 10)
	dispatchFeedbackNotifications(ctx, service, 10)
	if status, group, private := readDelivery(); status != "done" || group != "om_group_card" || private != "om_private_card" {
		t.Fatalf("group and private receipts were not recorded: %q %q %q", status, group, private)
	}
	if len(groupSends) != 2 || groupSends[0] == "" || groupSends[0] != groupSends[1] {
		t.Fatalf("group retries did not reuse one send key: %v", groupSends)
	}
}

func TestFeedbackNotificationDeliveryPostgresSurvivesLegacyConsumer(t *testing.T) {
	db := feedbackProgressionTestDB(t)
	ctx := context.Background()
	db.Exec("TRUNCATE activity_outbox") // Only this disposable test database.
	var mu sync.Mutex
	var sends []string
	fail := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "tenant_access_token") {
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"test","expire":7200}`)
			return
		}
		var payload map[string]string
		json.NewDecoder(r.Body).Decode(&payload)
		mu.Lock()
		sends = append(sends, payload["uuid"])
		reject := fail
		mu.Unlock()
		if reject {
			w.WriteHeader(503)
			fmt.Fprint(w, `{"code":1}`)
			return
		}
		fmt.Fprint(w, `{"code":0,"data":{"message_id":"om_notification_fixture"}}`)
	}))
	defer server.Close()
	client := larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: server.URL, AppID: "test", AppSecret: "test"})
	service := &svc.ServiceContext{DefaultDB: db, ModelStores: svc.ModelStores{UsersModel: feedbackNotifyUsers{}}, FeedbackRepo: feedbackNotifyRepo{}, BusinessScopeRepo: &feedbackNotifyScope{allowed: true}, RoleAssignmentsModel: feedbackNotifyRoles{}, LarkOpenAPIClient: client}
	create := func(stage string) string {
		command := CreateActivityEventCommand{ObjectType: "feedback", ObjectID: "f", DedupeKey: uuid.NewString(), FeedbackNotification: &FeedbackNotification{SpaceID: "s", FeedbackNo: "FB-1", Action: "close", Stage: stage, RecipientIDs: []string{"qc"}}}
		raw, _ := json.Marshal(command)
		row, err := repo.NewActivityOutboxRepository(db).Create(ctx, repo.CreateActivityOutboxInput{OperationID: uuid.NewString(), EventPayload: raw})
		if err != nil {
			t.Fatal(err)
		}
		// Reproduce the old consumer: activity finished without sending Lark.
		if err := db.Exec("UPDATE activity_outbox SET status='done' WHERE id=?", row.ID).Error; err != nil {
			t.Fatal(err)
		}
		return row.ID
	}
	receipt := func(id string) (string, int, string) {
		var r struct {
			Status    string
			Attempts  int
			MessageID string
		}
		if err := db.Raw(`SELECT event_payload#>>'{feedbackDelivery,status}' AS status, COALESCE((event_payload#>>'{feedbackDelivery,attempts}')::int,0) AS attempts,event_payload#>>'{feedbackDelivery,receipts,qc}' AS message_id FROM activity_outbox WHERE id=?`, id).Scan(&r).Error; err != nil {
			t.Fatal(err)
		}
		return r.Status, r.Attempts, r.MessageID
	}
	forceRetry := func(id string) {
		db.Exec(`UPDATE activity_outbox SET event_payload=jsonb_set(event_payload,'{feedbackDelivery,retryAt}','0') WHERE id=?`, id)
	}
	old := create("")
	id := create("closed")
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); dispatchFeedbackNotifications(ctx, service, 10) }()
	}
	wg.Wait()
	if len(sends) != 1 {
		t.Fatalf("legacy done dropped or duplicated notification: sends=%d", len(sends))
	}
	if status, _, messageID := receipt(id); status != "done" || messageID != "om_notification_fixture" {
		t.Fatalf("missing provider receipt: %s %s", status, messageID)
	}
	if status, _, _ := receipt(old); status != "" {
		t.Fatal("old historical notice was replayed")
	}
	dispatchFeedbackNotifications(ctx, service, 10)
	if len(sends) != 1 {
		t.Fatal("completed receipt was sent again after restart")
	}
	// Crash after saving a provider receipt but before final acknowledgement.
	db.Exec(`UPDATE activity_outbox SET event_payload=jsonb_set(jsonb_set(event_payload,'{feedbackDelivery,status}','"processing"'),'{feedbackDelivery,leaseUntil}','0') WHERE id=?`, id)
	dispatchFeedbackNotifications(ctx, service, 10)
	if status, _, _ := receipt(id); status != "done" || len(sends) != 1 {
		t.Fatal("expired lease resent an acknowledged recipient")
	}
	mu.Lock()
	fail = true
	mu.Unlock()
	id = create("closed")
	dispatchFeedbackNotifications(ctx, service, 10)
	if status, n, _ := receipt(id); status != "pending" || n != 1 {
		t.Fatalf("provider failure not retained: %s %d", status, n)
	}
	mu.Lock()
	fail = false
	mu.Unlock()
	forceRetry(id)
	dispatchFeedbackNotifications(ctx, service, 10)
	if status, _, messageID := receipt(id); status != "done" || messageID == "" {
		t.Fatalf("retry lost receipt: %s %s", status, messageID)
	}
	if len(sends) != 3 || sends[1] != sends[2] {
		t.Fatalf("retry did not reuse stable provider UUID: %v", sends)
	}
	id = create("closed")
	service.LarkOpenAPIClient = nil
	dispatchFeedbackNotifications(ctx, service, 10)
	if status, n, _ := receipt(id); status != "pending" || n != 1 {
		t.Fatalf("unavailable bot lost intent: %s %d", status, n)
	}
	service.LarkOpenAPIClient = client
	forceRetry(id)
	dispatchFeedbackNotifications(ctx, service, 10)
	if status, _, _ := receipt(id); status != "done" {
		t.Fatalf("bot recovery failed: %s", status)
	}
}

func TestFeedbackNotificationDeliveryPostgresKeepsFrontendOrigin(t *testing.T) {
	db := feedbackProgressionTestDB(t)
	ctx := context.Background()
	db.Exec("TRUNCATE activity_outbox")
	store := repo.FeedbackNotificationDeliveryRepository{DB: db}
	save := func(id, base string) {
		c := CreateActivityEventCommand{ObjectType: "feedback", ObjectID: id, DedupeKey: uuid.NewString(), FeedbackNotification: &FeedbackNotification{Stage: "processing", BaseURL: base, HandlerIDs: []string{"qc"}}}
		raw, _ := json.Marshal(c)
		row, err := repo.NewActivityOutboxRepository(db).Create(ctx, repo.CreateActivityOutboxInput{OperationID: uuid.NewString(), EventPayload: raw})
		if err != nil {
			t.Fatal(err)
		}
		var decoded CreateActivityEventCommand
		if err := json.Unmarshal(row.EventPayload, &decoded); err != nil || decoded.FeedbackNotification.BaseURL != base || len(decoded.FeedbackNotification.HandlerIDs) != 1 {
			t.Fatal("snapshot serialization", err)
		}
	}
	save("f", "https://gate-codriver-test.gatexsecurity.com")
	save("other", "https://gate-codriver.gatexsecurity.com")
	service := &svc.ServiceContext{DefaultDB: db}
	service.Config.LarkNotify.BoardBaseURL = "https://gate-aicp-dev.gatexsecurity.com"
	link, err := feedbackNotificationURL(ctx, service, "f", &FeedbackNotification{SpaceID: "s"})
	if err != nil || link != "https://gate-codriver-test.gatexsecurity.com/project-space/feedbacks/f?spaceId=s" {
		t.Fatal("automatic notice lost environment", link, err)
	}
	if service.Config.LarkNotify.BoardBaseURL != "https://gate-aicp-dev.gatexsecurity.com" {
		t.Fatal("mutated shared config")
	}
	// A retained pre-card snapshot must remain usable after deployment too.
	if err := db.Exec(`UPDATE activity_outbox SET event_payload=(event_payload-'feedbackCardNotification') || jsonb_build_object('feedbackNotification',event_payload->'feedbackCardNotification') WHERE event_payload->>'objectId'='f'`).Error; err != nil {
		t.Fatal(err)
	}
	if got, err := store.LatestBaseURL(ctx, "f"); err != nil || got != "https://gate-codriver-test.gatexsecurity.com" {
		t.Fatal("legacy origin was lost", got, err)
	}
	if got, err := store.LatestBaseURL(ctx, "missing"); err != nil || got != "" {
		t.Fatal("cross-feedback origin leak", got, err)
	}
}

func TestFeedbackNotificationDeliveryPostgresOldAutomaticProducerAfterActivation(t *testing.T) {
	db := feedbackProgressionTestDB(t)
	ctx := context.Background()
	db.Exec("TRUNCATE activity_outbox")
	var sent int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "tenant_access_token") {
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"test","expire":7200}`)
			return
		}
		var payload map[string]string
		json.NewDecoder(r.Body).Decode(&payload)
		if payload["msg_type"] != "interactive" || !strings.Contains(payload["content"], "确认中") || !strings.Contains(payload["content"], "Dorothy") {
			t.Error("legacy automatic event lost card", payload["msg_type"])
		}
		sent++
		fmt.Fprint(w, `{"code":0,"data":{"message_id":"om_legacy_auto"}}`)
	}))
	defer server.Close()
	service := &svc.ServiceContext{DefaultDB: db, ModelStores: svc.ModelStores{UsersModel: feedbackNotifyUsers{}}, FeedbackRepo: feedbackNotifyRepo{}, BusinessScopeRepo: &feedbackNotifyScope{allowed: true}, RoleAssignmentsModel: feedbackNotifyRoles{}, LarkOpenAPIClient: larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: server.URL, AppID: "test", AppSecret: "test"})}
	create := func(stage, action, when string) string {
		command := CreateActivityEventCommand{ObjectType: "feedback", ObjectID: "f", DedupeKey: uuid.NewString(), Detail: &ActivityEventDetailInput{DetailTarget: map[string]any{"handlers": []string{"qc"}}}, FeedbackNotification: &FeedbackNotification{SpaceID: "s", FeedbackNo: "FB-1", Action: action, Stage: stage, RecipientIDs: []string{"qc"}}}
		raw, _ := json.Marshal(command)
		if stage == "" {
			// Actual old producer wire format, not the current serializer.
			var legacy map[string]json.RawMessage
			json.Unmarshal(raw, &legacy)
			legacy["feedbackNotification"] = legacy["feedbackCardNotification"]
			delete(legacy, "feedbackCardNotification")
			raw, _ = json.Marshal(legacy)
		}
		row, err := repo.NewActivityOutboxRepository(db).Create(ctx, repo.CreateActivityOutboxInput{OperationID: uuid.NewString(), EventPayload: raw})
		if err != nil {
			t.Fatal(err)
		}
		db.Exec("UPDATE activity_outbox SET status='done',created_at=?::timestamptz WHERE id=?", when, row.ID)
		return row.ID
	}
	old := create("", "auto_advance", "2026-10-19T01:00:00Z")
	marker := create("processing", "accept", "2026-10-19T02:00:00Z")
	db.Exec(`UPDATE activity_outbox SET event_payload=jsonb_set(jsonb_set(event_payload,'{feedbackDelivery}','{"status":"done"}'),'{objectId}','"activation-elsewhere"') WHERE id=?`, marker)
	recent := create("", "auto_advance", "2026-10-19T03:00:00Z")
	dispatchFeedbackNotifications(ctx, service, 10)
	if sent != 1 {
		t.Fatalf("post-activation old automatic producer dropped or history replayed: sent=%d", sent)
	}
	var received string
	db.Raw(`SELECT event_payload#>>'{feedbackDelivery,receipts,qc}' FROM activity_outbox WHERE id=?`, recent).Scan(&received)
	if received != "om_legacy_auto" {
		t.Fatal("legacy automatic event has no receipt", received)
	}
	var untouched bool
	db.Raw(`SELECT event_payload->'feedbackDelivery' IS NULL FROM activity_outbox WHERE id=?`, old).Scan(&untouched)
	if !untouched {
		t.Fatal("historical auto notice replayed")
	}
	dispatchFeedbackNotifications(ctx, service, 10)
	if sent != 1 {
		t.Fatal("legacy automatic receipt repeated")
	}
}

func TestFeedbackNotificationDeliveryPostgresLegacyTextConsumerCannotTakeCardIntent(t *testing.T) {
	db := feedbackProgressionTestDB(t)
	ctx := context.Background()
	db.Exec("TRUNCATE activity_outbox")
	var types []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "tenant_access_token") {
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"test","expire":7200}`)
			return
		}
		var payload map[string]string
		json.NewDecoder(r.Body).Decode(&payload)
		types = append(types, payload["msg_type"])
		if payload["msg_type"] == "interactive" && (!strings.Contains(payload["content"], "关联项状态已变化") || !strings.Contains(payload["content"], "gate-codriver-test.gatexsecurity.com")) {
			t.Error("card lost association-change reason or test link")
		}
		fmt.Fprint(w, `{"code":0,"data":{"message_id":"om_card_only"}}`)
	}))
	defer server.Close()
	client := larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: server.URL, AppID: "test", AppSecret: "test"})
	service := &svc.ServiceContext{DefaultDB: db, ModelStores: svc.ModelStores{UsersModel: feedbackNotifyUsers{}}, FeedbackRepo: feedbackNotifyRepo{}, BusinessScopeRepo: &feedbackNotifyScope{allowed: true}, RoleAssignmentsModel: feedbackNotifyRoles{}, LarkOpenAPIClient: client}
	command := CreateActivityEventCommand{ObjectType: "feedback", ObjectID: "f", DedupeKey: "feedback:f:linked", FeedbackNotification: &FeedbackNotification{SpaceID: "s", FeedbackNo: "FB-239", Action: "linked_status_changed", Stage: "processing", BaseURL: "https://gate-codriver-test.gatexsecurity.com", RecipientIDs: []string{"qc"}}}
	raw, err := json.Marshal(command)
	if err != nil {
		t.Fatal(err)
	}
	row, err := repo.NewActivityOutboxRepository(db).Create(ctx, repo.CreateActivityOutboxInput{OperationID: uuid.NewString(), EventPayload: raw})
	if err != nil {
		t.Fatal(err)
	}
	// The older activity consumer reads the same persisted event first. Its
	// original ABI knows only feedbackNotification and otherwise writes activity.
	var legacy struct {
		Notice *FeedbackNotification `json:"feedbackNotification"`
	}
	if err = json.Unmarshal(row.EventPayload, &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.Notice != nil {
		if _, err = client.SendMessageWithUUID(ctx, "ou_qc", "open_id", "text", `{"text":"反馈 FB-239 · 关联项状态已变化"}`, "legacy-operation"); err != nil {
			t.Fatal(err)
		}
	}
	if err = db.Exec("UPDATE activity_outbox SET status='done' WHERE id=?", row.ID).Error; err != nil {
		t.Fatal(err)
	}
	dispatchFeedbackNotifications(ctx, service, 10)
	dispatchFeedbackNotifications(ctx, service, 10)
	if len(types) != 1 || types[0] != "interactive" {
		t.Fatalf("mixed consumer versions sent text or duplicate notification: %v", types)
	}
	var receipt string
	db.Raw(`SELECT event_payload#>>'{feedbackDelivery,receipts,qc}' FROM activity_outbox WHERE id=?`, row.ID).Scan(&receipt)
	if receipt != "om_card_only" {
		t.Fatalf("card delivery lost durable receipt: %s", receipt)
	}
}

func TestFeedbackNotificationDeliveryPostgresDedupesLegacyTimezone(t *testing.T) {
	db := feedbackProgressionTestDB(t)
	ctx := context.Background()
	if err := db.Exec("TRUNCATE activity_outbox").Error; err != nil {
		t.Fatal(err)
	}
	messages := map[string]string{}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "tenant_access_token") {
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"test","expire":7200}`)
			return
		}
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if payload["msg_type"] != "interactive" {
			t.Error("legacy payload fell back to text")
		}
		calls++
		key := payload["uuid"]
		if messages[key] == "" {
			messages[key] = "om_" + key
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]string{"message_id": messages[key]}})
	}))
	defer server.Close()
	service := &svc.ServiceContext{DefaultDB: db, ModelStores: svc.ModelStores{UsersModel: feedbackNotifyUsers{}}, FeedbackRepo: feedbackNotifyRepo{}, BusinessScopeRepo: &feedbackNotifyScope{allowed: true}, RoleAssignmentsModel: feedbackNotifyRoles{}, LarkOpenAPIClient: larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: server.URL, AppID: "test", AppSecret: "test"})}
	at, _ := time.Parse(time.RFC3339Nano, "2026-10-19T08:27:30.902837Z")
	ids := []string{}
	for _, legacy := range []bool{false, true} {
		timestamp := at
		if legacy {
			timestamp = timestamp.In(time.FixedZone("CST", 8*3600))
		}
		targets := []repo.FeedbackDependency{{ID: "bug", Kind: "bug", Status: "reopened", UpdatedAt: timestamp}}
		notice := &FeedbackNotification{SpaceID: "s", FeedbackNo: "FB-246", Stage: "processing", Action: "linked_status_changed", RecipientIDs: []string{"qc"}, BaseURL: "https://gate-codriver-test.gatexsecurity.com"}
		if legacy {
			notice.Stage = ""
		}
		command := CreateActivityEventCommand{ObjectType: "feedback", ObjectID: "f", ActionType: "linked_status_changed", DedupeKey: "feedback:f:2:codrive-state:" + feedbackDependencyRevision(targets) + ":linked_status_changed", FeedbackNotification: notice, Detail: &ActivityEventDetailInput{DetailTarget: map[string]any{"dependencies": targets, "processing_generation": 2, "handlers": []string{"qc"}}}}
		raw, _ := json.Marshal(command)
		if legacy {
			var payload map[string]json.RawMessage
			_ = json.Unmarshal(raw, &payload)
			payload["feedbackNotification"] = payload["feedbackCardNotification"]
			delete(payload, "feedbackCardNotification")
			raw, _ = json.Marshal(payload)
		}
		row, err := repo.NewActivityOutboxRepository(db).Create(ctx, repo.CreateActivityOutboxInput{OperationID: uuid.NewString(), EventPayload: raw})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, row.ID)
	}
	dispatchFeedbackNotifications(ctx, service, 10)
	if calls != 2 || len(messages) != 1 {
		t.Fatalf("one source transition generated %d provider messages from %d intents", len(messages), calls)
	}
	receipts := map[string]bool{}
	for _, id := range ids {
		var receipt string
		db.Raw(`SELECT event_payload#>>'{feedbackDelivery,receipts,qc}' FROM activity_outbox WHERE id=?`, id).Scan(&receipt)
		if receipt == "" {
			t.Fatal("missing receipt")
		}
		receipts[receipt] = true
	}
	if len(receipts) != 1 {
		t.Fatalf("legacy/new receipt identity differs: %v", receipts)
	}
	dispatchFeedbackNotifications(ctx, service, 10)
	if calls != 2 {
		t.Fatal("completed delivery replayed")
	}
}
