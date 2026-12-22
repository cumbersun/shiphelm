package logic

import "fmt"

// 读空间守卫与 Bug 写路径分开：沿用 P1a 的授权检查，不改变建单默认空间。
func (l *AgentMCPLogic) resolveAgentBugSearchSpace() (string, []string, error) {
	spaceID := pipedSpaceIDForRead(l.ctx)
	if spaceID == "" {
		// Lark 等无显式空间的入口保留当前用户全部可见范围。
		return "", nil, nil
	}
	if l.svcCtx == nil || l.svcCtx.BusinessScopeRepo == nil {
		return "", nil, fmt.Errorf("bug space lookup unavailable")
	}
	ids, err := l.svcCtx.BusinessScopeRepo.GetBusinessIDsBySpaceIDs(l.ctx, []string{spaceID})
	if err != nil {
		return "", nil, err
	}
	return spaceID, append([]string{}, ids...), nil
}
