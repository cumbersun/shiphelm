package repo

import (
	"context"
	"testing"
	"time"
)

func TestSelectedPublishedCardsPostgresScopesAndFrozenIntegrity(t *testing.T) {
	db, r, job, draft := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	c := dailyTwoPhaseClaim(t, r, job, draft)
	const content = `{"header":{"title":{"content":"完整冻结原文"}}}`
	if _, err := r.FreezeDraft(ctx, *c, content, []byte(`[]`), time.Now(), ""); err != nil {
		t.Fatal(err)
	}
	reader := NewAbeeDailySelectedCardReader(db)
	rows, err := reader.SelectedPublishedCards(ctx, job.Environment, job.AppID, job.ChatID, []string{"om_actual"})
	if err != nil || len(rows) != 0 {
		t.Fatal("UNKNOWN exposed", err)
	}
	if err = r.MarkSent(ctx, job.ID, "om_actual"); err != nil {
		t.Fatal(err)
	}
	rows, err = reader.SelectedPublishedCards(ctx, job.Environment, job.AppID, job.ChatID, []string{"om_actual"})
	if err != nil || len(rows) != 1 || rows[0].Content != content {
		t.Fatal("confirmed frozen original lost", err)
	}
	for _, scope := range [][3]string{{"prod", job.AppID, job.ChatID}, {job.Environment, "other-app", job.ChatID}, {job.Environment, job.AppID, "oc_other"}} {
		rows, err = reader.SelectedPublishedCards(ctx, scope[0], scope[1], scope[2], []string{"om_actual"})
		if err != nil || len(rows) != 0 {
			t.Fatal("cross-scope card exposed", err)
		}
	}
	if _, err = reader.SelectedPublishedCards(ctx, job.Environment, job.AppID, job.ChatID, []string{"om_actual", "om_actual"}); err == nil {
		t.Fatal("duplicate selection accepted")
	}
	if err = db.Exec(`UPDATE lark_abee_daily_summary_send_intents SET content_hash='tampered' WHERE job_id=?::uuid`, job.ID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = reader.SelectedPublishedCards(ctx, job.Environment, job.AppID, job.ChatID, []string{"om_actual"}); err == nil {
		t.Fatal("tampered frozen content exposed")
	}
}
