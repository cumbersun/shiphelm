// Package vibe implements the "Vibe Live" subsystem for the local gateway:
// it monitors local AI tool sessions (Claude Code / Codex / Cursor), gates
// high-risk tool calls behind a synchronous approval flow, tracks usage quota,
// and broadcasts a live snapshot to connected clients over WebSocket.
//
// Ported from Orbit's apps/bridge/src/vibe/* (TypeScript). State is kept
// in-memory; recent sessions / quota / autoApprove are persisted to a small
// JSON file (see store.go). Nothing here touches the business database.
package vibe

// Tool identifies which local AI tool a session/approval belongs to.
type Tool string

const (
	ToolClaude Tool = "claude"
	ToolCodex  Tool = "codex"
	ToolCursor Tool = "cursor"
)

// CurrentTool describes the tool a session is executing right now.
type CurrentTool struct {
	Name      string `json:"name"`
	Summary   string `json:"summary"`
	StartedAt int64  `json:"startedAt"`
	Input     any    `json:"input,omitempty"`
}

// Session is one AI tool run (active or finished).
type Session struct {
	ID             string       `json:"id"`
	Tool           Tool         `json:"tool"`
	ProjectPath    *string      `json:"projectPath"`
	Cwd            *string      `json:"cwd"`
	Title          *string      `json:"title"`
	Status         string       `json:"status"` // active | done | aborted | error
	StartedAt      int64        `json:"startedAt"`
	EndedAt        *int64       `json:"endedAt"`
	Pid            *int         `json:"pid"`
	ParentApp      *string      `json:"parentApp"`
	TotalTokens    int          `json:"totalTokens"`
	ToolUseCount   int          `json:"toolUseCount"`
	CurrentTool    *CurrentTool `json:"currentTool"`
	LastActivityAt int64        `json:"lastActivityAt"`
}

// ApprovalRequest is a pending decision surfaced to the user.
type ApprovalRequest struct {
	ID          string  `json:"id"`
	SessionID   string  `json:"sessionId"`
	Tool        Tool    `json:"tool"`
	RequestedAt int64   `json:"requestedAt"`
	ToolName    string  `json:"toolName"`
	Command     string  `json:"command"`
	Cwd         *string `json:"cwd"`
	Reason      *string `json:"reason"`
	RiskLevel   string  `json:"riskLevel"` // low | medium | high
	RawInput    any     `json:"rawInput"`
}

// QuotaWindow is one rolling usage window (e.g. 5h or 7d).
type QuotaWindow struct {
	Utilization   float64 `json:"utilization"` // 0..1
	ResetAt       *int64  `json:"resetAt"`     // epoch ms
	WindowSeconds *int64  `json:"windowSeconds,omitempty"`
}

// QuotaSnapshot is the usage snapshot for one tool.
type QuotaSnapshot struct {
	Tool      Tool         `json:"tool"`
	PlanType  *string      `json:"planType"`
	FiveHour  *QuotaWindow `json:"fiveHour"`
	SevenDay  *QuotaWindow `json:"sevenDay"`
	UpdatedAt int64        `json:"updatedAt"`
	LastError *string      `json:"lastError"`
}

// Snapshot is the full state pushed to a client on connect.
type Snapshot struct {
	Active         []Session         `json:"active"`
	Approvals      []ApprovalRequest `json:"approvals"`
	Quotas         []QuotaSnapshot   `json:"quotas"`
	Recent         []Session         `json:"recent"`
	ConnectedAt    int64             `json:"connectedAt"`
	AutoApproveAll bool              `json:"autoApproveAll"`
}

// Event is an incremental WS message. Kind selects which field is populated.
type Event struct {
	Kind       string           `json:"kind"`
	Snapshot   *Snapshot        `json:"snapshot,omitempty"`
	Session    *Session         `json:"session,omitempty"`
	Approval   *ApprovalRequest `json:"approval,omitempty"`
	ApprovalID string           `json:"approvalId,omitempty"`
	Decision   string           `json:"decision,omitempty"`
	Quota      *QuotaSnapshot   `json:"quota,omitempty"`
	Recent     []Session        `json:"recent,omitempty"`
	Enabled    *bool            `json:"enabled,omitempty"`
}

// HookToolUse mirrors the {name,input,output} a PreToolUse/PostToolUse carries.
type HookToolUse struct {
	Name   string `json:"name"`
	Input  any    `json:"input,omitempty"`
	Output any    `json:"output,omitempty"`
}

// HookUsage is token usage reported by a hook event.
type HookUsage struct {
	InputTokens  int `json:"inputTokens,omitempty"`
	OutputTokens int `json:"outputTokens,omitempty"`
	Total        int `json:"total,omitempty"`
}

// HookEvent enumerates the lifecycle events a CLI hook reports.
const (
	EventSessionStart = "session_start"
	EventSessionEnd   = "session_end"
	EventUserPrompt   = "user_prompt"
	EventPreToolUse   = "pre_tool_use"
	EventPostToolUse  = "post_tool_use"
	EventStop         = "stop"
	EventError        = "error"
)

// HookPayload is the upstream request body from a CLI hook.
type HookPayload struct {
	Tool        Tool         `json:"tool"`
	Event       string       `json:"event"`
	SessionID   string       `json:"sessionId"`
	Cwd         string       `json:"cwd,omitempty"`
	ProjectPath string       `json:"projectPath,omitempty"`
	Pid         int          `json:"pid,omitempty"`
	ParentApp   string       `json:"parentApp,omitempty"`
	Timestamp   int64        `json:"timestamp,omitempty"`
	ToolUse     *HookToolUse `json:"toolUse,omitempty"`
	Prompt      string       `json:"prompt,omitempty"`
	Usage       *HookUsage   `json:"usage,omitempty"`
	Error       string       `json:"error,omitempty"`
	Title       string       `json:"title,omitempty"`
}

// Decision is the outcome of an approval.
type Decision string

const (
	DecisionAllow   Decision = "allow"
	DecisionDeny    Decision = "deny"
	DecisionAlways  Decision = "always"
	DecisionTimeout Decision = "timeout"
)

// ApprovalResponse is the synchronous reply to a PreToolUse hook.
type ApprovalResponse struct {
	Action string `json:"action"` // allow | deny
	Reason string `json:"reason,omitempty"`
}
