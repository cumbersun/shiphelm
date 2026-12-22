package types

import "time"

// Source: .ray/docs/traces/FEAT-a9c8-workbench-filter-display.md and
// docs/specs/FEAT-a9c8-workbench-filter-display.spec.md.

type WorkbenchQuickFilter string

const (
	WorkbenchQuickFilterAll         WorkbenchQuickFilter = "all"
	WorkbenchQuickFilterTask        WorkbenchQuickFilter = "task"
	WorkbenchQuickFilterBug         WorkbenchQuickFilter = "bug"
	WorkbenchQuickFilterUnscheduled WorkbenchQuickFilter = "unscheduled"
	WorkbenchQuickFilterOverdue     WorkbenchQuickFilter = "overdue"
	WorkbenchQuickFilterDueToday    WorkbenchQuickFilter = "due_today"
	WorkbenchQuickFilterStartsToday WorkbenchQuickFilter = "starts_today"
)

// WorkbenchBoardFilter carries the same normalized filter through counts,
// page reads and requirement sibling expansion.
type WorkbenchBoardFilter struct {
	CurrentStageOnly   bool
	QuickFilter        WorkbenchQuickFilter
	FilterReferenceDay time.Time
	// SortReferenceDay preserves the board sorting date independently of the completion window.
	SortReferenceDay time.Time
}
