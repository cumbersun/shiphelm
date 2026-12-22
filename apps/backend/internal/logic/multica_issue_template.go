package logic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/multica"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
)

type multicaIssueArtifactRef struct {
	Title   string
	Address string
}

type multicaIssuePredecessor struct {
	NodeID       string
	NodeTitle    string
	Description  string
	Status       string
	AssigneeID   string
	AssigneeName string
	Artifacts    []multicaIssueArtifactRef
}

type multicaIssueTemplateContext struct {
	RequirementID          string
	RequirementNo          string
	RequirementTitle       string
	RequirementDescription string
	RequirementArtifacts   []multicaIssueArtifactRef
	LeadBusinessID         string
	LeadBusinessName       string
	NodeID                 string
	NodeTitle              string
	NodeDescription        string
	WorkItemID             string
	WorkItemTitle          string
	WorkItemDescription    string
	WorkItemAssigneeID     string
	WorkItemAssigneeName   string
	CurrentArtifacts       []multicaIssueArtifactRef
	Predecessors           []multicaIssuePredecessor
}

type multicaIssueRequestInput struct {
	WorkspaceID   string
	WorkspaceSlug string
	Status        IssueInitialStatus
	AgentID       string
	ProjectID     *string
	WorkItemID    string
	WorkItemTitle string
	Template      multicaIssueTemplateContext
}

func buildMulticaIssueRequest(input multicaIssueRequestInput) multica.IssueRequest {
	return multica.IssueRequest{
		WorkspaceID:   input.WorkspaceID,
		WorkspaceSlug: input.WorkspaceSlug,
		Title:         "[Codrive] " + input.WorkItemTitle + " - 需求测试 [" + shortMulticaWorkItemID(input.WorkItemID) + "]",
		Description:   buildMulticaIssueDescription(input.Template),
		Status:        string(input.Status),
		AssigneeType:  string(MulticaAssigneeAgent),
		AssigneeID:    input.AgentID,
		ProjectID:     input.ProjectID,
		WorkItemID:    input.WorkItemID,
		OriginType:    string(MulticaOriginCodrive),
		OriginID:      input.WorkItemID,
	}
}

func shortMulticaWorkItemID(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 8 {
		return value[:8]
	}
	return value
}

func buildMulticaIssueDescription(ctx multicaIssueTemplateContext) string {
	requirementID := multicaTemplateCode(ctx.RequirementID)
	requirementNo := multicaTemplateInline(ctx.RequirementNo)
	requirementTitle := multicaTemplateInline(ctx.RequirementTitle)
	nodeID := multicaTemplateCode(ctx.NodeID)
	nodeTitle := firstNonEmpty(multicaTemplateInline(ctx.NodeTitle), "未命名节点")
	workItemID := multicaTemplateCode(ctx.WorkItemID)
	workItemTitle := firstNonEmpty(multicaTemplateInline(ctx.WorkItemTitle), "未命名任务")

	var out strings.Builder
	out.WriteString("# Codrive 上下文\n\n")
	out.WriteString("> 当前 Issue 的任务上下文来自 Codrive，以下内容用于说明任务来源；如信息发生变化，以 Codrive 中的最新数据为准。地址中的*/artifact/{artifact_id}/*,可以通过codrive.artifact.get获取内容\n\n")

	out.WriteString("## 当前节点与任务\n\n")
	fmt.Fprintf(&out, "- 当前节点：%s", nodeTitle)
	writeMulticaOptionalID(&out, nodeID)
	out.WriteString("\n")
	fmt.Fprintf(&out, "- 节点说明：%s\n", multicaTemplateFallbackText(ctx.NodeDescription, "暂无说明"))
	fmt.Fprintf(&out, "- 当前任务：%s", workItemTitle)
	writeMulticaOptionalID(&out, workItemID)
	out.WriteString("\n")
	assigneeID := multicaTemplateCode(ctx.WorkItemAssigneeID)
	assigneeName := multicaTemplateInline(ctx.WorkItemAssigneeName)
	if assigneeID == "" {
		out.WriteString("- 任务经办人：未分配（ID：暂无）\n")
	} else {
		fmt.Fprintf(&out, "- 任务经办人：%s（ID：`%s`）\n", firstNonEmpty(assigneeName, "未知用户"), assigneeID)
	}
	leadBusinessID := multicaTemplateCode(ctx.LeadBusinessID)
	leadBusinessName := multicaTemplateInline(ctx.LeadBusinessName)
	if leadBusinessID == "" {
		out.WriteString("- 主导业务线：暂无（ID：暂无）\n")
	} else {
		fmt.Fprintf(&out, "- 主导业务线：%s（ID：`%s`）\n", firstNonEmpty(leadBusinessName, "未知业务线"), leadBusinessID)
	}
	fmt.Fprintf(&out, "- 任务说明：%s\n\n", multicaTemplateFallbackText(ctx.WorkItemDescription, "请完成当前节点任务。"))

	out.WriteString("## 当前节点产物\n\n")
	if len(ctx.CurrentArtifacts) == 0 {
		out.WriteString("暂无产物。\n\n")
	} else {
		writeMulticaArtifactRefs(&out, ctx.CurrentArtifacts)
		out.WriteString("\n")
	}

	out.WriteString("## 需求信息\n\n")
	fmt.Fprintf(&out, "- 需求标识：%s\n", firstNonEmpty(requirementNo, "暂无"))
	fmt.Fprintf(&out, "- 需求标题：%s", firstNonEmpty(requirementTitle, "未命名需求"))
	writeMulticaOptionalID(&out, requirementID)
	out.WriteString("\n")
	fmt.Fprintf(&out, "- 需求说明：%s\n\n", multicaTemplateFallbackText(ctx.RequirementDescription, "暂无说明"))
	if len(ctx.RequirementArtifacts) > 0 {
		out.WriteString("## 需求公共文档与链接\n\n")
		writeMulticaArtifactRefs(&out, ctx.RequirementArtifacts)
		out.WriteString("\n")
	}

	out.WriteString("## 前置节点与相关产物\n\n")
	if len(ctx.Predecessors) == 0 {
		out.WriteString("暂无前置节点。\n\n")
	} else {
		for index, predecessor := range ctx.Predecessors {
			title := firstNonEmpty(multicaTemplateInline(predecessor.NodeTitle), "未命名前置节点")
			fmt.Fprintf(&out, "### %d. %s", index+1, title)
			writeMulticaOptionalID(&out, multicaTemplateCode(predecessor.NodeID))
			out.WriteString("\n\n")
			fmt.Fprintf(&out, "- 状态：%s\n", multicaTemplateFallbackText(predecessor.Status, "暂无"))
			predecessorAssigneeID := multicaTemplateCode(predecessor.AssigneeID)
			if predecessorAssigneeID == "" {
				out.WriteString("- 节点经办人：未分配（ID：暂无）\n")
			} else {
				fmt.Fprintf(&out, "- 节点经办人：%s（ID：`%s`）\n", firstNonEmpty(multicaTemplateInline(predecessor.AssigneeName), "未知用户"), predecessorAssigneeID)
			}
			fmt.Fprintf(&out, "- 节点说明：%s\n", multicaTemplateFallbackText(predecessor.Description, "暂无说明"))
			if len(predecessor.Artifacts) == 0 {
				out.WriteString("- 相关产物：暂无\n\n")
				continue
			}
			out.WriteString("- 相关产物：\n")
			writeMulticaArtifactRefs(&out, predecessor.Artifacts)
			out.WriteString("\n")
		}
	}

	out.WriteString("## 上下文补充\n\n")
	out.WriteString("如需查看完整产物内容或获取更新后的信息，可通过 aicp-mcp 查询 Codrive 中的最新上下文和产物详情。")
	return out.String()
}

func writeMulticaOptionalID(out *strings.Builder, id string) {
	if strings.TrimSpace(id) != "" {
		fmt.Fprintf(out, "（`%s`）", id)
	}
}

func writeMulticaArtifactRefs(out *strings.Builder, refs []multicaIssueArtifactRef) {
	seen := make(map[string]struct{}, len(refs))
	for _, ref := range refs {
		address := strings.TrimSpace(ref.Address)
		if address == "" {
			continue
		}
		if _, ok := seen[address]; ok {
			continue
		}
		seen[address] = struct{}{}
		title := multicaTemplateMarkdownTitle(firstNonEmpty(multicaTemplateInline(ref.Title), "未命名产物"))
		fmt.Fprintf(out, "  - [%s](%s)\n", title, multicaTemplateMarkdownAddress(address))
	}
}

func (s *MulticaService) loadMulticaIssueTemplateContext(ctx context.Context, wi *model.WorkItems) (multicaIssueTemplateContext, error) {
	if wi == nil {
		return multicaIssueTemplateContext{}, errors.New("work item is required")
	}
	if s == nil || s.ctx == nil || s.ctx.RequirementsModel == nil || s.ctx.RequirementNodesModel == nil || s.ctx.RequirementPhasesModel == nil {
		return multicaIssueTemplateContext{}, errors.New("multica issue context is not configured")
	}

	requirement, err := s.ctx.RequirementsModel.FindOne(ctx, wi.RequirementId)
	if err != nil {
		return multicaIssueTemplateContext{}, fmt.Errorf("load requirement for multica issue: %w", err)
	}
	currentNode, err := s.ctx.RequirementNodesModel.FindOne(ctx, wi.RequirementNodeId)
	if err != nil {
		return multicaIssueTemplateContext{}, fmt.Errorf("load requirement node for multica issue: %w", err)
	}
	phases, err := s.ctx.RequirementPhasesModel.FindByRequirement(ctx, requirement.Id)
	if err != nil {
		return multicaIssueTemplateContext{}, fmt.Errorf("load requirement phases for multica issue: %w", err)
	}
	nodes, err := s.ctx.RequirementNodesModel.FindByRequirement(ctx, requirement.Id)
	if err != nil {
		return multicaIssueTemplateContext{}, fmt.Errorf("load requirement nodes for multica issue: %w", err)
	}
	leadBusinessID, leadBusinessName, err := loadMulticaLeadBusiness(ctx, s.ctx.DefaultDB, requirement)
	if err != nil {
		return multicaIssueTemplateContext{}, err
	}

	documents, err := NewLifecycleAPILogic(ctx, s.ctx).GetRequirementDocuments(requirement.Id)
	if err != nil {
		return multicaIssueTemplateContext{}, fmt.Errorf("load documents for multica issue: %w", err)
	}
	artifactsByNodeCode := collectMulticaIssueArtifactsByNodeCode(s.cfg.CodriveBaseURL, requirement.Id, documents)
	// Requirement-level uploads and links have no node/work-item association.
	// Reuse the page's scoped query and permissions instead of node aggregation.
	publicDocuments, err := NewLifecycleAPILogic(ctx, s.ctx).ListRequirementArtifacts(requirement.Id, types.ListRequirementArtifactsQuery{Scope: "requirement"})
	if err != nil {
		return multicaIssueTemplateContext{}, fmt.Errorf("load public documents for multica issue: %w", err)
	}
	predecessorNodes := selectMulticaIssuePredecessors(currentNode, phases, nodes)
	predecessorAssignees, err := loadMulticaPredecessorAssignees(ctx, s.ctx.UsersModel, predecessorNodes)
	if err != nil {
		return multicaIssueTemplateContext{}, err
	}
	predecessors := make([]multicaIssuePredecessor, 0, len(predecessorNodes))
	for _, node := range predecessorNodes {
		if node == nil {
			continue
		}
		assignee := predecessorAssignees[node.Id]
		predecessors = append(predecessors, multicaIssuePredecessor{
			NodeID:       node.Id,
			NodeTitle:    node.Title,
			Description:  nullableMulticaTemplateString(node.Description),
			Status:       node.Status,
			AssigneeID:   assignee.ID,
			AssigneeName: assignee.Name,
			Artifacts:    artifactsByNodeCode[strings.TrimSpace(node.NodeCode)],
		})
	}
	assigneeID, assigneeName, err := loadMulticaIssueAssignee(ctx, s.ctx.UsersModel, wi)
	if err != nil {
		return multicaIssueTemplateContext{}, err
	}

	return multicaIssueTemplateContext{
		RequirementID:          requirement.Id,
		RequirementNo:          requirement.RequirementNo,
		RequirementTitle:       requirement.Title,
		RequirementDescription: requirement.Description,
		RequirementArtifacts:   collectMulticaRequirementArtifactRefs(s.cfg.CodriveBaseURL, requirement.Id, publicDocuments.Artifacts, ""),
		LeadBusinessID:         leadBusinessID,
		LeadBusinessName:       leadBusinessName,
		NodeID:                 currentNode.Id,
		NodeTitle:              currentNode.Title,
		NodeDescription:        nullableMulticaTemplateString(currentNode.Description),
		WorkItemID:             wi.Id,
		WorkItemTitle:          wi.Title,
		WorkItemDescription:    wi.Description,
		WorkItemAssigneeID:     assigneeID,
		WorkItemAssigneeName:   assigneeName,
		CurrentArtifacts:       artifactsByNodeCode[strings.TrimSpace(currentNode.NodeCode)],
		Predecessors:           predecessors,
	}, nil
}

type multicaIssueAssignee struct {
	ID   string
	Name string
}

func loadMulticaPredecessorAssignees(ctx context.Context, users model.UsersModel, nodes []*model.RequirementNodes) (map[string]multicaIssueAssignee, error) {
	result := make(map[string]multicaIssueAssignee, len(nodes))
	userIDs := make([]string, 0, len(nodes))
	seen := make(map[string]struct{}, len(nodes))
	for _, node := range nodes {
		if node == nil || !node.AssigneeUserId.Valid {
			continue
		}
		userID := strings.TrimSpace(node.AssigneeUserId.String)
		if userID == "" {
			continue
		}
		result[node.Id] = multicaIssueAssignee{ID: userID}
		if _, ok := seen[userID]; !ok {
			seen[userID] = struct{}{}
			userIDs = append(userIDs, userID)
		}
	}
	if len(userIDs) == 0 {
		return result, nil
	}
	if users == nil {
		return nil, errors.New("users model is required for multica issue context")
	}
	rows, err := users.FindByIDs(ctx, userIDs)
	if err != nil {
		return nil, fmt.Errorf("load predecessor assignees for multica issue: %w", err)
	}
	names := make(map[string]string, len(rows))
	for _, user := range rows {
		if user != nil {
			names[strings.TrimSpace(user.Id)] = strings.TrimSpace(user.Username)
		}
	}
	for nodeID, assignee := range result {
		assignee.Name = names[assignee.ID]
		result[nodeID] = assignee
	}
	return result, nil
}

func loadMulticaLeadBusiness(ctx context.Context, db *gorm.DB, requirement *model.Requirements) (string, string, error) {
	if requirement == nil || !requirement.LeadBusinessId.Valid {
		return "", "", nil
	}
	businessID := strings.TrimSpace(requirement.LeadBusinessId.String)
	if businessID == "" {
		return "", "", nil
	}
	if db == nil {
		return "", "", errors.New("database is required for multica issue context")
	}
	var row struct {
		Name string `gorm:"column:name"`
	}
	err := db.WithContext(ctx).Table("business").Select("name").Where("id = ? AND deleted_at IS NULL", businessID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return businessID, "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("load lead business for multica issue: %w", err)
	}
	return businessID, strings.TrimSpace(row.Name), nil
}

func loadMulticaIssueAssignee(ctx context.Context, users model.UsersModel, wi *model.WorkItems) (string, string, error) {
	if wi == nil || !wi.AssigneeUserId.Valid {
		return "", "", nil
	}
	assigneeID := strings.TrimSpace(wi.AssigneeUserId.String)
	if assigneeID == "" {
		return "", "", nil
	}
	if users == nil {
		return "", "", errors.New("users model is required for multica issue context")
	}
	assignee, err := users.FindOne(ctx, assigneeID)
	if err != nil {
		return "", "", fmt.Errorf("load work item assignee for multica issue: %w", err)
	}
	if assignee == nil {
		return assigneeID, "", nil
	}
	return assigneeID, strings.TrimSpace(assignee.Username), nil
}

func selectMulticaIssuePredecessors(current *model.RequirementNodes, phases []*model.RequirementPhases, nodes []*model.RequirementNodes) []*model.RequirementNodes {
	if current == nil {
		return nil
	}
	phaseOrder := make(map[string]int64, len(phases))
	for _, phase := range phases {
		if phase != nil {
			phaseOrder[phase.Id] = phase.PhaseOrder
		}
	}
	currentPhaseOrder, hasCurrentPhase := phaseOrder[current.RequirementPhaseId]
	predecessors := make([]*model.RequirementNodes, 0)
	for _, node := range nodes {
		if node == nil || node.Id == current.Id {
			continue
		}
		nodePhaseOrder, hasNodePhase := phaseOrder[node.RequirementPhaseId]
		isPreviousPhase := hasCurrentPhase && hasNodePhase && nodePhaseOrder < currentPhaseOrder
		isPreviousInCurrentPhase := node.RequirementPhaseId == current.RequirementPhaseId && node.SortOrder < current.SortOrder
		if isPreviousPhase || isPreviousInCurrentPhase {
			predecessors = append(predecessors, node)
		}
	}
	sort.SliceStable(predecessors, func(i, j int) bool {
		leftPhase := phaseOrder[predecessors[i].RequirementPhaseId]
		rightPhase := phaseOrder[predecessors[j].RequirementPhaseId]
		if leftPhase != rightPhase {
			return leftPhase < rightPhase
		}
		if predecessors[i].SortOrder != predecessors[j].SortOrder {
			return predecessors[i].SortOrder < predecessors[j].SortOrder
		}
		return predecessors[i].Id < predecessors[j].Id
	})
	return predecessors
}

func collectMulticaIssueArtifactsByNodeCode(codriveBaseURL, requirementID string, documents types.LifecycleRequirementDocuments) map[string][]multicaIssueArtifactRef {
	result := make(map[string][]multicaIssueArtifactRef)
	for _, phase := range documents {
		for _, card := range phase.Cards {
			nodeCode := strings.TrimSpace(card.CardID)
			if nodeCode == "" {
				continue
			}
			result[nodeCode] = append(result[nodeCode], collectMulticaRequirementArtifactRefs(codriveBaseURL, requirementID, card.Files, card.Title)...)
		}
	}
	return result
}

func collectMulticaRequirementArtifactRefs(codriveBaseURL, requirementID string, files []types.LifecycleDocumentOutput, fallbackTitle string) []multicaIssueArtifactRef {
	var refs []multicaIssueArtifactRef
	for _, file := range files {
		address := ""
		if strings.EqualFold(strings.TrimSpace(file.ArtifactKind), types.ArtifactKindLink) {
			address = strings.TrimSpace(file.SourceURL)
		} else if strings.TrimSpace(file.ArtifactID) != "" {
			address = multicaMCPArtifactAddress(codriveBaseURL, requirementID, file.ArtifactID)
		} else {
			address = multicaAbsoluteCodriveAddress(codriveBaseURL, file.SourceURL)
		}
		if address == "" {
			continue
		}
		title := firstNonEmpty(strings.TrimSpace(file.Name), strings.TrimSpace(file.FileName), strings.TrimSpace(fallbackTitle))
		refs = append(refs, multicaIssueArtifactRef{Title: title, Address: address})
	}
	return refs
}

func multicaMCPArtifactAddress(codriveBaseURL, requirementID, artifactID string) string {
	path := "/api/requirements/" + url.PathEscape(strings.TrimSpace(requirementID)) + "/artifacts/" + url.PathEscape(strings.TrimSpace(artifactID)) + "/content"
	return multicaAbsoluteCodriveAddress(codriveBaseURL, path)
}

func multicaAbsoluteCodriveAddress(codriveBaseURL, address string) string {
	address = strings.TrimSpace(address)
	if address == "" {
		return ""
	}
	parsedAddress, err := url.Parse(address)
	if err == nil && parsedAddress.IsAbs() {
		return parsedAddress.String()
	}
	base, err := url.Parse(strings.TrimSpace(codriveBaseURL))
	if err != nil || base.Scheme == "" || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") {
		return address
	}
	base.RawQuery = ""
	base.Fragment = ""
	return strings.TrimRight(base.String(), "/") + "/" + strings.TrimLeft(address, "/")
}

func nullableMulticaTemplateString(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return strings.TrimSpace(value.String)
}

func multicaTemplateFallbackText(value, fallback string) string {
	value = multicaTemplateInline(value)
	if value == "" {
		return fallback
	}
	return value
}

func multicaTemplateInline(value string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
}

func multicaTemplateCode(value string) string {
	return strings.ReplaceAll(multicaTemplateInline(value), "`", "'")
}

func multicaTemplateMarkdownTitle(value string) string {
	return strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]").Replace(value)
}

func multicaTemplateMarkdownAddress(value string) string {
	return strings.NewReplacer(" ", "%20", "(", "%28", ")", "%29").Replace(strings.TrimSpace(value))
}
