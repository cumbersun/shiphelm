package workbench

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"gateai_aicp/apps/backend/internal/metrics"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/taskprogress"
	platformtypes "gateai_aicp/apps/backend/internal/types"
)

var ErrBoardSnapshotStale = errors.New("BOARD_SNAPSHOT_STALE")

func (s *BoardService) WithRecommendations(enabled bool) *BoardService {
	s.recommendations = enabled
	return s
}

func (s *BoardService) queryRecommendationSnapshot(ctx context.Context, userID string, filters ...platformtypes.WorkbenchQuickFilter) (*BoardResponse, error) {
	started, outcome := time.Now(), "failed"
	defer func() { metrics.ObserveWorkbenchRecommendationQuery("snapshot", outcome, time.Since(started)) }()
	store, ok := s.repo.(repo.BoardRecommendationRepository)
	if !ok {
		return nil, taskprogress.ErrNotConfigured
	}
	var response *BoardResponse
	now := s.now()
	err := store.ReadRecommendationSnapshot(ctx, func(bound repo.WorkbenchBoardRepository) error {
		clone := *s
		clone.repo = bound
		clone.bugs, _ = bound.(repo.WorkbenchBoardBugRepository)
		clone.inRecommendationSnapshot = true
		clone.now = func() time.Time { return now }
		var err error
		response, err = clone.Query(ctx, userID, filters...)
		return err
	})
	if err == nil {
		outcome = "succeeded"
	}
	return response, err
}

func (s *BoardService) attachRecommendations(ctx context.Context, userID string, response *BoardResponse, now time.Time) error {
	store, ok := s.repo.(repo.BoardRecommendationRepository)
	if !ok {
		return taskprogress.ErrNotConfigured
	}
	recommendation, err := store.FindBoardRecommendation(ctx, userID, completedBoardSince(now))
	if err != nil {
		return err
	}
	taskIDs, bugIDs := []string{}, []string{}
	for _, column := range response.Columns {
		for _, group := range column.Groups {
			for _, card := range group.Cards {
				if card.Kind == "bug" && card.Bug != nil {
					bugIDs = append(bugIDs, card.Bug.ID)
				} else {
					taskIDs = append(taskIDs, card.ID)
				}
			}
		}
	}
	progress, err := store.FindBoardBugProgress(ctx, bugIDs)
	if err != nil {
		return err
	}
	executors, err := store.FindBoardExecutors(ctx, taskIDs, bugIDs)
	if err != nil {
		return err
	}
	applyBoardRecommendations(response, userID, recommendation, progress, executors)
	return nil
}

func boardCardObjectKey(card BoardCardDTO) string {
	if card.Bug != nil && card.Kind == "bug" {
		return "bug:" + card.Bug.ID
	}
	return "task:" + card.ID
}

func applyBoardRecommendations(response *BoardResponse, userID string, recommendation taskprogress.Recommendation,
	progress map[string]*taskprogress.BugProgressView, executors map[string][]BoardAssigneeDTO) {
	response.RecommendationVersion = recommendation.Version
	for ci := range response.Columns {
		for gi := range response.Columns[ci].Groups {
			group := &response.Columns[ci].Groups[gi]
			for i := range group.Cards {
				card := &group.Cards[i]
				key := boardCardObjectKey(*card)
				card.RecommendationRank = nil
				if rank := recommendation.Ranks[key]; rank > 0 {
					card.RecommendationRank = &rank
				}
				if card.Bug != nil && card.Kind == "bug" {
					card.BugProgress = progress[card.Bug.ID]
				}
				card.Assignees = orderedBoardExecutors(executors[key], userID)
				card.Assignee = BoardAssigneeDTO{}
				card.AssigneeUserIDs = make([]string, 0, len(card.Assignees))
				for _, executor := range card.Assignees {
					card.AssigneeUserIDs = append(card.AssigneeUserIDs, executor.ID)
				}
				if len(card.Assignees) > 0 {
					card.Assignee = card.Assignees[0]
				}
			}
			// Stable sort preserves the original order among unranked cards.
			sort.SliceStable(group.Cards, func(i, j int) bool {
				a, b := group.Cards[i].RecommendationRank, group.Cards[j].RecommendationRank
				if a == nil {
					return false
				}
				if b == nil {
					return true
				}
				return *a < *b
			})
			for i := range group.Cards {
				order := i
				group.Cards[i].DisplayOrder = &order
			}
		}
		groups := response.Columns[ci].Groups
		// Cards are already sorted, so the first card carries the group's
		// minimum (highest-priority) rank. Unranked groups retain their order.
		bestRank := func(group BoardGroupDTO) *int {
			if len(group.Cards) == 0 {
				return nil
			}
			return group.Cards[0].RecommendationRank
		}
		sort.SliceStable(groups, func(i, j int) bool {
			a, b := bestRank(groups[i]), bestRank(groups[j])
			if a == nil {
				return false
			}
			return b == nil || *a < *b
		})
		for gi := range groups {
			order := gi
			groups[gi].DisplayOrder = &order
		}
	}
	response.BoardVersion = boardRecommendationVersion(response)
}

func orderedBoardExecutors(input []BoardAssigneeDTO, userID string) []BoardAssigneeDTO {
	result := make([]BoardAssigneeDTO, 0, len(input))
	seen := map[string]bool{}
	for _, person := range input {
		if person.ID != "" && !seen[person.ID] {
			seen[person.ID] = true
			result = append(result, person)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].ID == userID {
			return true
		}
		if result[j].ID == userID {
			return false
		}
		return result[i].ID < result[j].ID
	})
	return result
}

func boardRecommendationVersion(response *BoardResponse) string {
	raw, _ := json.Marshal(struct {
		Recommendation   string
		Columns          []BoardColumnDTO
		Filter           platformtypes.WorkbenchQuickFilter
		CurrentStageOnly bool
	}{response.RecommendationVersion, response.Columns, response.snapshotFilter, response.snapshotCurrentStageOnly})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type recommendationCursor struct {
	Version               int                                `json:"v"`
	Status                BoardStatus                        `json:"status"`
	QuickFilter           platformtypes.WorkbenchQuickFilter `json:"quickFilter"`
	BoardVersion          string                             `json:"boardVersion"`
	RecommendationVersion string                             `json:"recommendationVersion"`
	Offset                int                                `json:"offset"`
}

func recommendedColumnPage(response *BoardResponse, status BoardStatus, cursor string, pageSize int, filter platformtypes.WorkbenchQuickFilter) (*BoardColumnPageResponse, error) {
	offset := 0
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		var c recommendationCursor
		if err != nil || json.Unmarshal(raw, &c) != nil || c.Version != 3 || c.Status != status || c.QuickFilter != filter || c.BoardVersion != response.BoardVersion || c.RecommendationVersion != response.RecommendationVersion || c.Offset < 0 {
			return nil, ErrBoardSnapshotStale
		}
		offset = c.Offset
	}
	for _, column := range response.Columns {
		if column.Status != status {
			continue
		}
		page := column
		page.Groups = []BoardGroupDTO{}
		position := 0
		limit := offset + normalizeBoardPageSize(pageSize)
		for _, group := range column.Groups {
			part := group
			part.Cards = []BoardCardDTO{}
			for _, card := range group.Cards {
				if position >= offset && position < limit {
					part.Cards = append(part.Cards, card)
				}
				position++
			}
			if len(part.Cards) > 0 {
				page.Groups = append(page.Groups, part)
			}
		}
		if offset > position {
			return nil, ErrBoardSnapshotStale
		}
		page.HasMore = limit < position
		page.NextCursor = ""
		if page.HasMore {
			raw, _ := json.Marshal(recommendationCursor{3, status, filter, response.BoardVersion, response.RecommendationVersion, limit})
			page.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
		}
		return &BoardColumnPageResponse{Column: page, GeneratedAt: response.GeneratedAt, BoardVersion: response.BoardVersion, RecommendationVersion: response.RecommendationVersion}, nil
	}
	return nil, ErrInvalidBoardStatus
}
