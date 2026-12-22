package handler

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/logic/workbench"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest/httpx"
)

func resolveWorkbenchUserID(r *http.Request, svcCtx *svc.ServiceContext) (string, error) {
	return logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ResolveLifecycleUserID("")
}

func workbenchRequestContext(r *http.Request, userID string) context.Context {
	return context.WithValue(r.Context(), ctxkey.UserIDKey, strings.TrimSpace(userID))
}

// QueryWorkbenchBoardHandler returns the four canonical personal-board columns.
func QueryWorkbenchBoardHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := resolveWorkbenchUserID(r, svcCtx)
		if err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		var request struct {
			CurrentStageOnly bool                       `json:"currentStageOnly"`
			Status           string                     `json:"status"`
			Cursor           string                     `json:"cursor"`
			PageSize         int                        `json:"pageSize"`
			QuickFilter      types.WorkbenchQuickFilter `json:"quickFilter"`
		}
		if err := decodeJSONBody(r, &request); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		service := workbench.NewBoardService(svcCtx.WorkbenchBoardRepo).WithMissions(svcCtx.MissionsModel).WithRecommendations(svcCtx.Conf().TaskProgress.RecommendationEnabled).WithCurrentStageOnly(request.CurrentStageOnly)
		ctx := workbenchRequestContext(r, uid)
		if strings.TrimSpace(request.Status) != "" {
			response, err := service.QueryColumnPage(ctx, uid, workbench.BoardStatus(request.Status), request.Cursor, request.PageSize, request.QuickFilter)
			if err != nil {
				if errors.Is(err, workbench.ErrBoardSnapshotStale) {
					writeLifecycleCause(r, w, http.StatusConflict, err)
				} else if errors.Is(err, workbench.ErrInvalidBoardStatus) || errors.Is(err, workbench.ErrInvalidBoardCursor) || errors.Is(err, workbench.ErrInvalidBoardQuickFilter) {
					writeLifecycleCause(r, w, http.StatusBadRequest, err)
				} else {
					writeLifecycleInternalError(r, w, err)
				}
				return
			}
			writeLifecycleSuccess(r, w, http.StatusOK, response)
			return
		}
		response, err := service.QueryWithMissions(ctx, uid, request.QuickFilter)
		if err != nil {
			if errors.Is(err, workbench.ErrInvalidBoardQuickFilter) {
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
			} else {
				writeLifecycleInternalError(r, w, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, response)
	}
}

// TransitionWorkbenchBoardItemHandler validates a user-driven board transition.
func TransitionWorkbenchBoardItemHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := resolveWorkbenchUserID(r, svcCtx)
		if err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		var path struct {
			ID string `path:"id"`
		}
		if err := httpx.ParsePath(r, &path); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid work item id")
			return
		}
		var request types.WorkbenchTransitionRequest
		if err := decodeJSONBody(r, &request); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		ctx := workbenchRequestContext(r, uid)
		validated, err := workbench.NewBoardService(svcCtx.WorkbenchBoardRepo).ValidateTransition(ctx, uid, path.ID, workbench.BoardStatus(request.TargetStatus), request.ExpectedUpdatedAt)
		if err != nil {
			switch {
			case errors.Is(err, workbench.ErrInvalidBoardTarget), errors.Is(err, workbench.ErrForbiddenBoardMove), errors.Is(err, workbench.ErrPendingReviewAutomated):
				writeLifecycleCause(r, w, http.StatusUnprocessableEntity, err)
			case errors.Is(err, repo.ErrWorkbenchItemNotFound):
				writeLifecycleCause(r, w, http.StatusNotFound, err)
			case errors.Is(err, repo.ErrWorkbenchItemConflict):
				writeLifecycleCause(r, w, http.StatusConflict, err)
			default:
				writeLifecycleInternalError(r, w, err)
			}
			return
		}
		status := string(validated.To)
		expected := validated.ExpectedUpdatedAt.UTC().Format(time.RFC3339Nano)
		updated, err := logic.NewWorkItemService(ctx, svcCtx).Patch(path.ID, &types.PatchWorkItemRequest{Status: &status, ExpectedUpdatedAt: &expected})
		if err != nil {
			writeWorkItemMutationError(r, w, err)
			return
		}
		response := types.WorkbenchTransitionResponse{ID: path.ID, From: string(validated.From), To: string(validated.To), UpdatedAt: updated.UpdatedAt}
		writeLifecycleSuccess(r, w, http.StatusOK, response)
	}
}

// ListWorkbenchMentionsHandler returns visible @mentions from the rolling seven-day window.
func ListWorkbenchMentionsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := resolveWorkbenchUserID(r, svcCtx)
		if err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		query, err := parseWorkbenchMentionsQuery(r)
		if err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "待回复消息查询参数无效")
			return
		}
		ctx := workbenchRequestContext(r, uid)
		response, err := workbench.NewBoardService(svcCtx.WorkbenchBoardRepo).Mentions(ctx, uid)
		if err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		appendTaskUrgeMentions(ctx, svcCtx, response, uid)
		activityLogic := logic.NewActivityLogic(ctx, svcCtx)
		activityMentions, activityErr := activityLogic.ListMentionInbox(uid, time.Now().UTC().Add(-7*24*time.Hour))
		requirementIDs := make([]string, 0, len(response.List))
		for _, item := range response.List {
			requirementIDs = append(requirementIDs, item.RequirementID)
		}
		visibleRequirements, visibilityErr := visibleWorkbenchRequirementIDs(ctx, svcCtx, requirementIDs)
		if visibilityErr != nil {
			writeLifecycleInternalError(r, w, visibilityErr)
			return
		}
		filterWorkbenchMentions(response, visibleRequirements)
		if err := mergeAvailableActivityMentions(ctx, svcCtx, response, activityMentions, activityErr, query, activityLogic.LoadMentionInboxDetails); err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, response)
	}
}

type activityMentionHydration struct {
	ProjectID        string
	ObjectType       string
	ObjectID         string
	ObjectTitle      string
	ObjectNo         string
	RequirementID    string
	RequirementTitle string
	RequirementNo    string
	ContextLabel     string
	AssigneeUserID   string
	SpaceID          string
}

func activityMentionObjectKey(objectType, objectID string) string {
	return strings.TrimSpace(objectType) + "\x00" + strings.TrimSpace(objectID)
}

func loadActivityMentionHydration(ctx context.Context, svcCtx *svc.ServiceContext, items []logic.ActivityMentionInboxItem, visible map[string]bool) (map[string]activityMentionHydration, error) {
	return loadActivityMentionHydrationWithReader(ctx, svcCtx, items, visible, &workbenchObjectReader{service: svcCtx})
}
func loadActivityMentionHydrationWithReader(ctx context.Context, svcCtx *svc.ServiceContext, items []logic.ActivityMentionInboxItem, visible map[string]bool, reader *workbenchObjectReader) (map[string]activityMentionHydration, error) {
	hydration := make(map[string]activityMentionHydration)
	if svcCtx == nil || len(items) == 0 {
		return hydration, nil
	}
	requirementIDs := make([]string, 0, len(items))
	bugIDs := make([]string, 0, len(items))
	feedbackIDs := make([]string, 0, len(items))
	taskIDs := make([]string, 0, len(items))
	directProjectIDs := make([]string, 0, len(items))
	seenRequirements := make(map[string]struct{}, len(items))
	seenBugs := make(map[string]struct{}, len(items))
	seenTasks := make(map[string]struct{}, len(items))
	seenDirectProjects := make(map[string]struct{}, len(items))
	for _, item := range items {
		objectType := strings.TrimSpace(item.ObjectType)
		id := strings.TrimSpace(item.ObjectID)
		if id == "" || !visible[activityMentionObjectKey(objectType, id)] {
			continue
		}
		switch objectType {
		case string(types.ActivityObjectTypeFeedback):
			feedbackIDs = append(feedbackIDs, id)
		case string(types.ActivityObjectTypeRequirement):
			if _, exists := seenRequirements[id]; !exists {
				seenRequirements[id] = struct{}{}
				requirementIDs = append(requirementIDs, id)
			}
		case string(types.ActivityObjectTypeBug):
			if _, exists := seenBugs[id]; !exists {
				seenBugs[id] = struct{}{}
				bugIDs = append(bugIDs, id)
			}
		case string(types.ActivityObjectTypeTask):
			if _, exists := seenTasks[id]; !exists {
				seenTasks[id] = struct{}{}
				taskIDs = append(taskIDs, id)
			}
		case string(types.ActivityObjectTypeProject):
			if _, exists := seenDirectProjects[id]; !exists {
				seenDirectProjects[id] = struct{}{}
				directProjectIDs = append(directProjectIDs, id)
			}
		}
	}
	feedbacks, err := reader.loadFeedback(ctx, uniqueWorkbenchIDs(feedbackIDs))
	if err != nil {
		return nil, err
	}
	for _, row := range feedbacks {
		hydration[activityMentionObjectKey("feedback", row.ID)] = activityMentionHydration{ObjectType: "feedback", ObjectID: row.ID, ObjectTitle: row.Title, ObjectNo: row.FeedbackNo, SpaceID: row.SpaceID}
	}
	bugs := make([]*model.Bugs, 0, len(bugIDs))
	if len(bugIDs) > 0 && svcCtx.BugsModel != nil {
		var err error
		bugs, err = reader.loadBugs(ctx, bugIDs)
		if err != nil {
			return nil, err
		}
		for _, bug := range bugs {
			if bug != nil && bug.RequirementId.Valid {
				requirementID := strings.TrimSpace(bug.RequirementId.String)
				if requirementID != "" {
					if _, exists := seenRequirements[requirementID]; !exists {
						seenRequirements[requirementID] = struct{}{}
						requirementIDs = append(requirementIDs, requirementID)
					}
				}
			}
		}
	}
	tasks := make([]*model.WorkItems, 0, len(taskIDs))
	if len(taskIDs) > 0 && svcCtx.WorkItemsModel != nil {
		var err error
		tasks, err = reader.loadTasks(ctx, taskIDs)
		if err != nil {
			return nil, err
		}
		for _, task := range tasks {
			if task == nil {
				continue
			}
			requirementID := strings.TrimSpace(task.RequirementId)
			if requirementID != "" {
				if _, exists := seenRequirements[requirementID]; !exists {
					seenRequirements[requirementID] = struct{}{}
					requirementIDs = append(requirementIDs, requirementID)
				}
			}
		}
	}
	requirements := make([]*model.Requirements, 0, len(requirementIDs))
	if len(requirementIDs) > 0 && svcCtx.RequirementsModel != nil {
		var err error
		requirements, err = reader.loadRequirements(ctx, requirementIDs)
		if err != nil {
			return nil, err
		}
	}
	requirementByID := make(map[string]*model.Requirements, len(requirements))
	projectIDs := make([]string, 0, len(requirements)+len(bugs))
	seenProjects := make(map[string]struct{}, len(requirements))
	projectByObject := make(map[string]string, len(requirements)+len(bugs))
	for _, requirement := range requirements {
		if requirement == nil {
			continue
		}
		requirementByID[requirement.Id] = requirement
		key := activityMentionObjectKey(string(types.ActivityObjectTypeRequirement), requirement.Id)
		hydration[key] = activityMentionHydration{
			ObjectType:       string(types.ActivityObjectTypeRequirement),
			ObjectID:         requirement.Id,
			ObjectTitle:      strings.TrimSpace(requirement.Title),
			ObjectNo:         strings.TrimSpace(requirement.RequirementNo),
			RequirementID:    requirement.Id,
			RequirementTitle: strings.TrimSpace(requirement.Title),
			RequirementNo:    strings.TrimSpace(requirement.RequirementNo),
		}
		if requirement.ProjectId.Valid {
			projectID := strings.TrimSpace(requirement.ProjectId.String)
			if projectID != "" {
				projectByObject[key] = projectID
				if _, exists := seenProjects[projectID]; !exists {
					seenProjects[projectID] = struct{}{}
					projectIDs = append(projectIDs, projectID)
				}
			}
		}
	}
	for _, bug := range bugs {
		if bug == nil {
			continue
		}
		key := activityMentionObjectKey(string(types.ActivityObjectTypeBug), bug.Id)
		value := activityMentionHydration{ObjectType: string(types.ActivityObjectTypeBug), ObjectID: bug.Id, ObjectTitle: strings.TrimSpace(bug.Title), ObjectNo: strings.TrimSpace(bug.BugNo), AssigneeUserID: strings.TrimSpace(bug.AssigneeUserId.String)}
		if bug.RequirementId.Valid {
			value.RequirementID = strings.TrimSpace(bug.RequirementId.String)
			if requirement := requirementByID[value.RequirementID]; requirement != nil {
				value.RequirementTitle = strings.TrimSpace(requirement.Title)
				value.RequirementNo = strings.TrimSpace(requirement.RequirementNo)
				if requirement.ProjectId.Valid {
					projectByObject[key] = strings.TrimSpace(requirement.ProjectId.String)
				}
			}
		}
		if projectByObject[key] == "" && bug.ProjectId.Valid {
			projectByObject[key] = strings.TrimSpace(bug.ProjectId.String)
		}
		if projectID := projectByObject[key]; projectID != "" {
			if _, exists := seenProjects[projectID]; !exists {
				seenProjects[projectID] = struct{}{}
				projectIDs = append(projectIDs, projectID)
			}
		}
		hydration[key] = value
	}
	for _, task := range tasks {
		if task == nil {
			continue
		}
		key := activityMentionObjectKey(string(types.ActivityObjectTypeTask), task.Id)
		value := activityMentionHydration{
			ObjectType:     string(types.ActivityObjectTypeTask),
			ObjectID:       task.Id,
			ObjectTitle:    strings.TrimSpace(task.Title),
			AssigneeUserID: strings.TrimSpace(task.AssigneeUserId.String),
		}
		value.RequirementID = strings.TrimSpace(task.RequirementId)
		if requirement := requirementByID[value.RequirementID]; requirement != nil {
			value.RequirementTitle = strings.TrimSpace(requirement.Title)
			value.RequirementNo = strings.TrimSpace(requirement.RequirementNo)
			if requirement.ProjectId.Valid {
				projectByObject[key] = strings.TrimSpace(requirement.ProjectId.String)
			}
		}
		if projectID := projectByObject[key]; projectID != "" {
			if _, exists := seenProjects[projectID]; !exists {
				seenProjects[projectID] = struct{}{}
				projectIDs = append(projectIDs, projectID)
			}
		}
		hydration[key] = value
	}
	for _, projectID := range directProjectIDs {
		if _, exists := seenProjects[projectID]; !exists {
			seenProjects[projectID] = struct{}{}
			projectIDs = append(projectIDs, projectID)
		}
	}
	if svcCtx.ProjectsModel == nil || len(projectIDs) == 0 {
		return hydration, nil
	}
	projects, err := reader.loadProjects(ctx, projectIDs)
	if err != nil {
		return nil, err
	}
	projectNames := make(map[string]string, len(projects))
	for _, project := range projects {
		if project != nil {
			projectNames[project.Id] = strings.TrimSpace(project.Name)
			if _, direct := seenDirectProjects[project.Id]; direct {
				key := activityMentionObjectKey(string(types.ActivityObjectTypeProject), project.Id)
				projectByObject[key] = project.Id
				hydration[key] = activityMentionHydration{
					ObjectType:  string(types.ActivityObjectTypeProject),
					ObjectID:    project.Id,
					ObjectTitle: strings.TrimSpace(project.Name),
					ObjectNo:    strings.TrimSpace(project.ProjectKey),
				}
			}
		}
	}
	for key, projectID := range projectByObject {
		value := hydration[key]
		value.ContextLabel = projectNames[projectID]
		value.ProjectID = projectID
		hydration[key] = value
	}
	excludedSpaceIDs := workbenchIDSet(svcCtx.ConfPtr().WorkbenchExcludedSpaceIDs())
	if len(excludedSpaceIDs) > 0 {
		projectSpaces, err := reader.loadProjectSpaces(ctx, projectIDs)
		if err != nil {
			return nil, err
		}
		for key, projectID := range projectByObject {
			if excludedSpaceIDs[projectSpaces[projectID]] {
				delete(hydration, key)
			}
		}
	}
	return hydration, nil
}

func mergeActivityMentions(response *workbench.MentionsResponse, items []logic.ActivityMentionInboxItem, visible map[string]bool, hydration map[string]activityMentionHydration) {
	if response == nil || len(items) == 0 {
		return
	}
	seen := make(map[string]struct{}, len(response.List)+len(items))
	for _, item := range response.List {
		seen[item.ID] = struct{}{}
	}
	for _, item := range items {
		key := activityMentionObjectKey(item.ObjectType, item.ObjectID)
		if item.ID == "" || item.ObjectID == "" || !visible[key] {
			continue
		}
		if _, exists := seen[item.ID]; exists {
			continue
		}
		context, exists := hydration[key]
		if !exists || context.ObjectTitle == "" {
			continue
		}
		authorName := item.AuthorName
		if authorName == "" {
			authorName = item.AuthorID
		}
		response.List = append(response.List, workbench.MentionDTO{
			ID:               item.ID,
			ParentCommentID:  item.ParentItemID,
			ObjectType:       context.ObjectType,
			ObjectID:         context.ObjectID,
			ObjectTitle:      context.ObjectTitle,
			ObjectNo:         context.ObjectNo,
			SpaceID:          context.SpaceID,
			RequirementID:    context.RequirementID,
			RequirementTitle: context.RequirementTitle,
			Author: workbench.MentionAuthorDTO{
				ID: item.AuthorID, Name: authorName, AvatarURL: item.AuthorAvatar,
			},
			Type:                    "mention",
			Content:                 item.Content,
			At:                      item.OccurredAt.Format(time.RFC3339Nano),
			Read:                    item.Read,
			ContextLabel:            context.ContextLabel,
			Origin:                  item.Origin,
			TaskProgress:            item.TaskProgress,
			TaskProgressHandlerName: item.TaskProgressHandlerName,
			BugProgress:             item.BugProgress,
			BugProgressHandlerName:  item.BugProgressHandlerName,
		})
		seen[item.ID] = struct{}{}
	}
	sort.SliceStable(response.List, func(i, j int) bool {
		left, leftErr := time.Parse(time.RFC3339Nano, response.List[i].At)
		right, rightErr := time.Parse(time.RFC3339Nano, response.List[j].At)
		if leftErr != nil || rightErr != nil {
			return response.List[i].At > response.List[j].At
		}
		return left.After(right)
	})
	response.UnreadCount = 0
	for _, item := range response.List {
		if !item.Read {
			response.UnreadCount++
		}
	}
}

// mergeAvailableActivityMentions pages the visible messages first and hydrates
// only the Activity items on the returned page.
func mergeAvailableActivityMentions(ctx context.Context, svcCtx *svc.ServiceContext, response *workbench.MentionsResponse, activityMentions []logic.ActivityMentionInboxItem, activityErr error, query workbenchMentionsQuery, loadDetails func([]logic.ActivityMentionInboxItem) ([]logic.ActivityMentionInboxItem, error)) error {
	if activityErr != nil {
		logx.WithContext(ctx).Errorf("workbench activity mentions unavailable; serving PostgreSQL fallback: %v", activityErr)
		activityMentions = nil
	}
	visibleObjects := map[string]bool{}
	if len(activityMentions) > 0 {
		var err error
		if visibleObjects, err = visibleWorkbenchActivityObjects(ctx, svcCtx, activityMentions); err != nil {
			return err
		}
	}
	page := pageWorkbenchMentions(response.List, activityMentions, visibleObjects, query)
	response.List = page.Postgres
	if len(page.Activity) > 0 && loadDetails != nil {
		var err error
		if page.Activity, err = loadDetails(page.Activity); err != nil {
			return err
		}
	}
	if len(page.Activity) > 0 {
		hydration, err := loadActivityMentionHydration(ctx, svcCtx, page.Activity, visibleObjects)
		if err != nil {
			return err
		}
		if err := hydrateActivityProgressHandlers(ctx, svcCtx, page.Activity, hydration); err != nil {
			return err
		}
		mergeActivityMentions(response, page.Activity, visibleObjects, hydration)
		rank := make(map[string]int, len(page.order))
		for i, id := range page.order {
			rank[id] = i
		}
		sort.SliceStable(response.List, func(i, j int) bool { return rank[response.List[i].ID] < rank[response.List[j].ID] })
	}
	response.UnreadCount = page.UnreadCount
	response.NextCursor = page.NextCursor
	response.HasMore = page.HasMore
	return nil
}

func filterWorkbenchMentions(response *workbench.MentionsResponse, visible map[string]bool) {
	if response == nil {
		return
	}
	filtered := make([]workbench.MentionDTO, 0, len(response.List))
	unread := 0
	for _, item := range response.List {
		if !visible[item.RequirementID] {
			continue
		}
		filtered = append(filtered, item)
		if !item.Read {
			unread++
		}
	}
	response.List = filtered
	response.UnreadCount = unread
}

// MarkWorkbenchMentionReadHandler persists personal read state after the drawer opens.
func writeWorkbenchMentionReadError(r *http.Request, w http.ResponseWriter, err error) {
	if errors.Is(err, repo.ErrWorkbenchMentionNotFound) {
		writeLifecycleError(r, w, http.StatusNotFound, "mention not found")
		return
	}
	writeLifecycleInternalError(r, w, err)
}

func MarkWorkbenchMentionReadHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path struct {
			CommentID string `path:"commentId"`
		}
		if err := httpx.ParsePath(r, &path); err != nil || !isNonNilUUID(path.CommentID) {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid comment id")
			return
		}
		uid, err := resolveWorkbenchUserID(r, svcCtx)
		if err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		activityMatched, activityErr := logic.NewActivityLogic(r.Context(), svcCtx).MarkMentionInboxRead(uid, path.CommentID)
		if activityErr != nil && !errors.Is(activityErr, logic.ErrActivityStoreNotConfigured) {
			writeLifecycleInternalError(r, w, activityErr)
			return
		}
		if !activityMatched {
			if err := workbench.NewBoardService(svcCtx.WorkbenchBoardRepo).MarkMentionRead(r.Context(), uid, path.CommentID); err != nil {
				if !errors.Is(err, repo.ErrWorkbenchMentionNotFound) {
					writeWorkbenchMentionReadError(r, w, err)
					return
				}
				found, urgeErr := markTaskUrgeRead(r.Context(), svcCtx, uid, path.CommentID)
				if urgeErr != nil {
					writeWorkbenchMentionReadError(r, w, urgeErr)
					return
				}
				if !found {
					writeWorkbenchMentionReadError(r, w, err)
					return
				}
			}
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]bool{"read": true})
	}
}
