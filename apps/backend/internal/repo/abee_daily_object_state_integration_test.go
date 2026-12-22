package repo

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestDailyObjectHistoryIntegrationRequiresSentAndSameBindingEpoch(t *testing.T) {
	db, r, j, d := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	j.GroupScope = "auto_requirement"
	ref := AbeeDailyObjectReference{SourceMessageID: "om_actual", AuthorOpenID: "ou_author", SourceVersion: strings.Repeat("a", 64), Reference: "REQ-6493", ObjectType: "requirement", ObjectID: "11111111-1111-4111-8111-111111111111", SeenAt: time.Now().Add(-time.Hour)}
	d.ObjectReferences = []AbeeDailyObjectReference{ref}
	c := dailyTwoPhaseClaim(t, r, j, d)
	fact := AbeeDailyObjectFact{AbeeDailyObjectReference: ref, Outcome: "verified", Status: "IN_PROGRESS", CheckedAt: time.Now(), BusinessStateChanged: true}
	c.ObjectSnapshot, _ = json.Marshal([]AbeeDailyObjectFact{fact})
	if _, e := r.FreezeDraft(ctx, *c, `{"elements":[]}`, []byte("[]"), time.Now(), ""); e != nil {
		t.Fatal(e)
	}
	if e := db.Exec(`INSERT INTO lark_abee_group_memberships(environment,app_id,chat_id,state,first_seen_at,joined_at,last_observed_at) VALUES (?,?,?,'joined',?,?,now())`, j.Environment, j.AppID, j.ChatID, j.WindowStart, j.WindowStart).Error; e != nil {
		t.Fatal(e)
	}
	next := j
	next.WindowStart = j.WindowEnd
	next.WindowEnd = j.WindowEnd.AddDate(0, 0, 1)
	next.LocalDate = next.WindowStart
	h := NewAbeeDailyObjectStateRepository(db)
	before, e := h.LoadPublishedObjects(ctx, next, 7)
	if e != nil || len(before.References) != 0 {
		t.Fatalf("SEND_UNKNOWN advanced baseline: %+v %v", before, e)
	}
	if e := r.MarkSent(ctx, j.ID, "om_sent"); e != nil {
		t.Fatal(e)
	}
	after, e := h.LoadPublishedObjects(ctx, next, 7)
	if e != nil || len(after.References) != 1 || len(after.Facts) != 1 || after.Facts[0].Status != "IN_PROGRESS" {
		t.Fatalf("SENT evidence absent: %+v %v", after, e)
	}
	if after.Facts[0].BusinessStateChanged {
		t.Fatal("published baseline retained transient publication eligibility")
	}
	if e := db.Exec(`UPDATE lark_chat_bindings SET object_id=gen_random_uuid() WHERE chat_id=?`, j.ChatID).Error; e != nil {
		t.Fatal(e)
	}
	rebound, e := h.LoadPublishedObjects(ctx, next, 7)
	if e != nil || len(rebound.References) != 0 {
		t.Fatalf("rebind reused old source: %+v %v", rebound, e)
	}
}

func TestDailyObjectFreezeRejectsFactOutsideFrozenReferences(t *testing.T) {
	_, r, j, d := dailyTwoPhaseFixture(t)
	c := dailyTwoPhaseClaim(t, r, j, d)
	ref := AbeeDailyObjectReference{SourceMessageID: "om_other", AuthorOpenID: "ou_other", SourceVersion: strings.Repeat("a", 64), Reference: "WI-999", ObjectType: "work_item", ObjectID: "11111111-1111-4111-8111-111111111111", SeenAt: time.Now()}
	c.ObjectSnapshot, _ = json.Marshal([]AbeeDailyObjectFact{{AbeeDailyObjectReference: ref, Outcome: "verified", Status: "DONE", CheckedAt: time.Now()}})
	if _, e := r.FreezeDraft(context.Background(), *c, `{"elements":[]}`, []byte("[]"), time.Now(), ""); e == nil {
		t.Fatal("foreign object fact crossed frozen draft scope")
	}
}
