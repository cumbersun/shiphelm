package workbench

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/metrics"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/taskprogress"
	platformtypes "gateai_aicp/apps/backend/internal/types"
)

type BoardStatus string

const (
	BoardPending       BoardStatus = "pending"
	BoardInProgress    BoardStatus = "in_progress"
	BoardPendingReview BoardStatus = "pending_review"
	BoardCompleted     BoardStatus = "completed"

	completedWindow      = 7 * 24 * time.Hour
	defaultBoardPageSize = 30
	maxBoardPageSize     = 100
)

var (
	ErrInvalidBoardTarget      = errors.New("invalid board target")
	ErrForbiddenBoardMove      = errors.New("current status does not support this transition")
	ErrPendingReviewAutomated  = errors.New("pending_review can only be entered after material detection")
	ErrInvalidBoardStatus      = errors.New("invalid board status")
	ErrInvalidBoardQuickFilter = errors.New("invalid board quick filter")
	ErrInvalidBoardCursor      = errors.New("invalid board cursor")
)

type BoardService struct {
	currentStageOnly         bool
	recommendations          bool
	inRecommendationSnapshot bool
	flatPages                bool
	repo                     repo.WorkbenchBoardRepository
	bugs                     repo.WorkbenchBoardBugRepository
	missions                 BoardMissionStore
	now                      func() time.Time
}

func NewBoardService(repository repo.WorkbenchBoardRepository) *BoardService {
	service := &BoardService{repo: repository, now: func() time.Time { return time.Now().UTC() }}
	service.bugs, _ = repository.(repo.WorkbenchBoardBugRepository)
	return service
}

// WithFlatPages keeps entity pagination bounded. Browser pages retain their
// default requirement-group hydration; flat consumers must not receive siblings
// that lie beyond the returned cursor and would repeat on the following page.
func (s *BoardService) WithFlatPages() *BoardService {
	s.flatPages = true
	return s
}

type BoardAssigneeDTO = taskprogress.ExecutorIdentity

type BoardBugDTO struct {
	ID                string `json:"id"`
	BugNo             string `json:"bugNo,omitempty"`
	Status            string `json:"status,omitempty"`
	Severity          string `json:"severity,omitempty"`
	BugType           string `json:"bugType,omitempty"`
	ClientType        string `json:"clientType,omitempty"`
	DiscoveryMethod   string `json:"discoveryMethod,omitempty"`
	DiscoveryPhase    string `json:"discoveryPhase,omitempty"`
	PrimaryBusinessID string `json:"primaryBusinessId,omitempty"`
}

type BoardTaskProgressDTO struct {
	ResultID             string `json:"resultId"`
	ResultType           string `json:"resultType"`
	Urgency              string `json:"urgency"`
	ActionRequired       bool   `json:"actionRequired"`
	ActionCode           string `json:"actionCode"`
	ActionText           string `json:"actionText"`
	ReasonText           string `json:"reasonText"`
	CalculationState     string `json:"calculationState"`
	EvaluatedAt          string `json:"evaluatedAt"`
	AbeeProjectionStatus string `json:"abeeProjectionStatus"`
	AbeeCommentID        string `json:"abeeCommentId,omitempty"`
	AbeeLocatable        bool   `json:"abeeLocatable"`
}

type BoardCardDTO struct {
	WorkItemNo             string                        `json:"workItemNo,omitempty"`
	WorkItemType           string                        `json:"workItemType,omitempty"`
	AssigneeUserIDs        []string                      `json:"assigneeUserIds,omitempty"`
	ID                     string                        `json:"id"`
	Kind                   string                        `json:"kind"`
	TaskKind               string                        `json:"taskKind,omitempty"`
	TaskSubType            string                        `json:"taskSubType,omitempty"`
	Title                  string                        `json:"title"`
	Priority               string                        `json:"priority"`
	Status                 BoardStatus                   `json:"status"`
	HasMaterials           bool                          `json:"hasMaterials"`
	OverdueHint            bool                          `json:"overdueHint"`
	ScheduleStart          string                        `json:"scheduleStart,omitempty"`
	ScheduleEnd            string                        `json:"scheduleEnd,omitempty"`
	CompletedAt            string                        `json:"completedAt,omitempty"`
	UpdatedAt              string                        `json:"updatedAt"`
	Assignee               BoardAssigneeDTO              `json:"assignee"`
	ParentRequirementID    string                        `json:"parentRequirementId,omitempty"`
	ParentRequirementTitle string                        `json:"parentRequirementTitle,omitempty"`
	ParentRequirementNo    string                        `json:"parentRequirementNo,omitempty"`
	RequirementSummary     string                        `json:"requirementSummary,omitempty"`
	Bug                    *BoardBugDTO                  `json:"bug,omitempty"`
	TaskProgress           *BoardTaskProgressDTO         `json:"taskProgress,omitempty"`
	BugProgress            *taskprogress.BugProgressView `json:"bugProgress,omitempty"`
	RecommendationRank     *int                          `json:"recommendationRank"`
	DisplayOrder           *int                          `json:"displayOrder,omitempty"`
	Assignees              []BoardAssigneeDTO            `json:"assignees"`
	CreatedAt              string                        `json:"createdAt"`
}

type BoardGroupDTO struct {
	DisplayOrder     *int                              `json:"displayOrder,omitempty"`
	SortKey          *platformtypes.WorkbenchSortTuple `json:"sortKey,omitempty"`
	Kind             string                            `json:"kind,omitempty"`
	RequirementID    string                            `json:"requirementId,omitempty"`
	RequirementTitle string                            `json:"requirementTitle"`
	Cards            []BoardCardDTO                    `json:"cards"`
}

type BoardColumnDTO struct {
	Status       BoardStatus       `json:"status"`
	Count        int               `json:"count"`
	Groups       []BoardGroupDTO   `json:"groups"`
	MissionCount int               `json:"missionCount"`
	Missions     []BoardMissionDTO `json:"missions"`
	NextCursor   string            `json:"nextCursor,omitempty"`
	HasMore      bool              `json:"hasMore"`
}

type BoardColumnPageResponse struct {
	BoardVersion          string         `json:"boardVersion,omitempty"`
	RecommendationVersion string         `json:"recommendationVersion,omitempty"`
	Column                BoardColumnDTO `json:"column"`
	GeneratedAt           string         `json:"generatedAt"`
}

type BoardResponse struct {
	snapshotFilter           platformtypes.WorkbenchQuickFilter
	snapshotCurrentStageOnly bool
	BoardVersion             string           `json:"boardVersion,omitempty"`
	RecommendationVersion    string           `json:"recommendationVersion,omitempty"`
	Columns                  []BoardColumnDTO `json:"columns"`
	GeneratedAt              string           `json:"generatedAt"`
}

func boardStatus(row repo.WorkbenchBoardRow) BoardStatus {
	if strings.EqualFold(strings.TrimSpace(row.Status), "completed") {
		return BoardCompleted
	}
	if row.HasMaterials {
		return BoardPendingReview
	}
	if strings.EqualFold(strings.TrimSpace(row.Status), "in_progress") {
		return BoardInProgress
	}
	return BoardPending
}

func (s *BoardService) Query(ctx context.Context, userID string, quickFilters ...platformtypes.WorkbenchQuickFilter) (*BoardResponse, error) {
	if s.recommendations && !s.inRecommendationSnapshot {
		return s.queryRecommendationSnapshot(ctx, userID, quickFilters...)
	}
	now := s.now()
	filter, err := s.boardFilter(now, quickFilters)
	if err != nil {
		return nil, err
	}
	columns := emptyBoardColumns()
	if s.repo == nil || !s.repo.Available() || strings.TrimSpace(userID) == "" {
		return &BoardResponse{Columns: columns, GeneratedAt: now.Format(time.RFC3339)}, nil
	}
	var rows []repo.WorkbenchBoardRow
	if filter.QuickFilter != platformtypes.WorkbenchQuickFilterBug {
		rows, err = s.repo.FindBoardItems(ctx, strings.TrimSpace(userID), completedBoardSince(now), filter)
	}
	if err != nil {
		return nil, err
	}

	byStatus := make(map[BoardStatus][]BoardCardDTO, len(columns))
	for _, column := range columns {
		byStatus[column.Status] = []BoardCardDTO{}
	}
	for _, row := range rows {
		status := boardStatus(row)
		if status == BoardCompleted && (row.CompletedAt == nil || row.CompletedAt.Before(completedBoardSince(now))) {
			continue
		}
		card := boardCard(row, status)
		byStatus[status] = append(byStatus[status], card)
	}

	for columnIndex := range columns {
		column := &columns[columnIndex]
		cards := byStatus[column.Status]
		sortBoardCards(cards, now)
		column.Count = len(cards)
		column.Groups = groupSortedBoardCards(cards)
	}
	response := &BoardResponse{Columns: columns, GeneratedAt: now.Format(time.RFC3339)}
	if err := s.attachBugs(ctx, strings.TrimSpace(userID), response.Columns, now, filter, true); err != nil {
		return nil, err
	}
	if s.recommendations {
		response.snapshotFilter = filter.QuickFilter
		response.snapshotCurrentStageOnly = s.currentStageOnly
		if err := s.attachRecommendations(ctx, userID, response, now); err != nil {
			return nil, err
		}
	}
	return response, nil
}

// completedBoardSince includes today and the preceding six Shanghai calendar days.
func completedBoardSince(now time.Time) time.Time {
	shanghai := time.FixedZone("Asia/Shanghai", 8*60*60)
	local := now.In(shanghai)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, shanghai).AddDate(0, 0, -6).UTC()
}

func normalizeBoardPageSize(pageSize int) int {
	if pageSize <= 0 {
		return defaultBoardPageSize
	}
	if pageSize > maxBoardPageSize {
		return maxBoardPageSize
	}
	return pageSize
}

func validBoardStatus(status BoardStatus) bool {
	return status == BoardPending || status == BoardInProgress || status == BoardPendingReview || status == BoardCompleted
}

type boardCursorPayload struct {
	CurrentStageOnly   bool                               `json:"currentStageOnly,omitempty"`
	Version            int                                `json:"v"`
	Status             BoardStatus                        `json:"status"`
	QuickFilter        platformtypes.WorkbenchQuickFilter `json:"quickFilter,omitempty"`
	FilterReferenceDay string                             `json:"filterReferenceDay,omitempty"`
	platformtypes.WorkbenchSortTuple
}

func encodeBoardCursor(status BoardStatus, row repo.WorkbenchBoardRow, referenceDay time.Time, filters ...platformtypes.WorkbenchBoardFilter) string {
	tuple := boardCardSortTuple(boardCard(row, status), referenceDay)
	payload := boardCursorPayload{
		Version:            platformtypes.WorkbenchSortCursorVersion,
		Status:             status,
		WorkbenchSortTuple: tuple,
	}
	if len(filters) > 0 {
		payload.CurrentStageOnly = filters[0].CurrentStageOnly
		payload.QuickFilter = filters[0].QuickFilter
		payload.FilterReferenceDay = filters[0].FilterReferenceDay.Format("2006-01-02")
	}
	raw, _ := json.Marshal(payload)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeBoardCursor(cursor string, status BoardStatus) (*repo.WorkbenchBoardCursor, error) {
	if strings.TrimSpace(cursor) == "" {
		return nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(cursor))
	if err != nil {
		return nil, ErrInvalidBoardCursor
	}
	var payload boardCursorPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		legacyOffset, legacyErr := strconv.Atoi(string(raw))
		if legacyErr != nil || legacyOffset < 0 {
			return nil, ErrInvalidBoardCursor
		}
		return &repo.WorkbenchBoardCursor{LegacyOffset: &legacyOffset}, nil
	}
	if payload.Version != platformtypes.WorkbenchSortCursorVersion || payload.Status != status || strings.TrimSpace(payload.ID) == "" || payload.ActionRank < 0 || payload.ActionRank > 1 || payload.OverdueRank < 0 || payload.OverdueRank > 1 || payload.UnscheduledRank < 0 || payload.UnscheduledRank > 1 || payload.DistanceDays < 0 {
		return nil, ErrInvalidBoardCursor
	}
	referenceDay, err := time.Parse("2006-01-02", payload.ReferenceDay)
	if err != nil {
		return nil, ErrInvalidBoardCursor
	}
	decoded := &repo.WorkbenchBoardCursor{
		ReferenceDay:     referenceDay,
		ActionRank:       payload.ActionRank,
		UrgencyRank:      payload.UrgencyRank,
		TaskPriorityRank: payload.TaskPriorityRank,
		OverdueRank:      payload.OverdueRank,
		UnscheduledRank:  payload.UnscheduledRank,
		DistanceDays:     payload.DistanceDays,
		ID:               strings.TrimSpace(payload.ID),
	}
	if payload.TargetDate != "" {
		targetDate, err := time.Parse(time.RFC3339Nano, payload.TargetDate)
		if err != nil {
			return nil, ErrInvalidBoardCursor
		}
		decoded.TargetDate = &targetDate
	}
	if payload.CreatedAt != "" {
		createdAt, err := time.Parse(time.RFC3339Nano, payload.CreatedAt)
		if err != nil {
			return nil, ErrInvalidBoardCursor
		}
		decoded.CreatedAt = createdAt
	}
	if payload.SortDate != "" {
		sortDate, err := time.Parse(time.RFC3339Nano, payload.SortDate)
		if err != nil {
			return nil, ErrInvalidBoardCursor
		}
		decoded.SortDate = &sortDate
	} else if payload.UnscheduledRank == 0 {
		return nil, ErrInvalidBoardCursor
	}
	return decoded, nil
}

func (s *BoardService) QueryPaginated(ctx context.Context, userID string, pageSize int, quickFilters ...platformtypes.WorkbenchQuickFilter) (*BoardResponse, error) {
	now := s.now()
	filter, err := s.boardFilter(now, quickFilters)
	if err != nil {
		return nil, err
	}
	columns := emptyBoardColumns()
	if s.repo == nil || !s.repo.Available() || strings.TrimSpace(userID) == "" {
		return &BoardResponse{Columns: columns, GeneratedAt: now.Format(time.RFC3339)}, nil
	}
	for index := range columns {
		column, err := s.queryColumnPage(ctx, strings.TrimSpace(userID), columns[index].Status, nil, normalizeBoardPageSize(pageSize), now, filter)
		if err != nil {
			return nil, err
		}
		columns[index] = column
	}
	return &BoardResponse{Columns: columns, GeneratedAt: now.Format(time.RFC3339)}, nil
}

func (s *BoardService) QueryColumnPage(ctx context.Context, userID string, status BoardStatus, cursor string, pageSize int, quickFilters ...platformtypes.WorkbenchQuickFilter) (*BoardColumnPageResponse, error) {
	if !validBoardStatus(status) {
		return nil, ErrInvalidBoardStatus
	}
	now := s.now()
	filter, err := s.boardFilter(now, quickFilters)
	if err != nil {
		return nil, err
	}
	if s.recommendations {
		started, outcome := time.Now(), "failed"
		defer func() { metrics.ObserveWorkbenchRecommendationQuery("page", outcome, time.Since(started)) }()
		response, err := s.Query(ctx, userID, quickFilters...)
		if err != nil {
			return nil, err
		}
		page, err := recommendedColumnPage(response, status, cursor, pageSize, filter.QuickFilter)
		if err == nil {
			outcome = "succeeded"
		} else if errors.Is(err, ErrBoardSnapshotStale) {
			outcome = "snapshot_stale"
		}
		return page, err
	}
	if strings.TrimSpace(cursor) != "" {
		raw, decodeErr := base64.RawURLEncoding.DecodeString(strings.TrimSpace(cursor))
		if decodeErr != nil {
			return nil, ErrInvalidBoardCursor
		}
		var payload boardCursorPayload
		_ = json.Unmarshal(raw, &payload)
		if payload.CurrentStageOnly != s.currentStageOnly {
			return nil, ErrInvalidBoardCursor
		}
		if payload.QuickFilter == "" {
			if filter.QuickFilter != platformtypes.WorkbenchQuickFilterAll {
				return nil, ErrInvalidBoardCursor
			}
		} else {
			if payload.QuickFilter != filter.QuickFilter {
				return nil, ErrInvalidBoardCursor
			}
			day, parseErr := time.Parse("2006-01-02", payload.FilterReferenceDay)
			if parseErr != nil {
				return nil, ErrInvalidBoardCursor
			}
			filter.FilterReferenceDay = day
		}
	}
	decodedCursor, err := decodeBoardCursor(cursor, status)
	if err != nil {
		return nil, err
	}
	if s.repo == nil || !s.repo.Available() || strings.TrimSpace(userID) == "" {
		return &BoardColumnPageResponse{Column: BoardColumnDTO{Status: status, Groups: []BoardGroupDTO{}}, GeneratedAt: now.Format(time.RFC3339)}, nil
	}
	column := BoardColumnDTO{Status: status, Groups: []BoardGroupDTO{}}
	if filter.QuickFilter != platformtypes.WorkbenchQuickFilterBug {
		column, err = s.queryColumnPage(ctx, strings.TrimSpace(userID), status, decodedCursor, normalizeBoardPageSize(pageSize), now, filter)
	}
	if err != nil {
		return nil, err
	}
	columns := []BoardColumnDTO{column}
	if err := s.attachBugs(ctx, strings.TrimSpace(userID), columns, now, filter, decodedCursor == nil); err != nil {
		return nil, err
	}
	return &BoardColumnPageResponse{Column: columns[0], GeneratedAt: now.Format(time.RFC3339)}, nil
}

func (s *BoardService) queryColumnPage(ctx context.Context, userID string, status BoardStatus, cursor *repo.WorkbenchBoardCursor, pageSize int, now time.Time, filter platformtypes.WorkbenchBoardFilter) (BoardColumnDTO, error) {
	referenceDay := now.UTC().Truncate(24 * time.Hour)
	if cursor != nil && !cursor.ReferenceDay.IsZero() {
		referenceDay = cursor.ReferenceDay.UTC().Truncate(24 * time.Hour)
	}
	rows, total, err := s.repo.FindBoardColumnItems(ctx, userID, completedBoardSince(now), string(status), cursor, pageSize+1, filter)
	if err != nil {
		return BoardColumnDTO{}, err
	}
	column := BoardColumnDTO{Status: status, Count: total, Groups: []BoardGroupDTO{}}
	column.HasMore = len(rows) > pageSize
	if column.HasMore {
		rows = rows[:pageSize]
	}
	pageRows := rows
	requirementPageCounts := make(map[string]int64)
	requirementTotals := make(map[string]int64)
	for _, row := range pageRows {
		requirementID := value(row.RequirementID)
		if requirementID == "" {
			continue
		}
		requirementPageCounts[requirementID]++
		if row.RequirementCount > requirementTotals[requirementID] {
			requirementTotals[requirementID] = row.RequirementCount
		}
	}
	requirementIDs := make([]string, 0, len(requirementPageCounts))
	for requirementID, pageCount := range requirementPageCounts {
		if requirementTotals[requirementID] > pageCount {
			requirementIDs = append(requirementIDs, requirementID)
		}
	}
	sort.Strings(requirementIDs)
	if !s.flatPages && len(requirementIDs) > 0 && (cursor == nil || cursor.LegacyOffset == nil) {
		requirementRows, requirementErr := s.repo.FindBoardRequirementItems(ctx, userID, completedBoardSince(now), string(status), requirementIDs, filter)
		if requirementErr != nil {
			return BoardColumnDTO{}, requirementErr
		}
		if cursor != nil && cursor.LegacyOffset == nil {
			requirementRows = boardRowsAfterCursor(requirementRows, status, cursor, referenceDay)
		}
		rows = mergeBoardRows(pageRows, requirementRows)
	}
	cards := make([]BoardCardDTO, 0, len(rows))
	for _, row := range rows {
		cards = append(cards, boardCard(row, status))
	}
	sortBoardCards(cards, referenceDay)
	column.Groups = groupSortedBoardCards(cards)
	if column.HasMore && len(pageRows) > 0 {
		column.NextCursor = encodeBoardCursor(status, pageRows[len(pageRows)-1], referenceDay, filter)
	}
	return column, nil
}

func mergeBoardRows(pageRows, requirementRows []repo.WorkbenchBoardRow) []repo.WorkbenchBoardRow {
	merged := make([]repo.WorkbenchBoardRow, 0, len(pageRows)+len(requirementRows))
	seenIDs := make(map[string]struct{}, len(pageRows)+len(requirementRows))
	for _, rows := range [][]repo.WorkbenchBoardRow{pageRows, requirementRows} {
		for _, row := range rows {
			if _, exists := seenIDs[row.ID]; exists {
				continue
			}
			seenIDs[row.ID] = struct{}{}
			merged = append(merged, row)
		}
	}
	return merged
}

func boardRowsAfterCursor(rows []repo.WorkbenchBoardRow, status BoardStatus, cursor *repo.WorkbenchBoardCursor, referenceDay time.Time) []repo.WorkbenchBoardRow {
	cursorTuple := platformtypes.WorkbenchSortTuple{
		ReferenceDay:     referenceDay.Format("2006-01-02"),
		ActionRank:       cursor.ActionRank,
		UrgencyRank:      cursor.UrgencyRank,
		TaskPriorityRank: cursor.TaskPriorityRank,
		OverdueRank:      cursor.OverdueRank,
		UnscheduledRank:  cursor.UnscheduledRank,
		DistanceDays:     cursor.DistanceDays,
		ID:               cursor.ID,
	}
	if cursor.TargetDate != nil {
		cursorTuple.TargetDate = cursor.TargetDate.UTC().Truncate(24 * time.Hour).Format(time.RFC3339Nano)
	}
	if !cursor.CreatedAt.IsZero() {
		cursorTuple.CreatedAt = cursor.CreatedAt.UTC().Format(time.RFC3339Nano)
	}
	if cursor.SortDate != nil {
		cursorTuple.SortDate = cursor.SortDate.UTC().Truncate(24 * time.Hour).Format(time.RFC3339Nano)
	} else if cursor.SortAt != nil {
		cursorTuple.SortDate = cursor.SortAt.UTC().Truncate(24 * time.Hour).Format(time.RFC3339Nano)
	}
	filtered := make([]repo.WorkbenchBoardRow, 0, len(rows))
	for _, row := range rows {
		if compareBoardSortTuple(boardCardSortTuple(boardCard(row, status), referenceDay), cursorTuple) > 0 {
			filtered = append(filtered, row)
		}
	}
	return filtered
}

func emptyBoardColumns() []BoardColumnDTO {
	return []BoardColumnDTO{
		{Status: BoardPending, Groups: []BoardGroupDTO{}},
		{Status: BoardInProgress, Groups: []BoardGroupDTO{}},
		{Status: BoardPendingReview, Groups: []BoardGroupDTO{}},
		{Status: BoardCompleted, Groups: []BoardGroupDTO{}},
	}
}

func boardCard(row repo.WorkbenchBoardRow, status BoardStatus) BoardCardDTO {
	title := row.Title
	kind := "task"
	if strings.EqualFold(row.WorkItemType, "bug") {
		kind = "bug"
		if row.BugTitle != nil && strings.TrimSpace(*row.BugTitle) != "" {
			title = strings.TrimSpace(*row.BugTitle)
		}
	}
	priority := row.TaskPriority
	if kind == "bug" {
		priority = ""
	}
	card := BoardCardDTO{
		WorkItemType:    strings.ToLower(strings.TrimSpace(row.WorkItemType)),
		AssigneeUserIDs: boardAssigneeUserIDs(row.AssigneeUserIDs),
		ID:              row.ID,
		Kind:            kind,
		TaskKind:        strings.TrimSpace(row.TaskKind),
		TaskSubType:     strings.TrimSpace(row.TaskSubType),
		Title:           strings.TrimSpace(title),
		Priority:        normalizeBoardPriority(priority, value(row.BugSeverity)),
		Status:          status,
		HasMaterials:    row.HasMaterials,
		OverdueHint:     row.OverdueHint,
		UpdatedAt:       row.UpdatedAt.UTC().Format(time.RFC3339Nano),
		CreatedAt:       row.CreatedAt.UTC().Format(time.RFC3339Nano),
		Assignee: BoardAssigneeDTO{
			ID:        value(row.AssigneeUserID),
			Name:      value(row.AssigneeName),
			AvatarURL: value(row.AssigneeAvatarURL),
		},
		ParentRequirementID:    value(row.RequirementID),
		ParentRequirementTitle: value(row.RequirementTitle),
		WorkItemNo:             value(row.WorkItemNo),
		ParentRequirementNo:    value(row.RequirementNo),
		RequirementSummary:     value(row.RequirementSummary),
	}
	if row.ProgressResultID != nil {
		card.TaskProgress = &BoardTaskProgressDTO{
			ResultID: value(row.ProgressResultID), ResultType: value(row.ProgressResultType), Urgency: value(row.ProgressUrgency),
			ActionRequired: row.ProgressActionRequired, ActionCode: value(row.ProgressActionCode), ActionText: value(row.ProgressActionText),
			ReasonText: value(row.ProgressReasonText), CalculationState: value(row.ProgressState), AbeeProjectionStatus: value(row.ProgressAbeeStatus),
			AbeeCommentID: value(row.ProgressAbeeCommentID), AbeeLocatable: row.ProgressAbeeLocatable,
		}
		if row.ProgressEvaluatedAt != nil {
			card.TaskProgress.EvaluatedAt = row.ProgressEvaluatedAt.UTC().Format(time.RFC3339Nano)
		}
	}
	if row.PlannedStartAt != nil {
		card.ScheduleStart = row.PlannedStartAt.UTC().Format(time.RFC3339)
	}
	if row.PlannedEndAt != nil {
		card.ScheduleEnd = row.PlannedEndAt.UTC().Format(time.RFC3339)
	}
	if row.CompletedAt != nil {
		card.CompletedAt = row.CompletedAt.UTC().Format(time.RFC3339)
	}
	if kind == "bug" {
		card.Bug = &BoardBugDTO{
			ID:                value(row.BugID),
			BugNo:             value(row.BugNo),
			Status:            value(row.BugStatus),
			Severity:          value(row.BugSeverity),
			BugType:           value(row.BugType),
			ClientType:        value(row.BugClientType),
			DiscoveryMethod:   value(row.BugDiscoveryMethod),
			DiscoveryPhase:    value(row.BugDiscoveryPhase),
			PrimaryBusinessID: value(row.BugPrimaryBusinessID),
		}
	}
	return card
}

func boardAssigneeUserIDs(raw string) []string {
	seen := make(map[string]struct{})
	ids := make([]string, 0)
	for _, id := range strings.Split(raw, ",") {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}

func value(input *string) string {
	if input == nil {
		return ""
	}
	return strings.TrimSpace(*input)
}

func normalizeBoardPriority(requirementPriority, bugSeverity string) string {
	if raw := strings.ToUpper(strings.TrimSpace(requirementPriority)); raw == "P0" || raw == "P1" || raw == "P2" || raw == "P3" {
		return raw
	}
	switch strings.ToLower(strings.TrimSpace(bugSeverity)) {
	case "blocker":
		return "P0"
	case "critical":
		return "P1"
	case "major":
		return "P2"
	default:
		return "P3"
	}
}

func workbenchReferenceDay(now time.Time) time.Time {
	return now.UTC().Truncate(24 * time.Hour)
}

func boardCardSortTuple(card BoardCardDTO, now time.Time) platformtypes.WorkbenchSortTuple {
	referenceDay := workbenchReferenceDay(now)
	tuple := platformtypes.WorkbenchSortTuple{
		ReferenceDay:     referenceDay.Format("2006-01-02"),
		OverdueRank:      1,
		UnscheduledRank:  1,
		ID:               card.ID,
		ActionRank:       1,
		UrgencyRank:      9,
		TaskPriorityRank: 9,
	}
	if card.TaskProgress != nil && card.TaskProgress.ActionRequired {
		tuple.ActionRank = 0
		tuple.UrgencyRank = boardUrgencyRank(card.TaskProgress.Urgency)
		tuple.TaskPriorityRank = boardPriorityRank(card.Priority)
		tuple.CreatedAt = card.CreatedAt
	}
	var sortDate time.Time
	if card.Kind != "bug" {
		raw := card.ScheduleEnd
		if raw == "" {
			raw = card.ScheduleStart
		}
		if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
			sortDate = parsed.UTC()
		}
	}
	if !sortDate.IsZero() {
		sortDay := sortDate.Truncate(24 * time.Hour)
		tuple.UnscheduledRank = 0
		distance := int64(sortDay.Sub(referenceDay) / (24 * time.Hour))
		if distance < 0 {
			distance = -distance
		}
		tuple.DistanceDays = distance
		tuple.SortDate = sortDay.Format(time.RFC3339Nano)
		if tuple.ActionRank == 0 {
			tuple.TargetDate = tuple.SortDate
		}
		if sortDay.Before(referenceDay) {
			tuple.OverdueRank = 0
		}
	}
	if card.OverdueHint {
		tuple.OverdueRank = 0
	}
	return tuple
}

func compareBoardSortTuple(left, right platformtypes.WorkbenchSortTuple) int {
	if left.ActionRank != right.ActionRank {
		return left.ActionRank - right.ActionRank
	}
	if left.ActionRank == 0 {
		if left.UrgencyRank != right.UrgencyRank {
			return left.UrgencyRank - right.UrgencyRank
		}
		if left.TaskPriorityRank != right.TaskPriorityRank {
			return left.TaskPriorityRank - right.TaskPriorityRank
		}
		if left.TargetDate != right.TargetDate {
			if left.TargetDate == "" {
				return 1
			}
			if right.TargetDate == "" {
				return -1
			}
			return strings.Compare(left.TargetDate, right.TargetDate)
		}
		if left.CreatedAt != right.CreatedAt {
			return strings.Compare(left.CreatedAt, right.CreatedAt)
		}
		return strings.Compare(left.ID, right.ID)
	}
	if left.OverdueRank != right.OverdueRank {
		return left.OverdueRank - right.OverdueRank
	}
	if left.UnscheduledRank != right.UnscheduledRank {
		return left.UnscheduledRank - right.UnscheduledRank
	}
	if left.UnscheduledRank == 0 {
		if left.DistanceDays < right.DistanceDays {
			return -1
		}
		if left.DistanceDays > right.DistanceDays {
			return 1
		}
		if left.SortDate < right.SortDate {
			return -1
		}
		if left.SortDate > right.SortDate {
			return 1
		}
	}
	return strings.Compare(left.ID, right.ID)
}

func boardUrgencyRank(value string) int {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "RED":
		return 0
	case "YELLOW":
		return 1
	case "GREEN":
		return 2
	default:
		return 3
	}
}

func boardPriorityRank(value string) int {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "P0":
		return 0
	case "P1":
		return 1
	case "P2":
		return 2
	default:
		return 3
	}
}

func sortBoardCards(cards []BoardCardDTO, now time.Time) {
	sort.SliceStable(cards, func(i, j int) bool {
		return compareBoardSortTuple(boardCardSortTuple(cards[i], now), boardCardSortTuple(cards[j], now)) < 0
	})
}

func groupSortedBoardCards(cards []BoardCardDTO) []BoardGroupDTO {
	groups := make([]BoardGroupDTO, 0)
	groupIndexes := make(map[string]int)
	for _, card := range cards {
		groupID := strings.TrimSpace(card.ParentRequirementID)
		groupTitle := strings.TrimSpace(card.ParentRequirementTitle)
		if groupID == "" {
			groupID = "__unlinked__"
			groupTitle = "未关联需求"
		}
		groupIndex, exists := groupIndexes[groupID]
		if !exists {
			groups = append(groups, BoardGroupDTO{RequirementID: card.ParentRequirementID, RequirementTitle: groupTitle, Cards: []BoardCardDTO{}})
			groupIndex = len(groups) - 1
			groupIndexes[groupID] = groupIndex
		}
		groups[groupIndex].Cards = append(groups[groupIndex].Cards, card)
	}
	return groups
}

type ValidatedTransition struct {
	From              BoardStatus
	To                BoardStatus
	ExpectedUpdatedAt time.Time
}

// ValidateTransition owns the board state machine only. Persistence is
// deliberately delegated to WorkItemService so every canonical side effect is
// executed (node/release sync, webhook and activity events).
func (s *BoardService) ValidateTransition(ctx context.Context, userID, workItemID string, target BoardStatus, expectedUpdatedAt string) (*ValidatedTransition, error) {
	if target == BoardPendingReview {
		return nil, ErrPendingReviewAutomated
	}
	if target != BoardInProgress && target != BoardCompleted {
		return nil, ErrInvalidBoardTarget
	}
	if s.repo == nil || !s.repo.Available() {
		return nil, repo.ErrWorkbenchItemNotFound
	}
	state, err := s.repo.FindTransitionState(ctx, strings.TrimSpace(userID), strings.TrimSpace(workItemID))
	if err != nil {
		return nil, err
	}
	from := transitionBoardStatus(state)
	if !boardMoveAllowed(from, target, state.TaskKind) {
		return nil, ErrForbiddenBoardMove
	}
	expected, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(expectedUpdatedAt))
	if err != nil || !expected.Equal(state.UpdatedAt) {
		return nil, repo.ErrWorkbenchItemConflict
	}
	return &ValidatedTransition{From: from, To: target, ExpectedUpdatedAt: state.UpdatedAt}, nil
}

func transitionBoardStatus(state repo.WorkbenchTransitionRow) BoardStatus {
	if strings.EqualFold(state.Status, "completed") || (state.BugStatus != nil && strings.EqualFold(*state.BugStatus, "closed")) {
		return BoardCompleted
	}
	if state.HasMaterials {
		return BoardPendingReview
	}
	if strings.EqualFold(state.Status, "in_progress") {
		return BoardInProgress
	}
	return BoardPending
}

func boardMoveAllowed(from, target BoardStatus, taskKind string) bool {
	if strings.EqualFold(strings.TrimSpace(taskKind), "operation") {
		return from != BoardCompleted && target == BoardCompleted
	}
	switch from {
	case BoardPending:
		return target == BoardInProgress || target == BoardCompleted
	case BoardInProgress, BoardPendingReview:
		return target == BoardCompleted
	default:
		return false
	}
}

type MentionAuthorDTO struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}

type MentionDTO struct {
	SpaceID                 string                                  `json:"spaceId,omitempty"`
	ID                      string                                  `json:"id"`
	ParentCommentID         string                                  `json:"parentCommentId,omitempty"`
	ObjectType              string                                  `json:"objectType"`
	ObjectID                string                                  `json:"objectId"`
	ObjectTitle             string                                  `json:"objectTitle"`
	ObjectNo                string                                  `json:"objectNo,omitempty"`
	RequirementID           string                                  `json:"requirementId,omitempty"`
	RequirementTitle        string                                  `json:"requirementTitle,omitempty"`
	RequirementNo           string                                  `json:"requirementNo,omitempty"`
	Author                  MentionAuthorDTO                        `json:"author"`
	Type                    string                                  `json:"type"`
	Content                 string                                  `json:"content"`
	At                      string                                  `json:"at"`
	Read                    bool                                    `json:"read"`
	ContextLabel            string                                  `json:"contextLabel,omitempty"`
	Origin                  *platformtypes.ActivityOrigin           `json:"origin,omitempty"`
	TaskProgress            *platformtypes.TaskProgressActivityData `json:"taskProgress,omitempty"`
	TaskProgressHandlerName string                                  `json:"taskProgressHandlerName,omitempty"`
	BugProgress             *platformtypes.BugProgressActivityData  `json:"bugProgress,omitempty"`
	BugProgressHandlerName  string                                  `json:"bugProgressHandlerName,omitempty"`
	TaskCompleted           bool                                    `json:"taskCompleted,omitempty"`
	NodeCode                string                                  `json:"nodeCode,omitempty"`
}

type MentionsResponse struct {
	List        []MentionDTO `json:"list"`
	UnreadCount int          `json:"unreadCount"`
	// Only set when the caller pages with limit; nextCursor is opaque.
	NextCursor string `json:"nextCursor,omitempty"`
	HasMore    bool   `json:"hasMore,omitempty"`
}

func (s *BoardService) Mentions(ctx context.Context, userID string) (*MentionsResponse, error) {
	if s.repo == nil || !s.repo.Available() || strings.TrimSpace(userID) == "" {
		return &MentionsResponse{List: []MentionDTO{}}, nil
	}
	rows, err := s.repo.FindMentions(ctx, strings.TrimSpace(userID), s.now().Add(-completedWindow))
	if err != nil {
		return nil, err
	}
	response := &MentionsResponse{List: make([]MentionDTO, 0, len(rows))}
	for _, row := range rows {
		response.List = append(response.List, MentionDTO{
			ID:               row.ID,
			ObjectType:       "requirement",
			ObjectID:         row.RequirementID,
			ObjectTitle:      row.RequirementTitle,
			ObjectNo:         row.RequirementNo,
			RequirementID:    row.RequirementID,
			RequirementTitle: row.RequirementTitle,
			RequirementNo:    row.RequirementNo,
			Author:           MentionAuthorDTO{ID: row.AuthorID, Name: row.AuthorName, AvatarURL: value(row.AuthorAvatarURL)},
			Type:             "mention",
			Content:          row.Content,
			At:               row.CreatedAt.UTC().Format(time.RFC3339),
			Read:             row.Read,
			ContextLabel:     value(row.ContextLabel),
		})
		if !row.Read {
			response.UnreadCount++
		}
	}
	return response, nil
}

func (s *BoardService) MarkMentionRead(ctx context.Context, userID, commentID string) error {
	if s.repo == nil || !s.repo.Available() {
		return repo.ErrWorkbenchItemNotFound
	}
	return s.repo.MarkMentionRead(ctx, strings.TrimSpace(userID), strings.TrimSpace(commentID), s.now())
}

// newBoardFilter keeps schedule date carriers in UTC while using Shanghai's
// current calendar day for the quick-filter session.
func newBoardFilter(now time.Time, quickFilters []platformtypes.WorkbenchQuickFilter) (platformtypes.WorkbenchBoardFilter, error) {
	quick := platformtypes.WorkbenchQuickFilterAll
	if len(quickFilters) > 0 && quickFilters[0] != "" {
		quick = quickFilters[0]
	}
	switch quick {
	case platformtypes.WorkbenchQuickFilterAll, platformtypes.WorkbenchQuickFilterTask, platformtypes.WorkbenchQuickFilterBug, platformtypes.WorkbenchQuickFilterUnscheduled, platformtypes.WorkbenchQuickFilterOverdue, platformtypes.WorkbenchQuickFilterDueToday, platformtypes.WorkbenchQuickFilterStartsToday:
	default:
		return platformtypes.WorkbenchBoardFilter{}, ErrInvalidBoardQuickFilter
	}
	shanghai := time.FixedZone("Asia/Shanghai", 8*60*60)
	local := now.In(shanghai)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	return platformtypes.WorkbenchBoardFilter{QuickFilter: quick, FilterReferenceDay: day, SortReferenceDay: now.UTC().Truncate(24 * time.Hour)}, nil
}

func (s *BoardService) boardFilter(now time.Time, quick []platformtypes.WorkbenchQuickFilter) (platformtypes.WorkbenchBoardFilter, error) {
	filter, err := newBoardFilter(now, quick)
	filter.CurrentStageOnly = s.currentStageOnly
	return filter, err
}

// WithCurrentStageOnly changes visibility, never task transitions or permissions.
func (s *BoardService) WithCurrentStageOnly(enabled bool) *BoardService {
	s.currentStageOnly = enabled
	return s
}
