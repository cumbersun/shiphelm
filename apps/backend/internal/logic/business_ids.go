package logic

import (
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
)

func normalizeBusinessIDs(primaryBusinessID string, businessIDs []string) []string {
	seen := make(map[string]struct{}, len(businessIDs)+1)
	out := make([]string, 0, len(businessIDs)+1)
	for _, raw := range businessIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if len(out) == 0 {
		if id := strings.TrimSpace(primaryBusinessID); id != "" {
			out = append(out, id)
		}
	}
	return out
}

// normalizeRequirementCollaborationBusinessIDs 规范化需求的协作业务线集合：
// - 允许任意发起业务线显式参与协作，与业务线名称和具体 ID 无关；
// - 只处理协作业务线输入本身，不再把发起业务线回填进集合；
// - 仍然过滤主导业务线，保证协作集合语义单一；
// - 去空、去重，维持稳定写入顺序。
func normalizeRequirementCollaborationBusinessIDs(rawBusinessIDs []string, leadBusinessID string) []string {
	normalized := normalizeBusinessIDs("", rawBusinessIDs)
	leadBusinessID = strings.TrimSpace(leadBusinessID)
	if leadBusinessID == "" {
		return normalized
	}
	filtered := make([]string, 0, len(normalized))
	for _, id := range normalized {
		if id == leadBusinessID {
			continue
		}
		filtered = append(filtered, id)
	}
	return filtered
}

func validateRequirementCollaborationBusinessIDs(rawBusinessIDs []string, leadBusinessID string) error {
	leadBusinessID = strings.TrimSpace(leadBusinessID)
	if leadBusinessID == "" {
		return nil
	}
	for _, id := range normalizeBusinessIDs("", rawBusinessIDs) {
		if id == leadBusinessID {
			return fmt.Errorf("协作业务线不能包含主导业务线，请移除后重试")
		}
	}
	return nil
}

func firstBusinessID(primaryBusinessID string, businessIDs []string) string {
	if id := strings.TrimSpace(primaryBusinessID); id != "" {
		return id
	}
	normalized := normalizeBusinessIDs("", businessIDs)
	if len(normalized) == 0 {
		return ""
	}
	return normalized[0]
}

func mergeRequirementBusinessLinePatchLinks(
	existingBusinessIDs []string,
	oldBusinessID string,
	oldLeadBusinessID string,
	newBusinessID string,
	newLeadBusinessID string,
	patchedCollaborationBusinessIDs *[]string,
) []string {
	_ = strings.TrimSpace(oldBusinessID)
	oldLeadBusinessID = strings.TrimSpace(oldLeadBusinessID)
	_ = strings.TrimSpace(newBusinessID)
	newLeadBusinessID = strings.TrimSpace(newLeadBusinessID)

	existing := normalizeBusinessIDs("", existingBusinessIDs)
	// requirement_business 现口径只维护“协作业务线”，
	// 发起业务线不再回填；主导业务线继续排除在协作集合之外。
	collaborationBusinessIDs := normalizeRequirementCollaborationBusinessIDs(existing, oldLeadBusinessID)
	if patchedCollaborationBusinessIDs != nil {
		collaborationBusinessIDs = normalizeRequirementCollaborationBusinessIDs(*patchedCollaborationBusinessIDs, newLeadBusinessID)
	} else {
		collaborationBusinessIDs = normalizeRequirementCollaborationBusinessIDs(collaborationBusinessIDs, newLeadBusinessID)
	}

	seen := make(map[string]struct{}, len(existing)+1)
	merged := make([]string, 0, len(collaborationBusinessIDs))
	appendID := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		merged = append(merged, id)
	}

	for _, id := range collaborationBusinessIDs {
		appendID(id)
	}
	return merged
}

func (l *LifecycleAPILogic) validateBusinessIDsSelectable(businessIDs []string) error {
	for _, businessID := range normalizeBusinessIDs("", businessIDs) {
		if err := l.ValidateBusinessSelectable(businessID); err != nil {
			return err
		}
	}
	return nil
}

func (l *LifecycleAPILogic) validateBusinessIDsAuthorized(businessIDs []string) error {
	scope, hasScope := ctxkey.GetListScope(l.ctx)
	if !hasScope {
		return nil
	}
	allowed := make(map[string]struct{}, len(scope.BusinessIDs))
	for _, id := range scope.BusinessIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			allowed[id] = struct{}{}
		}
	}
	normalized := normalizeBusinessIDs("", businessIDs)
	if len(normalized) == 0 {
		return nil
	}
	// 至少有一个业务线在权限范围内即可放行
	for _, businessID := range normalized {
		if _, ok := allowed[businessID]; ok {
			return nil
		}
	}
	return fmt.Errorf("至少需要选择一个您有权限的业务线")
}

// validateBusinessIDsForWrite 已移除：它将 Selectable（UX 约束）和 Authorized（安全校验）
// 强行绑定，导致 patch 操作对未变更的 businessIDs 做了不该做的选择规则校验。
// 现在两个关注点各自独立调用：
//   - validateBusinessIDsAuthorized：安全层，写操作前调用
//   - validateBusinessIDsSelectable：仅在用户主动选择业务线时调用（如创建项目/需求时显式传入的 ID）
