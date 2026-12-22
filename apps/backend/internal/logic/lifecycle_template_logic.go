package logic

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/templaterules"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
)

func (l *LifecycleAPILogic) ListRequirementTemplates() (*types.LifecycleTemplateListResponse, error) {
	return l.ListRequirementTemplatesByStatus("", nil)
}

func (l *LifecycleAPILogic) ListRequirementTemplatesByStatus(status string, selectable *bool) (*types.LifecycleTemplateListResponse, error) {
	if l.svcCtx.RequirementTemplateRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	items, err := l.svcCtx.RequirementTemplateRepo.List(l.ctx, strings.TrimSpace(status), selectable)
	if err != nil {
		return nil, err
	}
	resp := &types.LifecycleTemplateListResponse{List: make([]types.LifecycleTemplateSummary, 0, len(items))}
	for _, item := range items {
		resp.List = append(resp.List, types.LifecycleTemplateSummary{
			ID:          item.ID,
			TemplateKey: item.TemplateKey,
			Name:        item.Name,
			Description: item.Description,
			Version:     item.Version,
			Status:      item.Status,
			IsDefault:   item.IsDefault,
		})
	}
	return resp, nil
}

func (l *LifecycleAPILogic) ListRequirementTemplateOptions(status string, selectable *bool) (*types.LifecycleTemplateOptionListResponse, error) {
	if l.svcCtx.RequirementTemplateRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	items, err := l.svcCtx.RequirementTemplateRepo.List(l.ctx, strings.TrimSpace(status), selectable)
	if err != nil {
		return nil, err
	}
	// Match requirement type switching: configured ID wins, otherwise the published default.
	regularID := strings.TrimSpace(l.svcCtx.Conf().RequirementTypeSwitch.RegularTemplateID)
	if regularID == "" {
		published := items
		if strings.TrimSpace(status) != "PUBLISHED" || selectable != nil {
			published, err = l.svcCtx.RequirementTemplateRepo.List(l.ctx, "PUBLISHED", nil)
			if err != nil {
				return nil, err
			}
		}
		for _, item := range published {
			if item.IsDefault {
				regularID = item.ID
				break
			}
		}
	}
	resp := &types.LifecycleTemplateOptionListResponse{RegularTemplateID: regularID, List: make([]types.LifecycleTemplateOption, 0, len(items))}
	for _, item := range items {
		resp.List = append(resp.List, types.LifecycleTemplateOption{
			ID:          item.ID,
			Name:        item.Name,
			TemplateKey: item.TemplateKey,
			Version:     item.Version,
			IsDefault:   item.IsDefault,
		})
	}
	return resp, nil
}

func (l *LifecycleAPILogic) GetRequirementTemplate(templateID string, skillVisibility string) (*types.LifecycleTemplateDetail, error) {
	if l.svcCtx.RequirementTemplateRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	tpl, err := l.svcCtx.RequirementTemplateRepo.FindByID(l.ctx, strings.TrimSpace(templateID))
	if err == repo.ErrRequirementTemplateNotFound {
		return nil, fmt.Errorf("requirement template not found")
	}
	if err != nil {
		return nil, err
	}
	filterRequirementTemplateSkillsByVisibility(tpl, skillVisibility)
	resp := types.LifecycleTemplateDetail{
		ID:              tpl.ID,
		TemplateKey:     tpl.TemplateKey,
		Name:            tpl.Name,
		Description:     tpl.Description,
		Version:         tpl.Version,
		Status:          tpl.Status,
		IsDefault:       tpl.IsDefault,
		Phases:          templatePhasesToResponse(tpl),
		DevelopmentFlow: tpl.DevelopmentFlow,
	}
	return &resp, nil
}

func filterRequirementTemplateSkillsByVisibility(tpl *repo.RequirementTemplate, visibility string) {
	visibility = strings.TrimSpace(strings.ToUpper(visibility))
	if tpl == nil || visibility == "" {
		return
	}
	for phaseIndex := range tpl.Phases {
		for nodeIndex := range tpl.Phases[phaseIndex].Nodes {
			skills := tpl.Phases[phaseIndex].Nodes[nodeIndex].Skills
			filtered := make([]repo.RequirementTemplateNodeSkill, 0, len(skills))
			for _, skill := range skills {
				if strings.EqualFold(strings.TrimSpace(skill.Visibility), visibility) {
					filtered = append(filtered, skill)
				}
			}
			tpl.Phases[phaseIndex].Nodes[nodeIndex].Skills = filtered
		}
	}
}

func (l *LifecycleAPILogic) CreateRequirementTemplate(req *types.LifecycleCreateRequirementTemplateRequest) (*types.LifecycleTemplateDetail, error) {
	if l.svcCtx.RequirementTemplateRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	input, err := l.buildTemplateWriteInput(nil, req)
	if err != nil {
		return nil, err
	}
	tpl, err := l.svcCtx.RequirementTemplateRepo.Create(l.ctx, input)
	if err != nil {
		return nil, err
	}
	return &types.LifecycleTemplateDetail{
		ID:              tpl.ID,
		TemplateKey:     tpl.TemplateKey,
		Name:            tpl.Name,
		Description:     tpl.Description,
		Version:         tpl.Version,
		Status:          tpl.Status,
		IsDefault:       tpl.IsDefault,
		Phases:          templatePhasesToResponse(tpl),
		DevelopmentFlow: tpl.DevelopmentFlow,
	}, nil
}

func (l *LifecycleAPILogic) PatchRequirementTemplate(templateID string, req *types.LifecyclePatchRequirementTemplateRequest) (*types.LifecycleTemplateDetail, error) {
	if l.svcCtx.RequirementTemplateRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	existing, err := l.svcCtx.RequirementTemplateRepo.FindByID(l.ctx, strings.TrimSpace(templateID))
	if err == repo.ErrRequirementTemplateNotFound {
		return nil, fmt.Errorf("requirement template not found")
	}
	if err != nil {
		return nil, err
	}
	input, err := l.buildTemplateWriteInput(existing, req)
	if err != nil {
		return nil, err
	}
	tpl, err := l.svcCtx.RequirementTemplateRepo.Replace(l.ctx, templateID, input)
	if err != nil {
		return nil, err
	}
	return &types.LifecycleTemplateDetail{
		ID:              tpl.ID,
		TemplateKey:     tpl.TemplateKey,
		Name:            tpl.Name,
		Description:     tpl.Description,
		Version:         tpl.Version,
		Status:          tpl.Status,
		IsDefault:       tpl.IsDefault,
		Phases:          templatePhasesToResponse(tpl),
		DevelopmentFlow: tpl.DevelopmentFlow,
	}, nil
}

func (l *LifecycleAPILogic) DeleteRequirementTemplate(templateID string) (*types.DeleteResponse, error) {
	if l.svcCtx.RequirementTemplateRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if _, err := l.svcCtx.RequirementTemplateRepo.FindByID(l.ctx, strings.TrimSpace(templateID)); err == repo.ErrRequirementTemplateNotFound {
		return nil, fmt.Errorf("requirement template not found")
	} else if err != nil {
		return nil, err
	}
	if err := l.svcCtx.RequirementTemplateRepo.SoftDelete(l.ctx, strings.TrimSpace(templateID)); err != nil {
		return nil, err
	}
	return &types.DeleteResponse{ID: strings.TrimSpace(templateID), Message: "deleted successfully"}, nil
}

func (l *LifecycleAPILogic) resolvePublishedTemplate(templateID string) (*repo.RequirementTemplate, error) {
	if l.svcCtx.RequirementTemplateRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	var (
		tpl *repo.RequirementTemplate
		err error
	)
	if templateID != "" {
		tpl, err = l.svcCtx.RequirementTemplateRepo.FindPublishedByID(l.ctx, templateID)
	} else {
		tpl, err = l.svcCtx.RequirementTemplateRepo.FindDefaultPublished(l.ctx)
	}
	if err == repo.ErrRequirementTemplateNotFound {
		return nil, fmt.Errorf("requirement template not found")
	}
	if err != nil {
		return nil, err
	}
	return tpl, nil
}

func (l *LifecycleAPILogic) loadRequirementTemplateForRow(row *model.Requirements) (*repo.RequirementTemplate, error) {
	if row == nil || !row.TemplateId.Valid || strings.TrimSpace(row.TemplateId.String) == "" || l.svcCtx.RequirementTemplateRepo == nil {
		return nil, nil
	}
	tpl, err := l.svcCtx.RequirementTemplateRepo.FindPublishedByID(l.ctx, row.TemplateId.String)
	if err == repo.ErrRequirementTemplateNotFound {
		// An existing regional requirement keeps resolving the archived version it was created with.
		tpl, err = l.svcCtx.RequirementTemplateRepo.FindByID(l.ctx, row.TemplateId.String)
		if err == nil && (tpl.Status != "ARCHIVED" || !isRegionalTemplateKey(tpl.TemplateKey)) {
			return nil, nil
		}
	}
	if err == repo.ErrRequirementTemplateNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return tpl, nil
}

func buildTemplateCards(template *repo.RequirementTemplate) map[string]types.LifecycleCardState {
	if template == nil {
		return defaultLifecycleCards()
	}
	cards := make(map[string]types.LifecycleCardState)
	for _, phase := range template.Phases {
		for _, node := range phase.Nodes {
			var selectedSkillID *string
			availableSkillIDs := make([]string, 0, len(node.Skills))
			for _, skill := range node.Skills {
				availableSkillIDs = append(availableSkillIDs, skill.SkillID)
				if skill.IsDefault {
					skillID := skill.SkillID
					selectedSkillID = &skillID
				}
			}
			status := types.LifecycleCardStatusPending
			runCompleted := false
			if isLegacyRegionalTemplate(template) && isRegionalDevelopmentNode(node.NodeCode) {
				status = types.LifecycleCardStatusSkipped
			}
			if node.SkipTaskGeneration {
				status = types.LifecycleCardStatusDone
				runCompleted = true
			}
			cards[node.NodeCode] = types.LifecycleCardState{
				Status:            status,
				StatusText:        lifecycleCardStatusText(status),
				Title:             node.Title,
				Series:            node.Series,
				PhaseCode:         phase.PhaseCode,
				PhaseName:         phase.PhaseName,
				SortOrder:         node.SortOrder,
				SelectedSkillID:   selectedSkillID,
				RunCompleted:      runCompleted,
				AvailableSkillIDs: availableSkillIDs,
			}
		}
	}
	return cards
}

func templatePhasesToResponse(template *repo.RequirementTemplate) []types.LifecycleTemplatePhaseDefinition {
	if template == nil {
		return legacyPhaseDefinitions()
	}
	resp := make([]types.LifecycleTemplatePhaseDefinition, 0, len(template.Phases))
	for _, phase := range template.Phases {
		item := types.LifecycleTemplatePhaseDefinition{
			ID:          phase.ID,
			PhaseCode:   phase.PhaseCode,
			PhaseName:   phase.PhaseName,
			PhaseOrder:  phase.PhaseOrder,
			OwnerRoleID: phase.OwnerRoleID,
			Nodes:       make([]types.LifecycleTemplateNodeDefinition, 0, len(phase.Nodes)),
		}
		for _, node := range phase.Nodes {
			item.Nodes = append(item.Nodes, templateNodeToResponse(phase, node))
		}
		resp = append(resp, item)
	}
	return resp
}

func templateNodesToResponse(template *repo.RequirementTemplate) []types.LifecycleTemplateNodeDefinition {
	if template == nil {
		return legacyNodeDefinitions()
	}
	resp := make([]types.LifecycleTemplateNodeDefinition, 0)
	for _, phase := range template.Phases {
		for _, node := range phase.Nodes {
			resp = append(resp, templateNodeToResponse(phase, node))
		}
	}
	return resp
}

func templateNodeToResponse(phase repo.RequirementTemplatePhase, node repo.RequirementTemplateNode) types.LifecycleTemplateNodeDefinition {
	resp := types.LifecycleTemplateNodeDefinition{
		ID:                 node.ID,
		NodeCode:           node.NodeCode,
		Title:              node.Title,
		Description:        node.Description,
		Series:             node.Series,
		Category:           node.Category,
		RoleID:             node.RoleID,
		RoleKey:            node.RoleKey,
		NodeType:           node.NodeType,
		SortOrder:          node.SortOrder,
		CanSkip:            node.CanSkip,
		DefaultTaskRules:   json.RawMessage(jsonOrNullRules(node.DefaultTaskRules)),
		SkipTaskGeneration: node.SkipTaskGeneration,
		PromptTemplate:     node.PromptTemplate,
		InputContext:       parseJSONText(node.InputContext),
		OutputSummary:      parseJSONText(node.OutputSummary),
		PhaseCode:          phase.PhaseCode,
		PhaseName:          phase.PhaseName,
		PhaseOrder:         phase.PhaseOrder,
		StatusText:         node.StatusText,
		Skills:             make([]types.LifecycleTemplateNodeSkillDefinition, 0, len(node.Skills)),
	}
	for _, skill := range node.Skills {
		resp.Skills = append(resp.Skills, types.LifecycleTemplateNodeSkillDefinition{
			ID:         skill.ID,
			SkillID:    skill.SkillID,
			SkillKey:   skill.SkillKey,
			Name:       skill.Name,
			Visibility: skill.Visibility,
			SortOrder:  skill.SortOrder,
			IsDefault:  skill.IsDefault,
		})
		if skill.IsDefault {
			resp.DefaultSkillID = skill.SkillID
		}
	}
	return resp
}

func legacyPhaseDefinitions() []types.LifecycleTemplatePhaseDefinition {
	resp := make([]types.LifecycleTemplatePhaseDefinition, 0, len(lifecyclePhaseDefinitions))
	for _, phase := range lifecyclePhaseDefinitions {
		resp = append(resp, types.LifecycleTemplatePhaseDefinition{
			PhaseCode:  phase.Code,
			PhaseName:  phase.Name,
			PhaseOrder: phase.Order,
		})
	}
	return resp
}

func legacyNodeDefinitions() []types.LifecycleTemplateNodeDefinition {
	resp := make([]types.LifecycleTemplateNodeDefinition, 0, len(lifecycleCardDefinitions))
	for _, node := range lifecycleCardDefinitions {
		resp = append(resp, types.LifecycleTemplateNodeDefinition{
			NodeCode:   node.ID,
			Title:      node.Title,
			Series:     node.Series,
			NodeType:   "WORKFLOW_CARD",
			SortOrder:  node.SortOrder,
			CanSkip:    true,
			PhaseCode:  node.PhaseCode,
			PhaseName:  findPhaseName(node.PhaseCode),
			PhaseOrder: legacyPhaseOrder(node.PhaseCode),
		})
	}
	return resp
}

func legacyPhaseOrder(phaseCode string) int {
	for _, phase := range lifecyclePhaseDefinitions {
		if phase.Code == phaseCode {
			return phase.Order
		}
	}
	return 0
}

func currentPhaseCodeForTemplate(cards map[string]types.LifecycleCardState, template *repo.RequirementTemplate) string {
	if template == nil || len(template.Phases) == 0 {
		return currentPhaseCode(cards)
	}
	lastCode := template.Phases[len(template.Phases)-1].PhaseCode
	for _, phase := range template.Phases {
		lastCode = phase.PhaseCode
		resolved := true
		for _, node := range phase.Nodes {
			state, ok := cards[node.NodeCode]
			if !ok || (state.Status != types.LifecycleCardStatusDone && state.Status != types.LifecycleCardStatusSkipped) {
				resolved = false
				break
			}
		}
		if !resolved {
			return phase.PhaseCode
		}
	}
	return lastCode
}

func (l *LifecycleAPILogic) currentPhaseCodeForRequirement(row *model.Requirements, cards map[string]types.LifecycleCardState) string {
	if row != nil && row.TemplateId.Valid {
		if template, err := l.loadRequirementTemplateForRow(row); err == nil && template != nil {
			var extra lifecycleRequirementExtra
			if _, err := parseExtraBucket(row.Extra, &extra); err == nil && extra.DevelopmentFlow != nil {
				code := extra.DevelopmentFlow.ManualCard
				if card, exists := cards[code]; exists && code != "" {
					for i := range template.Phases {
						if template.Phases[i].PhaseCode == card.PhaseCode {
							template.Phases[i].Nodes = append(template.Phases[i].Nodes, repo.RequirementTemplateNode{NodeCode: code})
							break
						}
					}
				}
			}
			return currentPhaseCodeForTemplate(cards, template)
		}
	}
	return currentPhaseCode(cards)
}

func (l *LifecycleAPILogic) ensureRequirementWorkflowStructureFromTemplate(requirementID string, template *repo.RequirementTemplate, cards map[string]types.LifecycleCardState, defaultAssigneesByCategory map[string][]string, bindWorkflow ...bool) error {
	if template == nil {
		return l.ensureRequirementWorkflowStructure(requirementID, cards)
	}
	if l.svcCtx.RequirementPhasesModel == nil || l.svcCtx.RequirementNodesModel == nil {
		return nil
	}
	phaseRows, err := l.svcCtx.RequirementPhasesModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return err
	}
	phaseByCode := make(map[string]*model.RequirementPhases, len(phaseRows))
	phaseByOrder := make(map[int64]*model.RequirementPhases, len(phaseRows))
	for _, phase := range phaseRows {
		phaseByCode[phase.PhaseCode] = phase
		phaseByOrder[phase.PhaseOrder] = phase
	}
	for _, phaseDef := range template.Phases {
		ownerRoleID := nullableStringFromRaw(phaseDef.OwnerRoleID)
		if phase, ok := phaseByCode[phaseDef.PhaseCode]; ok {
			if err := l.syncRequirementPhaseDefinition(phase, phaseDef.PhaseCode, phaseDef.PhaseName, int64(phaseDef.PhaseOrder), ownerRoleID); err != nil {
				return err
			}
			phaseByOrder[phase.PhaseOrder] = phase
			continue
		}
		if phase, ok := phaseByOrder[int64(phaseDef.PhaseOrder)]; ok {
			if err := l.syncRequirementPhaseDefinition(phase, phaseDef.PhaseCode, phaseDef.PhaseName, int64(phaseDef.PhaseOrder), ownerRoleID); err != nil {
				return err
			}
			phaseByCode[phaseDef.PhaseCode] = phase
			continue
		}
		phase := &model.RequirementPhases{
			Id:            uuid.New().String(),
			RequirementId: requirementID,
			OwnerRoleId:   ownerRoleID,
			PhaseCode:     phaseDef.PhaseCode,
			PhaseName:     phaseDef.PhaseName,
			PhaseOrder:    int64(phaseDef.PhaseOrder),
			Status:        "PENDING",
			CreatedAt:     time.Now(),
			UpdatedAt:     time.Now(),
			Extra:         "{}",
		}
		if phaseDef.PhaseOrder == 1 {
			phase.Status = "ACTIVE"
		}
		if _, err := l.svcCtx.RequirementPhasesModel.Insert(l.ctx, phase); err != nil {
			return err
		}
		phaseByCode[phaseDef.PhaseCode] = phase
		phaseByOrder[phase.PhaseOrder] = phase
	}
	for _, phaseDef := range template.Phases {
		phaseRow := phaseByCode[phaseDef.PhaseCode]
		if phaseRow == nil {
			continue
		}
		existingNodes, err := l.svcCtx.RequirementNodesModel.FindByPhase(l.ctx, phaseRow.Id)
		if err != nil {
			return err
		}
		existingByCode := make(map[string]*model.RequirementNodes, len(existingNodes))
		existingByOrder := make(map[int64]*model.RequirementNodes, len(existingNodes))
		for _, node := range existingNodes {
			existingByCode[node.NodeCode] = node
			existingByOrder[node.SortOrder] = node
		}
		for _, nodeDef := range phaseDef.Nodes {
			selectedSkillID, _, _ := defaultSkillSelection(nodeDef.Skills)
			defaultAssignees := defaultAssigneesForTemplateNode(nodeDef, defaultAssigneesByCategory)
			pinnedRules := nodeDef.DefaultTaskRules
			if len(bindWorkflow) > 0 && bindWorkflow[0] && existingByCode[nodeDef.NodeCode] == nil && existingByOrder[int64(nodeDef.SortOrder)] == nil {
				pinnedRules, err = l.pinWorkflowRules(nodeDef.DefaultTaskRules)
				if err != nil {
					return err
				}
			}
			nodeSchedules := defaultSchedulesForAssignees(defaultAssignees)
			state := cards[nodeDef.NodeCode]
			nodeExtraText, err := writeExtraBucket(nil, lifecycleNodeExtra{CardID: nodeDef.NodeCode, Series: nodeDef.Series, Schedules: nodeSchedules})
			if err != nil {
				return err
			}
			if state.Status == "" {
				state.Status = types.LifecycleCardStatusPending
			}
			data := &model.RequirementNodes{
				Id:                 uuid.New().String(),
				RequirementId:      requirementID,
				RequirementPhaseId: phaseRow.Id,
				RoleId:             nodeDef.RoleID,
				AssigneeUserId:     nullableStringFromRaw(firstString(defaultAssignees)),
				NodeCode:           nodeDef.NodeCode,
				Title:              nodeDef.Title,
				Description:        nullableStringFromRaw(nodeDef.Description),
				NodeType:           nodeDef.NodeType,
				Status:             string(state.Status),
				SortOrder:          int64(nodeDef.SortOrder),
				CanSkip:            nodeDef.CanSkip,
				DefaultTaskRules:   sql.NullString{String: pinnedRules, Valid: pinnedRules != "" && pinnedRules != "null"},
				SkipTaskGeneration: nodeDef.SkipTaskGeneration,
				PromptTemplate:     nullableStringFromRaw(nodeDef.PromptTemplate),
				InputContext:       strings.TrimSpace(nodeDef.InputContext),
				OutputSummary:      strings.TrimSpace(nodeDef.OutputSummary),
				CreatedAt:          time.Now(),
				UpdatedAt:          time.Now(),
				Extra:              nodeExtraText,
			}
			ensureRequirementNodeLifecycleTimes(data, data.Status, data.UpdatedAt)
			if data.InputContext == "" {
				data.InputContext = "{}"
			}
			if data.OutputSummary == "" {
				data.OutputSummary = "{}"
			}
			description := nullableStringFromRaw(nodeDef.Description)
			if existing := existingByCode[nodeDef.NodeCode]; existing != nil {
				if err := l.syncRequirementNodeDefinition(existing, phaseRow.Id, nodeDef.RoleID, nodeDef.NodeCode, nodeDef.Title, nodeDef.NodeType, string(state.Status), int64(nodeDef.SortOrder), nodeDef.CanSkip, description, selectedSkillID, data.InputContext, data.OutputSummary, nodeExtraText); err != nil {
					return err
				}
				if err := l.applyDefaultRequirementNodeAssignees(existing, defaultAssignees, nodeExtraText); err != nil {
					return err
				}
				continue
			}
			if existing := existingByOrder[int64(nodeDef.SortOrder)]; existing != nil {
				if err := l.syncRequirementNodeDefinition(existing, phaseRow.Id, nodeDef.RoleID, nodeDef.NodeCode, nodeDef.Title, nodeDef.NodeType, string(state.Status), int64(nodeDef.SortOrder), nodeDef.CanSkip, description, selectedSkillID, data.InputContext, data.OutputSummary, nodeExtraText); err != nil {
					return err
				}
				if err := l.applyDefaultRequirementNodeAssignees(existing, defaultAssignees, nodeExtraText); err != nil {
					return err
				}
				continue
			}
			if selectedSkillID != nil {
				data.SkillId = sql.NullString{String: *selectedSkillID, Valid: true}
			}
			if _, err := l.svcCtx.RequirementNodesModel.Insert(l.ctx, data); err != nil {
				return err
			}
		}
	}
	return nil
}

func (l *LifecycleAPILogic) ensureRequirementWorkflowStructureForRequirement(row *model.Requirements, cards map[string]types.LifecycleCardState) error {
	if row != nil && row.TemplateId.Valid {
		tpl, err := l.loadRequirementTemplateForRow(row)
		if err != nil {
			return err
		}
		return l.ensureRequirementWorkflowStructureFromTemplate(row.Id, tpl, cards, nil)
	}
	if row == nil {
		return nil
	}
	return l.ensureRequirementWorkflowStructure(row.Id, cards)
}

func defaultAssigneesForTemplateNode(node repo.RequirementTemplateNode, assigneesByCategory map[string][]string) []string {
	if len(assigneesByCategory) == 0 {
		return nil
	}
	category := strings.ToUpper(strings.TrimSpace(node.Category))
	if category == "" {
		return nil
	}
	return assigneesByCategory[category]
}

func defaultSchedulesForAssignees(assigneeUserIDs []string) []lifecycleNodeSchedule {
	schedules := make([]lifecycleNodeSchedule, 0, len(assigneeUserIDs))
	for _, assigneeUserID := range assigneeUserIDs {
		assigneeUserID = strings.TrimSpace(assigneeUserID)
		if assigneeUserID == "" {
			continue
		}
		schedules = append(schedules, lifecycleNodeSchedule{AssigneeUserID: assigneeUserID})
	}
	return schedules
}

func firstString(items []string) string {
	for _, item := range items {
		if s := strings.TrimSpace(item); s != "" {
			return s
		}
	}
	return ""
}

func (l *LifecycleAPILogic) applyDefaultRequirementNodeAssignees(node *model.RequirementNodes, assigneeUserIDs []string, nodeExtraText string) error {
	if node == nil || len(assigneeUserIDs) == 0 || node.AssigneeUserId.Valid {
		return nil
	}
	node.AssigneeUserId = nullableStringFromRaw(firstString(assigneeUserIDs))
	if strings.TrimSpace(nodeExtraText) != "" {
		node.Extra = nodeExtraText
	}
	node.UpdatedAt = time.Now()
	return l.svcCtx.RequirementNodesModel.Update(l.ctx, node)
}

func defaultSkillSelection(skills []repo.RequirementTemplateNodeSkill) (*string, []string, []string) {
	if len(skills) == 0 {
		return nil, nil, nil
	}
	sorted := make([]repo.RequirementTemplateNodeSkill, len(skills))
	copy(sorted, skills)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].SortOrder == sorted[j].SortOrder {
			return sorted[i].ID < sorted[j].ID
		}
		return sorted[i].SortOrder < sorted[j].SortOrder
	})
	var selected *string
	ids := make([]string, 0, len(sorted))
	keys := make([]string, 0, len(sorted))
	for _, skill := range sorted {
		ids = append(ids, skill.SkillID)
		if skill.SkillKey != "" {
			keys = append(keys, skill.SkillKey)
		}
		if selected == nil && skill.IsDefault {
			skillID := skill.SkillID
			selected = &skillID
		}
	}
	if selected == nil && len(sorted) > 0 {
		skillID := sorted[0].SkillID
		selected = &skillID
	}
	return selected, ids, keys
}

func (l *LifecycleAPILogic) buildTemplateWriteInput(existing *repo.RequirementTemplate, raw any) (repo.RequirementTemplateWriteInput, error) {
	base := repo.RequirementTemplateWriteInput{}
	if existing != nil {
		base = templateToWriteInput(existing)
	}
	switch req := raw.(type) {
	case *types.LifecycleCreateRequirementTemplateRequest:
		base.DevelopmentFlow = req.DevelopmentFlow
		base.TemplateKey = strings.TrimSpace(req.TemplateKey)
		base.Name = strings.TrimSpace(req.Name)
		base.Description = strings.TrimSpace(req.Description)
		base.Version = req.Version
		base.Status = strings.TrimSpace(req.Status)
		base.IsDefault = req.IsDefault
		phases, err := l.normalizeTemplatePhaseWriteRequests(req.Phases, nil)
		if err != nil {
			return repo.RequirementTemplateWriteInput{}, err
		}
		base.Phases = phases
	case *types.LifecyclePatchRequirementTemplateRequest:
		base.DevelopmentFlow = req.DevelopmentFlow
		if req.TemplateKey != nil {
			base.TemplateKey = strings.TrimSpace(*req.TemplateKey)
		}
		if req.Name != nil {
			base.Name = strings.TrimSpace(*req.Name)
		}
		if req.Description != nil {
			base.Description = strings.TrimSpace(*req.Description)
		}
		if req.Version != nil {
			base.Version = *req.Version
		}
		if req.Status != nil {
			base.Status = strings.TrimSpace(*req.Status)
		}
		if req.IsDefault != nil {
			base.IsDefault = *req.IsDefault
		}
		existingByCode := buildExistingNodeMap(existing)
		if req.Phases != nil {
			phases, err := l.normalizeTemplatePhaseWriteRequests(*req.Phases, existingByCode)
			if err != nil {
				return repo.RequirementTemplateWriteInput{}, err
			}
			if err := l.validateTemplateCardDeletion(existing, phases); err != nil {
				return repo.RequirementTemplateWriteInput{}, err
			}
			base.Phases = phases
		}
	default:
		return repo.RequirementTemplateWriteInput{}, fmt.Errorf("unsupported template payload")
	}
	if base.TemplateKey == "" {
		return repo.RequirementTemplateWriteInput{}, fmt.Errorf("templateKey is required")
	}
	if base.Name == "" {
		return repo.RequirementTemplateWriteInput{}, fmt.Errorf("name is required")
	}
	if base.Version <= 0 {
		base.Version = 1
	}
	if base.Status == "" {
		base.Status = "DRAFT"
	}
	if !isValidTemplateStatus(base.Status) {
		return repo.RequirementTemplateWriteInput{}, fmt.Errorf("template status is invalid")
	}
	if base.Status != "PUBLISHED" {
		base.IsDefault = false
	}
	config := base.DevelopmentFlow
	if config == nil && existing != nil {
		config = existing.DevelopmentFlow
	}
	if err := validateTemplateDevelopmentFlow(config, base.Phases); err != nil {
		return repo.RequirementTemplateWriteInput{}, err
	}
	return base, nil
}

func validateTemplateDevelopmentFlow(config *types.LifecycleDevelopmentFlowConfig, phases []repo.RequirementTemplatePhaseWriteInput) error {
	if config == nil {
		return nil
	}
	if config.Enabled && len(config.PhaseCodes) == 0 {
		return fmt.Errorf("请至少选择一个研发阶段")
	}
	available := make(map[string]bool, len(phases))
	for _, phase := range phases {
		available[phase.PhaseCode] = true
	}
	for _, code := range config.PhaseCodes {
		if !available[code] {
			return fmt.Errorf("研发阶段必须来自当前模板且不能重复")
		}
		delete(available, code)
	}
	return nil
}

func buildExistingNodeMap(existing *repo.RequirementTemplate) map[string]repo.RequirementTemplateNode {
	if existing == nil {
		return nil
	}
	result := make(map[string]repo.RequirementTemplateNode)
	for _, phase := range existing.Phases {
		for _, node := range phase.Nodes {
			result[node.NodeCode] = node
		}
	}
	return result
}

func templateToWriteInput(existing *repo.RequirementTemplate) repo.RequirementTemplateWriteInput {
	if existing == nil {
		return repo.RequirementTemplateWriteInput{}
	}
	resp := repo.RequirementTemplateWriteInput{
		TemplateKey: existing.TemplateKey,
		Name:        existing.Name,
		Description: existing.Description,
		Version:     existing.Version,
		Status:      existing.Status,
		IsDefault:   existing.IsDefault,
		Phases:      make([]repo.RequirementTemplatePhaseWriteInput, 0, len(existing.Phases)),
	}
	for _, phase := range existing.Phases {
		item := repo.RequirementTemplatePhaseWriteInput{
			OwnerRoleID: phase.OwnerRoleID,
			PhaseCode:   phase.PhaseCode,
			PhaseName:   phase.PhaseName,
			PhaseOrder:  phase.PhaseOrder,
			Nodes:       make([]repo.RequirementTemplateNodeWriteInput, 0, len(phase.Nodes)),
		}
		for _, node := range phase.Nodes {
			nodeItem := repo.RequirementTemplateNodeWriteInput{
				RoleID:             node.RoleID,
				Category:           node.Category,
				NodeCode:           node.NodeCode,
				Title:              node.Title,
				Description:        node.Description,
				Series:             node.Series,
				NodeType:           node.NodeType,
				SortOrder:          node.SortOrder,
				CanSkip:            node.CanSkip,
				DefaultTaskRules:   node.DefaultTaskRules,
				SkipTaskGeneration: node.SkipTaskGeneration,
				StatusText:         node.StatusText,
				PromptTemplate:     node.PromptTemplate,
				InputContext:       node.InputContext,
				OutputSummary:      node.OutputSummary,
				Skills:             make([]repo.RequirementTemplateNodeSkillWriteInput, 0, len(node.Skills)),
			}
			for _, skill := range node.Skills {
				nodeItem.Skills = append(nodeItem.Skills, repo.RequirementTemplateNodeSkillWriteInput{
					SkillID:   skill.SkillID,
					SortOrder: skill.SortOrder,
					IsDefault: skill.IsDefault,
				})
			}
			item.Nodes = append(item.Nodes, nodeItem)
		}
		resp.Phases = append(resp.Phases, item)
	}
	return resp
}

func (l *LifecycleAPILogic) normalizeTemplatePhaseWriteRequests(phases []types.LifecycleTemplatePhaseWriteRequest, existingByCode map[string]repo.RequirementTemplateNode) ([]repo.RequirementTemplatePhaseWriteInput, error) {
	seenPhaseCode := make(map[string]struct{}, len(phases))
	seenPhaseOrder := make(map[int]struct{}, len(phases))
	resp := make([]repo.RequirementTemplatePhaseWriteInput, 0, len(phases))
	for _, phase := range phases {
		phaseCode := strings.TrimSpace(phase.PhaseCode)
		if !isValidTemplatePhaseCode(phaseCode) {
			return nil, fmt.Errorf("phaseCode is invalid")
		}
		if _, ok := seenPhaseCode[phaseCode]; ok {
			return nil, fmt.Errorf("phaseCode must be unique")
		}
		if phase.PhaseOrder <= 0 {
			return nil, fmt.Errorf("phaseOrder is invalid")
		}
		if strings.TrimSpace(phase.PhaseName) == "" {
			return nil, fmt.Errorf("phaseName is required")
		}
		if _, ok := seenPhaseOrder[phase.PhaseOrder]; ok {
			return nil, fmt.Errorf("phaseOrder must be unique")
		}
		seenPhaseCode[phaseCode] = struct{}{}
		seenPhaseOrder[phase.PhaseOrder] = struct{}{}
		if len(phase.Nodes) > 1 {
			legacyPhaseID := ""
			for _, node := range phase.Nodes {
				existing, ok := existingByCode[strings.TrimSpace(node.NodeCode)]
				if !ok || existing.TemplatePhaseID == "" || (legacyPhaseID != "" && existing.TemplatePhaseID != legacyPhaseID) {
					return nil, fmt.Errorf("new template phases support only one main node")
				}
				legacyPhaseID = existing.TemplatePhaseID
			}
		}
		nodes, err := l.normalizeTemplateNodeWriteRequests(phase.Nodes, existingByCode)
		if err != nil {
			return nil, err
		}
		resp = append(resp, repo.RequirementTemplatePhaseWriteInput{
			OwnerRoleID: strings.TrimSpace(phase.OwnerRoleID),
			PhaseCode:   phaseCode,
			PhaseName:   strings.TrimSpace(phase.PhaseName),
			PhaseOrder:  phase.PhaseOrder,
			Nodes:       nodes,
		})
	}
	return resp, nil
}

func (l *LifecycleAPILogic) normalizeTemplateNodeWriteRequests(nodes []types.LifecycleTemplateNodeWriteRequest, existingByCode map[string]repo.RequirementTemplateNode) ([]repo.RequirementTemplateNodeWriteInput, error) {
	seenCode := make(map[string]struct{}, len(nodes))
	seenOrder := make(map[int]struct{}, len(nodes))
	resp := make([]repo.RequirementTemplateNodeWriteInput, 0, len(nodes))
	for _, node := range nodes {
		nodeCode := strings.TrimSpace(node.NodeCode)
		if nodeCode == "" {
			return nil, fmt.Errorf("nodeCode is required")
		}
		if len(nodeCode) > 16 {
			return nil, fmt.Errorf("nodeCode must be <= 16 characters")
		}
		if _, ok := seenCode[nodeCode]; ok {
			return nil, fmt.Errorf("nodeCode must be unique")
		}
		if node.SortOrder <= 0 {
			return nil, fmt.Errorf("node sortOrder is invalid")
		}
		if _, ok := seenOrder[node.SortOrder]; ok {
			return nil, fmt.Errorf("node sortOrder must be unique")
		}
		series := strings.TrimSpace(node.Series)
		if !isValidTemplateSeries(series) {
			return nil, fmt.Errorf("node series is invalid")
		}
		if len(series) > 16 {
			return nil, fmt.Errorf("node series must be <= 16 characters")
		}
		if strings.TrimSpace(node.Title) == "" {
			return nil, fmt.Errorf("node title is required")
		}
		if len([]rune(strings.TrimSpace(node.Title))) > 20 {
			return nil, fmt.Errorf("node title must be <= 20 characters")
		}
		roleID := strings.TrimSpace(node.RoleID)
		category := normalizeTemplateRoleCategory(node.Category)
		roleKey := firstTemplateRoleKey(node.RoleKey)
		if category != "" {
			categoryPrimaryRoleKey := firstTemplateRoleKey(category)
			// If roleKey is stale and no longer included in category, trust category first.
			if categoryPrimaryRoleKey != "" && (roleKey == "" || !templateCategoryContainsRoleKey(category, roleKey)) {
				roleKey = categoryPrimaryRoleKey
			}
		}
		if roleKey == "" {
			roleKey = firstTemplateRoleKey(category)
		}
		if roleKey != "" {
			if !isValidTemplateCardRoleKey(roleKey) {
				return nil, fmt.Errorf("node roleKey is invalid")
			}
			resolvedRoleID, err := l.ensureRole(roleKey)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(resolvedRoleID) != "" {
				roleID = resolvedRoleID
			}
		}
		if roleID == "" {
			return nil, fmt.Errorf("node role is required")
		}
		nodeType := strings.TrimSpace(node.NodeType)
		if nodeType == "" {
			nodeType = "WORKFLOW_CARD"
		}
		skills, err := normalizeTemplateNodeSkillWriteRequests(node.Skills)
		if err != nil {
			return nil, err
		}
		canSkip := true
		if node.CanSkip != nil {
			canSkip = *node.CanSkip
		}
		var skipTaskGeneration bool
		if node.SkipTaskGeneration != nil {
			skipTaskGeneration = *node.SkipTaskGeneration
		} else if existing, ok := existingByCode[nodeCode]; ok {
			skipTaskGeneration = existing.SkipTaskGeneration
		}
		rulesRaw := node.DefaultTaskRules
		if len(rulesRaw) == 0 {
			if existing, ok := existingByCode[nodeCode]; ok {
				rulesRaw = json.RawMessage(existing.DefaultTaskRules)
			}
		}
		rules, err := templaterules.Parse(rulesRaw)
		if err != nil {
			return nil, err
		}
		for _, rule := range rules {
			if err := validateTemplateWorkflowRule(rule); err != nil {
				return nil, err
			}
			if rule.WorkflowID != "" {
				if _, err := l.templateWorkflowPublication(rule.WorkflowID); err != nil {
					return nil, err
				}
			}
			if l.svcCtx.RolesModel == nil {
				return nil, fmt.Errorf("role catalog unavailable")
			}
			role, err := l.svcCtx.RolesModel.FindOne(l.ctx, rule.RoleID)
			if err != nil {
				return nil, fmt.Errorf("defaultTaskRules roleId %s: %w", rule.RoleID, err)
			}
			if role == nil || role.DeletedAt.Valid {
				return nil, fmt.Errorf("defaultTaskRules roleId is unavailable")
			}
		}
		if strings.TrimSpace(string(rulesRaw)) == "null" {
			if existing, ok := existingByCode[nodeCode]; ok && existing.DefaultTaskRules != "" && existing.DefaultTaskRules != "null" {
				return nil, fmt.Errorf("configured defaultTaskRules cannot be reset to null; use []")
			}
		}
		statusText := strings.TrimSpace(node.StatusText)
		if statusText == "" {
			if existing, ok := existingByCode[nodeCode]; ok {
				statusText = existing.StatusText
			}
		}
		inputContext, err := marshalTemplateJSON(node.InputContext, "{}")
		if err != nil {
			return nil, fmt.Errorf("node inputContext is invalid")
		}
		outputSummary, err := marshalTemplateJSON(node.OutputSummary, "{}")
		if err != nil {
			return nil, fmt.Errorf("node outputSummary is invalid")
		}
		resp = append(resp, repo.RequirementTemplateNodeWriteInput{
			RoleID:             roleID,
			Category:           category,
			NodeCode:           nodeCode,
			Title:              strings.TrimSpace(node.Title),
			Description:        strings.TrimSpace(node.Description),
			Series:             series,
			NodeType:           nodeType,
			SortOrder:          node.SortOrder,
			CanSkip:            canSkip,
			DefaultTaskRules:   string(rulesRaw),
			SkipTaskGeneration: skipTaskGeneration,
			StatusText:         statusText,
			PromptTemplate:     strings.TrimSpace(node.PromptTemplate),
			InputContext:       inputContext,
			OutputSummary:      outputSummary,
			Skills:             skills,
		})
		seenCode[nodeCode] = struct{}{}
		seenOrder[node.SortOrder] = struct{}{}
	}
	return resp, nil
}

func normalizeTemplateNodeSkillWriteRequests(skills []types.LifecycleTemplateNodeSkillWriteRequest) ([]repo.RequirementTemplateNodeSkillWriteInput, error) {
	seenSkillID := make(map[string]struct{}, len(skills))
	defaultCount := 0
	resp := make([]repo.RequirementTemplateNodeSkillWriteInput, 0, len(skills))
	for index, skill := range skills {
		skillID := strings.TrimSpace(skill.SkillID)
		if skillID == "" {
			return nil, fmt.Errorf("skillId is required")
		}
		if _, ok := seenSkillID[skillID]; ok {
			return nil, fmt.Errorf("skillId must be unique")
		}
		if skill.IsDefault {
			defaultCount++
		}
		order := skill.SortOrder
		if order <= 0 {
			order = index + 1
		}
		resp = append(resp, repo.RequirementTemplateNodeSkillWriteInput{SkillID: skillID, SortOrder: order, IsDefault: skill.IsDefault})
		seenSkillID[skillID] = struct{}{}
	}
	if defaultCount > 1 {
		return nil, fmt.Errorf("only one default skill is allowed")
	}
	if len(resp) > 0 && defaultCount == 0 {
		resp[0].IsDefault = true
	}
	return resp, nil
}

func validateNoEffectiveTemplateCardsDeleted(existing *repo.RequirementTemplate, phases []repo.RequirementTemplatePhaseWriteInput) error {
	if existing == nil {
		return nil
	}
	nextCodes := make(map[string]struct{})
	for _, phase := range phases {
		for _, node := range phase.Nodes {
			nextCodes[strings.TrimSpace(node.NodeCode)] = struct{}{}
		}
	}
	for _, phase := range existing.Phases {
		for _, node := range phase.Nodes {
			if _, ok := nextCodes[strings.TrimSpace(node.NodeCode)]; !ok {
				return fmt.Errorf("effective template card cannot be deleted: %s", node.Title)
			}
		}
	}
	return nil
}

func isValidTemplateCardRoleKey(roleKey string) bool {
	switch roleKey {
	case "PMO", "PM", "PD", "FE", "BE", "WBE", "APP", "ENGINE", "DEV", "RD", "WS", "ADMIN", "QC", "TST", "VISUAL", "UXO", "DESIGN", "UI", "OPS", "INFRA", "CD", "ONCALL", "HR", "TS", "HRBP", "API", "BI", "DBA", "SEO", "ASO", "CONTENT":
		return true
	default:
		return false
	}
}

func normalizeTemplateRoleCategory(value string) string {
	roles := strings.Split(value, ",")
	seen := make(map[string]struct{}, len(roles))
	normalized := make([]string, 0, len(roles))
	for _, role := range roles {
		roleKey := strings.ToUpper(strings.TrimSpace(role))
		if roleKey == "" /*|| roleKey == "DEV"*/ {
			continue
		}
		if !isValidTemplateCardRoleKey(roleKey) {
			continue
		}
		if _, ok := seen[roleKey]; ok {
			continue
		}
		seen[roleKey] = struct{}{}
		normalized = append(normalized, roleKey)
	}
	return strings.Join(normalized, ",")
}

func firstTemplateRoleKey(value string) string {
	roles := strings.Split(value, ",")
	for _, role := range roles {
		roleKey := strings.ToUpper(strings.TrimSpace(role))
		if roleKey == "" /*|| roleKey == "DEV"*/ {
			continue
		}
		return roleKey
	}
	return ""
}

func templateCategoryContainsRoleKey(category, roleKey string) bool {
	roleKey = strings.ToUpper(strings.TrimSpace(roleKey))
	if roleKey == "" {
		return false
	}
	for _, role := range strings.Split(category, ",") {
		if strings.ToUpper(strings.TrimSpace(role)) == roleKey {
			return true
		}
	}
	return false
}

func marshalTemplateJSON(value any, fallback string) (string, error) {
	if value == nil {
		return fallback, nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(string(raw))
	if text == "null" || text == "" {
		return fallback, nil
	}
	return text, nil
}

func isValidTemplateStatus(status string) bool {
	return status == "DRAFT" || status == "PUBLISHED" || status == "ARCHIVED"
}

func isValidTemplatePhaseCode(phaseCode string) bool {
	switch phaseCode {
	case "START", "ASSESSMENT", "LOCAL_REVIEW", "RESEARCH", "DESIGN", "IMPLEMENT", "ACCEPTANCE", "RELEASE", "REVIEW", "SCHEDULING", "TEST", "PRE_RELEASE":
		return true
	default:
		return false
	}
}

func isValidTemplateSeries(series string) bool {
	return series == "P" || series == "D" || series == "U" || series == "V" || series == "T" || series == "M" || series == "O"
}

func jsonOrNullRules(raw string) string {
	if raw == "" {
		return "null"
	}
	return raw
}

func (l *LifecycleAPILogic) validateTemplateCardDeletion(existing *repo.RequirementTemplate, phases []repo.RequirementTemplatePhaseWriteInput) error {
	// Keep existing effective-card restrictions, independent of legacy Workflow bindings.
	return validateNoEffectiveTemplateCardsDeleted(existing, phases)
}
