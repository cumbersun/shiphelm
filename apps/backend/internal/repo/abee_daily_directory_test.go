package repo

import (
	"context"
	"testing"
	"time"
)

func TestDailyDirectoryPostgresExactScopesSentOnlyAndIntegrity(t *testing.T) {
	db, r, job, draft := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	c := dailyTwoPhaseClaim(t, r, job, draft)
	if _, e := r.FreezeDraft(ctx, *c, `{"header":{"title":{"content":"原始完整标题"}}}`, []byte(`[]`), time.Now(), ""); e != nil {
		t.Fatal(e)
	}
	reader := NewAbeeDailyDirectoryReader(db)
	if rows, e := reader.RecentPublishedCards(ctx, job.Environment, job.AppID, job.ChatID, 10); e != nil || len(rows) != 0 {
		t.Fatal("unknown exposed", e)
	}
	if e := r.MarkSent(ctx, job.ID, "om_directory"); e != nil {
		t.Fatal(e)
	}
	if rows, e := reader.RecentPublishedCards(ctx, job.Environment, job.AppID, job.ChatID, 1); e != nil || len(rows) != 1 || rows[0].MessageID != "om_directory" {
		t.Fatal("sent missing", e)
	}
	for _, scope := range [][3]string{{"prod", job.AppID, job.ChatID}, {job.Environment, "other", job.ChatID}, {job.Environment, job.AppID, "other"}} {
		if rows, e := reader.RecentPublishedCards(ctx, scope[0], scope[1], scope[2], 10); e != nil || len(rows) != 0 {
			t.Fatal("cross scope exposed", e)
		}
	}
	if _, e := reader.RecentPublishedCards(ctx, job.Environment, job.AppID, job.ChatID, 21); e == nil {
		t.Fatal("unbounded read")
	}
	if e := db.Exec(`UPDATE lark_abee_daily_summary_send_intents SET content_hash='bad' WHERE job_id=?::uuid`, job.ID).Error; e != nil {
		t.Fatal(e)
	}
	if _, e := reader.RecentPublishedCards(ctx, job.Environment, job.AppID, job.ChatID, 10); e == nil {
		t.Fatal("corrupt frozen content accepted")
	}
}
