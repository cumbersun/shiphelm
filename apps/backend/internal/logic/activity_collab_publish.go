package logic

import (
	"context"
	"errors"
	"time"

	"gateai_aicp/apps/backend/internal/types"

	"go.mongodb.org/mongo-driver/bson"
)

type activityCollabPublishIntent struct {
	Content     activityContentDocument         `bson:"content"`
	ChatIDs     []string                        `bson:"chat_ids"`
	Attachments []types.ActivityAttachmentInput `bson:"attachments,omitempty"`
	NextAttempt time.Time                       `bson:"next_attempt_at,omitempty"`
	Failure     string                          `bson:"failure,omitempty"`
}

func (l *ActivityLogic) captureCollabPublish(doc *activityCommentDocument, option *types.ActivityCollabSyncOnPublish, attachments []types.ActivityAttachmentInput) {
	if option == nil || !l.svcCtx.Conf().LarkChat.CommentSyncEnabled {
		return
	}
	doc.PublishCollab = &activityCollabPublishIntent{Content: doc.Content, ChatIDs: option.TargetChatIDs, Attachments: attachments, NextAttempt: l.now().Add(30 * time.Second)}
	doc.PublishReady = len(attachments) == 0
}

func (l *ActivityLogic) completeCollabPublish(doc *activityCommentDocument) error {
	if doc.PublishCollab == nil || doc.PublishReady {
		return nil
	}
	attachments, err := l.bindActivityAttachments(*doc, doc.PublishCollab.Attachments)
	if err != nil {
		if errors.Is(err, ErrActivityValidation) || errors.Is(err, ErrActivityForbidden) {
			_ = l.store.SoftDeleteComment(l.ctx, doc.ItemType, doc.ID, doc.Author.ID, l.now())
		}
		return err
	}
	becameReady := true
	if store, ok := l.store.(*mongoActivityStore); ok {
		becameReady, err = store.markCollabPublishReady(l.ctx, *doc)
		if err != nil {
			return err
		}
		if !becameReady {
			// Another request may have published and queued the same comment.
			if _, err := store.GetComment(l.ctx, doc.ItemType, doc.ID); err != nil {
				return err
			}
		}
	}
	doc.Attachments = attachments
	doc.PublishReady = true
	doc.ReplyReady = doc.ItemType == types.ActivityItemTypeReply
	if becameReady && doc.ItemType == types.ActivityItemTypeComment {
		l.onActivityPublished(*doc, commentDocumentToTimelineItem(*doc, l.currentUserID()))
	}
	return nil
}

// Only the caller that makes a pending comment visible runs the publication hooks.
func (s *mongoActivityStore) markCollabPublishReady(ctx context.Context, doc activityCommentDocument) (bool, error) {
	set := bson.M{"publish_ready": true}
	if doc.ItemType == types.ActivityItemTypeReply {
		set["reply_ready"] = true
	}
	result, err := s.comments.UpdateOne(ctx, bson.M{
		"id": doc.ID, "item_type": doc.ItemType, "author.id": doc.Author.ID,
		"deleted_at": bson.M{"$exists": false}, "publish_collab": bson.M{"$exists": true},
		"publish_ready": bson.M{"$ne": true},
	}, bson.M{"$set": set})
	return err == nil && result.ModifiedCount == 1, err
}

func (s *mongoActivityStore) saveCollabPublishFailure(ctx context.Context, doc activityCommentDocument, failure string, nextAttempt time.Time) error {
	set := bson.M{"publish_collab.failure": failure}
	update := bson.M{"$set": set}
	if nextAttempt.IsZero() {
		update["$unset"] = bson.M{"publish_collab.next_attempt_at": ""}
	} else {
		set["publish_collab.next_attempt_at"] = nextAttempt
	}
	return s.updateCollabPublishSchedule(ctx, doc, update)
}

func (s *mongoActivityStore) updateCollabPublishSchedule(ctx context.Context, doc activityCommentDocument, update bson.M) error {
	_, err := s.comments.UpdateOne(ctx, bson.M{
		"id": doc.ID, "item_type": doc.ItemType, "publish_collab.next_attempt_at": doc.PublishCollab.NextAttempt,
		"deleted_at": bson.M{"$exists": false}, "collab_sync": bson.M{"$exists": false},
	}, update)
	return err
}
