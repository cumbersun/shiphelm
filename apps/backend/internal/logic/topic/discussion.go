package topic

import (
	"context"

	mtopic "gateai_aicp/apps/backend/internal/model/topic"
)

// 自由讨论（free-discussion）模式的反应预算默认值：后端是唯一权威，防止 @ 提及无止境来回。
const (
	maxReactiveTurns     = 6 // 单轮放行的反应 turn 总数硬上限
	maxReactionDepth     = 3 // 反应链深度（裁决波数）上限
	maxReactionsPerAgent = 2 // 单个角色每轮被再次触发的次数上限
)

// reactionCandidate 一个待裁决的 @ 触发：某发言（sourceID，发言者 sourceAgent/sourceName）里 @ 了 target。
type reactionCandidate struct {
	target      string // 被 @ 的成员 agentId
	sourceID    string // 触发它的消息 id
	sourceAgent string // 发言者 agentId（用于反应 turn 的 DependsOn）
	sourceName  string // 发言者显示名（用于反应 turn 的 reason/task）
}

// selectReactiveTargets 是反应预算的纯决策核心（无 I/O，便于单测）：在预算内挑出本波应放行的反应目标，
// 并返回更新后的预算状态（计数已递增）。规则：总数 ≤ maxReactiveTurns、深度 ≤ depthCap、单角色 ≤ maxReactionsPerAgent，
// 同一 (target, sourceID) 去重，同一波对同一 target 去重，不触发发言者自己。
func selectReactiveTargets(cands []reactionCandidate, st mtopic.DiscussionState, depthCap int) ([]reactionCandidate, mtopic.DiscussionState) {
	// 克隆 map/slice，避免改动调用方持有的 round.Discussion 引用。
	rb := make(map[string]int, len(st.ReactionsByAgent))
	for k, v := range st.ReactionsByAgent {
		rb[k] = v
	}
	st.ReactionsByAgent = rb
	st.TriggeredKeys = append([]string(nil), st.TriggeredKeys...)

	// 整体触顶（总数 / 深度）→ 收敛。
	if st.ReactiveTurnsUsed >= maxReactiveTurns || st.Depth >= depthCap {
		return nil, st
	}
	triggered := make(map[string]bool, len(st.TriggeredKeys))
	for _, k := range st.TriggeredKeys {
		triggered[k] = true
	}
	pickedThisWave := map[string]bool{}
	var picked []reactionCandidate
	for _, c := range cands {
		if st.ReactiveTurnsUsed+len(picked) >= maxReactiveTurns {
			break // 总预算触顶
		}
		if c.target == "" || c.target == c.sourceAgent || pickedThisWave[c.target] {
			continue // 不触发自己、同波不重复
		}
		key := c.target + "|" + c.sourceID
		if triggered[key] {
			continue // 同一提及不重复触发
		}
		if st.ReactionsByAgent[c.target] >= maxReactionsPerAgent {
			continue // 单角色触顶
		}
		picked = append(picked, c)
		pickedThisWave[c.target] = true
		triggered[key] = true
		st.TriggeredKeys = append(st.TriggeredKeys, key)
		st.ReactionsByAgent[c.target]++
	}
	if len(picked) > 0 {
		st.ReactiveTurnsUsed += len(picked)
		st.Depth++ // 本次裁决产出一波 → 深度 +1
	}
	return picked, st
}

// NextTurnsInput free-discussion 反应裁决入参：sourceMessageIds 为上一波刚产出的 agent 消息。
type NextTurnsInput struct {
	TopicID          string   `json:"topicId"`
	SourceMessageIDs []string `json:"sourceMessageIds"`
}

// NextTurns 是 free-discussion 模式的「反应裁决点」（方案 B：后端为预算与是否继续的唯一权威）。
// 读上一波 agent 发言正文 → 解析其中 @ 的其他成员 → 去重 + 预算放行 → 返回下一批反应 TurnSpec，
// 同时把预算计数持久化到 round 上、并广播 discussion.turns 让 UI 增量追加。返回空表示讨论收敛。
func (s *Service) NextTurns(ctx context.Context, userID, roundID string, in NextTurnsInput) ([]TurnSpec, error) {
	thread, room, err := s.getThreadFor(ctx, userID, in.TopicID)
	if err != nil {
		return nil, err
	}
	round, err := s.svc.TopicRoundRepo.Get(ctx, roundID)
	if err != nil {
		return nil, err
	}
	// 防御：仅 free-discussion 且 round 仍在运行时裁决；其余一律收敛（防绕过 / 防陈旧）。
	if round.TopicID != in.TopicID || round.Mode != "free-discussion" || round.Status != mtopic.RoundRunning {
		return nil, nil
	}
	if len(in.SourceMessageIDs) == 0 {
		return nil, nil
	}

	// 枚举候选：上一波每条 agent 发言里 @ 的其他成员（任意成员 @ 都触发，按显示名匹配）。
	var cands []reactionCandidate
	for _, sid := range in.SourceMessageIDs {
		src, e := s.svc.TopicMessageRepo.Get(ctx, sid)
		if e != nil || src.Role != mtopic.RoleAgent || src.Content == "" {
			continue
		}
		for _, target := range extractMentions(src.Content, room.Members, nil) {
			cands = append(cands, reactionCandidate{
				target: target, sourceID: sid, sourceAgent: src.AgentID, sourceName: src.AgentDisplayName,
			})
		}
	}

	// 预算裁决（深度上限可被房间 Orchestrator.MaxRoundsPerTurn 覆盖）。
	st0 := mtopic.DiscussionState{}
	if round.Discussion != nil {
		st0 = *round.Discussion
	}
	depthCap := maxReactionDepth
	if room.Orchestrator != nil && room.Orchestrator.MaxRoundsPerTurn > 0 {
		depthCap = room.Orchestrator.MaxRoundsPerTurn
	}
	picked, newState := selectReactiveTargets(cands, st0, depthCap)
	if len(picked) == 0 {
		return nil, nil // 自然收敛 / 触顶
	}

	// 会话级上下文（与 buildPlan 一致）：注入工作纪要，让反应角色基于已达成共识承接。
	provider := thread.Provider
	if provider == "" {
		provider = "claude"
	}
	var parentPtr *string
	if round.ParentMessageID != "" {
		p := round.ParentMessageID
		parentPtr = &p
	}
	recent := s.recentConversation(ctx, in.TopicID, parentPtr)
	var ctxPrefix []ConvMsg
	if wl := s.topicWorklogContent(ctx, in.TopicID); wl != "" {
		ctxPrefix = append(ctxPrefix, ConvMsg{Role: "user", Content: "[本会话当前工作纪要 · 请基于已达成的决策继续，不要推翻共识]\n\n" + truncate(wl)})
	}
	memberByID := func(id string) (mtopic.RoomMember, bool) {
		for _, m := range room.Members {
			if m.AgentID == id {
				return m, true
			}
		}
		return mtopic.RoomMember{}, false
	}

	turns := make([]TurnSpec, 0, len(picked))
	for _, c := range picked {
		m, ok := memberByID(c.target)
		if !ok {
			continue
		}
		turn := s.buildMemberTurn(ctx, room, m, "被 "+c.sourceName+" @", memberTurnOpts{
			provider:       provider,
			recent:         recent,
			ctxPrefix:      ctxPrefix,
			summary:        thread.Summary,
			freeDiscussion: true,
		})
		// Task 经前端 withAssignment 注入 systemPrompt（refresh 后仍生效）；DependsOn 让前端把发言者产出显式喂给它。
		turn.Task = "回应 " + c.sourceName + " 在发言里 @ 你的部分"
		turn.DependsOn = []string{c.sourceAgent}
		turns = append(turns, turn)
	}
	if len(turns) == 0 {
		return nil, nil
	}

	// 持久化预算计数。
	_ = s.svc.TopicRoundRepo.UpdateDiscussion(ctx, roundID, newState)

	// 广播增量反应 turn，让所有订阅者（含非驱动观察端）的编排卡追加显示。
	out := make([]map[string]any, 0, len(turns))
	for _, t := range turns {
		out = append(out, map[string]any{
			"agentId": t.AgentID, "displayName": t.AgentDisplayName,
			"reason": t.Reason, "task": t.Task, "dependsOn": t.DependsOn, "reactive": true,
		})
	}
	s.emit(in.TopicID, map[string]any{
		"type": "discussion.turns", "topicId": in.TopicID, "roundId": roundID,
		"turns": out, "at": nowMs(),
	})

	return turns, nil
}
