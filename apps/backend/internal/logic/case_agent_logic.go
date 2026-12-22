package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/pkg/agentcredential"
	"gateai_aicp/apps/backend/internal/pkg/casefield"
	"gateai_aicp/apps/backend/internal/pkg/casemerge"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
)

// Agent 侧用例接口（§8）：save 新建直写（含 dry_run 与内联摘要）、更新转提案；
// get 已发布/working 视图（创建者 DRAFT 例外）；write-request 幂等查询；field-rules 能力发现。

// caseCapsCache 能力位 60s 进程内缓存（§8.1 与 agent-mcp 同 TTL；键=用户+灰度配置指纹）。
// 能力位出现在导航能力接口与 agent session 两条高频路径上，底层是数次跨 VPN 查询。
var caseCapsCache sync.Map // key string → caseCapsEntry

type caseCapsEntry struct {
	caps      *types.AgentCaseCapabilities
	expiresAt time.Time
}

// CaseAgentCapabilities 能力位（§4.0-5）：用户授权业务线（灰度开关已下线，不再与试点白名单取交集）。
// 当前凭证模型无空间约束字段，api_credential 与 platform_session 同口径。
func CaseAgentCapabilities(ctx context.Context, svcCtx *svc.ServiceContext, userID string) *types.AgentCaseCapabilities {
	caps := &types.AgentCaseCapabilities{AvailableBusinessIDs: []string{}}
	cacheKey := userID
	if cached, ok := caseCapsCache.Load(cacheKey); ok {
		if entry := cached.(caseCapsEntry); time.Now().Before(entry.expiresAt) {
			return entry.caps
		}
	}
	defer func() {
		caseCapsCache.Store(cacheKey, caseCapsEntry{caps: caps, expiresAt: time.Now().Add(60 * time.Second)})
	}()
	var authorized []string
	if ids := caseAuthorizedBusinessIDs(ctx); len(ids) > 0 {
		authorized = ids
	} else if svcCtx != nil && svcCtx.BusinessScopeRepo != nil {
		admin := caseIsSystemAdmin(ctx)
		if !admin && svcCtx.RoleAssignmentsModel != nil {
			admin, _ = svcCtx.RoleAssignmentsModel.IsSystemAdmin(ctx, userID)
		}
		if admin {
			authorized, _ = svcCtx.BusinessScopeRepo.GetAllBusinessIDs(ctx)
		} else {
			authorized, _ = svcCtx.BusinessScopeRepo.GetBusinessIDsByUserID(ctx, userID)
		}
	}
	caps.AvailableBusinessIDs = append(caps.AvailableBusinessIDs, authorized...)
	caps.Enabled = len(caps.AvailableBusinessIDs) > 0
	return caps
}

func caseAgentNormalizeCases(inputs []types.AgentCaseInput) ([]casemerge.CaseData, [][]string, []string, []string) {
	datas := make([]casemerge.CaseData, 0, len(inputs))
	paths := make([][]string, 0, len(inputs))
	keys := make([]string, 0, len(inputs))
	var normalized []string
	for i, in := range inputs {
		steps := make([]casemerge.Step, 0, len(in.Steps))
		for _, s := range in.Steps {
			step := casemerge.Step{SID: strings.TrimSpace(s.SID), Step: strings.TrimSpace(s.Step), Expected: strings.TrimSpace(s.Expected)}
			if step.Step == "" && step.Expected == "" {
				continue
			}
			steps = append(steps, step)
		}
		if len(steps) != len(in.Steps) {
			normalized = append(normalized, fmt.Sprintf("第 %d 条：清理了空白步骤", i+1))
		}
		title := strings.TrimSpace(in.Title)
		if title != in.Title {
			normalized = append(normalized, fmt.Sprintf("第 %d 条：标题去除首尾空白", i+1))
		}
		cf := in.CustomFields
		if cf == nil {
			cf = map[string]string{}
		}
		datas = append(datas, casemerge.CaseData{
			Title: title, Precondition: strings.TrimSpace(in.Precondition), Steps: steps,
			Level: strings.TrimSpace(in.Level), TestObject: strings.TrimSpace(in.TestObject),
			TestType: strings.TrimSpace(in.TestType), CustomFields: cf, Tags: in.Tags,
		})
		paths = append(paths, in.GroupPath)
		key := strings.TrimSpace(in.ExternalID)
		if key == "" {
			key = fmt.Sprintf("case-%d", i+1)
		}
		keys = append(keys, key)
	}
	return datas, paths, keys, normalized
}

// CaseAgentSave codrive.case_set.save：新建 → 直写；set_id 非空 → 提案（二 A）。
func CaseAgentSave(ctx context.Context, svcCtx *svc.ServiceContext, req *types.AgentCaseSaveReq) (*types.AgentCaseSaveResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	requestID := strings.TrimSpace(req.RequestID)
	if requestID == "" || len(requestID) > 128 {
		return nil, caseInvalidParam("request_id 必填（≤128 字符）", "用于幂等与状态查询；ATK 场景建议用 task_id")
	}
	if len(req.Cases) == 0 {
		return nil, caseInvalidParam("cases 不能为空", "")
	}
	if len(req.Cases) > CaseSetMaxCases {
		return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_SET_SIZE_EXCEEDED",
			Message: "单次写入超出集合规模上限", Hint: "单个用例集最多 1000 条"}
	}

	// 幂等：同 request_id 返回原结果（FAILED 可重试）。
	if !req.DryRun {
		var existing repo.CaseMcpRequestRow
		err := svcCtx.DefaultDB.WithContext(ctx).Where("request_id = ?", requestID).First(&existing).Error
		if err == nil {
			var caller, target map[string]string
			if json.Unmarshal(existing.Caller, &caller) != nil || caller["user_id"] != uid {
				return nil, caseNotFound()
			}
			if json.Unmarshal(existing.Target, &target) == nil && target["tool"] != "" {
				return nil, caseStateInvalid("request_id 已用于其他操作", "CONFLICT")
			}
			switch existing.Status {
			case "DONE", "PROPOSAL_PENDING":
				var stored types.AgentCaseSaveResp
				if len(existing.Result) > 0 && json.Unmarshal(existing.Result, &stored) == nil {
					return &stored, nil
				}
				return &types.AgentCaseSaveResp{RequestID: requestID, Status: existing.Status}, nil
			case "PENDING":
				return nil, caseStateInvalid("同 request_id 的写入正在处理", "PENDING")
			}
			// FAILED/CONFLICT：允许重试，复用行。
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, caseSetErr(err)
		}
	}

	// 更新路径（set_id 非空）→ 变更提案。
	if strings.TrimSpace(req.SetID) != "" {
		return caseAgentSaveAsProposal(ctx, svcCtx, uid, requestID, req)
	}
	return caseAgentSaveNewSet(ctx, svcCtx, uid, requestID, req)
}

// caseAgentSaveNewSet 新建集合直写。
func caseAgentSaveNewSet(ctx context.Context, svcCtx *svc.ServiceContext, uid, requestID string, req *types.AgentCaseSaveReq) (*types.AgentCaseSaveResp, *CaseError) {
	businessID := strings.TrimSpace(req.BusinessID)
	if businessID == "" {
		return nil, caseInvalidParam("business_id 必填", "新建集合必须指定业务线")
	}
	caps := CaseAgentCapabilities(ctx, svcCtx, uid)
	inPilot := false
	for _, id := range caps.AvailableBusinessIDs {
		if id == businessID {
			inPilot = true
			break
		}
	}
	if !inPilot {
		return nil, caseBusinessNotEnabled(businessID, caps.AvailableBusinessIDs)
	}
	if strings.TrimSpace(req.SetName) == "" {
		return nil, caseInvalidParam("set_name 必填", "")
	}
	if strings.TrimSpace(req.RequirementID) == "" {
		return nil, caseInvalidParam("requirement_id 必填", "需求用例集必须关联 Codrive 需求（catalog_type 固定 REQUIREMENT）")
	}
	// space 缺省：caller space → 业务线首个可访问空间（与 md 推送通道共用 caseDefaultSpaceForBusiness）。
	spaceID := strings.TrimSpace(req.SpaceID)
	if spaceID == "" {
		resolved, cerr := caseDefaultSpaceForBusiness(ctx, svcCtx, businessID)
		if cerr != nil {
			return nil, cerr
		}
		spaceID = resolved
	}

	datas, paths, keys, normalized := caseAgentNormalizeCases(req.Cases)
	defs, err := loadCaseFieldDefs(ctx, svcCtx.DefaultDB, businessID)
	if err != nil {
		return nil, caseSetErr(err)
	}

	// dry_run：仅校验与归一化报告，不落库（§19-13）。
	if req.DryRun {
		type violation struct {
			Key        string                `json:"key"`
			Violations []casefield.Violation `json:"violations"`
		}
		var all []violation
		for i, data := range datas {
			lifecycle := lifecycleFor(data, defs)
			if vs := casefield.Validate(defs, data.CustomFields, nil, lifecycle); len(vs) > 0 {
				all = append(all, violation{Key: keys[i], Violations: vs})
			}
		}
		status := "DRY_RUN_OK"
		var raw json.RawMessage
		if len(all) > 0 {
			status = "DRY_RUN_REJECTED"
			raw, _ = json.Marshal(all)
		}
		summary := &types.AgentCaseSaveSummary{CaseCount: len(datas), Normalized: normalized,
			DisplayNo: map[string]int64{}, Incomplete: []string{}}
		for i, data := range datas {
			if lifecycleFor(data, defs) != "ACTIVE" {
				summary.Incomplete = append(summary.Incomplete, keys[i])
			}
		}
		return &types.AgentCaseSaveResp{RequestID: requestID, Status: status, Summary: summary, Violations: raw}, nil
	}

	// 登记 PENDING（幂等锚点），失败路径更新为 FAILED。
	target, _ := json.Marshal(map[string]string{"business_id": businessID, "space_id": spaceID, "set_name": req.SetName})
	caller, _ := json.Marshal(map[string]string{"user_id": uid, "mode": agentcredential.AuthModePlatformSession})
	mcpRow := repo.CaseMcpRequestRow{RequestID: requestID, Caller: caller, Target: target, Status: "PENDING"}
	if err := svcCtx.DefaultDB.WithContext(ctx).Create(&mcpRow).Error; err != nil {
		if isUnique(err) {
			return nil, caseStateInvalid("同 request_id 的写入正在处理", "PENDING")
		}
		return nil, caseSetErr(err)
	}
	failWith := func(cerr *CaseError) (*types.AgentCaseSaveResp, *CaseError) {
		res, _ := json.Marshal(map[string]string{"error": cerr.Code, "message": cerr.Message})
		_ = svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseMcpRequestRow{}).
			Where("id = ?", mcpRow.ID).Updates(map[string]any{"status": "FAILED", "result": string(res), "updated_at": time.Now()}).Error
		return nil, cerr
	}

	owner := strings.TrimSpace(req.OwnerID)
	if owner == "" {
		owner = uid
	}
	set, cerr := CaseSetCreate(ctx, svcCtx, &types.CaseSetCreateReq{
		SpaceID: spaceID, BusinessID: businessID, CatalogType: "REQUIREMENT",
		ModuleID: strings.TrimSpace(req.ModuleID), RequirementID: strings.TrimSpace(req.RequirementID),
		Name: strings.TrimSpace(req.SetName), OwnerID: owner,
	})
	if cerr != nil {
		return failWith(cerr)
	}

	// 分组闭包 + CREATE 全量。
	var newGroups []CommitNewGroup
	tempByPath := map[string]string{}
	resolvePath := func(path []string) *string {
		parent := ""
		full := ""
		for _, name := range path {
			full += "/" + name
			if temp, ok := tempByPath[full]; ok {
				parent = temp
				continue
			}
			temp := fmt.Sprintf("tmp-g-%d", len(tempByPath)+1)
			var parentRef *string
			if parent != "" {
				p := parent
				parentRef = &p
			}
			newGroups = append(newGroups, CommitNewGroup{TempID: temp, Name: name, ParentID: parentRef})
			tempByPath[full] = temp
			parent = temp
		}
		if parent == "" {
			return nil
		}
		out := parent
		return &out
	}
	var ops []CaseWriteOp
	for i, data := range datas {
		ops = append(ops, CaseWriteOp{Op: CaseOpCreate, GroupID: resolvePath(paths[i]), Data: data,
			ExternalSource: "mcp:" + requestID, ExternalID: strings.TrimSpace(req.Cases[i].ExternalID)})
	}
	eng := newCaseEngine(svcCtx)
	result, err := eng.Commit(ctx, CommitInput{
		SetID: set.ID, Source: "MCP", Actor: &uid, Reason: "MCP 直写 " + requestID, CommitRef: requestID,
		NewGroups: newGroups, Ops: ops, FieldDefs: defs,
		BusinessID: businessID, UnknownTagPolicy: loadCaseTagPolicy(ctx, svcCtx.DefaultDB, businessID),
	})
	if err != nil {
		var conflictErr *ErrCommitConflicts
		if errors.As(err, &conflictErr) {
			raw, _ := json.Marshal(conflictErr.Conflicts)
			cerr := &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_FIELD_VALIDATION",
				Message: "载荷未通过字段/标签校验（整体未落库）", Extra: map[string]any{"conflicts": json.RawMessage(raw)}}
			return failWith(cerr)
		}
		return failWith(caseCommitErr(err))
	}

	// 内联摘要（#96）。
	summary := &types.AgentCaseSaveSummary{
		CaseCount: len(result.Created), DisplayNo: map[string]int64{},
		Incomplete: []string{}, PendingTags: result.PendingTags, Normalized: normalized,
		MindmapURL: "/test-cases/sets/" + set.ID,
	}
	groupCount := map[string]int{}
	for i := range datas {
		key := keys[i]
		if caseID, ok := result.NewIDs[strings.TrimSpace(req.Cases[i].ExternalID)]; ok {
			summary.DisplayNo[key] = result.DisplayNo[caseID]
		} else if i < len(result.Created) {
			summary.DisplayNo[key] = result.DisplayNo[result.Created[i]]
		}
		if lifecycleFor(datas[i], defs) != "ACTIVE" {
			summary.Incomplete = append(summary.Incomplete, key)
		}
		groupCount[strings.Join(paths[i], "/")]++
	}
	groupKeys := make([]string, 0, len(groupCount))
	for k := range groupCount {
		groupKeys = append(groupKeys, k)
	}
	sort.Strings(groupKeys)
	for _, k := range groupKeys {
		var path []string
		if k != "" {
			path = strings.Split(k, "/")
		}
		summary.Groups = append(summary.Groups, types.AgentCaseSummaryGroup{Path: path, Case: groupCount[k]})
	}
	freshSet, cerr := CaseSetGet(ctx, svcCtx, set.ID)
	if cerr == nil {
		set = freshSet
	}
	resp := &types.AgentCaseSaveResp{RequestID: requestID, Status: "DONE", Set: set, Summary: summary}
	res, _ := json.Marshal(resp)
	targetDone, _ := json.Marshal(map[string]string{"set_id": set.ID})
	if err := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseMcpRequestRow{}).
		Where("id = ?", mcpRow.ID).Updates(map[string]any{"status": "DONE", "result": string(res),
		"target": targetDone, "updated_at": time.Now()}).Error; err != nil {
		return nil, caseSetErr(err)
	}
	return resp, nil
}

// CaseAgentGet codrive.case_set.get（format=json；markdown 批次三）。
func CaseAgentGet(ctx context.Context, svcCtx *svc.ServiceContext, req *types.AgentCaseGetReq) (*types.CaseGraphResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	if req.Format != "" && req.Format != "json" {
		return nil, caseInvalidParam("format 暂仅支持 json", "markdown 输出在批次三交付", "json")
	}
	set, err := svcCtx.CaseSetRepo.Get(ctx, req.ID)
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
	creatorDraftException := strOrEmpty(set.CreatedBy) == uid && set.HeadVersion == 0 && set.Status == "DRAFT"
	if !visible && !creatorDraftException {
		return nil, caseNotFound()
	}
	view := strings.ToLower(strings.TrimSpace(req.View))
	if view == "" {
		view = "published"
	}
	switch view {
	case "working":
		// §4.2：api_credential 需 scope case:working-read；创建者 DRAFT 例外。
		authState, _ := ctx.Value(ctxkey.AgentMCPAuthKey).(ctxkey.AgentMCPAuth)
		if authState.AuthMode == agentcredential.AuthModeAPICredential && !creatorDraftException {
			hasScope := false
			for _, s := range authState.Scopes {
				if s == agentcredential.ScopeCaseWorkingRead {
					hasScope = true
					break
				}
			}
			if !hasScope {
				return nil, &CaseError{Status: http.StatusForbidden, Code: "CASE_FORBIDDEN_WORKING_SCOPE",
					Message: "凭证缺少 case:working-read scope", Hint: "重签凭证获得该 scope，或读取已发布视图"}
			}
		}
		return CaseGraph(ctx, svcCtx, &types.CaseGraphReq{ID: req.ID})
	case "published":
		version := req.Version
		if version == 0 {
			if set.HeadVersion == 0 {
				return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_SET_UNPUBLISHED",
					Message: "集合尚未发布", Hint: "创建者可用 view=working 读回草稿内容"}
			}
			version = set.HeadVersion
		}
		return CaseGraph(ctx, svcCtx, &types.CaseGraphReq{ID: req.ID, Version: version})
	default:
		return nil, caseInvalidParam("view 非法", "", "published", "working")
	}
}

// CaseAgentWriteRequestGet 写请求状态（本人请求）。
func CaseAgentWriteRequestGet(ctx context.Context, svcCtx *svc.ServiceContext, requestID string) (*types.AgentCaseWriteRequestResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	var row repo.CaseMcpRequestRow
	err := svcCtx.DefaultDB.WithContext(ctx).Where("request_id = ?", requestID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, caseNotFound()
	}
	if err != nil {
		return nil, caseSetErr(err)
	}
	var caller struct {
		UserID string `json:"user_id"`
	}
	_ = json.Unmarshal(row.Caller, &caller)
	if caller.UserID != uid && !caseIsSystemAdmin(ctx) {
		return nil, caseNotFound() // 本人请求口径：他人请求不可见
	}
	var target struct {
		Tool  string `json:"tool"`
		SetID string `json:"set_id"`
	}
	if json.Unmarshal(row.Target, &target) == nil && target.Tool != "" {
		scoped, cerr := CaseAgentManagementContext(ctx, svcCtx)
		if cerr != nil {
			return nil, cerr
		}
		if cerr := caseReceiptAccessible(scoped, svcCtx, target.Tool, target.SetID); cerr != nil {
			return nil, cerr
		}
	}
	return &types.AgentCaseWriteRequestResp{
		RequestID: row.RequestID, Status: row.Status, Target: row.Target, Result: row.Result,
		CreatedAt: row.CreatedAt.Format(time.RFC3339), UpdatedAt: row.UpdatedAt.Format(time.RFC3339),
	}, nil
}

// CaseAgentFieldRules 能力发现（AC26/§19-14）。
func CaseAgentFieldRules(ctx context.Context, svcCtx *svc.ServiceContext, businessID string) (*types.AgentCaseFieldRulesResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	caps := CaseAgentCapabilities(ctx, svcCtx, uid)
	inPilot := false
	for _, id := range caps.AvailableBusinessIDs {
		if id == businessID {
			inPilot = true
			break
		}
	}
	if !inPilot {
		return nil, caseBusinessNotEnabled(businessID, caps.AvailableBusinessIDs)
	}
	var fieldRows []repo.CaseFieldDefRow
	if err := svcCtx.DefaultDB.WithContext(ctx).
		Where("business_id = ? and deleted_at is null", businessID).Order("field_key").Find(&fieldRows).Error; err != nil {
		return nil, caseSetErr(err)
	}
	var tagRows []repo.CaseTagRow
	if err := svcCtx.DefaultDB.WithContext(ctx).
		Where("business_id = ? and deleted_at is null and status = 'ACTIVE'", businessID).
		Order("name").Find(&tagRows).Error; err != nil {
		return nil, caseSetErr(err)
	}
	resp := &types.AgentCaseFieldRulesResp{
		BusinessID:       businessID,
		UnknownTagPolicy: loadCaseTagPolicy(ctx, svcCtx.DefaultDB, businessID),
		Template:         map[string]string{},
		MaxCases:         CaseSetMaxCases,
	}
	for i := range fieldRows {
		item := toCaseFieldDefItem(&fieldRows[i])
		resp.Fields = append(resp.Fields, item)
		if item.FillGuide != "" {
			resp.Template[item.FieldKey] = item.FillGuide
		}
	}
	for i := range tagRows {
		resp.Tags = append(resp.Tags, toCaseTagItem(&tagRows[i]))
	}
	return resp, nil
}
