package workbench

import (
	"context"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	platformtypes "gateai_aicp/apps/backend/internal/types"
)

func (s *BoardService) WithBugs(store repo.WorkbenchBoardBugRepository) *BoardService {
	s.bugs = store
	return s
}

func bugBoardStatus(raw string) (BoardStatus, bool) {
	switch raw {
	case platformtypes.BugStatusNew, platformtypes.BugStatusReopened, platformtypes.BugStatusSuspended:
		return BoardPending, true
	case platformtypes.BugStatusHandling:
		return BoardInProgress, true
	case platformtypes.BugStatusResolved:
		return BoardPendingReview, true
	case platformtypes.BugStatusClosed:
		return BoardCompleted, true
	default:
		return "", false
	}
}

func bugBoardPriority(raw string) string {
	switch raw {
	case platformtypes.BugSeverityBlocker:
		return "P0"
	case platformtypes.BugSeverityCritical:
		return "P1"
	case platformtypes.BugSeverityMajor:
		return "P2"
	case platformtypes.BugSeverityMinor:
		return "P3"
	case platformtypes.BugSeverityTrivial:
		return "P4"
	default:
		return "P3"
	}
}

// Bugs are read independently; requirement groups share the existing board sort
// while card order inside each group keeps tasks first. Continuation pages count all Bugs but only the first page
// delivers them, preserving the existing task cursor contract.
func (s *BoardService) attachBugs(ctx context.Context, userID string, columns []BoardColumnDTO, now time.Time, filter platformtypes.WorkbenchBoardFilter, includeCards bool) error {
	if s.bugs == nil || (filter.QuickFilter != platformtypes.WorkbenchQuickFilterAll && filter.QuickFilter != platformtypes.WorkbenchQuickFilterBug) {
		return nil
	}
	rows, err := s.bugs.FindBoardBugs(ctx, userID, completedBoardSince(now))
	if err != nil {
		return err
	}
	byStatus := make(map[BoardStatus][]BoardCardDTO)
	seen := make(map[string]bool)
	for _, row := range rows {
		id := value(row.BugID)
		if id == "" {
			id = strings.TrimSpace(row.ID)
		}
		status, valid := bugBoardStatus(value(row.BugStatus))
		if !valid || id == "" || seen[id] {
			continue
		}
		if status == BoardCompleted && (row.CompletedAt == nil || row.CompletedAt.Before(completedBoardSince(now))) {
			continue
		}
		seen[id] = true
		row.WorkItemType = "bug"
		row.BugID = &id
		card := boardCard(row, status)
		card.ID = "bug:" + id
		card.Priority = bugBoardPriority(value(row.BugSeverity))
		card.HasMaterials = false
		card.TaskProgress = nil
		byStatus[status] = append(byStatus[status], card)
	}
	for i := range columns {
		column := &columns[i]
		cards := byStatus[column.Status]
		column.Count += len(cards)
		setWorkbenchGroupSortKeys(column.Groups, now)
		if !includeCards || len(cards) == 0 {
			continue
		}
		sort.SliceStable(cards, func(i, j int) bool {
			if cards[i].Priority != cards[j].Priority {
				return cards[i].Priority < cards[j].Priority
			}
			return cards[i].Bug.ID < cards[j].Bug.ID
		})
		production := BoardGroupDTO{Kind: "production_bug", RequirementTitle: "生产BUG", Cards: []BoardCardDTO{}}
		unlinked := BoardGroupDTO{Kind: "unlinked_bug", RequirementTitle: "未关联需求的非生产BUG", Cards: []BoardCardDTO{}}
		indexes := make(map[string]int)
		for j := range column.Groups {
			if column.Groups[j].RequirementID != "" {
				indexes[column.Groups[j].RequirementID] = j
			}
		}
		for _, card := range cards {
			if card.ParentRequirementID == "" {
				if card.Bug.DiscoveryPhase == "prod" || card.Bug.DiscoveryPhase == "canary" {
					production.Cards = append(production.Cards, card)
				} else {
					unlinked.Cards = append(unlinked.Cards, card)
				}
				continue
			}
			j, exists := indexes[card.ParentRequirementID]
			if !exists {
				j = len(column.Groups)
				indexes[card.ParentRequirementID] = j
				column.Groups = append(column.Groups, BoardGroupDTO{Kind: "requirement", RequirementID: card.ParentRequirementID, RequirementTitle: card.ParentRequirementTitle, Cards: []BoardCardDTO{}})
			}
			column.Groups[j].Cards = append(column.Groups[j].Cards, card)
		}
		setWorkbenchGroupSortKeys(column.Groups, now)
		sort.SliceStable(column.Groups, func(i, j int) bool {
			return compareBoardSortTuple(*column.Groups[i].SortKey, *column.Groups[j].SortKey) < 0
		})
		if len(production.Cards) > 0 {
			column.Groups = append([]BoardGroupDTO{production}, column.Groups...)
		}
		if len(unlinked.Cards) > 0 {
			column.Groups = append(column.Groups, unlinked)
		}
	}
	return nil
}

// A task-bearing group keeps its first task as anchor. Bug-only groups use the
// earliest Bug under the existing board comparator, independently of severity.
func setWorkbenchGroupSortKeys(groups []BoardGroupDTO, now time.Time) {
	for i := range groups {
		group := &groups[i]
		var anchor *platformtypes.WorkbenchSortTuple
		for _, card := range group.Cards {
			key := boardCardSortTuple(card, now)
			if card.Kind != "bug" {
				anchor = &key
				break
			}
			key.ID = card.Bug.ID
			if anchor == nil || compareBoardSortTuple(key, *anchor) < 0 {
				anchor = &key
			}
		}
		group.SortKey = anchor
	}
}
