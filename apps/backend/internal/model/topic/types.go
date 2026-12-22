// Package topic holds the MongoDB document models for the 协作(Topic) module,
// migrated from Pilot(Orbit)'s NestJS/Mongoose topic schemas. bson tags mirror the
// original field names so the same `ai_product` database stays compatible.
//
// Channel scope keeps project/flow fields out, but retains capability scope as the
// shared expansion point for skills / Atlas / MCP / RAG in Topic execution.
package topic

import "time"

// ContextSearch is a deterministic, disposable search derivative. It is kept
// in the source Mongo document but never exposed through Topic JSON APIs.
type ContextSearch struct {
	Terms           string    `bson:"terms" json:"-"`
	ExactTerms      []string  `bson:"exactTerms,omitempty" json:"-"`
	Version         int       `bson:"version" json:"-"`
	ExactVersion    int       `bson:"exactVersion,omitempty" json:"-"`
	SourceUpdatedAt time.Time `bson:"sourceUpdatedAt" json:"-"`
}

// Collection names (unchanged from Pilot).
const (
	CollRooms       = "topic_rooms"
	CollThreads     = "topic_threads"
	CollMessages    = "topic_messages"
	CollRoleDefs    = "topic_role_defs"
	CollDocuments   = "topic_documents"
	CollArtifacts   = "topic_artifacts"
	CollDevSessions = "topic_dev_sessions"
	CollRounds      = "topic_rounds"
)

// Message roles / statuses (mirror topic-types.ts).
const (
	RoleUser         = "user"
	RoleAgent        = "agent"
	RoleOrchestrator = "orchestrator"
	RoleSystem       = "system"

	MsgPending   = "pending"
	MsgStreaming = "streaming"
	MsgCompleted = "completed"
	MsgAborted   = "aborted"
	MsgFailed    = "failed"

	RoundPlanning = "planning"
	RoundRunning  = "running"
	RoundWaiting  = "waiting_user"
	RoundComplete = "completed"
	RoundAborted  = "aborted"
	RoundFailed   = "failed"
)

// ToolPolicy 工具策略：tools 为联合类型（"none"|"default"|[]string），用 any 承接。
type ToolPolicy struct {
	Tools              any      `bson:"tools" json:"tools"`
	AllowWorkdirAccess bool     `bson:"allowWorkdirAccess" json:"allowWorkdirAccess"`
	Skills             []string `bson:"skills" json:"skills"`
}

// CapabilityScope describes which external/contextual capabilities are available
// to a Room/Topic/Turn. It intentionally stays lightweight so Bridge can merge and
// interpret it locally.
type CapabilityScope struct {
	Skills       []string `bson:"skills,omitempty" json:"skills,omitempty"`
	MCPServerIDs []string `bson:"mcpServerIds,omitempty" json:"mcpServerIds,omitempty"`
	RAGEnabled   bool     `bson:"ragEnabled,omitempty" json:"ragEnabled,omitempty"`
	AtlasIDs     []string `bson:"atlasIds,omitempty" json:"atlasIds,omitempty"`
}

// ThreadOrigin 标识话题来源：个人自建(personal) 或 从需求任务派生(requirement)。
// 来源真源在需求侧；这里的需求/卡片字段为只读显示快照，打开话题时刷新即可。
// 详见 docs/topic/MVP-需求与设计.md。
type ThreadOrigin struct {
	Type               string `bson:"type" json:"type"` // personal|requirement
	RequirementID      string `bson:"requirementId,omitempty" json:"requirementId,omitempty"`
	RequirementNo      string `bson:"requirementNo,omitempty" json:"requirementNo,omitempty"`
	NodeID             string `bson:"nodeId,omitempty" json:"nodeId,omitempty"`
	CardTitle          string `bson:"cardTitle,omitempty" json:"cardTitle,omitempty"`
	PhaseCode          string `bson:"phaseCode,omitempty" json:"phaseCode,omitempty"`
	CardStatusSnapshot string `bson:"cardStatusSnapshot,omitempty" json:"cardStatusSnapshot,omitempty"`
	ProjectID          string `bson:"projectId,omitempty" json:"projectId,omitempty"`
}

// RoomMember 房间内的 AI agent 实例。
type RoomMember struct {
	AgentID              string     `bson:"agentId" json:"agentId"`
	RoleDefID            string     `bson:"roleDefId" json:"roleDefId"`
	DisplayName          string     `bson:"displayName" json:"displayName"`
	Avatar               string     `bson:"avatar,omitempty" json:"avatar,omitempty"`
	ToolPolicy           ToolPolicy `bson:"toolPolicy" json:"toolPolicy"`
	IsCustom             bool       `bson:"isCustom" json:"isCustom"`
	CustomPromptOverride string     `bson:"customPromptOverride,omitempty" json:"customPromptOverride,omitempty"`
	JoinedAt             time.Time  `bson:"joinedAt" json:"joinedAt"`
}

// Collaborator 真人团队成员（workspace.md §3）。
type Collaborator struct {
	UserID      string     `bson:"userId" json:"userId"`
	DisplayName string     `bson:"displayName" json:"displayName"`
	ProjectRole string     `bson:"projectRole" json:"projectRole"` // owner|editor|viewer
	Title       string     `bson:"title,omitempty" json:"title,omitempty"`
	JoinedAt    time.Time  `bson:"joinedAt" json:"joinedAt"`
	LastSeenAt  *time.Time `bson:"lastSeenAt,omitempty" json:"lastSeenAt,omitempty"`
}

// OrchestratorConfig 房间编排参数。
type OrchestratorConfig struct {
	MaxRoundsPerTurn   int    `bson:"maxRoundsPerTurn" json:"maxRoundsPerTurn"`
	AllowParallel      bool   `bson:"allowParallel" json:"allowParallel"`
	CustomPromptAppend string `bson:"customPromptAppend,omitempty" json:"customPromptAppend,omitempty"`
}

// RequirementProgress 需求工作站房间的节点聚合进度。
// 按 originRequirementId 实时 join 需求节点状态计算，非持久化（bson:"-"），仅在列房间时按需填充。
type RequirementProgress struct {
	Total   int    `bson:"-" json:"total"`
	Done    int    `bson:"-" json:"done"`
	Active  int    `bson:"-" json:"active"`
	Pending int    `bson:"-" json:"pending"`
	Skipped int    `bson:"-" json:"skipped"`
	Status  string `bson:"-" json:"status"` // 派生主状态：pending|in_progress|completed
}

// Room = topic_rooms（频道 = 无 flow 的 room）。
type Room struct {
	RoomID          string              `bson:"roomId" json:"roomId"`
	Name            string              `bson:"name" json:"name"`
	Description     string              `bson:"description,omitempty" json:"description,omitempty"`
	Icon            string              `bson:"icon,omitempty" json:"icon,omitempty"`
	OwnerID         string              `bson:"ownerId" json:"ownerId"`
	Members         []RoomMember        `bson:"members" json:"members"`
	Collaborators   []Collaborator      `bson:"collaborators" json:"collaborators"`
	Workdir         string              `bson:"workdir,omitempty" json:"workdir,omitempty"`
	Orchestrator    *OrchestratorConfig `bson:"orchestrator,omitempty" json:"orchestrator,omitempty"`
	DefaultMode     string              `bson:"defaultMode" json:"defaultMode"`                             // smart|sequential|mention-only|round-robin
	DefaultProvider string              `bson:"defaultProvider,omitempty" json:"defaultProvider,omitempty"` // claude|codex|cursor|auto
	CapabilityScope *CapabilityScope    `bson:"capabilityScope,omitempty" json:"capabilityScope,omitempty"`
	// OriginRequirementID 当频道由某需求的「进入工作站」懒创建时，记录其所属需求 ID，用于复用同一需求的频道。
	OriginRequirementID string     `bson:"originRequirementId,omitempty" json:"originRequirementId,omitempty"`
	TopicCount          int        `bson:"topicCount" json:"topicCount"`
	Archived            bool       `bson:"archived" json:"archived"`
	Status              string     `bson:"status" json:"status"` // planning|active|paused|done|archived
	Tags                []string   `bson:"tags" json:"tags"`
	PinnedBy            []string   `bson:"pinnedBy" json:"pinnedBy"`
	LastActivityAt      *time.Time `bson:"lastActivityAt,omitempty" json:"lastActivityAt,omitempty"`
	CreatedAt           time.Time  `bson:"createdAt" json:"createdAt"`
	UpdatedAt           time.Time  `bson:"updatedAt" json:"updatedAt"`
	// RequirementProgress 仅当房间由需求派生(originRequirementId 非空)时填充，反映需求节点聚合进度。非持久化。
	RequirementProgress *RequirementProgress `bson:"-" json:"requirementProgress,omitempty"`
}

// Thread = topic_threads（房间内的主题对话串）。
type Thread struct {
	TopicID            string           `bson:"topicId" json:"topicId"`
	RoomID             string           `bson:"roomId" json:"roomId"`
	Title              string           `bson:"title" json:"title"`
	Summary            string           `bson:"summary,omitempty" json:"summary,omitempty"`
	Status             string           `bson:"status" json:"status"` // active|archived
	MessageCount       int              `bson:"messageCount" json:"messageCount"`
	TotalCostUSD       float64          `bson:"totalCostUSD" json:"totalCostUSD"`
	TotalTokens        int              `bson:"totalTokens" json:"totalTokens"`
	LastMessageAt      *time.Time       `bson:"lastMessageAt,omitempty" json:"lastMessageAt,omitempty"`
	Provider           string           `bson:"provider" json:"provider"`
	CapabilityScope    *CapabilityScope `bson:"capabilityScope,omitempty" json:"capabilityScope,omitempty"`
	ProviderRequested  string           `bson:"providerRequested,omitempty" json:"providerRequested,omitempty"`
	ProviderResolvedAt *time.Time       `bson:"providerResolvedAt,omitempty" json:"providerResolvedAt,omitempty"`
	// Origin 话题来源（个人自建 / 需求任务派生）。nil 视为个人会话。
	Origin *ThreadOrigin `bson:"origin,omitempty" json:"origin,omitempty"`
	// LiveCardStatus 该会话对应需求节点的实时生命周期状态(pending|active|done|skipped)，
	// 按 origin.nodeId 实时 join 需求节点得到，覆盖 origin.cardStatusSnapshot 的陈旧快照。非持久化。
	LiveCardStatus string    `bson:"-" json:"liveCardStatus,omitempty"`
	CreatedAt      time.Time `bson:"createdAt" json:"createdAt"`
	UpdatedAt      time.Time `bson:"updatedAt" json:"updatedAt"`
}

// ToolCallRecord 一次工具调用记录。
type ToolCallRecord struct {
	ToolUseID string      `bson:"toolUseId" json:"toolUseId"`
	Name      string      `bson:"name" json:"name"`
	Input     any         `bson:"input" json:"input"`
	Result    *ToolResult `bson:"result,omitempty" json:"result,omitempty"`
}

// ToolResult 工具结果摘要。
type ToolResult struct {
	IsError bool   `bson:"isError,omitempty" json:"isError,omitempty"`
	Preview string `bson:"preview,omitempty" json:"preview,omitempty"`
}

// Reaction 单条消息上某 emoji 的回应聚合。
type Reaction struct {
	Emoji   string   `bson:"emoji" json:"emoji"`
	UserIDs []string `bson:"userIds" json:"userIds"`
}

// Usage token 用量。
type Usage struct {
	Input      int `bson:"input" json:"input"`
	Output     int `bson:"output" json:"output"`
	CacheRead  int `bson:"cacheRead,omitempty" json:"cacheRead,omitempty"`
	CacheWrite int `bson:"cacheWrite,omitempty" json:"cacheWrite,omitempty"`
}

// MessageMeta 消息元数据（成本/时长/用量）。
type MessageMeta struct {
	SessionID  string     `bson:"sessionId,omitempty" json:"sessionId,omitempty"`
	CostUSD    float64    `bson:"costUSD,omitempty" json:"costUSD,omitempty"`
	DurationMs int64      `bson:"durationMs,omitempty" json:"durationMs,omitempty"`
	Usage      *Usage     `bson:"usage,omitempty" json:"usage,omitempty"`
	AbortedAt  *time.Time `bson:"abortedAt,omitempty" json:"abortedAt,omitempty"`
	Warning    string     `bson:"warning,omitempty" json:"warning,omitempty"`
}

// ChoiceAnswer records a user's answer to an interactive choices block.
type ChoiceAnswer struct {
	MessageID  string    `bson:"messageId" json:"messageId"`
	BlockIndex int       `bson:"blockIndex" json:"blockIndex"`
	Values     []string  `bson:"values" json:"values"`
	UserID     string    `bson:"userId" json:"userId"`
	AnsweredAt time.Time `bson:"answeredAt" json:"answeredAt"`
}

// AttachedDocRef 用户消息附带的会话文档引用（仅用于对话回显；文档正文已注入对应 turn 的上下文）。
type AttachedDocRef struct {
	DocID string `bson:"docId" json:"docId"`
	Title string `bson:"title" json:"title"`
}

// Message = topic_messages。
type Message struct {
	MessageID        string   `bson:"messageId" json:"messageId"`
	TopicID          string   `bson:"topicId" json:"topicId"`
	RoomID           string   `bson:"roomId" json:"roomId"`
	Role             string   `bson:"role" json:"role"` // user|agent|orchestrator|system
	AgentID          string   `bson:"agentId,omitempty" json:"agentId,omitempty"`
	AuthorUserID     string   `bson:"authorUserId,omitempty" json:"authorUserId,omitempty"`
	AuthorName       string   `bson:"authorName,omitempty" json:"authorName,omitempty"`
	MentionedUserIDs []string `bson:"mentionedUserIds,omitempty" json:"mentionedUserIds,omitempty"`
	// AttachedDocs 该用户消息发送时勾选的关联文档（docId+title），供前端在对话气泡里回显；正文已注入 turn 上下文。
	AttachedDocs     []AttachedDocRef `bson:"attachedDocs,omitempty" json:"attachedDocs,omitempty"`
	AgentDisplayName string           `bson:"agentDisplayName,omitempty" json:"agentDisplayName,omitempty"`
	SelectionReason  string           `bson:"selectionReason,omitempty" json:"selectionReason,omitempty"`
	Content          string           `bson:"content" json:"content"`
	ToolCalls        []ToolCallRecord `bson:"toolCalls" json:"toolCalls"`
	Meta             *MessageMeta     `bson:"meta,omitempty" json:"meta,omitempty"`
	Status           string           `bson:"status" json:"status"`
	Error            string           `bson:"error,omitempty" json:"error,omitempty"`
	RoundID          string           `bson:"roundId,omitempty" json:"roundId,omitempty"`
	// ParentMessageID 必须可被 {parentMessageId:null} 命中：用指针、bson 不带 omitempty，顶层消息写 nil。
	ParentMessageID *string        `bson:"parentMessageId" json:"parentMessageId"`
	ReplyCount      int            `bson:"replyCount" json:"replyCount"`
	LastReplyAt     *time.Time     `bson:"lastReplyAt,omitempty" json:"lastReplyAt,omitempty"`
	Reactions       []Reaction     `bson:"reactions" json:"reactions"`
	ClaudeSessionID string         `bson:"claudeSessionId,omitempty" json:"claudeSessionId,omitempty"`
	ChoiceAnswers   []ChoiceAnswer `bson:"choiceAnswers,omitempty" json:"choiceAnswers,omitempty"`
	CreatedAt       time.Time      `bson:"createdAt" json:"createdAt"`
	UpdatedAt       time.Time      `bson:"updatedAt" json:"updatedAt"`
}

// TopicRound is the durable orchestration state for a user-triggered Topic round.
// The browser still drives local bridge execution, but the backend is the source
// of truth for active/waiting/completed status and persisted choice answers.
type TopicRound struct {
	RoundID          string         `bson:"roundId" json:"roundId"`
	TopicID          string         `bson:"topicId" json:"topicId"`
	RoomID           string         `bson:"roomId" json:"roomId"`
	Mode             string         `bson:"mode" json:"mode"`
	Status           string         `bson:"status" json:"status"`
	DriverUserID     string         `bson:"driverUserId,omitempty" json:"driverUserId,omitempty"`
	UserMessageID    string         `bson:"userMessageId,omitempty" json:"userMessageId,omitempty"`
	ParentMessageID  string         `bson:"parentMessageId,omitempty" json:"parentMessageId,omitempty"`
	Plan             any            `bson:"plan,omitempty" json:"plan,omitempty"`
	Parallel         bool           `bson:"parallel" json:"parallel"`
	RemainingTurns   []any          `bson:"remainingTurns,omitempty" json:"remainingTurns,omitempty"`
	WaitingMessageID string         `bson:"waitingMessageId,omitempty" json:"waitingMessageId,omitempty"`
	WaitingAgentID   string         `bson:"waitingAgentId,omitempty" json:"waitingAgentId,omitempty"`
	WaitingChoices   map[string]any `bson:"waitingChoices,omitempty" json:"waitingChoices,omitempty"`
	ChoiceAnswers    []ChoiceAnswer `bson:"choiceAnswers,omitempty" json:"choiceAnswers,omitempty"`
	// Discussion 仅 free-discussion 模式使用：记录本轮"反应循环"的预算计数，
	// 用于后端裁决 @ 提及触发的追加发言是否放行，防止无止境来回。
	Discussion *DiscussionState `bson:"discussion,omitempty" json:"discussion,omitempty"`
	CreatedAt  time.Time        `bson:"createdAt" json:"createdAt"`
	UpdatedAt  time.Time        `bson:"updatedAt" json:"updatedAt"`
}

// DiscussionState free-discussion 模式的反应预算状态（存在 round 上，后端为唯一权威）。
//   - ReactiveTurnsUsed：本轮已放行的反应 turn 总数（硬上限）。
//   - Depth：已发生的反应裁决波数（反应链深度上限）。
//   - ReactionsByAgent：每个角色被再次触发的次数（单角色上限）。
//   - TriggeredKeys：已触发过的 "targetAgentId|sourceMessageId" 去重键，避免同一提及重复触发。
type DiscussionState struct {
	ReactiveTurnsUsed int            `bson:"reactiveTurnsUsed" json:"reactiveTurnsUsed"`
	Depth             int            `bson:"depth" json:"depth"`
	ReactionsByAgent  map[string]int `bson:"reactionsByAgent,omitempty" json:"reactionsByAgent,omitempty"`
	TriggeredKeys     []string       `bson:"triggeredKeys,omitempty" json:"triggeredKeys,omitempty"`
}

// RoleDef = topic_role_defs（AI 角色定义）。
type RoleDef struct {
	RoleDefID         string     `bson:"roleDefId" json:"roleDefId"`
	Name              string     `bson:"name" json:"name"`
	Description       string     `bson:"description" json:"description"`
	Avatar            string     `bson:"avatar,omitempty" json:"avatar,omitempty"`
	SystemPrompt      string     `bson:"systemPrompt" json:"systemPrompt"`
	DefaultToolPolicy ToolPolicy `bson:"defaultToolPolicy" json:"defaultToolPolicy"`
	Source            string     `bson:"source" json:"source"` // builtin|user
	OwnerID           string     `bson:"ownerId,omitempty" json:"ownerId,omitempty"`
	ForkedFrom        string     `bson:"forkedFrom,omitempty" json:"forkedFrom,omitempty"`
	Version           string     `bson:"version" json:"version"`
	Category          string     `bson:"category" json:"category"`
	CreatedAt         time.Time  `bson:"createdAt" json:"createdAt"`
	UpdatedAt         time.Time  `bson:"updatedAt" json:"updatedAt"`
}

// Doc = topic_documents（Topic 文档库）。
type Doc struct {
	DocID           string         `bson:"docId" json:"docId"`
	TopicID         string         `bson:"topicId" json:"topicId"`
	RoomID          string         `bson:"roomId" json:"roomId"`
	Visibility      string         `bson:"visibility" json:"visibility"` // shared|private
	CreatedByUserID string         `bson:"createdByUserId,omitempty" json:"createdByUserId,omitempty"`
	Title           string         `bson:"title" json:"title"`
	Content         string         `bson:"content" json:"content"`
	SourceMessageID string         `bson:"sourceMessageId,omitempty" json:"sourceMessageId,omitempty"`
	DeliverableType string         `bson:"deliverableType,omitempty" json:"deliverableType,omitempty"`
	Version         int            `bson:"version" json:"version"`
	HumanEdited     bool           `bson:"humanEdited" json:"humanEdited"`
	CreatedAt       time.Time      `bson:"createdAt" json:"createdAt"`
	UpdatedAt       time.Time      `bson:"updatedAt" json:"updatedAt"`
	ContextSearch   *ContextSearch `bson:"contextSearch,omitempty" json:"-"`
}

// Artifact = topic_artifacts（可运行的临时 HTML 产物）。
// HTML 真文件落在用户本机 bridge artifact 目录；Content 作为预览/复制的同步副本。
type Artifact struct {
	ArtifactID         string         `bson:"artifactId" json:"artifactId"`
	TopicID            string         `bson:"topicId" json:"topicId"`
	RoomID             string         `bson:"roomId" json:"roomId"`
	OwnerUserID        string         `bson:"ownerUserId" json:"ownerUserId"`
	Kind               string         `bson:"kind" json:"kind"` // html
	Title              string         `bson:"title" json:"title"`
	SourceMessageID    string         `bson:"sourceMessageId,omitempty" json:"sourceMessageId,omitempty"`
	SourceAgentID      string         `bson:"sourceAgentId,omitempty" json:"sourceAgentId,omitempty"`
	DeliverableType    string         `bson:"deliverableType,omitempty" json:"deliverableType,omitempty"`
	StorageKey         string         `bson:"storageKey,omitempty" json:"storageKey,omitempty"`
	Content            string         `bson:"content,omitempty" json:"-"` // 小型 HTML 正文内联存库（供 /source 预览；列表不外发）
	WorkdirPath        string         `bson:"workdirPath,omitempty" json:"workdirPath,omitempty"`
	EntryFile          string         `bson:"entryFile" json:"entryFile"`
	Size               int64          `bson:"size" json:"size"`
	SHA256             string         `bson:"sha256,omitempty" json:"sha256,omitempty"`
	Status             string         `bson:"status" json:"status"`         // streaming|ready|failed|stale
	Visibility         string         `bson:"visibility" json:"visibility"` // shared|private
	Pinned             bool           `bson:"pinned" json:"pinned"`
	ExpiresAt          *time.Time     `bson:"expiresAt,omitempty" json:"expiresAt,omitempty"`
	VersionGroupID     string         `bson:"versionGroupId,omitempty" json:"versionGroupId,omitempty"`
	PreviousArtifactID string         `bson:"previousArtifactId,omitempty" json:"previousArtifactId,omitempty"`
	VersionNumber      int            `bson:"versionNumber" json:"versionNumber"`
	CreatedAt          time.Time      `bson:"createdAt" json:"createdAt"`
	UpdatedAt          time.Time      `bson:"updatedAt" json:"updatedAt"`
	ContextSearch      *ContextSearch `bson:"contextSearch,omitempty" json:"-"`
}

// ───────────────────────── DevSession（开发会话，Mode A） ─────────────────────────
// 云端只存「会话/单元元数据」；git 实时状态由本机 bridge 计算，不入库。
// bson 字段对齐 Pilot topic-dev-session schema，沿用 ai_product 数据库。

// DevDiffStat 改动量统计。
type DevDiffStat struct {
	Files      int `bson:"files" json:"files"`
	Insertions int `bson:"insertions" json:"insertions"`
	Deletions  int `bson:"deletions" json:"deletions"`
}

// DevCommitRecord 一次提交记录。
type DevCommitRecord struct {
	SHA     string    `bson:"sha" json:"sha"`
	Message string    `bson:"message" json:"message"`
	At      time.Time `bson:"at" json:"at"`
}

// DevPullRequest PR 记录。
type DevPullRequest struct {
	Provider  string    `bson:"provider,omitempty" json:"provider,omitempty"`
	Number    int       `bson:"number" json:"number"`
	URL       string    `bson:"url" json:"url"`
	Title     string    `bson:"title" json:"title"`
	State     string    `bson:"state" json:"state"`
	CreatedAt time.Time `bson:"createdAt" json:"createdAt"`
}

// DevMergeRecord 合并记录。
type DevMergeRecord struct {
	Target   string    `bson:"target" json:"target"`
	Strategy string    `bson:"strategy" json:"strategy"`
	Commit   string    `bson:"commit" json:"commit"`
	Pushed   bool      `bson:"pushed" json:"pushed"`
	At       time.Time `bson:"at" json:"at"`
}

// DevWorkUnit 单个 repo/worktree 工作单元。
type DevWorkUnit struct {
	UnitID          string            `bson:"unitId" json:"unitId"`
	RepoPath        string            `bson:"repoPath" json:"repoPath"`
	RepoLabel       string            `bson:"repoLabel,omitempty" json:"repoLabel,omitempty"`
	Mode            string            `bson:"mode" json:"mode"` // worktree|inline
	WorktreePath    string            `bson:"worktreePath,omitempty" json:"worktreePath,omitempty"`
	Branch          string            `bson:"branch,omitempty" json:"branch,omitempty"`
	BaseBranch      string            `bson:"baseBranch,omitempty" json:"baseBranch,omitempty"`
	AssignedAgentID string            `bson:"assignedAgentId,omitempty" json:"assignedAgentId,omitempty"`
	Status          string            `bson:"status" json:"status"` // idle|provisioning|coding|review|committing|aborted|failed
	LastDiffStat    *DevDiffStat      `bson:"lastDiffStat,omitempty" json:"lastDiffStat,omitempty"`
	Commits         []DevCommitRecord `bson:"commits,omitempty" json:"commits,omitempty"`
	RemoteBranch    string            `bson:"remoteBranch,omitempty" json:"remoteBranch,omitempty"`
	Ahead           int               `bson:"ahead" json:"ahead"`
	Behind          int               `bson:"behind" json:"behind"`
	PR              *DevPullRequest   `bson:"pr,omitempty" json:"pr,omitempty"`
	Merged          *DevMergeRecord   `bson:"merged,omitempty" json:"merged,omitempty"`
}

// DevSession 一个 topic 的开发会话。
type DevSession struct {
	DevSessionID   string        `bson:"devSessionId" json:"devSessionId"`
	TopicID        string        `bson:"topicId" json:"topicId"`
	RoomID         string        `bson:"roomId" json:"roomId"`
	Provider       string        `bson:"provider,omitempty" json:"provider,omitempty"`
	Status         string        `bson:"status" json:"status"`
	Units          []DevWorkUnit `bson:"units" json:"units"`
	LastActivityAt *time.Time    `bson:"lastActivityAt,omitempty" json:"lastActivityAt,omitempty"`
	CreatedAt      time.Time     `bson:"createdAt" json:"createdAt"`
	UpdatedAt      time.Time     `bson:"updatedAt" json:"updatedAt"`
}
