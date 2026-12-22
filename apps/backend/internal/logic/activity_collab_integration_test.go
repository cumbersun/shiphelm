package logic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type collabITUser struct{ model.UsersModel }

func (collabITUser) FindOne(_ context.Context, id string) (*model.Users, error) {
	return &model.Users{Id: id, Username: "验收作者"}, nil
}

func (collabITUser) FindByIDs(_ context.Context, ids []string) ([]*model.Users, error) {
	var users []*model.Users
	for _, id := range ids {
		users = append(users, &model.Users{Id: id, Username: "验收用户"})
	}
	return users, nil
}

type collabITDeletedUser struct{ model.UsersModel }

func (collabITDeletedUser) FindOne(context.Context, string) (*model.Users, error) {
	return nil, model.ErrNotFound
}

type collabITRoles struct{ model.RoleAssignmentsModel }

func (collabITRoles) IsSystemAdmin(context.Context, string) (bool, error) { return true, nil }

func TestActivityCollabIntegrationRecoversAttachmentCommitAndSend(t *testing.T) {
	mongoURL, pgURL := os.Getenv("ACTIVITY_COLLAB_MONGO_URI"), os.Getenv("ACTIVITY_COLLAB_POSTGRES_DSN")
	if mongoURL == "" || pgURL == "" {
		t.Skip("requires isolated MongoDB and PostgreSQL")
	}
	for _, raw := range []string{mongoURL, pgURL} {
		u, err := url.Parse(raw)
		if err != nil || !net.ParseIP(u.Hostname()).IsLoopback() {
			t.Fatal("integration test requires explicitly isolated loopback databases")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(mongoURL))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(context.Background())
	mongoDB := client.Database("collab_integration_" + uuid.NewString())
	defer mongoDB.Drop(context.Background())

	pg, err := gorm.Open(postgres.Open(pgURL), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	var dbName string
	if err := pg.Raw("SELECT current_database()").Scan(&dbName).Error; err != nil || dbName != "collab_integration" {
		t.Fatalf("refusing database %q: %v", dbName, err)
	}
	for _, file := range []string{"add_activity_attachments.sql", "add_lark_chat_bindings.sql"} {
		ddl, err := os.ReadFile("../../sql/migrations/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if err := pg.Exec(string(ddl)).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := pg.Exec("CREATE TABLE IF NOT EXISTS projects (id uuid PRIMARY KEY, name text, project_no int, deleted_at timestamptz)").Error; err != nil {
		t.Fatal(err)
	}
	project, author, attachment := uuid.NewString(), uuid.NewString(), uuid.NewString()
	group := "oc_" + uuid.NewString()
	for _, sql := range []struct {
		query string
		args  []any
	}{
		{"INSERT INTO projects (id,name,project_no) VALUES (?, '验收项目', 73)", []any{project}},
		{"INSERT INTO lark_chat_bindings (object_type,object_id,chat_id,chat_name,created_by) VALUES ('project',?,?, '验收群',?)", []any{project, group, author}},
		{"INSERT INTO storage_objects (id,bucket,object_key,status,created_by,size_bytes) VALUES (?, 'acceptance', ?, 'DRAFT', ?, 10)", []any{attachment, attachment, author}},
	} {
		if err := pg.Exec(sql.query, sql.args...).Error; err != nil {
			t.Fatal(err)
		}
	}

	var mu sync.Mutex
	var requestUUIDs, payloads []string
	lark := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"local","expire":7200}`)
			return
		}
		var request map[string]string
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if request["receive_id"] != group {
			t.Errorf("wrong chat: %s", request["receive_id"])
		}
		requestUUIDs = append(requestUUIDs, request["uuid"])
		payloads = append(payloads, request["content"])
		if len(requestUUIDs) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		fmt.Fprint(w, `{"code":0,"data":{"message_id":"om_acceptance"}}`)
	}))
	defer lark.Close()

	service := &svc.ServiceContext{
		DefaultDB: pg, MongoDB: mongoDB,
		ProjectRepo:          &readScopeProjectRepo{row: repo.ProjectRecord{ID: project, SpaceID: "space-it"}},
		ModelStores:          svc.ModelStores{UsersModel: collabITUser{}},
		RoleAssignmentsModel: collabITRoles{}, StorageClient: attachmentBindingStorage{},
		LarkOpenAPIClient: larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: lark.URL, AppID: "app-test", AppSecret: "test"}),
	}
	service.ActivityAttachmentsModel = attachmentBindingModel{}
	service.Config.LarkNotify.BoardBaseURL = "https://codrive.example"
	service.Config.LarkChat.CommentSyncEnabled = true

	now := time.Now().UTC().Truncate(time.Millisecond)
	doc := activityCommentDocument{
		ID: uuid.NewString(), ItemType: "comment", ObjectType: "project", ObjectID: project,
		Author:             activityEventActor{Type: activityActorUser, ID: author, Name: "验收作者"},
		Content:            activityContentDocument{Format: "markdown", Raw: "验收正文\n\n1. 打开需求\n   - 确认群名\n2. 点击重试"},
		PublishRequestHash: "stable-fingerprint", CreatedAt: now, OccurredAt: now,
		PublishCollab: &activityCollabPublishIntent{
			ChatIDs: []string{group}, NextAttempt: now,
			Attachments: []types.ActivityAttachmentInput{{StorageObjectID: attachment, FileName: "验收.txt"}},
		},
	}
	store := newMongoActivityStore(mongoDB).(*mongoActivityStore)
	if err := store.InsertComment(ctx, doc); err != nil {
		t.Fatal(err)
	}
	l := NewActivityLogic(context.WithValue(ctx, ctxkey.UserIDKey, author), service)
	if _, err := l.bindActivityAttachments(doc, doc.PublishCollab.Attachments); err != nil {
		t.Fatal(err)
	}
	if visible, err := store.ListComments(ctx, activityTimelineFilter{ObjectType: "project", ObjectID: project, PageSize: 20}); err != nil || len(visible) != 0 {
		t.Fatalf("uncommitted item visible: %v %v", len(visible), err)
	}
	runActivityCollabBatch(ctx, service, store, "publish_collab.next_attempt_at", recoverActivityCollabPublish)
	var count int64
	if err := pg.Table("activity_attachments").Where("item_id = ?", doc.ID).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("attachment count=%d err=%v", count, err)
	}
	ready, err := store.GetComment(ctx, doc.ItemType, doc.ID)
	if err != nil || !ready.PublishReady || ready.PublishCollab != nil || ready.CollabDelivery == nil || ready.CollabDelivery.Targets[0].State != "pending" {
		t.Fatalf("recovery did not queue the ready item: %+v err=%v", ready, err)
	}
	if _, err := store.comments.UpdateOne(ctx, bson.M{"id": doc.ID}, bson.M{"$set": bson.M{"content.raw": "已编辑正文", "edited": true}}); err != nil {
		t.Fatal(err)
	}

	legacyReply := activityCommentDocument{
		ID: uuid.NewString(), ItemType: types.ActivityItemTypeReply, ObjectType: doc.ObjectType, ObjectID: doc.ObjectID,
		ParentItemType: doc.ItemType, ParentItemID: doc.ID, Author: doc.Author, Content: doc.Content,
		ReplyRequestHash: "legacy-fingerprint", CreatedAt: now, OccurredAt: now,
		PublishCollab: &activityCollabPublishIntent{ChatIDs: []string{group}, NextAttempt: now},
	}
	if err := store.InsertComment(ctx, legacyReply); err != nil {
		t.Fatal(err)
	}
	runActivityCollabBatch(ctx, service, store, "publish_collab.next_attempt_at", recoverActivityCollabPublish)
	recoveredReply, err := store.GetComment(ctx, legacyReply.ItemType, legacyReply.ID)
	if err != nil || !recoveredReply.ReplyReady || recoveredReply.CollabDelivery != nil ||
		recoveredReply.PublishCollab == nil || !recoveredReply.PublishCollab.NextAttempt.IsZero() {
		t.Fatalf("legacy reply should become ready with no group delivery: %+v err=%v", recoveredReply, err)
	}
	// Emulate a reply already queued by an older version.
	queuedReply := recoveredReply
	queuedReply.ID = uuid.NewString()
	queuedReply.PublishCollab = nil
	if err := store.InsertComment(ctx, queuedReply); err != nil {
		t.Fatal(err)
	}
	if saved, err := store.SaveCollabDelivery(ctx, queuedReply, *ready.CollabDelivery, true); err != nil || !saved {
		t.Fatalf("seed legacy reply delivery: %v %v", saved, err)
	}
	runActivityCollabBatch(ctx, service, store, "collab_sync.next_attempt_at", processActivityCollabDocument)
	skippedReply, err := store.GetComment(ctx, queuedReply.ItemType, queuedReply.ID)
	if err != nil || skippedReply.CollabDelivery == nil || skippedReply.CollabDelivery.Targets[0].State != "pending" {
		t.Fatalf("worker must skip legacy reply: %+v err=%v", skippedReply, err)
	}
	first, err := store.GetComment(ctx, doc.ItemType, doc.ID)
	if err != nil || first.CollabDelivery.Targets[0].State != "sending" {
		t.Fatalf("expected uncertain send to be recoverable: %+v err=%v", first, err)
	}
	past := time.Now().Add(-time.Second)
	if _, err := store.comments.UpdateOne(ctx, bson.M{"id": doc.ID}, bson.M{"$set": bson.M{
		"collab_sync.next_attempt_at": past, "collab_sync.targets.0.lease_until": past,
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := mongoDB.Collection(activityCollabChatSlots).UpdateOne(ctx, bson.M{"_id": group}, bson.M{"$set": bson.M{"expires_at": past}}); err != nil {
		t.Fatal(err)
	}
	runActivityCollabBatch(ctx, service, store, "collab_sync.next_attempt_at", processActivityCollabDocument)
	runActivityCollabBatch(ctx, service, store, "collab_sync.next_attempt_at", processActivityCollabDocument)
	final, err := store.GetComment(ctx, doc.ItemType, doc.ID)
	if err != nil || final.CollabDelivery.Targets[0].MessageID != "om_acceptance" || !final.CollabDelivery.NextAttemptAt.IsZero() {
		t.Fatalf("missing confirmed receipt: %+v err=%v", final, err)
	}
	t.Run("screenshot comment retry with missing requirement on another worker", func(t *testing.T) {
		id := uuid.NewString()
		requirements := &activityNotifyRequirementsModel{
			requirement: &model.Requirements{Id: id, Title: "截图验收", RequirementNo: "REQ-TEST"},
			spaceByReq:  map[string]string{id: uuid.NewString()},
		}
		service.RequirementsModel = requirements
		if err := pg.Exec("INSERT INTO lark_chat_bindings (object_type,object_id,chat_id,chat_name,created_by) VALUES ('requirement',?,?, '验收群',?)", id, group, author).Error; err != nil {
			t.Fatal(err)
		}
		scoped, err := activityCollabAuthorContext(ctx, service, author)
		if err != nil {
			t.Fatal(err)
		}
		writer := NewActivityLogic(scoped, service)
		item, err := writer.CreateComment(&types.CreateActivityCommentRequest{
			ClientRequestID: uuid.NewString(), ObjectType: "requirement", ObjectID: id,
			Content: "<p>截图同步验收</p><img src='https://example.test/screenshot.png' />", ContentFormat: "html",
			CollabSync: &types.ActivityCollabSyncOnPublish{TargetChatIDs: []string{group}},
		})
		if err != nil || item == nil || item.CollabSync == nil || len(item.CollabSync.Targets) != 1 || item.CollabSync.Targets[0].State != "pending" {
			t.Fatalf("queue screenshot comment: %v", err)
		}
		expireChatSlot := func() {
			t.Helper()
			if _, err := mongoDB.Collection(activityCollabChatSlots).UpdateOne(ctx, bson.M{"_id": group}, bson.M{"$set": bson.M{"expires_at": past}}); err != nil {
				t.Fatal(err)
			}
		}
		expireChatSlot()
		var logs bytes.Buffer
		oldWriter := logx.Reset()
		logx.SetWriter(logx.NewWriter(&logs))
		defer logx.SetWriter(oldWriter)
		service.RequirementsModel = &activityNotifyRequirementsModel{}
		runActivityCollabBatch(ctx, service, store, "collab_sync.next_attempt_at", processActivityCollabDocument)
		failed, err := store.GetComment(ctx, item.ItemType, item.ID)
		if err != nil || failed.CollabDelivery == nil {
			t.Fatalf("read failed delivery: %v", err)
		}
		row := failed.CollabDelivery.Targets[0]
		if row.State != "failed" || row.Failure != "unavailable" || row.Generation != 1 || !row.StartedAt.IsZero() || row.MessageID != "" {
			t.Fatalf("unexpected delivery failure: %+v", row)
		}
		workerHost, err := os.Hostname()
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, line := range bytes.Split(logs.Bytes(), []byte("\n")) {
			var fields map[string]any
			if json.Unmarshal(line, &fields) == nil && fields["comment_id"] == item.ID &&
				fields["object_id"] == id && fields["detail"] == "requirement_not_found" &&
				fields["stage"] == "object_access" && fields["retry_count"] == float64(0) &&
				fields["worker_host"] == workerHost {
				found = true
			}
		}
		if !found {
			t.Error("missing structured diagnostic for the requirement lookup failure")
		}
		service.RequirementsModel = requirements
		retried, err := writer.SyncCollabComment(item.ItemType, item.ID, types.ActivityCollabSyncRequest{TargetChatIDs: []string{group}, RetryGenerations: map[string]int64{group: row.Generation}})
		if err != nil || retried == nil || len(retried.Targets) != 1 || retried.Targets[0].State != "pending" {
			t.Fatalf("retry did not enqueue: %v", err)
		}
		expireChatSlot()
		service.Config.LarkChat.CommentSyncEnabled = false
		service.RequirementsModel = &activityNotifyRequirementsModel{}
		runActivityCollabBatch(ctx, service, store, "collab_sync.next_attempt_at", processActivityCollabDocument)
		service.Config.LarkChat.CommentSyncEnabled = true
		service.RequirementsModel = requirements
		runActivityCollabBatch(ctx, service, store, "collab_sync.next_attempt_at", processActivityCollabDocument)
		runActivityCollabBatch(ctx, service, store, "collab_sync.next_attempt_at", processActivityCollabDocument)
		sent, err := store.GetComment(ctx, item.ItemType, item.ID)
		if err != nil || sent.CollabDelivery == nil || len(sent.CollabDelivery.Targets) != 1 || sent.CollabDelivery.Targets[0].State != "sent" || sent.CollabDelivery.Targets[0].MessageID != "om_acceptance" {
			t.Fatalf("missing retry receipt: %v", err)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(payloads) != 3 || !strings.Contains(payloads[2], "截图同步验收") || strings.Contains(payloads[2], "screenshot.png") {
			t.Error("expected one text card for the screenshot comment retry")
		}
	})

	// A separate item with an expired uncertain lease must settle without HTTP.
	expired := ready
	expired.ID = uuid.NewString()
	expired.CollabDelivery = nil
	if err := store.InsertComment(ctx, expired); err != nil {
		t.Fatal(err)
	}
	expiredAt := time.Now().Add(-51 * time.Minute)
	outstanding := activityCollabDelivery{
		Version: 1, Card: ready.CollabDelivery.Card, AppID: ready.CollabDelivery.AppID, BaseURL: ready.CollabDelivery.BaseURL,
		Targets: []activityCollabDeliveryRow{
			{ChatID: group, Name: "验收群", State: "sending", Generation: 2, StartedAt: expiredAt,
				LeaseUntil: expiredAt.Add(time.Minute), UUID: uuid.NewString()},
		},
	}
	if saved, err := store.SaveCollabDelivery(ctx, expired, outstanding, true); err != nil || !saved {
		t.Fatalf("create expired intent: %v %v", saved, err)
	}
	runActivityCollabBatch(ctx, service, store, "collab_sync.next_attempt_at", processActivityCollabDocument)
	stop, err := store.GetComment(ctx, expired.ItemType, expired.ID)
	if err != nil || stop.CollabDelivery.Targets[0].State != "unknown" || !stop.CollabDelivery.NextAttemptAt.IsZero() {
		t.Fatalf("expired intent was not parked: %+v err=%v", stop, err)
	}

	// The worker must load the author again even if the enqueue request was authorized.
	revoked := ready
	revoked.ID = uuid.NewString()
	revoked.CollabDelivery = nil
	if err := store.InsertComment(ctx, revoked); err != nil {
		t.Fatal(err)
	}
	outstanding.Targets = []activityCollabDeliveryRow{{ChatID: group, State: "pending"}}
	if saved, err := store.SaveCollabDelivery(ctx, revoked, outstanding, true); err != nil || !saved {
		t.Fatalf("create pending intent: %v %v", saved, err)
	}
	service.UsersModel = collabITDeletedUser{}
	runActivityCollabBatch(ctx, service, store, "collab_sync.next_attempt_at", processActivityCollabDocument)
	denied, err := store.GetComment(ctx, revoked.ItemType, revoked.ID)
	if err != nil || denied.CollabDelivery.Targets[0].State != "failed" {
		t.Fatalf("revoked author was not blocked: %+v err=%v", denied, err)
	}
	// Changing the real PostgreSQL binding between enqueue and send cannot retarget the message.
	service.UsersModel = collabITUser{}
	switched := ready
	switched.ID = uuid.NewString()
	switched.CollabDelivery = nil
	if err := store.InsertComment(ctx, switched); err != nil {
		t.Fatal(err)
	}
	if saved, err := store.SaveCollabDelivery(ctx, switched, outstanding, true); err != nil || !saved {
		t.Fatalf("create original-group intent: %v %v", saved, err)
	}
	if err := pg.Exec("UPDATE lark_chat_bindings SET chat_id = ? WHERE object_id = ?", "oc_replacement", project).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := mongoDB.Collection(activityCollabChatSlots).UpdateOne(ctx, bson.M{"_id": group}, bson.M{"$set": bson.M{"expires_at": past}}); err != nil {
		t.Fatal(err)
	}
	runActivityCollabBatch(ctx, service, store, "collab_sync.next_attempt_at", processActivityCollabDocument)
	changed, err := store.GetComment(ctx, switched.ItemType, switched.ID)
	if err != nil || changed.CollabDelivery.Targets[0].Failure != "targets_changed" {
		t.Fatalf("changed binding did not stop the send: %+v err=%v", changed, err)
	}

	t.Run("pre-queue failure survives timeline refresh and recovers", func(t *testing.T) {
		scoped, err := activityCollabAuthorContext(ctx, service, author)
		if err != nil {
			t.Fatal(err)
		}
		publishLogic := NewActivityLogic(scoped, service)
		boardURL := service.Config.LarkNotify.BoardBaseURL
		service.Config.LarkNotify.BoardBaseURL = ""
		request := &types.CreateActivityCommentRequest{
			ClientRequestID: uuid.NewString(), ObjectType: "project", ObjectID: project,
			Content: "暂不可用时仍发布评论", ContentFormat: "markdown",
			CollabSync: &types.ActivityCollabSyncOnPublish{TargetChatIDs: []string{"oc_replacement"}},
		}
		item, err := publishLogic.CreateComment(request)
		if err != nil || item.CollabSync == nil || item.CollabSync.Failure != "unavailable" {
			t.Fatalf("publish should return the saved comment and sync failure: %+v err=%v", item, err)
		}
		query := &types.ActivityTimelineQuery{
			ObjectType: "project", ObjectID: project, ItemTypes: "comment",
			IncludeReplyPreview: "false", IncludeCollabSyncTargets: true,
		}
		readStatus := func() *types.ActivityCollabSyncStatus {
			t.Helper()
			timeline, err := NewActivityLogic(scoped, service).ListTimeline(query)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range timeline.Items {
				if entry.ID == item.ID {
					return entry.CollabSync
				}
			}
			t.Fatal("published comment disappeared from timeline")
			return nil
		}
		if status := readStatus(); status == nil || status.Failure != "unavailable" || len(status.Targets) != 0 {
			t.Fatalf("timeline lost the pre-queue failure: %+v", status)
		}
		persisted, err := store.GetComment(ctx, item.ItemType, item.ID)
		if err != nil || persisted.PublishCollab == nil || persisted.PublishCollab.NextAttempt.IsZero() || persisted.CollabDelivery != nil {
			t.Fatalf("pre-queue failure should keep background recovery scheduled: %+v err=%v", persisted, err)
		}
		if err := recoverActivityCollabPublish(ctx, service, store, persisted); !errors.Is(err, ErrActivityCollabUnavailable) {
			t.Fatalf("expected the worker to encounter the same pre-queue failure: %v", err)
		}
		if status := readStatus(); status == nil || status.Failure != "unavailable" {
			t.Fatalf("worker retry lost the pre-queue failure: %+v", status)
		}
		service.Config.LarkNotify.BoardBaseURL = boardURL
		retried, err := publishLogic.CreateComment(request)
		if err != nil || retried.ID != item.ID || retried.CollabSync == nil || retried.CollabSync.Failure != "" ||
			len(retried.CollabSync.Targets) != 1 || retried.CollabSync.Targets[0].State != "pending" {
			t.Fatalf("same publish request should recover without creating another comment: %+v err=%v", retried, err)
		}
		if status := readStatus(); status == nil || status.Failure != "" || len(status.Targets) != 1 || status.Targets[0].State != "pending" {
			t.Fatalf("timeline did not replace the failure with the queued state: %+v", status)
		}
	})

	t.Run("manual pre-queue failure survives timeline refresh and can retry", func(t *testing.T) {
		scoped, err := activityCollabAuthorContext(ctx, service, author)
		if err != nil {
			t.Fatal(err)
		}
		logic := NewActivityLogic(scoped, service)
		item, err := logic.CreateComment(&types.CreateActivityCommentRequest{
			ObjectType: "project", ObjectID: project, Content: "手动同步失败回显", ContentFormat: "markdown",
		})
		if err != nil || item.CollabSync != nil {
			t.Fatalf("ordinary comment should have no sync status: %+v err=%v", item, err)
		}
		readStatus := func() *types.ActivityCollabSyncStatus {
			t.Helper()
			timeline, err := NewActivityLogic(scoped, service).ListTimeline(&types.ActivityTimelineQuery{
				ObjectType: "project", ObjectID: project, ItemTypes: "comment",
				IncludeReplyPreview: "false", IncludeCollabSyncTargets: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range timeline.Items {
				if entry.ID == item.ID {
					return entry.CollabSync
				}
			}
			t.Fatal("comment missing from timeline")
			return nil
		}
		staleRequest := types.ActivityCollabSyncRequest{TargetChatIDs: []string{group}}
		if _, err := logic.SyncCollabComment(item.ItemType, item.ID, staleRequest); !errors.Is(err, ErrActivityCollabTargetsChanged) {
			t.Fatalf("expected stale binding to reject the request: %v", err)
		}
		if status := readStatus(); status == nil || status.Failure != "manual_failed" || len(status.Targets) != 0 {
			t.Fatalf("timeline lost the first manual sync failure: %+v", status)
		}
		persisted, err := store.GetComment(ctx, item.ItemType, item.ID)
		if err != nil || persisted.CollabDelivery != nil || persisted.PublishCollab != nil {
			t.Fatalf("first manual failure must not schedule background work: %+v err=%v", persisted, err)
		}

		retried, err := logic.SyncCollabComment(item.ItemType, item.ID, types.ActivityCollabSyncRequest{TargetChatIDs: []string{"oc_replacement"}})
		if err != nil || retried == nil || retried.Failure != "" || len(retried.Targets) != 1 || retried.Targets[0].State != "pending" {
			t.Fatalf("manual retry did not queue: %+v err=%v", retried, err)
		}
		if _, err := logic.SyncCollabComment(item.ItemType, item.ID, staleRequest); !errors.Is(err, ErrActivityCollabTargetsChanged) {
			t.Fatalf("late stale request should still be rejected: %v", err)
		}
		if status := readStatus(); status == nil || status.Failure != "" || len(status.Targets) != 1 || status.Targets[0].State != "pending" {
			t.Fatalf("late stale request overwrote the queued status: %+v", status)
		}
	})

	t.Run("uncommitted comment is not a notification and recovered publish still notifies", func(t *testing.T) {
		scoped, err := activityCollabAuthorContext(ctx, service, author)
		if err != nil {
			t.Fatal(err)
		}
		publisher := NewActivityLogic(scoped, service)
		calls := 0
		publisher.mentionNotify = func(activityCommentDocument, types.ActivityTimelineItem) { calls++ }
		storageID, recipient := uuid.NewString(), uuid.NewString()
		if err := pg.Exec("INSERT INTO storage_objects (id,bucket,object_key,status,created_by,size_bytes) VALUES (?, 'acceptance', ?, 'DRAFT', ?, 10)", storageID, storageID, author).Error; err != nil {
			t.Fatal(err)
		}
		withSync := &types.CreateActivityCommentRequest{
			ClientRequestID: uuid.NewString(), ObjectType: "project", ObjectID: project,
			Content: "review pending comment", ContentFormat: "markdown", MentionedUserIDs: []string{recipient},
			Attachments: []types.ActivityAttachmentInput{{StorageObjectID: storageID, FileName: "review.txt"}},
			CollabSync:  &types.ActivityCollabSyncOnPublish{TargetChatIDs: []string{"oc_replacement"}},
		}
		storage := service.StorageClient
		service.StorageClient = nil
		_, err = publisher.CreateComment(withSync)
		service.StorageClient = storage
		if !errors.Is(err, ErrActivityStoreNotConfigured) {
			t.Fatalf("expected attachment dependency failure, got %v", err)
		}
		var pending activityCommentDocument
		if err := mongoDB.Collection(activityCommentsCollection).FindOne(ctx, bson.M{"content.raw": withSync.Content}).Decode(&pending); err != nil || pending.PublishReady {
			t.Fatalf("expected pending only: %v, %v", err, pending.PublishReady)
		}
		timeline, err := publisher.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "project", ObjectID: project, ItemTypes: "comment", IncludeReplyPreview: "false"})
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range timeline.Items {
			if item.ID == pending.ID {
				t.Fatal("pending item should be hidden from timeline")
			}
		}
		// The notification read model only relies on MongoDB for project mentions.
		inboxLogic := NewActivityLogic(ctx, &svc.ServiceContext{MongoDB: mongoDB})
		inbox, err := inboxLogic.NotificationGroups(recipient, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(inbox) != 0 {
			t.Errorf("unpublished comment missing in timeline was still emitted in notification center: %d notifications", len(inbox))
		}
		summary, err := inboxLogic.NotificationSummaryGroups(recipient, nil)
		if err != nil || len(summary) != 0 {
			t.Errorf("pending comment appeared in notification summary: %+v err=%v", summary, err)
		}
		recovered, err := publisher.CreateComment(withSync)
		if err != nil || recovered.ID != pending.ID {
			t.Fatalf("same request should recover original comment: %v", err)
		}
		inbox, err = inboxLogic.NotificationGroups(recipient, nil)
		if err != nil || len(inbox) != 1 || inbox[0].RootID != pending.ID {
			t.Errorf("expected one notification for the published comment: %+v %v", inbox, err)
		}
		replay, err := publisher.CreateComment(withSync)
		if err != nil || replay.ID != pending.ID {
			t.Fatalf("published replay should keep original comment: %v", err)
		}
		if calls != 1 {
			t.Errorf("recovering the original publish executed legacy mention notification %d times, expected 1", calls)
		}
		// Simulate a background worker that took a snapshot before the replay succeeded.
		if err := publisher.completeCollabPublish(&pending); err != nil || !pending.PublishReady || calls != 1 {
			t.Fatalf("stale recovery should find the published comment without another notification: ready=%v calls=%d err=%v", pending.PublishReady, calls, err)
		}
		normal, err := publisher.CreateComment(&types.CreateActivityCommentRequest{ObjectType: "project", ObjectID: project, Content: "normal unsynced activity", ContentFormat: "markdown", MentionedUserIDs: []string{recipient}})
		if err != nil || normal == nil {
			t.Fatalf("ordinary publication failed: %v", err)
		}
		if calls != 2 {
			t.Errorf("normal unsynced publication should add a notification, total: %d", calls)
		}
	})

	mu.Lock()
	defer mu.Unlock()
	intent := first.CollabDelivery.Targets[0].UUID
	if len(requestUUIDs) != 3 || intent == "" || !slices.Equal(requestUUIDs[:2], []string{intent, intent}) ||
		requestUUIDs[2] == intent || payloads[0] != payloads[1] ||
		!strings.Contains(payloads[0], `验收正文\n\n1. 打开需求\n    - 确认群名\n2. 点击重试`) || strings.Contains(payloads[0], "已编辑正文") {
		t.Fatalf("unexpected outbound requests or replay payload: %v", requestUUIDs)
	}
}
