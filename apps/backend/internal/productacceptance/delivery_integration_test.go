package productacceptance

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"reflect"
	"testing"
	"time"
)

type testDeliverySender func(context.Context, Delivery) (string, error)

func (f testDeliverySender) Send(ctx context.Context, d Delivery) (string, error) { return f(ctx, d) }
func testDeliveryPersistence(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	var target struct{ MissionID, ReviewerID string }
	if err := db.Raw(`SELECT ar.mission_id,ar.reviewer_id FROM mission_acceptance_records ar JOIN missions m ON m.id=ar.mission_id WHERE m.title LIKE '%REQ-PREPARED%' AND ar.role='owner' LIMIT 1`).Scan(&target).Error; err != nil || target.MissionID == "" {
		t.Fatalf("target %+v %v", target, err)
	}
	var originalSchedule struct {
		PlannedStartAt, PlannedEndAt, UpdatedAt *time.Time
	}
	if err := db.Table("missions").Select("planned_start_at,planned_end_at,updated_at").Where("id=?", target.MissionID).Take(&originalSchedule).Error; err != nil {
		t.Fatal(err)
	}
	insert := func(recipient string) string {
		id := uuid.NewString()
		if err := db.Exec(`INSERT INTO product_acceptance_deliveries(id,mission_id,recipient_id,event_key,payload,next_attempt_at) VALUES (?,?,?,?,'{}',clock_timestamp()-interval '1 second')`, id, target.MissionID, recipient, uuid.NewString()).Error; err != nil {
			t.Fatal(err)
		}
		return id
	}
	id := insert(target.ReviewerID)
	called := false
	err := store.Transaction(ctx, func(tx *Store) error {
		_, err := tx.ProcessDelivery(ctx, "inside-transaction", testDeliverySender(func(context.Context, Delivery) (string, error) { called = true; return "bad-message", nil }))
		if err == nil {
			return errors.New("allowed network call inside transaction")
		}
		return err
	})
	if !errors.Is(err, ErrInvalidState) || called {
		t.Fatalf("transaction boundary bypassed %v called=%v", err, called)
	}
	a, err := store.ClaimDelivery(ctx, "delivery-a", time.Minute)
	if err != nil || a == nil || a.ID != id {
		t.Fatalf("claim %+v %v", a, err)
	}
	none, err := store.ClaimDelivery(ctx, "delivery-b", time.Minute)
	if err != nil || none != nil {
		t.Fatalf("same live delivery claimed twice %+v %v", none, err)
	}
	if err := db.Exec(`UPDATE product_acceptance_deliveries SET lease_until=clock_timestamp()-interval '1 second' WHERE id=?`, id).Error; err != nil {
		t.Fatal(err)
	}
	b, err := store.ClaimDelivery(ctx, "delivery-b", time.Minute)
	if err != nil || b == nil || b.ID != id || b.LeaseToken <= a.LeaseToken {
		t.Fatalf("delivery recovery %+v %v", b, err)
	}
	if err := store.FinishDelivery(ctx, *a, "sent", "old-message", ""); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("stale delivery ack %v", err)
	}
	if err := store.FinishDelivery(ctx, *b, "sent", "message-1", ""); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE product_acceptance_deliveries SET payload='{"changed":true}' WHERE id=?`, id).Error; err == nil {
		t.Fatal("durable notification payload is mutable")
	}
	uncertain := insert(target.ReviewerID)
	sent := map[string]string{}
	calls := 0
	sender := testDeliverySender(func(ctx context.Context, d Delivery) (string, error) {
		calls++
		// A separate read sees the sending claim before the external call starts.
		var state string
		if err := db.Table("product_acceptance_deliveries").Select("state").Where("id=?", d.ID).Scan(&state).Error; err != nil || state != "sending" {
			t.Fatalf("send before claim commit %s %v", state, err)
		}
		if message := sent[d.ID]; message != "" {
			return message, nil
		}
		sent[d.ID] = "message-2"
		return "", errors.New("fake response lost after provider accepted message")
	})
	if handled, err := store.ProcessDelivery(ctx, "delivery-worker", sender); !handled || err == nil {
		t.Fatalf("send failure hidden %v %v", handled, err)
	}
	var failed Delivery
	if err := db.Where("id=?", uncertain).Take(&failed).Error; err != nil {
		t.Fatal(err)
	}
	if failed.State != "error" || failed.AttemptCount != 1 || !failed.NextAttemptAt.After(time.Now()) {
		t.Fatalf("backoff not persisted %+v", failed)
	}
	if handled, err := store.ProcessDelivery(ctx, "delivery-worker", sender); handled || err != nil {
		t.Fatalf("ignored retry deadline %v %v", handled, err)
	}
	if err := db.Exec(`UPDATE product_acceptance_deliveries SET next_attempt_at=clock_timestamp()-interval '1 second' WHERE id=?`, uncertain).Error; err != nil {
		t.Fatal(err)
	}
	if handled, err := store.ProcessDelivery(ctx, "delivery-worker", sender); !handled || err != nil {
		t.Fatalf("retry %v %v", handled, err)
	}
	if calls != 2 || len(sent) != 1 {
		t.Fatalf("unstable provider dedupe identity calls=%d unique=%d", calls, len(sent))
	}
	insert(uuid.NewString())
	if handled, err := store.ProcessDelivery(ctx, "delivery-worker", sender); !handled || err != nil || calls != 2 {
		t.Fatalf("obsolete recipient sent %v %v calls=%d", handled, err, calls)
	}
	concurrent := insert(target.ReviewerID)
	type claimAttempt struct {
		row *Delivery
		err error
	}
	claims := make(chan claimAttempt, 8)
	for i := 0; i < 8; i++ {
		go func() {
			row, err := store.ClaimDelivery(ctx, uuid.NewString(), time.Minute)
			claims <- claimAttempt{row, err}
		}()
	}
	winners := 0
	for i := 0; i < 8; i++ {
		attempt := <-claims
		if attempt.err != nil {
			t.Fatal(attempt.err)
		}
		if attempt.row != nil {
			winners++
			if attempt.row.ID != concurrent {
				t.Fatal("unexpected ready row")
			}
			if err := store.FinishDelivery(ctx, *attempt.row, "sent", "message-concurrent", ""); err != nil {
				t.Fatal(err)
			}
		}
	}
	if winners != 1 {
		t.Fatalf("concurrent delivery winners %d", winners)
	}

	var finalSchedule struct {
		PlannedStartAt, PlannedEndAt, UpdatedAt *time.Time
	}
	if err := db.Table("missions").Select("planned_start_at,planned_end_at,updated_at").Where("id=?", target.MissionID).Take(&finalSchedule).Error; err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(originalSchedule, finalSchedule) {
		t.Fatal("notification retries changed task schedule or version")
	}

}
