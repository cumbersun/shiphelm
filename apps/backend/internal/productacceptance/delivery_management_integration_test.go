package productacceptance

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func testDeliveryManagement(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	var target struct{ MissionID, ReviewerID, RequirementID string }
	if err := db.Raw(`SELECT ar.mission_id,ar.reviewer_id,ar.requirement_id FROM mission_acceptance_records ar JOIN missions m ON m.id=ar.mission_id WHERE m.title LIKE '%REQ-PREPARED%' AND ar.role='owner' LIMIT 1`).Scan(&target).Error; err != nil || target.MissionID == "" {
		t.Fatal(target, err)
	}
	var original struct {
		Status    string
		DeletedAt *time.Time
	}
	if err := db.Table("missions").Select("status,deleted_at").Where("id=?", target.MissionID).Take(&original).Error; err != nil {
		t.Fatal(err)
	}
	actor := ManagementActor{UserID: uuid.NewString(), CanManage: true}
	for _, kind := range []string{"active", "old_recipient", "completed", "canceled", "deleted"} {
		t.Run(kind, func(t *testing.T) {
			t.Cleanup(func() {
				if err := db.Exec(`UPDATE missions SET status=?,deleted_at=? WHERE id=?`, original.Status, original.DeletedAt, target.MissionID).Error; err != nil {
					t.Error(err)
				}
			})
			status := "pending"
			var deletedAt *time.Time
			recipient := target.ReviewerID
			switch kind {
			case "old_recipient":
				recipient = uuid.NewString()
			case "completed", "canceled":
				status = kind
			case "deleted":
				at := time.Now().UTC()
				deletedAt = &at
			}
			if err := db.Exec(`UPDATE missions SET status=?,deleted_at=? WHERE id=?`, status, deletedAt, target.MissionID).Error; err != nil {
				t.Fatal(err)
			}
			id := uuid.NewString()
			if err := db.Exec(`INSERT INTO product_acceptance_deliveries(id,mission_id,recipient_id,event_key,payload,state,attempt_count,last_error,next_attempt_at) VALUES (?,?,?,?,'{}','error',2,'internal provider failure',clock_timestamp()-interval '1 second')`, id, target.MissionID, recipient, uuid.NewString()).Error; err != nil {
				t.Fatal(err)
			}
			page, err := store.Diagnostics(ctx, actor, DiagnosticsQuery{RequirementID: target.RequirementID, PageSize: 100})
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, entry := range page.Entries {
				if entry.Kind == "delivery" && entry.ID == id {
					found = true
					if kind == "active" {
						var fields map[string]any
						raw, _ := json.Marshal(entry)
						_ = json.Unmarshal(raw, &fields)
						if fields["attempts"] != float64(2) || fields["nextAttemptAt"] == nil || entry.Message != "notification_failed" || entry.MissionID != target.MissionID {
							t.Error("active delivery lacks safe retry progress", entry, fields)
						}
					}
				}
			}
			if found != (kind == "active") {
				t.Error("inactive delivery exposed as actionable", kind, found, page)
			}
			calls := 0
			sender := testDeliverySender(func(context.Context, Delivery) (string, error) { calls++; return "delivery-management-message", nil })
			processed, err := store.ProcessDelivery(ctx, "delivery-management", sender)
			if err != nil || !processed {
				t.Fatal("delivery did not settle", processed, err)
			}
			var final string
			if err := db.Table("product_acceptance_deliveries").Select("state").Where("id=?", id).Scan(&final).Error; err != nil {
				t.Fatal(err)
			}
			if kind == "active" {
				if calls != 1 || final != "sent" {
					t.Fatal("active delivery not retried", calls, final)
				}
			} else if calls != 0 || final != "skipped" {
				t.Error("inactive delivery was sent", kind, calls, final)
			}
		})
	}
}
