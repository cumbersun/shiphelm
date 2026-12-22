package permission

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/pkg/agentmcp"
)

// 用例域权限键（§4.1 种子；键之间无蕴含，种子脚本保证 EDIT 等授予时必含 VIEW）。
const (
	caseKeyView              = "CASE_VIEW"
	caseKeyEdit              = "CASE_EDIT"
	caseKeyImport            = "CASE_IMPORT"
	caseKeyReviewInitiate    = "CASE_REVIEW_INITIATE"
	caseKeyReviewParticipate = "CASE_REVIEW_PARTICIPATE"
	caseKeyReviewClose       = "CASE_REVIEW_CLOSE"
	caseKeyTransfer          = "CASE_TRANSFER"
	caseKeyProposalDecide    = "CASE_PROPOSAL_DECIDE"
	caseKeyConfig            = "CASE_CONFIG"
)

// caseMemberDefaultKeys 业务线成员默认持有的用例权限键（2026-11-23 决议）：有授权业务线即视为持有，
// 不必经权限组授予。配置（CASE_CONFIG）、提案裁决（CASE_PROPOSAL_DECIDE）仍须权限组显式授予；
// 跨业务线转化 / 迁移归属的路由本就接受 CASE_EDIT（双侧业务线授权在 logic 层校验），不另设门槛。
// 系统管理员、空间管理员在权限链前段已放行，不受此限。
var caseMemberDefaultKeys = map[string]bool{
	caseKeyView:              true,
	caseKeyEdit:              true,
	caseKeyImport:            true,
	caseKeyReviewInitiate:    true,
	caseKeyReviewParticipate: true,
	caseKeyReviewClose:       true,
}

// caseRequiredPermissionKeys 返回用例域路由所需权限键（任一命中即过）；
// 非用例域路由返回 nil。/api/agent/case-* 走 agentmcp 映射表，不在此处理。
// unblock（平台管理员专属，#91）刻意不返回键：系统管理员经 RoleValidator 直通，
// 其余用户落到精确路径权限项（无种子）而被拒绝。
func caseRequiredPermissionKeys(method, apiPath string) []string {
	if !strings.HasPrefix(apiPath, "/api/case") {
		return nil
	}
	parts := strings.Split(strings.Trim(apiPath, "/"), "/")
	// parts[0]="api", parts[1]=集合名（case-sets 等）
	if len(parts) < 2 {
		return nil
	}
	group := parts[1]
	action := ""
	if len(parts) >= 4 {
		action = parts[len(parts)-1]
	}

	if group == "case-sets" && action == "unblock" && method == http.MethodPost {
		return nil // 平台管理员专属：见函数注释
	}

	if method == http.MethodGet {
		return []string{caseKeyView}
	}

	switch group {
	case "case-imports":
		return []string{caseKeyImport}
	case "case-docs":
		// md 真源集合（§21）：集合级 POST=推送/导入，持 IMPORT；download-markdown 为 GET 已在上面落 VIEW；其余写路由持 EDIT。
		if len(parts) == 2 && method == http.MethodPost {
			return []string{caseKeyImport}
		}
		return []string{caseKeyEdit}
	case "case-converts":
		// preview/commit 共用：副本转化持 EDIT；迁移归属/跨业务线持 TRANSFER（对象级双侧授权在 logic）。
		return []string{caseKeyEdit, caseKeyTransfer}
	case "case-proposals":
		return []string{caseKeyProposalDecide}
	case "case-reviews":
		if len(parts) == 2 && method == http.MethodPost {
			return []string{caseKeyReviewInitiate}
		}
		switch action {
		case "comments", "marks", "done":
			return []string{caseKeyReviewParticipate}
		case "withdraw":
			return []string{caseKeyReviewInitiate}
		case "close":
			return []string{caseKeyReviewClose}
		case "participants":
			return []string{caseKeyReviewClose}
		default:
			if parts[len(parts)-2] == "participants" { // participants/:userId/done 已被 action=done 捕获；这里兜底 PATCH participants
				return []string{caseKeyReviewClose}
			}
			return []string{caseKeyReviewParticipate}
		}
	case "case-tags", "case-field-defs", "case-business-settings":
		return []string{caseKeyConfig}
	case "case-sets":
		if action == "exports" && method == http.MethodPost {
			// 导出是读取物化：持 VIEW 即可发起；working 范围门禁在 logic。
			return []string{caseKeyView}
		}
		if action == "review" && method == http.MethodPost {
			// md 集合评审结论（2026-11-25 决议）：能看到集合就能给，logic 记下谁点的。
			return []string{caseKeyView}
		}
		return []string{caseKeyEdit}
	default: // cases、case-groups、case-modules、case-sync 等其余写路由
		return []string{caseKeyEdit}
	}
}

// caseMemberDefaultAllows 用例域路由（含 /api/agent/case-*）在权限组未授予时的兜底：用户有授权业务线即按
// caseMemberDefaultKeys 判定（所需键任一命中即过），并记为持 VIEW，被拒时回 403 而非 404。
// 业务线范围与对象级条件仍由 CaseAccessMiddleware 与 logic 层校验；非用例域路由直接返回 false。
func (v *APIPermissionValidator) caseMemberDefaultAllows(
	ctx context.Context, userID, apiPath, httpMethod string, vc *ValidatorContext) (bool, error) {
	keys := caseRequiredPermissionKeys(httpMethod, apiPath)
	if len(keys) == 0 && strings.HasPrefix(apiPath, "/api/agent/case") {
		keys = agentmcp.RequiredPlatformPermissionKeys(httpMethod, apiPath)
	}
	if len(keys) == 0 || v.svcCtx.BusinessScopeRepo == nil {
		return false, nil
	}
	businessIDs, err := v.svcCtx.BusinessScopeRepo.GetBusinessIDsByUserID(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("load authorized businesses for case default access failed: %w", err)
	}
	if len(businessIDs) == 0 {
		return false, nil
	}
	vc.Data["case_has_view"] = true
	for _, key := range keys {
		if caseMemberDefaultKeys[key] {
			return true, nil
		}
	}
	return false, nil
}
