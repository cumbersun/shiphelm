package logic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/logx"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
)

func TestActivityCollabCommentCardLayout(t *testing.T) {
	l := newActivityNotifyLogic()
	const requirementID = "6489da2f-d8fa-4515-b0f3-a633c328b509"
	l.svcCtx.RequirementsModel = &activityNotifyRequirementsModel{
		requirement: &model.Requirements{Id: requirementID, Title: "测试任务", RequirementNo: "REQ-4373"},
		spaceByReq:  map[string]string{requirementID: "6c6c376f-d0c1-49e3-a708-64c7b11f43fc"},
	}
	card, err := l.buildCollabCommentCard(activityCommentDocument{
		ObjectType: string(types.ActivityObjectTypeRequirement),
		ObjectID:   requirementID,
		Author:     activityEventActor{Name: "Rock-Codrive-BE-WEB3"},
		Content:    activityContentDocument{Format: "markdown", Raw: "测试一级同步\n下一行"},
	})
	if err != nil {
		t.Fatal(err)
	}
	const expected = `{
		"header":{
			"template":"blue",
			"title":{"tag":"plain_text","content":"测试任务"},
			"text_tag_list":[{"tag":"text_tag","text":{"tag":"plain_text","content":"REQ-4373"},"color":"turquoise"}],
			"subtitle":{"tag":"plain_text","content":"Rock-Codrive-BE-WEB3 发表评论"}
		},
		"elements":[
			{"tag":"markdown","content":"测试一级同步\n下一行"},
			{"tag":"action","actions":[{"tag":"button","type":"primary","text":{"tag":"plain_text","content":"查看需求"},
				"url":"https://gate-aicp-dev.gatexsecurity.com/project-space/requirements-v2?spaceId=6c6c376f-d0c1-49e3-a708-64c7b11f43fc&viewId=requirements_system_mine_created&previewRequirementId=6489da2f-d8fa-4515-b0f3-a633c328b509"}]}
		]
	}`
	var got, want map[string]any
	if err := json.Unmarshal([]byte(card), &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(expected), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("card=%s\nwant %s", card, expected)
	}
}

func TestActivityCollabDeliveryUsesCurrentBinding(t *testing.T) {
	group := types.ActivityCollabSyncGroup{ChatID: "oc_original", Name: "原群"}
	for _, tc := range []struct {
		name   string
		groups []types.ActivityCollabSyncGroup
		err    error
		want   string
		reason string
		sends  []string
	}{
		{"current binding", []types.ActivityCollabSyncGroup{group}, nil, "sent", "", []string{"oc_original"}},
		{"changed binding", []types.ActivityCollabSyncGroup{{ChatID: "oc_other"}}, nil, "failed", "targets_changed", nil},
		{"unbound", nil, nil, "failed", "targets_changed", nil},
		{"uncertain", []types.ActivityCollabSyncGroup{group}, context.DeadlineExceeded, "unknown", "send_timeout", []string{"oc_original"}},
		{"upstream HTTP failure", []types.ActivityCollabSyncGroup{group}, errors.New("lark send message status=503"), "unknown", "lark_http_503", []string{"oc_original"}},
		{"unclassified Lark code", []types.ActivityCollabSyncGroup{group}, errors.New("lark send message code=230001"), "unknown", "lark_230001", []string{"oc_original"}},
		{"missing Lark receipt", []types.ActivityCollabSyncGroup{group}, errors.New("lark send message response is missing message_id"), "unknown", "missing_message_id", []string{"oc_original"}},
		{"unclassified private error", []types.ActivityCollabSyncGroup{group}, errors.New("PRIVATE_REMOTE_BODY"), "unknown", "lark_send_error", []string{"oc_original"}},
		{"refused", []types.ActivityCollabSyncGroup{group}, &larkopenapi.MessageRateLimitError{}, "failed", "rate_limited", []string{"oc_original"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
			var sends []string
			result, reason := deliverActivityCollabGroup(context.Background(), group, "card", "uuid",
				func() ([]types.ActivityCollabSyncGroup, error) { return tc.groups, nil },
				func(_ context.Context, target, idType, msgType, card, uuid string) (string, error) {
					sends = append(sends, target)
					if idType != "chat_id" || msgType != "interactive" || card != "card" || uuid != "uuid" {
						t.Fatal("send must use the durable intent")
					}
					if tc.err != nil {
						return "", tc.err
					}
					return "om_receipt", nil
				}, func() time.Time { return now })
			if result.State != tc.want || reason != tc.reason || !reflect.DeepEqual(sends, tc.sends) {
				t.Fatalf("result=%+v reason=%q sends=%v", result, reason, sends)
			}
			if tc.want == "sent" && (result.MessageID != "om_receipt" || !result.SentAt.Equal(now)) {
				t.Fatal("missing receipt")
			}
		})
	}
	result, reason := deliverActivityCollabGroup(context.Background(), group, "card", "uuid",
		func() ([]types.ActivityCollabSyncGroup, error) { return nil, errors.New("DB unavailable") },
		func(context.Context, string, string, string, string, string) (string, error) {
			t.Fatal("must not send after binding read error")
			return "", nil
		}, time.Now)
	if result.State != "failed" || reason != "binding_unavailable" {
		t.Fatalf("binding read failure was %s (%s)", result.State, reason)
	}
}

type collabDeliveryTestStore struct {
	*fakeActivityStore
	mu sync.Mutex
}

func (s *collabDeliveryTestStore) GetComment(ctx context.Context, itemType, id string) (activityCommentDocument, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fakeActivityStore.GetComment(ctx, itemType, id)
}

func (s *collabDeliveryTestStore) LookupComment(ctx context.Context, itemType, id string) (activityCommentDocument, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fakeActivityStore.LookupComment(ctx, itemType, id)
}

func (s *collabDeliveryTestStore) SaveCollabDelivery(_ context.Context, doc activityCommentDocument, next activityCollabDelivery, requireLive bool) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.comments {
		current := &s.comments[i]
		if current.ID != doc.ID || current.ItemType != doc.ItemType || current.Author.ID != doc.Author.ID || (requireLive && current.DeletedAt != nil) {
			continue
		}
		if current.CollabDelivery == nil && doc.CollabDelivery == nil || current.CollabDelivery != nil && doc.CollabDelivery != nil && current.CollabDelivery.Version == doc.CollabDelivery.Version {
			current.CollabDelivery = &next
			return true, nil
		}
	}
	return false, nil
}

func TestActivityCollabFeedbackPartialRetry(t *testing.T) {
	var logs bytes.Buffer
	oldWriter := logx.Reset()
	logx.SetWriter(logx.NewWriter(&logs))
	defer logx.SetWriter(oldWriter)

	db, mock, closeDB := newContextV2PostgresTestDB(t)
	defer closeDB()
	expectGroups := func(n int) {
		for i := 0; i < n; i++ {
			mock.ExpectQuery(`FROM "feedback_chat_bindings"`).WithArgs("feedback-a").
				WillReturnRows(sqlmock.NewRows([]string{"chat_id", "chat_name"}).AddRow("oc_a", "A").AddRow("oc_b", "B"))
		}
	}
	var mu sync.Mutex
	var sends []string
	var receivedUUIDs []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"test","expire":7200}`)
			return
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		sends = append(sends, body["receive_id"])
		receivedUUIDs = append(receivedUUIDs, body["uuid"])
		if len(sends) == 2 {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"code":230002}`)
			return
		}
		if len(sends) == 3 {
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"code":99991400}`)
			return
		}
		fmt.Fprint(w, `{"code":0,"data":{"message_id":"om_sent"}}`)
	}))
	defer server.Close()
	l, store := feedbackActivityLogic("reader", []string{"space-a"})
	store.comments[0].Author.Type = activityActorUser
	l.store = &collabDeliveryTestStore{fakeActivityStore: store}
	l.svcCtx.DefaultDB = db
	l.svcCtx.Config.LarkChat.CommentSyncEnabled = true
	l.svcCtx.Config.LarkNotify.BoardBaseURL = "https://codrive.example"
	l.svcCtx.LarkOpenAPIClient = larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: server.URL, AppID: "test", AppSecret: "test"})

	drain := func(chatID string) {
		t.Helper()
		err := l.sendCollabCommentGroup(l.store.(activityCollabDeliveryStore), "comment", "comment-a",
			types.ActivityCollabSyncGroup{ChatID: chatID}, l.svcCtx.LarkOpenAPIClient)
		if err != nil {
			t.Fatal(err)
		}
	}
	expectGroups(3)
	request := types.ActivityCollabSyncRequest{TargetChatIDs: []string{"oc_b", "oc_a"}}
	got, err := l.SyncCollabComment("comment", "comment-a", request)
	if err != nil || len(got.Targets) != 2 || got.Targets[0].State != "pending" || got.Targets[1].State != "pending" {
		t.Fatalf("first status=%+v err=%v", got, err)
	}
	drain("oc_a")
	drain("oc_b")
	expectGroups(1)
	got, err = l.SyncCollabComment("comment", "comment-a", request)
	if err != nil || got.Targets[0].State != "sent" || got.Targets[1].State != "failed" {
		t.Fatalf("first outcomes=%+v err=%v", got, err)
	}
	expectGroups(2)
	request.RetryGenerations = map[string]int64{"oc_b": got.Targets[1].Generation}
	got, err = l.SyncCollabComment("comment", "comment-a", request)
	if err != nil || got.Targets[1].State != "pending" {
		t.Fatalf("retry status=%+v err=%v", got, err)
	}
	drain("oc_b")
	expectGroups(1)
	got, err = l.SyncCollabComment("comment", "comment-a", request)
	if err != nil || got.Targets[1].State != "failed" || got.Targets[1].Failure != "rate_limited" {
		t.Fatalf("first retry outcomes=%+v err=%v", got, err)
	}
	expectGroups(2)
	request.RetryGenerations["oc_b"] = got.Targets[1].Generation
	got, err = l.SyncCollabComment("comment", "comment-a", request)
	if err != nil || got.Targets[1].State != "pending" {
		t.Fatalf("second retry status=%+v err=%v", got, err)
	}
	drain("oc_b")
	expectGroups(1)
	got, err = l.SyncCollabComment("comment", "comment-a", request)
	if err != nil || got.Targets[1].State != "sent" {
		t.Fatalf("replayed retry status=%+v err=%v", got, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(sends, []string{"oc_a", "oc_b", "oc_b", "oc_b"}) ||
		receivedUUIDs[1] == receivedUUIDs[2] || receivedUUIDs[2] == receivedUUIDs[3] {
		t.Fatalf("sends=%v UUIDs=%v", sends, receivedUUIDs)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	type failureLog struct {
		Content    string `json:"content"`
		CommentID  string `json:"comment_id"`
		RetryCount *int   `json:"retry_count"`
		Reason     string `json:"reason"`
	}
	var failures []failureLog
	for _, line := range bytes.Split(logs.Bytes(), []byte("\n")) {
		var entry failureLog
		if json.Unmarshal(line, &entry) == nil && entry.Content == "activity collaboration delivery failed" {
			failures = append(failures, entry)
		}
	}
	if len(failures) != 2 {
		t.Fatalf("got %d delivery failure logs, want 2", len(failures))
	}
	for i, reason := range []string{"lark_230002", "rate_limited"} {
		entry := failures[i]
		if entry.CommentID != "comment-a" || entry.RetryCount == nil || *entry.RetryCount != i || entry.Reason != reason {
			t.Fatalf("failure log %d = %+v, want comment-a, retry count %d, reason %s", i, entry, i, reason)
		}
	}
}

func TestActivityCollabMongoClaimRequiresVersionAndLiveItem(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("conditional update", func(mt *mtest.T) {
		store := newMongoActivityStore(mt.DB).(*mongoActivityStore)
		doc := activityCommentDocument{ID: "c1", ItemType: "comment", Author: activityEventActor{ID: "u1"}, CollabDelivery: &activityCollabDelivery{Version: 4}}
		mt.AddMockResponses(mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 0}, bson.E{Key: "nModified", Value: 0}))
		next := activityCollabDelivery{Version: 5, Targets: []activityCollabDeliveryRow{
			{State: "sending", UUID: "intent", ReplyMessageID: "om_parent"},
		}}
		saved, err := store.SaveCollabDelivery(context.Background(), doc, next, true)
		if err != nil || saved {
			mt.Fatalf("unmatched claim saved=%v err=%v", saved, err)
		}
		update := mt.GetStartedEvent().Command.Lookup("updates").Array().Index(0).Value().Document()
		filter := update.Lookup("q").Document()
		if filter.Lookup("id").StringValue() != "c1" || filter.Lookup("author.id").StringValue() != "u1" ||
			filter.Lookup("collab_sync.version").Int64() != 4 || filter.Lookup("deleted_at").Document().Lookup("$exists").Boolean() {
			mt.Fatalf("unexpected claim filter %v", filter)
		}
		data := update.Lookup("u").Document().Lookup("$set").Document()
		delivery := data.Lookup("collab_sync").Document()
		if version := delivery.Lookup("version").Int64(); version != 5 {
			mt.Fatalf("new version=%d", version)
		}
		target := delivery.Lookup("targets").Array().Index(0).Value().Document()
		if target.Lookup("uuid").StringValue() != "intent" || target.Lookup("reply_message_id").StringValue() != "om_parent" {
			mt.Fatal("message target and UUID must be stored in the same claim")
		}
	})
}

func TestActivityCollabConcurrentCallsShareOneSend(t *testing.T) {
	db, mock, closeDB := newContextV2PostgresTestDB(t)
	defer closeDB()
	for i := 0; i < 3; i++ {
		mock.ExpectQuery(`FROM "feedback_chat_bindings"`).WithArgs("feedback-a").
			WillReturnRows(sqlmock.NewRows([]string{"chat_id", "chat_name"}).AddRow("oc_a", "A"))
	}

	sendStarted := make(chan struct{}, 2)
	allowReceipt := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"test","expire":7200}`)
			return
		}
		sendStarted <- struct{}{}
		<-allowReceipt
		fmt.Fprint(w, `{"code":0,"data":{"message_id":"om_sent"}}`)
	}))
	defer server.Close()

	l, store := feedbackActivityLogic("reader", []string{"space-a"})
	store.comments[0].Author.Type = activityActorUser
	l.store = &collabDeliveryTestStore{fakeActivityStore: store}
	l.svcCtx.DefaultDB = db
	l.svcCtx.Config.LarkChat.CommentSyncEnabled = true
	l.svcCtx.Config.LarkNotify.BoardBaseURL = "https://codrive.example"
	l.svcCtx.LarkOpenAPIClient = larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: server.URL, AppID: "test", AppSecret: "test"})
	request := types.ActivityCollabSyncRequest{TargetChatIDs: []string{"oc_a"}}

	if _, err := l.SyncCollabComment("comment", "comment-a", request); err != nil {
		close(allowReceipt)
		t.Fatal(err)
	}
	first := make(chan error, 1)
	go func() {
		first <- l.sendCollabCommentGroup(l.store.(activityCollabDeliveryStore), "comment", "comment-a",
			types.ActivityCollabSyncGroup{ChatID: "oc_a"}, l.svcCtx.LarkOpenAPIClient)
	}()
	select {
	case <-sendStarted:
	case err := <-first:
		close(allowReceipt)
		t.Fatalf("first request ended before send: %v", err)
	case <-time.After(5 * time.Second):
		close(allowReceipt)
		t.Fatal("sender did not start")
	}
	repeated, err := l.SyncCollabComment("comment", "comment-a", request)
	close(allowReceipt)
	if err != nil || len(repeated.Targets) != 1 || repeated.Targets[0].State != "sending" {
		t.Fatalf("repeat status=%+v err=%v", repeated, err)
	}
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if len(sendStarted) != 0 {
		t.Fatal("a concurrent request sent a duplicate")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestActivityCollabPublishFailureKeepsCommentAndReplays(t *testing.T) {
	l, store := feedbackActivityLogic("reader", []string{"space-a"})
	l.store = &collabDeliveryTestStore{fakeActivityStore: store}
	req := &types.CreateActivityCommentRequest{
		ObjectType: "feedback", ObjectID: "feedback-a", Content: "已处理", ContentFormat: "markdown",
		ClientRequestID: "publish-test-key", CollabSync: &types.ActivityCollabSyncOnPublish{TargetChatIDs: []string{"oc_a"}},
	}
	first, err := l.CreateComment(req)
	if err != nil || first.CollabSync == nil || first.CollabSync.Failure != "unavailable" {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	next, err := l.CreateComment(req)
	if err != nil || next.ID != first.ID || len(store.inserted) != 1 {
		t.Fatalf("replay=%+v err=%v inserted=%d", next, err, len(store.inserted))
	}
	req.Content = "另一条评论"
	if _, err := l.CreateComment(req); !errors.Is(err, ErrActivityConflict) {
		t.Fatalf("changed request should conflict, got %v", err)
	}
}

func TestActivityCollabReplyCannotSync(t *testing.T) {
	l, store := feedbackActivityLogic("reader", []string{"space-a"})
	store.comments[0].Author.ID = "other-author"
	req := &types.CreateActivityReplyRequest{
		Content: "回复正文", ContentFormat: "markdown", ClientRequestID: "publish-reply-key",
		CollabSync: &types.ActivityCollabSyncOnPublish{TargetChatIDs: []string{"oc_a"}},
	}
	if reply, err := l.CreateReply("comment", "comment-a", req); !errors.Is(err, ErrActivityInvalidRequest) || reply != nil || len(store.inserted) != 0 {
		t.Fatalf("reply with sync option: reply=%+v err=%v inserted=%d", reply, err, len(store.inserted))
	}
	req.CollabSync = nil
	reply, err := l.CreateReply("comment", "comment-a", req)
	if err != nil || reply == nil || len(store.inserted) != 1 || store.inserted[0].PublishCollab != nil {
		t.Fatalf("ordinary reply: reply=%+v err=%v inserted=%d", reply, err, len(store.inserted))
	}
}

func TestActivityCollabWorkerSkipsPreviouslyQueuedReply(t *testing.T) {
	doc := activityCommentDocument{ItemType: types.ActivityItemTypeReply, CollabDelivery: &activityCollabDelivery{
		Targets: []activityCollabDeliveryRow{{ChatID: "oc_a", State: "pending"}},
	}}
	// No authorization store or sender may be accessed for this reply.
	if err := processActivityCollabDocument(context.Background(), nil, nil, doc); err != nil {
		t.Fatalf("process reply: %v", err)
	}
	if doc.CollabDelivery.Targets[0].State != "pending" {
		t.Fatal("legacy delivery record was changed")
	}
}

func TestActivityCollabRecoveryWindow(t *testing.T) {
	first := time.Date(2026, 11, 24, 1, 0, 0, 0, time.UTC)
	row := activityCollabDeliveryRow{State: "sending", StartedAt: first, UUID: "same"}
	for _, tc := range []struct {
		offset time.Duration
		action string
	}{
		{time.Second, ""},
		{time.Minute, "resume"},
		{50 * time.Minute, "stop"},
	} {
		if got := activityCollabNextAction(row, first.Add(tc.offset)); got != tc.action {
			t.Errorf("after %s got %q, want %q", tc.offset, got, tc.action)
		}
	}
}

func TestActivityCollabReconciliationRequiresAdminAndUnknownGeneration(t *testing.T) {
	l, store := feedbackActivityLogic("reader", []string{"space-a"})
	l.store = &collabDeliveryTestStore{fakeActivityStore: store}
	store.comments[0].CollabDelivery = &activityCollabDelivery{
		Version: 7, Targets: []activityCollabDeliveryRow{{
			ChatID: "oc_a", Generation: 3, State: "unknown", StartedAt: l.now().Add(-time.Hour),
		}},
	}
	req := types.ActivityCollabReconcileRequest{
		ChatID: "oc_a", Generation: 3, Outcome: "delivered", MessageID: "om_verified",
		SentAt: l.now().Add(-55 * time.Minute).UnixMilli(), Evidence: "verified incident acceptance",
	}
	if err := l.ReconcileActivityCollab("comment", "comment-a", req); !errors.Is(err, ErrPermAuditLogAdmin) {
		t.Fatalf("regular author reconciliation: %v", err)
	}
	l.ctx = context.WithValue(l.ctx, ctxkey.PermissionDataKey, map[string]any{"is_system_admin": true})
	old := req
	old.Generation = 2
	if err := l.ReconcileActivityCollab("comment", "comment-a", old); !errors.Is(err, ErrActivityConflict) {
		t.Fatalf("stale reconciliation: %v", err)
	}
	if err := l.ReconcileActivityCollab("comment", "comment-a", req); err != nil {
		t.Fatal(err)
	}
	delivery := store.comments[0].CollabDelivery
	if delivery.Targets[0].State != "sent" || delivery.Targets[0].MessageID != req.MessageID ||
		len(delivery.Reconciliations) != 1 || delivery.Reconciliations[0].OperatorID != "reader" {
		t.Fatalf("unexpected reconciliation result: %+v", delivery)
	}
	if err := l.ReconcileActivityCollab("comment", "comment-a", req); !errors.Is(err, ErrActivityConflict) {
		t.Fatalf("terminal reconciliation: %v", err)
	}
}
