package topic

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	mtopic "gateai_aicp/apps/backend/internal/model/topic"
	"gateai_aicp/apps/backend/internal/repo"
)

// InvalidInputError 表示请求参数非法（handler 映射为 400）。
type InvalidInputError struct{ Msg string }

func (e InvalidInputError) Error() string { return e.Msg }

func invalid(msg string) error { return InvalidInputError{Msg: msg} }

// missionEnabled 自治任务依赖 Mission 仓储；未装配则视为协作模块未启用。
func (s *Service) missionEnabled() bool {
	return s.Enabled() && s.svc.MissionRepo != nil && s.svc.MissionEventRepo != nil
}

// ───────────────────────── 输入/输出类型 ─────────────────────────

// CreateMissionInput 创建自治任务的入参（绑定到已存在的 Thread）。
type CreateMissionInput struct {
	TopicID     string                   `json:"topicId"`
	Goal        string                   `json:"goal"`
	Provider    string                   `json:"provider"`
	RoleDefID   string                   `json:"roleDefId"`
	Context     mtopic.MissionContext    `json:"context"`
	Acceptance  []mtopic.Criterion       `json:"acceptance"`
	Gates       mtopic.Gates             `json:"gates"`
	Deliverable mtopic.DeliverableTarget `json:"deliverable"`
	NotifyOn    []string                 `json:"notifyOn"`
	ScheduledAt *time.Time               `json:"scheduledAt"`
	Deadline    *time.Time               `json:"deadline"`
}

// MissionEstimate 干跑估算（真值由 bridge Round 0 给出；这里给粗略启发值）。
type MissionEstimate struct {
	Rounds  int     `json:"rounds"`
	CostUSD float64 `json:"costUSD"`
	Source  string  `json:"source"` // heuristic|bridge
}

// MissionPreview dryRun 返回：归一化后的规格 + 粗略估算（未持久化）。
type MissionPreview struct {
	Mission  mtopic.Mission   `json:"mission"`
	Estimate *MissionEstimate `json:"estimate,omitempty"`
}

// CheckpointInput bridge 每轮回写：用量 + 可选状态/验收/假设。
type CheckpointInput struct {
	Consumed   *mtopic.Consumed   `json:"consumed"`
	Status     string             `json:"status"`
	Acceptance []mtopic.Criterion `json:"acceptance"`
	Assumption *mtopic.Assumption `json:"assumption"`
}

// FinishInput 收尾停机：结论 + 交付物。
type FinishInput struct {
	Status       string                  `json:"status"`
	Verdict      *mtopic.Verdict         `json:"verdict"`
	Deliverables []mtopic.DeliverableRef `json:"deliverables"`
	SavedTo      []string                `json:"savedTo"`
}

// MissionReport 晨间验收报告聚合。
type MissionReport struct {
	Mission mtopic.Mission        `json:"mission"`
	Events  []mtopic.MissionEvent `json:"events"`
}

// ───────────────────────── 归一化 ─────────────────────────

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func (s *Service) resolveProvider(req, threadProvider, roomProvider string) string {
	for _, p := range []string{req, threadProvider, roomProvider} {
		p = strings.TrimSpace(p)
		if p != "" && p != "auto" {
			return p
		}
	}
	return "claude"
}

func normalizeCriteria(in []mtopic.Criterion) []mtopic.Criterion {
	out := make([]mtopic.Criterion, 0, len(in))
	for i, c := range in {
		c.Text = strings.TrimSpace(c.Text)
		if c.Text == "" {
			continue
		}
		if strings.TrimSpace(c.ID) == "" {
			c.ID = "c" + itoa(i+1)
		}
		if strings.TrimSpace(c.Status) == "" {
			c.Status = mtopic.CriterionPending
		}
		out = append(out, c)
	}
	return out
}

func normalizeGates(g mtopic.Gates) mtopic.Gates {
	if g.StagnationRounds <= 0 {
		g.StagnationRounds = 3
	}
	if g.MaxRounds <= 0 {
		g.MaxRounds = 20
	}
	if g.ReserveForFinalUSD <= 0 && g.MaxCostUSD > 0 {
		g.ReserveForFinalUSD = round2(g.MaxCostUSD * 0.1)
	}
	return g
}

func normalizeDeliverable(d mtopic.DeliverableTarget) mtopic.DeliverableTarget {
	d.Format = strings.TrimSpace(d.Format)
	if d.Format == "" {
		d.Format = "markdown"
	}
	d.Storage = strings.TrimSpace(d.Storage)
	if d.Storage == "" {
		d.Storage = mtopic.DeliverStorageTopicDoc
	}
	d.RepoPath = strings.TrimSpace(d.RepoPath)
	return d
}

// validateRepoPath 落库路径必须落在 workdir 之内、不得逃逸/越界/写敏感目录。
func validateRepoPath(p string) error {
	p = strings.TrimSpace(p)
	if p == "" {
		return invalid("落库到仓库路径时 repoPath 必填")
	}
	if strings.HasPrefix(p, "/") || strings.Contains(p, "..") || strings.Contains(p, "~") {
		return invalid("repoPath 必须是 workdir 内的相对路径，禁止越界")
	}
	clean := strings.ToLower(p)
	for _, bad := range []string{".git/", "node_modules/", "dist/", "build/"} {
		if strings.HasPrefix(clean, bad) || strings.Contains(clean, "/"+bad) {
			return invalid("repoPath 命中敏感/构建目录黑名单：" + p)
		}
	}
	return nil
}

// ───────────────────────── Service 方法 ─────────────────────────

// CreateMission 创建（或 dryRun 估算）一个自治任务，绑定到已存在的 Thread。
func (s *Service) CreateMission(ctx context.Context, userID string, in CreateMissionInput, dryRun bool) (any, error) {
	if !s.missionEnabled() {
		return nil, ErrTopicDisabled
	}
	in.Goal = strings.TrimSpace(in.Goal)
	if in.Goal == "" {
		return nil, invalid("goal 必填")
	}
	crit := normalizeCriteria(in.Acceptance)
	if len(crit) == 0 {
		return nil, invalid("验收标准是自治任务的成功判据，至少填一条")
	}
	thread, room, err := s.getThreadFor(ctx, userID, strings.TrimSpace(in.TopicID))
	if err != nil {
		return nil, err
	}
	deliver := normalizeDeliverable(in.Deliverable)
	if deliver.Storage == mtopic.DeliverStorageRepoFile || deliver.Storage == mtopic.DeliverStorageBoth {
		if err := validateRepoPath(deliver.RepoPath); err != nil {
			return nil, err
		}
	}

	m := mtopic.Mission{
		TopicID:     thread.TopicID,
		RoomID:      thread.RoomID,
		OwnerUserID: userID,
		Goal:        in.Goal,
		Provider:    s.resolveProvider(in.Provider, thread.Provider, room.DefaultProvider),
		RoleDefID:   strings.TrimSpace(in.RoleDefID),
		Context:     in.Context,
		Acceptance:  crit,
		Gates:       normalizeGates(in.Gates),
		Deliverable: deliver,
		NotifyOn:    in.NotifyOn,
		ScheduledAt: in.ScheduledAt,
		Deadline:    in.Deadline,
	}

	if dryRun {
		m.Status = mtopic.MissionDraft
		return MissionPreview{Mission: m, Estimate: heuristicEstimate(m)}, nil
	}

	m.MissionID = newID("mission")
	ts := time.Now().UTC()
	startBase := ts
	if m.ScheduledAt != nil && m.ScheduledAt.After(ts) {
		m.Status = mtopic.MissionDraft
		startBase = m.ScheduledAt.UTC()
		m.ScheduledAt = &startBase
	} else {
		m.Status = mtopic.MissionRunning
		m.StartedAt = &ts
	}
	if m.Deadline == nil && m.Gates.MaxWallClockMs > 0 {
		dl := startBase.Add(time.Duration(m.Gates.MaxWallClockMs) * time.Millisecond)
		m.Deadline = &dl
	}
	saved, err := s.svc.MissionRepo.Create(ctx, m)
	if err != nil {
		return nil, err
	}
	s.emit(saved.TopicID, map[string]any{"type": "mission.created", "mission": saved})
	return saved, nil
}

// heuristicEstimate 粗略估算（bridge Round 0 会用真实值覆盖）。
func heuristicEstimate(m mtopic.Mission) *MissionEstimate {
	rounds := len(m.Acceptance) * 3
	if rounds < 4 {
		rounds = 4
	}
	if m.Gates.MaxRounds > 0 && rounds > m.Gates.MaxRounds {
		rounds = m.Gates.MaxRounds
	}
	cost := round2(float64(rounds) * 0.45)
	if m.Gates.MaxCostUSD > 0 && cost > m.Gates.MaxCostUSD {
		cost = m.Gates.MaxCostUSD
	}
	return &MissionEstimate{Rounds: rounds, CostUSD: cost, Source: "heuristic"}
}

// GetMission 读取详情（含实时 Consumed/Status）。
func (s *Service) GetMission(ctx context.Context, userID, missionID string) (mtopic.Mission, error) {
	if !s.missionEnabled() {
		return mtopic.Mission{}, ErrTopicDisabled
	}
	m, err := s.svc.MissionRepo.Get(ctx, missionID)
	if err != nil {
		return mtopic.Mission{}, err
	}
	if _, _, err := s.getThreadFor(ctx, userID, m.TopicID); err != nil {
		return mtopic.Mission{}, err
	}
	return m, nil
}

// GetActiveMissionByTopic 取某话题当前活跃的自治任务（UI 展示进度卡用）。
// 无活跃任务返回 (nil, nil) → handler 写 200 null（"还没有任务"是正常态，不应 404）。
func (s *Service) GetActiveMissionByTopic(ctx context.Context, userID, topicID string) (*mtopic.Mission, error) {
	if !s.missionEnabled() {
		return nil, ErrTopicDisabled
	}
	if _, _, err := s.getThreadFor(ctx, userID, topicID); err != nil {
		return nil, err
	}
	m, err := s.svc.MissionRepo.FindActiveByTopic(ctx, topicID)
	if errors.Is(err, repo.ErrTopicNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// ListMissions 列出某话题下的所有自治任务（历史，倒序）。
func (s *Service) ListMissions(ctx context.Context, userID, topicID string) ([]mtopic.Mission, error) {
	if !s.missionEnabled() {
		return nil, ErrTopicDisabled
	}
	if _, _, err := s.getThreadFor(ctx, userID, topicID); err != nil {
		return nil, err
	}
	return s.svc.MissionRepo.ListByTopic(ctx, topicID, 100)
}

// ListMissionEvents 拉取语义事件（断点续传）。
func (s *Service) ListMissionEvents(ctx context.Context, userID, missionID string, sinceSeq int64, limit int) ([]mtopic.MissionEvent, error) {
	m, err := s.GetMission(ctx, userID, missionID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 2000 {
		limit = 2000
	}
	return s.svc.MissionEventRepo.List(ctx, m.MissionID, sinceSeq, limit)
}

// AppendMissionEvents bridge/browser 回写语义事件（驱动四高度日志），并广播到话题 SSE。
func (s *Service) AppendMissionEvents(ctx context.Context, userID, missionID string, evs []mtopic.MissionEvent) (int, error) {
	m, err := s.GetMission(ctx, userID, missionID)
	if err != nil {
		return 0, err
	}
	for i := range evs {
		evs[i].MissionID = m.MissionID
		evs[i].TopicID = m.TopicID
		if evs[i].At.IsZero() {
			evs[i].At = time.Now().UTC()
		}
	}
	n, err := s.svc.MissionEventRepo.AppendMany(ctx, evs)
	if err != nil {
		return n, err
	}
	for _, ev := range evs {
		s.emit(m.TopicID, map[string]any{"type": "mission.event", "missionId": m.MissionID, "event": ev})
	}
	return n, nil
}

// Checkpoint bridge 每轮回写用量/状态/验收/假设，并广播 mission.update。
func (s *Service) Checkpoint(ctx context.Context, userID, missionID string, in CheckpointInput) (mtopic.Mission, error) {
	m, err := s.GetMission(ctx, userID, missionID)
	if err != nil {
		return mtopic.Mission{}, err
	}
	if in.Consumed != nil {
		if err := s.svc.MissionRepo.UpdateConsumed(ctx, m.MissionID, *in.Consumed); err != nil {
			return mtopic.Mission{}, err
		}
	}
	if in.Acceptance != nil {
		if err := s.svc.MissionRepo.SetAcceptance(ctx, m.MissionID, normalizeCriteria(in.Acceptance)); err != nil {
			return mtopic.Mission{}, err
		}
	}
	if in.Assumption != nil {
		if err := s.svc.MissionRepo.AddAssumption(ctx, m.MissionID, *in.Assumption); err != nil {
			return mtopic.Mission{}, err
		}
	}
	if st := strings.TrimSpace(in.Status); st != "" && st != m.Status {
		if st == mtopic.MissionRunning && m.StartedAt == nil {
			if err := s.svc.MissionRepo.Start(ctx, m.MissionID); err != nil {
				return mtopic.Mission{}, err
			}
		} else {
			if err := s.svc.MissionRepo.SetStatus(ctx, m.MissionID, st); err != nil {
				return mtopic.Mission{}, err
			}
		}
	}
	updated, err := s.svc.MissionRepo.Get(ctx, m.MissionID)
	if err != nil {
		return mtopic.Mission{}, err
	}
	s.emit(updated.TopicID, map[string]any{"type": "mission.update", "mission": updated})
	return updated, nil
}

// FinishMission 收尾停机：写结论 + 交付物，广播 mission.done。
func (s *Service) FinishMission(ctx context.Context, userID, missionID string, in FinishInput) (mtopic.Mission, error) {
	m, err := s.GetMission(ctx, userID, missionID)
	if err != nil {
		return mtopic.Mission{}, err
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		if in.Verdict != nil && in.Verdict.Met {
			status = mtopic.MissionSucceeded
		} else {
			status = mtopic.MissionConverged
		}
	}
	if err := s.svc.MissionRepo.Finish(ctx, m.MissionID, status, in.Verdict, in.Deliverables, in.SavedTo); err != nil {
		return mtopic.Mission{}, err
	}
	updated, _ := s.svc.MissionRepo.Get(ctx, m.MissionID)
	s.emit(updated.TopicID, map[string]any{"type": "mission.done", "mission": updated})
	return updated, nil
}

// KillMission 用户远程急停：转 finalizing，由 bridge 观察后优雅收尾。
func (s *Service) KillMission(ctx context.Context, userID, missionID string) (mtopic.Mission, error) {
	m, err := s.GetMission(ctx, userID, missionID)
	if err != nil {
		return mtopic.Mission{}, err
	}
	if m.Status == mtopic.MissionRunning || m.Status == mtopic.MissionDraft {
		if err := s.svc.MissionRepo.SetStatus(ctx, m.MissionID, mtopic.MissionFinalizing); err != nil {
			return mtopic.Mission{}, err
		}
	}
	updated, _ := s.svc.MissionRepo.Get(ctx, m.MissionID)
	s.emit(updated.TopicID, map[string]any{"type": "mission.kill_requested", "mission": updated})
	return updated, nil
}

// MissionReportFor 聚合验收报告（mission + 全量语义事件）。
func (s *Service) MissionReportFor(ctx context.Context, userID, missionID string) (MissionReport, error) {
	m, err := s.GetMission(ctx, userID, missionID)
	if err != nil {
		return MissionReport{}, err
	}
	events, err := s.svc.MissionEventRepo.List(ctx, m.MissionID, 0, 2000)
	if err != nil {
		return MissionReport{}, err
	}
	return MissionReport{Mission: m, Events: events}, nil
}

// ───────────────────────── 自治任务专用 turn 执行 ─────────────────────────

// MissionTurnInput 自治任务单 turn 执行入参。
type MissionTurnInput struct {
	Kind      string `json:"kind"` // worker|critic|finalize
	Directive string `json:"directive"`
}

// BuildMissionTurn 为自治任务构造「一个 round + 一个 turn」的执行计划，**绕过多智能体聊天编排**：
// 用 mission 专用 system prompt（自治产出语义，非 Slack 群聊）+ 指定 workdir（读写）+ 可选角色/原生。
// 返回与 SendMessage 同形的结果，前端用 runPlan 直接驱动本机 bridge 执行。
func (s *Service) BuildMissionTurn(ctx context.Context, userID, missionID string, in MissionTurnInput) (SendMessageResult, error) {
	if !s.missionEnabled() {
		return SendMessageResult{}, ErrTopicDisabled
	}
	m, err := s.svc.MissionRepo.Get(ctx, missionID)
	if err != nil {
		return SendMessageResult{}, err
	}
	thread, room, err := s.getThreadFor(ctx, userID, m.TopicID)
	if err != nil {
		return SendMessageResult{}, err
	}
	directive := strings.TrimSpace(in.Directive)
	if directive == "" {
		return SendMessageResult{}, invalid("directive 必填")
	}
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = "worker"
	}

	// 活跃 round 处理（与 SendMessage 一致：陈旧自愈，否则拒绝并发）。
	if active, aerr := s.svc.TopicRoundRepo.FindActiveByTopic(ctx, m.TopicID); aerr == nil {
		if time.Since(active.UpdatedAt) > 5*time.Minute {
			_ = s.svc.TopicRoundRepo.AbortActiveByTopic(ctx, m.TopicID)
		} else {
			return SendMessageResult{}, ErrRoundActive
		}
	} else if !errors.Is(aerr, repo.ErrTopicNotFound) {
		return SendMessageResult{}, aerr
	}

	workdir := strings.TrimSpace(m.Context.Workdir)
	if workdir == "" {
		workdir = room.Workdir
	}

	roundID := newID("r_" + m.TopicID)
	userMessageID := newID("msg")
	if _, err := s.svc.TopicRoundRepo.Create(ctx, mtopic.TopicRound{
		RoundID: roundID, TopicID: m.TopicID, RoomID: room.RoomID,
		Mode: "mission", Status: mtopic.RoundPlanning, DriverUserID: userID, UserMessageID: userMessageID,
	}); err != nil {
		if errors.Is(err, repo.ErrTopicRoundActive) {
			return SendMessageResult{}, ErrRoundActive
		}
		return SendMessageResult{}, err
	}

	// 持久化 directive 为 user 消息（供历史 / critic 读取）。
	saved, err := s.svc.TopicMessageRepo.Insert(ctx, mtopic.Message{
		MessageID: userMessageID, TopicID: m.TopicID, RoomID: room.RoomID,
		Role: mtopic.RoleUser, AuthorUserID: userID, Content: directive,
		Status: mtopic.MsgCompleted, RoundID: roundID,
	})
	if err != nil {
		_ = s.svc.TopicRoundRepo.Fail(ctx, roundID, err.Error())
		return SendMessageResult{}, err
	}
	_ = s.svc.ThreadRepo.IncrementStats(ctx, m.TopicID, 1, 0, 0)
	s.emit(m.TopicID, map[string]any{
		"type": "message.appended", "topicId": m.TopicID, "messageId": userMessageID,
		"role": "user", "content": directive, "status": "completed", "roundId": roundID, "at": nowMs(),
	})

	recent := s.recentConversation(ctx, m.TopicID, nil)
	conv := buildConversation(recent, thread.Summary)
	turn := s.buildMissionTurnSpec(ctx, m, kind, workdir, conv)
	plan := Plan{Mode: "mission", Parallel: false, NeedsBridgeOrchestrate: false, Turns: []TurnSpec{turn}}
	if err := s.svc.TopicRoundRepo.SetPlan(ctx, roundID, plan, false); err != nil {
		_ = s.svc.TopicRoundRepo.Fail(ctx, roundID, err.Error())
		return SendMessageResult{}, err
	}
	s.emit(m.TopicID, map[string]any{
		"type": "orchestrator.plan", "topicId": m.TopicID, "roundId": roundID,
		"parallel": false, "turns": planSummary(plan.Turns), "at": nowMs(),
	})
	return SendMessageResult{MessageID: userMessageID, Message: saved, RoundID: roundID, Plan: plan}, nil
}

func (s *Service) buildMissionTurnSpec(ctx context.Context, m mtopic.Mission, kind, workdir string, conv []ConvMsg) TurnSpec {
	provider := m.Provider
	if provider == "" {
		provider = "claude"
	}
	tp := mtopic.ToolPolicy{Tools: "default", AllowWorkdirAccess: workdir != "", Skills: []string{}}
	var slot *ArtifactSlotSpec
	if strings.EqualFold(m.Deliverable.Format, "html") && (provider == "claude" || provider == "cursor") {
		slot = &ArtifactSlotSpec{ArtifactID: newID("art")}
	}
	display := "自治执行体"
	persist := provider == "claude"
	switch kind {
	case "critic":
		display, persist = "验收评审", false // 独立 session，不续接，保证对抗式独立性
	case "finalize":
		display = "收尾"
	}
	return TurnSpec{
		AgentID:          "mission-" + kind,
		AgentDisplayName: display,
		Reason:           "自治任务",
		Provider:         provider,
		MaxTurns:         50,
		PersistSession:   persist,
		SystemPrompt:     s.missionSystemPrompt(ctx, m, kind, workdir),
		Messages:         conv,
		ToolPolicy:       tp,
		RepoRootForTools: workdir, // 直接锚定 mission workdir → bridge cwd（不再受 chat 的 allowWorkdirAccess 门控）
		ArtifactSlot:     slot,
	}
}

// missionSystemPrompt 自治产出语义的 system prompt（非多智能体聊天）：可选角色 persona，
// 授予 workdir 读写，按 kind（worker/critic/finalize）给出职责。
func (s *Service) missionSystemPrompt(ctx context.Context, m mtopic.Mission, kind, workdir string) string {
	var b strings.Builder
	b.WriteString("你是一个自治任务（autopilot）的执行体，在用户本机无人值守地独立工作。产出是工程文档/分析类成果，不是闲聊——请直接产出完整、结构化的成果正文，不要写成群聊式短回复。\n")
	b.WriteString("总目标：" + m.Goal + "\n")
	if workdir != "" {
		b.WriteString("\n工作目录：`" + workdir + "`。你被授予该目录的读写工具访问：可读取目录下文件来对账事实，也可在**该目录内**写入/修改成果文件。仅限该目录内——禁止删除无关文件、越界路径（`..`/工作目录外的绝对路径）、网络外发、`git push` 等不可逆/危险操作。调用工具前先用一句话说明你要查/写什么。\n")
	}
	switch kind {
	case "critic":
		b.WriteString("\n你的职责：作为**独立、严格的验收评审（Critic）**，对照用户消息中给出的验收标准，对当前已产出的成果做对抗式审查（默认未达标，主动找缺失与错误）。**严格只输出一个 JSON 对象**，不要输出任何其它文字或解释。\n")
	case "finalize":
		b.WriteString("\n你的职责：**收尾整合**。把当前所有进展整合成一份完整、自洽、可直接交付的成果；缺失处用清晰的 TODO / 假设标注，但整体必须完整、不留半截。完整输出最终成果正文。\n")
		if (m.Deliverable.Storage == mtopic.DeliverStorageRepoFile || m.Deliverable.Storage == mtopic.DeliverStorageBoth) && strings.TrimSpace(m.Deliverable.RepoPath) != "" && workdir != "" {
			b.WriteString("并把最终成果写入文件：`" + m.Deliverable.RepoPath + "`（相对工作目录），不存在则创建目录；若文件已存在不要静默覆盖无关内容。\n")
		}
	default: // worker
		b.WriteString("\n你的职责：持续推进——分析现状 → 产出/完善成果 → 自我反思 → 对照目标检查。与真实代码/资料对账，不要杜撰 API/字段/结论。遇到岔路自行分析并采纳最优（优先可逆）方案，继续推进，无需等待确认。\n")
	}
	if roleID := strings.TrimSpace(m.RoleDefID); roleID != "" {
		if role, err := s.svc.RoleDefRepo.Get(ctx, roleID); err == nil && strings.TrimSpace(role.SystemPrompt) != "" {
			b.WriteString("\n---\n以下是你应当采用的角色设定：\n\n" + role.SystemPrompt + "\n")
		}
	}
	// roleDefId 为空 = 原生能力：不附加任何角色 persona。
	return b.String()
}
