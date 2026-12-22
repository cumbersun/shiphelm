package taskprogress

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/metrics"
	"gateai_aicp/apps/backend/internal/types"
	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"gorm.io/gorm"
)

type bugAbeeCommentDocument struct {
	MongoID         string                        `bson:"_id"`
	ID              string                        `bson:"id"`
	ObjectType      string                        `bson:"object_type"`
	ObjectID        string                        `bson:"object_id"`
	ItemType        string                        `bson:"item_type"`
	Author          abeeActor                     `bson:"author"`
	Content         abeeContent                   `bson:"content"`
	OccurredAt      time.Time                     `bson:"occurred_at"`
	CreatedAt       time.Time                     `bson:"created_at"`
	UpdatedAt       time.Time                     `bson:"updated_at"`
	Sequence        int64                         `bson:"sequence"`
	CommentRevision int64                         `bson:"comment_revision"`
	Origin          types.ActivityOrigin          `bson:"origin"`
	BugProgress     types.BugProgressActivityData `bson:"bug_progress"`
}

type bugCommentStore interface {
	Create(context.Context, bugAbeeCommentDocument) (string, error)
	Find(context.Context, string, string) (string, error)
}
type mongoBugCommentStore struct{ db *mongo.Database }

func (s mongoBugCommentStore) Find(ctx context.Context, intentID, bugID string) (string, error) {
	var doc struct {
		ID string `bson:"id"`
	}
	err := s.db.Collection("activity_comments").FindOne(ctx, bson.M{"_id": "bug_progress:" + intentID, "object_type": "bug", "object_id": bugID}, options.FindOne().SetProjection(bson.M{"id": 1})).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", nil
	}
	return doc.ID, err
}

func (s mongoBugCommentStore) Create(ctx context.Context, doc bugAbeeCommentDocument) (string, error) {
	// Stable _id also protects retries while the shared origin index is being
	// installed. SetOnInsert preserves the original publication time/content.
	filter := bson.M{"_id": doc.MongoID, "object_type": "bug", "object_id": doc.ObjectID}
	_, err := s.db.Collection("activity_comments").UpdateOne(ctx, filter, bson.M{"$setOnInsert": doc}, options.Update().SetUpsert(true))
	return doc.ID, err
}

func buildBugAbeeComment(intentID, resultID string, request bugv1.ResultRequest) bugAbeeCommentDocument {
	r := request.Result
	content := r.ActionText
	if content == "" {
		content = "当前无需推进。"
	}
	content += "\n\n判断依据：" + r.ReasonText
	now := time.Now().UTC()
	return bugAbeeCommentDocument{
		MongoID: "bug_progress:" + intentID, ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte("bug_progress:"+intentID)).String(),
		ObjectType: "bug", ObjectID: request.BugID, ItemType: "comment",
		Author: abeeActor{Type: "system", ID: "abee", Name: "Abee", SystemKey: "abee"}, Content: abeeContent{Format: "markdown", Raw: content},
		OccurredAt: now, CreatedAt: now, UpdatedAt: now, Sequence: now.UnixNano(), CommentRevision: 1,
		Origin: types.ActivityOrigin{Type: "bug_progress", RefID: intentID},
		BugProgress: types.BugProgressActivityData{ResultID: resultID, ResultType: r.ResultType, Urgency: r.Urgency,
			NextHandlerUserIDs: bugv1.CanonicalIDs(r.NextHandlerUserIDs), ActionRequired: r.ActionRequired,
			ActionCode: r.ActionCode, ActionText: r.ActionText, ActionParams: r.ActionParams, ReasonText: r.ReasonText,
			Sources: r.Sources, EvaluatedAt: r.EvaluatedAt.Format(time.RFC3339)},
	}
}

type BugAbeeWorker struct {
	db       *gorm.DB
	comments bugCommentStore
	start    sync.Once
	cancel   context.CancelFunc
	done     chan struct{}
}

func NewBugAbeeWorker(db *gorm.DB, mongoDB *mongo.Database) *BugAbeeWorker {
	w := &BugAbeeWorker{db: db, done: make(chan struct{})}
	if mongoDB != nil {
		w.comments = mongoBugCommentStore{db: mongoDB}
	}
	return w
}

func (w *BugAbeeWorker) Start() {
	if w == nil || w.db == nil || w.comments == nil {
		return
	}
	w.start.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		w.cancel = cancel
		go func() {
			defer close(w.done)
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				for i := 0; i < 50 && ctx.Err() == nil; i++ {
					worked, err := w.ProcessOnce(ctx)
					if err != nil && ctx.Err() == nil {
						log.Printf("BugProgress Abee delivery: %v", err)
					}
					if err != nil || !worked {
						break
					}
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	})
}

func (w *BugAbeeWorker) Stop(ctx context.Context) error {
	if w == nil || w.cancel == nil {
		return nil
	}
	w.cancel()
	select {
	case <-w.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (w *BugAbeeWorker) ProcessOnce(ctx context.Context) (bool, error) {
	if w == nil || w.db == nil || w.comments == nil {
		return false, ErrNotConfigured
	}
	started := time.Now()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var row struct {
		ID, BugID string
		Attempts  int
	}
	owner := uuid.NewString()
	err := w.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Raw(`SELECT o.id::text,o.bug_id::text,o.attempts FROM bug_progress_abee_outbox o
			WHERE o.state IN ('PENDING','RUNNING','FAILED_RETRYABLE') AND o.available_at<=NOW() AND o.send_not_before<=NOW()
			AND (o.locked_until IS NULL OR o.locked_until<NOW())
			AND NOT EXISTS (SELECT 1 FROM bug_progress_abee_outbox older WHERE older.bug_id=o.bug_id
				AND older.engine_generation<o.engine_generation AND older.state IN ('PENDING','RUNNING','FAILED_RETRYABLE'))
			ORDER BY o.send_not_before,o.created_at,o.id LIMIT 1 FOR UPDATE OF o SKIP LOCKED`).Scan(&row).Error; err != nil {
			return err
		}
		if row.ID == "" {
			return nil
		}
		return tx.Exec(`UPDATE bug_progress_abee_outbox SET state='RUNNING',attempts=attempts+1,locked_by=?,locked_until=NOW()+INTERVAL '45 seconds',updated_at=NOW() WHERE id=?::uuid`, owner, row.ID).Error
	})
	if err != nil || row.ID == "" {
		if err != nil {
			metrics.ObserveBugDelivery("abee", "claim_failed", time.Since(started))
		}
		return false, err
	}
	if err := w.project(ctx, row.BugID, row.ID, owner); err != nil {
		update := w.db.WithContext(ctx).Exec(`UPDATE bug_progress_abee_outbox SET state='FAILED_RETRYABLE',available_at=NOW()+(? * INTERVAL '1 second'),
			last_error=?,locked_by=NULL,locked_until=NULL,updated_at=NOW() WHERE id=?::uuid AND locked_by=? AND state='RUNNING'`, 1<<min(row.Attempts, 8), deliveryError(err), row.ID, owner)
		return true, errors.Join(err, update.Error)
	}
	return true, nil
}

func (w *BugAbeeWorker) project(ctx context.Context, bugID, intentID, owner string) error {
	started, outcome := time.Now(), "superseded"
	var notBefore time.Time
	schedule := "unknown"
	err := w.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The same lock orders mutations, calculations and publications per Bug.
		// Keep it through the bounded Mongo write and receipt so an older intent
		// cannot publish after a newer successful one or revive a closed Bug.
		if err := lockBug(ctx, tx, bugID); err != nil {
			return err
		}
		var row struct {
			ID, ResultID, SemanticHash, CurrentHash, CalculationState, BugStatus, LastPublishedSemanticHash string
			SourceRevision, EngineGeneration, CurrentRevision, CurrentGeneration, BugRevision               int64
			DeletedAt                                                                                       *time.Time
			Payload                                                                                         []byte
			SendNotBefore                                                                                   time.Time
			AbeePublishedAt                                                                                 *time.Time
		}
		if err := tx.Raw(`SELECT o.id::text,o.result_id::text,o.payload,o.source_revision,o.engine_generation,o.semantic_hash,o.send_not_before,
			c.source_revision AS current_revision,c.engine_generation AS current_generation,c.semantic_hash AS current_hash,c.calculation_state,
			c.last_published_semantic_hash,c.abee_published_at,b.progress_revision AS bug_revision,b.status AS bug_status,b.deleted_at
			FROM bug_progress_abee_outbox o JOIN bugs b ON b.id=o.bug_id LEFT JOIN bug_progress_current c ON c.bug_id=b.id
			WHERE o.id=?::uuid AND o.locked_by=? AND o.state='RUNNING' FOR UPDATE OF o`, intentID, owner).Scan(&row).Error; err != nil {
			return err
		}
		if row.ID == "" {
			return nil
		}
		notBefore = row.SendNotBefore
		schedule = "immediate"
		// Reconcile Mongo first, even after a source change or close. An attempted
		// intent is immutable and blocks newer publications until this completes.
		commentID, err := w.comments.Find(ctx, intentID, bugID)
		if err != nil {
			return err
		}
		if commentID != "" {
			outcome = "reconciled"
			return saveBugPublicationReceipt(tx, bugID, intentID, owner, row.SemanticHash, commentID)
		}
		var request bugv1.ResultRequest
		if err := json.Unmarshal(row.Payload, &request); err != nil {
			return err
		}
		current := row.SourceRevision == row.BugRevision && row.SourceRevision == row.CurrentRevision && row.EngineGeneration == row.CurrentGeneration &&
			row.SemanticHash == row.CurrentHash && row.CalculationState == bugv1.StateValid && row.BugStatus != "closed" && row.DeletedAt == nil
		same := row.SemanticHash == row.LastPublishedSemanticHash
		daily := same && bugDailyReminderDue(request.Result, row.AbeePublishedAt)
		if daily {
			schedule = "daily_0800"
		}
		if !current || !bugAbeeEligible(request.Result) || (same && !daily) {
			if err := tx.Exec(`UPDATE bug_progress_abee_outbox SET state='CANCELLED',locked_by=NULL,locked_until=NULL,updated_at=NOW() WHERE id=?::uuid AND locked_by=?`, intentID, owner).Error; err != nil {
				return err
			}
			if current && !bugAbeeEligible(request.Result) {
				outcome = "cancelled"
				return tx.Exec(`UPDATE bug_progress_current SET abee_projection_status='NOT_REQUIRED',updated_at=NOW() WHERE bug_id=?::uuid AND source_revision=? AND engine_generation=?`, bugID, row.SourceRevision, row.EngineGeneration).Error
			}
			if same && current {
				outcome = "deduplicated"
				return tx.Exec(`UPDATE bug_progress_current SET abee_projection_status='SUCCEEDED',updated_at=NOW() WHERE bug_id=?::uuid AND source_revision=? AND engine_generation=?`, bugID, row.SourceRevision, row.EngineGeneration).Error
			}
			outcome = "cancelled"
			return nil
		}
		commentID, err = w.comments.Create(ctx, buildBugAbeeComment(intentID, row.ResultID, request))
		if err != nil {
			return err
		}
		outcome = "published"
		return saveBugPublicationReceipt(tx, bugID, intentID, owner, row.SemanticHash, commentID)
	})
	if err != nil {
		outcome = "failed"
	} else if (outcome == "published" || outcome == "reconciled") && !notBefore.IsZero() {
		metrics.ObserveBugAbeeReceiptLag(schedule, outcome, time.Since(notBefore))
	}
	metrics.ObserveBugDelivery("abee", outcome, time.Since(started))
	return err
}

func saveBugPublicationReceipt(tx *gorm.DB, bugID, intentID, owner, hash, commentID string) error {
	if err := tx.Exec(`UPDATE bug_progress_abee_outbox SET state='SUCCEEDED',comment_id=?,published_at=NOW(),locked_by=NULL,locked_until=NULL,last_error='',updated_at=NOW() WHERE id=?::uuid AND locked_by=?`, commentID, intentID, owner).Error; err != nil {
		return err
	}
	// The last actual publication remains the comparison baseline even when
	// current changed. Do not revive a closed projection or mark new work done.
	return tx.Exec(`UPDATE bug_progress_current SET last_published_semantic_hash=?,abee_comment_id=?,abee_published_at=NOW(),
		abee_projection_status=CASE WHEN semantic_hash=? AND calculation_state='VALID' THEN 'SUCCEEDED' ELSE abee_projection_status END,updated_at=NOW()
		WHERE bug_id=?::uuid`, hash, commentID, hash, bugID).Error
}
