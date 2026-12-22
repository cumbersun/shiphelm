package usage

import "time"

// Window 单窗口额度（primary≈5h，secondary≈周）。
type Window struct {
	UsedPercent      float64
	RemainingPercent float64
	WindowMinutes    int
	ResetsAt         *time.Time
	Label            string
}

// ProviderSnapshot 单个 Agent 提供方的额度快照。
type ProviderSnapshot struct {
	Available bool
	PlanType  string
	Primary   *Window
	Secondary *Window
	Source    string
	Message   string
	FetchedAt time.Time
}

// Snapshot 聚合 Claude / Codex / Cursor。
type Snapshot struct {
	Claude ProviderSnapshot
	Codex  ProviderSnapshot
	Cursor ProviderSnapshot
}
