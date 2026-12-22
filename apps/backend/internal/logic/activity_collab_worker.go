package logic

import (
	"context"
	"errors"
	"net/http"
	"os"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/middleware/permission"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const activityCollabChatSlots = "activity_collab_chat_slots"

func StartActivityCollabWorker(ctx context.Context, service *svc.ServiceContext) {
	if service.MongoDB == nil {
		return
	}
	store := newMongoActivityStore(service.MongoDB).(*mongoActivityStore)
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		indexed := false
		for {
			if service.Conf().LarkChat.CommentSyncEnabled {
				if !indexed {
					indexCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
					_, err := store.comments.Indexes().CreateMany(indexCtx, []mongo.IndexModel{
						{Keys: bson.D{{Key: "collab_sync.next_attempt_at", Value: 1}},
							Options: options.Index().SetName("activity_collab_due").SetSparse(true)},
						{Keys: bson.D{{Key: "publish_collab.next_attempt_at", Value: 1}},
							Options: options.Index().SetName("activity_collab_publish_due").SetSparse(true)},
					})
					if err == nil {
						_, err = store.db.Collection(activityCollabChatSlots).Indexes().CreateOne(indexCtx, mongo.IndexModel{
							Keys:    bson.D{{Key: "expires_at", Value: 1}},
							Options: options.Index().SetName("activity_collab_chat_slot_ttl").SetExpireAfterSeconds(0),
						})
					}
					cancel()
					indexed = err == nil
					if err != nil {
						logx.WithContext(ctx).Errorf("initialize activity collaboration worker: %v", err)
					}
				}
				if indexed && service.LarkOpenAPIClient.Ready() {
					runActivityCollabBatch(ctx, service, store, "publish_collab.next_attempt_at", recoverActivityCollabPublish)
					runActivityCollabBatch(ctx, service, store, "collab_sync.next_attempt_at", processActivityCollabDocument)
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func runActivityCollabBatch(ctx context.Context, service *svc.ServiceContext, store *mongoActivityStore, dueField string,
	process func(context.Context, *svc.ServiceContext, *mongoActivityStore, activityCommentDocument) error) {
	readCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	filter := bson.M{
		dueField:     bson.M{"$lte": time.Now().UTC()},
		"deleted_at": bson.M{"$exists": false},
	}
	if dueField == "collab_sync.next_attempt_at" {
		filter["item_type"] = types.ActivityItemTypeComment
	}
	cursor, err := store.comments.Find(readCtx, filter, options.Find().SetLimit(20).SetSort(bson.D{{Key: dueField, Value: 1}}))
	var docs []activityCommentDocument
	if err == nil {
		err = cursor.All(readCtx, &docs)
	}
	cancel()
	if err != nil {
		logx.WithContext(ctx).Errorf("read activity collaboration queue: %v", err)
		return
	}
	for _, doc := range docs {
		if ctx.Err() != nil || !service.Conf().LarkChat.CommentSyncEnabled {
			return
		}
		if err := process(ctx, service, store, doc); err != nil && !errors.Is(err, ErrActivityNotFound) {
			logx.WithContext(ctx).Errorf("process activity collaboration queue item=%s error_type=%T", doc.ID, err)
		}
	}
}

func recoverActivityCollabPublish(ctx context.Context, service *svc.ServiceContext, store *mongoActivityStore, doc activityCommentDocument) error {
	if doc.PublishCollab == nil || doc.CollabDelivery != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	scoped, err := activityCollabAuthorContext(ctx, service, doc.Author.ID)
	if err == nil {
		l := NewActivityLogic(scoped, service)
		l.store = store
		switch types.ActivityObjectType(doc.ObjectType) {
		case types.ActivityObjectTypeFeedback:
			err = l.authorizeFeedbackActivityMutation(doc.ObjectType, doc.ObjectID)
		case types.ActivityObjectTypeProject, types.ActivityObjectTypeRequirement:
			err = l.checkActivityCollabObjectRead(doc.ObjectType, doc.ObjectID)
		default:
			err = ErrActivityForbidden
		}
		if err == nil {
			err = l.completeCollabPublish(&doc)
		}
		// Finish publishing attachments on replies saved by older versions, then stop group delivery.
		if err == nil && doc.ItemType == types.ActivityItemTypeReply {
			return store.updateCollabPublishSchedule(ctx, doc, bson.M{"$unset": bson.M{"publish_collab.next_attempt_at": ""}})
		}
		if err == nil {
			_, err = l.syncCollabComment(doc.ItemType, doc.ID, types.ActivityCollabSyncRequest{TargetChatIDs: doc.PublishCollab.ChatIDs}, &doc)
		}
	}
	if err == nil {
		return nil
	}
	failure := "unavailable"
	nextAttempt := time.Now().Add(time.Minute)
	switch {
	case errors.Is(err, ErrActivityCollabTargetsChanged):
		failure = "targets_changed"
		nextAttempt = time.Time{}
	case errors.Is(err, ErrActivityForbidden), errors.Is(err, ErrActivityConflict):
		nextAttempt = time.Time{}
	}
	writeCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	updateErr := store.saveCollabPublishFailure(writeCtx, doc, failure, nextAttempt)
	return errors.Join(err, updateErr)
}

func processActivityCollabDocument(ctx context.Context, service *svc.ServiceContext, store *mongoActivityStore, doc activityCommentDocument) error {
	if doc.ItemType != types.ActivityItemTypeComment || doc.CollabDelivery == nil {
		return nil
	}
	for _, row := range doc.CollabDelivery.Targets {
		if ctx.Err() != nil || !service.Conf().LarkChat.CommentSyncEnabled {
			return nil
		}
		if activityCollabNextAction(row, time.Now()) == "" {
			continue
		}
		scopeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		scoped, err := activityCollabAuthorContext(scopeCtx, service, doc.Author.ID)
		if err != nil {
			cancel()
			if errors.Is(err, ErrActivityForbidden) {
				return closeUnavailableActivityCollab(ctx, store, doc, row.ChatID, "author_context", "author_access_unavailable", err)
			}
			return err
		}
		if activityCollabNextAction(row, time.Now()) != "stop" {
			available, err := store.takeActivityCollabChatSlot(scopeCtx, row.ChatID, time.Now())
			if err != nil || !available {
				cancel()
				if err != nil {
					return err
				}
				continue
			}
		}
		// Authorization data is resolved above; give the send its own timeout.
		sendCtx, stop := context.WithTimeout(context.WithoutCancel(scoped), 30*time.Second)
		stopOnShutdown := context.AfterFunc(ctx, stop)
		cancel()
		l := NewActivityLogic(sendCtx, service)
		l.store = store
		err = l.sendCollabCommentGroup(store, doc.ItemType, doc.ID, types.ActivityCollabSyncGroup{
			ChatID: row.ChatID, Name: row.Name,
		}, service.LarkOpenAPIClient)
		stopOnShutdown()
		stop()
		if err != nil {
			if errors.Is(err, ErrActivityForbidden) {
				return closeUnavailableActivityCollab(ctx, store, doc, row.ChatID, "object_access", "author_access_unavailable", err)
			}
			if errors.Is(err, ErrActivityCollabUnavailable) {
				return closeUnavailableActivityCollab(ctx, store, doc, row.ChatID, "sender_identity", "sender_identity_changed", err)
			}
			return err
		}
	}
	return nil
}

// Keep a short per-chat send slot shared by all instances. The unique Mongo
// _id makes simultaneous upserts contend without involving the delivery lease.
func (s *mongoActivityStore) takeActivityCollabChatSlot(ctx context.Context, chatID string, now time.Time) (bool, error) {
	_, err := s.db.Collection(activityCollabChatSlots).UpdateOne(ctx,
		bson.M{"_id": chatID, "expires_at": bson.M{"$lte": now}},
		bson.M{"$set": bson.M{"expires_at": now.Add(time.Second)}}, options.Update().SetUpsert(true))
	if mongo.IsDuplicateKeyError(err) {
		return false, nil
	}
	return err == nil, err
}

func activityCollabAuthorContext(ctx context.Context, service *svc.ServiceContext, authorID string) (context.Context, error) {
	if authorID == "" {
		return nil, activityCollabAccessDenial("author_id_missing")
	}
	if service.UsersModel == nil || service.RoleAssignmentsModel == nil || service.DefaultDB == nil {
		return nil, ErrActivityCollabUnavailable
	}
	user, err := service.UsersModel.FindOne(ctx, authorID)
	if errors.Is(err, model.ErrNotFound) || err == nil && user == nil {
		return nil, activityCollabAccessDenial("author_not_found")
	}
	if err != nil {
		return nil, err
	}
	if user.DeletedAt.Valid {
		return nil, activityCollabAccessDenial("author_deleted")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "/api/activity/timeline", nil)
	if err != nil {
		return nil, err
	}
	scope := &permission.ValidatorContext{Data: make(map[string]any)}
	role := permission.NewRoleValidator(service)
	if allowed, err := role.Validate(ctx, req, authorID, scope); err != nil {
		return nil, err
	} else if !allowed {
		return nil, activityCollabAccessDenial("role_access_denied")
	}
	isolation := permission.NewBusinessIsolationValidator(service)
	if !isolation.ShouldSkip(ctx, req, scope) {
		if service.BusinessScopeRepo == nil {
			return nil, ErrActivityCollabUnavailable
		}
		if allowed, err := isolation.Validate(ctx, req, authorID, scope); err != nil {
			return nil, err
		} else if !allowed {
			return nil, activityCollabAccessDenial("business_scope_access_denied")
		}
	}
	ctx = context.WithValue(ctx, ctxkey.UserIDKey, authorID)
	return context.WithValue(ctx, ctxkey.PermissionDataKey, scope.Data), nil
}

func closeUnavailableActivityCollab(ctx context.Context, store *mongoActivityStore, doc activityCommentDocument, chatID, stage, reason string, cause error) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	current, err := store.GetComment(ctx, doc.ItemType, doc.ID)
	if err != nil || current.CollabDelivery == nil {
		return err
	}
	next := *current.CollabDelivery
	for i, row := range next.Targets {
		if row.ChatID != chatID || activityCollabNextAction(row, time.Now()) == "" {
			continue
		}
		if row.State == "pending" {
			next.Targets[i].State = "failed"
			next.Targets[i].Generation++
			next.Targets[i].Failure = "unavailable"
		} else {
			next.Targets[i].State = "unknown"
		}
		next.Version++
		saved, err := store.SaveCollabDelivery(ctx, current, next, true)
		if saved {
			logger := activityCollabDeliveryLogger(ctx, current.ID, next.Targets[i].Generation)
			var denial activityCollabAccessDenial
			if errors.As(cause, &denial) {
				logger = logger.WithFields(logx.Field("detail", string(denial)))
			}
			if host, err := os.Hostname(); err == nil {
				logger = logger.WithFields(logx.Field("worker_host", host))
			}
			logger.Errorw("activity collaboration delivery failed",
				logx.Field("reason", reason), logx.Field("stage", stage),
				logx.Field("object_type", current.ObjectType), logx.Field("object_id", current.ObjectID))
		}
		return err
	}
	return nil
}
