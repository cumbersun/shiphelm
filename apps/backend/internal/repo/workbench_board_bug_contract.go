package repo

import (
	"context"
	"time"
)

// Source: .ray/docs/traces/FEAT-d230-workbench-bugs.md and
// docs/specs/FEAT-d230-workbench-bugs.spec.md.

// WorkbenchBoardBugRepository reads each personal Bug once, independently of
// the number of linked work items. ID and BugID carry the real Bug UUID;
// BugStatus carries its raw platform status. The service maps that status to a
// board column and prefixes the card ID with "bug:" during assembly.
type WorkbenchBoardBugRepository interface {
	FindBoardBugs(ctx context.Context, userID string, completedSince time.Time) ([]WorkbenchBoardRow, error)
}
