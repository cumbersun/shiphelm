package logic

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/casemerge"
	"gateai_aicp/apps/backend/internal/pkg/lexorank"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
)

// 图读取与用例条目操作（§5.1/§7）。

func toGraphCase(row *repo.CaseRow, tags []string) types.CaseGraphCase {
	data, _ := rowToCaseData(row)
	// 前端对 data.tags/steps/custom_fields 直接 .includes/.map，null 会整页崩溃（TC_M05_001）。
	// 统一回空值：tags/steps → []，custom_fields → {}。
	if tags == nil {
		tags = []string{}
	}
	data.Tags = tags
	if data.Steps == nil {
		data.Steps = []casemerge.Step{}
	}
	if data.CustomFields == nil {
		data.CustomFields = map[string]string{}
	}
	out := types.CaseGraphCase{
		ID: row.ID, DisplayNo: row.DisplayNo, Data: data,
		Lifecycle: row.Lifecycle, ReviewState: row.ReviewState,
		EffectiveReviewState: row.EffectiveReviewState,
		Version:              row.Version, ContentHash: row.ContentHash, HashVersion: row.HashVersion,
		SortKey: row.SortKey, ExternalSource: row.ExternalSource, ExternalID: row.ExternalID,
	}
	if row.GroupID != nil {
		out.GroupID = *row.GroupID
	}
	return out
}

// CaseGraph 脑图数据：version=0 读工作副本；version>0 读指定已发布快照；
// md 真源集合（§21）读时解析 md 版本（version=0 最新），view=markdown。
func CaseGraph(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseGraphReq) (*types.CaseGraphResp, *CaseError) {
	set, cerr := CaseSetGet(ctx, svcCtx, req.ID)
	if cerr != nil {
		return nil, cerr
	}
	if set.MarkdownVersion > 0 {
		return caseMarkdownGraph(ctx, svcCtx, set, req.Version)
	}
	if req.Version > 0 {
		return casePublishedGraph(ctx, svcCtx, set, req)
	}
	groups, err := svcCtx.CaseRepo.ListGroups(ctx, req.ID)
	if err != nil {
		return nil, caseSetErr(err)
	}
	cases, err := svcCtx.CaseRepo.ListBySet(ctx, req.ID)
	if err != nil {
		return nil, caseSetErr(err)
	}
	ids := make([]string, 0, len(cases))
	for i := range cases {
		ids = append(ids, cases[i].ID)
	}
	tagNames, err := loadCaseTagNames(svcCtx.DefaultDB.WithContext(ctx), ids)
	if err != nil {
		return nil, caseSetErr(err)
	}
	resp := &types.CaseGraphResp{Set: *set, View: "working"}
	for _, g := range groups {
		node := types.CaseGraphGroup{ID: g.ID, Name: g.Name, Desc: g.Description, SortKey: g.SortKey}
		if g.ParentID != nil {
			node.ParentID = *g.ParentID
		}
		resp.Groups = append(resp.Groups, node)
	}
	for i := range cases {
		if req.GroupID != "" && (cases[i].GroupID == nil || *cases[i].GroupID != req.GroupID) {
			continue
		}
		resp.Cases = append(resp.Cases, toGraphCase(&cases[i], tagNames[cases[i].ID]))
	}
	return resp, nil
}

// casePublishedGraph 指定已发布版本快照视图。
func casePublishedGraph(ctx context.Context, svcCtx *svc.ServiceContext, set *types.CaseSetItem, req *types.CaseGraphReq) (*types.CaseGraphResp, *CaseError) {
	if set.HeadVersion == 0 {
		return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_SET_UNPUBLISHED",
			Message: "集合尚未发布", Hint: "先发布一次或读取工作副本视图"}
	}
	var verRow repo.CaseSetVersionRow
	err := svcCtx.DefaultDB.WithContext(ctx).
		Where("set_id = ? and version = ?", req.ID, req.Version).First(&verRow).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, &CaseError{Status: http.StatusNotFound, Code: "CASE_VERSION_NOT_FOUND",
			Message: "指定的已发布版本不存在", Extra: map[string]any{"head_version": set.HeadVersion}}
	}
	if err != nil {
		return nil, caseSetErr(err)
	}
	var snap struct {
		Groups []struct {
			ID       string  `json:"id"`
			ParentID *string `json:"parent_id"`
			Name     string  `json:"name"`
			Desc     string  `json:"description"`
			SortKey  string  `json:"sort_key"`
		} `json:"groups"`
		Cases map[string]struct {
			Version   int64   `json:"version"`
			GroupID   *string `json:"group_id"`
			Lifecycle string  `json:"lifecycle"`
			DisplayNo int64   `json:"display_no"`
			Hash      string  `json:"content_hash"`
			HashVer   int     `json:"hash_version"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(verRow.Snapshot, &snap); err != nil {
		return nil, caseSetErr(err)
	}
	resp := &types.CaseGraphResp{Set: *set, View: "published", Version: req.Version}
	for _, g := range snap.Groups {
		node := types.CaseGraphGroup{ID: g.ID, Name: g.Name, Desc: g.Desc, SortKey: g.SortKey}
		if g.ParentID != nil {
			node.ParentID = *g.ParentID
		}
		resp.Groups = append(resp.Groups, node)
	}
	for caseID, sc := range snap.Cases {
		verRec, err := svcCtx.CaseRepo.GetVersion(ctx, caseID, sc.Version)
		if err != nil {
			return nil, caseCommitErr(ErrInvariantViolation)
		}
		data, err := contentToCaseData(verRec.Content)
		if err != nil {
			return nil, caseSetErr(err)
		}
		item := types.CaseGraphCase{
			ID: caseID, DisplayNo: sc.DisplayNo, Data: data, Lifecycle: sc.Lifecycle,
			Version: sc.Version, ContentHash: sc.Hash, HashVersion: sc.HashVer,
		}
		if sc.GroupID != nil {
			item.GroupID = *sc.GroupID
		}
		if req.GroupID != "" && item.GroupID != req.GroupID {
			continue
		}
		resp.Cases = append(resp.Cases, item)
	}
	return resp, nil
}

// CaseBatchGet 多 id 读取（§4.0-3：逐 id 判定、过滤返回 rejected_ids，上限 200）。
func CaseBatchGet(ctx context.Context, svcCtx *svc.ServiceContext, idsParam string) (*types.CaseBatchGetResp, *CaseError) {
	rawIDs := strings.Split(idsParam, ",")
	ids := make([]string, 0, len(rawIDs))
	for _, id := range rawIDs {
		if s := strings.TrimSpace(id); s != "" {
			ids = append(ids, s)
		}
	}
	if len(ids) == 0 {
		return nil, caseInvalidParam("ids 必填", "逗号分隔的 case id 列表")
	}
	if len(ids) > 200 {
		return nil, caseInvalidParam("ids 超出上限", "单次最多 200 个 id")
	}
	rows, err := svcCtx.CaseRepo.ListByIDs(ctx, ids)
	if err != nil {
		return nil, caseSetErr(err)
	}
	// 按集合业务线判定可见性。
	setIDs := map[string]bool{}
	for i := range rows {
		setIDs[rows[i].SetID] = true
	}
	allowedSets := map[string]bool{}
	for setID := range setIDs {
		if row, err := svcCtx.CaseSetRepo.Get(ctx, setID); err == nil {
			if cerr := caseBusinessAccessible(ctx, svcCtx, row.BusinessID); cerr == nil {
				allowedSets[setID] = true
			}
		}
	}
	resp := &types.CaseBatchGetResp{RejectedIDs: []string{}}
	returned := map[string]bool{}
	var visibleIDs []string
	for i := range rows {
		if allowedSets[rows[i].SetID] {
			visibleIDs = append(visibleIDs, rows[i].ID)
		}
	}
	tagNames, err := loadCaseTagNames(svcCtx.DefaultDB.WithContext(ctx), visibleIDs)
	if err != nil {
		return nil, caseSetErr(err)
	}
	for i := range rows {
		if !allowedSets[rows[i].SetID] {
			continue
		}
		resp.Cases = append(resp.Cases, toGraphCase(&rows[i], tagNames[rows[i].ID]))
		returned[rows[i].ID] = true
	}
	for _, id := range ids {
		if !returned[id] {
			resp.RejectedIDs = append(resp.RejectedIDs, id)
		}
	}
	return resp, nil
}

// caseItemWithSet 读取用例并校验归属集合可见。
func caseItemWithSet(ctx context.Context, svcCtx *svc.ServiceContext, caseID string, includeDeleted bool) (*repo.CaseRow, *repo.CaseSetRow, *CaseError) {
	var row *repo.CaseRow
	var err error
	if includeDeleted {
		row, err = svcCtx.CaseRepo.GetIncludingDeleted(ctx, caseID)
	} else {
		row, err = svcCtx.CaseRepo.Get(ctx, caseID)
	}
	if err != nil {
		return nil, nil, caseNotFound()
	}
	set, err := svcCtx.CaseSetRepo.Get(ctx, row.SetID)
	if err != nil {
		return nil, nil, caseNotFound()
	}
	if cerr := caseBusinessAccessible(ctx, svcCtx, set.BusinessID); cerr != nil {
		return nil, nil, caseNotFound()
	}
	return row, set, nil
}

// CaseGet 单条用例。
func CaseGet(ctx context.Context, svcCtx *svc.ServiceContext, caseID string) (*types.CaseGraphCase, *CaseError) {
	row, _, cerr := caseItemWithSet(ctx, svcCtx, caseID, false)
	if cerr != nil {
		return nil, cerr
	}
	tags, err := loadCaseTagNames(svcCtx.DefaultDB.WithContext(ctx), []string{caseID})
	if err != nil {
		return nil, caseSetErr(err)
	}
	out := toGraphCase(row, tags[caseID])
	return &out, nil
}

// CaseVersions 行级版本历史。
func CaseVersions(ctx context.Context, svcCtx *svc.ServiceContext, caseID string) (*types.CaseVersionsResp, *CaseError) {
	if _, _, cerr := caseItemWithSet(ctx, svcCtx, caseID, true); cerr != nil {
		return nil, cerr
	}
	rows, err := svcCtx.CaseRepo.ListVersions(ctx, caseID, 100)
	if err != nil {
		return nil, caseSetErr(err)
	}
	resp := &types.CaseVersionsResp{}
	for _, row := range rows {
		resp.Versions = append(resp.Versions, types.CaseVersionItem{
			Version: row.Version, Source: row.Source, ChangeReason: row.ChangeReason,
			CommitRef: row.CommitRef, MergeDetail: row.MergeDetail, Content: row.Content,
			CreatedBy: strOrEmpty(row.CreatedBy), CreatedAt: row.CreatedAt.Format(time.RFC3339),
		})
	}
	return resp, nil
}

// CaseRollback 回滚到历史版本（产生新版本，source=ROLLBACK）。
func CaseRollback(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseRollbackReq) (*types.CaseDraftCommitResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	row, set, cerr := caseItemWithSet(ctx, svcCtx, req.ID, false)
	if cerr != nil {
		return nil, cerr
	}
	// 回滚到当前版本是空操作：拒绝并保持版本数不变，否则会多生成一个内容相同的版本（v3）。
	if req.ToVersion == row.Version {
		return nil, caseStateInvalid("目标版本即当前版本，无需回滚", itoa64(row.Version))
	}
	target, err := svcCtx.CaseRepo.GetVersion(ctx, req.ID, req.ToVersion)
	if err != nil {
		return nil, &CaseError{Status: http.StatusNotFound, Code: "CASE_VERSION_NOT_FOUND", Message: "目标版本不存在"}
	}
	data, err := contentToCaseData(target.Content)
	if err != nil {
		return nil, caseSetErr(err)
	}
	defs, err := loadCaseFieldDefs(ctx, svcCtx.DefaultDB, set.BusinessID)
	if err != nil {
		return nil, caseSetErr(err)
	}
	eng := newCaseEngine(svcCtx)
	reason := req.Reason
	if reason == "" {
		reason = "回滚至版本 " + itoa64(req.ToVersion)
	}
	result, err := eng.Commit(ctx, CommitInput{
		SetID: row.SetID, Source: "ROLLBACK", Actor: &uid, Reason: reason,
		Ops:        []CaseWriteOp{{Op: CaseOpUpdate, CaseID: req.ID, BaseVersion: row.Version, Data: data}},
		FieldDefs:  defs,
		BusinessID: set.BusinessID, UnknownTagPolicy: loadCaseTagPolicy(ctx, svcCtx.DefaultDB, set.BusinessID),
	})
	if err != nil {
		var conflictErr *ErrCommitConflicts
		if errors.As(err, &conflictErr) {
			return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_FIELD_VALIDATION",
				Message: "历史版本不满足当前字段规则", Hint: "调整字段定义或编辑后提交"}
		}
		return nil, caseCommitErr(err)
	}
	return &types.CaseDraftCommitResp{CommitSeq: result.CommitSeq, Updated: result.Updated}, nil
}

// CaseRestore 恢复软删用例（新版本 source=RESTORE；保持不变式）。
func CaseRestore(ctx context.Context, svcCtx *svc.ServiceContext, caseID string) *CaseError {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	row, set, cerr := caseItemWithSet(ctx, svcCtx, caseID, true)
	if cerr != nil {
		return cerr
	}
	if row.DeletedAt == nil {
		return caseStateInvalid("用例未被删除", row.Lifecycle)
	}
	if !caseObjectManageAllowed(ctx, svcCtx, row.CreatedBy, set.SpaceID) && strOrEmpty(set.OwnerID) != uid {
		return casePermissionDenied("仅创建人、集合负责人、空间 Owner 或系统管理员可恢复")
	}
	err := svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		t := &repo.CaseTx{Tx: tx}
		if _, err := t.LockSet(row.SetID); err != nil {
			return err
		}
		// 原分组已删（2026-11-25 起既有分组可删）：落到最近的存活祖先，没有就放根下。
		liveGroup, err := caseLiveGroupResolver(tx, row.SetID)
		if err != nil {
			return err
		}
		row.GroupID = liveGroup(row.GroupID)
		if err := tx.Exec(`update cases set deleted_at = null, delete_reason = '', group_id = ?,
			version = version + 1, updated_by = ?, updated_at = now() where id = ?`, row.GroupID, uid, caseID).Error; err != nil {
			return err
		}
		row.Version++
		tags, err := loadCaseTagNames(tx, []string{caseID})
		if err != nil {
			return err
		}
		in := CommitInput{Source: "RESTORE", Actor: &uid, Reason: "回收站恢复"}
		if err := t.InsertCaseVersion(buildVersionRowTags(row, row.Version, in, nil, tags[caseID])); err != nil {
			return err
		}
		if _, err := t.BumpCommit(row.SetID, "RESTORE", &uid, []string{caseID}); err != nil {
			return err
		}
		return caseReviewInvalidation(tx, row.SetID, []string{caseID})
	})
	return caseCommitErr(err)
}

// CaseSetLifecycle deprecate/reactivate（内容外变更：记 STRUCTURE 日志 + commit 游标，不产生 case_versions）。
func CaseSetLifecycle(ctx context.Context, svcCtx *svc.ServiceContext, caseID, target, reason string) *CaseError {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	row, set, cerr := caseItemWithSet(ctx, svcCtx, caseID, false)
	if cerr != nil {
		return cerr
	}
	switch target {
	case "DEPRECATED":
		if row.Lifecycle != "ACTIVE" {
			return caseStateInvalid("仅 ACTIVE 用例可废弃", row.Lifecycle)
		}
	case "ACTIVE":
		if row.Lifecycle == "ACTIVE" {
			return caseStateInvalid("用例已是启用状态", row.Lifecycle)
		}
		if row.Lifecycle == "DRAFT" {
			// DRAFT→ACTIVE 必须走提交路径按全量规则校验（§5.1），这里只处理 DEPRECATED→ACTIVE。
			return caseStateInvalid("待补全用例请通过编辑提交转为 ACTIVE", row.Lifecycle)
		}
	default:
		return caseInvalidParam("lifecycle 目标非法", "", "ACTIVE", "DEPRECATED")
	}
	err := svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		t := &repo.CaseTx{Tx: tx}
		lockedSet, err := t.LockSet(row.SetID)
		if err != nil {
			return err
		}
		if lockedSet.BlockingOp != nil {
			return repo.ErrCaseSetBlocked
		}
		if err := tx.Exec(`update cases set lifecycle = ?, version = version + 1,
			updated_by = ?, updated_at = now() where id = ? and deleted_at is null`, target, uid, caseID).Error; err != nil {
			return err
		}
		seq, err := t.BumpCommit(row.SetID, "MANUAL", &uid, []string{caseID})
		if err != nil {
			return err
		}
		ops, _ := json.Marshal([]map[string]any{{
			"op": "LIFECYCLE", "case_id": caseID, "from": row.Lifecycle, "to": target, "reason": reason,
		}})
		if err := t.InsertStructureLog(&repo.CaseStructureLogRow{SetID: row.SetID, CommitSeq: seq, Ops: ops, Actor: &uid}); err != nil {
			return err
		}
		return caseReviewInvalidation(tx, row.SetID, []string{caseID})
	})
	_ = set
	return caseCommitErr(err)
}

// CaseGroupDeleteCheck 分组删除前置检查：直属子分组数 / 直属用例数（LIFT 移到上一级的量），
// 全部子孙分组数 / 子树用例数（RECYCLE 一起删除的量）。
func CaseGroupDeleteCheck(ctx context.Context, svcCtx *svc.ServiceContext, groupID string) (map[string]int64, *CaseError) {
	group, cerr := caseGroupVisible(ctx, svcCtx, groupID)
	if cerr != nil {
		return nil, cerr
	}
	var children, caseCount, subtreeCases int64
	if err := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseGroupRow{}).
		Where("parent_id = ? and deleted_at is null", groupID).Count(&children).Error; err != nil {
		return nil, caseSetErr(err)
	}
	if err := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseRow{}).
		Where("group_id = ? and deleted_at is null", groupID).Count(&caseCount).Error; err != nil {
		return nil, caseSetErr(err)
	}
	var groups []repo.CaseGroupRow
	if err := svcCtx.DefaultDB.WithContext(ctx).Select("id, parent_id").
		Where("set_id = ? and deleted_at is null", group.SetID).Find(&groups).Error; err != nil {
		return nil, caseSetErr(err)
	}
	subtree := caseGroupSubtree(groups, group.ID)
	if len(subtree) == 0 {
		return nil, caseNotFound()
	}
	if err := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseRow{}).
		Where("group_id in ? and deleted_at is null", subtree).Count(&subtreeCases).Error; err != nil {
		return nil, caseSetErr(err)
	}
	return map[string]int64{"children_count": children, "case_count": caseCount,
		"subtree_group_count": int64(len(subtree) - 1), "subtree_case_count": subtreeCases}, nil
}

func itoa64(v int64) string {
	return strconv.FormatInt(v, 10)
}

// CaseMove 图内结构移动（§5.1/§5.6）：改分组/排序，不产生内容版本（group_id/sort_key 排除出 content），
// 记 STRUCTURE 提交（CASE_MOVE）供 changes 增量与评审差异面板消费。
func CaseMove(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseMoveReq) *CaseError {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	row, _, cerr := caseItemWithSet(ctx, svcCtx, req.ID, false)
	if cerr != nil {
		return cerr
	}
	err := svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		t := &repo.CaseTx{Tx: tx}
		lockedSet, err := t.LockSet(row.SetID)
		if err != nil {
			return err
		}
		if lockedSet.BlockingOp != nil {
			return repo.ErrCaseSetBlocked
		}
		// 目标分组：nil=保持当前；空串=根；否则校验属于本集合。
		targetGroup := row.GroupID
		if req.GroupID != nil {
			if *req.GroupID == "" {
				targetGroup = nil
			} else {
				var g repo.CaseGroupRow
				if err := tx.Where("id = ? and set_id = ? and deleted_at is null", *req.GroupID, row.SetID).
					First(&g).Error; err != nil {
					return repo.ErrCaseNotFound
				}
				targetGroup = &g.ID
			}
		}
		// 邻居排序键：after_id 为前驱（必须在目标分组内）；nil=首位。
		prevKey, nextKey := "", ""
		groupCond := "group_id is null"
		groupArgs := []any{row.SetID}
		if targetGroup != nil {
			groupCond = "group_id = ?"
			groupArgs = append(groupArgs, *targetGroup)
		}
		if req.AfterID != nil && *req.AfterID != "" {
			var prev repo.CaseRow
			if err := tx.Where("id = ? and set_id = ? and deleted_at is null", *req.AfterID, row.SetID).
				First(&prev).Error; err != nil {
				return repo.ErrCaseNotFound
			}
			prevGroup := ""
			if prev.GroupID != nil {
				prevGroup = *prev.GroupID
			}
			wantGroup := ""
			if targetGroup != nil {
				wantGroup = *targetGroup
			}
			if prevGroup != wantGroup {
				return repo.ErrCaseNotFound // 前驱不在目标分组
			}
			prevKey = lexorank.Normalize(prev.SortKey)
			var next repo.CaseRow
			q := tx.Where("set_id = ? and deleted_at is null and id <> ? and sort_key > ?", row.SetID, row.ID, prev.SortKey).
				Where(groupCond, groupArgs[1:]...).Order("sort_key, id").Limit(1)
			if err := q.First(&next).Error; err == nil {
				nextKey = lexorank.Normalize(next.SortKey)
			}
		} else {
			var first repo.CaseRow
			q := tx.Where("set_id = ? and deleted_at is null and id <> ?", row.SetID, row.ID).
				Where(groupCond, groupArgs[1:]...).Order("sort_key, id").Limit(1)
			if err := q.First(&first).Error; err == nil {
				nextKey = lexorank.Normalize(first.SortKey)
			}
		}
		if prevKey == nextKey && prevKey != "" { // 键冲突（历史脏数据）：退化为尾插
			nextKey = ""
		}
		newKey := lexorank.Between(prevKey, nextKey)
		res := tx.Exec(`update cases set group_id = ?, sort_key = ?, updated_by = ?, updated_at = now()
			where id = ? and version = ? and deleted_at is null`, targetGroup, newKey, uid, row.ID, req.BaseVersion)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound // 乐观锁失配 → CASE_CONFLICT_VERSION
		}
		seq, err := t.BumpCommit(row.SetID, "MANUAL", &uid, []string{row.ID})
		if err != nil {
			return err
		}
		from, to := "", ""
		if row.GroupID != nil {
			from = *row.GroupID
		}
		if targetGroup != nil {
			to = *targetGroup
		}
		ops, _ := json.Marshal([]map[string]any{{
			"op": "CASE_MOVE", "case_ids": []string{row.ID},
			"from_group_id": from, "to_group_id": to,
			"after_id": strOrEmpty(req.AfterID),
		}})
		return t.InsertStructureLog(&repo.CaseStructureLogRow{SetID: row.SetID, CommitSeq: seq, Ops: ops, Actor: &uid})
	})
	return caseCommitErr(err)
}
