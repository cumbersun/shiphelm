package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"gateai_aicp/apps/backend/internal/pkg/casefield"
	"gateai_aicp/apps/backend/internal/pkg/casehash"
	"gateai_aicp/apps/backend/internal/pkg/casemerge"
	"gateai_aicp/apps/backend/internal/repo"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 提交引擎（技术方案 §5.3）：五条写路径（人工草稿、MCP 直写、提案接受、导入、回滚/删除/恢复）
// 全部收敛到 Commit 单事务。不变式：
//   - 锁序：先 FOR UPDATE 锁 case_sets 行，再按 case_id 升序锁 cases 行；
//   - 行级基准落后时走 casemerge 元素级三方合并，存在未解决冲突整体不落库（FR09.6）；
//   - 每次内容写入 cases.version+1 且写入对应 case_versions（1:1，基准查找严格等值，#69）；
//   - 每次 Commit 递增 commit_seq 并写 case_commits 游标。

// 写操作类型。
const (
	CaseOpCreate = "CREATE"
	CaseOpUpdate = "UPDATE"
	CaseOpDelete = "DELETE"
)

var (
	ErrCaseSetSizeExceeded = errors.New("case set size exceeds limit")
	ErrCommitNothingToDo   = errors.New("commit contains no operations")
	ErrPublishNoChanges    = errors.New("no commits since last publish")
	ErrInvariantViolation  = errors.New("case version invariant violation")
)

// CaseSetMaxCases 集合规模上限（2026-10-21 决议：单集 ≤1000 条）。
const CaseSetMaxCases = 1000

// CaseWriteOp 一条用例写操作。
type CaseWriteOp struct {
	Op             string
	CaseID         string // UPDATE/DELETE 必填
	BaseVersion    int64  // UPDATE/DELETE 的行级基准
	GroupID        *string
	Data           casemerge.CaseData // CREATE/UPDATE 的目标内容（mine）
	ExternalSource string
	ExternalID     string
	DeleteReason   string
}

// CommitNewGroup 随提交创建的场景分组（草稿依赖闭包：新建用例挂在草稿新建分组下时一并提交）。
type CommitNewGroup struct {
	TempID   string // 草稿内临时 id，Ops 的 GroupID 可引用（"tmp:" 前缀约定由调用方保证唯一）
	Name     string
	ParentID *string // 已有分组 id 或另一个 TempID
}

// CommitInput 提交输入。
type CommitInput struct {
	SetID     string
	Source    string // case_versions.source 枚举
	Actor     *string
	Reason    string
	CommitRef string
	NewGroups []CommitNewGroup
	Ops       []CaseWriteOp
	FieldDefs []casefield.Def
	// BusinessID + UnknownTagPolicy 驱动标签解析（#99）：AUTO_CREATE / REJECT / PENDING_REVIEW（缺省）。
	BusinessID       string
	UnknownTagPolicy string
	// BlockingTaskID 互斥持有者放行：调用方自己持有 blocking（如导入 confirm 持 IMPORTING）时
	// 传其 task_id，引擎校验匹配后放行；其余写入照常被互斥拒绝。
	BlockingTaskID string
	// MergeDetails 由调用方（提案接受）预置时透传；草稿提交路径由引擎合并产生。
}

// CommitConflictKind 冲突类别。
const (
	ConflictMerge      = "MERGE"            // 元素级重叠
	ConflictValidation = "FIELD_VALIDATION" // 字段校验失败（含合并输出校验）
	ConflictNotFound   = "NOT_FOUND"
	ConflictExternalID = "EXTERNAL_ID"
	ConflictTagUnknown = "TAG_UNKNOWN" // 未知标签且业务线策略为 REJECT（§18 CASE_TAG_UNKNOWN）
)

// CommitConflict 单条冲突（三方详情供前端对比）。
type CommitConflict struct {
	Tags []string `json:"tags,omitempty"` // TAG_UNKNOWN 时的未知标签清单

	CaseID     string                `json:"case_id"`
	Kind       string                `json:"kind"`
	Merge      *casemerge.Result     `json:"merge,omitempty"`
	Violations []casefield.Violation `json:"violations,omitempty"`
}

// ErrCommitConflicts 带冲突明细的提交失败（事务已回滚，FR09.6 整体不落库）。
type ErrCommitConflicts struct{ Conflicts []CommitConflict }

func (e *ErrCommitConflicts) Error() string {
	return fmt.Sprintf("commit rejected with %d conflicts", len(e.Conflicts))
}

// CommitResult 提交结果。
type CommitResult struct {
	CommitSeq int64             `json:"commit_seq"`
	Created   []string          `json:"created"`
	Updated   []string          `json:"updated"`
	Deleted   []string          `json:"deleted"`
	Merged    map[string]any    `json:"merged,omitempty"` // case_id → merge_detail（自动合并明细）
	DisplayNo map[string]int64  `json:"display_no"`
	NewIDs    map[string]string `json:"new_ids"` // external_id → case_id（CREATE 回执）
	// PendingTags case_id → 以 PENDING 态新建并绑定的标签名（#99 结果标注）。
	PendingTags map[string][]string `json:"pending_tags,omitempty"`
	// NewGroupIDs 依赖闭包创建的分组：temp_id → 真实 group_id。
	NewGroupIDs map[string]string `json:"new_group_ids,omitempty"`
}

// InvalidationHook 失效复核钩子（批次二 A 评审状态机注入；nil 安全）。
type InvalidationHook func(tx *gorm.DB, setID string, touched []string) error

// CaseCommitEngine 提交引擎。
type CaseCommitEngine struct {
	DB           *gorm.DB
	Invalidation InvalidationHook
}

// Commit 执行一次提交（§5.3 锁序与原子性）。
func (e *CaseCommitEngine) Commit(ctx context.Context, in CommitInput) (*CommitResult, error) {
	// 允许「仅新建分组、无用例写」的结构提交（TC_M05_010：只加分组也能保存）。
	if len(in.Ops) == 0 && len(in.NewGroups) == 0 {
		return nil, ErrCommitNothingToDo
	}
	out := &CommitResult{Merged: map[string]any{}, DisplayNo: map[string]int64{}, NewIDs: map[string]string{}, PendingTags: map[string][]string{}, NewGroupIDs: map[string]string{}}
	err := e.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		t := &repo.CaseTx{Tx: tx}
		set, err := t.LockSet(in.SetID)
		if err != nil {
			return err
		}
		if set.BlockingOp != nil &&
			(in.BlockingTaskID == "" || set.BlockingTaskID == nil || *set.BlockingTaskID != in.BlockingTaskID) {
			return repo.ErrCaseSetBlocked
		}

		// 锁定 UPDATE/DELETE 触及的行（升序）。
		var lockIDs []string
		for _, op := range in.Ops {
			if op.Op != CaseOpCreate {
				lockIDs = append(lockIDs, op.CaseID)
			}
		}
		locked, err := t.LockCases(in.SetID, lockIDs)
		if err != nil {
			return err
		}
		existingTags, err := loadCaseTagNames(tx, lockIDs)
		if err != nil {
			return err
		}
		tagRes := &caseTagResolver{tx: tx, businessID: in.BusinessID, policy: in.UnknownTagPolicy}
		// 整批标签一次解析（固定三条语句），循环内 resolve 命中缓存。
		var tagNames []string
		for _, op := range in.Ops {
			if op.Op != CaseOpDelete {
				tagNames = append(tagNames, op.Data.Tags...)
			}
		}
		if err := tagRes.prefetch(tagNames); err != nil {
			return err
		}

		// 依赖闭包：先创建草稿新建的分组，并把 Ops 中的临时分组引用替换为真实 id。
		// 引用的既有分组可能已被删除（2026-11-25 起既有分组可删）：落到最近的存活祖先，没有就放根下（§5.3）。
		liveGroup, err := caseLiveGroupResolver(tx, in.SetID)
		if err != nil {
			return err
		}
		groupIDMap := map[string]string{}
		if len(in.NewGroups) > 0 {
			var structOps []map[string]any
			groupRows := make([]*repo.CaseGroupRow, 0, len(in.NewGroups))
			for _, g := range in.NewGroups {
				parent := g.ParentID
				if parent != nil {
					if real, ok := groupIDMap[*parent]; ok {
						parent = &real
					} else {
						parent = liveGroup(parent)
					}
				}
				row := &repo.CaseGroupRow{ID: uuid.NewString(), SetID: in.SetID, ParentID: parent,
					Name: g.Name, SortKey: "n", CreatedBy: in.Actor, UpdatedBy: in.Actor}
				groupRows = append(groupRows, row)
				groupIDMap[g.TempID] = row.ID
				out.NewGroupIDs[g.TempID] = row.ID
				structOps = append(structOps, map[string]any{"op": "GROUP_CREATE", "group_id": row.ID, "name": g.Name})
			}
			// 一条多行插入（id 预生成）；自引用外键在语句末尾校验，父子行序不影响。
			if err := tx.CreateInBatches(groupRows, caseCreateBatchSize).Error; err != nil {
				return err
			}
			opsJSON, _ := json.Marshal(structOps)
			if err := tx.Exec(`update case_sets set version = version + 1 where id = ?`, in.SetID).Error; err != nil {
				return err
			}
			if err := t.InsertStructureLog(&repo.CaseStructureLogRow{SetID: in.SetID,
				CommitSeq: set.CommitSeq + 1, Ops: opsJSON, Actor: in.Actor}); err != nil {
				return err
			}
		}
		for i := range in.Ops {
			if in.Ops[i].GroupID != nil {
				if real, ok := groupIDMap[*in.Ops[i].GroupID]; ok {
					in.Ops[i].GroupID = &real
				} else {
					// CREATE 得 nil 即放根下；UPDATE 得 nil 即保持当前分组（当前分组必然存活）。
					in.Ops[i].GroupID = liveGroup(in.Ops[i].GroupID)
				}
			}
		}

		// 规模上限（2026-10-21 决议）。
		creates := 0
		for _, op := range in.Ops {
			if op.Op == CaseOpCreate {
				creates++
			}
		}
		if creates > 0 && set.ActiveCaseCount+creates > CaseSetMaxCases {
			return ErrCaseSetSizeExceeded
		}

		var conflicts []CommitConflict
		var newCases []pendingCaseCreate
		var touched []string
		activeDelta := 0

		var firstNo int64
		if creates > 0 {
			if firstNo, err = t.AllocDisplayNos(in.SetID, int64(creates)); err != nil {
				return err
			}
		}
		createIdx := int64(0)

		for _, op := range in.Ops {
			switch op.Op {
			case CaseOpCreate:
				caseID := uuid.NewString()
				data := op.Data
				ensureStepSIDs(data.Steps)
				if v := titleRequiredViolation(data, in.FieldDefs); v != nil {
					conflicts = append(conflicts, CommitConflict{CaseID: caseID, Kind: ConflictValidation, Violations: []casefield.Violation{*v}})
					continue
				}
				lifecycle := lifecycleFor(data, in.FieldDefs)
				if vs := casefield.Validate(in.FieldDefs, data.CustomFields, nil, lifecycle); len(vs) > 0 {
					conflicts = append(conflicts, CommitConflict{CaseID: caseID, Kind: ConflictValidation, Violations: vs})
					continue
				}
				tagIDs, pendingTags, unknownTags, err := tagRes.resolve(data.Tags)
				if err != nil {
					return err
				}
				if len(unknownTags) > 0 {
					conflicts = append(conflicts, CommitConflict{CaseID: caseID, Kind: ConflictTagUnknown, Tags: unknownTags})
					continue
				}
				no := firstNo + createIdx
				createIdx++
				row, err := newCaseRow(caseID, in.SetID, op, data, lifecycle, no, in.Actor)
				if err != nil {
					return err
				}
				// 行、标签绑定、版本快照先收集，循环后集中落盘（flushCaseCreates / insertCaseCreateDetails）。
				newCases = append(newCases, pendingCaseCreate{row: row, tagIDs: tagIDs,
					version: buildVersionRowTags(row, 1, in, nil, data.Tags)})
				if len(pendingTags) > 0 {
					out.PendingTags[caseID] = pendingTags
				}
				touched = append(touched, caseID)
				out.Created = append(out.Created, caseID)
				out.DisplayNo[caseID] = no
				if op.ExternalID != "" {
					out.NewIDs[op.ExternalID] = caseID
				}
				if lifecycle == "ACTIVE" {
					activeDelta++
				}

			case CaseOpUpdate:
				row, ok := locked[op.CaseID]
				if !ok {
					conflicts = append(conflicts, CommitConflict{CaseID: op.CaseID, Kind: ConflictNotFound})
					continue
				}
				final := op.Data
				var mergeDetail any
				if op.BaseVersion != row.Version {
					// 基准落后：严格等值取基准记录（缺失 = 不变式破坏，#69）。
					baseRow, err := (&repo.CaseTx{Tx: tx}).Tx.Raw(
						`select * from case_versions where case_id = ? and version = ?`,
						op.CaseID, op.BaseVersion).Rows()
					if err != nil {
						return err
					}
					var baseVer repo.CaseVersionRow
					found := false
					for baseRow.Next() {
						if err := tx.ScanRows(baseRow, &baseVer); err != nil {
							baseRow.Close()
							return err
						}
						found = true
					}
					baseRow.Close()
					if !found {
						return fmt.Errorf("%w: case %s version %d", ErrInvariantViolation, op.CaseID, op.BaseVersion)
					}
					baseData, err := contentToCaseData(baseVer.Content)
					if err != nil {
						return err
					}
					theirs, err := rowToCaseData(row)
					if err != nil {
						return err
					}
					theirs.Tags = existingTags[op.CaseID]
					mr := casemerge.Merge(baseData, op.Data, theirs)
					if !mr.Clean {
						conflicts = append(conflicts, CommitConflict{CaseID: op.CaseID, Kind: ConflictMerge, Merge: &mr})
						continue
					}
					final = mr.Merged
					mergeDetail = mr.Detail
				}
				ensureStepSIDs(final.Steps)
				if v := titleRequiredViolation(final, in.FieldDefs); v != nil {
					conflicts = append(conflicts, CommitConflict{CaseID: op.CaseID, Kind: ConflictValidation, Violations: []casefield.Violation{*v}})
					continue
				}
				baseFields, err := rowCustomFields(row)
				if err != nil {
					return err
				}
				lifecycle := lifecycleFor(final, in.FieldDefs)
				if vs := casefield.Validate(in.FieldDefs, final.CustomFields, baseFields, lifecycle); len(vs) > 0 {
					conflicts = append(conflicts, CommitConflict{CaseID: op.CaseID, Kind: ConflictValidation, Violations: vs})
					continue
				}
				tagIDs, pendingTags, unknownTags, err := tagRes.resolve(final.Tags)
				if err != nil {
					return err
				}
				if len(unknownTags) > 0 {
					conflicts = append(conflicts, CommitConflict{CaseID: op.CaseID, Kind: ConflictTagUnknown, Tags: unknownTags})
					continue
				}
				if err := applyCaseUpdate(tx, row, final, lifecycle, op.GroupID, in.Actor); err != nil {
					return err
				}
				if err := syncCaseTagBindings(tx, op.CaseID, tagIDs); err != nil {
					return err
				}
				if len(pendingTags) > 0 {
					out.PendingTags[op.CaseID] = pendingTags
				}
				if row.Lifecycle == "ACTIVE" && lifecycle != "ACTIVE" {
					activeDelta--
				}
				if row.Lifecycle != "ACTIVE" && lifecycle == "ACTIVE" {
					activeDelta++
				}
				row.Version++ // applyCaseUpdate 已写库，这里同步内存值供版本行使用
				updatedRow := *row
				updatedRow.Lifecycle = lifecycle
				if err := syncRowData(&updatedRow, final); err != nil {
					return err
				}
				var detailJSON []byte
				if mergeDetail != nil {
					detailJSON, _ = json.Marshal(mergeDetail)
				}
				if err := t.InsertCaseVersion(buildVersionRowTags(&updatedRow, updatedRow.Version, in, detailJSON, final.Tags)); err != nil {
					return err
				}
				touched = append(touched, op.CaseID)
				out.Updated = append(out.Updated, op.CaseID)
				if mergeDetail != nil {
					out.Merged[op.CaseID] = mergeDetail
				}

			case CaseOpDelete:
				row, ok := locked[op.CaseID]
				if !ok {
					conflicts = append(conflicts, CommitConflict{CaseID: op.CaseID, Kind: ConflictNotFound})
					continue
				}
				if err := tx.Exec(`update cases set deleted_at = now(), delete_reason = ?,
					version = version + 1, updated_by = ?, updated_at = now()
					where id = ?`, op.DeleteReason, in.Actor, op.CaseID).Error; err != nil {
					return err
				}
				row.Version++
				if err := t.InsertCaseVersion(buildVersionRowTags(row, row.Version, in, nil, existingTags[op.CaseID])); err != nil {
					return err
				}
				touched = append(touched, op.CaseID)
				out.Deleted = append(out.Deleted, op.CaseID)
				if row.Lifecycle == "ACTIVE" {
					activeDelta--
				}

			default:
				return fmt.Errorf("unknown case op %q", op.Op)
			}
		}

		// CREATE 集中落盘：重复外部编号由数据库跳过并据此定位，与循环内收集的其他冲突一起返回。
		extConflicts, err := flushCaseCreates(tx, newCases)
		if err != nil {
			return err
		}
		conflicts = append(conflicts, extConflicts...)
		// 任一冲突整体不落库（FR09.6）。
		if len(conflicts) > 0 {
			return &ErrCommitConflicts{Conflicts: conflicts}
		}
		if err := insertCaseCreateDetails(t, newCases); err != nil {
			return err
		}

		seq, err := t.BumpCommit(in.SetID, in.Source, in.Actor, touched)
		if err != nil {
			return err
		}
		out.CommitSeq = seq
		if err := t.AdjustCounters(in.SetID, activeDelta, 0); err != nil {
			return err
		}
		if e.Invalidation != nil {
			if err := e.Invalidation(tx, in.SetID, touched); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// setSnapshot 发布快照结构（§5.3）。
type setSnapshot struct {
	Groups  []snapshotGroup         `json:"groups"`
	Cases   map[string]snapshotCase `json:"cases"`
	Removed []string                `json:"removed"` // 相对上一版的删除清单
}

type snapshotGroup struct {
	ID       string  `json:"id"`
	ParentID *string `json:"parent_id"`
	Name     string  `json:"name"`
	Desc     string  `json:"description,omitempty"`
	SortKey  string  `json:"sort_key"`
}

type snapshotCase struct {
	Version   int64   `json:"version"`
	GroupID   *string `json:"group_id"`
	Lifecycle string  `json:"lifecycle"`
	DisplayNo int64   `json:"display_no"`
	Hash      string  `json:"content_hash"`
	HashVer   int     `json:"hash_version"`
	GroupPath string  `json:"group_path"`
}

// Publish 把当前工作副本打成集合版本（默认排除 DRAFT，#97）。
func (e *CaseCommitEngine) Publish(ctx context.Context, setID string, actor *string, includeDraft bool) (int64, error) {
	var head int64
	err := e.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		t := &repo.CaseTx{Tx: tx}
		set, err := t.LockSet(setID)
		if err != nil {
			return err
		}
		if set.BlockingOp != nil {
			return repo.ErrCaseSetBlocked
		}
		if set.CommitSeq == set.LastPublishedCommitSeq && set.HeadVersion > 0 {
			return ErrPublishNoChanges
		}

		var groups []repo.CaseGroupRow
		if err := tx.Where("set_id = ? and deleted_at is null", setID).Order("sort_key").Find(&groups).Error; err != nil {
			return err
		}
		var cases []repo.CaseRow
		q := tx.Where("set_id = ? and deleted_at is null", setID)
		if !includeDraft {
			q = q.Where("lifecycle <> 'DRAFT'")
		}
		if err := q.Find(&cases).Error; err != nil {
			return err
		}

		snap := setSnapshot{Cases: map[string]snapshotCase{}, Removed: []string{}}
		paths := groupPaths(groups)
		for _, g := range groups {
			snap.Groups = append(snap.Groups, snapshotGroup{ID: g.ID, ParentID: g.ParentID, Name: g.Name, Desc: g.Description, SortKey: g.SortKey})
		}
		for _, c := range cases {
			gp := ""
			if c.GroupID != nil {
				gp = paths[*c.GroupID]
			}
			snap.Cases[c.ID] = snapshotCase{Version: c.Version, GroupID: c.GroupID, Lifecycle: c.Lifecycle,
				DisplayNo: c.DisplayNo, Hash: c.ContentHash, HashVer: c.HashVersion, GroupPath: gp}
		}
		// 相对上一版删除清单。
		if set.HeadVersion > 0 {
			var prev repo.CaseSetVersionRow
			if err := tx.Where("set_id = ? and version = ?", setID, set.HeadVersion).First(&prev).Error; err == nil {
				var prevSnap setSnapshot
				if json.Unmarshal(prev.Snapshot, &prevSnap) == nil {
					for id := range prevSnap.Cases {
						if _, ok := snap.Cases[id]; !ok {
							snap.Removed = append(snap.Removed, id)
						}
					}
				}
			}
		}
		raw, err := json.Marshal(snap)
		if err != nil {
			return err
		}
		head, err = t.InsertSetVersion(setID, raw, actor)
		return err
	})
	if err != nil {
		return 0, err
	}
	return head, nil
}

// ===== 行与内容的互转 =====

type caseContent struct {
	Title          string            `json:"title"`
	Precondition   string            `json:"precondition"`
	Steps          []casemerge.Step  `json:"steps"`
	Level          string            `json:"level"`
	TestObject     string            `json:"test_object"`
	TestType       string            `json:"test_type"`
	CustomFields   map[string]string `json:"custom_fields"`
	Tags           []string          `json:"tags"`
	ContentHash    string            `json:"content_hash"`
	HashVersion    int               `json:"hash_version"`
	ExternalSource string            `json:"external_source,omitempty"`
	ExternalID     string            `json:"external_id,omitempty"`
	DisplayNo      int64             `json:"display_no"`
}

func hashOf(d casemerge.CaseData) string {
	steps := make([]casehash.Step, 0, len(d.Steps))
	for _, s := range d.Steps {
		steps = append(steps, casehash.Step{Step: s.Step, Expected: s.Expected})
	}
	cf := make(map[string]any, len(d.CustomFields))
	for k, v := range d.CustomFields {
		cf[k] = v
	}
	return casehash.HashV1(casehash.Content{
		Title: d.Title, Precondition: d.Precondition, Steps: steps,
		TestObject: d.TestObject, TestType: d.TestType, CustomFields: cf,
	})
}

// casePlaceholderTitle DRAFT 用例可缺 title（§5.1），但 cases.title 有 length>0 硬约束；
// 空白 title 入库前兜底占位，避免 check 约束 500（TC 缺 title 提交）。
const casePlaceholderTitle = "(未命名用例)"

func caseTitleForStore(title string) string {
	if strings.TrimSpace(title) == "" {
		return casePlaceholderTitle
	}
	return title
}

// ensureStepSIDs 为缺 sid 的步骤补稳定 sid。回读/再编辑按 sid 做三方合并，
// sid 为空会使所有步骤键相同（collapse），导致同步骤双改被静默合并而非判冲突（v3）。
func ensureStepSIDs(steps []casemerge.Step) {
	for i := range steps {
		if strings.TrimSpace(steps[i].SID) == "" {
			steps[i].SID = uuid.NewString()
		}
	}
}

// titleRequiredViolation 标题为空、但除标题外已满足 ACTIVE 完整性时判缺必填（看似完整却漏标题）；
// 内容本就不完整的草稿放宽为允许（§5.1；DB ck_cases_title 兜底占位由 caseTitleForStore 承担）。
func titleRequiredViolation(d casemerge.CaseData, defs []casefield.Def) *casefield.Violation {
	if strings.TrimSpace(d.Title) != "" {
		return nil
	}
	probe := d
	probe.Title = "x"
	if lifecycleFor(probe, defs) != casefield.LifecycleActive {
		return nil
	}
	return &casefield.Violation{Key: "title", Code: casefield.CodeRequired, Message: "标题必填"}
}

func lifecycleFor(d casemerge.CaseData, defs []casefield.Def) string {
	// 核心完整性：标题 + 至少一步含预期 → ACTIVE；必填字段缺失也降为 DRAFT（§5.1）。
	if d.Title == "" || len(d.Steps) == 0 {
		return "DRAFT"
	}
	hasExpected := false
	for _, s := range d.Steps {
		if s.Expected != "" {
			hasExpected = true
			break
		}
	}
	if !hasExpected {
		return "DRAFT"
	}
	if len(casefield.Validate(defs, d.CustomFields, nil, casefield.LifecycleActive)) > 0 {
		return "DRAFT"
	}
	return "ACTIVE"
}

func newCaseRow(id, setID string, op CaseWriteOp, d casemerge.CaseData, lifecycle string, displayNo int64, actor *string) (*repo.CaseRow, error) {
	stepsJSON, err := json.Marshal(d.Steps)
	if err != nil {
		return nil, err
	}
	cfJSON, err := json.Marshal(d.CustomFields)
	if err != nil {
		return nil, err
	}
	return &repo.CaseRow{
		ID: id, SetID: setID, GroupID: op.GroupID, DisplayNo: displayNo,
		Title: caseTitleForStore(d.Title), Precondition: d.Precondition, Steps: stepsJSON,
		Level: d.Level, TestObject: d.TestObject, TestType: d.TestType,
		Lifecycle: lifecycle, ReviewState: "UNSUBMITTED", EffectiveReviewState: "UNSUBMITTED",
		ContentHash: hashOf(d), HashVersion: casehash.Version,
		CustomFields: cfJSON, ExternalSource: op.ExternalSource, ExternalID: op.ExternalID,
		SortKey: "n", Version: 1, CreatedBy: actor, UpdatedBy: actor,
	}, nil
}

func applyCaseUpdate(tx *gorm.DB, row *repo.CaseRow, d casemerge.CaseData, lifecycle string, groupID *string, actor *string) error {
	stepsJSON, err := json.Marshal(d.Steps)
	if err != nil {
		return err
	}
	cfJSON, err := json.Marshal(d.CustomFields)
	if err != nil {
		return err
	}
	fields := map[string]any{
		"title": caseTitleForStore(d.Title), "precondition": d.Precondition, "steps": string(stepsJSON),
		"level": d.Level, "test_object": d.TestObject, "test_type": d.TestType,
		"lifecycle": lifecycle, "custom_fields": string(cfJSON),
		"content_hash": hashOf(d), "hash_version": casehash.Version,
		"updated_by": actor, "updated_at": gorm.Expr("now()"),
		"version": gorm.Expr("version + 1"),
	}
	if groupID != nil {
		fields["group_id"] = *groupID
	}
	return tx.Model(&repo.CaseRow{}).Where("id = ?", row.ID).Updates(fields).Error
}

func syncRowData(row *repo.CaseRow, d casemerge.CaseData) error {
	stepsJSON, err := json.Marshal(d.Steps)
	if err != nil {
		return err
	}
	cfJSON, err := json.Marshal(d.CustomFields)
	if err != nil {
		return err
	}
	row.Title, row.Precondition = d.Title, d.Precondition
	row.Steps, row.CustomFields = stepsJSON, cfJSON
	row.Level, row.TestObject, row.TestType = d.Level, d.TestObject, d.TestType
	row.ContentHash, row.HashVersion = hashOf(d), casehash.Version
	return nil
}

func buildVersionRow(row *repo.CaseRow, version int64, in CommitInput, mergeDetail []byte) *repo.CaseVersionRow {
	content := caseContent{
		Title: row.Title, Precondition: row.Precondition,
		Level: row.Level, TestObject: row.TestObject, TestType: row.TestType,
		ContentHash: row.ContentHash, HashVersion: row.HashVersion,
		ExternalSource: row.ExternalSource, ExternalID: row.ExternalID, DisplayNo: row.DisplayNo,
	}
	_ = json.Unmarshal(row.Steps, &content.Steps)
	_ = json.Unmarshal(row.CustomFields, &content.CustomFields)
	raw, _ := json.Marshal(content)
	return &repo.CaseVersionRow{
		CaseID: row.ID, Version: version, Content: raw,
		Source: in.Source, ChangeReason: in.Reason, CommitRef: in.CommitRef,
		MergeDetail: mergeDetail, CreatedBy: in.Actor,
	}
}

func contentToCaseData(raw json.RawMessage) (casemerge.CaseData, error) {
	var c caseContent
	if err := json.Unmarshal(raw, &c); err != nil {
		return casemerge.CaseData{}, err
	}
	if c.CustomFields == nil {
		c.CustomFields = map[string]string{}
	}
	steps := c.Steps
	if steps == nil {
		steps = []casemerge.Step{}
	}
	tags := c.Tags
	if tags == nil {
		tags = []string{}
	}
	return casemerge.CaseData{
		Title: c.Title, Precondition: c.Precondition, Steps: steps,
		Level: c.Level, TestObject: c.TestObject, TestType: c.TestType,
		CustomFields: c.CustomFields, Tags: tags,
	}, nil
}

func rowToCaseData(row *repo.CaseRow) (casemerge.CaseData, error) {
	var steps []casemerge.Step
	if len(row.Steps) > 0 {
		if err := json.Unmarshal(row.Steps, &steps); err != nil {
			return casemerge.CaseData{}, err
		}
	}
	cf := map[string]string{}
	if len(row.CustomFields) > 0 {
		if err := json.Unmarshal(row.CustomFields, &cf); err != nil {
			return casemerge.CaseData{}, err
		}
	}
	return casemerge.CaseData{
		Title: row.Title, Precondition: row.Precondition, Steps: steps,
		Level: row.Level, TestObject: row.TestObject, TestType: row.TestType,
		CustomFields: cf,
	}, nil
}

func rowCustomFields(row *repo.CaseRow) (map[string]string, error) {
	cf := map[string]string{}
	if len(row.CustomFields) > 0 {
		if err := json.Unmarshal(row.CustomFields, &cf); err != nil {
			return nil, err
		}
	}
	return cf, nil
}

// groupPaths 构造 group_id → 全路径（/ 分隔）。
func groupPaths(groups []repo.CaseGroupRow) map[string]string {
	byID := map[string]repo.CaseGroupRow{}
	for _, g := range groups {
		byID[g.ID] = g
	}
	out := map[string]string{}
	var walk func(id string) string
	walk = func(id string) string {
		if p, ok := out[id]; ok {
			return p
		}
		g, ok := byID[id]
		if !ok {
			return ""
		}
		if g.ParentID == nil {
			out[id] = g.Name
			return g.Name
		}
		p := walk(*g.ParentID)
		if p == "" {
			out[id] = g.Name
		} else {
			out[id] = p + "/" + g.Name
		}
		return out[id]
	}
	for _, g := range groups {
		walk(g.ID)
	}
	return out
}

func isUnique(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return containsAny(msg, "duplicate key", "unique constraint", "23505")
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if len(sub) > 0 && len(s) >= len(sub) && indexOf(s, sub) >= 0 {
			return true
		}
	}
	return false
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// ===== 标签解析与绑定（#99） =====

// caseTagResolver 事务内按名解析标签：已有（含 PENDING）直接复用；缺失按业务线策略处理。
type caseTagResolver struct {
	tx         *gorm.DB
	businessID string
	policy     string // AUTO_CREATE | REJECT | PENDING_REVIEW（缺省）
	cache      map[string]string
	// prefetched 置位后，缓存缺失即 REJECT 策略下的未知标签（其余策略已在 prefetch 批量新建）；
	// pendingNew 记录本次以 PENDING 新建的标签，首个引用它的用例计入 PendingTags。
	prefetched bool
	pendingNew map[string]bool
}

// resolve 返回绑定用 tag id 列表、以 PENDING 新建的标签名、REJECT 策略下的未知标签名。
func (r *caseTagResolver) resolve(names []string) (ids []string, pending []string, unknown []string, err error) {
	if len(names) == 0 {
		return nil, nil, nil, nil
	}
	if r.cache == nil {
		r.cache = map[string]string{}
	}
	policy := r.policy
	if policy == "" {
		policy = "PENDING_REVIEW"
	}
	seen := map[string]struct{}{}
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		if id, ok := r.cache[key]; ok {
			ids = append(ids, id)
			if r.pendingNew[key] {
				pending = append(pending, name)
				delete(r.pendingNew, key)
			}
			continue
		}
		if r.prefetched && policy == "REJECT" {
			// 预取后仍缺失：REJECT 策略下即未知标签，不再逐名查询。
			unknown = append(unknown, name)
			continue
		}
		var row repo.CaseTagRow
		findErr := r.tx.Where("business_id = ? and lower(name) = ? and deleted_at is null", r.businessID, key).
			First(&row).Error
		switch {
		case findErr == nil:
			// 已合并标签指向目标标签（归一比较）。
			if row.MergedInto != nil && *row.MergedInto != "" {
				r.cache[key] = *row.MergedInto
				ids = append(ids, *row.MergedInto)
				continue
			}
			r.cache[key] = row.ID
			ids = append(ids, row.ID)
		case errors.Is(findErr, gorm.ErrRecordNotFound):
			if policy == "REJECT" {
				unknown = append(unknown, name)
				continue
			}
			status := "ACTIVE"
			if policy == "PENDING_REVIEW" {
				status = "PENDING"
			}
			newRow := repo.CaseTagRow{BusinessID: r.businessID, Name: name, Status: status, Version: 1}
			if createErr := r.tx.Create(&newRow).Error; createErr != nil {
				if isUnique(createErr) { // 并发创建：回读
					if err2 := r.tx.Where("business_id = ? and lower(name) = ? and deleted_at is null",
						r.businessID, key).First(&newRow).Error; err2 != nil {
						return nil, nil, nil, err2
					}
				} else {
					return nil, nil, nil, createErr
				}
			} else if status == "PENDING" {
				pending = append(pending, name)
			}
			r.cache[key] = newRow.ID
			ids = append(ids, newRow.ID)
		default:
			return nil, nil, nil, findErr
		}
	}
	return ids, pending, unknown, nil
}

// prefetch 一次性解析整批标签名（固定三条语句）：已有的进缓存（已合并标签归一到目标），
// 缺失的按策略批量新建（AUTO_CREATE→ACTIVE，PENDING_REVIEW→PENDING）或留给 resolve 报未知（REJECT）。
func (r *caseTagResolver) prefetch(names []string) error {
	if r.cache == nil {
		r.cache = map[string]string{}
	}
	if r.pendingNew == nil {
		r.pendingNew = map[string]bool{}
	}
	r.prefetched = true
	var keys []string
	display := map[string]string{}
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if _, seen := display[key]; seen {
			continue
		}
		if _, cached := r.cache[key]; cached {
			continue
		}
		display[key] = name
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return nil
	}
	load := func(keys []string) ([]repo.CaseTagRow, error) {
		var rows []repo.CaseTagRow
		err := r.tx.Where("business_id = ? and lower(name) in ? and deleted_at is null", r.businessID, keys).
			Find(&rows).Error
		for _, row := range rows {
			key := strings.ToLower(row.Name)
			if row.MergedInto != nil && *row.MergedInto != "" {
				r.cache[key] = *row.MergedInto
			} else {
				r.cache[key] = row.ID
			}
		}
		return rows, err
	}
	if _, err := load(keys); err != nil {
		return err
	}
	policy := r.policy
	if policy == "" {
		policy = "PENDING_REVIEW"
	}
	if policy == "REJECT" {
		return nil
	}
	status := "ACTIVE"
	if policy == "PENDING_REVIEW" {
		status = "PENDING"
	}
	var missing []string
	var rows []repo.CaseTagRow
	for _, key := range keys {
		if _, ok := r.cache[key]; !ok {
			missing = append(missing, key)
			rows = append(rows, repo.CaseTagRow{BusinessID: r.businessID, Name: display[key], Status: status, Version: 1})
		}
	}
	if len(rows) == 0 {
		return nil
	}
	// 并发同名创建交给唯一索引跳过，随后回读拿 id；回读为 PENDING 的即本次待审新建。
	if err := r.tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error; err != nil {
		return err
	}
	created, err := load(missing)
	if err != nil {
		return err
	}
	for _, row := range created {
		if row.Status == "PENDING" {
			r.pendingNew[strings.ToLower(row.Name)] = true
		}
	}
	return nil
}

// syncCaseTagBindings 以当前标签集全量替换绑定。
func syncCaseTagBindings(tx *gorm.DB, caseID string, tagIDs []string) error {
	if err := tx.Exec(`delete from case_tag_bindings where case_id = ?`, caseID).Error; err != nil {
		return err
	}
	for _, tagID := range tagIDs {
		if err := tx.Exec(`insert into case_tag_bindings (case_id, tag_id) values (?, ?)
			on conflict do nothing`, caseID, tagID).Error; err != nil {
			return err
		}
	}
	return nil
}

// loadCaseTagNames 批量读取用例当前标签名（merge 的 theirs 输入与删除版本记录）。
func loadCaseTagNames(tx *gorm.DB, caseIDs []string) (map[string][]string, error) {
	out := map[string][]string{}
	if len(caseIDs) == 0 {
		return out, nil
	}
	var rows []struct {
		CaseID string `gorm:"column:case_id"`
		Name   string `gorm:"column:name"`
	}
	if err := tx.Raw(`select b.case_id, t.name from case_tag_bindings b
		join case_tags t on t.id = b.tag_id
		where b.case_id in ? order by t.name`, caseIDs).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.CaseID] = append(out[row.CaseID], row.Name)
	}
	return out, nil
}

// buildVersionRowTags 在版本快照 content 内带上标签清单（排序去空）。
func buildVersionRowTags(row *repo.CaseRow, version int64, in CommitInput, mergeDetail []byte, tags []string) *repo.CaseVersionRow {
	vr := buildVersionRow(row, version, in, mergeDetail)
	cleaned := make([]string, 0, len(tags))
	for _, t := range tags {
		if s := strings.TrimSpace(t); s != "" {
			cleaned = append(cleaned, s)
		}
	}
	sort.Strings(cleaned)
	if len(cleaned) > 0 {
		var content caseContent
		if err := json.Unmarshal(vr.Content, &content); err == nil {
			content.Tags = cleaned
			if raw, err := json.Marshal(content); err == nil {
				vr.Content = raw
			}
		}
	}
	return vr
}

// ===== CREATE 集中落盘 =====

// caseCreateBatchSize 多行插入每批行数：500 行 × 约 30 列远低于 PG 单语句 65535 个参数的上限。
const caseCreateBatchSize = 500

// pendingCaseCreate 循环内收集的新建用例：行、解析后的标签 id、版本快照。
type pendingCaseCreate struct {
	row     *repo.CaseRow
	tagIDs  []string
	version *repo.CaseVersionRow
}

// flushCaseCreates 一条多行插入写入 cases；重复外部编号（uq_cases_external）由 on conflict do nothing
// 跳过，再回查落库 id，差集即 EXTERNAL_ID 冲突：逐条定位、整体回滚，且事务不会进入中止态
// （逐条 insert 时重复编号之后的用例会撞 "current transaction is aborted"）。
// 不用 RowsAffected：GORM 对预置主键 + do nothing 的 RETURNING 回填计数不可靠。
func flushCaseCreates(tx *gorm.DB, creates []pendingCaseCreate) ([]CommitConflict, error) {
	if len(creates) == 0 {
		return nil, nil
	}
	// 传副本：GORM 会按位置把 RETURNING id 回填进切片，被跳过的行会让回填错位，原行不参与回读。
	rows := make([]repo.CaseRow, 0, len(creates))
	ids := make([]string, 0, len(creates))
	for _, c := range creates {
		rows = append(rows, *c.row)
		ids = append(ids, c.row.ID)
	}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows, caseCreateBatchSize).Error; err != nil {
		return nil, err
	}
	var landed []string
	if err := tx.Raw(`select id from cases where id in ?`, ids).Scan(&landed).Error; err != nil {
		return nil, err
	}
	if len(landed) == len(creates) {
		return nil, nil
	}
	ok := make(map[string]struct{}, len(landed))
	for _, id := range landed {
		ok[id] = struct{}{}
	}
	var conflicts []CommitConflict
	for _, c := range creates {
		if _, found := ok[c.row.ID]; !found {
			conflicts = append(conflicts, CommitConflict{CaseID: c.row.ID, Kind: ConflictExternalID})
		}
	}
	return conflicts, nil
}

// insertCaseCreateDetails 新建用例的标签绑定（一条 unnest 插入，新行无旧绑定不需先删）与版本快照（多行插入）。
func insertCaseCreateDetails(t *repo.CaseTx, creates []pendingCaseCreate) error {
	if len(creates) == 0 {
		return nil
	}
	var caseIDs, tagIDs []string
	versions := make([]*repo.CaseVersionRow, 0, len(creates))
	for _, c := range creates {
		for _, tagID := range c.tagIDs {
			caseIDs = append(caseIDs, c.row.ID)
			tagIDs = append(tagIDs, tagID)
		}
		versions = append(versions, c.version)
	}
	if len(caseIDs) > 0 {
		if err := t.Tx.Exec(`insert into case_tag_bindings (case_id, tag_id)
			select b.case_id, b.tag_id from unnest(?::uuid[], ?::uuid[]) as b(case_id, tag_id)
			on conflict do nothing`, pq.Array(caseIDs), pq.Array(tagIDs)).Error; err != nil {
			return err
		}
	}
	return t.InsertCaseVersions(versions)
}
