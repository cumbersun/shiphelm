package topic

import (
	"context"
	"strings"

	mtopic "gateai_aicp/apps/backend/internal/model/topic"

	"github.com/zeromicro/go-zero/core/logx"
)

// nodeStatusToLifecycle 将需求节点的原始状态归一为前端卡片生命周期状态。
// 与 logic.requirementNodeStatusToLifecycle 保持一致：active/done/skipped 原样，其余视为 pending。
func nodeStatusToLifecycle(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "active":
		return "active"
	case "done":
		return "done"
	case "skipped":
		return "skipped"
	default:
		return "pending"
	}
}

// buildRequirementProgress 由一组节点状态聚合出需求工作站的进度。无节点时返回 nil。
func buildRequirementProgress(statuses []string) *mtopic.RequirementProgress {
	if len(statuses) == 0 {
		return nil
	}
	p := &mtopic.RequirementProgress{}
	for _, st := range statuses {
		switch nodeStatusToLifecycle(st) {
		case "done":
			p.Done++
		case "active":
			p.Active++
		case "skipped":
			p.Skipped++
		default:
			p.Pending++
		}
		p.Total++
	}
	switch {
	case p.Done+p.Skipped >= p.Total:
		p.Status = "completed"
	case p.Done > 0 || p.Active > 0:
		p.Status = "in_progress"
	default:
		p.Status = "pending"
	}
	return p
}

// enrichRequirementProgress 为「需求工作站」房间(originRequirementId 非空)填充节点聚合进度。
// 批量按 requirementId 拉取节点，best-effort：出错只记录日志，不影响房间列表返回。
func (s *Service) enrichRequirementProgress(ctx context.Context, rooms []mtopic.Room) {
	reqIDs := make([]string, 0)
	seen := make(map[string]bool)
	for i := range rooms {
		rid := rooms[i].OriginRequirementID
		if rid != "" && !seen[rid] {
			seen[rid] = true
			reqIDs = append(reqIDs, rid)
		}
	}
	if len(reqIDs) == 0 {
		return
	}
	nodes, err := s.svc.RequirementNodesModel.FindByRequirements(ctx, reqIDs)
	if err != nil {
		logx.WithContext(ctx).Errorf("topic: load requirement nodes for room progress failed: %v", err)
		return
	}
	statusesByReq := make(map[string][]string, len(reqIDs))
	for _, n := range nodes {
		statusesByReq[n.RequirementId] = append(statusesByReq[n.RequirementId], n.Status)
	}
	for i := range rooms {
		rid := rooms[i].OriginRequirementID
		if rid == "" {
			continue
		}
		if prog := buildRequirementProgress(statusesByReq[rid]); prog != nil {
			rooms[i].RequirementProgress = prog
		}
	}
}

// enrichThreadLiveStatus 为需求派生会话填充对应节点的实时状态(liveCardStatus)。
// 同一房间内的会话共享一个 requirementId，只需一次查询。best-effort。
func (s *Service) enrichThreadLiveStatus(ctx context.Context, requirementID string, threads []mtopic.Thread) {
	if requirementID == "" {
		return
	}
	hasNode := false
	for i := range threads {
		if threads[i].Origin != nil && threads[i].Origin.NodeID != "" {
			hasNode = true
			break
		}
	}
	if !hasNode {
		return
	}
	nodes, err := s.svc.RequirementNodesModel.FindByRequirements(ctx, []string{requirementID})
	if err != nil {
		logx.WithContext(ctx).Errorf("topic: load requirement nodes for thread status failed: %v", err)
		return
	}
	// origin.nodeId 因入口不同可能是节点 UUID(node.Id) 或节点编码(node.NodeCode)：两者都建索引。
	statusByNode := make(map[string]string, len(nodes)*2)
	for _, n := range nodes {
		lc := nodeStatusToLifecycle(n.Status)
		statusByNode[n.Id] = lc
		if n.NodeCode != "" {
			statusByNode[n.NodeCode] = lc
		}
	}
	for i := range threads {
		o := threads[i].Origin
		if o == nil || o.NodeID == "" {
			continue
		}
		if st, ok := statusByNode[o.NodeID]; ok {
			threads[i].LiveCardStatus = st
		}
	}
}
