package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"time"
)

// A manual binding does not grant a requirement identity to this pipeline.
// It summarizes group messages as ordinary content. Auto requirement groups
// remain exclusively owned by the existing requirement pipeline.
func ordinaryBindingFilterSQL(all bool) string {
	if all {
		return " AND b.object_type = 'requirement' AND b.bind_source = 'auto'"
	}
	return ""
}

func NewAbeeDailyAllChatsOrdinaryJobRepository(db *gorm.DB, env, app, chat, sendTime string) *abeeDailySummaryJobRepository {
	r := NewAbeeDailyOrdinaryScopedJobRepository(db, env, app, chat, "", sendTime)
	r.ordinaryAllChats = true
	return r
}

func NewAbeeDailyAllChatsOrdinaryDeliveryRepository(db *gorm.DB, env, app, chat string, maxAge time.Duration) AbeeDailyQueuedDeliveryRepository {
	r := NewAbeeDailyOrdinaryDeliveryRepository(db, env, app, chat, "", maxAge).(*abeeDailyQueuedDeliveryRepository)
	r.ordinaryAllChats = true
	r.formalAllChats = true
	return r
}

// Both formal pipelines share a per-chat/day publication fence. A binding
// change must not turn an already sent (or uncertain) daily into a second send.
func NewAbeeDailyAllChatsRequirementDeliveryRepository(db *gorm.DB, env, app string, maxAgeMonths int) AbeeDailyQueuedDeliveryRepository {
	r := NewAbeeDailyQueuedDeliveryRepository(db, env, app, "", maxAgeMonths).(*abeeDailyQueuedDeliveryRepository)
	r.formalAllChats = true
	return r
}

func guardFormalDailyPublication(ctx context.Context, tx *gorm.DB, job AbeeDailySummaryJob) error {
	if job.RunKind != "daily" {
		return fmt.Errorf("formal daily guard rejects debug job")
	}
	key, _ := json.Marshal([]string{job.Environment, job.AppID, job.ChatID, job.LocalDate.Format(time.DateOnly)})
	if err := tx.WithContext(ctx).Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?, 0))`, string(key)).Error; err != nil {
		return err
	}
	var exists bool
	err := tx.WithContext(ctx).Raw(`SELECT EXISTS (
 SELECT 1 FROM lark_abee_daily_summary_jobs j
 WHERE j.environment=? AND j.app_id=? AND j.chat_id=? AND j.local_date=?::date AND j.run_kind='daily' AND j.id<>?::uuid
 AND (j.status='SENT' OR EXISTS (SELECT 1 FROM lark_abee_daily_summary_send_intents i WHERE i.job_id=j.id AND i.status<>'PREPARED'))
 )`, job.Environment, job.AppID, job.ChatID, job.LocalDate.Format(time.DateOnly), job.ID).Scan(&exists).Error
	if err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("daily group already sent or awaiting receipt for this date")
	}
	return nil
}
