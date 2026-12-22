package repo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Delivery receipts live inside the existing outbox payload. The independent
// activity consumer may mark its own work done without acknowledging Lark.
type FeedbackNotificationDelivery struct {
	FirstAttemptAt int64             `json:"firstAttemptAt,omitempty"`
	Status         string            `json:"status"`
	ClaimID        string            `json:"claimId"`
	Attempts       int               `json:"attempts"`
	RetryAt        int64             `json:"retryAt"`
	LeaseUntil     int64             `json:"leaseUntil"`
	LastError      string            `json:"lastError,omitempty"`
	Receipts       map[string]string `json:"receipts"`
}

type FeedbackNotificationDeliveryRecord struct {
	ID       string
	Payload  json.RawMessage
	Delivery FeedbackNotificationDelivery
}

type FeedbackNotificationDeliveryRepository struct{ DB *gorm.DB }

func (r FeedbackNotificationDeliveryRepository) Invalidate(ctx context.Context, id string) error {
	return r.DB.WithContext(ctx).Exec(`UPDATE activity_outbox SET event_payload=jsonb_set(event_payload,'{feedbackDelivery}',COALESCE(event_payload->'feedbackDelivery','{}'::jsonb)||'{"status":"done"}'::jsonb,true)
        WHERE event_payload->>'objectType'='feedback' AND event_payload->>'objectId'=?`, id).Error
}

var ErrFeedbackNotificationLeaseLost = errors.New("feedback notification delivery lease lost")

// Both arguments are constant SQL identifiers chosen by this repository.
func feedbackNoticeFieldSQL(payload, field string) string {
	return fmt.Sprintf(`COALESCE(%[1]s#>>'{feedbackGroupCardNotification,%[2]s}',%[1]s#>>'{feedbackCardNotification,%[2]s}',%[1]s#>>'{feedbackNotification,%[2]s}')`, payload, field)
}

func (r FeedbackNotificationDeliveryRepository) Claim(ctx context.Context, limit int, now time.Time) ([]FeedbackNotificationDeliveryRecord, error) {
	var result []FeedbackNotificationDeliveryRecord
	err := r.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []activityOutboxRow
		// The first staged notice marks durable delivery activation. Older
		// automatic producers can still win the progression lock afterwards;
		// accept those later events, never pre-activation historical notices.
		predicate := fmt.Sprintf(`event_payload->>'objectType'='feedback'
            AND (%s IS NOT NULL OR
             (%s IN ('auto_advance','linked_status_changed','progression_blocked')
              AND created_at >= (SELECT min(activation.created_at) FROM activity_outbox activation
                 WHERE activation.event_payload->>'objectType'='feedback'
                 AND %s IS NOT NULL)))
            AND ((COALESCE(event_payload#>>'{feedbackDelivery,status}','pending')='pending'
                AND COALESCE((event_payload#>>'{feedbackDelivery,retryAt}')::bigint,0)<=?)
            OR (event_payload#>>'{feedbackDelivery,status}'='processing'
				AND COALESCE((event_payload#>>'{feedbackDelivery,leaseUntil}')::bigint,0)<=?))`,
			feedbackNoticeFieldSQL("event_payload", "stage"), feedbackNoticeFieldSQL("event_payload", "action"), feedbackNoticeFieldSQL("activation.event_payload", "stage"))
		err := tx.Where(predicate, now.Unix(), now.Unix()).
			Order("created_at, id").Limit(limit).Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Find(&rows).Error
		if err != nil {
			return err
		}
		for _, row := range rows {
			var payload struct {
				Delivery FeedbackNotificationDelivery `json:"feedbackDelivery"`
			}
			if err := json.Unmarshal(row.EventPayload, &payload); err != nil {
				return err
			}
			d := payload.Delivery
			if d.FirstAttemptAt == 0 {
				d.FirstAttemptAt = now.Unix()
			}
			d.Status, d.ClaimID, d.LeaseUntil = "processing", uuid.NewString(), now.Add(2*time.Minute).Unix()
			d.Attempts++
			if d.Receipts == nil {
				d.Receipts = map[string]string{}
			}
			raw, _ := json.Marshal(d)
			if err := tx.Exec(`UPDATE activity_outbox SET event_payload=jsonb_set(event_payload,'{feedbackDelivery}',?::jsonb,true) WHERE id=?`, string(raw), row.ID).Error; err != nil {
				return err
			}
			result = append(result, FeedbackNotificationDeliveryRecord{ID: row.ID, Payload: json.RawMessage(row.EventPayload), Delivery: d})
		}
		return nil
	})
	return result, err
}

func (r FeedbackNotificationDeliveryRepository) Receipt(ctx context.Context, id, claimID, userID, messageID string) error {
	res := r.DB.WithContext(ctx).Exec(`UPDATE activity_outbox SET event_payload=jsonb_set(event_payload,ARRAY['feedbackDelivery','receipts',?]::text[],to_jsonb(?::text),true)
        WHERE id=? AND event_payload#>>'{feedbackDelivery,claimId}'=? AND event_payload#>>'{feedbackDelivery,status}'='processing'`, userID, messageID, id, claimID)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ErrFeedbackNotificationLeaseLost
	}
	return nil
}

func (r FeedbackNotificationDeliveryRepository) Finish(ctx context.Context, record FeedbackNotificationDeliveryRecord, status string, retryAt time.Time, lastError string) error {
	// Patch only delivery state, preserving receipts saved after each send and
	// all business/activity data written by other consumers.
	patch, _ := json.Marshal(map[string]any{"status": status, "retryAt": retryAt.Unix(), "leaseUntil": 0, "lastError": lastError})
	res := r.DB.WithContext(ctx).Exec(`UPDATE activity_outbox SET event_payload=jsonb_set(event_payload,'{feedbackDelivery}',(event_payload->'feedbackDelivery') || ?::jsonb,true)
        WHERE id=? AND event_payload#>>'{feedbackDelivery,claimId}'=? AND event_payload#>>'{feedbackDelivery,status}'='processing'`, string(patch), record.ID, record.Delivery.ClaimID)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ErrFeedbackNotificationLeaseLost
	}
	return nil
}

// LatestBaseURL lets automatic events reuse the validated site of the latest
// manual feedback transition. No host is inferred from deployment names.
func (r FeedbackNotificationDeliveryRepository) LatestBaseURL(ctx context.Context, feedbackID string) (string, error) {
	var base string
	urlField := feedbackNoticeFieldSQL("event_payload", "baseURL")
	query := fmt.Sprintf(`SELECT %[1]s FROM activity_outbox WHERE event_payload->>'objectType'='feedback'
        AND event_payload->>'objectId'=? AND %[1]s<>'' ORDER BY created_at DESC,id DESC LIMIT 1`, urlField)
	err := r.DB.WithContext(ctx).Raw(query, feedbackID).Scan(&base).Error
	return base, err
}
