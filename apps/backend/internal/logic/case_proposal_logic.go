package logic

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/casemerge"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
)

// 变更提案（批次二 A，§5.3/§10-2）：MCP 更新既有集合 → 提案；
// 接受 = 经引擎元素级合并落库（MERGED）；冲突条目 CONFLICT 留人工裁决；
// 撤销（items/:idx/revert）= 逆向合并（保留后续修改，重叠转冲突）。

// caseAgentSaveAsProposal save 更新路径：写提案 + PROPOSAL_PENDING（AC28）。
func caseAgentSaveAsProposal(ctx context.Context, svcCtx *svc.ServiceContext, uid, requestID string, req *types.AgentCaseSaveReq) (*types.AgentCaseSaveResp, *CaseError) {
	set, err := svcCtx.CaseSetRepo.Get(ctx, req.SetID)
	if err != nil {
		return nil, caseNotFound()
	}
	caps := CaseAgentCapabilities(ctx, svcCtx, uid)
	visible := false
	for _, id := range caps.AvailableBusinessIDs {
		if id == set.BusinessID {
			visible = true
			break
		}
	}
	if !visible && strOrEmpty(set.CreatedBy) != uid {
		return nil, caseNotFound()
	}
	if set.CatalogType == "BASELINE" {
		return nil, casePermissionDenied("基线集合不可经 MCP 写入（服务端硬防）")
	}
	if req.DryRun {
		return &types.AgentCaseSaveResp{RequestID: requestID, Status: "DRY_RUN_OK",
			Summary: &types.AgentCaseSaveSummary{CaseCount: len(req.Cases)}}, nil
	}
	datas, paths, keys, _ := caseAgentNormalizeCases(req.Cases)
	_ = paths

	caller, _ := json.Marshal(map[string]string{"user_id": uid})
	target, _ := json.Marshal(map[string]string{"set_id": set.ID})
	mcpRow := repo.CaseMcpRequestRow{RequestID: requestID, Caller: caller, Target: target, Status: "PENDING"}
	if err := svcCtx.DefaultDB.WithContext(ctx).Create(&mcpRow).Error; err != nil {
		if isUnique(err) {
			return nil, caseStateInvalid("同 request_id 的写入正在处理", "PENDING")
		}
		return nil, caseSetErr(err)
	}

	proposal := repo.CaseProposalRow{SetID: set.ID, RequestID: requestID,
		Proposer: caller, BaseSetVersion: set.Version, Status: "PENDING"}
	cerr := caseSetErr(svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&proposal).Error; err != nil {
			return err
		}
		for i, data := range datas {
			op := CaseOpCreate
			var caseID *string
			var baseVer *int64
			externalID := strings.TrimSpace(req.Cases[i].ExternalID)
			if externalID != "" {
				if row, err := svcCtx.CaseRepo.FindByExternal(ctx, set.ID, "mcp:"+requestID, externalID); err == nil {
					op, caseID = CaseOpUpdate, &row.ID
					v := row.Version
					baseVer = &v
				} else if row, err := caseFindByAnyExternal(ctx, svcCtx, set.ID, externalID); err == nil {
					op, caseID = CaseOpUpdate, &row.ID
					v := row.Version
					baseVer = &v
				}
			}
			content, _ := json.Marshal(data)
			item := repo.CaseProposalItemRow{ProposalID: proposal.ID, Idx: i, Op: op,
				CaseID: caseID, ExternalID: externalID, Content: content, BaseCaseVersion: baseVer,
				ItemState: "PENDING"}
			if err := tx.Create(&item).Error; err != nil {
				return err
			}
		}
		return nil
	}))
	if cerr != nil {
		return nil, cerr
	}
	_ = keys
	resp := &types.AgentCaseSaveResp{RequestID: requestID, Status: "PROPOSAL_PENDING", ProposalID: proposal.ID}
	res, _ := json.Marshal(resp)
	if err := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseMcpRequestRow{}).
		Where("id = ?", mcpRow.ID).Updates(map[string]any{"status": "PROPOSAL_PENDING", "result": string(res),
		"updated_at": time.Now()}).Error; err != nil {
		return nil, caseSetErr(err)
	}
	return resp, nil
}

// caseFindByAnyExternal 任意来源 external_id 匹配（MCP 更新定位）。
func caseFindByAnyExternal(ctx context.Context, svcCtx *svc.ServiceContext, setID, externalID string) (*repo.CaseRow, error) {
	var row repo.CaseRow
	err := svcCtx.DefaultDB.WithContext(ctx).
		Where("set_id = ? and external_id = ? and deleted_at is null", setID, externalID).
		Order("updated_at desc").First(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func toProposalHead(row *repo.CaseProposalRow, itemCount, pendingCount int) types.CaseProposalHead {
	head := types.CaseProposalHead{
		ID: row.ID, SetID: row.SetID, RequestID: row.RequestID, Status: row.Status,
		BaseSetVersion: row.BaseSetVersion, ItemCount: itemCount, PendingCount: pendingCount,
		CreatedAt: row.CreatedAt.Format(time.RFC3339), DecidedBy: strOrEmpty(row.DecidedBy),
	}
	if row.DecidedAt != nil {
		head.DecidedAt = row.DecidedAt.Format(time.RFC3339)
	}
	return head
}

// CaseProposalList 集合下提案列表。
func CaseProposalList(ctx context.Context, svcCtx *svc.ServiceContext, setID string) (*types.CaseProposalListResp, *CaseError) {
	if _, cerr := CaseSetGet(ctx, svcCtx, setID); cerr != nil {
		return nil, cerr
	}
	var rows []repo.CaseProposalRow
	if err := svcCtx.DefaultDB.WithContext(ctx).
		Where("set_id = ?", setID).Order("created_at desc").Limit(100).Find(&rows).Error; err != nil {
		return nil, caseSetErr(err)
	}
	resp := &types.CaseProposalListResp{Proposals: []types.CaseProposalHead{}}
	for i := range rows {
		var total, pending int64
		svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseProposalItemRow{}).
			Where("proposal_id = ?", rows[i].ID).Count(&total)
		svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseProposalItemRow{}).
			Where("proposal_id = ? and item_state = 'PENDING'", rows[i].ID).Count(&pending)
		resp.Proposals = append(resp.Proposals, toProposalHead(&rows[i], int(total), int(pending)))
	}
	return resp, nil
}

func caseProposalGet(ctx context.Context, svcCtx *svc.ServiceContext, id string) (*repo.CaseProposalRow, *CaseError) {
	var row repo.CaseProposalRow
	err := svcCtx.DefaultDB.WithContext(ctx).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, caseNotFound()
	}
	if err != nil {
		return nil, caseSetErr(err)
	}
	if _, cerr := CaseSetGet(ctx, svcCtx, row.SetID); cerr != nil {
		return nil, cerr
	}
	return &row, nil
}

// CaseProposalDetail 提案明细。
func CaseProposalDetail(ctx context.Context, svcCtx *svc.ServiceContext, id string) (*types.CaseProposalDetailResp, *CaseError) {
	row, cerr := caseProposalGet(ctx, svcCtx, id)
	if cerr != nil {
		return nil, cerr
	}
	var items []repo.CaseProposalItemRow
	if err := svcCtx.DefaultDB.WithContext(ctx).
		Where("proposal_id = ?", id).Order("idx").Find(&items).Error; err != nil {
		return nil, caseSetErr(err)
	}
	pending := 0
	resp := &types.CaseProposalDetailResp{}
	for _, item := range items {
		if item.ItemState == "PENDING" {
			pending++
		}
		out := types.CaseProposalItem{Idx: item.Idx, Op: item.Op, ExternalID: item.ExternalID,
			Content: item.Content, ItemState: item.ItemState, CaseID: strOrEmpty(item.CaseID)}
		if item.BaseCaseVersion != nil {
			out.BaseCaseVersion = *item.BaseCaseVersion
		}
		resp.Items = append(resp.Items, out)
	}
	resp.Head = toProposalHead(row, len(items), pending)
	return resp, nil
}

// CaseProposalAccept 接受（全部或条目子集）：引擎元素级合并，冲突条目标 CONFLICT 不落库。
func CaseProposalAccept(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseProposalDecideReq) (*types.CaseProposalDecideResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	row, cerr := caseProposalGet(ctx, svcCtx, req.ID)
	if cerr != nil {
		return nil, cerr
	}
	if row.Status != "PENDING" && row.Status != "PARTIAL" {
		return nil, caseStateInvalid("提案不在可裁决状态", row.Status)
	}
	set, err := svcCtx.CaseSetRepo.Get(ctx, row.SetID)
	if err != nil {
		return nil, caseSetErr(err)
	}
	var items []repo.CaseProposalItemRow
	q := svcCtx.DefaultDB.WithContext(ctx).Where("proposal_id = ? and item_state = 'PENDING'", req.ID)
	if len(req.ItemIdxs) > 0 {
		q = q.Where("idx in ?", req.ItemIdxs)
	}
	if err := q.Order("idx").Find(&items).Error; err != nil {
		return nil, caseSetErr(err)
	}
	if len(items) == 0 {
		return nil, caseStateInvalid("没有待裁决条目", row.Status)
	}

	defs, err := loadCaseFieldDefs(ctx, svcCtx.DefaultDB, set.BusinessID)
	if err != nil {
		return nil, caseSetErr(err)
	}
	var ops []CaseWriteOp
	for _, item := range items {
		var data casemerge.CaseData
		if err := json.Unmarshal(item.Content, &data); err != nil {
			return nil, caseSetErr(err)
		}
		op := CaseWriteOp{Op: item.Op, Data: data, ExternalID: item.ExternalID,
			ExternalSource: "mcp:" + row.RequestID}
		if item.CaseID != nil {
			op.CaseID = *item.CaseID
		}
		if item.BaseCaseVersion != nil {
			op.BaseVersion = *item.BaseCaseVersion
		}
		ops = append(ops, op)
	}
	eng := newCaseEngine(svcCtx)
	result, err := eng.Commit(ctx, CommitInput{
		SetID: row.SetID, Source: "PROPOSAL_ACCEPT", Actor: &uid,
		Reason: "接受提案 " + row.ID, CommitRef: row.RequestID, Ops: ops, FieldDefs: defs,
		BusinessID: set.BusinessID, UnknownTagPolicy: loadCaseTagPolicy(ctx, svcCtx.DefaultDB, set.BusinessID),
	})
	if err != nil {
		var conflictErr *ErrCommitConflicts
		if errors.As(err, &conflictErr) {
			// 冲突条目标 CONFLICT；其余保持 PENDING（整体未落库，可修正后再裁决）。
			conflictCases := map[string]bool{}
			resp := &types.CaseProposalDecideResp{Status: row.Status}
			for _, c := range conflictErr.Conflicts {
				conflictCases[c.CaseID] = true
				item := types.CaseCommitConflictItem{CaseID: c.CaseID, Kind: c.Kind, Tags: c.Tags}
				if c.Merge != nil {
					item.Merge, _ = json.Marshal(c.Merge)
				}
				if len(c.Violations) > 0 {
					item.Violations, _ = json.Marshal(c.Violations)
				}
				resp.Conflicts = append(resp.Conflicts, item)
			}
			for _, item := range items {
				if item.CaseID != nil && conflictCases[*item.CaseID] {
					_ = svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseProposalItemRow{}).
						Where("id = ?", item.ID).Update("item_state", "CONFLICT").Error
				}
			}
			return resp, nil
		}
		return nil, caseCommitErr(err)
	}

	// 条目状态：UPDATE 走过合并的 → MERGED；其余 ACCEPTED。
	for _, item := range items {
		state := "ACCEPTED"
		if item.CaseID != nil {
			if _, merged := result.Merged[*item.CaseID]; merged {
				state = "MERGED"
			}
		}
		if err := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseProposalItemRow{}).
			Where("id = ?", item.ID).Update("item_state", state).Error; err != nil {
			return nil, caseSetErr(err)
		}
	}
	status := caseProposalRecomputeStatus(ctx, svcCtx, req.ID, uid, req.Reason)
	return &types.CaseProposalDecideResp{Status: status, CommitSeq: result.CommitSeq, Merged: result.Merged}, nil
}

// CaseProposalReject 拒绝（全部或条目子集）。
func CaseProposalReject(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseProposalDecideReq) (*types.CaseProposalDecideResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	row, cerr := caseProposalGet(ctx, svcCtx, req.ID)
	if cerr != nil {
		return nil, cerr
	}
	if row.Status != "PENDING" && row.Status != "PARTIAL" {
		return nil, caseStateInvalid("提案不在可裁决状态", row.Status)
	}
	q := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseProposalItemRow{}).
		Where("proposal_id = ? and item_state in ('PENDING','CONFLICT')", req.ID)
	if len(req.ItemIdxs) > 0 {
		q = q.Where("idx in ?", req.ItemIdxs)
	}
	if err := q.Update("item_state", "REJECTED").Error; err != nil {
		return nil, caseSetErr(err)
	}
	status := caseProposalRecomputeStatus(ctx, svcCtx, req.ID, uid, req.Reason)
	return &types.CaseProposalDecideResp{Status: status}, nil
}

// caseProposalRecomputeStatus 条目状态汇总 → 提案头状态。
func caseProposalRecomputeStatus(ctx context.Context, svcCtx *svc.ServiceContext, proposalID, uid, reason string) string {
	var pending, accepted, rejected, conflict int64
	db := svcCtx.DefaultDB.WithContext(ctx)
	db.Model(&repo.CaseProposalItemRow{}).Where("proposal_id = ? and item_state = 'PENDING'", proposalID).Count(&pending)
	db.Model(&repo.CaseProposalItemRow{}).Where("proposal_id = ? and item_state in ('ACCEPTED','MERGED')", proposalID).Count(&accepted)
	db.Model(&repo.CaseProposalItemRow{}).Where("proposal_id = ? and item_state = 'REJECTED'", proposalID).Count(&rejected)
	db.Model(&repo.CaseProposalItemRow{}).Where("proposal_id = ? and item_state = 'CONFLICT'", proposalID).Count(&conflict)
	status := "PARTIAL"
	switch {
	case pending > 0 || conflict > 0:
		status = "PARTIAL"
		if accepted == 0 && rejected == 0 {
			status = "PENDING"
		}
	case accepted > 0 && rejected == 0:
		status = "ACCEPTED"
	case accepted == 0 && rejected > 0:
		status = "REJECTED"
	}
	fields := map[string]any{"status": status, "updated_at": time.Now()}
	if status == "ACCEPTED" || status == "REJECTED" || status == "PARTIAL" {
		decision, _ := json.Marshal(map[string]string{"reason": reason})
		fields["decided_by"] = uid
		fields["decided_at"] = time.Now()
		fields["decision"] = string(decision)
	}
	_ = db.Model(&repo.CaseProposalRow{}).Where("id = ?", proposalID).Updates(fields).Error
	// MCP 请求状态联动。
	var head repo.CaseProposalRow
	if err := db.Where("id = ?", proposalID).First(&head).Error; err == nil {
		mcpStatus := map[string]string{"ACCEPTED": "DONE", "REJECTED": "FAILED", "PARTIAL": "PROPOSAL_PENDING", "PENDING": "PROPOSAL_PENDING"}[status]
		_ = db.Model(&repo.CaseMcpRequestRow{}).Where("request_id = ?", head.RequestID).
			Updates(map[string]any{"status": mcpStatus, "updated_at": time.Now()}).Error
	}
	return status
}

// CaseProposalItemRevert 撤销已接受条目 = 逆向合并（保留后续修改；重叠转冲突）。
func CaseProposalItemRevert(ctx context.Context, svcCtx *svc.ServiceContext, proposalID string, idx int) (*types.CaseProposalDecideResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	row, cerr := caseProposalGet(ctx, svcCtx, proposalID)
	if cerr != nil {
		return nil, cerr
	}
	var item repo.CaseProposalItemRow
	err := svcCtx.DefaultDB.WithContext(ctx).
		Where("proposal_id = ? and idx = ?", proposalID, idx).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, caseNotFound()
	}
	if err != nil {
		return nil, caseSetErr(err)
	}
	if item.ItemState != "ACCEPTED" && item.ItemState != "MERGED" {
		return nil, caseStateInvalid("仅已接受条目可撤销", item.ItemState)
	}
	if item.CaseID == nil || item.Op != CaseOpUpdate {
		return nil, caseStateInvalid("仅更新类条目支持逆向合并撤销（新建条目请直接删除用例）", item.Op)
	}
	current, err := svcCtx.CaseRepo.Get(ctx, *item.CaseID)
	if err != nil {
		return nil, caseNotFound()
	}
	if item.BaseCaseVersion == nil {
		return nil, caseStateInvalid("条目缺少基准版本，无法逆向合并", item.ItemState)
	}
	preVer, err := svcCtx.CaseRepo.GetVersion(ctx, *item.CaseID, *item.BaseCaseVersion)
	if err != nil {
		return nil, caseCommitErr(ErrInvariantViolation)
	}
	preData, err := contentToCaseData(preVer.Content)
	if err != nil {
		return nil, caseSetErr(err)
	}
	var appliedData casemerge.CaseData
	if err := json.Unmarshal(item.Content, &appliedData); err != nil {
		return nil, caseSetErr(err)
	}
	currentData, err := rowToCaseData(current)
	if err != nil {
		return nil, caseSetErr(err)
	}
	tags, _ := loadCaseTagNames(svcCtx.DefaultDB.WithContext(ctx), []string{current.ID})
	currentData.Tags = tags[current.ID]

	// 逆向合并：base=提案应用的内容，mine=当前（保留后续修改），theirs=提案前内容（回退目标）。
	mr := casemerge.Merge(appliedData, currentData, preData)
	if !mr.Clean {
		raw, _ := json.Marshal(mr.Conflicts)
		return &types.CaseProposalDecideResp{Status: row.Status,
			Conflicts: []types.CaseCommitConflictItem{{CaseID: current.ID, Kind: ConflictMerge, Merge: raw}}}, nil
	}
	set, err := svcCtx.CaseSetRepo.Get(ctx, row.SetID)
	if err != nil {
		return nil, caseSetErr(err)
	}
	defs, err := loadCaseFieldDefs(ctx, svcCtx.DefaultDB, set.BusinessID)
	if err != nil {
		return nil, caseSetErr(err)
	}
	eng := newCaseEngine(svcCtx)
	result, err := eng.Commit(ctx, CommitInput{
		SetID: row.SetID, Source: "PROPOSAL_ACCEPT", Actor: &uid,
		Reason: "撤销提案条目 #" + itoa64(int64(idx)), CommitRef: row.RequestID,
		Ops: []CaseWriteOp{{Op: CaseOpUpdate, CaseID: current.ID, BaseVersion: current.Version, Data: mr.Merged}},
		FieldDefs: defs, BusinessID: set.BusinessID,
		UnknownTagPolicy: loadCaseTagPolicy(ctx, svcCtx.DefaultDB, set.BusinessID),
	})
	if err != nil {
		var conflictErr *ErrCommitConflicts
		if errors.As(err, &conflictErr) {
			return nil, &CaseError{Status: http.StatusConflict, Code: "CASE_CONFLICT_VERSION",
				Message: "撤销与当前内容冲突，请手工处理"}
		}
		return nil, caseCommitErr(err)
	}
	if err := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseProposalItemRow{}).
		Where("id = ?", item.ID).Update("item_state", "REJECTED").Error; err != nil {
		return nil, caseSetErr(err)
	}
	return &types.CaseProposalDecideResp{Status: row.Status, CommitSeq: result.CommitSeq, Merged: result.Merged}, nil
}
