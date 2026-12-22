package topic

import (
	"context"

	mtopic "gateai_aicp/apps/backend/internal/model/topic"
)

// CreateAgentPlaceholderInput 建 agent 占位消息入参。
type CreateAgentPlaceholderInput struct {
	AgentID          string `json:"agentId"`
	AgentDisplayName string `json:"agentDisplayName"`
	SelectionReason  string `json:"selectionReason"`
	ParentMessageID  string `json:"parentMessageId"`
}

// CreateAgentPlaceholder 在编排开始时为某 agent 创建 streaming 占位消息并广播 message.appended。
// 返回 messageId，供前端调用本机 bridge agent-turn 时带上。
func (s *Service) CreateAgentPlaceholder(ctx context.Context, userID, topicID, roundID string, in CreateAgentPlaceholderInput) (string, error) {
	thread, _, err := s.getThreadFor(ctx, userID, topicID)
	if err != nil {
		return "", err
	}
	var parentPtr *string
	if in.ParentMessageID != "" {
		p := in.ParentMessageID
		parentPtr = &p
	}
	msg := mtopic.Message{
		MessageID:        newID("msg"),
		TopicID:          topicID,
		RoomID:           thread.RoomID,
		Role:             mtopic.RoleAgent,
		AgentID:          in.AgentID,
		AgentDisplayName: in.AgentDisplayName,
		SelectionReason:  in.SelectionReason,
		Status:           mtopic.MsgStreaming,
		RoundID:          roundID,
		ParentMessageID:  parentPtr,
	}
	saved, err := s.svc.TopicMessageRepo.Insert(ctx, msg)
	if err != nil {
		return "", err
	}
	appended := map[string]any{
		"type": "message.appended", "topicId": topicID, "messageId": saved.MessageID,
		"role": "agent", "agentId": in.AgentID, "agentDisplayName": in.AgentDisplayName,
		"selectionReason": in.SelectionReason, "content": "", "status": "streaming",
		"roundId": roundID, "at": nowMs(),
	}
	if parentPtr != nil {
		appended["parentMessageId"] = *parentPtr
	}
	s.emit(topicID, appended)
	return saved.MessageID, nil
}

// IngestEvent 一条来自本机 bridge 的 agent-turn 事件（前端透传回灌）。
type IngestEvent struct {
	Type          string  `json:"type"`
	Delta         string  `json:"delta,omitempty"`
	Text          string  `json:"text,omitempty"`
	ToolUseID     string  `json:"toolUseId,omitempty"`
	Name          string  `json:"name,omitempty"`
	Input         any     `json:"input,omitempty"`
	IsError       bool    `json:"isError,omitempty"`
	Preview       string  `json:"preview,omitempty"`
	Content       string  `json:"content,omitempty"`
	Error         string  `json:"error,omitempty"`
	Aborted       bool    `json:"aborted,omitempty"`
	SessionID     string  `json:"sessionId,omitempty"`
	ClaudeSession string  `json:"claudeSessionId,omitempty"`
	CostUSD       float64 `json:"costUSD,omitempty"`
	DurationMs    int64   `json:"durationMs,omitempty"`
	InputTokens   int     `json:"inputTokens,omitempty"`
	OutputTokens  int     `json:"outputTokens,omitempty"`
}

// IngestEvents 持久化一批 bridge 事件并广播对应 SSE。messageId 为该 agent 占位消息。
func (s *Service) IngestEvents(ctx context.Context, userID, topicID, messageID string, events []IngestEvent) error {
	thread, _, err := s.getThreadFor(ctx, userID, topicID)
	if err != nil {
		return err
	}
	for _, ev := range events {
		switch ev.Type {
		case "message.delta":
			if ev.Delta != "" {
				_ = s.svc.TopicMessageRepo.AppendDelta(ctx, messageID, ev.Delta)
				s.emit(topicID, map[string]any{"type": "message.delta", "topicId": topicID, "messageId": messageID, "delta": ev.Delta})
			}
		case "message.thinking_delta":
			s.emit(topicID, map[string]any{"type": "message.thinking_delta", "topicId": topicID, "messageId": messageID, "delta": ev.Delta})
		case "message.tool_use":
			call := mtopic.ToolCallRecord{ToolUseID: ev.ToolUseID, Name: ev.Name, Input: ev.Input}
			_ = s.svc.TopicMessageRepo.AddToolCall(ctx, messageID, call)
			s.emit(topicID, map[string]any{"type": "message.tool_use", "topicId": topicID, "messageId": messageID, "toolUseId": ev.ToolUseID, "name": ev.Name, "input": ev.Input})
		case "message.tool_result":
			_ = s.svc.TopicMessageRepo.PatchToolResult(ctx, messageID, ev.ToolUseID, mtopic.ToolResult{IsError: ev.IsError, Preview: ev.Preview})
			s.emit(topicID, map[string]any{"type": "message.tool_result", "topicId": topicID, "messageId": messageID, "toolUseId": ev.ToolUseID, "isError": ev.IsError, "preview": ev.Preview})
		case "claude_session":
			if ev.ClaudeSession != "" {
				_ = s.svc.TopicMessageRepo.SetClaudeSession(ctx, messageID, ev.ClaudeSession)
			}
		case "message.complete":
			meta := &mtopic.MessageMeta{
				SessionID: ev.SessionID, CostUSD: ev.CostUSD, DurationMs: ev.DurationMs,
				Usage: &mtopic.Usage{Input: ev.InputTokens, Output: ev.OutputTokens},
			}
			// ev.Content = bridge 累计的权威全文：Complete 在其非空时覆盖增量拼接的正文，
			// 自愈 delta 丢帧 / 回灌重试导致的重复或缺字（对齐 Pilot collectedText 对账）。
			_ = s.svc.TopicMessageRepo.Complete(ctx, messageID, ev.Content, meta)
			tokens := ev.InputTokens + ev.OutputTokens
			_ = s.svc.ThreadRepo.IncrementStats(ctx, topicID, 0, ev.CostUSD, tokens)
			full := ev.Content
			if full == "" {
				if m, e := s.svc.TopicMessageRepo.Get(ctx, messageID); e == nil {
					full = m.Content
				}
			}
			s.emit(topicID, map[string]any{"type": "message.complete", "topicId": topicID, "messageId": messageID, "content": full, "meta": meta, "at": nowMs()})
		case "message.failed":
			if ev.Aborted {
				_ = s.svc.TopicMessageRepo.Abort(ctx, messageID)
			} else {
				_ = s.svc.TopicMessageRepo.Fail(ctx, messageID, ev.Error)
			}
			s.emit(topicID, map[string]any{"type": "message.failed", "topicId": topicID, "messageId": messageID, "error": ev.Error, "aborted": ev.Aborted})
		case "heartbeat":
			s.emit(topicID, map[string]any{"type": "heartbeat", "topicId": topicID, "messageId": messageID})
		}
	}
	_ = thread
	return nil
}

// PlanTurnSummary 前端在本机 bridge 选角后回传的最终发言者（含理由 + 多 agent 协作的 task/dependsOn），用于广播 orchestrator.plan。
type PlanTurnSummary struct {
	AgentID     string   `json:"agentId"`
	DisplayName string   `json:"displayName"`
	Reason      string   `json:"reason,omitempty"`
	Task        string   `json:"task,omitempty"`
	DependsOn   []string `json:"dependsOn,omitempty"`
}

type PauseRoundInput struct {
	TopicID          string         `json:"topicId"`
	WaitingMessageID string         `json:"waitingMessageId"`
	WaitingAgentID   string         `json:"waitingAgentId"`
	Choices          map[string]any `json:"choices"`
	RemainingTurns   []TurnSpec     `json:"remainingTurns"`
}

// PublishPlan 广播本轮最终编排结果（Mode A：选角在本机 bridge 完成，前端回传后云端 SSE 广播给所有订阅者）。
func (s *Service) PublishPlan(ctx context.Context, userID, topicID, roundID string, parallel bool, turns []PlanTurnSummary) error {
	if _, _, err := s.getThreadFor(ctx, userID, topicID); err != nil {
		return err
	}
	out := make([]map[string]any, 0, len(turns))
	for _, t := range turns {
		out = append(out, map[string]any{"agentId": t.AgentID, "displayName": t.DisplayName, "reason": t.Reason, "task": t.Task, "dependsOn": t.DependsOn})
	}
	s.emit(topicID, map[string]any{
		"type": "orchestrator.plan", "topicId": topicID, "roundId": roundID,
		"parallel": parallel, "turns": out, "at": nowMs(),
	})
	return nil
}

// CompleteRound 一轮编排结束广播。
func (s *Service) CompleteRound(ctx context.Context, userID, topicID, roundID string) error {
	if _, _, err := s.getThreadFor(ctx, userID, topicID); err != nil {
		return err
	}
	_ = s.svc.TopicRoundRepo.Complete(ctx, roundID)
	s.emit(topicID, map[string]any{"type": "round.complete", "topicId": topicID, "roundId": roundID, "at": nowMs()})
	return nil
}

func (s *Service) PauseRoundForChoice(ctx context.Context, userID, roundID string, in PauseRoundInput) error {
	if _, _, err := s.getThreadFor(ctx, userID, in.TopicID); err != nil {
		return err
	}
	remaining := make([]any, 0, len(in.RemainingTurns))
	for _, t := range in.RemainingTurns {
		remaining = append(remaining, t)
	}
	if err := s.svc.TopicRoundRepo.SetWaiting(ctx, roundID, in.WaitingMessageID, in.WaitingAgentID, in.Choices, remaining); err != nil {
		return err
	}
	s.emit(in.TopicID, map[string]any{
		"type": "round.paused", "topicId": in.TopicID, "roundId": roundID,
		"waitingMessageId": in.WaitingMessageID, "waitingAgentId": in.WaitingAgentID,
		"choices": in.Choices, "at": nowMs(),
	})
	return nil
}

// AbortTurn 中止当前轮：批量标记 streaming/pending 消息为 aborted 并广播，确保刷新后不再显示「输出中」。
func (s *Service) AbortTurn(ctx context.Context, userID, topicID string) error {
	if _, _, err := s.getThreadFor(ctx, userID, topicID); err != nil {
		return err
	}
	_ = s.svc.TopicRoundRepo.AbortActiveByTopic(ctx, topicID)
	// 立刻把 DB 里的 streaming/pending 消息标为 aborted，刷新后不再卡在「输出中」。
	if ids, err := s.svc.TopicMessageRepo.AbortStreamingByTopic(ctx, topicID); err == nil {
		for _, mid := range ids {
			s.emit(topicID, map[string]any{"type": "message.failed", "topicId": topicID, "messageId": mid, "error": "已中止", "aborted": true})
		}
	}
	s.emit(topicID, map[string]any{"type": "round.complete", "topicId": topicID, "aborted": true, "at": nowMs()})
	return nil
}

// ToggleReaction 切换表情回应并广播。
func (s *Service) ToggleReaction(ctx context.Context, userID, messageID, emoji string) ([]mtopic.Reaction, error) {
	msg, err := s.svc.TopicMessageRepo.Get(ctx, messageID)
	if err != nil {
		return nil, err
	}
	if _, _, err := s.getThreadFor(ctx, userID, msg.TopicID); err != nil {
		return nil, err
	}
	reactions, err := s.svc.TopicMessageRepo.ToggleReaction(ctx, messageID, emoji, userID)
	if err != nil {
		return nil, err
	}
	s.emit(msg.TopicID, map[string]any{"type": "message.reaction", "topicId": msg.TopicID, "messageId": messageID, "reactions": reactions})
	return reactions, nil
}
