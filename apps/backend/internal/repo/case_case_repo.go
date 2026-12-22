package repo

import (
	"context"
	"errors"

	"gorm.io/gorm"
)

// 用例行仓储与提交事务原语（技术方案 §5.3）。
// 事务不变式：先 FOR UPDATE 锁 case_sets 行，再按 case_id 升序锁 cases 行；
// 每次内容写入 cases.version+1 且必有对应 case_versions 行（1:1，无兜底查找）。

var (
	ErrCaseNotFound         = errors.New("case not found")
	ErrCaseVersionNotFound  = errors.New("case version record not found (invariant violation)")
	ErrCaseExternalConflict = errors.New("case external id already exists in set")
)

// CaseRepository 用例读仓储（列表/graph/批量读）。
type CaseRepository interface {
	Get(ctx context.Context, id string) (*CaseRow, error)
	GetIncludingDeleted(ctx context.Context, id string) (*CaseRow, error)
	ListByIDs(ctx context.Context, ids []string) ([]CaseRow, error)
	ListBySet(ctx context.Context, setID string) ([]CaseRow, error)
	ListGroups(ctx context.Context, setID string) ([]CaseGroupRow, error)
	GetVersion(ctx context.Context, caseID string, version int64) (*CaseVersionRow, error)
	ListVersions(ctx context.Context, caseID string, limit int) ([]CaseVersionRow, error)
	FindByExternal(ctx context.Context, setID, source, externalID string) (*CaseRow, error)
	ListCommitsSince(ctx context.Context, setID string, sinceSeq int64, limit int) ([]CaseCommitRow, map[int64][]string, error)
}

type caseRepo struct{ db *gorm.DB }

// NewCaseRepository 构造用例读仓储。
func NewCaseRepository(db *gorm.DB) CaseRepository { return &caseRepo{db: db} }

func (r *caseRepo) Get(ctx context.Context, id string) (*CaseRow, error) {
	var row CaseRow
	err := r.db.WithContext(ctx).Where("id = ? and deleted_at is null", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCaseNotFound
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *caseRepo) GetIncludingDeleted(ctx context.Context, id string) (*CaseRow, error) {
	var row CaseRow
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCaseNotFound
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *caseRepo) ListByIDs(ctx context.Context, ids []string) ([]CaseRow, error) {
	var rows []CaseRow
	err := r.db.WithContext(ctx).Where("id in ? and deleted_at is null", ids).Find(&rows).Error
	return rows, err
}

func (r *caseRepo) ListBySet(ctx context.Context, setID string) ([]CaseRow, error) {
	var rows []CaseRow
	err := r.db.WithContext(ctx).
		Where("set_id = ? and deleted_at is null", setID).
		Order("sort_key, display_no").Find(&rows).Error
	return rows, err
}

func (r *caseRepo) ListGroups(ctx context.Context, setID string) ([]CaseGroupRow, error) {
	var rows []CaseGroupRow
	err := r.db.WithContext(ctx).
		Where("set_id = ? and deleted_at is null", setID).
		Order("sort_key, created_at").Find(&rows).Error
	return rows, err
}

func (r *caseRepo) GetVersion(ctx context.Context, caseID string, version int64) (*CaseVersionRow, error) {
	var row CaseVersionRow
	err := r.db.WithContext(ctx).
		Where("case_id = ? and version = ?", caseID, version).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// 严格等值，无「≤版本兜底」（#69）：缺失即不变式破坏。
		return nil, ErrCaseVersionNotFound
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *caseRepo) ListVersions(ctx context.Context, caseID string, limit int) ([]CaseVersionRow, error) {
	if limit <= 0 {
		limit = 50
	}
	var rows []CaseVersionRow
	err := r.db.WithContext(ctx).
		Where("case_id = ?", caseID).Order("version desc").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *caseRepo) FindByExternal(ctx context.Context, setID, source, externalID string) (*CaseRow, error) {
	var row CaseRow
	err := r.db.WithContext(ctx).
		Where("set_id = ? and external_source = ? and external_id = ?", setID, source, externalID).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCaseNotFound
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *caseRepo) ListCommitsSince(ctx context.Context, setID string, sinceSeq int64, limit int) ([]CaseCommitRow, map[int64][]string, error) {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	var commits []CaseCommitRow
	if err := r.db.WithContext(ctx).
		Where("set_id = ? and commit_seq > ?", setID, sinceSeq).
		Order("commit_seq").Limit(limit).Find(&commits).Error; err != nil {
		return nil, nil, err
	}
	touched := map[int64][]string{}
	if len(commits) > 0 {
		var rows []CaseCommitCaseRow
		if err := r.db.WithContext(ctx).
			Where("set_id = ? and commit_seq >= ? and commit_seq <= ?",
				setID, commits[0].CommitSeq, commits[len(commits)-1].CommitSeq).
			Find(&rows).Error; err != nil {
			return nil, nil, err
		}
		for _, row := range rows {
			touched[row.CommitSeq] = append(touched[row.CommitSeq], row.CaseID)
		}
	}
	return commits, touched, nil
}

// ===== 提交事务原语（在 gorm Transaction 内由提交引擎调用） =====

// CaseTx 提交事务上下文：所有方法必须在同一事务中使用。
type CaseTx struct{ Tx *gorm.DB }

// LockSet 锁集合行（锁序第一步）；校验未被互斥操作占用。
func (t *CaseTx) LockSet(setID string) (*CaseSetRow, error) {
	var row CaseSetRow
	err := t.Tx.Raw(`select * from case_sets where id = ? and deleted_at is null for update`, setID).Scan(&row).Error
	if err != nil {
		return nil, err
	}
	if row.ID == "" {
		return nil, ErrCaseSetNotFound
	}
	return &row, nil
}

// LockCases 按 case_id 升序锁用例行（锁序第二步，防死锁）。
func (t *CaseTx) LockCases(setID string, ids []string) (map[string]*CaseRow, error) {
	out := make(map[string]*CaseRow, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	sorted := append([]string(nil), ids...)
	sortStrings(sorted)
	var rows []CaseRow
	if err := t.Tx.Raw(`select * from cases where set_id = ? and id in ? order by id for update`, setID, sorted).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		out[rows[i].ID] = &rows[i]
	}
	return out, nil
}

// AllocDisplayNos 原子分配 n 个展示编号，返回首号。
func (t *CaseTx) AllocDisplayNos(setID string, n int64) (int64, error) {
	var first int64
	err := t.Tx.Raw(`update case_sets set next_display_no = next_display_no + ?
		where id = ? returning next_display_no - ?`, n, setID, n).Scan(&first).Error
	return first, err
}

// BumpCommit 递增 commit_seq 并写入游标头与触及子表，返回新 commit_seq。
func (t *CaseTx) BumpCommit(setID, source string, actor *string, touched []string) (int64, error) {
	var seq int64
	if err := t.Tx.Raw(`update case_sets set commit_seq = commit_seq + 1, updated_at = now()
		where id = ? returning commit_seq`, setID).Scan(&seq).Error; err != nil {
		return 0, err
	}
	if err := t.Tx.Create(&CaseCommitRow{SetID: setID, CommitSeq: seq, Source: source,
		Actor: actor, TouchedCount: len(touched)}).Error; err != nil {
		return 0, err
	}
	if len(touched) > 0 {
		rows := make([]CaseCommitCaseRow, 0, len(touched))
		for _, caseID := range touched {
			rows = append(rows, CaseCommitCaseRow{SetID: setID, CommitSeq: seq, CaseID: caseID})
		}
		if err := t.Tx.CreateInBatches(rows, 500).Error; err != nil {
			return 0, err
		}
	}
	return seq, nil
}

// InsertCaseVersion 写入行级版本记录（1:1 不变式的另一半）。
func (t *CaseTx) InsertCaseVersion(row *CaseVersionRow) error {
	err := t.Tx.Create(row).Error
	if isUniqueViolation(err) {
		return ErrCaseVersionNotFound
	}
	return err
}

// InsertCaseVersions 批量写版本行（CREATE 集中落盘），唯一冲突口径同 InsertCaseVersion。
func (t *CaseTx) InsertCaseVersions(rows []*CaseVersionRow) error {
	if len(rows) == 0 {
		return nil
	}
	err := t.Tx.CreateInBatches(rows, 500).Error
	if isUniqueViolation(err) {
		return ErrCaseVersionNotFound
	}
	return err
}

// InsertStructureLog 写结构日志（STRUCTURE 子类型）。
func (t *CaseTx) InsertStructureLog(row *CaseStructureLogRow) error { return t.Tx.Create(row).Error }

// AdjustCounters 增量维护集合计数（§5.4 物化口径）。
func (t *CaseTx) AdjustCounters(setID string, activeDelta, approvedDelta int) error {
	if activeDelta == 0 && approvedDelta == 0 {
		return nil
	}
	return t.Tx.Exec(`update case_sets set
		active_case_count = greatest(active_case_count + ?, 0),
		approved_effective_count = greatest(approved_effective_count + ?, 0)
		where id = ?`, activeDelta, approvedDelta, setID).Error
}

// InsertSetVersion 写集合发布快照并前进 head_version / last_published_commit_seq。
func (t *CaseTx) InsertSetVersion(setID string, snapshot []byte, createdBy *string) (int64, error) {
	var head int64
	if err := t.Tx.Raw(`update case_sets set head_version = head_version + 1,
		last_published_commit_seq = commit_seq, status = case when status = 'DRAFT' then 'ACTIVE' else status end,
		updated_at = now()
		where id = ? returning head_version`, setID).Scan(&head).Error; err != nil {
		return 0, err
	}
	err := t.Tx.Create(&CaseSetVersionRow{SetID: setID, Version: head, Snapshot: snapshot, CreatedBy: createdBy}).Error
	return head, err
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
