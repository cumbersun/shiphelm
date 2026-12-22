package types

// Source: PRD-个人工作台 (1).md §6.2 and
// docs/specs/FIX-4e91-workbench-column-sorting.spec.md.

const WorkbenchSortCursorVersion = 3

type WorkbenchSortTuple struct {
	ReferenceDay     string `json:"referenceDay"`
	ActionRank       int    `json:"actionRank"`
	UrgencyRank      int    `json:"urgencyRank"`
	TaskPriorityRank int    `json:"taskPriorityRank"`
	TargetDate       string `json:"targetDate,omitempty"`
	CreatedAt        string `json:"createdAt,omitempty"`
	OverdueRank      int    `json:"overdueRank"`
	UnscheduledRank  int    `json:"unscheduledRank"`
	DistanceDays     int64  `json:"distanceDays"`
	SortDate         string `json:"sortDate,omitempty"`
	ID               string `json:"id"`
}
