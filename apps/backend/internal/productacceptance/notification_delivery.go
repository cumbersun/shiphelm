package productacceptance

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"time"
)

// Operational alert receipts reuse the existing scoped action journal. Task
// rows are accepted only for draining pre-upgrade intents; new task creation
// goes through the ordinary task notification service after commit.
const notificationProjection = `r.id,r.response->>'kind' AS kind,(r.response->>'mission_id')::uuid AS mission_id,(r.response->>'recipient_id')::uuid AS recipient_id,r.response->>'event_key' AS event_key,r.response->>'environment' AS environment,r.response->>'policy_key' AS policy_key,(r.response->>'version')::bigint AS version,r.response->>'fingerprint' AS fingerprint,r.response->'payload' AS payload,r.response->>'state' AS state,COALESCE((r.response->>'attempt_count')::integer,0) AS attempt_count,(r.response->>'next_attempt_at')::timestamptz AS next_attempt_at,r.response->>'lease_owner' AS lease_owner,COALESCE((r.response->>'lease_token')::bigint,0) AS lease_token,(r.response->>'lease_until')::timestamptz AS lease_until,r.response->>'message_id' AS message_id,r.response->>'last_error' AS last_error,(r.response->>'sent_at')::timestamptz AS sent_at,r.created_at,(r.response->>'updated_at')::timestamptz AS updated_at`
const notificationRows = `(SELECT ` + notificationProjection + ` FROM product_acceptance_action_receipts r WHERE r.receipt_scope='notification')`
const taskDeliveryRows = `(SELECT * FROM ` + notificationRows + ` n WHERE kind='task')`
const alertDeliveryRows = `(SELECT * FROM ` + notificationRows + ` n WHERE kind='alert')`
const alertStateRows = `(SELECT * FROM ` + notificationRows + ` n WHERE kind='alert_state')`

func (s *Store) enqueueNotification(ctx context.Context, id, kind string, fields map[string]any, created time.Time) error {
	body := make(map[string]any, len(fields)+8)
	for key, value := range fields {
		body[key] = value
	}
	if id == "" {
		id = uuid.NewString()
	}
	if created.IsZero() {
		created = s.now().UTC()
	}
	body["kind"], body["updated_at"] = kind, created
	if _, ok := body["state"]; !ok {
		body["state"] = "pending"
	}
	if _, ok := body["next_attempt_at"]; !ok {
		body["next_attempt_at"] = created
	}
	if _, ok := body["attempt_count"]; !ok {
		body["attempt_count"] = 0
	}
	if _, ok := body["lease_token"]; !ok {
		body["lease_token"] = 0
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	hash, err := fingerprint(body)
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Exec(`INSERT INTO product_acceptance_action_receipts(id,receipt_scope,scope_id,idempotency_key,request_fingerprint,actor_id,action,response,created_at) VALUES (?,'notification',?,?,?,?,'operational_notice',?::jsonb,?)`, id, id, id, hash, body["recipient_id"], string(raw), created).Error
}
func (s *Store) claimNotification(ctx context.Context, kind string, scope AlertScope, owner string, ttl time.Duration, result any) *gorm.DB {
	return s.db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Raw(`WITH ready AS (
 SELECT id FROM product_acceptance_action_receipts
 WHERE receipt_scope='notification' AND response->>'kind'=? AND (?='task' OR (response->>'environment'=? AND response->>'policy_key'=?))
 AND ((response->>'state' IN ('pending','error') AND (response->>'next_attempt_at')::timestamptz<=clock_timestamp()) OR (response->>'state'='sending' AND (response->>'lease_until')::timestamptz<=clock_timestamp()))
 ORDER BY (response->>'next_attempt_at')::timestamptz,id FOR UPDATE SKIP LOCKED LIMIT 1), claimed AS (
 UPDATE product_acceptance_action_receipts r SET response=r.response || jsonb_build_object('state','sending','attempt_count',COALESCE((r.response->>'attempt_count')::integer,0)+1,'lease_owner',?::text,'lease_token',COALESCE((r.response->>'lease_token')::bigint,0)+1,'lease_until',clock_timestamp()+(? * interval '1 millisecond'),'updated_at',clock_timestamp())
 FROM ready WHERE r.id=ready.id RETURNING r.*)
 SELECT `+notificationProjection+` FROM claimed r`, kind, kind, scope.Environment, scope.PolicyKey, owner, ttl.Milliseconds()).Scan(result)
}
func (s *Store) finishNotification(ctx context.Context, kind, id, owner string, token int64, attempts int, state, message, diagnostic string) error {
	result := s.db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Exec(`UPDATE product_acceptance_action_receipts SET response=response || jsonb_build_object('state',?::text,'message_id',NULLIF(?::text,''),'last_error',NULLIF(?::text,''),'sent_at',CASE WHEN ?='sent' THEN to_jsonb(clock_timestamp()) ELSE response->'sent_at' END,'next_attempt_at',CASE WHEN ?='error' THEN to_jsonb(clock_timestamp()+(? * interval '1 millisecond')) ELSE response->'next_attempt_at' END,'lease_owner',NULL,'lease_until',NULL,'updated_at',clock_timestamp())
 WHERE id=? AND receipt_scope='notification' AND response->>'kind'=? AND response->>'state'='sending' AND response->>'lease_owner'=? AND (response->>'lease_token')::bigint=? AND (response->>'lease_until')::timestamptz>clock_timestamp()`, state, message, diagnostic, state, state, deliveryRetryDelay(attempts).Milliseconds(), id, kind, owner, token)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrLeaseLost
	}
	return nil
}
func (s *Store) skipAlertNotifications(ctx context.Context, scope AlertScope, recipient string) error {
	return s.db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Exec(`UPDATE product_acceptance_action_receipts SET response=response || jsonb_build_object('state','skipped','updated_at',clock_timestamp()) WHERE receipt_scope='notification' AND response->>'kind'='alert' AND response->>'environment'=? AND response->>'policy_key'=? AND response->>'recipient_id'=? AND response->>'state' IN ('pending','error')`, scope.Environment, scope.PolicyKey, recipient).Error
}
func (s *Store) saveAlertState(ctx context.Context, state AlertState) error {
	id := uuid.NewString()
	raw, err := json.Marshal(map[string]any{"kind": "alert_state", "environment": state.Environment, "policy_key": state.PolicyKey, "recipient_id": state.RecipientID, "version": state.Version, "fingerprint": state.Fingerprint, "payload": state.Payload, "state": "digest", "updated_at": state.UpdatedAt})
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Exec(`INSERT INTO product_acceptance_action_receipts(id,receipt_scope,scope_id,idempotency_key,request_fingerprint,actor_id,action,response,created_at) VALUES (?,'notification',?,?,?,?,'operational_notice',?::jsonb,?)
 ON CONFLICT ((response->>'environment'),(response->>'policy_key'),(response->>'recipient_id')) WHERE receipt_scope='notification' AND response->>'kind'='alert_state'
 DO UPDATE SET response=EXCLUDED.response,request_fingerprint=EXCLUDED.request_fingerprint`, id, id, id, state.Fingerprint, state.RecipientID, string(raw), state.UpdatedAt).Error
}
