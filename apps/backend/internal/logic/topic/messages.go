package topic

import (
	"context"
	"errors"
	"strings"
	"time"

	mtopic "gateai_aicp/apps/backend/internal/model/topic"
	"gateai_aicp/apps/backend/internal/repo"

	"go.mongodb.org/mongo-driver/bson"
)

const singleMessageTruncate = 4000

// roleOneLiner 角色一句话简介（迁移自 orchestrator.service.ts），用于 bridge 编排选角。
var roleOneLiner = map[string]string{
	"builtin:pm":            "产品经理，关注用户场景 / 需求拆解 / 优先级",
	"builtin:architect":     "架构师，关注分层 / 模块边界 / 技术选型权衡",
	"builtin:backend":       "后端工程师，关注 API / 数据库 / 并发 / 性能",
	"builtin:frontend":      "前端工程师，关注 UI 拆分 / 状态管理 / 可访问性",
	"builtin:mobile":        "移动端工程师，关注原生/跨端选择 / 平台差异",
	"builtin:code-reviewer": "代码评审员，读代码挑 bug / 异味 / 安全",
	"builtin:qa":            "QA 工程师，关注用例矩阵 / 边界 / 自动化",
	"builtin:security":      "安全审计，关注 OWASP / 鉴权 / 输入校验",
	"builtin:devops":        "DevOps/SRE，关注部署 / 监控 / 应急",
	"builtin:designer":      "UX 设计师，关注信息架构 / 交互 / 可用性",
	"builtin:data":          "数据工程师，关注数据模型 / 指标 / 埋点",
	"builtin:tech-writer":   "技术写作，把讨论结论整理成文档",
}

// ConvMsg bridge agent-turn 的会话消息。
type ConvMsg struct {
	Role             string `json:"role"` // user|assistant
	AgentDisplayName string `json:"agentDisplayName,omitempty"`
	Content          string `json:"content"`
}

// TurnSpec 前端调用本机 bridge /v1/topic/agent-turn 所需的完整入参（messageId 由 ingest 时回填）。
type TurnSpec struct {
	AgentID          string `json:"agentId"`
	AgentDisplayName string `json:"agentDisplayName"`
	RoleDefID        string `json:"roleDefId"`
	Reason           string `json:"reason"`
	// Task / DependsOn：多 agent 协作——编排器指派的本轮聚焦点 + 依赖的上游 agentId。
	// 由本机 bridge 编排返回后，前端驱动器回填到对应 turn；确定性模式留空。
	Task            string    `json:"task,omitempty"`
	DependsOn       []string  `json:"dependsOn,omitempty"`
	Provider        string    `json:"provider"`
	Model           string    `json:"model,omitempty"`
	MaxTurns        int       `json:"maxTurns,omitempty"`
	ResumeSessionID string    `json:"resumeSessionId,omitempty"`
	PersistSession  bool      `json:"persistSession,omitempty"`
	SystemPrompt    string    `json:"systemPrompt"`
	Messages        []ConvMsg `json:"messages"`
	// ContextPrefix：附件文档 / 工作纪要等「会话级上下文」前缀。串行接力会用实时对话刷新 Messages，
	// 但刷新只取持久化消息流、丢掉这些注入前缀；故单独透传，让前端刷新后重新前置，保证 AI 始终看到附件文档。
	ContextPrefix    []ConvMsg         `json:"contextPrefix,omitempty"`
	ToolPolicy       mtopic.ToolPolicy `json:"toolPolicy"`
	RepoRootForTools string            `json:"repoRootForTools,omitempty"`
	// ArtifactSlot：本轮分配的 HTML 产物槽位（claude 专属，对齐 Pilot）。本机 bridge 据此建目录、
	// 追加「Write 到 index.html」系统提示、--add-dir 授权，并在 turn 结束读回 HTML 登记为 artifact。
	ArtifactSlot *ArtifactSlotSpec `json:"artifactSlot,omitempty"`
}

// ArtifactSlotSpec 透传给本机 bridge 的 artifact 槽位。SeedHTML/SeedTitle 用于「继续迭代」（基于上一版）。
type ArtifactSlotSpec struct {
	ArtifactID            string `json:"artifactId"`
	SeedHTML              string `json:"seedHtml,omitempty"`
	SeedTitle             string `json:"seedTitle,omitempty"`
	IterateFromArtifactID string `json:"iterateFromArtifactId,omitempty"` // 版本血缘：登记时据此 +1 版本号。
}

// OrchestrateMember bridge 编排成员描述。
type OrchestrateMember struct {
	AgentID     string `json:"agentId"`
	DisplayName string `json:"displayName"`
	RoleDefID   string `json:"roleDefId"`
	OneLineSpec string `json:"oneLineSpec"`
}

// OrchestratePayload 前端调用本机 bridge /v1/topic/orchestrate 的入参。
type OrchestratePayload struct {
	Phase          string              `json:"phase"`
	Topic          map[string]any      `json:"topic"`
	Members        []OrchestrateMember `json:"members"`
	RecentMessages []ConvMsg           `json:"recentMessages"`
	UserMentions   []string            `json:"userMentions"`
	AllowParallel  bool                `json:"allowParallel"`
	Ordered        bool                `json:"ordered"`
	// FirstSpeakerOnly：自由讨论开场——只挑选 1 位最合适的开场发言人，其余由 @ 反应循环按需触发。
	FirstSpeakerOnly bool                    `json:"firstSpeakerOnly,omitempty"`
	Provider         string                  `json:"provider"`
	CapabilityScope  *mtopic.CapabilityScope `json:"capabilityScope,omitempty"`
}

// IntegratorSpec 主持人（整合者）turn 的模板。多 agent 协作时，本轮 worker 发言完毕后由前端驱动器
// 追加这一 turn，把各角色发言收敛成统一结论并维护工作纪要（messages 由驱动器用本轮产出在运行时拼装）。
type IntegratorSpec struct {
	AgentID      string `json:"agentId"`
	DisplayName  string `json:"displayName"`
	SystemPrompt string `json:"systemPrompt"`
	Provider     string `json:"provider"`
	Model        string `json:"model,omitempty"`
}

// Plan 发送消息后返回给发送方客户端的编排计划（Mode A：客户端据此驱动本机 bridge）。
type Plan struct {
	Mode                   string              `json:"mode"`
	Parallel               bool                `json:"parallel"`
	NeedsBridgeOrchestrate bool                `json:"needsBridgeOrchestrate"`
	Turns                  []TurnSpec          `json:"turns"`
	Orchestrate            *OrchestratePayload `json:"orchestrate,omitempty"`
	// Integrator：多 agent 协作的收敛者（≥2 个角色发言时由驱动器追加）。单角色/楼中楼留空。
	Integrator *IntegratorSpec `json:"integrator,omitempty"`
}

// SendMessageInput 发送消息入参。
type SendMessageInput struct {
	Content             string   `json:"content"`
	ParentMessageID     string   `json:"parentMessageId"`
	ResumeFromMessageID string   `json:"resumeFromMessageId"`
	Mode                string   `json:"mode"`
	MentionAgentIDs     []string `json:"mentionAgentIds"`
	MentionedUserIDs    []string `json:"mentionedUserIds"`
	AuthorName          string   `json:"authorName"`
	AttachedArtifactIDs []string `json:"attachedArtifactIds"` // 「继续迭代」：基于这些已有产物的下一版（取首个做种子）。
	// Skills：本条消息临时启用的技能（对齐 Pilot composer /skill 覆盖）；并入每个 turn 的 ToolPolicy.Skills。
	Skills []string `json:"skills"`
	// AttachedDocIDs：作为上下文附带的会话文档（对齐 Pilot 文档附件）；正文注入每个 turn 的对话。
	AttachedDocIDs   []string `json:"attachedDocIds"`
	ChoiceBlockIndex int      `json:"choiceBlockIndex,omitempty"`
	ChoiceValues     []string `json:"choiceValues,omitempty"`
}

// AppendSystemMessageInput 追加一条不触发编排的系统消息。
type AppendSystemMessageInput struct {
	Content string `json:"content"`
}

// SendMessageResult 发送消息返回。
type SendMessageResult struct {
	MessageID string         `json:"messageId"`
	Message   mtopic.Message `json:"message"`
	RoundID   string         `json:"roundId"`
	Plan      Plan           `json:"plan"`
}

type resumeTarget struct {
	AgentID         string
	ClaudeSessionID string
}

// ListMessages 主消息流（游标分页）。
func (s *Service) ListMessages(ctx context.Context, userID, topicID string, limit int, before string) ([]mtopic.Message, error) {
	if _, _, err := s.getThreadFor(ctx, userID, topicID); err != nil {
		return nil, err
	}
	return s.svc.TopicMessageRepo.ListByTopic(ctx, topicID, limit, before)
}

// ListThreadReplies 楼中楼回复。
func (s *Service) ListThreadReplies(ctx context.Context, userID, messageID string) (mtopic.Message, []mtopic.Message, error) {
	parent, err := s.svc.TopicMessageRepo.Get(ctx, messageID)
	if err != nil {
		return parent, nil, err
	}
	if _, _, err := s.getThreadFor(ctx, userID, parent.TopicID); err != nil {
		return parent, nil, err
	}
	items, err := s.svc.TopicMessageRepo.ListThread(ctx, messageID)
	return parent, items, err
}

// AppendSystemMessage 持久化系统提示消息，不创建 round、不触发 agent 编排。
func (s *Service) AppendSystemMessage(ctx context.Context, userID, topicID string, in AppendSystemMessageInput) (mtopic.Message, error) {
	_, room, err := s.getThreadFor(ctx, userID, topicID)
	if err != nil {
		return mtopic.Message{}, err
	}
	content := strings.TrimSpace(in.Content)
	msg := mtopic.Message{
		MessageID: newID("msg"),
		TopicID:   topicID,
		RoomID:    room.RoomID,
		Role:      mtopic.RoleSystem,
		Content:   content,
		Status:    mtopic.MsgCompleted,
	}
	saved, err := s.svc.TopicMessageRepo.Insert(ctx, msg)
	if err != nil {
		return mtopic.Message{}, err
	}
	_ = s.svc.ThreadRepo.IncrementStats(ctx, topicID, 1, 0, 0)
	s.emit(topicID, map[string]any{
		"type": "message.appended", "topicId": topicID, "messageId": saved.MessageID,
		"role": "system", "content": content, "status": "completed", "at": nowMs(),
	})
	return saved, nil
}

// SendMessage 持久化用户消息、广播、并计算编排计划（Mode A 返回给发送方）。
func (s *Service) SendMessage(ctx context.Context, userID, topicID string, in SendMessageInput) (SendMessageResult, error) {
	thread, room, err := s.getThreadFor(ctx, userID, topicID)
	if err != nil {
		return SendMessageResult{}, err
	}

	var parentPtr *string
	if in.ParentMessageID != "" {
		parent, perr := s.svc.TopicMessageRepo.Get(ctx, in.ParentMessageID)
		if perr != nil || parent.TopicID != topicID {
			return SendMessageResult{}, repoNotFound(perr)
		}
		// 只允许在顶层消息下开线程
		pid := parent.MessageID
		if parent.ParentMessageID != nil {
			pid = *parent.ParentMessageID
		}
		parentPtr = &pid
	}

	mode := in.Mode
	if mode == "" {
		mode = room.DefaultMode
	}
	if mode == "" {
		mode = "sequential"
	}

	active, activeErr := s.svc.TopicRoundRepo.FindActiveByTopic(ctx, topicID)
	resumingWaiting := activeErr == nil &&
		active.Status == mtopic.RoundWaiting &&
		in.ResumeFromMessageID != "" &&
		active.WaitingMessageID == in.ResumeFromMessageID
	if activeErr == nil && !resumingWaiting {
		// 陈旧 round 自愈：刷新页面或 bridge 意外断连导致 round 未正常关闭。
		// 超过 5 分钟未更新视为遗漏的 abort，自动清理后允许继续发消息。
		if time.Since(active.UpdatedAt) > 5*time.Minute {
			_ = s.svc.TopicRoundRepo.AbortActiveByTopic(ctx, topicID)
			if ids, err := s.svc.TopicMessageRepo.AbortStreamingByTopic(ctx, topicID); err == nil {
				for _, mid := range ids {
					s.emit(topicID, map[string]any{"type": "message.failed", "topicId": topicID, "messageId": mid, "error": "已中止", "aborted": true})
				}
			}
		} else {
			return SendMessageResult{}, ErrRoundActive
		}
	}
	if activeErr != nil && !errors.Is(activeErr, repo.ErrTopicNotFound) {
		return SendMessageResult{}, activeErr
	}

	mentionedUsers := extractHumanMentions(in.Content, room.Collaborators, room.OwnerID, in.MentionedUserIDs)
	roundID := newID("r_" + topicID)
	userMessageID := newID("msg")
	if resumingWaiting {
		roundID = active.RoundID
	} else {
		if _, err := s.svc.TopicRoundRepo.Create(ctx, mtopic.TopicRound{
			RoundID:         roundID,
			TopicID:         topicID,
			RoomID:          room.RoomID,
			Mode:            mode,
			Status:          mtopic.RoundPlanning,
			DriverUserID:    userID,
			UserMessageID:   userMessageID,
			ParentMessageID: derefString(parentPtr),
		}); err != nil {
			if errors.Is(err, repo.ErrTopicRoundActive) {
				return SendMessageResult{}, ErrRoundActive
			}
			return SendMessageResult{}, err
		}
	}

	attachedDocs := s.resolveAttachedDocRefs(ctx, in.AttachedDocIDs)
	userMsg := mtopic.Message{
		MessageID:        userMessageID,
		TopicID:          topicID,
		RoomID:           room.RoomID,
		Role:             mtopic.RoleUser,
		AuthorUserID:     userID,
		AuthorName:       in.AuthorName,
		MentionedUserIDs: mentionedUsers,
		Content:          in.Content,
		AttachedDocs:     attachedDocs,
		Status:           mtopic.MsgCompleted,
		RoundID:          roundID,
		ParentMessageID:  parentPtr,
	}
	saved, err := s.svc.TopicMessageRepo.Insert(ctx, userMsg)
	if err != nil {
		if !resumingWaiting {
			_ = s.svc.TopicRoundRepo.Fail(ctx, roundID, err.Error())
		}
		return SendMessageResult{}, err
	}

	if parentPtr != nil {
		if rc, last, e := s.svc.TopicMessageRepo.BumpReplyMeta(ctx, *parentPtr); e == nil {
			s.emit(topicID, map[string]any{
				"type": "thread.reply_meta", "topicId": topicID, "parentMessageId": *parentPtr,
				"replyCount": rc, "lastReplyAt": msPtr(last),
			})
		}
	} else {
		_ = s.svc.ThreadRepo.IncrementStats(ctx, topicID, 1, 0, 0)
	}
	_ = s.svc.RoomRepo.TouchActivity(ctx, room.RoomID)

	appended := map[string]any{
		"type": "message.appended", "topicId": topicID, "messageId": saved.MessageID,
		"role": "user", "content": in.Content, "status": "completed", "roundId": roundID, "at": nowMs(),
	}
	if parentPtr != nil {
		appended["parentMessageId"] = *parentPtr
	}
	if len(attachedDocs) > 0 {
		appended["attachedDocs"] = attachedDocs
	}
	s.emit(topicID, appended)

	mentionAgentIDs := extractMentions(in.Content, room.Members, in.MentionAgentIDs)

	var resume *resumeTarget
	if in.ResumeFromMessageID != "" {
		if src, e := s.svc.TopicMessageRepo.Get(ctx, in.ResumeFromMessageID); e == nil &&
			src.TopicID == topicID &&
			src.Role == mtopic.RoleAgent &&
			src.AgentID != "" {
			resume = &resumeTarget{AgentID: src.AgentID, ClaudeSessionID: src.ClaudeSessionID}
			mentionAgentIDs = []string{src.AgentID}
		}
	}

	if resumingWaiting {
		values := in.ChoiceValues
		if len(values) == 0 && strings.TrimSpace(in.Content) != "" {
			values = []string{strings.TrimSpace(in.Content)}
		}
		answer := mtopic.ChoiceAnswer{
			MessageID:  in.ResumeFromMessageID,
			BlockIndex: in.ChoiceBlockIndex,
			Values:     values,
			UserID:     userID,
			AnsweredAt: time.Now().UTC(),
		}
		_ = s.svc.TopicMessageRepo.AddChoiceAnswer(ctx, in.ResumeFromMessageID, answer)
		_ = s.svc.TopicRoundRepo.AddChoiceAnswer(ctx, roundID, answer)

		turns := decodeStoredTurns(active.RemainingTurns)
		plan := Plan{
			Mode:       active.Mode,
			Parallel:   false,
			Turns:      turns,
			Integrator: s.integratorFor(room, thread.Provider, parentPtr),
		}
		_ = s.svc.TopicRoundRepo.SetRunning(ctx, roundID)
		s.emit(topicID, map[string]any{
			"type": "choice.answered", "topicId": topicID, "roundId": roundID,
			"messageId": in.ResumeFromMessageID, "blockIndex": in.ChoiceBlockIndex,
			"values": values, "answeredBy": userID, "at": nowMs(),
		})
		s.emit(topicID, map[string]any{
			"type": "orchestrator.plan", "topicId": topicID, "roundId": roundID,
			"parallel": false, "turns": planSummary(plan.Turns), "at": nowMs(),
		})
		return SendMessageResult{MessageID: saved.MessageID, Message: saved, RoundID: roundID, Plan: plan}, nil
	}

	plan := s.buildPlan(ctx, room, thread, topicID, mode, mentionAgentIDs, parentPtr, in.AttachedArtifactIDs, in.Skills, in.AttachedDocIDs, resume)
	if err := s.svc.TopicRoundRepo.SetPlan(ctx, roundID, plan, plan.Parallel); err != nil {
		_ = s.svc.TopicRoundRepo.Fail(ctx, roundID, err.Error())
		return SendMessageResult{}, err
	}
	if plan.NeedsBridgeOrchestrate {
		// smart/sequential：最终选角在本机 bridge 完成，此处仅广播「编排中」占位（对齐 Pilot orchestrator.thinking）。
		// 真正的 orchestrator.plan（含选角理由）由前端在 bridge 选角后回传 PublishPlan 广播。
		s.emit(topicID, map[string]any{
			"type": "orchestrator.thinking", "topicId": topicID, "roundId": roundID,
			"phase": "planning", "at": nowMs(),
		})
	} else {
		// 确定性模式：计划已是最终结果，立即广播（观察者也能看到，不含 prompt）。
		s.emit(topicID, map[string]any{
			"type": "orchestrator.plan", "topicId": topicID, "roundId": roundID,
			"parallel": plan.Parallel, "turns": planSummary(plan.Turns), "at": nowMs(),
		})
	}

	return SendMessageResult{MessageID: saved.MessageID, Message: saved, RoundID: roundID, Plan: plan}, nil
}

// buildPlan 计算编排计划：确定性模式在云端算；smart/sequential 交给前端调本机 bridge 编排。
// extraSkills：本条消息临时启用的技能（并入每个 turn 的 ToolPolicy.Skills，对齐 Pilot composer /skill 覆盖）。
func (s *Service) buildPlan(ctx context.Context, room mtopic.Room, thread mtopic.Thread, topicID, mode string, mentions []string, parent *string, attachedArtifactIDs []string, extraSkills []string, attachedDocIDs []string, resume *resumeTarget) Plan {
	provider := thread.Provider
	if provider == "" {
		provider = "claude"
	}
	recent := s.recentConversation(ctx, topicID, parent)

	// 共享白板（工作纪要）：多 agent 协作的共享记忆——把本话题已沉淀的「决策/契约/待办/未决」
	// 注入每个 turn 开头，让各角色基于已达成的共识承接，而非各自从零开始。
	var ctxPrefix []ConvMsg
	if wl := s.topicWorklogContent(ctx, topicID); wl != "" {
		ctxPrefix = append(ctxPrefix, ConvMsg{Role: "user", Content: "[本会话当前工作纪要 · 请基于已达成的决策继续，不要推翻共识]\n\n" + truncate(wl)})
	}

	// 附件文档：作为上下文注入每个 turn 的对话开头（截断超长正文）。
	for _, id := range attachedDocIDs {
		if doc, e := s.svc.TopicDocRepo.Get(ctx, id); e == nil && strings.TrimSpace(doc.Content) != "" {
			ctxPrefix = append(ctxPrefix, ConvMsg{Role: "user", Content: "[附件文档：" + doc.Title + "]\n\n" + truncate(doc.Content)})
		}
	}

	// 「继续迭代」：取首个附件产物，把其 HTML 作为新槽位的种子（版本血缘在 CreateArtifact 落地）。
	var seedHTML, seedTitle, iterateFrom string
	if len(attachedArtifactIDs) == 1 {
		if prev, e := s.svc.TopicArtifactRepo.Get(ctx, attachedArtifactIDs[0]); e == nil && prev.Content != "" {
			seedHTML, seedTitle, iterateFrom = prev.Content, prev.Title, prev.ArtifactID
		}
	}

	freeDiscussion := mode == "free-discussion"
	build := func(m mtopic.RoomMember, reason string) TurnSpec {
		return s.buildMemberTurn(ctx, room, m, reason, memberTurnOpts{
			provider:       provider,
			recent:         recent,
			ctxPrefix:      ctxPrefix,
			summary:        thread.Summary,
			extraSkills:    extraSkills,
			seedHTML:       seedHTML,
			seedTitle:      seedTitle,
			iterateFrom:    iterateFrom,
			resume:         resume,
			freeDiscussion: freeDiscussion,
		})
	}
	memberByID := func(id string) (mtopic.RoomMember, bool) {
		for _, m := range room.Members {
			if m.AgentID == id {
				return m, true
			}
		}
		return mtopic.RoomMember{}, false
	}

	if len(room.Members) == 0 {
		return Plan{Mode: mode, Parallel: false, Turns: []TurnSpec{}}
	}

	// 用户显式 @ 永远优先
	if len(mentions) > 0 {
		turns := make([]TurnSpec, 0, len(mentions))
		for _, id := range mentions {
			if m, ok := memberByID(id); ok {
				turns = append(turns, build(m, "用户显式 @"))
			}
		}
		// sequential / free-discussion 始终串行（逐一发言）；其余模式多个被 @ 者可并行。
		serialMode := mode == "sequential" || mode == "free-discussion"
		return Plan{Mode: mode, Parallel: !serialMode && len(turns) > 1, Turns: turns, Integrator: s.integratorFor(room, provider, parent)}
	}

	switch mode {
	case "mention-only":
		return Plan{Mode: mode, Parallel: false, Turns: []TurnSpec{}}
	case "round-robin":
		turns := make([]TurnSpec, 0, len(room.Members))
		for _, m := range room.Members {
			turns = append(turns, build(m, "轮发模式"))
		}
		return Plan{Mode: mode, Parallel: false, Turns: turns, Integrator: s.integratorFor(room, provider, parent)}
	case "free-discussion":
		// 自由讨论：开场只确定「第一个发言人」——编排器从在座成员里挑 1 位最适合就当前消息开场的角色，
		// 而不是一上来就排好全部人。其余角色是否发言，由开场者（及后续）发言里的 @ 反应循环按需触发；
		// 没有 @ 就自然停止，像真实团队"谁需要谁就喊进来"。仍把全部成员模板发给前端，由 bridge 编排选出那 1 位。
		turns := make([]TurnSpec, 0, len(room.Members))
		members := make([]OrchestrateMember, 0, len(room.Members))
		for _, m := range room.Members {
			turns = append(turns, build(m, ""))
			spec := roleOneLiner[m.RoleDefID]
			if spec == "" {
				spec = "通用角色"
			}
			members = append(members, OrchestrateMember{AgentID: m.AgentID, DisplayName: m.DisplayName, RoleDefID: m.RoleDefID, OneLineSpec: spec})
		}
		return Plan{
			Mode: mode, Parallel: false, NeedsBridgeOrchestrate: true, Turns: turns,
			Integrator: s.integratorFor(room, provider, parent),
			Orchestrate: &OrchestratePayload{
				Phase:            "plan",
				Topic:            map[string]any{"id": topicID, "title": thread.Title, "summary": thread.Summary},
				Members:          members,
				RecentMessages:   recent,
				UserMentions:     []string{},
				AllowParallel:    false,
				Ordered:          false,
				FirstSpeakerOnly: true,
				Provider:         provider,
				CapabilityScope:  effectiveCapabilityScope(room.CapabilityScope, thread.CapabilityScope),
			},
		}
	default: // smart | sequential
		ordered := mode == "sequential"
		allowParallel := true
		if room.Orchestrator != nil {
			allowParallel = room.Orchestrator.AllowParallel
		}
		if ordered {
			allowParallel = false
		}
		// 所有成员的 turn 模板，前端按 bridge 编排返回的 agentId 过滤后执行。
		turns := make([]TurnSpec, 0, len(room.Members))
		members := make([]OrchestrateMember, 0, len(room.Members))
		for _, m := range room.Members {
			turns = append(turns, build(m, ""))
			spec := roleOneLiner[m.RoleDefID]
			if spec == "" {
				spec = "通用角色"
			}
			members = append(members, OrchestrateMember{AgentID: m.AgentID, DisplayName: m.DisplayName, RoleDefID: m.RoleDefID, OneLineSpec: spec})
		}
		return Plan{
			Mode: mode, Parallel: !ordered && allowParallel, NeedsBridgeOrchestrate: true, Turns: turns,
			Integrator: s.integratorFor(room, provider, parent),
			Orchestrate: &OrchestratePayload{
				Phase:           "plan",
				Topic:           map[string]any{"id": topicID, "title": thread.Title, "summary": thread.Summary},
				Members:         members,
				RecentMessages:  recent,
				UserMentions:    []string{},
				AllowParallel:   allowParallel,
				Ordered:         ordered,
				Provider:        provider,
				CapabilityScope: effectiveCapabilityScope(room.CapabilityScope, thread.CapabilityScope),
			},
		}
	}
}

// memberTurnOpts 构造单个成员 TurnSpec 所需的会话级上下文（buildPlan 与 free-discussion 反应裁决共用）。
type memberTurnOpts struct {
	provider       string
	recent         []ConvMsg
	ctxPrefix      []ConvMsg
	summary        string
	extraSkills    []string
	seedHTML       string
	seedTitle      string
	iterateFrom    string
	resume         *resumeTarget
	freeDiscussion bool
}

// buildMemberTurn 把一个房间成员构造成可交给本机 bridge 执行的 TurnSpec。
// 抽自 buildPlan 内的局部闭包，保证初始波 turn 与 free-discussion 反应 turn 的
// systemPrompt / 工具策略 / artifact 槽位 / 上下文前缀完全一致，避免漂移。
func (s *Service) buildMemberTurn(ctx context.Context, room mtopic.Room, m mtopic.RoomMember, reason string, o memberTurnOpts) TurnSpec {
	repoRoot := ""
	if m.ToolPolicy.AllowWorkdirAccess {
		repoRoot = room.Workdir
	}
	tp := m.ToolPolicy
	// 本条消息临时启用的技能并入该 turn 的技能集合（去重），随 toolPolicy 透传给本机 bridge。
	if len(o.extraSkills) > 0 {
		tp.Skills = mergeSkills(tp.Skills, o.extraSkills)
	}
	// HTML 产物槽位：claude / cursor 且允许工具调用时分配（每个可写 turn 都备一个槽位，
	// 仅当 agent 真的写出 index.html 才登记成 artifact；cursor 与 claude 对齐，可写可产出）。
	var slot *ArtifactSlotSpec
	if (o.provider == "claude" || o.provider == "cursor") && m.ToolPolicy.Tools != "none" {
		slot = &ArtifactSlotSpec{ArtifactID: newID("art"), SeedHTML: o.seedHTML, SeedTitle: o.seedTitle, IterateFromArtifactID: o.iterateFrom}
	}
	resumeSession := ""
	if o.resume != nil && o.resume.AgentID == m.AgentID {
		resumeSession = o.resume.ClaudeSessionID
	}
	return TurnSpec{
		AgentID:          m.AgentID,
		AgentDisplayName: m.DisplayName,
		RoleDefID:        m.RoleDefID,
		Reason:           reason,
		Provider:         o.provider,
		MaxTurns:         25,
		ResumeSessionID:  resumeSession,
		PersistSession:   o.provider == "claude",
		SystemPrompt:     s.buildSystemPrompt(ctx, room, m, o.freeDiscussion),
		Messages:         prependContext(o.ctxPrefix, buildConversation(o.recent, o.summary)),
		ContextPrefix:    o.ctxPrefix,
		ToolPolicy:       tp,
		RepoRootForTools: repoRoot,
		ArtifactSlot:     slot,
	}
}

func effectiveCapabilityScope(roomScope, topicScope *mtopic.CapabilityScope) *mtopic.CapabilityScope {
	if roomScope == nil && topicScope == nil {
		return nil
	}
	out := &mtopic.CapabilityScope{}
	if roomScope != nil {
		*out = *roomScope
	}
	if topicScope != nil {
		if len(topicScope.Skills) > 0 {
			out.Skills = topicScope.Skills
		}
		if len(topicScope.MCPServerIDs) > 0 {
			out.MCPServerIDs = topicScope.MCPServerIDs
		}
		if len(topicScope.AtlasIDs) > 0 {
			out.AtlasIDs = topicScope.AtlasIDs
		}
		if topicScope.RAGEnabled {
			out.RAGEnabled = true
		}
	}
	return out
}

func (s *Service) recentConversation(ctx context.Context, topicID string, parent *string) []ConvMsg {
	var msgs []mtopic.Message
	if parent != nil {
		msgs, _ = s.svc.TopicMessageRepo.RecentInThread(ctx, *parent, 30)
	} else {
		msgs, _ = s.svc.TopicMessageRepo.RecentTopLevel(ctx, topicID, 30)
	}
	out := make([]ConvMsg, 0, len(msgs))
	for _, m := range msgs {
		switch m.Role {
		case mtopic.RoleUser:
			out = append(out, ConvMsg{Role: "user", Content: m.Content})
		case mtopic.RoleAgent:
			if m.Status == mtopic.MsgFailed || m.Status == mtopic.MsgAborted {
				continue
			}
			out = append(out, ConvMsg{Role: "assistant", AgentDisplayName: m.AgentDisplayName, Content: m.Content})
		case mtopic.RoleSystem:
			out = append(out, ConvMsg{Role: "user", Content: "[系统] " + m.Content})
		}
	}
	return out
}

func buildConversation(recent []ConvMsg, summary string) []ConvMsg {
	items := make([]ConvMsg, 0, len(recent)+1)
	if strings.TrimSpace(summary) != "" {
		items = append(items, ConvMsg{Role: "assistant", AgentDisplayName: "会话摘要", Content: "（以下是之前讨论的摘要，请基于它继续）\n\n" + summary})
	}
	for _, m := range recent {
		items = append(items, ConvMsg{Role: m.Role, AgentDisplayName: m.AgentDisplayName, Content: truncate(m.Content)})
	}
	return items
}

func truncate(text string) string {
	r := []rune(text)
	if len(r) <= singleMessageTruncate {
		return text
	}
	head := string(r[:800])
	tail := string(r[len(r)-400:])
	return head + "\n\n…（省略 " + itoa(len(r)-1200) + " 字）…\n\n" + tail
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

const worklogDeliverableType = "worklog"

// resolveAttachedDocRefs 把附件文档 ID 解析为「docId+title」轻量引用，供用户消息回显（正文不入库）。
// 仅取存在且 ID 有效的文档，保持入参顺序；丢失/越权的 ID 静默跳过，不阻断发送。
func (s *Service) resolveAttachedDocRefs(ctx context.Context, docIDs []string) []mtopic.AttachedDocRef {
	if len(docIDs) == 0 {
		return nil
	}
	refs := make([]mtopic.AttachedDocRef, 0, len(docIDs))
	for _, id := range docIDs {
		if id == "" {
			continue
		}
		if doc, e := s.svc.TopicDocRepo.Get(ctx, id); e == nil {
			refs = append(refs, mtopic.AttachedDocRef{DocID: doc.DocID, Title: doc.Title})
		}
	}
	return refs
}

// topicWorklogContent 取本话题的工作纪要（共享白板）正文；无则空串。
func (s *Service) topicWorklogContent(ctx context.Context, topicID string) string {
	docs, err := s.svc.TopicDocRepo.ListByTopic(ctx, topicID)
	if err != nil {
		return ""
	}
	for _, d := range docs {
		if d.DeliverableType == worklogDeliverableType {
			return d.Content
		}
	}
	return ""
}

// integratorFor 构造本轮收敛者（主持人）模板：仅顶层对话且 ≥2 个成员时返回；否则 nil。
// 驱动器在本轮实际产出 ≥2 条角色发言时才会真正追加这一 turn。
func (s *Service) integratorFor(room mtopic.Room, provider string, parent *string) *IntegratorSpec {
	if parent != nil || len(room.Members) < 2 {
		return nil
	}
	return &IntegratorSpec{
		AgentID:      "integrator",
		DisplayName:  "主持人",
		SystemPrompt: s.buildIntegratorPrompt(room),
		Provider:     provider,
	}
}

// prependContext 把附件文档等上下文消息插到对话最前（每个 turn 都能看到）。
func prependContext(prefix, conv []ConvMsg) []ConvMsg {
	if len(prefix) == 0 {
		return conv
	}
	out := make([]ConvMsg, 0, len(prefix)+len(conv))
	out = append(out, prefix...)
	out = append(out, conv...)
	return out
}

// mergeSkills 合并技能列表并去重（保持稳定顺序：原有在前，新增在后）。
func mergeSkills(base, extra []string) []string {
	seen := make(map[string]bool, len(base)+len(extra))
	out := make([]string, 0, len(base)+len(extra))
	for _, s := range base {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, s := range extra {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func decodeStoredTurns(raw []any) []TurnSpec {
	if len(raw) == 0 {
		return nil
	}
	b, err := bson.Marshal(bson.M{"turns": raw})
	if err != nil {
		return nil
	}
	var out struct {
		Turns []TurnSpec `bson:"turns"`
	}
	if err := bson.Unmarshal(b, &out); err != nil {
		return nil
	}
	return out.Turns
}

func planSummary(turns []TurnSpec) []map[string]any {
	out := make([]map[string]any, 0, len(turns))
	for _, t := range turns {
		out = append(out, map[string]any{"agentId": t.AgentID, "displayName": t.AgentDisplayName, "reason": t.Reason})
	}
	return out
}

func msPtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UnixMilli()
}

func repoNotFound(err error) error {
	if err != nil {
		return err
	}
	return ErrForbidden
}
