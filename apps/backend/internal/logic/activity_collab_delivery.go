package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"go.mongodb.org/mongo-driver/bson"
)

const (
	activityCollabReceiptWait    = time.Minute
	activityCollabRecoveryWindow = 50 * time.Minute
)

var (
	ErrActivityCollabTargetsChanged = errors.New("collaboration groups changed")
	ErrActivityCollabUnavailable    = errors.New("collaboration group delivery unavailable")
)

type activityCollabDelivery struct {
	Reconciliations []activityCollabReconciliation `bson:"reconciliations,omitempty"`
	NextAttemptAt   time.Time                      `bson:"next_attempt_at,omitempty"`
	Version         int64                          `bson:"version"`
	Card            string                         `bson:"card"`
	AppID           string                         `bson:"app_id"`
	BaseURL         string                         `bson:"base_url"`
	Targets         []activityCollabDeliveryRow    `bson:"targets"`
}

type activityCollabDeliveryRow struct {
	LeaseUntil     time.Time `bson:"lease_until,omitempty"`
	LeaseID        string    `bson:"lease_id,omitempty"`
	ChatID         string    `bson:"chat_id"`
	Name           string    `bson:"name"`
	State          string    `bson:"state"`
	Generation     int64     `bson:"generation"`
	UUID           string    `bson:"uuid,omitempty"`
	StartedAt      time.Time `bson:"started_at,omitempty"`
	MessageID      string    `bson:"message_id,omitempty"`
	ReplyMessageID string    `bson:"reply_message_id,omitempty"`
	SentAt         time.Time `bson:"sent_at,omitempty"`
	Failure        string    `bson:"failure,omitempty"`
}

type activityCollabDeliveryStore interface {
	SaveCollabDelivery(context.Context, activityCommentDocument, activityCollabDelivery, bool) (bool, error)
}

func activityCollabNextAction(row activityCollabDeliveryRow, now time.Time) string {
	switch row.State {
	case "pending":
		return "start"
	case "sending":
		if row.StartedAt.IsZero() || row.UUID == "" || !now.Add(20*time.Second).Before(row.StartedAt.Add(activityCollabRecoveryWindow)) {
			return "stop"
		}
		due := row.LeaseUntil
		if due.IsZero() {
			due = row.StartedAt.Add(activityCollabReceiptWait)
		}
		if !now.Before(due) {
			return "resume"
		}
	}
	return ""
}

func activityCollabSchedule(delivery activityCollabDelivery, now time.Time) time.Time {
	var due time.Time
	for _, row := range delivery.Targets {
		var candidate time.Time
		switch row.State {
		case "pending":
			candidate = now
		case "sending":
			candidate = row.LeaseUntil
			if candidate.IsZero() {
				candidate = row.StartedAt.Add(activityCollabReceiptWait)
			}
		default:
			continue
		}
		if due.IsZero() || candidate.Before(due) {
			due = candidate
		}
	}
	return due
}

func (s *mongoActivityStore) SaveCollabDelivery(ctx context.Context, doc activityCommentDocument, next activityCollabDelivery, requireLive bool) (bool, error) {
	filter := bson.M{"id": doc.ID, "item_type": doc.ItemType, "author.id": doc.Author.ID}
	if doc.CollabDelivery == nil {
		filter["collab_sync"] = bson.M{"$exists": false}
		filter["content.raw"] = doc.Content.Raw
		filter["content.format"] = doc.Content.Format
	} else {
		filter["collab_sync.version"] = doc.CollabDelivery.Version
	}
	if requireLive {
		filter["deleted_at"] = bson.M{"$exists": false}
	}
	next.NextAttemptAt = activityCollabSchedule(next, time.Now().UTC())
	update := bson.M{"$set": bson.M{"collab_sync": next}}
	if doc.CollabDelivery == nil {
		update["$unset"] = bson.M{"publish_collab": "", "manual_collab_failed": ""}
	}
	result, err := s.comments.UpdateOne(ctx, filter, update)
	return err == nil && result.MatchedCount == 1, err
}

func (s *mongoActivityStore) saveManualCollabFailure(ctx context.Context, doc activityCommentDocument) error {
	// A concurrent request may already have queued the comment.
	_, err := s.comments.UpdateOne(ctx, bson.M{
		"id": doc.ID, "item_type": doc.ItemType, "author.id": doc.Author.ID,
		"deleted_at": bson.M{"$exists": false}, "publish_ready": bson.M{"$ne": false},
		"collab_sync": bson.M{"$exists": false},
	}, bson.M{"$set": bson.M{"manual_collab_failed": true}})
	return err
}

type activityCollabSend func(context.Context, string, string, string, string, string) (string, error)

func deliverActivityCollabGroup(ctx context.Context, target types.ActivityCollabSyncGroup, card, sendUUID string, lookup func() ([]types.ActivityCollabSyncGroup, error), send activityCollabSend, now func() time.Time) (activityCollabDeliveryRow, string) {
	result := activityCollabDeliveryRow{State: "failed"}
	groups, err := lookup()
	if err != nil {
		result.Failure = "binding_unavailable"
		return result, result.Failure
	}
	idx := slices.IndexFunc(groups, func(group types.ActivityCollabSyncGroup) bool { return group.ChatID == target.ChatID })
	if idx < 0 {
		result.Failure = "targets_changed"
		return result, result.Failure
	}
	result.Name = groups[idx].Name
	id, err := send(ctx, groups[idx].ChatID, "chat_id", "interactive", card, sendUUID)
	var refused *larkopenapi.MessageRejectionError
	var limited *larkopenapi.MessageRateLimitError
	switch {
	case err == nil && id != "":
		result.State, result.MessageID, result.SentAt = "sent", id, now()
	case errors.As(err, &refused):
		result.Failure = fmt.Sprintf("lark_%d", refused.MessageRejectionCode())
	case errors.As(err, &limited):
		result.Failure = "rate_limited"
	default:
		result.State = "unknown"
		return result, activityCollabUnconfirmedReason(err)
	}
	return result, result.Failure
}

func activityCollabUnconfirmedReason(err error) string {
	switch {
	case err == nil:
		return "missing_message_id"
	case errors.Is(err, context.DeadlineExceeded):
		return "send_timeout"
	case errors.Is(err, context.Canceled):
		return "send_canceled"
	}
	// Recognize fixed client errors without copying raw error text to the log.
	detail := err.Error()
	if detail == "lark send message response is missing message_id" {
		return "missing_message_id"
	}
	var code int
	if _, scanErr := fmt.Sscanf(detail, "lark send message status=%d", &code); scanErr == nil {
		return fmt.Sprintf("lark_http_%d", code)
	}
	if _, scanErr := fmt.Sscanf(detail, "lark send message code=%d", &code); scanErr == nil {
		return fmt.Sprintf("lark_%d", code)
	}
	return "lark_send_error"
}

func activityCollabDeliveryLogger(ctx context.Context, commentID string, generation int64) logx.Logger {
	// A replay with the same UUID stays in the same generation.
	return logx.WithContext(ctx).WithFields(
		logx.Field("comment_id", commentID),
		logx.Field("retry_count", max(generation-1, 0)),
		logx.Field("generation", generation),
	)
}

// SyncCollabComment queues previously published user-authored activity. Claims
// are durable before the HTTP request so concurrent or retried calls cannot
// resend a group once any attempt may have succeeded.
func (l *ActivityLogic) SyncCollabComment(itemType, id string, request types.ActivityCollabSyncRequest) (*types.ActivityCollabSyncStatus, error) {
	return l.syncCollabComment(itemType, id, request, nil)
}

func (l *ActivityLogic) syncCollabComment(itemType, id string, request types.ActivityCollabSyncRequest, published *activityCommentDocument) (_ *types.ActivityCollabSyncStatus, err error) {
	if l.currentUserID() == "" {
		return nil, ErrFeedbackAuthenticationRequired
	}
	if itemType != types.ActivityItemTypeComment || strings.TrimSpace(id) == "" || len(request.TargetChatIDs) == 0 {
		return nil, ErrActivityInvalidRequest
	}
	cfg := l.svcCtx.Conf()
	if !cfg.LarkChat.CommentSyncEnabled {
		return nil, ErrActivityNotFound
	}
	store, ok := l.store.(activityCollabDeliveryStore)
	if !ok {
		return nil, ErrActivityStoreNotConfigured
	}
	client := l.svcCtx.LarkOpenAPIClient
	clientReady := client.Ready()
	if published != nil && !clientReady {
		return nil, ErrActivityCollabUnavailable
	}
	doc, err := l.loadCollabComment(l.ctx, itemType, id)
	if err != nil {
		return nil, err
	}
	if mongoStore, ok := store.(*mongoActivityStore); ok && published == nil && doc.CollabDelivery == nil {
		defer func(comment activityCommentDocument) {
			if err == nil {
				return
			}
			ctx, cancel := context.WithTimeout(context.WithoutCancel(l.ctx), 5*time.Second)
			defer cancel()
			if saveErr := mongoStore.saveManualCollabFailure(ctx, comment); saveErr != nil {
				logx.WithContext(ctx).Errorf("store manual activity collaboration failure item=%s error_type=%T", comment.ID, saveErr)
			}
		}(doc)
	}
	if !clientReady {
		return nil, ErrActivityCollabUnavailable
	}
	groups, err := l.lookupActivityCollabSyncGroups(doc.ObjectType, doc.ObjectID)
	if err != nil {
		return nil, ErrActivityCollabUnavailable
	}
	if !matchesActivityCollabGroups(groups, request.TargetChatIDs) {
		return nil, ErrActivityCollabTargetsChanged
	}
	if doc.CollabDelivery == nil {
		cardDoc := doc
		if published != nil {
			if doc.PublishCollab != nil && doc.PublishCollab.Content.Format != "" {
				cardDoc.Content = doc.PublishCollab.Content
			} else if doc.Edited || doc.Content != published.Content {
				return nil, ErrActivityConflict
			}
		}
		card, err := l.buildCollabCommentCard(cardDoc)
		if err != nil {
			return nil, err
		}
		appID, baseURL := client.MessageSenderIdentity()
		next := activityCollabDelivery{Version: 1, Card: card, AppID: appID, BaseURL: baseURL}
		for _, group := range groups {
			next.Targets = append(next.Targets, activityCollabDeliveryRow{
				ChatID: group.ChatID, Name: group.Name, State: "pending",
			})
		}
		saved, err := store.SaveCollabDelivery(l.ctx, doc, next, true)
		if err != nil {
			return nil, err
		}
		if !saved {
			doc, err = l.loadCollabComment(l.ctx, itemType, id)
			if err != nil {
				return nil, err
			}
			if doc.CollabDelivery == nil {
				return nil, ErrActivityConflict
			}
		}
	}
	if published == nil && len(request.RetryGenerations) != 0 {
		if err := l.enqueueActivityCollabRetries(store, itemType, id, groups, request.RetryGenerations); err != nil {
			return nil, err
		}
	}
	doc, err = l.loadCollabComment(l.ctx, itemType, id)
	if err != nil {
		return nil, err
	}
	return activityCollabStatus(doc, l.currentUserID(), l.now()), nil
}

func (l *ActivityLogic) loadCollabComment(ctx context.Context, itemType, id string) (activityCommentDocument, error) {
	if itemType != types.ActivityItemTypeComment {
		return activityCommentDocument{}, ErrActivityInvalidRequest
	}
	doc, err := l.store.GetComment(ctx, itemType, id)
	if err != nil {
		return activityCommentDocument{}, err
	}
	if doc.Author.Type != activityActorUser || doc.Author.ID != l.currentUserID() || (doc.PublishRequestHash != "" && !doc.PublishReady) {
		return activityCommentDocument{}, ErrActivityForbidden
	}
	switch types.ActivityObjectType(doc.ObjectType) {
	case types.ActivityObjectTypeFeedback:
		err = l.authorizeFeedbackActivityMutation(doc.ObjectType, doc.ObjectID)
	case types.ActivityObjectTypeProject, types.ActivityObjectTypeRequirement:
		err = l.checkActivityCollabObjectRead(doc.ObjectType, doc.ObjectID)
	default:
		err = ErrActivityForbidden
	}
	return doc, err
}

func matchesActivityCollabGroups(groups []types.ActivityCollabSyncGroup, confirmed []string) bool {
	if len(groups) == 0 || len(groups) != len(confirmed) {
		return false
	}
	ids := make([]string, 0, len(groups))
	for _, group := range groups {
		ids = append(ids, group.ChatID)
	}
	confirmed = slices.Clone(confirmed)
	slices.Sort(ids)
	slices.Sort(confirmed)
	return slices.Equal(ids, confirmed)
}

func (l *ActivityLogic) enqueueActivityCollabRetries(store activityCollabDeliveryStore, itemType, id string, groups []types.ActivityCollabSyncGroup, generations map[string]int64) error {
	for attempt := 0; attempt < 8; attempt++ {
		doc, err := l.loadCollabComment(l.ctx, itemType, id)
		if err != nil {
			return err
		}
		next := *doc.CollabDelivery
		next.Targets = slices.Clone(next.Targets)
		changed := false
		for i, row := range next.Targets {
			if row.State != "failed" || row.Generation == 0 || generations[row.ChatID] != row.Generation {
				continue
			}
			group := slices.IndexFunc(groups, func(group types.ActivityCollabSyncGroup) bool { return group.ChatID == row.ChatID })
			if group < 0 {
				if doc.ObjectType == string(types.ActivityObjectTypeFeedback) || len(groups) != 1 || len(next.Targets) != 1 {
					continue
				}
				group = 0
			}
			next.Targets[i] = activityCollabDeliveryRow{
				ChatID: groups[group].ChatID, Name: groups[group].Name, State: "pending", Generation: row.Generation,
			}
			changed = true
		}
		if !changed {
			return nil
		}
		next.Version++
		saved, err := store.SaveCollabDelivery(l.ctx, doc, next, true)
		if err != nil || saved {
			return err
		}
	}
	return ErrActivityConflict
}

func (l *ActivityLogic) sendCollabCommentGroup(store activityCollabDeliveryStore, itemType, id string, group types.ActivityCollabSyncGroup, client *larkopenapi.Client) error {
	for attempt := 0; attempt < 8; attempt++ {
		doc, err := l.loadCollabComment(l.ctx, itemType, id)
		if err != nil {
			return err
		}
		next := *doc.CollabDelivery
		appID, baseURL := client.MessageSenderIdentity()
		if next.AppID != appID || next.BaseURL != baseURL {
			return ErrActivityCollabUnavailable
		}
		next.Targets = slices.Clone(next.Targets)
		idx := slices.IndexFunc(next.Targets, func(row activityCollabDeliveryRow) bool { return row.ChatID == group.ChatID })
		if idx < 0 {
			return nil
		}
		row := &next.Targets[idx]
		now := l.now()
		action := activityCollabNextAction(*row, now)
		if action == "" {
			return nil
		}
		switch action {
		case "stop":
			row.State, row.Failure = "unknown", ""
		case "start":
			row.State, row.UUID, row.StartedAt, row.Failure = "sending", uuid.NewString(), now, ""
			row.Generation++
		}
		row.LeaseID = uuid.NewString()
		row.LeaseUntil = now.Add(activityCollabReceiptWait)
		next.Version++
		saved, err := store.SaveCollabDelivery(l.ctx, doc, next, true)
		if err != nil {
			return err
		}
		if !saved {
			continue
		}

		if action == "stop" {
			activityCollabDeliveryLogger(l.ctx, doc.ID, row.Generation).Errorw("activity collaboration receipt needs reconciliation",
				logx.Field("reason", "receipt_reconciliation_required"))
			return nil
		}
		sendCtx, cancel := context.WithTimeout(l.ctx, 20*time.Second)
		result, failureReason := deliverActivityCollabGroup(sendCtx, group, next.Card, row.UUID, func() ([]types.ActivityCollabSyncGroup, error) {
			check := *l
			check.ctx = sendCtx
			if _, err := check.loadCollabComment(sendCtx, itemType, id); err != nil {
				return nil, err
			}
			return check.lookupActivityCollabSyncGroups(doc.ObjectType, doc.ObjectID)
		}, client.SendMessageWithUUID, l.now)
		cancel()
		if failureReason != "" {
			activityCollabDeliveryLogger(l.ctx, doc.ID, row.Generation).Errorw("activity collaboration delivery failed",
				logx.Field("reason", failureReason), logx.Field("action", action))
		}
		if action == "resume" && result.State == "failed" {
			// A refusal of the replay cannot resolve the earlier attempt.
			if result.Failure == "targets_changed" {
				result.State = "unknown"
			} else {
				result.State = "sending"
			}
			result.Failure = ""
		} else if result.State == "unknown" {
			result.State = "sending"
		}
		return l.saveCollabGroupReceipt(store, itemType, id, row.LeaseID, result)
	}
	return ErrActivityConflict
}

func (l *ActivityLogic) saveCollabGroupReceipt(store activityCollabDeliveryStore, itemType, id, leaseID string, result activityCollabDeliveryRow) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(l.ctx), 5*time.Second)
	defer cancel()
	for attempt := 0; attempt < 8; attempt++ {
		doc, err := l.store.LookupComment(ctx, itemType, id)
		if err != nil {
			return err
		}
		next := *doc.CollabDelivery
		next.Targets = slices.Clone(next.Targets)
		idx := slices.IndexFunc(next.Targets, func(row activityCollabDeliveryRow) bool { return row.LeaseID == leaseID && row.State == "sending" })
		if idx < 0 {
			return ErrActivityConflict
		}
		row := &next.Targets[idx]
		row.State, row.MessageID, row.SentAt, row.Failure = result.State, result.MessageID, result.SentAt, result.Failure
		if row.State == "sending" {
			row.LeaseUntil = l.now().Add(activityCollabReceiptWait)
		}
		if result.Name != "" {
			row.Name = result.Name
		}
		next.Version++
		saved, err := store.SaveCollabDelivery(ctx, doc, next, false)
		if err != nil || saved {
			return err
		}
	}
	return ErrActivityConflict
}

func activityCollabStatus(doc activityCommentDocument, userID string, now time.Time) *types.ActivityCollabSyncStatus {
	if doc.DeletedAt != nil || userID == "" || doc.Author.ID != userID {
		return nil
	}
	if doc.CollabDelivery == nil {
		if doc.ManualCollabFailed {
			return &types.ActivityCollabSyncStatus{Failure: "manual_failed", Targets: []types.ActivityCollabSyncReceipt{}}
		}
		if doc.PublishCollab != nil && doc.PublishCollab.Failure != "" {
			return &types.ActivityCollabSyncStatus{Failure: doc.PublishCollab.Failure, Targets: []types.ActivityCollabSyncReceipt{}}
		}
		return nil
	}
	status := &types.ActivityCollabSyncStatus{Targets: make([]types.ActivityCollabSyncReceipt, 0, len(doc.CollabDelivery.Targets))}
	for _, row := range doc.CollabDelivery.Targets {
		state := row.State
		if state == "sending" && activityCollabNextAction(row, now) == "stop" {
			state = "unknown"
		}
		entry := types.ActivityCollabSyncReceipt{
			ChatID: row.ChatID, Name: row.Name, State: state, Generation: row.Generation, Failure: row.Failure,
		}
		if !row.SentAt.IsZero() {
			entry.SentAt = row.SentAt.UnixMilli()
		}
		status.Targets = append(status.Targets, entry)
	}
	return status
}

func (l *ActivityLogic) buildCollabCommentCard(doc activityCommentDocument) (string, error) {
	label := "需求"
	entity := l.activityNotifyEntityDisplay(doc.ObjectType, doc.ObjectID)
	detailURL := l.activityNotifyEntityURL(doc.ObjectType, doc.ObjectID)
	switch types.ActivityObjectType(doc.ObjectType) {
	case types.ActivityObjectTypeFeedback:
		label = "反馈"
	case types.ActivityObjectTypeProject:
		label = "项目"
		chatLogic := NewLarkChatLogic(l.ctx, l.svcCtx)
		object, err := chatLogic.loadObject(doc.ObjectType, doc.ObjectID)
		if err != nil {
			return "", err
		}
		entity.Title, entity.No, detailURL = object.Title, object.Code, chatLogic.objectURL(object.Route)
	}
	link, err := url.Parse(detailURL)
	if err != nil || link.Host == "" || (link.Scheme != "https" && link.Scheme != "http") {
		return "", ErrActivityCollabUnavailable
	}
	plain := func(content string) map[string]string {
		return map[string]string{"tag": "plain_text", "content": content}
	}
	author := strings.TrimSpace(doc.Author.Name)
	if author == "" {
		author = "已注销用户"
	}
	title := strings.TrimSpace(entity.Title)
	if title == "" {
		title = label
	}
	header := map[string]any{
		"template": "blue",
		"title":    plain(title),
		"subtitle": plain(author + " 发表评论"),
	}
	if number := strings.TrimSpace(entity.No); number != "" {
		header["text_tag_list"] = []map[string]any{
			{"tag": "text_tag", "text": plain(number), "color": "turquoise"},
		}
	}
	elements := append(collabCommentBody(doc.Content), map[string]any{
		"tag": "action", "actions": []map[string]any{
			{"tag": "button", "type": "primary", "text": plain("查看" + label), "url": detailURL},
		},
	})
	card, err := json.Marshal(map[string]any{"header": header, "elements": elements})
	return string(card), err
}

type activityCollabPublish struct {
	id   string
	hash string
	sync *types.ActivityCollabSyncOnPublish
}

func validActivityCollabPublish(key string, option *types.ActivityCollabSyncOnPublish) bool {
	return len(key) >= 8 && len(key) <= 100 && len(option.TargetChatIDs) != 0
}

func (l *ActivityLogic) syncPublishedActivity(doc activityCommentDocument, option *types.ActivityCollabSyncOnPublish) *types.ActivityCollabSyncStatus {
	if option == nil {
		return nil
	}
	if doc.PublishCollab != nil && doc.PublishCollab.Failure != "" && doc.PublishCollab.NextAttempt.IsZero() {
		return activityCollabStatus(doc, l.currentUserID(), l.now())
	}
	status, err := l.syncCollabComment(doc.ItemType, doc.ID, types.ActivityCollabSyncRequest{TargetChatIDs: option.TargetChatIDs}, &doc)
	if err == nil {
		return status
	}
	failure := "unavailable"
	if errors.Is(err, ErrActivityCollabTargetsChanged) {
		failure = "targets_changed"
	}
	if store, ok := l.store.(*mongoActivityStore); ok && doc.PublishCollab != nil {
		nextAttempt := doc.PublishCollab.NextAttempt
		if failure == "targets_changed" {
			nextAttempt = time.Time{}
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(l.ctx), 5*time.Second)
		defer cancel()
		if saveErr := store.saveCollabPublishFailure(ctx, doc, failure, nextAttempt); saveErr != nil {
			logx.WithContext(ctx).Errorf("store activity collaboration publish failure item=%s error_type=%T", doc.ID, saveErr)
		}
	}
	status = activityCollabStatus(doc, l.currentUserID(), l.now())
	if status == nil {
		status = &types.ActivityCollabSyncStatus{Targets: []types.ActivityCollabSyncReceipt{}}
	}
	status.Failure = failure
	return status
}
