package logic

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/casefield"
	"gateai_aicp/apps/backend/internal/pkg/casemerge"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
)

// 个人草稿与三级保存（§5.3）：autosave 落 case_drafts（私有）→ 提交进入工作副本 → 发布打快照。

// loadCaseFieldDefs 业务线字段定义 → casefield.Def（四路径共用）。
func loadCaseFieldDefs(ctx context.Context, db *gorm.DB, businessID string) ([]casefield.Def, error) {
	var rows []repo.CaseFieldDefRow
	if err := db.WithContext(ctx).
		Where("business_id = ? and deleted_at is null", businessID).Find(&rows).Error; err != nil {
		return nil, err
	}
	defs := make([]casefield.Def, 0, len(rows))
	for _, row := range rows {
		var options []string
		_ = json.Unmarshal(row.Options, &options)
		defs = append(defs, casefield.Def{
			Key: row.FieldKey, Type: casefield.Type(row.FieldType), Required: row.Required,
			Options: options, Disabled: row.Disabled,
		})
	}
	return defs, nil
}

// loadCaseTagPolicy 业务线未知标签策略（缺省 PENDING_REVIEW）。
func loadCaseTagPolicy(ctx context.Context, db *gorm.DB, businessID string) string {
	var row repo.CaseBusinessSettingRow
	err := db.WithContext(ctx).Where("business_id = ?", businessID).First(&row).Error
	if err != nil || strings.TrimSpace(row.UnknownTagPolicy) == "" {
		return "PENDING_REVIEW"
	}
	return row.UnknownTagPolicy
}

func caseDraftGetRow(ctx context.Context, db *gorm.DB, setID, userID string) (*repo.CaseDraftRow, error) {
	var row repo.CaseDraftRow
	err := db.WithContext(ctx).Where("set_id = ? and user_id = ?", setID, userID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func caseDraftConflictRev(currentRev int64) *CaseError {
	return &CaseError{Status: http.StatusConflict, Code: "CASE_CONFLICT_DRAFT_REV",
		Message: "草稿已被本人其他会话更新", Hint: "调用 draft/merge 合并后重试",
		Extra: map[string]any{"draft_rev": currentRev}}
}

// CaseDraftGet 读取本人草稿（无草稿返回空 patch + rev=0）。
func CaseDraftGet(ctx context.Context, svcCtx *svc.ServiceContext, setID string) (*types.CaseDraftGetResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	if _, cerr := CaseSetGet(ctx, svcCtx, setID); cerr != nil {
		return nil, cerr
	}
	row, err := caseDraftGetRow(ctx, svcCtx.DefaultDB, setID, uid)
	if err != nil {
		return nil, caseSetErr(err)
	}
	resp := &types.CaseDraftGetResp{Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{}}}
	if row == nil {
		return resp, nil
	}
	if err := json.Unmarshal(row.Patch, &resp.Patch); err != nil {
		return nil, caseSetErr(err)
	}
	if resp.Patch.Ops == nil {
		resp.Patch.Ops = map[string]types.CaseDraftOp{}
	}
	resp.DraftRev = row.DraftRev
	resp.StructureBaseVersion = row.StructureBaseVersion
	resp.UpdatedAt = row.UpdatedAt.Format(time.RFC3339)
	return resp, nil
}

// CaseDraftPut 覆盖保存本人草稿（If-Match=当前 draft_rev；0/缺省 仅允许首次创建）。
func CaseDraftPut(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseDraftPutReq, ifMatchRev int64) (*types.CaseDraftGetResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	set, cerr := CaseSetGet(ctx, svcCtx, req.ID)
	if cerr != nil {
		return nil, cerr
	}
	raw, err := json.Marshal(req.Patch)
	if err != nil {
		return nil, caseInvalidParam("patch 序列化失败", err.Error())
	}
	structureBase := req.StructureBaseVersion
	if structureBase == 0 {
		structureBase = set.Version
	}
	row, err := caseDraftGetRow(ctx, svcCtx.DefaultDB, req.ID, uid)
	if err != nil {
		return nil, caseSetErr(err)
	}
	if row == nil {
		if ifMatchRev != 0 {
			return nil, caseDraftConflictRev(0)
		}
		row = &repo.CaseDraftRow{SetID: req.ID, UserID: uid, Patch: raw,
			DraftBase: []byte(`{}`), DraftRev: 1, StructureBaseVersion: structureBase}
		if err := svcCtx.DefaultDB.WithContext(ctx).Create(row).Error; err != nil {
			return nil, caseSetErr(err)
		}
	} else {
		if ifMatchRev != row.DraftRev {
			return nil, caseDraftConflictRev(row.DraftRev)
		}
		res := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseDraftRow{}).
			Where("set_id = ? and user_id = ? and draft_rev = ?", req.ID, uid, ifMatchRev).
			Updates(map[string]any{"patch": string(raw), "structure_base_version": structureBase,
				"draft_rev": gorm.Expr("draft_rev + 1"), "updated_at": time.Now()})
		if res.Error != nil {
			return nil, caseSetErr(res.Error)
		}
		if res.RowsAffected == 0 {
			fresh, _ := caseDraftGetRow(ctx, svcCtx.DefaultDB, req.ID, uid)
			rev := int64(0)
			if fresh != nil {
				rev = fresh.DraftRev
			}
			return nil, caseDraftConflictRev(rev)
		}
		row.DraftRev = ifMatchRev + 1
	}
	return &types.CaseDraftGetResp{Patch: req.Patch, DraftRev: row.DraftRev, StructureBaseVersion: structureBase}, nil
}

// CaseDraftDelete 丢弃本人草稿。
func CaseDraftDelete(ctx context.Context, svcCtx *svc.ServiceContext, setID string) *CaseError {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	if _, cerr := CaseSetGet(ctx, svcCtx, setID); cerr != nil {
		return cerr
	}
	return caseSetErr(svcCtx.DefaultDB.WithContext(ctx).
		Where("set_id = ? and user_id = ?", setID, uid).Delete(&repo.CaseDraftRow{}).Error)
}

// CaseDraftMerge 本人多会话合并（#100）：incoming 并入存量草稿，元素级合并，返回结果与冲突项。
func CaseDraftMerge(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseDraftMergeReq) (*types.CaseDraftMergeResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	if _, cerr := CaseSetGet(ctx, svcCtx, req.ID); cerr != nil {
		return nil, cerr
	}
	row, err := caseDraftGetRow(ctx, svcCtx.DefaultDB, req.ID, uid)
	if err != nil {
		return nil, caseSetErr(err)
	}
	stored := types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{}}
	currentRev := int64(0)
	if row != nil {
		_ = json.Unmarshal(row.Patch, &stored)
		if stored.Ops == nil {
			stored.Ops = map[string]types.CaseDraftOp{}
		}
		currentRev = row.DraftRev
	}
	incoming := req.Patch
	merged := types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{}, NewGroups: stored.NewGroups}
	for k, v := range stored.Ops {
		merged.Ops[k] = v
	}
	var conflicts []types.CaseDraftMergeConflict
	for key, inOp := range incoming.Ops {
		cur, exists := merged.Ops[key]
		if !exists {
			merged.Ops[key] = inOp
			continue
		}
		if cur.Op != inOp.Op {
			// DELETE vs UPDATE 等操作类型分歧：保留存量，报冲突。
			raw, _ := json.Marshal(map[string]string{"stored_op": cur.Op, "incoming_op": inOp.Op})
			conflicts = append(conflicts, types.CaseDraftMergeConflict{Key: key, Conflicts: raw})
			continue
		}
		switch cur.Op {
		case CaseOpUpdate:
			base := casemerge.CaseData{}
			if cur.BaseVersion > 0 {
				if ver, err := svcCtx.CaseRepo.GetVersion(ctx, key, cur.BaseVersion); err == nil {
					if b, err := contentToCaseData(ver.Content); err == nil {
						base = b
					}
				}
			}
			mr := casemerge.Merge(base, cur.Data, inOp.Data)
			if !mr.Clean {
				raw, _ := json.Marshal(mr.Conflicts)
				conflicts = append(conflicts, types.CaseDraftMergeConflict{Key: key, Conflicts: raw})
				continue
			}
			cur.Data = mr.Merged
			merged.Ops[key] = cur
		default: // CREATE/DELETE 同键同操作：取 incoming（同一用户的后写）。
			merged.Ops[key] = inOp
		}
	}
	seenGroups := map[string]bool{}
	for _, g := range merged.NewGroups {
		seenGroups[g.TempID] = true
	}
	for _, g := range incoming.NewGroups {
		if !seenGroups[g.TempID] {
			merged.NewGroups = append(merged.NewGroups, g)
		}
	}
	// merge 只做预览：返回合并后的 patch、当前 draft_rev 与冲突项，不落库（§5.5 / TC 草稿合并）。
	// 调用方确认后用返回的 patch + draft_rev 作 If-Match 覆盖 PUT 才生效——否则两个会话的
	// 合并结果会绕过乐观锁直接互相覆盖。无草稿行时 draft_rev=0（PUT 首存口径）。
	return &types.CaseDraftMergeResp{Patch: merged, DraftRev: currentRev, Conflicts: conflicts}, nil
}

// CaseDraftCommit 草稿提交（case_ids 子集 + 依赖闭包；整体成败，FR09.6）。
func CaseDraftCommit(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseDraftCommitReq) (*types.CaseDraftCommitResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	set, cerr := CaseSetGet(ctx, svcCtx, req.ID)
	if cerr != nil {
		return nil, cerr
	}
	row, err := caseDraftGetRow(ctx, svcCtx.DefaultDB, req.ID, uid)
	if err != nil {
		return nil, caseSetErr(err)
	}
	if row == nil {
		return nil, caseStateInvalid("没有待提交的草稿", "EMPTY")
	}
	var patch types.CaseDraftPatch
	if err := json.Unmarshal(row.Patch, &patch); err != nil {
		return nil, caseSetErr(err)
	}
	if len(patch.Ops) == 0 && len(patch.NewGroups) == 0 {
		return nil, caseStateInvalid("草稿为空", "EMPTY")
	}

	selected := map[string]bool{}
	for _, id := range req.CaseIDs {
		selected[id] = true
	}
	pickAll := len(selected) == 0

	// 依赖闭包：选中 CREATE 引用的临时分组 + 分组父链上的其它临时分组。
	keys := make([]string, 0, len(patch.Ops))
	for key := range patch.Ops {
		if pickAll || selected[key] {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys) // 提交顺序确定性
	// 仅新分组、无用例操作也可提交（TC_M05_010）；只有既选不中用例又无新分组才算空。
	if len(keys) == 0 && len(patch.NewGroups) == 0 {
		return nil, caseStateInvalid("case_ids 未命中草稿内容", "EMPTY")
	}
	groupByTemp := map[string]types.CaseDraftNewGroup{}
	for _, g := range patch.NewGroups {
		groupByTemp[g.TempID] = g
	}
	neededGroups := map[string]bool{}
	var collectGroup func(tempID string)
	collectGroup = func(tempID string) {
		g, ok := groupByTemp[tempID]
		if !ok || neededGroups[tempID] {
			return
		}
		neededGroups[tempID] = true
		if g.ParentID != nil {
			collectGroup(*g.ParentID)
		}
	}
	// 纯结构提交、或提交整份草稿（未指定 case_ids）时，全部新分组纳入本次提交；
	// 否则空分组/空子分组不被任何用例引用而漏提交，残留在草稿里导致提交后草稿不清空、下次保存 409（v3）。
	if len(keys) == 0 || pickAll {
		for _, g := range patch.NewGroups {
			collectGroup(g.TempID)
		}
	}
	var ops []CaseWriteOp
	tempCreateKeys := []string{}
	for _, key := range keys {
		op := patch.Ops[key]
		// 等级非法在提交前拒绝（400），不进引擎（TC level 非法）。
		if op.Op != CaseOpDelete && !caseLevelValid(op.Data.Level) {
			return nil, caseInvalidParam("等级非法", "等级仅支持 P0/P1/P2/P3 或留空", "P0", "P1", "P2", "P3")
		}
		w := CaseWriteOp{Op: op.Op, GroupID: op.GroupID, Data: op.Data,
			ExternalSource: op.ExternalSource, ExternalID: op.ExternalID, DeleteReason: op.DeleteReason}
		switch op.Op {
		case CaseOpCreate:
			tempCreateKeys = append(tempCreateKeys, key)
		case CaseOpUpdate, CaseOpDelete:
			w.CaseID = key
			w.BaseVersion = op.BaseVersion
		default:
			return nil, caseInvalidParam("未知草稿操作 "+op.Op, "", CaseOpCreate, CaseOpUpdate, CaseOpDelete)
		}
		if op.GroupID != nil {
			collectGroup(*op.GroupID)
		}
		ops = append(ops, w)
	}
	var newGroups []CommitNewGroup
	for _, g := range patch.NewGroups { // 保持声明顺序（父先于子由调用方顺序保证）
		if neededGroups[g.TempID] {
			newGroups = append(newGroups, CommitNewGroup{TempID: g.TempID, Name: g.Name, ParentID: g.ParentID})
		}
	}

	defs, err := loadCaseFieldDefs(ctx, svcCtx.DefaultDB, set.BusinessID)
	if err != nil {
		return nil, caseSetErr(err)
	}
	eng := newCaseEngine(svcCtx)
	result, err := eng.Commit(ctx, CommitInput{
		SetID: req.ID, Source: "MANUAL", Actor: &uid, Reason: req.Reason,
		NewGroups: newGroups, Ops: ops, FieldDefs: defs,
		BusinessID: set.BusinessID, UnknownTagPolicy: loadCaseTagPolicy(ctx, svcCtx.DefaultDB, set.BusinessID),
	})
	if err != nil {
		var conflictErr *ErrCommitConflicts
		if errors.As(err, &conflictErr) {
			// 冲突须以业务错误信封返回且整体不落库；纯字段校验失败用 422 CASE_FIELD_VALIDATION，
			// 合并/标签等重叠冲突用 409 CASE_DRAFT_CONFLICT（前端 getCommitConflictsFromError 读 data.conflicts）。
			items := make([]types.CaseCommitConflictItem, 0, len(conflictErr.Conflicts))
			onlyValidation := true
			for _, c := range conflictErr.Conflicts {
				item := types.CaseCommitConflictItem{CaseID: c.CaseID, Kind: c.Kind, Tags: c.Tags}
				if c.Merge != nil {
					item.Merge, _ = json.Marshal(c.Merge)
				}
				if len(c.Violations) > 0 {
					item.Violations, _ = json.Marshal(c.Violations)
				}
				items = append(items, item)
				if c.Kind != ConflictValidation {
					onlyValidation = false
				}
			}
			ce := &CaseError{
				Status:  http.StatusConflict,
				Code:    "CASE_DRAFT_CONFLICT",
				Message: "草稿提交存在冲突，整体未落库",
				Hint:    "解决冲突后重试，或调用 draft/merge 选边",
				Extra:   map[string]any{"conflicts": items, "draft_rev": row.DraftRev},
			}
			if onlyValidation {
				ce.Status = http.StatusUnprocessableEntity
				ce.Code = "CASE_FIELD_VALIDATION"
				ce.Message = "用例字段校验未通过，整体未落库"
				ce.Hint = "补全必填字段后重试"
			}
			return nil, ce
		}
		return nil, caseCommitErr(err)
	}

	// 提交成功：从草稿剔除已提交项，剩余 patch 中的临时分组引用重映射为真实 id。
	for _, key := range keys {
		delete(patch.Ops, key)
	}
	var remainingGroups []types.CaseDraftNewGroup
	for _, g := range patch.NewGroups {
		if !neededGroups[g.TempID] {
			if g.ParentID != nil {
				if real, ok := result.NewGroupIDs[*g.ParentID]; ok {
					g.ParentID = &real
				}
			}
			remainingGroups = append(remainingGroups, g)
		}
	}
	patch.NewGroups = remainingGroups
	for key, op := range patch.Ops {
		if op.GroupID != nil {
			if real, ok := result.NewGroupIDs[*op.GroupID]; ok {
				op.GroupID = &real
				patch.Ops[key] = op
			}
		}
	}
	newRev := row.DraftRev
	if len(patch.Ops) == 0 && len(patch.NewGroups) == 0 {
		if err := svcCtx.DefaultDB.WithContext(ctx).
			Where("set_id = ? and user_id = ?", req.ID, uid).Delete(&repo.CaseDraftRow{}).Error; err != nil {
			return nil, caseSetErr(err)
		}
		newRev = 0
	} else {
		raw, _ := json.Marshal(patch)
		if err := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseDraftRow{}).
			Where("set_id = ? and user_id = ?", req.ID, uid).
			Updates(map[string]any{"patch": string(raw), "draft_rev": gorm.Expr("draft_rev + 1"), "updated_at": time.Now()}).Error; err != nil {
			return nil, caseSetErr(err)
		}
		newRev++
	}

	resp := &types.CaseDraftCommitResp{
		CommitSeq: result.CommitSeq, Updated: result.Updated, Deleted: result.Deleted,
		Merged: result.Merged, DisplayNo: result.DisplayNo, DraftRev: newRev,
		NewIDs: map[string]string{},
	}
	resp.Created = result.Created
	// CREATE 的临时键 → 新 id（引擎按 Ops 顺序 append Created；tempCreateKeys 同序）。
	for i, tempKey := range tempCreateKeys {
		if i < len(result.Created) {
			resp.NewIDs[tempKey] = result.Created[i]
		}
	}
	for ext, id := range result.NewIDs {
		resp.NewIDs[ext] = id
	}
	return resp, nil
}

// caseCommitErr 引擎错误 → 用例域错误码。
func caseCommitErr(err error) *CaseError {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrCaseSetSizeExceeded):
		return &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_SET_SIZE_EXCEEDED",
			Message: "集合规模超出上限", Hint: "单个用例集最多 1000 条（2026-10-21 决议）"}
	case errors.Is(err, ErrCommitNothingToDo):
		return caseStateInvalid("没有可提交的操作", "EMPTY")
	case errors.Is(err, ErrPublishNoChanges):
		return caseStateInvalid("自上次发布以来没有新提交", "NO_CHANGES")
	case errors.Is(err, ErrInvariantViolation):
		return &CaseError{Status: http.StatusConflict, Code: "CASE_INVARIANT_VIOLATION",
			Message: "版本不变式破坏，操作已拒绝", Hint: "请联系平台管理员核查该用例版本链"}
	case errors.Is(err, repo.ErrCaseSetBlocked), errors.Is(err, repo.ErrCaseSetBlockingConflict):
		return &CaseError{Status: http.StatusConflict, Code: "CASE_SET_BLOCKED_IMPORTING",
			Message: "集合正被互斥操作占用", Hint: "稍后重试；长期卡住联系管理员 unblock"}
	default:
		return caseSetErr(err)
	}
}

// CaseSetPublish 发布（默认排除 DRAFT；无变更拒绝）。
func CaseSetPublish(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CasePublishReq) (*types.CasePublishResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	if _, cerr := CaseSetGet(ctx, svcCtx, req.ID); cerr != nil {
		return nil, cerr
	}
	eng := newCaseEngine(svcCtx)
	version, err := eng.Publish(ctx, req.ID, &uid, req.IncludeDraft)
	if err != nil {
		return nil, caseCommitErr(err)
	}
	return &types.CasePublishResp{Version: version}, nil
}
