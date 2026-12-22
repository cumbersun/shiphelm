package taskprogress

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"gorm.io/gorm"
)

type abeeOutboxRow struct {
	ID          string          `gorm:"column:id"`
	ResultID    string          `gorm:"column:result_id"`
	WorkItemID  string          `gorm:"column:work_item_id"`
	WorkspaceID string          `gorm:"column:workspace_id"`
	OriginType  string          `gorm:"column:origin_type"`
	OriginRefID string          `gorm:"column:origin_ref_id"`
	Payload     json.RawMessage `gorm:"column:payload"`
	Attempts    int             `gorm:"column:attempts"`
	LockedBy    string          `gorm:"column:locked_by"`
}

type abeeCommentDocument struct {
	ID              string                         `bson:"id"`
	ObjectType      string                         `bson:"object_type"`
	ObjectID        string                         `bson:"object_id"`
	ItemType        string                         `bson:"item_type"`
	Author          abeeActor                      `bson:"author"`
	Content         abeeContent                    `bson:"content"`
	OccurredAt      time.Time                      `bson:"occurred_at"`
	CreatedAt       time.Time                      `bson:"created_at"`
	UpdatedAt       time.Time                      `bson:"updated_at"`
	Sequence        int64                          `bson:"sequence"`
	CommentRevision int64                          `bson:"comment_revision"`
	Origin          types.ActivityOrigin           `bson:"origin"`
	TaskProgress    types.TaskProgressActivityData `bson:"task_progress"`
}

type abeeActor struct {
	Type      string `bson:"type"`
	ID        string `bson:"id"`
	Name      string `bson:"name"`
	SystemKey string `bson:"system_key"`
}

type abeeContent struct {
	Format string `bson:"format"`
	Raw    string `bson:"raw"`
}

type AbeeWorker struct {
	db       *gorm.DB
	mongoDB  *mongo.Database
	comments abeeCommentStore
	delivery *asyncDelivery[abeeOutboxRow]
}

// The store boundary isolates MongoDB while keeping projection and result-ID
// checks in the worker under test.
type abeeCommentStore interface {
	Create(context.Context, abeeCommentDocument) (string, error)
}

type mongoAbeeCommentStore struct{ db *mongo.Database }

func (store mongoAbeeCommentStore) Create(ctx context.Context, doc abeeCommentDocument) (string, error) {
	_, err := store.db.Collection("activity_comments").InsertOne(ctx, doc)
	if mongo.IsDuplicateKeyError(err) {
		var existing struct {
			ID string `bson:"id"`
		}
		err = store.db.Collection("activity_comments").FindOne(ctx, bson.M{"origin.type": doc.Origin.Type, "origin.ref_id": doc.Origin.RefID}).Decode(&existing)
		return existing.ID, err
	}
	return doc.ID, err
}

func NewAbeeWorker(db *gorm.DB, mongoDB *mongo.Database, options ...DeliveryOptions) *AbeeWorker {
	worker := &AbeeWorker{db: db, mongoDB: mongoDB}
	if mongoDB != nil {
		worker.comments = mongoAbeeCommentStore{db: mongoDB}
	}
	worker.delivery = newAsyncDelivery(15*time.Second, options, worker.project, worker.storeFailure, worker.recoverBatch)
	return worker
}

func (worker *AbeeWorker) Start() {
	if worker == nil || worker.db == nil {
		return
	}
	if worker.mongoDB != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := worker.ensureIndex(ctx); err != nil {
			log.Printf("task progress Abee index: %v", err)
		}
		cancel()
	}
	worker.delivery.Start()
}

func (worker *AbeeWorker) Stop(ctx context.Context) error {
	if worker == nil || worker.db == nil {
		return nil
	}
	return worker.delivery.Stop(ctx)
}

func (worker *AbeeWorker) recoverBatch(ctx context.Context) error {
	for i := 0; i < 50 && ctx.Err() == nil; i++ {
		attemptCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		worked, err := worker.processOnce(attemptCtx)
		cancel()
		if err != nil || !worked {
			return err
		}
	}
	return ctx.Err()
}

func (worker *AbeeWorker) ensureIndex(ctx context.Context) error {
	_, err := worker.mongoDB.Collection("activity_comments").Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "origin.type", Value: 1}, {Key: "origin.ref_id", Value: 1}},
		Options: options.Index().SetName("uniq_task_progress_origin").SetUnique(true).SetPartialFilterExpression(bson.M{"origin.ref_id": bson.M{"$exists": true}}),
	})
	return err
}

func (worker *AbeeWorker) ProcessOnce(ctx context.Context) error {
	_, err := worker.processOnce(ctx)
	return err
}

func (worker *AbeeWorker) processOnce(ctx context.Context) (bool, error) {
	if worker == nil || worker.db == nil || worker.comments == nil {
		return false, ErrNotConfigured
	}
	var row abeeOutboxRow
	owner := "backend-" + uuid.NewString()
	err := worker.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Raw(`SELECT id::text, result_id::text, work_item_id::text, origin_type, origin_ref_id, payload, attempts
			FROM task_progress_abee_outbox
			WHERE state IN ('PENDING', 'FAILED_RETRYABLE', 'RUNNING') AND available_at <= NOW()
			AND (locked_until IS NULL OR locked_until < NOW())
			ORDER BY created_at ASC LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&row).Error; err != nil {
			return err
		}
		if row.ID == "" {
			return nil
		}
		return tx.Exec(`UPDATE task_progress_abee_outbox SET state='RUNNING', attempts=attempts+1,
			locked_by=?, locked_until=NOW()+INTERVAL '45 seconds', updated_at=NOW() WHERE id=?::uuid`, owner, row.ID).Error
	})
	if err != nil || row.ID == "" {
		return false, err
	}
	row.LockedBy = owner
	if err := worker.project(ctx, row); err != nil {
		return true, errors.Join(err, worker.fail(ctx, row, err, row.Attempts >= 9))
	}
	result := worker.db.WithContext(ctx).Exec(`DELETE FROM task_progress_abee_outbox WHERE id=?::uuid AND locked_by=?`, row.ID, owner)
	if result.Error != nil {
		return true, result.Error
	}
	if result.RowsAffected != 1 {
		return true, fmt.Errorf("TaskProgress Abee compensation %s lost its lease", row.ID)
	}
	return true, nil
}

func (worker *AbeeWorker) project(ctx context.Context, row abeeOutboxRow) error {
	if worker.comments == nil {
		return ErrNotConfigured
	}
	var request ResultRequest
	if err := json.Unmarshal(row.Payload, &request); err != nil {
		return fmt.Errorf("decode Abee payload: %w", err)
	}
	doc := buildAbeeComment(row.ResultID, row.OriginType, row.OriginRefID, request, uuid.NewString())
	commentID, err := worker.comments.Create(ctx, doc)
	if err != nil {
		return err
	}
	return worker.db.WithContext(ctx).Exec(`UPDATE task_progress_current SET abee_projection_status='CREATED', abee_comment_id=?, abee_locatable=TRUE, updated_at=NOW()
		WHERE result_id=?::uuid`, commentID, row.ResultID).Error
}

func (worker *AbeeWorker) storeFailure(ctx context.Context, row abeeOutboxRow, cause error) error {
	return worker.db.WithContext(ctx).Exec(`INSERT INTO task_progress_abee_outbox
		(id, result_id, workspace_id, work_item_id, origin_type, origin_ref_id, payload, state, attempts, available_at, last_error, created_at, updated_at)
		VALUES (?::uuid, ?::uuid, ?::uuid, ?::uuid, ?, ?, ?::jsonb, 'FAILED_RETRYABLE', 0, NOW(), ?, NOW(), NOW())
		ON CONFLICT (origin_type, origin_ref_id) DO NOTHING`, row.ID, row.ResultID, row.WorkspaceID,
		row.WorkItemID, row.OriginType, row.OriginRefID, string(row.Payload), deliveryError(cause)).Error
}

func (worker *AbeeWorker) fail(ctx context.Context, row abeeOutboxRow, cause error, final bool) error {
	state := "FAILED_RETRYABLE"
	if final {
		state = "FAILED_FINAL"
	}
	message := strings.ReplaceAll(cause.Error(), "\n", " ")
	if len(message) > 500 {
		message = message[:500]
	}
	delaySeconds := 1 << min(row.Attempts, 8)
	if err := worker.db.WithContext(ctx).Exec(`UPDATE task_progress_abee_outbox SET state=?, available_at=NOW()+(? * INTERVAL '1 second'),
		locked_by=NULL, locked_until=NULL, last_error=?, updated_at=NOW() WHERE id=?::uuid AND locked_by=?`, state, delaySeconds, message, row.ID, row.LockedBy).Error; err != nil {
		return errors.Join(cause, err)
	}
	return cause
}

func buildAbeeComment(resultID, originType, originRefID string, request ResultRequest, commentID string) abeeCommentDocument {
	content := request.Result.ActionText
	if request.TriggerType == TriggerDailyScan && !request.Result.ActionRequired {
		content = "今日 08:00 任务推进检查已完成，当前暂无待推进项。"
	} else if strings.TrimSpace(content) == "" {
		content = "任务推进判断已更新。"
	}
	if strings.TrimSpace(request.Result.ReasonText) != "" && request.Result.ActionRequired {
		content += "\n\n判断依据：" + request.Result.ReasonText
	}
	if request.AIPluginStatus == "FAILED" || strings.HasPrefix(request.ContextCompleteness, "PARTIAL") {
		content += "\n\n评论分析未完成，本次基于已有信息判断。"
	}
	now := time.Now().UTC()
	return abeeCommentDocument{
		ID: commentID, ObjectType: "task", ObjectID: request.WorkItemID, ItemType: "comment",
		Author:  abeeActor{Type: "system", ID: "abee", Name: "Abee", SystemKey: "abee"},
		Content: abeeContent{Format: "markdown", Raw: content}, OccurredAt: now, CreatedAt: now, UpdatedAt: now,
		Sequence: now.UnixNano(), CommentRevision: 1, Origin: types.ActivityOrigin{Type: originType, RefID: originRefID},
		TaskProgress: types.TaskProgressActivityData{
			ResultID: resultID, ResultType: request.Result.ResultType, Urgency: request.Result.Urgency,
			NextHandlerUserID: request.Result.NextHandlerUserID, ActionRequired: request.Result.ActionRequired,
			ActionCode: request.Result.ActionCode, ActionText: request.Result.ActionText, ReasonText: request.Result.ReasonText,
			EvidenceCommentIDs: append([]string(nil), request.Result.EvidenceCommentIDs...), EvaluatedAt: request.EvaluatedAt.Format(time.RFC3339),
			TriggerLocalDate: request.TriggerLocalDate, AIPluginStatus: request.AIPluginStatus,
		},
	}
}
