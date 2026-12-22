package logic

import (
	"context"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/casehash"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

// 对账任务（§4.3，批次二 A）：过期阻塞回收 + 计数/物化列对账 + 版本 1:1 不变式校验。
// 简化实现：进程内 ticker（单实例足够；多实例时 ReclaimExpiredBlocking 的条件更新天然幂等）。

const (
	caseReconcileInterval      = 10 * time.Minute
	caseBlockingImportTTL      = 30 * time.Minute
	caseBlockingReviewTTL      = 10 * time.Minute
	caseBlockingHashMigrateTTL = 30 * time.Minute
)

// StartCaseReconcileWorker 启动对账循环。
func StartCaseReconcileWorker(ctx context.Context, svcCtx *svc.ServiceContext) {
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(caseReconcileInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				caseReconcileOnce(ctx, svcCtx)
			}
		}
	}()
	// 启动即修一次 md 集合的用例数（历史上被对账按 cases 表清零的集合，不等下一轮）。
	go caseReconcileMarkdownCounts(ctx, svcCtx)
}

// caseReconcileMarkdownCounts md 集合用例数对账：没有 cases 行，用例数 = 最新版本行的 case_count；
// 不一致（早期对账误清零）就按版本行修回。
func caseReconcileMarkdownCounts(ctx context.Context, svcCtx *svc.ServiceContext) {
	res := svcCtx.DefaultDB.WithContext(ctx).Exec(`update case_sets s set active_case_count = v.case_count
		from case_set_markdown_versions v
		where v.set_id = s.id and v.version = s.markdown_version
		  and s.markdown_version > 0 and s.deleted_at is null and s.active_case_count <> v.case_count`)
	if res.Error != nil {
		logx.Errorf("[case-reconcile] repair markdown counts failed: %v", res.Error)
		return
	}
	if res.RowsAffected > 0 {
		logx.Infof("[case-reconcile] repaired markdown set counts: %d", res.RowsAffected)
	}
}

func caseReconcileOnce(ctx context.Context, svcCtx *svc.ServiceContext) {
	// 1. 过期阻塞回收（#91）。
	for _, spec := range []struct {
		op  string
		ttl time.Duration
	}{
		{"IMPORTING", caseBlockingImportTTL},
		{"REVIEW_ACTIVATING", caseBlockingReviewTTL},
		{"HASH_MIGRATING", caseBlockingHashMigrateTTL},
	} {
		reclaimed, err := svcCtx.CaseSetRepo.ReclaimExpiredBlocking(ctx, spec.op, spec.ttl)
		if err != nil {
			logx.Errorf("[case-reconcile] reclaim %s failed: %v", spec.op, err)
			continue
		}
		if len(reclaimed) > 0 {
			logx.Errorf("[case-reconcile] reclaimed expired %s blocking: %v", spec.op, reclaimed)
		}
	}

	// 2. 计数与物化列对账：近窗口有更新的结构化集合（每轮 ≤20）；md 集合另走版本行对账。
	caseReconcileMarkdownCounts(ctx, svcCtx)
	var setIDs []string
	if err := svcCtx.DefaultDB.WithContext(ctx).Raw(`select id from case_sets
		where deleted_at is null and markdown_version = 0 and updated_at > ? order by updated_at desc limit 20`,
		time.Now().Add(-2*caseReconcileInterval)).Scan(&setIDs).Error; err != nil {
		logx.Errorf("[case-reconcile] list sets failed: %v", err)
		return
	}
	for _, setID := range setIDs {
		if err := svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			return caseRecomputeEffective(tx, setID, nil)
		}); err != nil {
			logx.Errorf("[case-reconcile] recompute %s failed: %v", setID, err)
		}
	}

	caseReviewReminders(ctx, svcCtx)

	// 3. 版本 1:1 不变式抽查（独立告警通道=错误日志，§18 CASE_INVARIANT_VIOLATION 口径）。
	var bad []string
	if err := svcCtx.DefaultDB.WithContext(ctx).Raw(`select c.id from cases c
		where not exists (select 1 from case_versions v where v.case_id = c.id and v.version = c.version)
		order by c.updated_at desc limit 50`).Scan(&bad).Error; err == nil && len(bad) > 0 {
		logx.Errorf("[case-reconcile] CASE_INVARIANT_VIOLATION sampled cases: %v", bad)
	}
}

// CaseHashMigrate 哈希惰性迁移（#92 机制；当前 V1→V1 空跑演练）：
// HASH_MIGRATING 互斥 → 锚点备份入 case_hash_migration_log → 热数据重算
// （cases 当前行 + approved_* 锚点 + OPEN 评审锚定）→ 解除。历史版本不批量重写（读取路径按需归一）。
func CaseHashMigrate(ctx context.Context, svcCtx *svc.ServiceContext, setID string) (int, *CaseError) {
	set, err := svcCtx.CaseSetRepo.Get(ctx, setID)
	if err != nil {
		return 0, caseSetErr(err)
	}
	taskID := "hash-migrate-v" + itoa64(int64(casehash.Version))
	if err := svcCtx.CaseSetRepo.AcquireBlocking(ctx, setID, "HASH_MIGRATING", taskID); err != nil {
		return 0, caseSetErr(err)
	}
	defer func() { _ = svcCtx.CaseSetRepo.ReleaseBlocking(context.Background(), setID, taskID) }()

	migrated := 0
	err = svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []repo.CaseRow
		if err := tx.Where("set_id = ? and deleted_at is null", setID).Find(&rows).Error; err != nil {
			return err
		}
		var review repo.CaseReviewRow
		hasOpen := tx.Where("set_id = ? and status = 'OPEN'", setID).First(&review).Error == nil
		for i := range rows {
			row := &rows[i]
			// 锚点备份（可原子回滚）。
			if err := tx.Exec(`insert into case_hash_migration_log
				(hash_version, case_id, backup_approved_case_version, backup_approved_content_hash, backup_approved_hash_version)
				values (?, ?, ?, ?, ?)`, casehash.Version, row.ID,
				row.ApprovedCaseVersion, row.ApprovedContentHash, row.ApprovedHashVersion).Error; err != nil {
				return err
			}
			data, err := rowToCaseData(row)
			if err != nil {
				return err
			}
			newHash := hashOf(data)
			anchorMatchedOld := row.ApprovedContentHash != "" && row.ApprovedContentHash == row.ContentHash
			if err := tx.Exec(`update cases set content_hash = ?, hash_version = ? where id = ?`,
				newHash, casehash.Version, row.ID).Error; err != nil {
				return err
			}
			// 锚点等值保持：迁移前锚点与当前内容一致的，按新规则同步换算（语义不变）。
			if anchorMatchedOld {
				if err := tx.Exec(`update cases set approved_content_hash = ?, approved_hash_version = ?
					where id = ?`, newHash, casehash.Version, row.ID).Error; err != nil {
					return err
				}
			}
			if hasOpen && row.ContentHash != newHash {
				// OPEN 评审锚定换算：旧哈希等于行哈希的 scope/marks 同步重锚。
				if err := tx.Exec(`update case_review_scope_items set anchored_content_hash = ?, anchored_hash_version = ?
					where review_id = ? and case_id = ? and anchored_content_hash = ?`,
					newHash, casehash.Version, review.ID, row.ID, row.ContentHash).Error; err != nil {
					return err
				}
				if err := tx.Exec(`update case_review_marks set anchored_content_hash = ?, anchored_hash_version = ?
					where review_id = ? and case_id = ? and anchored_content_hash = ? and invalidated = false`,
					newHash, casehash.Version, review.ID, row.ID, row.ContentHash).Error; err != nil {
					return err
				}
			}
			migrated++
		}
		return nil
	})
	if err != nil {
		return 0, caseSetErr(err)
	}
	_ = set
	return migrated, nil
}

// CaseSyncStateResp 同步状态（批次三启用同步 worker；批次一仅落表读口，缺省 UNSYNCED）。
type CaseSyncStateResp struct {
	SetID string              `json:"set_id"`
	Items []CaseSyncStateItem `json:"items"`
}

type CaseSyncStateItem struct {
	CaseID        string `json:"case_id"`
	State         string `json:"state"`
	SyncedVersion int64  `json:"synced_version,omitempty"`
	LastError     string `json:"last_error,omitempty"`
	UpdatedAt     string `json:"updated_at,omitempty"`
}

// CaseSyncState 集合内逐用例同步状态（无行=UNSYNCED，不逐条补全）。
func CaseSyncState(ctx context.Context, svcCtx *svc.ServiceContext, setID string) (*CaseSyncStateResp, *CaseError) {
	if _, cerr := CaseSetGet(ctx, svcCtx, setID); cerr != nil {
		return nil, cerr
	}
	var rows []struct {
		CaseID        string     `gorm:"column:case_id"`
		State         string     `gorm:"column:state"`
		SyncedVersion *int64     `gorm:"column:synced_version"`
		LastError     string     `gorm:"column:last_error"`
		UpdatedAt     *time.Time `gorm:"column:updated_at"`
	}
	if err := svcCtx.DefaultDB.WithContext(ctx).Raw(`select case_id, state, synced_version, last_error, updated_at
		from case_context_sync_states where set_id = ?`, setID).Scan(&rows).Error; err != nil {
		return nil, caseSetErr(err)
	}
	resp := &CaseSyncStateResp{SetID: setID, Items: []CaseSyncStateItem{}}
	for _, row := range rows {
		item := CaseSyncStateItem{CaseID: row.CaseID, State: row.State, LastError: row.LastError}
		if row.SyncedVersion != nil {
			item.SyncedVersion = *row.SyncedVersion
		}
		if row.UpdatedAt != nil {
			item.UpdatedAt = row.UpdatedAt.Format(time.RFC3339)
		}
		resp.Items = append(resp.Items, item)
	}
	return resp, nil
}

// caseReviewReminders 到期/逾期提醒标记（幂等：reminded_at/overdue_reminded_at；
// 通知通道随 Lark 接入补齐，当前记录 + 日志）。
func caseReviewReminders(ctx context.Context, svcCtx *svc.ServiceContext) {
	now := time.Now()
	db := svcCtx.DefaultDB.WithContext(ctx)
	var due []repo.CaseReviewRow
	if err := db.Where(`status = 'OPEN' and due_at is not null and due_at < ? and overdue_reminded_at is null`, now).
		Limit(50).Find(&due).Error; err != nil {
		logx.Errorf("[case-reconcile] load overdue reviews failed: %v", err)
		return
	}
	for _, r := range due {
		if err := db.Exec(`update case_reviews set overdue_reminded_at = now() where id = ? and overdue_reminded_at is null`, r.ID).Error; err != nil {
			continue
		}
		logx.Infof("[case-review] review %s (set %s) overdue, owner=%s", r.ID, r.SetID, r.OwnerID)
	}
}
