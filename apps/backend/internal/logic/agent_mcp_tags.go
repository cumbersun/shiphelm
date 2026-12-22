package logic

import (
	"errors"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/types"
)

// 标签的增量写入在需求 / Bug / 项目上是**同一件事**：同一张 tags 表、同一套按名字解析、
// 人工接口同样是「整体替换」。本文件是这三处唯一的实现，各自只提供「怎么读现有标签」
// 与「怎么写回去」两个绑定。
//
// 为什么不在三处各写一份：2026-09-21 的审查发现 Bug / 项目打标签缺失时，需求侧已经
// 把坑踩过一遍（整体替换会吃掉平台自动打的标签、同名大小写会被悄悄改写、
// 同一标签既加又删结果取决于遍历顺序）。复制三份就等于把同样的坑再埋两次。

// agentTagReader 读对象当前挂着的标签名。
type agentTagReader func() ([]string, error)

// agentTagWriter 把完整的标签名列表整体写回，返回写回后的标签。
// 实现一律复用人工接口（PutRequirementTags / PutBugTags / PutProjectTags），
// 不在 agent 层另起一套名字解析与业务线受限校验，否则两条路的规则迟早会漂。
type agentTagWriter func(names []string) ([]types.Tag, error)

// applyAgentTagChanges 是「读 → 合并 → 整体写回」三步的唯一实现。
// 返回：写回后的标签、改动前的标签名（供 change_records 用）。
func applyAgentTagChanges(
	changes []types.AgentTagChange,
	read agentTagReader,
	write agentTagWriter,
) ([]types.Tag, []string, error) {
	beforeNames, err := read()
	if err != nil {
		return nil, nil, err
	}
	tags, err := write(mergeAgentTagNames(beforeNames, changes))
	if err != nil {
		return nil, nil, err
	}
	return tags, beforeNames, nil
}

// validateAgentTagChanges 是三处共用的入参校验。nil 表示本次不动标签，直接放行。
func validateAgentTagChanges(changes *[]types.AgentTagChange) error {
	if changes == nil {
		return nil
	}
	if len(*changes) == 0 || len(*changes) > 50 {
		return fmt.Errorf("%w: tag_changes must contain between 1 and 50 items", ErrAgentValidation)
	}
	seen := make(map[string]string, len(*changes))
	for index, change := range *changes {
		if change.Operation != "add" && change.Operation != "remove" {
			return fmt.Errorf("%w: tag_changes[%d].operation must be add or remove", ErrAgentValidation, index)
		}
		name := strings.TrimSpace(change.Name)
		if name == "" {
			return fmt.Errorf("%w: tag_changes[%d].name is required", ErrAgentValidation, index)
		}
		// 同一个标签既要加又要去，结果取决于遍历顺序——与其让它静默产生一个
		// 谁也说不清的结果，不如直接拒绝，让模型把意图说清楚。
		key := strings.ToLower(name)
		if prev, ok := seen[key]; ok && prev != change.Operation {
			return fmt.Errorf("%w: tag_changes[%d] has conflicting operations for tag %q", ErrAgentValidation, index, name)
		}
		seen[key] = change.Operation
	}
	return nil
}

// mergeAgentTagNames 把增量合到当前标签名集合上，返回写回用的完整列表。
//
// 三条约定，都是为了不让模型的疏忽变成数据损失：
//  1. **没提到的标签原样保留**——包括平台自动打的那些；
//  2. 标签名大小写不敏感地去重，但保留第一次出现的原始写法，
//     不把用户建的 "SP26" 悄悄改写成 "sp26"；
//  3. remove 不存在的标签是空操作，不报错（模型常常"确保去掉"）。
func mergeAgentTagNames(currentNames []string, changes []types.AgentTagChange) []string {
	order := make([]string, 0, len(currentNames)+len(changes))
	index := make(map[string]int, len(currentNames)+len(changes))
	addName := func(name string) {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" {
			return
		}
		key := strings.ToLower(trimmed)
		if _, ok := index[key]; ok {
			return
		}
		index[key] = len(order)
		order = append(order, trimmed)
	}
	for _, name := range currentNames {
		addName(name)
	}

	removed := make(map[string]bool, len(changes))
	for _, change := range changes {
		key := strings.ToLower(strings.TrimSpace(change.Name))
		if key == "" {
			continue
		}
		if change.Operation == "remove" {
			removed[key] = true
			continue
		}
		addName(change.Name)
	}

	names := make([]string, 0, len(order))
	for _, name := range order {
		if removed[strings.ToLower(name)] {
			continue
		}
		names = append(names, name)
	}
	return names
}

// agentTagsOf 把内部 Tag 收敛成 MCP 对外形状（name/code/kind）。
// 与 AgentRequirementContextResponse.Tags 同构——读写两侧形状不一致会让模型
// 以为是两种东西。
func agentTagsOf(tags []types.Tag) []types.AgentRequirementTag {
	out := make([]types.AgentRequirementTag, 0, len(tags))
	for _, tag := range tags {
		out = append(out, types.AgentRequirementTag{Name: tag.Name, Code: tag.Code, Kind: tag.Kind})
	}
	return out
}

func tagNamesOf(tags []types.Tag) []string {
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		out = append(out, tag.Name)
	}
	return out
}

// applyAgentRequirementTagChanges 是通用标签增量的需求侧绑定——读、合并、整体写回
// 三步都在 applyAgentTagChanges 里，这里只提供"怎么读需求的标签""怎么写回去"。
//
// 之所以要先读再合并，而不是把模型给的名字当成最终集合：需求上除了人打的标签，
// 还有系统按协作规则自动打的（requirement_tag_logic.go 的 preserveConfirmedCollaborationTags）。
// Agent 看不到也不该关心它们，一旦做成整体替换，模型没回传就等于删掉——
// 与 node.assign「整体替换顶掉原有成员」是同一个坑，这里从入参形状上就堵死。
func (l *AgentMCPLogic) applyAgentRequirementTagChanges(
	requirementID string,
	changes []types.AgentTagChange,
) ([]types.Tag, []string, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementTagRepo == nil {
		return nil, nil, errors.New("database not configured")
	}
	return applyAgentTagChanges(
		changes,
		func() ([]string, error) {
			current, err := l.svcCtx.RequirementTagRepo.ListByRequirementID(l.ctx, requirementID)
			if err != nil {
				return nil, err
			}
			names := make([]string, 0, len(current))
			for _, row := range current {
				names = append(names, row.Name)
			}
			return names, nil
		},
		// 复用人工接口那条逻辑：它负责按空间把名字解析成标签、校验业务线受限标签，
		// 不要在这里另起一套解析，否则两条路的校验迟早会漂。
		func(names []string) ([]types.Tag, error) {
			response, err := NewTagLogic(l.ctx, l.svcCtx).PutRequirementTags(requirementID, names)
			if err != nil {
				return nil, err
			}
			if response == nil {
				return []types.Tag{}, nil
			}
			return response.Tags, nil
		},
	)
}

// applyAgentBugTagChanges 是 Bug 侧绑定。空间取 Bug 自己的 space_id，
// 由人工接口 PutBugTags 内部解析（bugs.space_id 是后加字段，存量行可能为空，
// 那种情况人工路径也一样打不了标签——不在 agent 层另造一套兜底）。
func (l *AgentMCPLogic) applyAgentBugTagChanges(
	bugID string,
	changes []types.AgentTagChange,
) ([]types.Tag, []string, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.BugTagRepo == nil {
		return nil, nil, errors.New("database not configured")
	}
	return applyAgentTagChanges(
		changes,
		func() ([]string, error) {
			current, err := l.svcCtx.BugTagRepo.ListByBugID(l.ctx, bugID)
			if err != nil {
				return nil, err
			}
			names := make([]string, 0, len(current))
			for _, row := range current {
				names = append(names, row.Name)
			}
			return names, nil
		},
		func(names []string) ([]types.Tag, error) {
			response, err := NewTagLogic(l.ctx, l.svcCtx).PutBugTags(bugID, types.PutBugTagsRequest{Names: names})
			if err != nil {
				return nil, err
			}
			if response == nil {
				return []types.Tag{}, nil
			}
			return response.Tags, nil
		},
	)
}

// applyAgentProjectTagChanges 是项目侧绑定。
func (l *AgentMCPLogic) applyAgentProjectTagChanges(
	projectID string,
	changes []types.AgentTagChange,
) ([]types.Tag, []string, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.ProjectTagRepo == nil {
		return nil, nil, errors.New("database not configured")
	}
	return applyAgentTagChanges(
		changes,
		func() ([]string, error) {
			current, err := l.svcCtx.ProjectTagRepo.ListByProjectID(l.ctx, projectID)
			if err != nil {
				return nil, err
			}
			names := make([]string, 0, len(current))
			for _, row := range current {
				names = append(names, row.Name)
			}
			return names, nil
		},
		func(names []string) ([]types.Tag, error) {
			response, err := NewTagLogic(l.ctx, l.svcCtx).PutProjectTags(projectID, names)
			if err != nil {
				return nil, err
			}
			if response == nil {
				return []types.Tag{}, nil
			}
			return response.Tags, nil
		},
	)
}
