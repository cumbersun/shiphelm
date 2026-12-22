package logic

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func decodeAgentProjectCreateArguments(raw json.RawMessage) (types.AgentProjectCreateArguments, error) {
	var arguments types.AgentProjectCreateArguments
	if err := decodeAgentArguments(raw, &arguments); err != nil {
		return arguments, err
	}
	normalizeAgentProjectCreateArguments(&arguments)
	return arguments, nil
}

func decodeAgentProjectUpdateArguments(raw json.RawMessage) (types.AgentProjectUpdateArguments, error) {
	var arguments types.AgentProjectUpdateArguments
	if err := decodeAgentArguments(raw, &arguments); err != nil {
		return arguments, err
	}
	arguments.ProjectID = strings.TrimSpace(arguments.ProjectID)
	if arguments.ProjectID == "" {
		return arguments, fmt.Errorf("%w: project_id is required", ErrAgentValidation)
	}
	normalizeAgentProjectPatch(&arguments.Patch)
	if err := validateAgentProjectPatch(arguments.Patch); err != nil {
		return arguments, err
	}
	return arguments, nil
}

func decodeAgentProjectRequirementsLinkArguments(raw json.RawMessage) (types.AgentProjectRequirementsLinkArguments, error) {
	var arguments types.AgentProjectRequirementsLinkArguments
	if err := decodeAgentArguments(raw, &arguments); err != nil {
		return arguments, err
	}
	arguments.ProjectID = strings.TrimSpace(arguments.ProjectID)
	if arguments.ProjectID == "" {
		return arguments, fmt.Errorf("%w: project_id is required", ErrAgentValidation)
	}
	if len(arguments.RequirementIDs) == 0 || len(arguments.RequirementIDs) > 50 {
		return arguments, fmt.Errorf("%w: requirement_ids must contain between 1 and 50 items", ErrAgentValidation)
	}
	seen := make(map[string]struct{}, len(arguments.RequirementIDs))
	for index := range arguments.RequirementIDs {
		requirementID := strings.TrimSpace(arguments.RequirementIDs[index])
		if requirementID == "" {
			return arguments, fmt.Errorf("%w: requirement_ids[%d] cannot be empty", ErrAgentValidation, index)
		}
		if _, exists := seen[requirementID]; exists {
			return arguments, fmt.Errorf("%w: requirement_ids must be unique", ErrAgentValidation)
		}
		seen[requirementID] = struct{}{}
		arguments.RequirementIDs[index] = requirementID
	}
	for requirementID, version := range arguments.RequirementVersions {
		normalizedID := strings.TrimSpace(requirementID)
		normalizedVersion := strings.TrimSpace(version)
		if normalizedID == "" || normalizedVersion == "" {
			return arguments, fmt.Errorf("%w: requirement_versions keys and values cannot be empty", ErrAgentValidation)
		}
		if normalizedID != requirementID {
			delete(arguments.RequirementVersions, requirementID)
		}
		arguments.RequirementVersions[normalizedID] = normalizedVersion
	}
	return arguments, nil
}

func normalizeAgentProjectPatch(patch *types.AgentProjectPatch) {
	if patch == nil {
		return
	}
	for _, value := range []*string{patch.ProjectType, patch.Priority, patch.ProjectSource, patch.ProjectLevel} {
		if value != nil {
			*value = strings.ToUpper(strings.TrimSpace(*value))
		}
	}
	if patch.Status != nil {
		*patch.Status = strings.ToLower(strings.TrimSpace(*patch.Status))
	}
	if patch.MemberChanges == nil {
		return
	}
	for index := range *patch.MemberChanges {
		change := &(*patch.MemberChanges)[index]
		change.Operation = strings.ToLower(strings.TrimSpace(change.Operation))
		change.RoleKey = strings.ToUpper(strings.TrimSpace(change.RoleKey))
		change.MemberType = strings.ToUpper(strings.TrimSpace(change.MemberType))
		change.UserIDs = uniqueTrimmedStrings(change.UserIDs)
	}
}

func validateAgentProjectPatch(patch types.AgentProjectPatch) error {
	if err := validateAgentTagChanges(patch.TagChanges); err != nil {
		return err
	}
	// tag_changes 同样算一次有效更新，理由见 hasAgentBugUpdatePatch 里的注释。
	if !agentProjectPatchHasScalarFields(patch) && patch.MemberChanges == nil && patch.TagChanges == nil {
		return fmt.Errorf("%w: patch must contain at least one field", ErrAgentValidation)
	}
	if patch.ProjectType != nil && *patch.ProjectType != "BUSINESS" && *patch.ProjectType != "TECH" && *patch.ProjectType != "ITERATION" {
		return fmt.Errorf("%w: project_type must be BUSINESS, TECH or ITERATION", ErrAgentValidation)
	}
	if patch.ProjectLevel != nil {
		if _, err := normalizeProjectLevel(*patch.ProjectLevel, false); err != nil || *patch.ProjectLevel == "" {
			return fmt.Errorf("%w: project_level must be one of S, A, B, C", ErrAgentValidation)
		}
	}
	if patch.Priority != nil && !isValidPriority(*patch.Priority) {
		return fmt.Errorf("%w: priority must be one of P0, P1, P2, P3", ErrAgentValidation)
	}
	if patch.Status != nil && *patch.Status != "planning" && *patch.Status != "in_progress" && *patch.Status != "completed" {
		return fmt.Errorf("%w: status must be planning, in_progress or completed", ErrAgentValidation)
	}
	if patch.ProjectSource != nil && *patch.ProjectSource != "PRODUCT" && *patch.ProjectSource != "TECH_DEBT" && *patch.ProjectSource != "TEMPORARY" && *patch.ProjectSource != "OKR" {
		return fmt.Errorf("%w: project_source must be PRODUCT, TECH_DEBT, TEMPORARY or OKR", ErrAgentValidation)
	}
	if patch.MemberChanges == nil {
		return nil
	}
	if len(*patch.MemberChanges) == 0 || len(*patch.MemberChanges) > 50 {
		return fmt.Errorf("%w: member_changes must contain between 1 and 50 items", ErrAgentValidation)
	}
	for index, change := range *patch.MemberChanges {
		if change.Operation != "add" && change.Operation != "remove" && change.Operation != "replace" {
			return fmt.Errorf("%w: member_changes[%d].operation must be add, remove or replace", ErrAgentValidation, index)
		}
		if change.RoleKey == "" {
			return fmt.Errorf("%w: member_changes[%d].role_key is required", ErrAgentValidation, index)
		}
		if change.MemberType != "OWNER" && change.MemberType != "PARTICIPANT" && change.MemberType != "WATCHER" {
			return fmt.Errorf("%w: member_changes[%d].member_type must be OWNER, PARTICIPANT or WATCHER", ErrAgentValidation, index)
		}
		if !change.UseCurrentUser && len(change.UserIDs) == 0 {
			return fmt.Errorf("%w: member_changes[%d] requires user_ids or use_current_user", ErrAgentValidation, index)
		}
		for userIndex, userID := range change.UserIDs {
			if strings.TrimSpace(userID) == "" {
				return fmt.Errorf("%w: member_changes[%d].user_ids[%d] cannot be empty", ErrAgentValidation, index, userIndex)
			}
		}
	}
	return nil
}

func agentProjectPatchHasScalarFields(patch types.AgentProjectPatch) bool {
	return patch.SpaceID != nil || patch.Name != nil || patch.Description != nil || patch.LeadBusinessID != nil ||
		patch.ProjectSource != nil || patch.FiscalQuarter != nil || patch.Background != nil || patch.IncludeScope != nil ||
		patch.ExcludeScope != nil || patch.BusinessGoal != nil || patch.Positioning != nil || patch.BenefitAchievement != nil ||
		patch.BusinessID != nil || patch.BusinessIDs != nil || patch.OwnerUserIDs != nil || patch.ProjectType != nil ||
		patch.ProjectLevel != nil || patch.Priority != nil || patch.Status != nil || patch.ProjectClosed != nil || patch.PlannedDeliveryDate != nil ||
		patch.PlannedClosedDate != nil || patch.ApprovalDate != nil
}

func normalizeAgentProjectCreateArguments(arguments *types.AgentProjectCreateArguments) {
	arguments.Name = strings.TrimSpace(arguments.Name)
	arguments.Description = strings.TrimSpace(arguments.Description)
	arguments.SpaceID = strings.TrimSpace(arguments.SpaceID)
	arguments.BusinessID = strings.TrimSpace(arguments.BusinessID)
	arguments.LeadBusinessID = strings.TrimSpace(arguments.LeadBusinessID)
	arguments.ProjectSource = strings.TrimSpace(arguments.ProjectSource)
	arguments.ProjectType = strings.TrimSpace(arguments.ProjectType)
	arguments.Priority = strings.TrimSpace(arguments.Priority)
	arguments.ProjectLevel = strings.ToUpper(strings.TrimSpace(arguments.ProjectLevel))
	for index := range arguments.Members {
		arguments.Members[index].RoleKey = strings.TrimSpace(arguments.Members[index].RoleKey)
		arguments.Members[index].MemberType = strings.ToUpper(strings.TrimSpace(arguments.Members[index].MemberType))
	}
}

func (l *AgentMCPLogic) CreateProject(req *types.AgentProjectCreateRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: body is required", ErrAgentValidation)
	}
	arguments, err := decodeAgentProjectCreateArguments(req.Arguments)
	if err != nil {
		return nil, err
	}
	// P1a：管道注入的当前空间优先于模型入参。值本来就在会话上下文信封里
	// （page_context.space.id），让模型抄 36 位 UUID 只会引入抄错的机会。
	if piped := ctxkey.GetCallerSpaceID(l.ctx); piped != "" {
		arguments.SpaceID = piped
	}
	if err := validateAgentWriteRequest(req, "codrive.project.create"); err != nil {
		return nil, err
	}
	actionID := strings.TrimSpace(req.MCPContext.ActionID)
	meta := AgentAuditMeta{ActionID: actionID, Tool: "codrive.project.create", Intent: "project.create", ResourceType: "PROJECT", ActionType: "AGENT_PROJECT_CREATE", SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote, IdempotencyKey: req.MCPContext.IdempotencyKey, TurnID: req.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		created, err := tx.lifecycle.CreateProject(agentProjectCreateToLifecycle(arguments))
		if err != nil {
			return nil, err
		}
		project, err := tx.lifecycle.GetProject(created.ID)
		if err != nil {
			return nil, err
		}
		result := agentProjectWriteResult(project)
		return &types.AgentActionResponse{
			OK: true, Status: "succeeded", ActionID: actionID, Result: result,
			ResultRef:     fmt.Sprintf("/api/agent/actions/%s/result", actionID),
			ChangeRecords: []types.AgentChangeRecord{{Field: "project.created", Before: nil, After: agentProjectCreatedSummary(project)}},
		}, nil
	})
}

func (l *AgentMCPLogic) UpdateProject(projectID string, req *types.AgentProjectUpdateRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: project id and body are required", ErrAgentValidation)
	}
	arguments, err := decodeAgentProjectUpdateArguments(req.Arguments)
	if err != nil {
		return nil, err
	}
	// 解析与路径比对一起走统一入口；顺序理由见 resolveAgentProjectWriteRef 的注释。
	// 这一行必须留在审计 meta 之前——ResourceID 那一列存的是稳定 ID，不是 PRJ-0853。
	projectID, err = l.resolveAgentProjectWriteRef(projectID, arguments.ProjectID)
	if err != nil {
		return nil, err
	}
	arguments.ProjectID = projectID
	if err := validateAgentWriteRequest(req, "codrive.project.update"); err != nil {
		return nil, err
	}
	actionID := strings.TrimSpace(req.MCPContext.ActionID)
	meta := AgentAuditMeta{ActionID: actionID, Tool: "codrive.project.update", Intent: "project.update", ResourceType: "PROJECT", ResourceID: projectID, ActionType: "AGENT_PROJECT_UPDATE", SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote, IdempotencyKey: req.MCPContext.IdempotencyKey, TurnID: req.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		before, err := tx.lockAndGetAgentProject(projectID)
		if err != nil {
			return nil, err
		}
		if agentProjectPatchHasScalarFields(arguments.Patch) {
			if _, err := tx.lifecycle.PatchProject(projectID, agentProjectPatchToLifecycle(arguments.Patch)); err != nil {
				return nil, err
			}
		}
		if arguments.Patch.MemberChanges != nil {
			if err := tx.applyAgentProjectMemberChanges(projectID, before.Members, *arguments.Patch.MemberChanges); err != nil {
				return nil, err
			}
		}
		after, err := tx.lifecycle.GetProject(projectID)
		if err != nil {
			return nil, err
		}
		result := agentProjectWriteResult(after)
		changeRecords := buildAgentProjectChangeRecords(arguments.Patch, before, after)
		// 标签走独立的 project_tags 表，人工接口也是单独一次 PUT（tagApi.ts 的
		// replaceProjectTags），与需求 / Bug 侧同一边界与口径。
		if arguments.Patch.TagChanges != nil {
			tags, tagsBefore, err := tx.applyAgentProjectTagChanges(projectID, *arguments.Patch.TagChanges)
			if err != nil {
				return nil, err
			}
			result["tags"] = agentTagsOf(tags)
			changeRecords = append(changeRecords, types.AgentChangeRecord{Field: "tags", Before: tagsBefore, After: tagNamesOf(tags)})
		}
		return &types.AgentActionResponse{
			OK: true, Status: "succeeded", ActionID: actionID, Result: result,
			ResultRef:     fmt.Sprintf("/api/agent/actions/%s/result", actionID),
			ChangeRecords: changeRecords,
		}, nil
	})
}

func (l *AgentMCPLogic) LinkProjectRequirements(projectID string, req *types.AgentProjectRequirementsLinkRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: project id and body are required", ErrAgentValidation)
	}
	arguments, err := decodeAgentProjectRequirementsLinkArguments(req.Arguments)
	if err != nil {
		return nil, err
	}
	// 同 UpdateProject：先各自解析再比对，且排在审计 meta 之前。
	projectID, err = l.resolveAgentProjectWriteRef(projectID, arguments.ProjectID)
	if err != nil {
		return nil, err
	}
	arguments.ProjectID = projectID
	if err := validateAgentWriteRequest(req, "codrive.project.requirements.link"); err != nil {
		return nil, err
	}
	actionID := strings.TrimSpace(req.MCPContext.ActionID)
	meta := AgentAuditMeta{
		ActionID: actionID, Tool: "codrive.project.requirements.link", Intent: "project.requirements.link",
		ResourceType: "PROJECT", ResourceID: projectID, ActionType: "AGENT_PROJECT_REQUIREMENTS_LINK",
		SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote,
		IdempotencyKey: req.MCPContext.IdempotencyKey, TurnID: req.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		orderedRequirementIDs := append([]string(nil), arguments.RequirementIDs...)
		sort.Strings(orderedRequirementIDs)
		lockedRequirements := make(map[string]*model.Requirements, len(orderedRequirementIDs))
		for _, requirementID := range orderedRequirementIDs {
			row, err := findRequirementForUpdate(tx.ctx, tx.svcCtx, requirementID)
			if err != nil {
				return nil, err
			}
			if err := tx.lifecycle.ensureRequirementModifiableRow(requirementID, row); err != nil {
				return nil, err
			}
			if err := ensureAgentRequirementExpectedVersion(row.UpdatedAt, arguments.RequirementVersions[requirementID]); err != nil {
				return nil, err
			}
			lockedRequirements[requirementID] = row
		}
		// Match single reassignment: lock requirements before the target project.
		project, err := tx.lockAndGetAgentProject(projectID)
		if err != nil {
			return nil, err
		}
		requirements := make([]map[string]any, 0, len(arguments.RequirementIDs))
		changes := make([]map[string]any, 0, len(arguments.RequirementIDs))
		skippedCount := 0
		projectValue := projectID
		for _, requirementID := range arguments.RequirementIDs {
			locked := lockedRequirements[requirementID]
			beforeProjectID := ""
			if locked.ProjectId.Valid {
				beforeProjectID = strings.TrimSpace(locked.ProjectId.String)
			}
			if beforeProjectID == projectID {
				skippedCount++
				continue
			}
			updated, err := tx.lifecycle.patchRequirementInTx(requirementID, &types.LifecyclePatchRequirementRequest{
				ProjectID: &projectValue,
			})
			if err != nil {
				return nil, err
			}
			requirements = append(requirements, map[string]any{
				"id": updated.ID, "requirement_no": updated.RequirementNo, "title": updated.Title,
			})
			changes = append(changes, map[string]any{
				"requirement_id":    requirementID,
				"before_project_id": beforeProjectID,
				"after_project_id":  projectID,
			})
		}
		result := map[string]any{
			"project": map[string]any{
				"id": project.ID, "project_no": project.ProjectNo, "project_key": project.ProjectKey, "name": project.Name,
			},
			"linked_count":  len(requirements),
			"moved_count":   len(requirements),
			"skipped_count": skippedCount,
			"requirements":  requirements,
		}
		return &types.AgentActionResponse{
			OK: true, Status: "succeeded", ActionID: actionID, Result: result,
			ResultRef: fmt.Sprintf("/api/agent/actions/%s/result", actionID),
			ChangeRecords: []types.AgentChangeRecord{{
				Field: "requirements.project_id", Before: nil, After: changes,
			}},
		}, nil
	})
}

type agentProjectMemberMutation struct {
	Operation  string
	UserID     string
	RoleKey    string
	MemberType string
}

type agentProjectMemberMutationPlan struct {
	Adds    []agentProjectMemberMutation
	Removes []agentProjectMemberMutation
	Steps   []agentProjectMemberMutation
}

func agentProjectMemberGroupKey(roleKey, memberType string) string {
	return strings.ToUpper(strings.TrimSpace(roleKey)) + "|" + strings.ToUpper(strings.TrimSpace(memberType))
}

func planAgentProjectMemberChanges(existing []types.LifecycleProjectRoleGroup, changes []types.AgentProjectMemberChange, currentUserID string) (agentProjectMemberMutationPlan, error) {
	plan := agentProjectMemberMutationPlan{Adds: []agentProjectMemberMutation{}, Removes: []agentProjectMemberMutation{}, Steps: []agentProjectMemberMutation{}}
	state := make(map[string]map[string]struct{}, len(existing))
	for _, group := range existing {
		key := agentProjectMemberGroupKey(group.RoleKey, group.MemberType)
		if state[key] == nil {
			state[key] = make(map[string]struct{}, len(group.Users))
		}
		for _, user := range group.Users {
			if userID := strings.TrimSpace(user.UserID); userID != "" {
				state[key][userID] = struct{}{}
			}
		}
	}
	for _, change := range changes {
		roleKey := strings.ToUpper(strings.TrimSpace(change.RoleKey))
		memberType := strings.ToUpper(strings.TrimSpace(change.MemberType))
		key := agentProjectMemberGroupKey(roleKey, memberType)
		if state[key] == nil {
			state[key] = make(map[string]struct{})
		}
		userIDs := append([]string(nil), change.UserIDs...)
		if change.UseCurrentUser {
			if actorID := strings.TrimSpace(currentUserID); actorID != "" {
				userIDs = append(userIDs, actorID)
			} else {
				return plan, fmt.Errorf("%w: current user is required for member change", ErrAgentValidation)
			}
		}
		userIDs = uniqueTrimmedStrings(userIDs)
		desired := make(map[string]struct{}, len(userIDs))
		for _, userID := range userIDs {
			desired[userID] = struct{}{}
		}
		if change.Operation == "replace" {
			existingUserIDs := make([]string, 0, len(state[key]))
			for userID := range state[key] {
				existingUserIDs = append(existingUserIDs, userID)
			}
			sort.Strings(existingUserIDs)
			for _, userID := range existingUserIDs {
				if _, keep := desired[userID]; !keep {
					mutation := agentProjectMemberMutation{Operation: "remove", UserID: userID, RoleKey: roleKey, MemberType: memberType}
					plan.Removes = append(plan.Removes, mutation)
					plan.Steps = append(plan.Steps, mutation)
					delete(state[key], userID)
				}
			}
		}
		for _, userID := range userIDs {
			_, exists := state[key][userID]
			switch change.Operation {
			case "remove":
				if !exists {
					return agentProjectMemberMutationPlan{}, mapProjectRepoLogicError(repo.ErrProjectMemberNotFound)
				}
				mutation := agentProjectMemberMutation{Operation: "remove", UserID: userID, RoleKey: roleKey, MemberType: memberType}
				plan.Removes = append(plan.Removes, mutation)
				plan.Steps = append(plan.Steps, mutation)
				delete(state[key], userID)
			case "add", "replace":
				if !exists {
					mutation := agentProjectMemberMutation{Operation: "add", UserID: userID, RoleKey: roleKey, MemberType: memberType}
					plan.Adds = append(plan.Adds, mutation)
					plan.Steps = append(plan.Steps, mutation)
					state[key][userID] = struct{}{}
				}
			}
		}
	}
	return plan, nil
}

func (l *AgentMCPLogic) applyAgentProjectMemberChanges(projectID string, existing []types.LifecycleProjectRoleGroup, changes []types.AgentProjectMemberChange) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.ProjectRepo == nil || l.lifecycle == nil {
		return fmt.Errorf("database not configured")
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return err
	}
	if !IsAdminFromCtx(l.ctx) {
		isMember, memberErr := IsProjectMember(l.ctx, l.svcCtx, projectID, actorID)
		if memberErr != nil {
			return memberErr
		}
		if !isMember {
			return ErrPermProjectMember
		}
	}
	plan, err := planAgentProjectMemberChanges(existing, changes, actorID)
	if err != nil {
		return err
	}
	for _, mutation := range plan.Steps {
		if mutation.Operation == "remove" {
			if err := mapProjectRepoLogicError(l.svcCtx.ProjectRepo.DeleteMember(l.ctx, projectID, mutation.UserID, mutation.MemberType, mutation.RoleKey, actorID)); err != nil {
				return err
			}
			continue
		}
		if _, err := l.svcCtx.ProjectRepo.AddMember(l.ctx, repo.AddProjectMemberInput{
			ProjectID: projectID, UserID: mutation.UserID, RoleKey: mutation.RoleKey, MemberType: mutation.MemberType,
			CreatedBy: actorID, UpdatedBy: actorID,
		}); err != nil {
			return mapProjectRepoLogicError(err)
		}
	}
	if len(plan.Adds) == 0 && len(plan.Removes) == 0 {
		return nil
	}
	rows, _, err := l.svcCtx.ProjectRepo.ListMembers(l.ctx, projectID, 1, 10000, "")
	if err != nil {
		return mapProjectRepoLogicError(err)
	}
	remainingUsers := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		remainingUsers[strings.TrimSpace(row.UserID)] = struct{}{}
	}
	initialUsers := make(map[string]struct{})
	for _, group := range existing {
		for _, user := range group.Users {
			if userID := strings.TrimSpace(user.UserID); userID != "" {
				initialUsers[userID] = struct{}{}
			}
		}
	}
	addedUserIDs := make([]string, 0, len(plan.Adds))
	for _, mutation := range plan.Adds {
		_, remains := remainingUsers[mutation.UserID]
		_, existed := initialUsers[mutation.UserID]
		if remains && !existed {
			addedUserIDs = append(addedUserIDs, mutation.UserID)
		}
	}
	if err := l.lifecycle.grantProjectMemberKnowledgeBaseWriters(projectID, uniqueTrimmedStrings(addedUserIDs), actorID); err != nil {
		return err
	}
	removedUserIDs := make([]string, 0, len(plan.Removes))
	for _, mutation := range plan.Removes {
		_, remains := remainingUsers[mutation.UserID]
		_, existed := initialUsers[mutation.UserID]
		if !remains && existed {
			removedUserIDs = append(removedUserIDs, mutation.UserID)
		}
	}
	if err := l.lifecycle.revokeProjectMemberKnowledgeBaseWriters(projectID, uniqueTrimmedStrings(removedUserIDs), actorID); err != nil {
		return err
	}
	l.lifecycle.afterCommitOrRun(func(committed *LifecycleAPILogic) {
		_ = committed.publishProjectMembersChanged(projectID)
		// MCP 批量改成员也要立刻补进协作群，与 REST 入口保持一致
		TriggerLarkChatMemberSync(committed.svcCtx, larkChatObjectProject, projectID)
	})
	return nil
}

func (l *AgentMCPLogic) lockAndGetAgentProject(projectID string) (*types.LifecycleProject, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil || l.lifecycle == nil {
		return nil, fmt.Errorf("database not configured")
	}
	var locked struct{ ID string }
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("projects").Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id = ? AND deleted_at IS NULL", projectID).Take(&locked).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, model.ErrNotFound
		}
		return nil, fmt.Errorf("lock project: %w", err)
	}
	return l.lifecycle.GetProject(projectID)
}

func agentProjectCreateToLifecycle(arguments types.AgentProjectCreateArguments) *types.CreateLifecycleProjectRequest {
	return &types.CreateLifecycleProjectRequest{
		Name: arguments.Name, Description: arguments.Description, SpaceID: arguments.SpaceID,
		BusinessID: arguments.BusinessID, BusinessIDs: arguments.BusinessIDs, LeadBusinessID: arguments.LeadBusinessID,
		ProjectSource: arguments.ProjectSource, Background: arguments.Background, IncludeScope: arguments.IncludeScope,
		ExcludeScope: arguments.ExcludeScope, BusinessGoal: arguments.BusinessGoal, Positioning: arguments.Positioning,
		OwnerUserID: arguments.OwnerUserIDs, ProjectType: arguments.ProjectType, Priority: arguments.Priority, ProjectLevel: arguments.ProjectLevel,
		PlannedDeliveryDate: arguments.PlannedDeliveryDate, PlannedClosedDate: arguments.PlannedClosedDate,
		ApprovalDate: arguments.ApprovalDate, Members: agentProjectMembersToLifecycle(arguments.Members),
	}
}

func agentProjectPatchToLifecycle(patch types.AgentProjectPatch) *types.PatchLifecycleProjectRequest {
	return &types.PatchLifecycleProjectRequest{
		SpaceID: patch.SpaceID, Name: patch.Name, Description: patch.Description, LeadBusinessID: patch.LeadBusinessID,
		ProjectSource: patch.ProjectSource, FiscalQuarter: patch.FiscalQuarter, Background: patch.Background,
		IncludeScope: patch.IncludeScope, ExcludeScope: patch.ExcludeScope, BusinessGoal: patch.BusinessGoal,
		Positioning: patch.Positioning, BenefitAchievement: patch.BenefitAchievement, BusinessID: patch.BusinessID,
		BusinessIDs: patch.BusinessIDs, OwnerUserID: patch.OwnerUserIDs, ProjectType: patch.ProjectType,
		Priority: patch.Priority, ProjectLevel: patch.ProjectLevel, Status: patch.Status, ProjectClosed: patch.ProjectClosed,
		PlannedDeliveryDate: agentDateTimeToLifecycle(patch.PlannedDeliveryDate),
		PlannedClosedDate:   agentDateTimeToLifecycle(patch.PlannedClosedDate),
		ApprovalDate:        agentDateTimeToLifecycle(patch.ApprovalDate),
	}
}

func agentDateTimeToLifecycle(input *types.LifecycleDateTimeInput) types.LifecycleDateTime {
	if input == nil {
		return types.LifecycleDateTime{}
	}
	return types.LifecycleDateTime{Provided: true, Value: input.String()}
}

func agentProjectMembersToLifecycle(members []types.AgentProjectMember) []types.CreateLifecycleProjectMemberRoleGroup {
	result := make([]types.CreateLifecycleProjectMemberRoleGroup, 0, len(members))
	for _, member := range members {
		result = append(result, types.CreateLifecycleProjectMemberRoleGroup{RoleKey: member.RoleKey, MemberType: member.MemberType, Users: append([]string(nil), member.Users...)})
	}
	return result
}

func agentProjectWriteResult(project *types.LifecycleProject) map[string]any {
	return map[string]any{
		"id": project.ID, "project_key": project.ProjectKey, "project_no": project.ProjectNo, "project_code": project.ProjectCode,
		"name": project.Name, "description": project.Description, "status": project.Status, "project_level": project.ProjectLevel,
		"project_type": project.ProjectType, "space_id": project.SpaceID, "business_id": project.BusinessID,
		"lead_business_id": project.LeadBusinessID, "business_ids": nonNilAgentStrings(project.BusinessIDs),
		"owner_user_ids": nonNilAgentStrings(project.OwnerUserIDs), "planned_delivery_date": formatAgentProjectDate(project.PlannedDeliveryDate),
		"planned_closed_date": formatAgentProjectDate(project.PlannedClosedDate), "approval_date": formatAgentProjectDate(project.ApprovalDate),
		"closed_date":    formatAgentProjectDate(project.ClosedDate),
		"project_closed": project.ProjectClosed, "created_at": formatAgentUnixTime(project.CreatedAt), "updated_at": formatAgentUnixTime(project.UpdatedAt),
	}
}

func agentProjectCreatedSummary(project *types.LifecycleProject) map[string]any {
	return map[string]any{"id": project.ID, "project_key": project.ProjectKey, "name": project.Name, "status": project.Status, "space_id": project.SpaceID}
}

func formatAgentProjectDate(value *int64) any {
	if value == nil || *value <= 0 {
		return nil
	}
	return time.Unix(*value, 0).In(time.FixedZone("UTC+8", 8*60*60)).Format("2006-01-02")
}

func nonNilAgentStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func sortedAgentStrings(values []string) []string {
	result := append([]string{}, values...)
	sort.Strings(result)
	return result
}

func agentProjectMemberChangeSummary(groups []types.LifecycleProjectRoleGroup) []map[string]any {
	result := make([]map[string]any, 0, len(groups))
	for _, group := range groups {
		userIDs := make([]string, 0, len(group.Users))
		for _, user := range group.Users {
			if userID := strings.TrimSpace(user.UserID); userID != "" {
				userIDs = append(userIDs, userID)
			}
		}
		sort.Strings(userIDs)
		result = append(result, map[string]any{
			"role_key": strings.ToUpper(strings.TrimSpace(group.RoleKey)), "member_type": strings.ToUpper(strings.TrimSpace(group.MemberType)), "user_ids": userIDs,
		})
	}
	sort.Slice(result, func(i, j int) bool {
		left := result[i]["member_type"].(string) + "|" + result[i]["role_key"].(string)
		right := result[j]["member_type"].(string) + "|" + result[j]["role_key"].(string)
		return left < right
	})
	return result
}

func buildAgentProjectChangeRecords(patch types.AgentProjectPatch, before, after *types.LifecycleProject) []types.AgentChangeRecord {
	fields := []struct {
		name  string
		value func(*types.LifecycleProject) any
	}{
		{"space_id", func(value *types.LifecycleProject) any { return value.SpaceID }},
		{"name", func(value *types.LifecycleProject) any { return value.Name }},
		{"description", func(value *types.LifecycleProject) any { return value.Description }},
		{"lead_business_id", func(value *types.LifecycleProject) any { return value.LeadBusinessID }},
		{"project_source", func(value *types.LifecycleProject) any { return value.ProjectSource }},
		{"fiscal_quarter", func(value *types.LifecycleProject) any { return value.FiscalQuarter }},
		{"background", func(value *types.LifecycleProject) any { return value.Background }},
		{"include_scope", func(value *types.LifecycleProject) any { return value.IncludeScope }},
		{"exclude_scope", func(value *types.LifecycleProject) any { return value.ExcludeScope }},
		{"business_goal", func(value *types.LifecycleProject) any { return value.BusinessGoal }},
		{"positioning", func(value *types.LifecycleProject) any { return value.Positioning }},
		{"benefit_achievement", func(value *types.LifecycleProject) any { return value.BenefitAchievement }},
		{"business_id", func(value *types.LifecycleProject) any { return value.BusinessID }},
		{"business_ids", func(value *types.LifecycleProject) any { return sortedAgentStrings(value.BusinessIDs) }},
		{"owner_user_ids", func(value *types.LifecycleProject) any { return sortedAgentStrings(value.OwnerUserIDs) }},
		{"project_type", func(value *types.LifecycleProject) any { return value.ProjectType }},
		{"priority", func(value *types.LifecycleProject) any { return value.Priority }},
		{"project_level", func(value *types.LifecycleProject) any { return value.ProjectLevel }},
		{"status", func(value *types.LifecycleProject) any { return value.Status }},
		{"project_closed", func(value *types.LifecycleProject) any { return value.ProjectClosed }},
		{"planned_delivery_date", func(value *types.LifecycleProject) any { return formatAgentProjectDate(value.PlannedDeliveryDate) }},
		{"planned_closed_date", func(value *types.LifecycleProject) any { return formatAgentProjectDate(value.PlannedClosedDate) }},
		{"approval_date", func(value *types.LifecycleProject) any { return formatAgentProjectDate(value.ApprovalDate) }},
		{"closed_date", func(value *types.LifecycleProject) any { return formatAgentProjectDate(value.ClosedDate) }},
	}
	result := make([]types.AgentChangeRecord, 0, len(fields))
	for _, field := range fields {
		beforeValue, afterValue := field.value(before), field.value(after)
		if !reflect.DeepEqual(beforeValue, afterValue) {
			result = append(result, types.AgentChangeRecord{Field: field.name, Before: beforeValue, After: afterValue})
		}
	}
	if patch.MemberChanges != nil {
		beforeMembers := agentProjectMemberChangeSummary(before.Members)
		afterMembers := agentProjectMemberChangeSummary(after.Members)
		if !reflect.DeepEqual(beforeMembers, afterMembers) {
			result = append(result, types.AgentChangeRecord{Field: "members", Before: beforeMembers, After: afterMembers})
		}
	}
	return result
}
