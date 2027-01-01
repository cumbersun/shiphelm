package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
	"golang.org/x/sync/errgroup"
	"gorm.io/gorm"
)

const (
	projectStatusTodo           = "planning"
	projectStatusDoing          = "in_progress"
	projectStatusDone           = "completed"
	projectNexusRollbackTimeout = 10 * time.Second
)

var (
	ErrProjectValidation       = errors.New("project validation failed")
	ErrProjectPermissionDenied = errors.New("project permission denied")
	ErrProjectConflict         = errors.New("project conflict")
	ErrProjectNotFound         = errors.New("project not found")
)

type projectLogicError struct {
	kind  error
	cause error
}

func (e *projectLogicError) Error() string { return e.cause.Error() }
func (e *projectLogicError) Unwrap() []error {
	return []error{e.kind, e.cause}
}

func wrapProjectLogicError(kind, cause error) error {
	if cause == nil || errors.Is(cause, kind) {
		return cause
	}
	return &projectLogicError{kind: kind, cause: cause}
}

func projectValidationError(message string) error {
	return wrapProjectLogicError(ErrProjectValidation, errors.New(message))
}

// ensureCallerMayCreateProject 是创建项目的身份门槛（REQ-9603），排在空间校验之前：
// 先回答"你这个身份能不能建项目"，再回答"能不能建在这个空间"。
func (l *LifecycleAPILogic) ensureCallerMayCreateProject() error {
	allowed, err := callerMayCreateProject(l.ctx, l.svcCtx)
	if err != nil {
		return err
	}
	if !allowed {
		return wrapProjectLogicError(ErrProjectPermissionDenied, errors.New(ProjectCreateDeniedMessage))
	}
	return nil
}

func (l *LifecycleAPILogic) ensureCallerMayCreateProjectInSpace(spaceID string) error {
	allowed, err := callerMayCreateInSpace(l.ctx, l.svcCtx, spaceID)
	if err != nil {
		return err
	}
	if !allowed {
		return wrapProjectLogicError(ErrProjectPermissionDenied, errors.New("您没有权限在此空间创建项目"))
	}
	return nil
}

func classifyProjectSelectableError(err error) error {
	if err == nil {
		return nil
	}
	switch err.Error() {
	case "business not found", "space not found":
		return wrapProjectLogicError(ErrProjectValidation, err)
	default:
		return err
	}
}

func (l *LifecycleAPILogic) ListProjectsV2(
	status, spaceID, businessID, view string,
	sortField, sortOrder string,
	priorities []string,
	updatedAtFrom, updatedAtTo int64,
	healthStatus, projectLevel, projectType string,
) (*types.LifecycleProjectsResponse, error) {
	if l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if strings.TrimSpace(status) != "" {
		normalizedStatus, err := normalizeProjectStatusInput(status)
		if err != nil {
			return nil, err
		}
		status = normalizedStatus
	}
	view, err := normalizeProjectView(view)
	if err != nil {
		return nil, err
	}

	// 从 context 读取权限范围
	scope, hasScope := ctxkey.GetListScope(l.ctx)

	// 若范围存在但为空，直接返回空列表
	if hasScope && len(scope.BusinessIDs) == 0 {
		return &types.LifecycleProjectsResponse{List: []types.LifecycleProject{}}, nil
	}

	// 构建 filter：优先用范围过滤
	filter := repo.ProjectListFilter{
		Status:        status,
		HealthStatus:  strings.TrimSpace(healthStatus),
		ProjectLevel:  strings.TrimSpace(projectLevel),
		ProjectType:   strings.TrimSpace(projectType),
		SpaceID:       strings.TrimSpace(spaceID),
		BusinessIDs:   scope.BusinessIDs,
		View:          view,
		CurrentUserID: strings.TrimSpace(l.resolveActorUserID("")),
	}

	rows, err := l.svcCtx.ProjectRepo.List(l.ctx, filter)
	if err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	resp, err := l.enrichProjectsWithMembers(rows)
	if err != nil {
		return nil, err
	}

	// 通用过滤：优先级多选 + 更新时间范围
	// Spec: .ray/docs/contracts/FEAT-r001-requirement-list-sorting.spec.md
	filterParams := ListFilterParams{
		Priorities:    priorities,
		UpdatedAtFrom: updatedAtFrom,
		UpdatedAtTo:   updatedAtTo,
	}
	if !filterParams.IsEmpty() {
		filtered := make([]types.LifecycleProject, 0, len(resp))
		for _, item := range resp {
			if !filterParams.MatchPriority(item.Priority) {
				continue
			}
			if !filterParams.MatchUpdatedAt(item.UpdatedAt) {
				continue
			}
			filtered = append(filtered, item)
		}
		resp = filtered
	}

	// 排序：非法 sortField 静默回退 updatedAt。
	sf := normalizeSortField(sortField, []string{"priority", "status", "updatedAt"}, "updatedAt")
	desc := ListSortParams{Field: sf, Order: sortOrder}.IsDesc()
	if len(resp) > 1 {
		sort.SliceStable(resp, func(i, j int) bool {
			var less bool
			switch sf {
			case "priority":
				wi := weightOr(PriorityWeight, resp[i].Priority, 99)
				wj := weightOr(PriorityWeight, resp[j].Priority, 99)
				less = wi < wj
			case "status":
				wi := weightOr(ProjectStatusWeight, resp[i].Status, 99)
				wj := weightOr(ProjectStatusWeight, resp[j].Status, 99)
				less = wi < wj
			default: // updatedAt
				less = resp[i].UpdatedAt < resp[j].UpdatedAt
			}
			if desc {
				return !less
			}
			return less
		})
	}

	return &types.LifecycleProjectsResponse{List: resp}, nil
}

// RestrictProjectListToAuthorizedSpaces 只收口未指定空间的项目列表响应。
// ListProjectsV2 本身保持空 spaceId 的原语义，全局导航等内部调用不受影响。
func RestrictProjectListToAuthorizedSpaces(ctx context.Context, resp *types.LifecycleProjectsResponse) {
	if resp == nil || IsSystemAdminFromCtx(ctx) {
		return
	}
	scope, hasScope := ctxkey.GetListScope(ctx)
	if !hasScope {
		return
	}
	allowed := make(map[string]struct{}, len(scope.SpaceIDs))
	for _, spaceID := range scope.SpaceIDs {
		spaceID = strings.TrimSpace(spaceID)
		if spaceID != "" {
			allowed[spaceID] = struct{}{}
		}
	}
	filtered := make([]types.LifecycleProject, 0, len(resp.List))
	for _, item := range resp.List {
		if _, ok := allowed[strings.TrimSpace(item.SpaceID)]; ok {
			filtered = append(filtered, item)
		}
	}
	resp.List = filtered
}

func normalizeProjectView(raw string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "" {
		return "all", nil
	}
	switch value {
	case "all", "created", "participating", "watching":
		return value, nil
	default:
		return "", fmt.Errorf("view must be all, created, participating or watching")
	}
}

func (l *LifecycleAPILogic) GetProjectSummary(spaceID string) (*types.LifecycleProjectSummaryResponse, error) {
	if l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	spaceID = strings.TrimSpace(spaceID)
	rows, err := l.listProjectRowsByView(spaceID, "all")
	if err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	participatingRows, err := l.listProjectRowsByView(spaceID, "participating")
	if err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	totalProjects := len(rows)
	completedProjects := 0
	participantUserIDs := make(map[string]struct{})
	myParticipatedProjects := len(participatingRows)
	for _, row := range rows {
		if isProjectStatusCompleted(row.Status) {
			completedProjects++
		}
	}
	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		firstErr  error
		semaphore = make(chan struct{}, 8)
	)
	for _, row := range rows {
		projectID := strings.TrimSpace(row.ID)
		if projectID == "" {
			continue
		}
		wg.Add(1)
		go func(pid string) {
			defer wg.Done()
			semaphore <- struct{}{}
			defer func() { <-semaphore }()
			members, _, err := l.svcCtx.ProjectRepo.ListMembers(l.ctx, pid, 1, 10000, "")
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}

			// 创建者、关注者不算参与人：仅统计 PARTICIPANT。
			localParticipantUserIDs := make(map[string]struct{})
			for _, member := range members {
				if strings.ToUpper(strings.TrimSpace(member.MemberType)) != "PARTICIPANT" {
					continue
				}
				memberUserID := strings.TrimSpace(member.UserID)
				if memberUserID == "" {
					continue
				}
				localParticipantUserIDs[memberUserID] = struct{}{}
			}
			mu.Lock()
			for memberUserID := range localParticipantUserIDs {
				participantUserIDs[memberUserID] = struct{}{}
			}
			mu.Unlock()
		}(projectID)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, mapProjectRepoLogicError(firstErr)
	}
	return &types.LifecycleProjectSummaryResponse{
		TotalProjects:          totalProjects,
		ParticipantCount:       len(participantUserIDs),
		CompletedProjects:      completedProjects,
		MyParticipatedProjects: myParticipatedProjects,
	}, nil
}

func (l *LifecycleAPILogic) listProjectRowsByView(spaceID, view string) ([]repo.ProjectRecord, error) {
	scope, hasScope := ctxkey.GetListScope(l.ctx)
	currentUserID := strings.TrimSpace(l.resolveActorUserID(""))
	// 业务线为空时仍可按「我创建/参与/关注」兜底；无用户且无业务线才空。
	if hasScope && len(scope.BusinessIDs) == 0 && currentUserID == "" {
		return []repo.ProjectRecord{}, nil
	}
	filter := repo.ProjectListFilter{
		SpaceID:       strings.TrimSpace(spaceID),
		View:          strings.TrimSpace(view),
		CurrentUserID: currentUserID,
	}
	if hasScope {
		filter.BusinessIDs = scope.BusinessIDs
	}
	return l.svcCtx.ProjectRepo.List(l.ctx, filter)
}

func (l *LifecycleAPILogic) CreateProject(req *types.CreateLifecycleProjectRequest) (*types.LifecycleProjectCreateResponse, error) {
	if l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if req == nil {
		return nil, projectValidationError("request body is required")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, projectValidationError("name is required")
	}
	spaceID := strings.TrimSpace(req.SpaceID)
	if spaceID == "" {
		return nil, projectValidationError("spaceId is required")
	}
	if err := l.ensureCallerMayCreateProject(); err != nil {
		return nil, err
	}
	if err := l.ensureCallerMayCreateProjectInSpace(spaceID); err != nil {
		return nil, err
	}

	//发起业务线
	businessID := strings.TrimSpace(req.BusinessID)
	//主导业务线（新建选填，与前端创建器一致）
	leadBusinessID := strings.TrimSpace(req.LeadBusinessID)
	collaborativeBusinessIDs := normalizeCollaborativeBusinessIDs(req.BusinessIDs, businessID, leadBusinessID)
	businessIDs := composeProjectBusinessIDsForStorage(businessID, leadBusinessID, collaborativeBusinessIDs)
	// 创建项目：用户主动选择业务线，同时校验选择规则和权限范围
	if err := l.validateBusinessIDsSelectable(businessIDs); err != nil {
		return nil, classifyProjectSelectableError(err)
	}
	projectType, err := normalizeProjectType(req.ProjectType, false)
	if err != nil {
		return nil, wrapProjectLogicError(ErrProjectValidation, err)
	}
	projectLevel, err := normalizeProjectLevel(req.ProjectLevel, true)
	if err != nil {
		return nil, wrapProjectLogicError(ErrProjectValidation, err)
	}
	priority, err := normalizePriority(req.Priority)
	if err != nil {
		return nil, wrapProjectLogicError(ErrProjectValidation, err)
	}
	plannedDeliveryDate, err := parseOptionalProjectDateInput(req.PlannedDeliveryDate)
	if err != nil {
		return nil, projectValidationError("plannedDeliveryDate must be unix timestamp, RFC3339 or YYYY-MM-DD")
	}
	plannedClosedDate, err := parseOptionalProjectDateInput(req.PlannedClosedDate)
	if err != nil {
		return nil, projectValidationError("plannedClosedDate must be unix timestamp, RFC3339 or YYYY-MM-DD")
	}
	approvalDate, err := parseOptionalProjectDateInput(req.ApprovalDate)
	if err != nil {
		return nil, projectValidationError("approvalDate must be unix timestamp, RFC3339 or YYYY-MM-DD")
	}
	relatedProjectIDs := dedupeStrings(req.RelatedProjectIDs)
	members, _, err := buildProjectMemberInputs(strings.TrimSpace(l.resolveActorUserID("")), req.Members)
	if err != nil {
		return nil, wrapProjectLogicError(ErrProjectValidation, err)
	}
	derivedOwnerUserIDs := deriveProjectOwnerUserIDsFromMembers(req.Members)
	ownerUserIDs, ownerUserID, err := l.resolveProjectOwnerInput(req.OwnerUserID, derivedOwnerUserIDs)
	if err != nil {
		return nil, wrapProjectLogicError(ErrProjectValidation, err)
	}
	actor := strings.TrimSpace(l.resolveActorUserID(""))
	row, err := l.svcCtx.ProjectRepo.Create(l.ctx, repo.CreateProjectInput{
		ProjectKey:    repo.GenerateProjectKey(name),
		ProjectSource: strings.TrimSpace(req.ProjectSource),
		// fiscalQuarter 在创建时按当前时间自动生成，格式：YYYY Qn（如 2026 Q1）。
		FiscalQuarter: formatFiscalQuarterFromTime(time.Now()),
		Name:          name,
		Description:   strings.TrimSpace(req.Description),
		Background:    strings.TrimSpace(req.Background),
		IncludeScope:  strings.TrimSpace(req.IncludeScope),
		ExcludeScope:  strings.TrimSpace(req.ExcludeScope),
		BusinessGoal:  strings.TrimSpace(req.BusinessGoal),
		Positioning:   strings.TrimSpace(req.Positioning),
		// lead_business_id 与 business_id 为独立业务概念，分别按请求值写入。
		LeadBusinessID: leadBusinessID,
		// 创建阶段不支持该字段，默认留空；后续通过 PATCH 更新。
		BenefitAchievement:  "",
		HealthStatus:        defaultHealthStatus(strings.TrimSpace(req.HealthStatus)),
		ProjectLevel:        projectLevel,
		ProgressDescription: strings.TrimSpace(req.ProgressDescription),
		SpaceID:             spaceID,
		BusinessID:          businessID,
		ProjectType:         projectType,
		Priority:            priority,
		Status: func(s string) string {
			s = strings.TrimSpace(s)
			if s != "" {
				return s
			}
			return "pending_approval"
		}(req.Status),
		OwnerUserID:         ownerUserID,
		PlannedDeliveryDate: plannedDeliveryDate,
		PlannedClosedDate:   plannedClosedDate,
		ApprovalDate:        approvalDate,
		CreatedBy:           actor,
		UpdatedBy:           actor,
		ExtraPayload:        buildProjectExtraPayloadWithMilestone(ownerUserIDs, "", req.Milestone),
		Members:             members,
	})
	if err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	// 写关联表：多业务线
	if l.svcCtx.BusinessLinkRepo != nil {
		if err := l.svcCtx.BusinessLinkRepo.ReplaceProjectBusinesses(l.ctx, row.ID, businessIDs); err != nil {
			return nil, fmt.Errorf("write project_business link: %w", err)
		}
	}
	// 写关联表：关联项目
	if len(relatedProjectIDs) > 0 {
		if l.svcCtx.ProjectRelationsModel == nil {
			return nil, fmt.Errorf("project relations not configured")
		}
		if err := l.svcCtx.ProjectRelationsModel.UpsertRelations(l.ctx, row.ID, relatedProjectIDs); err != nil {
			return nil, fmt.Errorf("write project_relations: %w", err)
		}
	}
	createdTags := []types.Tag{}
	if len(req.Tags) > 0 {
		if l.svcCtx.TagRepo == nil || l.svcCtx.ProjectTagRepo == nil {
			return nil, fmt.Errorf("database not configured")
		}
		tagResp, tagErr := NewTagLogic(l.ctx, l.svcCtx).PutProjectTags(row.ID, req.Tags)
		if tagErr != nil {
			return nil, tagErr
		}
		if tagResp != nil {
			createdTags = tagResp.Tags
		}
	}
	var nexusWikiID string
	if l.svcCtx.NexusClient == nil {
		logx.WithContext(l.ctx).Infof("[project_nexus] skip project wiki creation for project %s: nexus not configured", row.ID)
	} else {
		nexusWikiID, err = l.createProjectNexusBusinessWikiMapping(row.ID, name)
		if err != nil {
			return nil, err
		}
		if err := l.grantProjectNexusWikiWriters(nexusWikiID, businessIDs, projectKnowledgeWriterUserIDs(ownerUserIDs, members)); err != nil {
			return nil, err
		}
	}
	projectWebhook, err := l.enrichProjectWithMembers(row)
	if err != nil {
		return nil, err
	}
	projectWebhook.BusinessIDs = collaborativeBusinessIDs
	projectWebhook.RelatedProjectIDs = relatedProjectIDs
	projectWebhook.Tags = createdTags
	projectWebhook.WikiID = nexusWikiID
	projectWebhook.NexusWikiID = nexusWikiID
	l.publishProjectWebhookAfterCommit(projectWebhook, "project.created")

	if err := enqueueProjectCreatedActivityEvent(l.ctx, l.svcCtx, row); err != nil {
		return nil, err
	}
	return &types.LifecycleProjectCreateResponse{
		ID:                  row.ID,
		ProjectKey:          row.ProjectKey,
		ProjectNo:           formatProjectNo(row.ProjectNo),
		ProjectCode:         row.ProjectCode,
		ProjectSource:       row.ProjectSource,
		FiscalQuarter:       row.FiscalQuarter,
		Name:                row.Name,
		Description:         row.Description,
		Background:          row.Background,
		IncludeScope:        row.IncludeScope,
		ExcludeScope:        row.ExcludeScope,
		BusinessGoal:        row.BusinessGoal,
		Positioning:         row.Positioning,
		BenefitAchievement:  row.BenefitAchievement,
		HealthStatus:        row.HealthStatus,
		ProjectLevel:        row.ProjectLevel,
		ProgressDescription: row.ProgressDescription,
		Milestone:           resolveProjectMilestoneFromRecord(row),
		LeadBusinessID:      row.LeadBusinessID,
		BusinessID:          row.BusinessID,
		BusinessIDs:         collaborativeBusinessIDs,
		SpaceID:             row.SpaceID,
		BusinessName:        row.BusinessName,
		OwnerUserID:         row.OwnerUserID,
		OwnerUserIDs:        l.resolveProjectOwnerUserIDs(row),
		Owner:               l.resolveProjectOwner(row.OwnerUserID),
		Owners:              l.resolveProjectOwners(row),
		ProjectType:         row.ProjectType,
		Priority:            row.Priority,
		Status:              mapProjectStatusForResponse(row.Status),
		PlannedDeliveryDate: projectDateStringToUnix(row.PlannedDeliveryDate),
		PlannedClosedDate:   projectDateStringToUnix(row.PlannedClosedDate),
		ApprovalDate:        projectDateStringToUnix(row.ApprovalDate),
		ClosedDate:          projectDateStringToUnix(row.ClosedDate),
		ProjectClosed:       isProjectClosedFromRecord(row),
		RelatedProjectIDs:   relatedProjectIDs,
		Tags:                createdTags,
		KnowledgeBaseID:     resolveProjectKnowledgeBaseIDFromRecord(row),
		WikiID:              nexusWikiID,
		NexusWikiID:         nexusWikiID,
		CreatedAt:           row.CreatedAt.UTC().Unix(),
		UpdatedAt:           row.UpdatedAt.UTC().Unix(),
	}, nil
}

func (l *LifecycleAPILogic) createProjectNexusBusinessWikiMapping(projectID, projectName string) (string, error) {
	if err := l.requireProjectNexusWikiReady(); err != nil {
		return "", err
	}
	resp, err := createVerifiedNexusWiki(l.ctx, l.svcCtx.NexusClient, projectName)
	if err != nil {
		return "", err
	}
	if resp == nil || strings.TrimSpace(firstNonEmpty(resp.ID, resp.WikiID)) == "" {
		return "", fmt.Errorf("nexus wiki id is empty")
	}
	wikiID := strings.TrimSpace(firstNonEmpty(resp.ID, resp.WikiID))
	l.registerProjectNexusRollback(wikiID)
	wikiName := firstNonEmpty(strings.TrimSpace(resp.DisplayName), strings.TrimSpace(resp.Name), strings.TrimSpace(projectName))
	_, err = l.svcCtx.KnowledgeMappingRepo.UpsertProjectDefault(l.ctx, repo.KnowledgeMappingRecord{
		ProjectID:       strings.TrimSpace(projectID),
		WikiID:          wikiID,
		WikiName:        wikiName,
		RetrievalPolicy: map[string]any{},
		MaterialPolicy:  map[string]any{},
		Enabled:         true,
	})
	if err != nil {
		return "", err
	}
	return wikiID, nil
}

func (l *LifecycleAPILogic) registerProjectNexusRollback(wikiID string) {
	wikiID = strings.TrimSpace(wikiID)
	if wikiID == "" {
		return
	}
	l.afterRollbackOnly(func(committed *LifecycleAPILogic) {
		if committed == nil || committed.svcCtx == nil || committed.svcCtx.NexusClient == nil {
			return
		}
		baseContext := context.Background()
		if committed.ctx != nil {
			baseContext = context.WithoutCancel(committed.ctx)
		}
		cleanupContext, cancel := context.WithTimeout(baseContext, projectNexusRollbackTimeout)
		defer cancel()
		if err := committed.svcCtx.NexusClient.DeleteWiki(cleanupContext, wikiID); err != nil {
			logx.WithContext(committed.ctx).Errorf("delete rolled back project nexus wiki %s: %v", wikiID, err)
		}
	})
}

func (l *LifecycleAPILogic) requireProjectNexusWikiReady() error {
	if l == nil || l.svcCtx == nil {
		return errors.New("server not configured")
	}
	if l.svcCtx.NexusClient == nil {
		return errors.New("nexus not configured: project wiki cannot be created")
	}
	if l.svcCtx.KnowledgeMappingRepo == nil {
		return errors.New("nexus mapping repository not configured")
	}
	return nil
}

// EnsureProjectNexusWiki 为已存在的项目（通常是没有 mapping 行的历史项目）
// 幂等地补建 Nexus 业务 wiki + knowledge_source_mappings 行 + 业务线/项目成员写权限。
// 已废弃的 knowledge_bases 表不再创建。
//
// 调用方应确保 caller 已经过 ResourceAccessValidator 的 project 鉴权。
// 返回值 Created=true 表示本次新建，false 表示命中已存在的 mapping（幂等）。
func (l *LifecycleAPILogic) EnsureProjectNexusWiki(projectID string) (*types.LifecycleProjectNexusEnsureResponse, error) {
	if l == nil || l.svcCtx == nil {
		return nil, errors.New("server not configured")
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, errors.New("project id is required")
	}
	if l.svcCtx.KnowledgeMappingRepo == nil || l.svcCtx.NexusClient == nil {
		return nil, errors.New("nexus not configured")
	}

	project, err := l.svcCtx.ProjectRepo.Get(l.ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("project not found: %w", err)
	}

	if existing, gerr := l.svcCtx.KnowledgeMappingRepo.GetProjectDefault(l.ctx, projectID); gerr == nil &&
		existing.WikiID != "" && existing.Enabled {
		writerUserIDs, lerr := l.collectProjectWriterUserIDs(projectID, project)
		if lerr != nil {
			return nil, lerr
		}
		if err := l.grantProjectNexusWikiWriters(existing.WikiID, resolveProjectBusinessIDsFromRecord(project), writerUserIDs); err != nil {
			return nil, fmt.Errorf("grant writers for existing nexus wiki %s failed: %w", existing.WikiID, err)
		}
		return &types.LifecycleProjectNexusEnsureResponse{
			ProjectID: projectID,
			WikiID:    existing.WikiID,
			WikiName:  existing.WikiName,
			Created:   false,
		}, nil
	}

	wikiID, err := l.createProjectNexusBusinessWikiMapping(projectID, strings.TrimSpace(project.Name))
	if err != nil {
		return nil, fmt.Errorf("create nexus wiki: %w", err)
	}

	// helper 只返回 wikiID；wikiName 从 upsert 后的 mapping 行读回，避免重复计算/fallback 规则漂移。
	mapping, err := l.svcCtx.KnowledgeMappingRepo.GetProjectDefault(l.ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("read nexus mapping after create: %w", err)
	}

	businessIDs := resolveProjectBusinessIDsFromRecord(project)
	writerUserIDs, err := l.collectProjectWriterUserIDs(projectID, project)
	if err != nil {
		return nil, err
	}
	if len(businessIDs) > 0 || len(writerUserIDs) > 0 {
		if err := l.grantProjectNexusWikiWriters(wikiID, businessIDs, writerUserIDs); err != nil {
			// 不回滚 mapping（避免半生不熟的状态），但让上层知道出错了。
			return nil, fmt.Errorf("create nexus wiki %s, but grant writers failed: %w", wikiID, err)
		}
	}

	return &types.LifecycleProjectNexusEnsureResponse{
		ProjectID: projectID,
		WikiID:    wikiID,
		WikiName:  mapping.WikiName,
		Created:   true,
	}, nil
}

func (l *LifecycleAPILogic) collectProjectWriterUserIDs(projectID string, project repo.ProjectRecord) ([]string, error) {
	writerUserIDs := resolveProjectOwnerUserIDsFromRecord(project)
	if l == nil || l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return dedupeStrings(writerUserIDs), nil
	}
	rows, _, err := l.svcCtx.ProjectRepo.ListMembers(l.ctx, strings.TrimSpace(projectID), 1, 10000, "")
	if err != nil {
		return nil, fmt.Errorf("list project members: %w", mapProjectRepoLogicError(err))
	}
	for _, row := range rows {
		writerUserIDs = append(writerUserIDs, row.UserID)
	}
	return dedupeStrings(writerUserIDs), nil
}

func isNexusStatus(err error, statusCode int) bool {
	var nexusErr *nexus.Error
	return errors.As(err, &nexusErr) && nexusErr.StatusCode == statusCode
}

func (l *LifecycleAPILogic) grantProjectNexusWikiWriters(wikiID string, businessIDs []string, projectUserIDs []string) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.NexusClient == nil || l.svcCtx.KnowledgeBaseIdentityRepo == nil || strings.TrimSpace(wikiID) == "" {
		return nil
	}
	projectEmails, err := l.svcCtx.KnowledgeBaseIdentityRepo.ListUserEmails(l.ctx, projectUserIDs)
	if err != nil {
		return err
	}
	businessEmails := make([]string, 0)
	for _, businessID := range dedupeStrings(businessIDs) {
		items, err := l.svcCtx.KnowledgeBaseIdentityRepo.ListBusinessUserEmails(l.ctx, businessID)
		if err != nil {
			return err
		}
		businessEmails = append(businessEmails, items...)
	}
	emails := dedupeProjectEmails(append(projectEmails, businessEmails...))
	logx.WithContext(l.ctx).Infof("[project_nexus_permission] wiki_id=%s business_ids=%s project_user_ids=%d project_emails=%d business_emails=%d total_emails=%d",
		strings.TrimSpace(wikiID), strings.Join(dedupeStrings(businessIDs), ","), len(projectUserIDs), len(projectEmails), len(businessEmails), len(emails))
	if len(emails) == 0 {
		return nil
	}
	users := make([]nexus.GrantWikiUserPermissionRequest, 0, len(emails))
	for _, email := range emails {
		users = append(users, nexus.GrantWikiUserPermissionRequest{
			Identity:   email,
			Permission: "Write",
		})
	}
	return l.svcCtx.NexusClient.GrantWikiUserPermissions(l.ctx, strings.TrimSpace(wikiID), nexus.GrantWikiUserPermissionsRequest{Users: users})
}

func projectKnowledgeWriterUserIDs(ownerUserIDs []string, members []repo.AddProjectMemberInput) []string {
	userIDs := make([]string, 0, len(ownerUserIDs)+len(members))
	userIDs = append(userIDs, ownerUserIDs...)
	for _, member := range members {
		userIDs = append(userIDs, member.UserID)
	}
	return dedupeStrings(userIDs)
}

func dedupeProjectEmails(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		email := strings.ToLower(strings.TrimSpace(item))
		if email == "" {
			continue
		}
		if _, ok := seen[email]; ok {
			continue
		}
		seen[email] = struct{}{}
		out = append(out, email)
	}
	return out
}

func dedupeStrings(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func (l *LifecycleAPILogic) GetProject(id string) (*types.LifecycleProject, error) {
	if l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	row, err := l.svcCtx.ProjectRepo.Get(l.ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	if !callerMayReadSpace(l.ctx, row.SpaceID) {
		return nil, ErrPermSpaceRead
	}
	resp, err := l.enrichProjectWithMembers(row)
	if err != nil {
		return nil, err
	}
	return &resp, nil
}

func (l *LifecycleAPILogic) ListRelatedProjects(projectID string) (*types.LifecycleProjectsResponse, error) {
	if l.svcCtx == nil || l.svcCtx.ProjectRepo == nil || l.svcCtx.ProjectRelationsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("project id is required")
	}
	// Verify the source project exists
	if _, err := l.svcCtx.ProjectRepo.Get(l.ctx, projectID); err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	relatedIDs, err := l.svcCtx.ProjectRelationsModel.FindRelatedIDs(l.ctx, projectID)
	if err != nil {
		return nil, err
	}
	if len(relatedIDs) == 0 {
		return &types.LifecycleProjectsResponse{List: []types.LifecycleProject{}}, nil
	}
	records, err := l.svcCtx.ProjectRepo.BatchGet(l.ctx, relatedIDs)
	if err != nil {
		return nil, err
	}
	enriched, err := l.enrichProjectsWithMembers(records)
	if err != nil {
		return nil, err
	}
	return &types.LifecycleProjectsResponse{List: enriched}, nil
}

func (l *LifecycleAPILogic) PatchProject(id string, req *types.PatchLifecycleProjectRequest) (*types.LifecycleProjectPatchResponse, error) {
	if l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if req == nil {
		return nil, projectValidationError("request body is required")
	}
	current, err := l.svcCtx.ProjectRepo.Get(l.ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	spaceID := current.SpaceID
	if req.SpaceID != nil {
		spaceID = strings.TrimSpace(*req.SpaceID)
		if spaceID == "" {
			return nil, projectValidationError("spaceId is required")
		}
	}
	name := current.Name
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
		if name == "" {
			return nil, projectValidationError("name is required")
		}
	}
	description := current.Description
	if req.Description != nil {
		description = strings.TrimSpace(*req.Description)
	}
	projectSource := current.ProjectSource
	if req.ProjectSource != nil {
		projectSource = strings.TrimSpace(*req.ProjectSource)
	}
	fiscalQuarter := current.FiscalQuarter
	if req.FiscalQuarter != nil {
		fiscalQuarter = strings.TrimSpace(*req.FiscalQuarter)
	}
	background := current.Background
	if req.Background != nil {
		background = strings.TrimSpace(*req.Background)
	}
	includeScope := current.IncludeScope
	if req.IncludeScope != nil {
		includeScope = strings.TrimSpace(*req.IncludeScope)
	}
	excludeScope := current.ExcludeScope
	if req.ExcludeScope != nil {
		excludeScope = strings.TrimSpace(*req.ExcludeScope)
	}
	businessGoal := current.BusinessGoal
	if req.BusinessGoal != nil {
		businessGoal = strings.TrimSpace(*req.BusinessGoal)
	}
	positioning := current.Positioning
	if req.Positioning != nil {
		positioning = strings.TrimSpace(*req.Positioning)
	}
	benefitAchievement := current.BenefitAchievement
	if req.BenefitAchievement != nil {
		benefitAchievement = strings.TrimSpace(*req.BenefitAchievement)
	}
	healthStatus := current.HealthStatus
	if req.HealthStatus != nil {
		healthStatus = strings.TrimSpace(*req.HealthStatus)
	}
	projectLevel := current.ProjectLevel
	if req.ProjectLevel != nil {
		projectLevel = strings.TrimSpace(*req.ProjectLevel)
	}
	progressDescription := current.ProgressDescription
	if req.ProgressDescription != nil {
		progressDescription = strings.TrimSpace(*req.ProgressDescription)
	}
	milestone := resolveProjectMilestoneFromRecord(current)
	if req.Milestone != nil {
		milestone = strings.TrimSpace(*req.Milestone)
	}
	leadBusinessID := current.LeadBusinessID
	if req.LeadBusinessID != nil {
		leadBusinessID = strings.TrimSpace(*req.LeadBusinessID)
	}
	businessID := current.BusinessID
	// 读取当前 project_business 的落库全量集合（发起业务线 + 主导业务线 + 协作业务线）。
	var businessIDs []string
	if l.svcCtx.BusinessLinkRepo != nil {
		businessIDs, _ = l.svcCtx.BusinessLinkRepo.GetProjectBusinessIDs(l.ctx, strings.TrimSpace(id))
	}
	// 兼容旧数据：关联表为空时，用主业务线 + 主导业务线回填最小集合。
	if len(businessIDs) == 0 {
		businessIDs = composeProjectBusinessIDsForStorage(current.BusinessID, current.LeadBusinessID, nil)
	}
	currentCollaborativeBusinessIDs := filterCollaborativeBusinessIDs(businessIDs, current.BusinessID, current.LeadBusinessID)
	if req.BusinessID != nil {
		businessID = strings.TrimSpace(*req.BusinessID)
	}
	// lead_business_id 与 business_id 为独立业务概念，各自独立维护。
	collaborativeBusinessIDs := currentCollaborativeBusinessIDs
	if req.BusinessIDs != nil {
		collaborativeBusinessIDs = normalizeCollaborativeBusinessIDs(*req.BusinessIDs, businessID, leadBusinessID)
	} else {
		collaborativeBusinessIDs = normalizeCollaborativeBusinessIDs(collaborativeBusinessIDs, businessID, leadBusinessID)
	}
	businessIDs = composeProjectBusinessIDsForStorage(businessID, leadBusinessID, collaborativeBusinessIDs)
	// Patch：显式传入任一业务线相关字段时，按聚合后的全量集合校验。
	if req.BusinessID != nil || req.BusinessIDs != nil || req.LeadBusinessID != nil {
		if err := l.validateBusinessIDsSelectable(businessIDs); err != nil {
			return nil, classifyProjectSelectableError(err)
		}
	}
	projectType := current.ProjectType
	if req.ProjectType != nil {
		projectType, err = normalizeProjectType(*req.ProjectType, false)
		if err != nil {
			return nil, wrapProjectLogicError(ErrProjectValidation, err)
		}
	}
	priority := current.Priority
	if req.Priority != nil {
		priority, err = normalizePriority(*req.Priority)
		if err != nil {
			return nil, wrapProjectLogicError(ErrProjectValidation, err)
		}
	}
	status := current.Status
	if req.Status != nil {
		status, err = normalizeProjectStatusInput(*req.Status)
		if err != nil {
			return nil, wrapProjectLogicError(ErrProjectValidation, err)
		}
	}
	plannedDeliveryDate, err := parseOptionalDate(current.PlannedDeliveryDate)
	if err != nil {
		return nil, err
	}
	if req.PlannedDeliveryDate.Provided {
		if req.PlannedDeliveryDate.IsNull {
			plannedDeliveryDate = nil
		} else {
			plannedDeliveryDate, err = parseOptionalProjectDateInputStr(req.PlannedDeliveryDate.Value)
			if err != nil {
				return nil, projectValidationError("plannedDeliveryDate must be unix timestamp, RFC3339 or YYYY-MM-DD")
			}
		}
	}
	plannedClosedDate, err := parseOptionalDate(current.PlannedClosedDate)
	if err != nil {
		return nil, err
	}
	if req.PlannedClosedDate.Provided {
		if req.PlannedClosedDate.IsNull {
			plannedClosedDate = nil
		} else {
			plannedClosedDate, err = parseOptionalProjectDateInputStr(req.PlannedClosedDate.Value)
			if err != nil {
				return nil, projectValidationError("plannedClosedDate must be unix timestamp, RFC3339 or YYYY-MM-DD")
			}
		}
	}
	approvalDate, err := parseOptionalDate(current.ApprovalDate)
	if err != nil {
		return nil, err
	}
	if req.ApprovalDate.Provided {
		if req.ApprovalDate.IsNull {
			approvalDate = nil
		} else {
			approvalDate, err = parseOptionalProjectDateInputStr(req.ApprovalDate.Value)
			if err != nil {
				return nil, projectValidationError("approvalDate must be unix timestamp, RFC3339 or YYYY-MM-DD")
			}
		}
	}
	closedDate, err := parseOptionalDate(current.ClosedDate)
	if err != nil {
		return nil, err
	}
	if req.ProjectClosed != nil {
		if *req.ProjectClosed {
			if closedDate == nil {
				now := time.Now().UTC()
				dateOnly := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
				closedDate = &dateOnly
			}
		} else {
			// 显式设置 projectClosed=false 时，强制清空 closed_date。
			closedDate = nil
		}
	} else if status == projectStatusDone && closedDate == nil {
		now := time.Now().UTC()
		dateOnly := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		closedDate = &dateOnly
	}
	ownerUserIDs := l.resolveProjectOwnerUserIDs(current)
	ownerUserID := current.OwnerUserID
	if req.OwnerUserID != nil {
		ownerUserIDs, ownerUserID, err = l.resolveProjectOwnerInput(*req.OwnerUserID, []string{})
		if err != nil {
			return nil, wrapProjectLogicError(ErrProjectValidation, err)
		}
	}
	update := repo.UpdateProjectInput{
		ID:                  strings.TrimSpace(id),
		ProjectSource:       projectSource,
		FiscalQuarter:       fiscalQuarter,
		Name:                name,
		Description:         description,
		Background:          background,
		IncludeScope:        includeScope,
		ExcludeScope:        excludeScope,
		BusinessGoal:        businessGoal,
		Positioning:         positioning,
		LeadBusinessID:      leadBusinessID,
		BenefitAchievement:  benefitAchievement,
		HealthStatus:        &healthStatus,
		ProjectLevel:        &projectLevel,
		ProgressDescription: &progressDescription,
		SpaceID:             spaceID,
		BusinessID:          businessID,
		ProjectType:         projectType,
		Priority:            priority,
		Status:              status,
		OwnerUserID:         ownerUserID,
		PlannedDeliveryDate: plannedDeliveryDate,
		PlannedClosedDate:   plannedClosedDate,
		ApprovalDate:        approvalDate,
		ClosedDate:          closedDate,
		UpdatedBy:           strings.TrimSpace(l.resolveActorUserID("")),
		ExtraPayload:        buildProjectExtraPayloadWithMilestone(ownerUserIDs, firstNonNilString(req.KnowledgeBaseID, resolveProjectKnowledgeBaseIDFromRecord(current)), milestone),
	}
	updateLinks := (req.BusinessID != nil || req.BusinessIDs != nil || req.LeadBusinessID != nil) && l.svcCtx.BusinessLinkRepo != nil
	var updated repo.ProjectRecord
	if updateLinks && l.svcCtx.DefaultDB != nil {
		if err := l.checkProjectCollaborationAccess(update.ID, true, ""); err != nil {
			return nil, err
		}
		err = l.withProjectCollaborationWrite(update.ID, func(tx *gorm.DB, locked repo.ProjectRecord) error {
			// A lead/source-only edit must retain team changes saved since the initial read.
			if req.BusinessIDs == nil {
				links, readErr := repo.NewBusinessLinkRepository(tx).GetProjectBusinessIDs(l.ctx, update.ID)
				if readErr != nil {
					return readErr
				}
				collaborativeBusinessIDs = normalizeCollaborativeBusinessIDs(filterCollaborativeBusinessIDs(links, locked.BusinessID, locked.LeadBusinessID), businessID, leadBusinessID)
				businessIDs = composeProjectBusinessIDsForStorage(businessID, leadBusinessID, collaborativeBusinessIDs)
			}
			var updateErr error
			updated, updateErr = repo.NewProjectRepository(tx).Update(l.ctx, update)
			if updateErr != nil {
				return updateErr
			}
			return l.syncProjectCollaborationLinks(tx, update.ID, businessIDs, collaborativeBusinessIDs)
		})
	} else {
		updated, err = l.svcCtx.ProjectRepo.Update(l.ctx, update)
		if err == nil && updateLinks {
			err = l.svcCtx.BusinessLinkRepo.ReplaceProjectBusinesses(l.ctx, update.ID, businessIDs)
		}
	}
	if err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	// 更新关联项目
	if req.RelatedProjectIDs != nil {
		if l.svcCtx.ProjectRelationsModel == nil {
			return nil, fmt.Errorf("project relations not configured")
		}
		if err := l.svcCtx.ProjectRelationsModel.UpsertRelations(l.ctx, strings.TrimSpace(id), *req.RelatedProjectIDs); err != nil {
			return nil, fmt.Errorf("update project_relations: %w", err)
		}
	}
	nexusWikiID := l.projectDefaultNexusWikiID(updated.ID)
	projectWebhook, err := l.enrichProjectWithMembers(updated)
	if err != nil {
		return nil, err
	}
	projectWebhook.BusinessIDs = collaborativeBusinessIDs
	projectWebhook.WikiID = nexusWikiID
	projectWebhook.NexusWikiID = nexusWikiID
	l.publishProjectWebhookAfterCommit(projectWebhook, "project.updated")

	if err := enqueueProjectPatchActivityEvents(l.ctx, l.svcCtx, current, updated); err != nil {
		return nil, err
	}
	return &types.LifecycleProjectPatchResponse{
		ID:                  updated.ID,
		SpaceID:             updated.SpaceID,
		ProjectNo:           formatProjectNo(updated.ProjectNo),
		ProjectCode:         updated.ProjectCode,
		ProjectSource:       updated.ProjectSource,
		FiscalQuarter:       updated.FiscalQuarter,
		Name:                updated.Name,
		Background:          updated.Background,
		IncludeScope:        updated.IncludeScope,
		ExcludeScope:        updated.ExcludeScope,
		BusinessGoal:        updated.BusinessGoal,
		Positioning:         updated.Positioning,
		BenefitAchievement:  updated.BenefitAchievement,
		HealthStatus:        updated.HealthStatus,
		ProjectLevel:        updated.ProjectLevel,
		ProgressDescription: updated.ProgressDescription,
		Milestone:           resolveProjectMilestoneFromRecord(updated),
		LeadBusinessID:      updated.LeadBusinessID,
		OwnerUserID:         updated.OwnerUserID,
		OwnerUserIDs:        l.resolveProjectOwnerUserIDs(updated),
		Owner:               l.resolveProjectOwner(updated.OwnerUserID),
		Owners:              l.resolveProjectOwners(updated),
		ProjectType:         updated.ProjectType,
		Priority:            updated.Priority,
		PlannedDeliveryDate: projectDateStringToUnix(updated.PlannedDeliveryDate),
		PlannedClosedDate:   projectDateStringToUnix(updated.PlannedClosedDate),
		ApprovalDate:        projectDateStringToUnix(updated.ApprovalDate),
		ClosedDate:          projectDateStringToUnix(updated.ClosedDate),
		ProjectClosed:       isProjectClosedFromRecord(updated),
		KnowledgeBaseID:     resolveProjectKnowledgeBaseIDFromRecord(updated),
		WikiID:              nexusWikiID,
		NexusWikiID:         nexusWikiID,
		UpdatedAt:           updated.UpdatedAt.UTC().Unix(),
	}, nil
}

func (l *LifecycleAPILogic) publishProjectWebhookAfterCommit(project types.LifecycleProject, eventType string) {
	if l != nil && l.afterCommit != nil {
		queue := l.afterCommit
		*queue = append(*queue, func(committed *LifecycleAPILogic) {
			if committed != nil {
				publishProjectWebhookEventAsync(committed.ctx, committed.svcCtx, project, eventType)
			}
		})
		return
	}
	if l != nil {
		publishProjectWebhookEventAsync(l.ctx, l.svcCtx, project, eventType)
	}
}

func (l *LifecycleAPILogic) resolveProjectOwnerInput(ownerUserIDs []string, fallback []string) ([]string, string, error) {
	if ownerUserIDs == nil {
		if len(fallback) == 0 {
			return nil, "", nil
		}
		return fallback, fallback[0], nil
	}
	normalized := make([]string, 0, len(ownerUserIDs))
	seen := make(map[string]struct{}, len(ownerUserIDs))
	for _, userID := range ownerUserIDs {
		userID = strings.TrimSpace(userID)
		if userID == "" {
			continue
		}
		if _, exists := seen[userID]; exists {
			continue
		}
		if l != nil && l.svcCtx != nil && l.svcCtx.UsersModel != nil {
			if _, err := l.svcCtx.UsersModel.FindOne(l.ctx, userID); err != nil {
				return nil, "", fmt.Errorf("ownerUserId user not found")
			}
		}
		seen[userID] = struct{}{}
		normalized = append(normalized, userID)
	}
	if len(normalized) == 0 {
		if len(fallback) == 0 {
			return []string{}, "", nil
		}
		return fallback, fallback[0], nil
	}
	return normalized, normalized[0], nil
}

func defaultHealthStatus(v string) string {
	if v == "" {
		return "normal"
	}
	return v
}

func deriveProjectOwnerUserIDsFromMembers(members []types.CreateLifecycleProjectMemberRoleGroup) []string {
	if len(members) == 0 {
		return nil
	}
	owners := make([]string, 0)
	seen := make(map[string]struct{})
	appendUsers := func(group types.CreateLifecycleProjectMemberRoleGroup) {
		for _, rawUserID := range group.Users {
			userID := strings.TrimSpace(rawUserID)
			if userID == "" {
				continue
			}
			if _, exists := seen[userID]; exists {
				continue
			}
			seen[userID] = struct{}{}
			owners = append(owners, userID)
		}
	}
	// 新逻辑优先按 memberType=OWNER 推导负责人。
	for _, member := range members {
		if strings.EqualFold(strings.TrimSpace(member.MemberType), "OWNER") {
			appendUsers(member)
		}
	}
	// 兼容旧数据/旧前端：如果未显式传 OWNER，则按历史 roleKey 回退。
	if len(owners) == 0 {
		for _, member := range members {
			roleKey := strings.TrimSpace(member.RoleKey)
			if strings.EqualFold(roleKey, "PM") || strings.EqualFold(roleKey, "PD") {
				appendUsers(member)
			}
		}
	}
	return owners
}

func (l *LifecycleAPILogic) DeleteProject(id string) (map[string]any, error) {
	return l.deleteProjectWithWiki(id, l.projectDefaultNexusWikiID(id))
}

func (l *LifecycleAPILogic) deleteProjectWithWiki(id, nexusWikiID string) (map[string]any, error) {
	if l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	projectID := strings.TrimSpace(id)
	current, err := l.svcCtx.ProjectRepo.Get(l.ctx, projectID)
	if err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	businessIDs := resolveProjectBusinessIDsFromRecord(current)
	if l.svcCtx.BusinessLinkRepo != nil {
		if ids, err := l.svcCtx.BusinessLinkRepo.GetProjectBusinessIDs(l.ctx, projectID); err == nil && len(ids) > 0 {
			businessIDs = ids
		}
	}
	var members []types.LifecycleProjectRoleGroup
	if rows, _, err := l.svcCtx.ProjectRepo.ListMembers(l.ctx, projectID, 1, 10000, ""); err == nil {
		members = groupProjectMembers(rows)
	}
	if err := l.svcCtx.ProjectRepo.Delete(l.ctx, projectID, strings.TrimSpace(l.resolveActorUserID(""))); err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	if err := l.deleteNexusWikiIfConfigured(projectID, nexusWikiID); err != nil {
		return nil, err
	}
	projectForWebhook := mapProjectRecord(current)
	projectForWebhook.BusinessIDs = businessIDs
	projectForWebhook.Members = members
	projectForWebhook.Owner = l.resolveProjectOwner(current.OwnerUserID)
	projectForWebhook.Owners = l.resolveProjectOwners(current)
	projectForWebhook.WikiID = nexusWikiID
	projectForWebhook.NexusWikiID = nexusWikiID

	l.afterCommitOrRun(func(committed *LifecycleAPILogic) {
		publishProjectWebhookEventAsync(committed.ctx, committed.svcCtx, projectForWebhook, "project.deleted")
	})
	if err := enqueueProjectDeletedActivityEvent(l.ctx, l.svcCtx, current); err != nil {
		return nil, err
	}
	return map[string]any{"id": projectID, "message": "deleted successfully"}, nil
}

func (l *LifecycleAPILogic) projectDefaultNexusWikiID(projectID string) string {
	if l == nil || l.svcCtx == nil || l.svcCtx.KnowledgeMappingRepo == nil {
		return ""
	}
	mapping, err := l.svcCtx.KnowledgeMappingRepo.GetProjectDefault(l.ctx, strings.TrimSpace(projectID))
	if err != nil || !mapping.Enabled {
		return ""
	}
	return strings.TrimSpace(mapping.WikiID)
}

func (l *LifecycleAPILogic) deleteNexusWikiIfConfigured(projectID, wikiID string) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.NexusClient == nil || strings.TrimSpace(wikiID) == "" {
		return nil
	}
	projectID = strings.TrimSpace(projectID)
	wikiID = strings.TrimSpace(wikiID)
	logx.WithContext(l.ctx).Infof("[project_nexus_delete] step=binding_query project_id=%s wiki_id=%s", projectID, wikiID)
	// Codriver stores the Wiki ID but not Nexus's Project ID. Query by Wiki,
	// then require a unique active primary Project binding before disabling it.
	bindings, err := l.svcCtx.NexusClient.ListProjectWikiBindings(l.ctx, wikiID, "", "")
	if err != nil {
		logx.WithContext(l.ctx).Errorf("[project_nexus_delete] step=binding_query_failed project_id=%s wiki_id=%s err=%v", projectID, wikiID, err)
		return fmt.Errorf("query nexus project wiki bindings: %w", err)
	}
	matched := make([]nexus.ProjectWikiBindingSummary, 0, len(bindings.Items))
	for _, binding := range bindings.Items {
		if binding.ObjectType == "Project" && binding.WikiID == wikiID && binding.Relation == "primary" && binding.Status == "active" {
			matched = append(matched, binding)
		}
	}
	logx.WithContext(l.ctx).Infof("[project_nexus_delete] step=binding_query_done project_id=%s wiki_id=%s returned=%d matched=%d", projectID, wikiID, len(bindings.Items), len(matched))
	if len(matched) > 1 {
		err := fmt.Errorf("project_wiki_binding_ambiguous: project=%s wiki=%s", projectID, wikiID)
		logx.WithContext(l.ctx).Errorf("[project_nexus_delete] step=binding_ambiguous project_id=%s wiki_id=%s matched=%d", projectID, wikiID, len(matched))
		return err
	}
	if len(matched) == 1 {
		binding := matched[0]
		logx.WithContext(l.ctx).Infof("[project_nexus_delete] step=binding_disable project_id=%s wiki_id=%s binding_id=%s workspace_id=%s revision=%s", projectID, wikiID, binding.BindingID, binding.WorkspaceID, binding.BindingRevision)
		if _, err := l.svcCtx.NexusClient.DisableProjectWikiBinding(l.ctx, binding.WikiID, binding.BindingID, nexus.DisableProjectWikiBindingRequest{WorkspaceID: binding.WorkspaceID, ExpectedBindingRevision: binding.BindingRevision, Reason: "Disable Project Wiki binding before Wiki deletion"}); err != nil {
			logx.WithContext(l.ctx).Errorf("[project_nexus_delete] step=binding_disable_failed project_id=%s wiki_id=%s binding_id=%s err=%v", projectID, wikiID, binding.BindingID, err)
			return fmt.Errorf("disable nexus project wiki binding: %w", err)
		}
		logx.WithContext(l.ctx).Infof("[project_nexus_delete] step=binding_disabled project_id=%s wiki_id=%s binding_id=%s", projectID, wikiID, binding.BindingID)
	}
	logx.WithContext(l.ctx).Infof("[project_nexus_delete] step=wiki_delete project_id=%s wiki_id=%s", projectID, wikiID)
	if err := l.svcCtx.NexusClient.DeleteWiki(l.ctx, wikiID); err != nil {
		logx.WithContext(l.ctx).Errorf("[project_nexus_delete] step=wiki_delete_failed project_id=%s wiki_id=%s err=%v", projectID, wikiID, err)
		return mapNexusWikiDeleteError(err)
	}
	logx.WithContext(l.ctx).Infof("[project_nexus_delete] step=wiki_deleted project_id=%s wiki_id=%s", projectID, wikiID)
	if l.svcCtx.KnowledgeMappingRepo != nil {
		if err := l.svcCtx.KnowledgeMappingRepo.DeleteWikiMappings(l.ctx, wikiID); err != nil {
			logx.WithContext(l.ctx).Errorf("[project_nexus_delete] step=mapping_cleanup_failed project_id=%s wiki_id=%s err=%v", projectID, wikiID, err)
			return err
		}
	}
	logx.WithContext(l.ctx).Infof("[project_nexus_delete] step=completed project_id=%s wiki_id=%s", projectID, wikiID)
	return nil
}

func (l *LifecycleAPILogic) ListProjectMembers(projectID string, page, pageSize int, memberType string) (*types.LifecycleProjectMembersResponse, error) {
	if l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	normalizedMemberType, err := normalizeProjectMemberTypeFilter(memberType)
	if err != nil {
		return nil, err
	}
	pid := strings.TrimSpace(projectID)
	project, err := l.svcCtx.ProjectRepo.Get(l.ctx, pid)
	if err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	if !callerMayReadSpace(l.ctx, project.SpaceID) {
		return nil, ErrPermSpaceRead
	}
	rows, total, err := l.svcCtx.ProjectRepo.ListMembers(l.ctx, pid, page, pageSize, normalizedMemberType)
	if err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	groups := groupProjectMembers(rows)

	// 兜底：从 project_role_instances 补没有成员的角色
	roleInsts, err := l.svcCtx.ProjectRepo.ListRoleInstances(l.ctx, pid)
	if err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	existingKeys := make(map[string]struct{}, len(groups))
	for _, g := range groups {
		key := strings.TrimSpace(g.RoleKey) + "|" + strings.ToUpper(strings.TrimSpace(g.MemberType))
		existingKeys[key] = struct{}{}
	}
	for _, ri := range roleInsts {
		if normalizedMemberType != "" && !strings.EqualFold(ri.MemberType, normalizedMemberType) {
			continue
		}
		key := strings.TrimSpace(ri.RoleKey) + "|" + strings.ToUpper(strings.TrimSpace(ri.MemberType))
		if _, exists := existingKeys[key]; exists {
			continue
		}
		roleID, roleName := l.lookupProjectRoleKey(ri.RoleKey)
		groups = append(groups, types.LifecycleProjectRoleGroup{
			RoleID:     roleID,
			RoleKey:    ri.RoleKey,
			RoleName:   roleName,
			MemberType: strings.ToUpper(strings.TrimSpace(ri.MemberType)),
			Users:      []types.LifecycleProjectRoleUser{},
		})
	}

	// PMO 兜底：OWNER 或 PARTICIPANT 请求中若无 PMO 角色，补一条空成员的 PMO 记录。
	targetTypes := []string{"OWNER", "PARTICIPANT"}
	if normalizedMemberType != "" {
		targetTypes = []string{normalizedMemberType}
	}
	for _, mt := range targetTypes {
		pmoKey := "PMO|" + mt
		if _, exists := existingKeys[pmoKey]; !exists {
			roleID, roleName := l.lookupProjectRoleKey("PMO")
			groups = append(groups, types.LifecycleProjectRoleGroup{
				RoleID:     roleID,
				RoleKey:    "PMO",
				RoleName:   roleName,
				MemberType: mt,
				Users:      []types.LifecycleProjectRoleUser{},
			})
			existingKeys[pmoKey] = struct{}{}
		}
	}

	return &types.LifecycleProjectMembersResponse{Members: groups, Total: total, Page: page, PageSize: pageSize}, nil
}

func (l *LifecycleAPILogic) AddProjectMember(projectID string, req *types.AddLifecycleProjectMemberRequest) (*types.LifecycleProjectMemberCreateResponse, error) {
	if !IsAdminFromCtx(l.ctx) {
		userID, err := GetUserIDFromCtx(l.ctx)
		if err != nil {
			return nil, err
		}
		isMember, err := IsProjectMember(l.ctx, l.svcCtx, strings.TrimSpace(projectID), userID)
		if err != nil {
			return nil, err
		}
		if !isMember {
			return nil, ErrPermProjectMember
		}
	}
	if l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if req == nil {
		return nil, fmt.Errorf("request body is required")
	}
	memberType := strings.ToUpper(strings.TrimSpace(req.MemberType))
	if memberType == "" {
		return nil, fmt.Errorf("memberType is required")
	}
	if memberType != "OWNER" && memberType != "PARTICIPANT" && memberType != "WATCHER" {
		return nil, fmt.Errorf("memberType must be OWNER, PARTICIPANT or WATCHER")
	}
	userIDs, err := normalizeProjectMemberUsers(req.Users)
	if err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	// 同一个项目关注人不能重复添加
	if memberType == "WATCHER" {
		existingWatchers, _, listErr := l.svcCtx.ProjectRepo.ListMembers(l.ctx, projectID, 1, 10000, "WATCHER")
		if listErr != nil {
			return nil, mapProjectRepoLogicError(listErr)
		}
		existingByUserID := make(map[string]struct{}, len(existingWatchers))
		for _, watcher := range existingWatchers {
			existingByUserID[strings.TrimSpace(watcher.UserID)] = struct{}{}
		}
		duplicated := make([]string, 0, len(userIDs))
		for _, userID := range userIDs {
			if _, exists := existingByUserID[userID]; exists {
				duplicated = append(duplicated, userID)
			}
		}
		if len(duplicated) > 0 {
			return nil, fmt.Errorf("project watcher already exists: %s", strings.Join(duplicated, ","))
		}
	}
	roleKey, err := l.resolveProjectMemberRoleKey(strings.TrimSpace(req.RoleKey), userIDs)
	if err != nil {
		return nil, err
	}
	actorUserID := strings.TrimSpace(l.resolveActorUserID(""))
	var firstRow repo.ProjectMemberRecord
	for idx, userID := range userIDs {
		row, addErr := l.svcCtx.ProjectRepo.AddMember(l.ctx, repo.AddProjectMemberInput{
			ProjectID:  projectID,
			UserID:     userID,
			RoleKey:    roleKey,
			MemberType: memberType,
			CreatedBy:  actorUserID,
			UpdatedBy:  actorUserID,
		})
		if addErr != nil {
			return nil, mapProjectRepoLogicError(addErr)
		}
		if idx == 0 {
			firstRow = row
		}
	}
	// 确保角色实例存在
	if err := l.svcCtx.ProjectRepo.AddRoleInstance(l.ctx, repo.AddProjectRoleInstanceInput{
		ProjectID:  projectID,
		MemberType: memberType,
		RoleKey:    roleKey,
		CreatedBy:  actorUserID,
	}); err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	if err := l.grantProjectMemberKnowledgeBaseWriters(projectID, userIDs, actorUserID); err != nil {
		return nil, err
	}
	if err := l.publishProjectMembersChanged(projectID); err != nil {
		return nil, err
	}
	// 成员改完立刻补进协作群；afterCommitOrRun 保证在事务里时等提交后再跑
	// （同步走独立连接，读不到未提交的成员）。正确性仍由对账 worker 兜底。
	l.afterCommitOrRun(func(run *LifecycleAPILogic) {
		TriggerLarkChatMemberSync(run.svcCtx, larkChatObjectProject, projectID)
	})
	return &types.LifecycleProjectMemberCreateResponse{ID: firstRow.ID, ProjectID: firstRow.ProjectID, UserID: firstRow.UserID, RoleID: firstRow.RoleID, IsPrimary: firstRow.IsPrimary, JoinedAt: firstRow.JoinedAt.UTC().Unix()}, nil
}

func (l *LifecycleAPILogic) PatchProjectMembers(projectID string, req *types.PatchLifecycleProjectMembersRequest) (*types.LifecycleProjectRoleGroup, error) {
	if !IsAdminFromCtx(l.ctx) {
		userID, err := GetUserIDFromCtx(l.ctx)
		if err != nil {
			return nil, err
		}
		isMember, err := IsProjectMember(l.ctx, l.svcCtx, strings.TrimSpace(projectID), userID)
		if err != nil {
			return nil, err
		}
		if !isMember {
			return nil, ErrPermProjectMember
		}
	}
	if l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if req == nil {
		return nil, fmt.Errorf("request body is required")
	}
	projectID = strings.TrimSpace(projectID)
	memberType := strings.ToUpper(strings.TrimSpace(req.MemberType))
	if memberType == "" {
		return nil, fmt.Errorf("memberType is required")
	}
	if memberType != "OWNER" && memberType != "PARTICIPANT" && memberType != "WATCHER" {
		return nil, fmt.Errorf("memberType must be OWNER, PARTICIPANT or WATCHER")
	}
	userIDs, err := normalizeProjectMemberUsers(req.Users)
	if err != nil {
		return nil, err
	}
	roleKey := strings.TrimSpace(req.RoleKey)
	if roleKey == "" && len(userIDs) == 0 && memberType == "WATCHER" {
		// 清空关注人时，不强制传 roleKey，按 memberType 匹配所有关注人。
		roleKey = ""
	} else {
		roleKey, err = l.resolveProjectMemberRoleKey(roleKey, userIDs)
		if err != nil {
			return nil, err
		}
	}
	if _, err := l.svcCtx.ProjectRepo.Get(l.ctx, projectID); err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	rows, _, err := l.svcCtx.ProjectRepo.ListMembers(l.ctx, projectID, 1, 10000, "")
	if err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	actorUserID := strings.TrimSpace(l.resolveActorUserID(""))
	// 以 userId + memberType + roleKey 作为唯一成员关系键：
	// - 同 roleKey 下，不在本次请求里的旧成员需要被移除（支持替换和置空）。
	requestedUserSet := make(map[string]struct{}, len(userIDs))
	for _, userID := range userIDs {
		requestedUserSet[userID] = struct{}{}
	}
	for _, item := range rows {
		if !strings.EqualFold(strings.TrimSpace(item.MemberType), memberType) {
			continue
		}
		if roleKey != "" && !strings.EqualFold(strings.TrimSpace(item.RoleKey), roleKey) {
			continue
		}
		if _, keep := requestedUserSet[strings.TrimSpace(item.UserID)]; keep {
			continue
		}
		if err := mapProjectRepoLogicError(l.svcCtx.ProjectRepo.DeleteMember(l.ctx, projectID, item.UserID, item.MemberType, item.RoleKey, actorUserID)); err != nil {
			return nil, err
		}
	}
	// 以 userId + memberType + roleKey 作为唯一成员关系键：
	// - 已存在同键关系：跳过，不重复添加；
	// - 不存在同键关系：新增；
	// 说明：这里刻意不做 UpdateMember，避免把"同一用户在同 memberType 下的其他 roleKey 关系"覆盖掉。
	existsByCompositeKey := make(map[string]struct{}, len(rows))
	for _, item := range rows {
		key := strings.TrimSpace(item.UserID) + "|" +
			strings.ToUpper(strings.TrimSpace(item.MemberType)) + "|" +
			strings.ToUpper(strings.TrimSpace(item.RoleKey))
		existsByCompositeKey[key] = struct{}{}
	}
	normalizedRoleKey := strings.ToUpper(strings.TrimSpace(roleKey))
	for _, userID := range userIDs {
		compositeKey := userID + "|" + memberType + "|" + normalizedRoleKey
		if _, exists := existsByCompositeKey[compositeKey]; exists {
			continue
		}
		if _, err := l.svcCtx.ProjectRepo.AddMember(l.ctx, repo.AddProjectMemberInput{
			ProjectID:  projectID,
			UserID:     userID,
			RoleKey:    roleKey,
			MemberType: memberType,
			CreatedBy:  actorUserID,
			UpdatedBy:  actorUserID,
		}); err != nil {
			return nil, mapProjectRepoLogicError(err)
		}
		existsByCompositeKey[compositeKey] = struct{}{}
	}
	// 区分「角色删除」与「人员清空」：
	// - action="delete"：删除角色实例，同时上面已移除所有成员；
	// - action="replace"（默认）：确保角色实例存在，即使人员为空。
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "delete" {
		if err := l.svcCtx.ProjectRepo.DeleteRoleInstance(l.ctx, projectID, memberType, roleKey, actorUserID); err != nil {
			return nil, mapProjectRepoLogicError(err)
		}
		// 成员改完立刻补进协作群；afterCommitOrRun 保证在事务里时等提交后再跑
		// （同步走独立连接，读不到未提交的成员）。正确性仍由对账 worker 兜底。
		l.afterCommitOrRun(func(run *LifecycleAPILogic) {
			TriggerLarkChatMemberSync(run.svcCtx, larkChatObjectProject, projectID)
		})
		return &types.LifecycleProjectRoleGroup{RoleKey: roleKey, MemberType: memberType, Users: []types.LifecycleProjectRoleUser{}}, nil
	}
	if err := l.svcCtx.ProjectRepo.AddRoleInstance(l.ctx, repo.AddProjectRoleInstanceInput{
		ProjectID:  projectID,
		MemberType: memberType,
		RoleKey:    roleKey,
		CreatedBy:  actorUserID,
	}); err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	updatedRows, _, err := l.svcCtx.ProjectRepo.ListMembers(l.ctx, projectID, 1, 10000, "")
	if err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	if err := l.grantProjectMemberKnowledgeBaseWriters(projectID, userIDs, actorUserID); err != nil {
		return nil, err
	}
	if err := enqueueProjectMembersActivityEvent(l.ctx, l.svcCtx, projectID, memberType, roleKey, "project_member_added", userIDs); err != nil {
		return nil, err
	}
	groups := groupProjectMembers(updatedRows)
	publishProjectMembersWebhookEventAsync(l.ctx, l.svcCtx, projectID, groups)
	// 成员改完立刻补进协作群；afterCommitOrRun 保证在事务里时等提交后再跑
	// （同步走独立连接，读不到未提交的成员）。正确性仍由对账 worker 兜底。
	l.afterCommitOrRun(func(run *LifecycleAPILogic) {
		TriggerLarkChatMemberSync(run.svcCtx, larkChatObjectProject, projectID)
	})
	for _, group := range groups {
		if group.RoleKey == roleKey && strings.EqualFold(group.MemberType, memberType) {
			return &group, nil
		}
	}
	return &types.LifecycleProjectRoleGroup{RoleKey: roleKey, MemberType: memberType, Users: []types.LifecycleProjectRoleUser{}}, nil
}

func (l *LifecycleAPILogic) resolveProjectMemberRoleKey(reqRoleKey string, userIDs []string) (string, error) {
	if roleKey := strings.TrimSpace(reqRoleKey); roleKey != "" {
		return roleKey, nil
	}
	// req.RoleKey 为空时，按 user_roles.role_id -> roles.role_key 兜底。
	if l == nil || l.svcCtx == nil || l.svcCtx.UserRolesModel == nil || l.svcCtx.RolesModel == nil || len(userIDs) == 0 {
		return "", fmt.Errorf("roleKey is required")
	}
	fallbackUserID := strings.TrimSpace(userIDs[0])
	roleIDs, err := l.svcCtx.UserRolesModel.FindActiveRoleIDsByUserID(l.ctx, fallbackUserID)
	if err != nil {
		return "", err
	}
	for _, roleID := range roleIDs {
		role, findErr := l.svcCtx.RolesModel.FindOne(l.ctx, strings.TrimSpace(roleID))
		if findErr != nil {
			if errors.Is(findErr, model.ErrNotFound) {
				continue
			}
			return "", findErr
		}
		if roleKey := strings.TrimSpace(role.RoleKey); roleKey != "" {
			return roleKey, nil
		}
	}
	return "", fmt.Errorf("roleKey is required")
}

func (l *LifecycleAPILogic) publishProjectMembersChanged(projectID string) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return nil
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil
	}
	rows, _, err := l.svcCtx.ProjectRepo.ListMembers(l.ctx, projectID, 1, 10000, "")
	if err != nil {
		logxWithWebhookError("load project members for webhook event", mapProjectRepoLogicError(err))
		return nil
	}
	publishProjectMembersWebhookEventAsync(l.ctx, l.svcCtx, projectID, groupProjectMembers(rows))
	return nil
}

func (l *LifecycleAPILogic) grantProjectMemberKnowledgeBaseWriters(projectID string, userIDs []string, actor string) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return nil
	}
	project, err := l.svcCtx.ProjectRepo.Get(l.ctx, strings.TrimSpace(projectID))
	if err != nil {
		return mapProjectRepoLogicError(err)
	}
	targetUserIDs := dedupeStrings(userIDs)
	if len(targetUserIDs) == 0 {
		return nil
	}
	wikiID := ""
	if l.svcCtx.KnowledgeMappingRepo != nil {
		if rec, err := l.svcCtx.KnowledgeMappingRepo.GetProjectDefault(l.ctx, project.ID); err == nil && rec.Enabled {
			wikiID = rec.WikiID
		}
	}
	return l.grantProjectNexusWikiWriters(wikiID, []string{project.BusinessID}, targetUserIDs)
}

// userIDsOutsideBusinessCoverage 返回「不在 businessID 业务线内」的 userID 子集。
// 业务线内用户已通过 BUSINESS grant 拿到 KB 访问权，不需要再单独 grant/revoke 个人 grant。
// 入参为空 / businessID 为空 / service 未配置时，原样返回（不阻挡主流程）。
func (l *LifecycleAPILogic) userIDsOutsideBusinessCoverage(businessID string, userIDs []string) ([]string, error) {
	userIDs = dedupeStrings(userIDs)
	if len(userIDs) == 0 {
		return []string{}, nil
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.KnowledgeBaseIdentityRepo == nil {
		return userIDs, nil
	}
	businessID = strings.TrimSpace(businessID)
	if businessID == "" {
		return userIDs, nil
	}
	businessEmails, err := l.svcCtx.KnowledgeBaseIdentityRepo.ListBusinessUserEmails(l.ctx, businessID)
	if err != nil {
		return nil, err
	}
	businessSet := make(map[string]struct{}, len(businessEmails))
	for _, e := range businessEmails {
		e = strings.ToLower(strings.TrimSpace(e))
		if e != "" {
			businessSet[e] = struct{}{}
		}
	}
	if len(businessSet) == 0 {
		return userIDs, nil
	}
	emailMap, err := l.svcCtx.KnowledgeBaseIdentityRepo.GetUserEmailsByUserID(l.ctx, userIDs)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(userIDs))
	for _, uid := range userIDs {
		if e := strings.ToLower(strings.TrimSpace(emailMap[uid])); e != "" {
			if _, covered := businessSet[e]; covered {
				continue
			}
		}
		out = append(out, uid)
	}
	return out, nil
}

// revokeProjectMemberKnowledgeBaseWriters 与 grant 对称：删除个人 USER grant + 调用 Nexus DELETE。
// 业务线内用户已由 BUSINESS grant 覆盖，不动。
func (l *LifecycleAPILogic) revokeProjectMemberKnowledgeBaseWriters(projectID string, userIDs []string, actor string) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return nil
	}
	project, err := l.svcCtx.ProjectRepo.Get(l.ctx, strings.TrimSpace(projectID))
	if err != nil {
		return mapProjectRepoLogicError(err)
	}
	knowledgeBaseID := resolveProjectKnowledgeBaseIDFromRecord(project)
	targetUserIDs, err := l.userIDsOutsideBusinessCoverage(project.BusinessID, userIDs)
	if err != nil {
		return err
	}
	if len(targetUserIDs) == 0 {
		return nil
	}
	// KB 端：soft-delete grant_type=USER 行
	if knowledgeBaseID != "" && l.svcCtx.KnowledgeBasePermissionRepo != nil {
		if err := l.svcCtx.KnowledgeBasePermissionRepo.RevokeWriters(l.ctx, repo.RevokeKnowledgeBaseWriterInput{
			KnowledgeBaseID: knowledgeBaseID,
			UserIDs:         targetUserIDs,
			RevokedBy:       actor,
		}); err != nil {
			return err
		}
	}
	// Nexus 端：逐个调 DELETE，失败仅 warn（远端 API 可能尚未支持）
	wikiID := ""
	if l.svcCtx.KnowledgeMappingRepo != nil {
		if rec, mErr := l.svcCtx.KnowledgeMappingRepo.GetProjectDefault(l.ctx, project.ID); mErr == nil && rec.Enabled {
			wikiID = rec.WikiID
		}
	}
	if wikiID != "" && l.svcCtx.NexusClient != nil && l.svcCtx.KnowledgeBaseIdentityRepo != nil {
		emailMap, err := l.svcCtx.KnowledgeBaseIdentityRepo.GetUserEmailsByUserID(l.ctx, targetUserIDs)
		if err != nil {
			return err
		}
		for _, uid := range targetUserIDs {
			email := strings.ToLower(strings.TrimSpace(emailMap[uid]))
			if email == "" {
				continue
			}
			if rerr := l.svcCtx.NexusClient.RevokeWikiUserPermission(l.ctx, wikiID, email); rerr != nil {
				logx.WithContext(l.ctx).Errorf("[project_nexus_permission] revoke failed, wikiID=%s identity=%s err=%v", wikiID, email, rerr)
			}
		}
	}
	return nil
}

func (l *LifecycleAPILogic) DeleteProjectMember(projectID, userID, memberType, roleKey string) error {
	if !IsAdminFromCtx(l.ctx) {
		actorID, err := GetUserIDFromCtx(l.ctx)
		if err != nil {
			return err
		}
		isMember, err := IsProjectMember(l.ctx, l.svcCtx, strings.TrimSpace(projectID), actorID)
		if err != nil {
			return err
		}
		if !isMember {
			return ErrPermProjectMember
		}
	}
	if l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return fmt.Errorf("database not configured")
	}
	projectID = strings.TrimSpace(projectID)
	userID = strings.TrimSpace(userID)
	roleKey = strings.TrimSpace(roleKey)
	memberType, err := normalizeProjectMemberTypeFilter(memberType)
	if err != nil {
		return err
	}
	if memberType == "" {
		return fmt.Errorf("member_type is required")
	}
	if roleKey == "" {
		return fmt.Errorf("roleKey is required")
	}
	actor := strings.TrimSpace(l.resolveActorUserID(""))
	if err := mapProjectRepoLogicError(l.svcCtx.ProjectRepo.DeleteMember(l.ctx, projectID, userID, memberType, roleKey, actor)); err != nil {
		return err
	}
	rows, _, err := l.svcCtx.ProjectRepo.ListMembers(l.ctx, projectID, 1, 10000, "")
	if err != nil {
		return mapProjectRepoLogicError(err)
	}
	// 放在「该用户还挂着别的角色」与「彻底移出项目」两条返回路径之前，两条都要
	// 重算群成员：某个角色解绑后剩余集合变了，指纹得跟上。afterCommitOrRun 保证
	// 在事务里时等提交后再跑（同步走独立连接，读不到未提交的成员）。
	l.afterCommitOrRun(func(run *LifecycleAPILogic) {
		TriggerLarkChatMemberSync(run.svcCtx, larkChatObjectProject, projectID)
	})
	for _, row := range rows {
		if strings.TrimSpace(row.UserID) == userID {
			return l.publishProjectMembersChanged(projectID)
		}
	}
	if err := l.revokeProjectMemberKnowledgeBaseWriters(projectID, []string{userID}, actor); err != nil {
		return err
	}
	if err := enqueueProjectMembersActivityEvent(l.ctx, l.svcCtx, projectID, memberType, roleKey, "project_member_removed", []string{userID}); err != nil {
		return err
	}
	return l.publishProjectMembersChanged(projectID)
}

func (l *LifecycleAPILogic) ListProjectRisks(projectID, sortField, sortOrder string) (*types.LifecycleProjectRisksResponse, error) {
	if l.svcCtx == nil || l.svcCtx.ProjectRepo == nil || l.svcCtx.ProjectRiskRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	normalizedSortField, normalizedSortOrder, err := normalizeProjectRiskSort(sortField, sortOrder)
	if err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("project id is required")
	}
	if _, err := l.svcCtx.ProjectRepo.Get(l.ctx, projectID); err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	rows, err := l.svcCtx.ProjectRiskRepo.ListByProject(l.ctx, projectID, normalizedSortField, normalizedSortOrder)
	if err != nil {
		return nil, mapProjectRiskRepoLogicError(err)
	}
	items := make([]types.LifecycleProjectRisk, 0, len(rows))
	for _, row := range rows {
		items = append(items, l.mapProjectRiskRecord(row))
	}
	return &types.LifecycleProjectRisksResponse{
		Items: items,
		Total: int64(len(items)),
	}, nil
}

func (l *LifecycleAPILogic) CreateProjectRisk(projectID string, req *types.CreateLifecycleProjectRiskRequest) (*types.LifecycleProjectRisk, error) {
	if l.svcCtx == nil || l.svcCtx.ProjectRepo == nil || l.svcCtx.ProjectRiskRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("project id is required")
	}
	if req == nil {
		return nil, fmt.Errorf("request body is required")
	}
	riskDescription := strings.TrimSpace(req.RiskDescription)
	if riskDescription == "" {
		return nil, fmt.Errorf("riskDescription is required")
	}
	ownerUserID := strings.TrimSpace(req.OwnerUserID)
	if ownerUserID == "" {
		return nil, fmt.Errorf("ownerUserId is required")
	}
	if _, err := l.svcCtx.ProjectRepo.Get(l.ctx, projectID); err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	if l.svcCtx.UsersModel != nil {
		if _, err := l.svcCtx.UsersModel.FindOne(l.ctx, ownerUserID); err != nil {
			return nil, fmt.Errorf("ownerUserId user not found")
		}
	}
	actor := strings.TrimSpace(l.resolveActorUserID(""))
	created, err := l.svcCtx.ProjectRiskRepo.Create(l.ctx, repo.CreateProjectRiskInput{
		ProjectID:       projectID,
		RiskDescription: riskDescription,
		OwnerUserID:     ownerUserID,
		RiskLevel:       parseProjectRiskLevelForStorage(req.RiskLevel),
		CreatedBy:       actor,
		UpdatedBy:       actor,
	})
	if err != nil {
		return nil, mapProjectRiskRepoLogicError(err)
	}
	if err := enqueueProjectRiskActivityEvent(l.ctx, l.svcCtx, projectID, created.ID, "project_risk_created", "", created.RiskDescription); err != nil {
		return nil, err
	}
	resp := l.mapProjectRiskRecord(created)
	return &resp, nil
}

func (l *LifecycleAPILogic) DeleteProjectRisk(projectID, riskID string) error {
	if l.svcCtx == nil || l.svcCtx.ProjectRepo == nil || l.svcCtx.ProjectRiskRepo == nil {
		return fmt.Errorf("database not configured")
	}
	projectID = strings.TrimSpace(projectID)
	riskID = strings.TrimSpace(riskID)
	if projectID == "" || riskID == "" {
		return fmt.Errorf("project id and riskId are required")
	}
	if _, err := l.svcCtx.ProjectRepo.Get(l.ctx, projectID); err != nil {
		return mapProjectRepoLogicError(err)
	}
	current, err := l.svcCtx.ProjectRiskRepo.Get(l.ctx, riskID)
	if err != nil {
		return mapProjectRiskRepoLogicError(err)
	}
	if current.ProjectID != projectID {
		return fmt.Errorf("project risk not found")
	}
	actor := strings.TrimSpace(l.resolveActorUserID(""))
	if err := l.svcCtx.ProjectRiskRepo.Delete(l.ctx, riskID, actor); err != nil {
		return mapProjectRiskRepoLogicError(err)
	}
	if err := enqueueProjectRiskActivityEvent(l.ctx, l.svcCtx, projectID, current.ID, "project_risk_changed", current.RiskDescription, ""); err != nil {
		return err
	}
	return nil
}

func (l *LifecycleAPILogic) mapProjectRiskRecord(row repo.ProjectRiskRecord) types.LifecycleProjectRisk {
	return types.LifecycleProjectRisk{
		ID:              row.ID,
		RiskDescription: row.RiskDescription,
		RiskLevel:       formatProjectRiskLevelForResponse(row.RiskLevel),
		OwnerUserID:     row.OwnerUserID,
		Owner:           l.resolveProjectOwner(row.OwnerUserID),
		CreatedAt:       row.CreatedAt.UTC().Unix(),
		UpdatedAt:       row.UpdatedAt.UTC().Unix(),
	}
}

func parseProjectRiskLevelForStorage(raw string) int {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "critical":
		return 1
	case "high":
		return 2
	case "low":
		return 4
	default:
		return 3
	}
}

func formatProjectRiskLevelForResponse(level int) string {
	switch level {
	case 1:
		return "critical"
	case 2:
		return "high"
	case 4:
		return "low"
	default:
		return "medium"
	}
}

func normalizeProjectRiskSort(sortField, sortOrder string) (string, string, error) {
	field := strings.ToLower(strings.TrimSpace(sortField))
	order := strings.ToLower(strings.TrimSpace(sortOrder))
	if field == "" {
		if order != "" && order != "asc" && order != "desc" {
			return "", "", fmt.Errorf("sortOrder must be asc or desc")
		}
		if order == "" {
			order = "desc"
		}
		return "createdAt", order, nil
	}
	if field != "risklevel" && field != "createdat" {
		return "", "", fmt.Errorf("sortField must be riskLevel or createdAt")
	}
	if order != "" && order != "asc" && order != "desc" {
		return "", "", fmt.Errorf("sortOrder must be asc or desc")
	}
	if order == "" {
		if field == "risklevel" {
			order = "asc"
		} else {
			order = "desc"
		}
	}
	if field == "risklevel" {
		return "riskLevel", order, nil
	}
	return "createdAt", order, nil
}

func normalizeProjectType(raw string, allowDefault bool) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		if allowDefault {
			return "construction", nil
		}
		return "", fmt.Errorf("projectType is required")
	}
	// 新枚举值（active=true）
	switch strings.ToLower(value) {
	case "construction", "evolution", "improvement", "governance", "iteration":
		return strings.ToLower(value), nil
	}
	// 旧值兼容（active=false）
	switch strings.ToUpper(value) {
	case "业务立项项目", "BUSINESS":
		return "construction", nil
	case "技术立项项目", "TECH":
		return "evolution", nil
	case "常规迭代需求", "ITERATION":
		return "iteration", nil
	}
	return "", fmt.Errorf("projectType must be one of: construction, evolution, improvement, governance, iteration")
}

// normalizeProjectLevel 规范化项目等级；allowDefault=true 时空值默认 A（与新建项目前端默认一致）。
func normalizeProjectLevel(raw string, allowDefault bool) (string, error) {
	value := strings.ToUpper(strings.TrimSpace(raw))
	if value == "" {
		if allowDefault {
			return "A", nil
		}
		return "", nil
	}
	switch value {
	case "S", "A", "B", "C":
		return value, nil
	}
	return "", fmt.Errorf("projectLevel must be one of: S, A, B, C")
}

func normalizePriority(raw string) (string, error) {
	value := strings.ToUpper(strings.TrimSpace(raw))
	if value == "" {
		return "", nil
	}
	if value != "P0" && value != "P1" && value != "P2" && value != "P3" {
		return "", fmt.Errorf("priority must be P0, P1, P2 or P3")
	}
	return value, nil
}

func formatFiscalQuarterFromTime(at time.Time) string {
	cst := time.FixedZone("CST", 8*3600)
	current := at.In(cst)
	quarter := (int(current.Month())-1)/3 + 1
	return fmt.Sprintf("%d Q%d", current.Year(), quarter)
}

func normalizeProjectMemberTypeFilter(raw string) (string, error) {
	value := strings.ToUpper(strings.TrimSpace(raw))
	if value == "" {
		return "", nil
	}
	switch value {
	case "OWNER", "PARTICIPANT", "WATCHER":
		return value, nil
	default:
		return "", fmt.Errorf("memberType must be OWNER, PARTICIPANT or WATCHER")
	}
}

func parseOptionalDate(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parsed, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return nil, err
	}
	utc := parsed.UTC()
	return &utc, nil
}

func parseOptionalProjectDateInput(input *types.LifecycleDateTimeInput) (*time.Time, error) {
	if input == nil {
		return nil, nil
	}
	raw := input.String()
	if raw == "" {
		return nil, nil
	}
	if unixSeconds, err := input.Unix(); err == nil && unixSeconds != nil {
		cst := time.FixedZone("CST", 8*3600)
		parsed := time.Unix(*unixSeconds, 0).In(cst)
		dateOnly := time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, time.UTC)
		return &dateOnly, nil
	}
	parsed, err := parseScheduleDateTime("", raw)
	if err != nil {
		return nil, err
	}
	dateOnly := time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, time.UTC)
	return &dateOnly, nil
}

func parseOptionalProjectDateInputStr(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	unixVal, err := strconv.ParseInt(raw, 10, 64)
	if err == nil {
		cst := time.FixedZone("CST", 8*3600)
		parsed := time.Unix(unixVal, 0).In(cst)
		dateOnly := time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, time.UTC)
		return &dateOnly, nil
	}
	parsed, err := parseScheduleDateTime("", raw)
	if err != nil {
		return nil, err
	}
	dateOnly := time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, time.UTC)
	return &dateOnly, nil
}

func projectDateStringToUnix(raw string) *int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	cst := time.FixedZone("CST", 8*3600)
	parsed, err := time.ParseInLocation("2006-01-02", raw, cst)
	if err != nil {
		return nil
	}
	ts := parsed.Unix()
	return &ts
}

func mapProjectRecord(row repo.ProjectRecord) types.LifecycleProject {
	return types.LifecycleProject{
		ID:                  row.ID,
		ProjectKey:          row.ProjectKey,
		ProjectNo:           formatProjectNo(row.ProjectNo),
		ProjectCode:         row.ProjectCode,
		ProjectSource:       row.ProjectSource,
		FiscalQuarter:       row.FiscalQuarter,
		Name:                row.Name,
		Description:         row.Description,
		Background:          row.Background,
		IncludeScope:        row.IncludeScope,
		ExcludeScope:        row.ExcludeScope,
		BusinessGoal:        row.BusinessGoal,
		Positioning:         row.Positioning,
		BenefitAchievement:  row.BenefitAchievement,
		HealthStatus:        row.HealthStatus,
		ProjectLevel:        row.ProjectLevel,
		ProgressDescription: row.ProgressDescription,
		Milestone:           resolveProjectMilestoneFromRecord(row),
		SpaceID:             row.SpaceID,
		SpaceName:           row.SpaceName,
		BusinessID:          row.BusinessID,
		LeadBusinessID:      row.LeadBusinessID,
		BusinessIDs:         filterCollaborativeBusinessIDs(resolveProjectBusinessIDsFromRecord(row), row.BusinessID, row.LeadBusinessID),
		BusinessName:        row.BusinessName,
		OwnerUserID:         row.OwnerUserID,
		OwnerUserIDs:        resolveProjectOwnerUserIDsFromRecord(row),
		ProjectType:         row.ProjectType,
		Status:              mapProjectStatusForResponse(row.Status),
		Priority:            row.Priority,
		PlannedDeliveryDate: projectDateStringToUnix(row.PlannedDeliveryDate),
		PlannedClosedDate:   projectDateStringToUnix(row.PlannedClosedDate),
		ApprovalDate:        projectDateStringToUnix(row.ApprovalDate),
		ClosedDate:          projectDateStringToUnix(row.ClosedDate),
		ProjectClosed:       isProjectClosedFromRecord(row),
		KnowledgeBaseID:     resolveProjectKnowledgeBaseIDFromRecord(row),
		CreatedAt:           row.CreatedAt.UTC().Unix(),
		UpdatedAt:           row.UpdatedAt.UTC().Unix(),
	}
}

func isProjectClosedFromRecord(row repo.ProjectRecord) bool {
	return strings.TrimSpace(row.ClosedDate) != ""
}

func formatProjectNo(projectNo *int64) string {
	if projectNo == nil {
		return ""
	}
	return fmt.Sprintf("PRJ-%04d", *projectNo)
}

func mapProjectStatusForResponse(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "planning", "todo", "design":
		return "planning"
	case "in_progress", "doing":
		return "in_progress"
	case "completed", "done":
		return "completed"
	default:
		return strings.TrimSpace(raw)
	}
}

func normalizeProjectStatusInput(raw string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	switch value {
	// 旧值兼容
	case "todo", "planning", "design":
		return projectStatusTodo, nil
	case "doing", "in_progress":
		return projectStatusDoing, nil
	case "done", "completed":
		return projectStatusDone, nil
	// 新枚举值（active=true）
	case "pending_approval", "approved", "executing", "verifying", "pending_closure", "closed", "cancelled", "terminated":
		return value, nil
	default:
		return "", fmt.Errorf("status must be one of: pending_approval, approved, executing, verifying, pending_closure, closed, cancelled, terminated, planning, in_progress, completed, TODO, DOING, DONE or design")
	}
}

func isProjectStatusCompleted(raw string) bool {
	value := strings.ToLower(strings.TrimSpace(raw))
	return value == "completed" || value == "done" || value == "closed" || value == "cancelled" || value == "terminated"
}

func (l *LifecycleAPILogic) enrichProjectWithMembers(row repo.ProjectRecord) (types.LifecycleProject, error) {
	project := mapProjectRecord(row)
	project.Owner = l.resolveProjectOwner(row.OwnerUserID)
	project.Owners = l.resolveProjectOwners(row)
	// 从关联表读取多业务线
	if l != nil && l.svcCtx != nil && l.svcCtx.BusinessLinkRepo != nil {
		if ids, err := l.svcCtx.BusinessLinkRepo.GetProjectBusinessIDs(l.ctx, row.ID); err == nil && len(ids) > 0 {
			// project_business 存的是完整集合（发起业务线 + 主导业务线 + 协作业务线）。
			// 前端 BusinessIDs 语义是"协作业务线"，这里需要剔除发起业务线和主导业务线。
			project.BusinessIDs = filterCollaborativeBusinessIDs(ids, row.BusinessID, row.LeadBusinessID)
		}
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return project, nil
	}
	projectID := strings.TrimSpace(row.ID)
	var (
		memberRows     []repo.ProjectMemberRecord
		tags           []repo.TagRecord
		relatedProjIDs []string
	)
	g, gCtx := errgroup.WithContext(l.ctx)
	g.Go(func() error {
		rows, _, err := l.svcCtx.ProjectRepo.ListMembers(gCtx, projectID, 1, 200, "")
		if err != nil {
			return err
		}
		memberRows = rows
		return nil
	})
	if l.svcCtx.ProjectTagRepo != nil {
		g.Go(func() error {
			t, err := l.svcCtx.ProjectTagRepo.ListByProjectID(gCtx, projectID)
			tags = t
			return err
		})
	}
	if l.svcCtx.ProjectRelationsModel != nil {
		g.Go(func() error {
			ids, err := l.svcCtx.ProjectRelationsModel.FindRelatedIDs(gCtx, projectID)
			relatedProjIDs = ids
			return err
		})
	}
	if l.svcCtx.DefaultDB != nil {
		g.Go(func() error {
			var count int64
			err := l.svcCtx.DefaultDB.WithContext(gCtx).
				Table("requirements").
				Where("project_id = ? AND deleted_at IS NULL", projectID).
				Count(&count).Error
			if err == nil {
				project.RequirementCount = count
			}
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return types.LifecycleProject{}, mapProjectRepoLogicError(err)
	}
	project.Members = aggregateProjectMembers(memberRows)
	if len(relatedProjIDs) > 0 {
		project.RelatedProjectIDs = relatedProjIDs
	}
	if len(tags) > 0 {
		result := make([]types.Tag, 0, len(tags))
		for _, t := range tags {
			result = append(result, types.Tag{
				ID:      t.ID,
				SpaceID: t.SpaceID,
				Name:    t.Name,
				Code:    t.Code,
				Kind:    t.Kind,
			})
		}
		project.Tags = result
	}
	return project, nil
}

// enrichProjectsWithMembers batch-enriches a list of projects with owners, business lines, and members.
// Replaces N+1 calls to enrichProjectWithMembers.
func (l *LifecycleAPILogic) enrichProjectsWithMembers(records []repo.ProjectRecord) ([]types.LifecycleProject, error) {
	if len(records) == 0 {
		return []types.LifecycleProject{}, nil
	}

	// Collect all IDs for batch queries
	projectIDs := make([]string, len(records))
	var ownerUserIDs []string
	for i, row := range records {
		projectIDs[i] = row.ID
		ownerUserIDs = append(ownerUserIDs, resolveProjectOwnerUserIDsFromRecord(row)...)
	}
	ownerUserIDs = dedupStrings(ownerUserIDs)

	// Concurrent batch fetch
	var (
		users     []*model.Users
		bizMap    map[string][]string
		bizErr    error
		memberMap map[string][]repo.ProjectMemberRecord
		memberErr error
		tagMap    map[string][]repo.TagRecord
		tagErr    error
		reqCounts map[string]int64
	)
	g, gCtx := errgroup.WithContext(l.ctx)

	if l.svcCtx.UsersModel != nil {
		g.Go(func() error {
			var err error
			users, err = l.svcCtx.UsersModel.FindByIDs(gCtx, ownerUserIDs)
			return err
		})
	}

	if l.svcCtx.BusinessLinkRepo != nil {
		g.Go(func() error {
			bizMap, bizErr = l.svcCtx.BusinessLinkRepo.BatchGetProjectBusinessIDs(gCtx, projectIDs)
			return bizErr
		})
	}

	g.Go(func() error {
		memberMap, memberErr = l.svcCtx.ProjectRepo.BatchListMembers(gCtx, projectIDs)
		return memberErr
	})

	if l.svcCtx.ProjectTagRepo != nil {
		g.Go(func() error {
			tagMap, tagErr = l.svcCtx.ProjectTagRepo.ListByProjectIDs(gCtx, projectIDs)
			return tagErr
		})
	}

	if l.svcCtx.DefaultDB != nil {
		g.Go(func() error {
			type reqCountRow struct {
				ProjectID string `db:"project_id"`
				Count     int64  `db:"count"`
			}
			var rows []reqCountRow
			err := l.svcCtx.DefaultDB.WithContext(gCtx).Raw(`
				SELECT project_id, COUNT(*) AS count FROM requirements
				WHERE project_id IN ? AND deleted_at IS NULL
				GROUP BY project_id
			`, projectIDs).Scan(&rows).Error
			if err != nil {
				return err
			}
			reqCounts = make(map[string]int64, len(rows))
			for _, r := range rows {
				reqCounts[r.ProjectID] = r.Count
			}
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return nil, err
	}

	// Build lookup maps
	userMap := make(map[string]*model.Users, len(users))
	for _, u := range users {
		userMap[u.Id] = u
	}

	// Assemble results
	resp := make([]types.LifecycleProject, 0, len(records))
	for _, row := range records {
		project := mapProjectRecord(row)

		// Owners
		ownerUserIDs := resolveProjectOwnerUserIDsFromRecord(row)
		if len(ownerUserIDs) > 0 {
			owners := make([]types.LifecycleProjectOwner, 0, len(ownerUserIDs))
			for _, uid := range ownerUserIDs {
				if u, ok := userMap[uid]; ok {
					avatarURL := ""
					if u.AvatarURL.Valid {
						avatarURL = strings.TrimSpace(u.AvatarURL.String)
					}
					owners = append(owners, types.LifecycleProjectOwner{
						ID:         u.Id,
						UserKey:    u.UserKey,
						Username:   u.Username,
						AvatarURL:  avatarURL,
						Department: nullableStringOrEmpty(u.Department),
					})
				}
			}
			project.Owners = owners
			if len(owners) > 0 {
				project.Owner = &types.LifecycleProjectOwner{
					ID:         owners[0].ID,
					UserKey:    owners[0].UserKey,
					Username:   owners[0].Username,
					AvatarURL:  owners[0].AvatarURL,
					Department: owners[0].Department,
				}
			}
		}

		// Business lines
		if ids, ok := bizMap[row.ID]; ok && len(ids) > 0 {
			project.BusinessIDs = filterCollaborativeBusinessIDs(ids, row.BusinessID, row.LeadBusinessID)
		}

		// Members
		if members, ok := memberMap[row.ID]; ok {
			project.Members = aggregateProjectMembers(members)
		}

		// Tags
		if tags, ok := tagMap[row.ID]; ok {
			result := make([]types.Tag, 0, len(tags))
			for _, t := range tags {
				result = append(result, types.Tag{
					ID:      t.ID,
					SpaceID: t.SpaceID,
					Name:    t.Name,
					Code:    t.Code,
					Kind:    t.Kind,
				})
			}
			project.Tags = result
		}

		// Related projects
		if l.svcCtx.ProjectRelationsModel != nil {
			if ids, err := l.svcCtx.ProjectRelationsModel.FindRelatedIDs(l.ctx, row.ID); err == nil && len(ids) > 0 {
				project.RelatedProjectIDs = ids
			}
		}

		// Requirement count
		if reqCounts != nil {
			project.RequirementCount = reqCounts[row.ID]
		}

		resp = append(resp, project)
	}
	return resp, nil
}

func aggregateProjectMembers(rows []repo.ProjectMemberRecord) []types.LifecycleProjectRoleGroup {
	if len(rows) == 0 {
		return []types.LifecycleProjectRoleGroup{}
	}
	result := make([]types.LifecycleProjectRoleGroup, 0, len(rows))
	groupIndex := make(map[string]int, len(rows))

	for _, item := range rows {
		key := strings.TrimSpace(item.RoleID) + "|" + strings.ToUpper(strings.TrimSpace(item.MemberType))
		idx, exists := groupIndex[key]
		if !exists {
			idx = len(result)
			groupIndex[key] = idx
			result = append(result, types.LifecycleProjectRoleGroup{
				RoleID:     item.RoleID,
				RoleKey:    item.RoleKey,
				RoleName:   item.RoleName,
				MemberType: strings.ToUpper(strings.TrimSpace(item.MemberType)),
				Users:      []types.LifecycleProjectRoleUser{},
			})
		}
		result[idx].Users = append(result[idx].Users, types.LifecycleProjectRoleUser{
			ID:         item.ID,
			UserID:     item.UserID,
			UserKey:    item.UserKey,
			Username:   item.Username,
			AvatarURL:  item.AvatarURL,
			Department: item.Department,
			IsPrimary:  item.IsPrimary,
			JoinedAt:   item.JoinedAt.UTC().Unix(),
			MemberType: "",
		})
	}

	return result
}

func (l *LifecycleAPILogic) resolveProjectOwner(ownerUserID string) *types.LifecycleProjectOwner {
	ownerUserID = strings.TrimSpace(ownerUserID)
	if ownerUserID == "" || l == nil || l.svcCtx == nil || l.svcCtx.UsersModel == nil {
		return nil
	}
	user, err := l.svcCtx.UsersModel.FindOne(l.ctx, ownerUserID)
	if err != nil || user == nil {
		return nil
	}
	avatarURL := ""
	if user.AvatarURL.Valid {
		avatarURL = strings.TrimSpace(user.AvatarURL.String)
	}
	return &types.LifecycleProjectOwner{
		ID:         user.Id,
		UserKey:    user.UserKey,
		Username:   user.Username,
		AvatarURL:  avatarURL,
		Department: nullableStringOrEmpty(user.Department),
	}
}

func (l *LifecycleAPILogic) resolveProjectOwners(row repo.ProjectRecord) []types.LifecycleProjectOwner {
	ownerUserIDs := l.resolveProjectOwnerUserIDs(row)
	if len(ownerUserIDs) == 0 {
		return []types.LifecycleProjectOwner{}
	}
	owners := make([]types.LifecycleProjectOwner, 0, len(ownerUserIDs))
	for _, ownerUserID := range ownerUserIDs {
		owner := l.resolveProjectOwner(ownerUserID)
		if owner != nil {
			owners = append(owners, *owner)
		}
	}
	return owners
}

func (l *LifecycleAPILogic) resolveProjectOwnerUserIDs(row repo.ProjectRecord) []string {
	return resolveProjectOwnerUserIDsFromRecord(row)
}

func resolveProjectOwnerUserIDsFromRecord(row repo.ProjectRecord) []string {
	type projectExtra struct {
		OwnerUserIDs []string `json:"ownerUserIds"`
	}
	ownerUserIDs := make([]string, 0)
	if len(row.Extra) > 0 {
		var extra projectExtra
		if err := json.Unmarshal(row.Extra, &extra); err == nil {
			for _, userID := range extra.OwnerUserIDs {
				userID = strings.TrimSpace(userID)
				if userID != "" {
					ownerUserIDs = append(ownerUserIDs, userID)
				}
			}
		}
	}
	if len(ownerUserIDs) == 0 && strings.TrimSpace(row.OwnerUserID) != "" {
		ownerUserIDs = append(ownerUserIDs, strings.TrimSpace(row.OwnerUserID))
	}
	return ownerUserIDs
}

func buildProjectExtraPayload(ownerUserIDs []string, knowledgeBaseID string) map[string]any {
	payload := map[string]any{}
	if len(ownerUserIDs) > 0 {
		payload["ownerUserIds"] = ownerUserIDs
	}
	if strings.TrimSpace(knowledgeBaseID) != "" {
		payload["knowledgeBaseId"] = strings.TrimSpace(knowledgeBaseID)
	}
	return payload
}

func buildProjectExtraPayloadWithMilestone(ownerUserIDs []string, knowledgeBaseID, milestone string) map[string]any {
	payload := buildProjectExtraPayload(ownerUserIDs, knowledgeBaseID)
	if milestone = strings.TrimSpace(milestone); milestone != "" {
		payload["milestone"] = milestone
	}
	return payload
}

func resolveProjectMilestoneFromRecord(row repo.ProjectRecord) string {
	if len(row.Extra) == 0 {
		return ""
	}
	var extra struct {
		Milestone string `json:"milestone"`
	}
	if err := json.Unmarshal(row.Extra, &extra); err != nil {
		return ""
	}
	return strings.TrimSpace(extra.Milestone)
}

// buildUpdateProjectInputFromRecord 将现有项目记录映射为 UpdateProjectInput。
// ProjectRepo.Update 会全量写入 updates map，调用方必须传入完整字段，仅覆盖需要变更的字段。
func buildUpdateProjectInputFromRecord(current repo.ProjectRecord, updatedBy string) repo.UpdateProjectInput {
	ownerUserIDs := resolveProjectOwnerUserIDsFromRecord(current)
	healthStatus := current.HealthStatus
	projectLevel := current.ProjectLevel
	progressDescription := current.ProgressDescription
	return repo.UpdateProjectInput{
		ID:                  current.ID,
		ProjectCode:         current.ProjectCode,
		ProjectSource:       current.ProjectSource,
		FiscalQuarter:       current.FiscalQuarter,
		Name:                current.Name,
		Description:         current.Description,
		Background:          current.Background,
		IncludeScope:        current.IncludeScope,
		ExcludeScope:        current.ExcludeScope,
		BusinessGoal:        current.BusinessGoal,
		Positioning:         current.Positioning,
		LeadBusinessID:      current.LeadBusinessID,
		BenefitAchievement:  current.BenefitAchievement,
		HealthStatus:        &healthStatus,
		ProjectLevel:        &projectLevel,
		ProgressDescription: &progressDescription,
		SpaceID:             current.SpaceID,
		BusinessID:          current.BusinessID,
		ProjectType:         current.ProjectType,
		Priority:            current.Priority,
		Status:              current.Status,
		OwnerUserID:         current.OwnerUserID,
		PlannedDeliveryDate: parseProjectDateString(current.PlannedDeliveryDate),
		PlannedClosedDate:   parseProjectDateString(current.PlannedClosedDate),
		ApprovalDate:        parseProjectDateString(current.ApprovalDate),
		ClosedDate:          parseProjectDateString(current.ClosedDate),
		UpdatedBy:           updatedBy,
		ExtraPayload:        buildProjectExtraPayloadWithMilestone(ownerUserIDs, resolveProjectKnowledgeBaseIDFromRecord(current), resolveProjectMilestoneFromRecord(current)),
	}
}

func resolveProjectBusinessIDsFromRecord(row repo.ProjectRecord) []string {
	type projectExtra struct {
		BusinessIDs []string `json:"businessIds,omitempty"`
	}
	if len(row.Extra) == 0 {
		return normalizeBusinessIDs(row.BusinessID, nil)
	}
	var extra projectExtra
	if err := json.Unmarshal(row.Extra, &extra); err != nil {
		return normalizeBusinessIDs(row.BusinessID, nil)
	}
	return normalizeBusinessIDs(row.BusinessID, extra.BusinessIDs)
}

func filterCollaborativeBusinessIDs(allBusinessIDs []string, launchBusinessID, leadBusinessID string) []string {
	launchBusinessID = strings.TrimSpace(launchBusinessID)
	leadBusinessID = strings.TrimSpace(leadBusinessID)

	excluded := make(map[string]struct{}, 2)
	if launchBusinessID != "" {
		excluded[launchBusinessID] = struct{}{}
	}
	if leadBusinessID != "" {
		excluded[leadBusinessID] = struct{}{}
	}

	result := make([]string, 0, len(allBusinessIDs))
	seen := make(map[string]struct{}, len(allBusinessIDs))
	for _, raw := range allBusinessIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, skip := excluded[id]; skip {
			continue
		}
		if _, duplicated := seen[id]; duplicated {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result
}

func normalizeCollaborativeBusinessIDs(rawBusinessIDs []string, launchBusinessID, leadBusinessID string) []string {
	normalizedAll := normalizeBusinessIDs("", rawBusinessIDs)
	return filterCollaborativeBusinessIDs(normalizedAll, launchBusinessID, leadBusinessID)
}

func composeProjectBusinessIDsForStorage(launchBusinessID, leadBusinessID string, collaborativeBusinessIDs []string) []string {
	aggregated := make([]string, 0, len(collaborativeBusinessIDs)+2)
	aggregated = append(aggregated, strings.TrimSpace(leadBusinessID))
	aggregated = append(aggregated, collaborativeBusinessIDs...)
	return normalizeBusinessIDs(strings.TrimSpace(launchBusinessID), aggregated)
}

func resolveProjectKnowledgeBaseIDFromRecord(row repo.ProjectRecord) string {
	type projectExtra struct {
		KnowledgeBaseID string `json:"knowledgeBaseId,omitempty"`
	}
	if len(row.Extra) == 0 {
		return ""
	}
	var extra projectExtra
	if err := json.Unmarshal(row.Extra, &extra); err != nil {
		return ""
	}
	return strings.TrimSpace(extra.KnowledgeBaseID)
}

func firstNonNilString(value *string, fallback string) string {
	if value == nil {
		return strings.TrimSpace(fallback)
	}
	return strings.TrimSpace(*value)
}

func groupProjectMembers(rows []repo.ProjectMemberRecord) []types.LifecycleProjectRoleGroup {
	if len(rows) == 0 {
		return []types.LifecycleProjectRoleGroup{}
	}
	roleMap := make(map[string]int, len(rows))
	groups := make([]types.LifecycleProjectRoleGroup, 0, len(rows))
	for _, item := range rows {
		groupKey := strings.TrimSpace(item.RoleID) + "|" + strings.ToUpper(strings.TrimSpace(item.MemberType))
		groupIndex, exists := roleMap[groupKey]
		if !exists {
			groupIndex = len(groups)
			roleMap[groupKey] = groupIndex
			groups = append(groups, types.LifecycleProjectRoleGroup{
				RoleID:     item.RoleID,
				RoleKey:    item.RoleKey,
				RoleName:   item.RoleName,
				MemberType: strings.ToUpper(strings.TrimSpace(item.MemberType)),
				Users:      []types.LifecycleProjectRoleUser{},
			})
		}
		groups[groupIndex].Users = append(groups[groupIndex].Users, types.LifecycleProjectRoleUser{
			ID:         item.ID,
			UserID:     item.UserID,
			UserKey:    item.UserKey,
			Username:   item.Username,
			AvatarURL:  item.AvatarURL,
			Department: item.Department,
			IsPrimary:  item.IsPrimary,
			JoinedAt:   item.JoinedAt.UTC().Unix(),
			MemberType: "",
		})
	}
	return groups
}

// lookupProjectRoleKey 查角色元数据，用于空角色组展示。
func (l *LifecycleAPILogic) lookupProjectRoleKey(roleKey string) (string, string) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return "", ""
	}
	var row struct {
		ID   string `gorm:"column:id"`
		Name string `gorm:"name"`
	}
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("roles").Select("id, name").
		Where("role_key = ? AND deleted_at IS NULL AND status = ?", roleKey, "ACTIVE").
		Take(&row).Error
	if err != nil {
		return "", ""
	}
	return row.ID, row.Name
}

func normalizeProjectMemberUsers(users []string) ([]string, error) {
	result := make([]string, 0, len(users))
	seen := make(map[string]struct{}, len(users))
	for _, raw := range users {
		userID := strings.TrimSpace(raw)
		if userID == "" {
			return nil, fmt.Errorf("member userId cannot be empty")
		}
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		result = append(result, userID)
	}
	return result, nil
}

func buildProjectMemberInputs(actor string, members []types.CreateLifecycleProjectMemberRoleGroup) ([]repo.AddProjectMemberInput, string, error) {
	if len(members) == 0 {
		return nil, "", nil
	}
	result := make([]repo.AddProjectMemberInput, 0)
	ownerUserID := ""
	for _, member := range members {
		roleKey := strings.TrimSpace(member.RoleKey)
		if roleKey == "" {
			return nil, "", fmt.Errorf("member roleKey is required")
		}
		memberType := strings.ToUpper(strings.TrimSpace(member.MemberType))
		if memberType == "" {
			return nil, "", fmt.Errorf("member memberType is required")
		}
		if memberType != "OWNER" && memberType != "PARTICIPANT" && memberType != "WATCHER" {
			return nil, "", fmt.Errorf("member memberType must be OWNER, PARTICIPANT or WATCHER")
		}
		if len(member.Users) == 0 {
			return nil, "", fmt.Errorf("member users cannot be empty")
		}
		for _, rawUserID := range member.Users {
			userID := strings.TrimSpace(rawUserID)
			if userID == "" {
				return nil, "", fmt.Errorf("member userId cannot be empty")
			}
			result = append(result, repo.AddProjectMemberInput{
				UserID:     userID,
				RoleKey:    roleKey,
				MemberType: memberType,
				CreatedBy:  actor,
				UpdatedBy:  actor,
			})
			if ownerUserID == "" {
				ownerUserID = userID
			}
		}
	}
	return result, ownerUserID, nil
}

func mapProjectRepoLogicError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, repo.ErrProjectNotFound):
		return wrapProjectLogicError(ErrProjectNotFound, errors.New("project not found"))
	case errors.Is(err, repo.ErrProjectAlreadyExists):
		return wrapProjectLogicError(ErrProjectConflict, errors.New("project already exists"))
	case errors.Is(err, repo.ErrProjectMemberNotFound):
		return wrapProjectLogicError(ErrProjectNotFound, errors.New("project member not found"))
	case errors.Is(err, repo.ErrProjectMemberAlreadyExists):
		return wrapProjectLogicError(ErrProjectConflict, errors.New("project member already exists"))
	case errors.Is(err, repo.ErrProjectRepositoryNotConfigured):
		return fmt.Errorf("database not configured")
	default:
		return err
	}
}

func mapProjectRiskRepoLogicError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, repo.ErrProjectRiskNotFound):
		return fmt.Errorf("project risk not found")
	case errors.Is(err, repo.ErrProjectRiskRepositoryNotConfigured):
		return fmt.Errorf("database not configured")
	default:
		return err
	}
}
