package topic

import "time"

// ───────────────────────── Autopilot · 自治任务（Auto Mission） ─────────────────────────
// Mission 是挂在一个 Thread 上的「自治外壳」：给目标 + 验收 + 三重闸门，bridge 上的元循环
// 控制器以 ReAct 元循环全程无人值守地自我迭代，达验收或触顶后停机。详见
// docs/topic/auto/PRD-Topic-Auto-自治任务.md。状态真源在 backend；执行/日志本机优先。

// Collection names.
const (
	CollMissions      = "topic_missions"
	CollMissionEvents = "topic_mission_events"
)

// Mission 状态。
const (
	MissionDraft         = "draft"
	MissionRunning       = "running"
	MissionFinalizing    = "finalizing"
	MissionSucceeded     = "succeeded"
	MissionStoppedBudget = "stopped_budget"
	MissionStoppedTime   = "stopped_time"
	MissionStoppedRounds = "stopped_rounds"
	MissionConverged     = "converged"
	MissionFailed        = "failed"
	MissionKilled        = "killed"
)

// MissionActiveStatuses 视为「进行中」的状态（用于唯一活跃约束与 FindActive）。
var MissionActiveStatuses = []string{MissionDraft, MissionRunning, MissionFinalizing}

// Round 阶段（写入 TopicRound.Phase）。
const (
	PhaseAnalyze  = "analyze"
	PhaseAct      = "act"
	PhaseReflect  = "reflect"
	PhaseCheck    = "check"
	PhaseFinalize = "finalize"
)

// 验收标准状态。
const (
	CriterionPending = "pending"
	CriterionPass    = "pass"
	CriterionPartial = "partial"
	CriterionFail    = "fail"
)

// 落库存储方式。
const (
	DeliverStorageTopicDoc = "topic_doc"
	DeliverStorageRepoFile = "repo_file"
	DeliverStorageBoth     = "both"
)

// MissionEvent 语义事件类型（驱动四高度日志）。
const (
	MEvRoundStart    = "round.start"
	MEvTurnStart     = "turn.start"
	MEvToolSummary   = "tool.summary"
	MEvReflect       = "reflect"
	MEvCriticVerdict = "critic.verdict"
	MEvAssumption    = "assumption.logged"
	MEvArtifact      = "artifact.updated"
	MEvGateWarning   = "gate.warning"
	MEvError         = "error"
	MEvFinalize      = "finalize"
	MEvDone          = "mission.done"
)

// MissionContext 自治任务的上下文范围（工程/仓库/要读的文档）。
type MissionContext struct {
	ProjectID string   `bson:"projectId,omitempty" json:"projectId,omitempty"`
	Workdir   string   `bson:"workdir,omitempty" json:"workdir,omitempty"`
	Branch    string   `bson:"branch,omitempty" json:"branch,omitempty"`
	ReadPaths []string `bson:"readPaths,omitempty" json:"readPaths,omitempty"`
}

// Gates 三重闸门 + 停滞/收尾预留（停机契约）。
type Gates struct {
	MaxCostUSD         float64 `bson:"maxCostUSD" json:"maxCostUSD"`
	MaxTokens          int     `bson:"maxTokens,omitempty" json:"maxTokens,omitempty"`
	MaxWallClockMs     int64   `bson:"maxWallClockMs,omitempty" json:"maxWallClockMs,omitempty"`
	MaxRounds          int     `bson:"maxRounds" json:"maxRounds"`
	StagnationRounds   int     `bson:"stagnationRounds" json:"stagnationRounds"`     // 连续 N 轮无提升即停，默认 3
	ReserveForFinalUSD float64 `bson:"reserveForFinalUSD" json:"reserveForFinalUSD"` // 收尾预留，默认 maxCostUSD*0.1
}

// Consumed 实时用量（每轮回写，前端据此展示剩余额度）。
type Consumed struct {
	Rounds    int       `bson:"rounds" json:"rounds"`
	CostUSD   float64   `bson:"costUSD" json:"costUSD"`
	Tokens    int       `bson:"tokens" json:"tokens"`
	ElapsedMs int64     `bson:"elapsedMs" json:"elapsedMs"`
	UpdatedAt time.Time `bson:"updatedAt,omitempty" json:"updatedAt,omitempty"`
}

// Criterion 一条验收标准（既是成功判据，也是 Critic 评分项）。
type Criterion struct {
	ID       string `bson:"id" json:"id"`
	Text     string `bson:"text" json:"text"`
	Status   string `bson:"status" json:"status"` // pending|pass|partial|fail
	Evidence string `bson:"evidence,omitempty" json:"evidence,omitempty"`
}

// Assumption 决策点上 AI 自行采纳的推荐方案（零接管的记账）。
type Assumption struct {
	Round      int       `bson:"round" json:"round"`
	Question   string    `bson:"question" json:"question"`
	Options    []string  `bson:"options,omitempty" json:"options,omitempty"`
	Chosen     string    `bson:"chosen" json:"chosen"`
	Rationale  string    `bson:"rationale,omitempty" json:"rationale,omitempty"`
	Reversible bool      `bson:"reversible" json:"reversible"`
	At         time.Time `bson:"at,omitempty" json:"at,omitempty"`
}

// Verdict Critic 最终结构化结论。
type Verdict struct {
	Met           bool     `bson:"met" json:"met"`
	Score         float64  `bson:"score" json:"score"`
	Summary       string   `bson:"summary,omitempty" json:"summary,omitempty"`
	Gaps          []string `bson:"gaps,omitempty" json:"gaps,omitempty"`
	OpenQuestions []string `bson:"openQuestions,omitempty" json:"openQuestions,omitempty"`
}

// DeliverableRef 指向产出的 Doc/Artifact 或落库文件。
type DeliverableRef struct {
	Kind     string `bson:"kind" json:"kind"` // document|artifact|repo_file
	ID       string `bson:"id,omitempty" json:"id,omitempty"`
	Title    string `bson:"title" json:"title"`
	RepoPath string `bson:"repoPath,omitempty" json:"repoPath,omitempty"`
	Primary  bool   `bson:"primary" json:"primary"`
}

// DeliverableTarget 交付格式与落库位置（用户在 Brief 选择）。
type DeliverableTarget struct {
	Format   string   `bson:"format" json:"format"`   // markdown|html
	Storage  string   `bson:"storage" json:"storage"` // topic_doc|repo_file|both
	RepoPath string   `bson:"repoPath,omitempty" json:"repoPath,omitempty"`
	SavedTo  []string `bson:"savedTo,omitempty" json:"savedTo,omitempty"` // 实际落库结果，收尾后回写
}

// Mission = topic_missions。
type Mission struct {
	MissionID    string            `bson:"missionId" json:"missionId"`
	TopicID      string            `bson:"topicId" json:"topicId"`
	RoomID       string            `bson:"roomId" json:"roomId"`
	OwnerUserID  string            `bson:"ownerUserId" json:"ownerUserId"`
	Goal         string            `bson:"goal" json:"goal"`
	Provider     string            `bson:"provider" json:"provider"`     // claude|codex
	RoleDefID    string            `bson:"roleDefId" json:"roleDefId"`   // 可选角色；空 = 原生能力（无角色 persona）
	Context      MissionContext    `bson:"context" json:"context"`
	Acceptance   []Criterion       `bson:"acceptance" json:"acceptance"`
	Gates        Gates             `bson:"gates" json:"gates"`
	Consumed     Consumed          `bson:"consumed" json:"consumed"`
	Deliverable  DeliverableTarget `bson:"deliverable" json:"deliverable"`
	NotifyOn     []string          `bson:"notifyOn,omitempty" json:"notifyOn,omitempty"`
	Status       string            `bson:"status" json:"status"`
	Verdict      *Verdict          `bson:"verdict,omitempty" json:"verdict,omitempty"`
	Assumptions  []Assumption      `bson:"assumptions,omitempty" json:"assumptions,omitempty"`
	Deliverables []DeliverableRef  `bson:"deliverables,omitempty" json:"deliverables,omitempty"`
	ScheduledAt  *time.Time        `bson:"scheduledAt,omitempty" json:"scheduledAt,omitempty"`
	StartedAt    *time.Time        `bson:"startedAt,omitempty" json:"startedAt,omitempty"`
	Deadline     *time.Time        `bson:"deadline,omitempty" json:"deadline,omitempty"`
	FinishedAt   *time.Time        `bson:"finishedAt,omitempty" json:"finishedAt,omitempty"`
	CreatedAt    time.Time         `bson:"createdAt" json:"createdAt"`
	UpdatedAt    time.Time         `bson:"updatedAt" json:"updatedAt"`
}

// MissionEvent = topic_mission_events（轻量语义事件，永久持久化、断点续传）。
// Seq 由本机 bridge 的 journal 游标分配，单调递增；(missionId, seq) 唯一 → 重连补传幂等。
type MissionEvent struct {
	MissionID string    `bson:"missionId" json:"missionId"`
	TopicID   string    `bson:"topicId" json:"topicId"`
	Seq       int64     `bson:"seq" json:"seq"`
	Round     int       `bson:"round" json:"round"`
	Type      string    `bson:"type" json:"type"`
	Payload   any       `bson:"payload,omitempty" json:"payload,omitempty"`
	At        time.Time `bson:"at" json:"at"`
}
