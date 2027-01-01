package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

const schedulingJobsTable = "requirement_scheduling_backfill_jobs"

var (
	ErrSchedulingJobConflict      = errors.New("补全任务已在执行，或幂等键已用于另一请求")
	ErrSchedulingBackfillDisabled = errors.New("开源自托管默认配置下历史排期回填功能已停用")
)

type SchedulingJob struct {
	Applied     int             `json:"applied" gorm:"-"`
	Skipped     int             `json:"skipped" gorm:"-"`
	Failed      int             `json:"failed" gorm:"-"`
	ID          string          `json:"jobId"`
	Mode        string          `json:"mode"`
	Status      string          `json:"status"`
	Scanned     int             `json:"scanned"`
	Matched     int             `json:"matched"`
	Tasks       int             `json:"tasks"`
	Closed      int             `json:"closed"`
	Failures    json.RawMessage `json:"failures" gorm:"type:jsonb"`
	CursorID    *string         `json:"-"`
	RequestedBy string          `json:"requestedBy"`
	CreatedAt   time.Time       `json:"createdAt"`
	UpdatedAt   time.Time       `json:"updatedAt"`
}

func (j *SchedulingJob) setCounts() {
	var failures []json.RawMessage
	_ = json.Unmarshal(j.Failures, &failures)
	j.Failed = len(failures)
	j.Skipped = j.Scanned - j.Matched - j.Failed
	if j.Mode == "apply" {
		j.Applied = j.Matched
	}
}

func (l *LifecycleAPILogic) SchedulingJob(id string) (SchedulingJob, error) {
	if !l.svcCtx.Conf().SchedulingBackfillEnabled() {
		return SchedulingJob{}, ErrSchedulingBackfillDisabled
	}
	var j SchedulingJob
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table(schedulingJobsTable).Where("id=?", id).Take(&j).Error
	j.setCounts()
	return j, err
}

func (l *LifecycleAPILogic) CreateSchedulingJob(mode, key, user string) (SchedulingJob, error) {
	if !l.svcCtx.Conf().SchedulingBackfillEnabled() {
		return SchedulingJob{}, ErrSchedulingBackfillDisabled
	}
	var j SchedulingJob
	db := l.svcCtx.DefaultDB.WithContext(l.ctx)
	err := db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("INSERT INTO "+schedulingJobsTable+" (id,mode,idempotency_key,requested_by) VALUES (?,?,?,?) ON CONFLICT DO NOTHING", uuid.NewString(), mode, key, user).Error; e != nil {
			return e
		}
		e := tx.Table(schedulingJobsTable).Where("idempotency_key=?", key).Take(&j).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return ErrSchedulingJobConflict
		}
		if e != nil {
			return e
		}
		if j.Mode != mode || j.RequestedBy != user {
			return ErrSchedulingJobConflict
		}
		return nil
	})
	j.setCounts()
	return j, err
}

// Each claim covers exactly one requirement and its cursor update. Releasing
// the job row lock on process failure rolls back both, including activity writes.
func (l *LifecycleAPILogic) stepSchedulingJob() (bool, error) {
	if !l.svcCtx.Conf().SchedulingBackfillEnabled() {
		return false, nil
	}
	worked := false
	err := l.withAtomicModelTransaction(func(tx *LifecycleAPILogic) error {
		db := tx.svcCtx.DefaultDB.WithContext(tx.ctx)
		var j SchedulingJob
		if err := db.Raw("SELECT * FROM " + schedulingJobsTable + " WHERE status IN ('queued','running') ORDER BY created_at,id LIMIT 1 FOR UPDATE SKIP LOCKED").Scan(&j).Error; err != nil {
			return err
		}
		if j.ID == "" {
			return nil
		}
		worked = true
		regular := tx.svcCtx.Conf().RequirementTypeSwitch.RegularTemplateID
		q := db.Table("requirements").Select("id,requirement_no").Where("deleted_at IS NULL AND template_id=COALESCE(NULLIF(?, '')::uuid,(SELECT id FROM requirement_templates WHERE is_default AND status='PUBLISHED' AND deleted_at IS NULL LIMIT 1))", regular)
		if j.CursorID != nil {
			q = q.Where("id > ?", *j.CursorID)
		}
		var next struct{ ID, RequirementNo string }
		if err := q.Order("id").Limit(1).Scan(&next).Error; err != nil {
			return err
		}
		job := db.Table(schedulingJobsTable).Where("id=?", j.ID)
		if next.ID == "" {
			return job.Updates(map[string]any{"status": gorm.Expr("CASE WHEN jsonb_array_length(failures)>0 THEN 'completed_with_errors' ELSE 'completed' END"), "updated_at": time.Now()}).Error
		}
		if err := db.Exec("SAVEPOINT scheduling_item").Error; err != nil {
			return err
		}
		result, e := tx.reconcileScheduling(next.ID, j.Mode)
		changes := map[string]any{"status": "running", "cursor_id": next.ID, "updated_at": time.Now(), "scanned": j.Scanned + 1}
		if e != nil {
			if err := db.Exec("ROLLBACK TO SAVEPOINT scheduling_item").Error; err != nil {
				return err
			}
			failure, _ := json.Marshal([]map[string]string{{"requirementId": next.ID, "requirementNo": next.RequirementNo, "reason": e.Error()}})
			changes["failures"] = gorm.Expr("failures || ?::jsonb", string(failure))
		} else if result.Matched {
			changes["matched"] = j.Matched + 1
			changes["tasks"] = int64(j.Tasks) + result.Tasks
			if result.Closes {
				changes["closed"] = j.Closed + 1
			}
		}
		return job.Updates(changes).Error
	})
	return worked, err
}

func StartSchedulingBackfillWorker(ctx context.Context, sc *svc.ServiceContext) {
	if sc == nil || sc.DefaultDB == nil || !sc.Conf().SchedulingBackfillEnabled() {
		return
	}
	go func() {
		for ctx.Err() == nil {
			l := NewLifecycleAPILogic(ctx, sc)
			worked, err := l.stepSchedulingJob()
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				logx.WithContext(ctx).Error(fmt.Errorf("scheduling backfill: %w", err))
			}
			if worked && err == nil {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Second):
			}
		}
	}()
}
