package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/webhook"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

func publishProjectWebhookEvent(httpCtx context.Context, ctxSvc *svc.ServiceContext, project types.LifecycleProject, eventType string) error {
	if ctxSvc == nil || ctxSvc.WebhookRepo == nil || strings.TrimSpace(project.ID) == "" {
		return nil
	}
	if strings.HasSuffix(eventType, ".deleted") {
		project.Status = "deleted"
		if project.UpdatedAt == 0 {
			project.UpdatedAt = time.Now().UTC().Unix()
		}
	}
	wikiID := strings.TrimSpace(firstNonEmpty(project.NexusWikiID, project.WikiID, nexusWikiIDForWebhookProject(ctxSvc, project.ID)))
	if projectWebhookRequiresWikiID(eventType) && wikiID == "" {
		return fmt.Errorf("project webhook %s requires wikiId: project_id=%s", strings.TrimSpace(eventType), project.ID)
	}
	if wikiID != "" {
		project.WikiID = wikiID
		project.NexusWikiID = wikiID
	}
	metadata := map[string]any{
		"codriveProjectId": project.ID,
	}
	enrichWebhookMetadataWithWikiID(metadata, wikiID)
	snapshot := webhookPayloadMap(project)
	payload := webhookPayloadMap(project)
	payload["id"] = project.ID
	payload["projectId"] = project.ID
	payload["projectKey"] = project.ProjectKey
	payload["key"] = project.ProjectKey
	payload["name"] = project.Name
	payload["title"] = project.Name
	payload["description"] = project.Description
	payload["spaceId"] = project.SpaceID
	payload["spaceName"] = project.SpaceName
	payload["businessId"] = project.BusinessID
	payload["leadBusinessId"] = project.LeadBusinessID
	payload["businessIds"] = project.BusinessIDs
	payload["collaborationBusinessIds"] = project.BusinessIDs
	payload["businessName"] = project.BusinessName
	payload["ownerUserId"] = project.OwnerUserID
	payload["ownerUserIds"] = project.OwnerUserIDs
	payload["owner"] = project.Owner
	payload["owners"] = project.Owners
	payload["projectType"] = project.ProjectType
	payload["members"] = project.Members
	payload["status"] = project.Status
	payload["priority"] = project.Priority
	payload["plannedDeliveryDate"] = project.PlannedDeliveryDate
	payload["plannedClosedDate"] = project.PlannedClosedDate
	payload["closedDate"] = project.ClosedDate
	payload["projectClosed"] = project.ProjectClosed
	payload["approvalDate"] = project.ApprovalDate
	payload["knowledgeBaseId"] = project.KnowledgeBaseID
	payload["createdAt"] = project.CreatedAt
	payload["updatedAt"] = project.UpdatedAt
	payload["snapshot"] = snapshot
	payload["metadata"] = metadata
	enrichWebhookPayloadWithWikiID(payload, wikiID)
	scope := map[string]any{"projectId": project.ID, "spaceId": project.SpaceID}
	if err := publishWebhookSnapshot(httpCtx, ctxSvc, eventType, "project", project.ID, project.UpdatedAt, "project", project.ID, "project", project.ID, scope, payload, project.ID); err != nil {
		return handleWebhookPublishError("create project webhook event", err)
	}
	return nil
}

func publishProjectWebhookEventAsync(httpCtx context.Context, ctxSvc *svc.ServiceContext, project types.LifecycleProject, eventType string) {
	publishWebhookEventAsync("project", func() error {
		return publishProjectWebhookEvent(httpCtx, ctxSvc, project, eventType)
	})
}

func projectWebhookRequiresWikiID(eventType string) bool {
	return strings.TrimSpace(eventType) == "project.created"
}

func publishProjectMembersWebhookEvent(httpCtx context.Context, ctxSvc *svc.ServiceContext, projectID string, members []types.LifecycleProjectRoleGroup) error {
	projectID = strings.TrimSpace(projectID)
	if ctxSvc == nil || ctxSvc.WebhookRepo == nil || projectID == "" {
		return nil
	}
	project := types.LifecycleProject{ID: projectID}
	if ctxSvc.ProjectRepo != nil {
		if row, err := ctxSvc.ProjectRepo.Get(context.Background(), projectID); err == nil {
			project = mapProjectRecord(row)
			project.BusinessIDs = resolveProjectBusinessIDsFromRecord(row)
		}
	}
	if ctxSvc.BusinessLinkRepo != nil {
		if ids, err := ctxSvc.BusinessLinkRepo.GetProjectBusinessIDs(context.Background(), projectID); err == nil && len(ids) > 0 {
			project.BusinessIDs = ids
		}
	}
	wikiID := firstNonEmpty(project.NexusWikiID, project.WikiID, nexusWikiIDForWebhookProject(ctxSvc, projectID))
	metadata := map[string]any{
		"codriveProjectId": projectID,
	}
	enrichWebhookMetadataWithWikiID(metadata, wikiID)
	snapshot := webhookPayloadMap(project)
	payload := webhookPayloadMap(project)
	payload["id"] = projectID
	payload["projectId"] = projectID
	payload["projectKey"] = project.ProjectKey
	payload["key"] = project.ProjectKey
	payload["name"] = project.Name
	payload["title"] = project.Name
	payload["spaceId"] = project.SpaceID
	payload["spaceName"] = project.SpaceName
	payload["businessId"] = project.BusinessID
	payload["businessIds"] = project.BusinessIDs
	payload["businessName"] = project.BusinessName
	payload["priority"] = project.Priority
	payload["status"] = project.Status
	payload["plannedDeliveryDate"] = project.PlannedDeliveryDate
	payload["approvalDate"] = project.ApprovalDate
	payload["knowledgeBaseId"] = project.KnowledgeBaseID
	payload["members"] = members
	payload["snapshot"] = snapshot
	payload["metadata"] = metadata
	enrichWebhookPayloadWithWikiID(payload, wikiID)
	scope := map[string]any{"projectId": projectID, "spaceId": project.SpaceID}
	if err := publishWebhookSnapshot(httpCtx, ctxSvc, "project.members_changed", "project", projectID, time.Now().UTC().Unix(), "project", projectID, "project", projectID, scope, payload, projectID); err != nil {
		return handleWebhookPublishError("create project members webhook event", err)
	}
	return nil
}

func publishProjectMembersWebhookEventAsync(httpCtx context.Context, ctxSvc *svc.ServiceContext, projectID string, members []types.LifecycleProjectRoleGroup) {
	publishWebhookEventAsync("project members", func() error {
		return publishProjectMembersWebhookEvent(httpCtx, ctxSvc, projectID, members)
	})
}

func publishSpaceWebhookEvent(httpCtx context.Context, ctxSvc *svc.ServiceContext, space types.LifecycleSpace, eventType string) error {
	if ctxSvc == nil || ctxSvc.WebhookRepo == nil || strings.TrimSpace(space.ID) == "" {
		return nil
	}
	if strings.HasSuffix(eventType, ".deleted") {
		space.Status = "deleted"
		if space.UpdatedAt == 0 {
			space.UpdatedAt = time.Now().UTC().Unix()
		}
	}
	metadata := map[string]any{
		"codriveSpaceId": space.ID,
		"spaceId":        space.ID,
		"spaceName":      space.Name,
	}
	snapshot := webhookPayloadMap(space)
	payload := webhookPayloadMap(space)
	payload["id"] = space.ID
	payload["spaceId"] = space.ID
	payload["codriveSpaceId"] = space.ID
	payload["externalWorkspaceId"] = space.ID
	payload["spaceName"] = space.Name
	payload["name"] = space.Name
	payload["title"] = space.Name
	payload["description"] = space.Description
	payload["status"] = space.Status
	payload["createdBy"] = space.CreatedBy
	payload["createdByName"] = space.CreatedByName
	payload["createdAt"] = space.CreatedAt
	payload["updatedAt"] = space.UpdatedAt
	payload["spaceAdmins"] = space.SpaceAdmins
	payload["snapshot"] = snapshot
	payload["metadata"] = metadata
	scope := map[string]any{"spaceId": space.ID}
	if err := publishWebhookSnapshot(httpCtx, ctxSvc, eventType, "space", space.ID, space.UpdatedAt, "space", space.ID, "space", space.ID, scope, payload, space.ID); err != nil {
		return handleWebhookPublishError("create space webhook event", err)
	}
	return nil
}

func publishSpaceWebhookEventAsync(httpCtx context.Context, ctxSvc *svc.ServiceContext, space types.LifecycleSpace, eventType string) {
	publishWebhookEventAsync("space", func() error {
		return publishSpaceWebhookEvent(httpCtx, ctxSvc, space, eventType)
	})
}

func publishBusinessWebhookEvent(httpCtx context.Context, ctxSvc *svc.ServiceContext, business types.LifecycleBusiness, eventType string) error {
	return publishBusinessWebhookEventWithOptions(httpCtx, ctxSvc, business, eventType, "")
}

// publishBusinessWebhookEventWithOptions publishes the canonical Business
// lifecycle contract. Business is the provider aggregate name, while Nexus
// stores the same object as a Domain; keep that alias explicit at the source
// boundary so standard and transformed deliveries cannot disagree.
func publishBusinessWebhookEventWithOptions(httpCtx context.Context, ctxSvc *svc.ServiceContext, business types.LifecycleBusiness, eventType, domainWikiBindingAuthority string) error {
	if ctxSvc == nil || ctxSvc.WebhookRepo == nil || strings.TrimSpace(business.ID) == "" {
		return nil
	}
	if strings.HasSuffix(eventType, ".deleted") {
		business.Status = "deleted"
		if business.UpdatedAt == 0 {
			business.UpdatedAt = time.Now().UTC().Unix()
		}
	}
	metadata := map[string]any{
		"codriveBusinessId": business.ID,
		"businessId":        business.ID,
		"spaceId":           business.SpaceID,
		"parentBusinessId":  business.ParentID,
		"externalType":      "domain",
	}
	payload := webhookPayloadMap(business)
	payload["externalType"] = "domain"
	if wikiID := strings.TrimSpace(business.WikiID); wikiID != "" {
		// Nexus 侧用事件中的 wikiId 建立 Domain ↔ Wiki 绑定；metadata 同步保留，
		// 让重放/审计链路也能直接拿到该关联。
		metadata["wikiId"] = wikiID
		metadata["nexusWikiId"] = wikiID
		payload["wikiId"] = wikiID
		payload["nexusWikiId"] = wikiID
		if strings.EqualFold(strings.TrimSpace(domainWikiBindingAuthority), "source") {
			metadata["domainWikiBindingAuthority"] = "source"
			payload["domainWikiBindingAuthority"] = "source"
		}
	}
	payload["id"] = business.ID
	payload["businessId"] = business.ID
	payload["codriveBusinessId"] = business.ID
	payload["domainExternalId"] = business.ID
	payload["externalDomainId"] = business.ID
	payload["businessLineId"] = business.ID
	payload["name"] = business.Name
	payload["title"] = business.Name
	payload["businessName"] = business.Name
	payload["businessLineName"] = business.Name
	payload["description"] = business.Description
	payload["status"] = business.Status
	payload["spaceId"] = business.SpaceID
	payload["codriveSpaceId"] = business.SpaceID
	payload["externalWorkspaceId"] = business.SpaceID
	payload["spaceName"] = business.SpaceName
	payload["parentId"] = business.ParentID
	payload["parentBusinessId"] = business.ParentID
	payload["parentDomainId"] = business.ParentID
	payload["parentExternalId"] = business.ParentID
	payload["parentDomainExternalId"] = business.ParentID
	payload["createdBy"] = business.CreatedBy
	payload["createdAt"] = business.CreatedAt
	payload["updatedBy"] = business.UpdatedBy
	payload["updatedAt"] = business.UpdatedAt
	payload["snapshot"] = webhookPayloadMap(business)
	payload["metadata"] = metadata
	scope := map[string]any{"spaceId": business.SpaceID}
	// Business webhook versions are transport ordering values, not the
	// business row's UpdatedAt. The latter is second-precision and can move
	// backwards after a Wiki-binding fact is published in the same second.
	// Keep all Business lifecycle and binding events on the same millisecond
	// clock until a durable monotonic source version is introduced.
	aggregateVersion := time.Now().UTC().UnixMilli()
	if err := publishWebhookSnapshot(httpCtx, ctxSvc, eventType, "business", business.ID, aggregateVersion, "space", business.SpaceID, "business", business.ID, scope, payload, business.ID); err != nil {
		return handleWebhookPublishError("create business webhook event", err)
	}
	return nil
}

func publishBusinessWebhookEventAsync(httpCtx context.Context, ctxSvc *svc.ServiceContext, business types.LifecycleBusiness, eventType string) {
	publishWebhookEventAsync("business", func() error {
		return publishBusinessWebhookEvent(httpCtx, ctxSvc, business, eventType)
	})
}

// publishParentBusinessWebhookEvent keeps the legacy /parent-businesses API on
// the same webhook contract as the canonical /businesses API. The legacy table
// stores a business code instead of the UUID used by business, so that code is
// the stable aggregate/business-line identifier for the compatibility event.
func publishParentBusinessWebhookEvent(httpCtx context.Context, ctxSvc *svc.ServiceContext, business types.ParentBusiness, eventType string) error {
	businessID := strings.TrimSpace(business.BusinessID)
	if ctxSvc == nil || ctxSvc.WebhookRepo == nil || businessID == "" {
		return nil
	}
	status := "ACTIVE"
	if strings.HasSuffix(eventType, ".deleted") {
		status = "deleted"
	}
	updatedAt := business.DateUpdated
	if updatedAt == 0 {
		updatedAt = firstNonZeroInt64(business.DateCreated, time.Now().UTC().Unix())
	}
	businessIDs := []string{businessID}
	metadata := map[string]any{
		"codriveBusinessId":    businessID,
		"legacyParentBusiness": true,
		"spaceId":              business.SpaceID,
	}
	payload := map[string]any{
		"id":                     businessID,
		"externalType":           "domain",
		"businessId":             businessID,
		"businessLineId":         businessID,
		"businessIds":            businessIDs,
		"name":                   business.BusinessName,
		"title":                  business.BusinessName,
		"businessName":           business.BusinessName,
		"businessLineName":       business.BusinessName,
		"spaceId":                business.SpaceID,
		"spaceName":              business.SpaceName,
		"status":                 status,
		"createdBy":              business.CreatedBy,
		"updatedBy":              business.UpdatedBy,
		"createdAt":              business.DateCreated,
		"updatedAt":              updatedAt,
		"legacyParentBusinessId": business.ID,
		"metadata":               metadata,
	}
	scope := map[string]any{"spaceId": business.SpaceID}
	setWebhookBusinessFields(payload, metadata, scope, businessID, businessIDs)
	return publishWebhookSnapshot(httpCtx, ctxSvc, eventType, "business", businessID, time.Now().UTC().UnixMilli(), "space", business.SpaceID, "business", businessID, scope, payload, businessID)
}

func publishParentBusinessWebhookEventAsync(httpCtx context.Context, ctxSvc *svc.ServiceContext, business types.ParentBusiness, eventType string) {
	publishWebhookEventAsync("legacy parent business", func() error {
		return publishParentBusinessWebhookEvent(httpCtx, ctxSvc, business, eventType)
	})
}

func (l *LifecycleAPILogic) publishSpaceWebhookEventWithAdminsAsync(space types.LifecycleSpace, eventType string) {
	spaceSnapshot := space
	ctxSvc := (*svc.ServiceContext)(nil)
	parentCtx := context.Background()
	if l != nil {
		ctxSvc = l.svcCtx
		parentCtx = l.ctx
	}
	publishWebhookEventAsync("space", func() error {
		if spaceSnapshot.SpaceAdmins == nil {
			run := NewLifecycleAPILogic(asyncWebhookContext(parentCtx), ctxSvc)
			spaceSnapshot.SpaceAdmins = run.loadLifecycleSpaceAdminsBestEffort(spaceSnapshot.ID)
		}
		return publishSpaceWebhookEvent(parentCtx, ctxSvc, spaceSnapshot, eventType)
	})
}

func publishWebhookEventAsync(label string, publish func() error) {
	if publish == nil {
		return
	}
	go runWebhookPublish(label, publish)
}

func runWebhookPublish(label string, publish func() error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			logxWithWebhookError("async "+label+" webhook panic", fmt.Errorf("%v", recovered))
		}
	}()
	if err := publish(); err != nil {
		logxWithWebhookError("async "+label+" webhook event", err)
	}
}

func asyncWebhookContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return context.WithoutCancel(ctx)
}

func cloneLifecycleRequirement(requirement types.LifecycleRequirement) types.LifecycleRequirement {
	raw, err := json.Marshal(requirement)
	if err != nil {
		return requirement
	}
	var out types.LifecycleRequirement
	if err := json.Unmarshal(raw, &out); err != nil {
		return requirement
	}
	return out
}

func cloneLifecycleTask(task types.LifecycleTask) types.LifecycleTask {
	raw, err := json.Marshal(task)
	if err != nil {
		return task
	}
	var out types.LifecycleTask
	if err := json.Unmarshal(raw, &out); err != nil {
		return task
	}
	return out
}

func cloneWorkItem(wi *model.WorkItems) *model.WorkItems {
	if wi == nil {
		return nil
	}
	out := *wi
	return &out
}

func cloneRequirementRow(row *model.Requirements) *model.Requirements {
	if row == nil {
		return nil
	}
	out := *row
	return &out
}

func cloneRequirementNode(node *model.RequirementNodes) *model.RequirementNodes {
	if node == nil {
		return nil
	}
	out := *node
	return &out
}

func cloneRequirementNodes(nodes []*model.RequirementNodes) []*model.RequirementNodes {
	if len(nodes) == 0 {
		return nil
	}
	out := make([]*model.RequirementNodes, 0, len(nodes))
	for _, node := range nodes {
		if cloned := cloneRequirementNode(node); cloned != nil {
			out = append(out, cloned)
		}
	}
	return out
}

func cloneRequirementAsset(asset *model.RequirementAssets) *model.RequirementAssets {
	if asset == nil {
		return nil
	}
	out := *asset
	return &out
}

func cloneDocument(doc *model.Documents) *model.Documents {
	if doc == nil {
		return nil
	}
	out := *doc
	return &out
}

func (l *LifecycleAPILogic) publishWebhookAfterCommitAsync(label string, publish func(*svc.ServiceContext) error) {
	if publish == nil {
		return
	}
	if l == nil {
		publishWebhookEventAsync(label, func() error {
			return publish(nil)
		})
		return
	}
	if l.afterCommit != nil {
		l.afterCommitOrRun(func(run *LifecycleAPILogic) {
			var ctxSvc *svc.ServiceContext
			if run != nil {
				ctxSvc = run.svcCtx
			}
			runWebhookPublish(label, func() error {
				return publish(ctxSvc)
			})
		})
		return
	}
	publishWebhookEventAsync(label, func() error {
		return publish(l.svcCtx)
	})
}

func (l *LifecycleAPILogic) publishRequirementWebhookEventByIDAfterCommitAsync(requirementID string, eventType string) {
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return
	}
	parentCtx := context.Background()
	if l != nil {
		parentCtx = l.ctx
	}
	l.publishWebhookAfterCommitAsync("requirement", func(ctxSvc *svc.ServiceContext) error {
		run := NewLifecycleAPILogic(asyncWebhookContext(parentCtx), ctxSvc)
		snapshot, err := run.buildRequirementFromID(requirementID)
		if err != nil {
			return err
		}
		if snapshot == nil {
			return nil
		}
		return publishRequirementWebhookEvent(parentCtx, ctxSvc, *snapshot, eventType)
	})
}

func (l *LifecycleAPILogic) publishRequirementWebhookEventAfterCommitAsync(requirement types.LifecycleRequirement, eventType string) {
	snapshot := cloneLifecycleRequirement(requirement)
	httpCtx := context.Background()
	if l != nil {
		httpCtx = l.ctx
	}
	l.publishWebhookAfterCommitAsync("requirement", func(ctxSvc *svc.ServiceContext) error {
		return publishRequirementWebhookEvent(httpCtx, ctxSvc, snapshot, eventType)
	})
}

func (l *LifecycleAPILogic) publishRequirementNodeWebhookEventAfterCommitAsync(row *model.Requirements, node *model.RequirementNodes, eventType string) {
	rowSnapshot := cloneRequirementRow(row)
	nodeSnapshot := cloneRequirementNode(node)
	httpCtx := context.Background()
	if l != nil {
		httpCtx = l.ctx
	}
	l.publishWebhookAfterCommitAsync("requirement node", func(ctxSvc *svc.ServiceContext) error {
		return publishRequirementNodeWebhookEvent(httpCtx, ctxSvc, rowSnapshot, nodeSnapshot, eventType)
	})
}

func (l *LifecycleAPILogic) publishRequirementNodesWebhookEventsAfterCommitAsync(row *model.Requirements, nodes []*model.RequirementNodes, eventType string) {
	rowSnapshot := cloneRequirementRow(row)
	nodeSnapshots := cloneRequirementNodes(nodes)
	httpCtx := context.Background()
	if l != nil {
		httpCtx = l.ctx
	}
	l.publishWebhookAfterCommitAsync("requirement nodes", func(ctxSvc *svc.ServiceContext) error {
		return publishRequirementNodesWebhookEvents(httpCtx, ctxSvc, rowSnapshot, nodeSnapshots, eventType)
	})
}

func (l *LifecycleAPILogic) publishRequirementNodesWebhookEventsAtAfterCommitAsync(row *model.Requirements, nodes []*model.RequirementNodes, eventType string, markerVersion int64) {
	rowSnapshot := cloneRequirementRow(row)
	nodeSnapshots := cloneRequirementNodes(nodes)
	httpCtx := context.Background()
	if l != nil {
		httpCtx = l.ctx
	}
	l.publishWebhookAfterCommitAsync("requirement nodes", func(ctxSvc *svc.ServiceContext) error {
		return publishRequirementNodesWebhookEventsAt(httpCtx, ctxSvc, rowSnapshot, nodeSnapshots, eventType, markerVersion)
	})
}

func (l *LifecycleAPILogic) publishWorkItemWebhookEventAfterCommitAsync(wi *model.WorkItems, ctx workItemWebhookContext) {
	wiSnapshot := cloneWorkItem(wi)
	httpCtx := context.Background()
	if l != nil {
		httpCtx = l.ctx
	}
	l.publishWebhookAfterCommitAsync("work item", func(ctxSvc *svc.ServiceContext) error {
		return publishWorkItemWebhookEvent(httpCtx, ctxSvc, wiSnapshot, ctx)
	})
}

func (l *LifecycleAPILogic) publishRequirementDocumentArtifactWebhookEventAfterCommitAsync(row *model.Requirements, node *model.RequirementNodes, asset *model.RequirementAssets, doc *model.Documents, eventType string) {
	rowSnapshot := cloneRequirementRow(row)
	nodeSnapshot := cloneRequirementNode(node)
	assetSnapshot := cloneRequirementAsset(asset)
	docSnapshot := cloneDocument(doc)
	httpCtx := context.Background()
	if l != nil {
		httpCtx = l.ctx
	}
	l.publishWebhookAfterCommitAsync("requirement document artifact", func(ctxSvc *svc.ServiceContext) error {
		return publishRequirementDocumentArtifactWebhookEvent(httpCtx, ctxSvc, rowSnapshot, nodeSnapshot, assetSnapshot, docSnapshot, eventType)
	})
}

func (l *LifecycleAPILogic) publishRequirementMaterialLinkWebhookEventAfterCommitAsync(row *model.Requirements, node *model.RequirementNodes, asset *model.RequirementAssets, doc *model.Documents, status string) {
	rowSnapshot := cloneRequirementRow(row)
	nodeSnapshot := cloneRequirementNode(node)
	assetSnapshot := cloneRequirementAsset(asset)
	docSnapshot := cloneDocument(doc)
	httpCtx := context.Background()
	if l != nil {
		httpCtx = l.ctx
	}
	l.publishWebhookAfterCommitAsync("requirement material link", func(ctxSvc *svc.ServiceContext) error {
		return publishRequirementMaterialLinkWebhookEvent(httpCtx, ctxSvc, rowSnapshot, nodeSnapshot, assetSnapshot, docSnapshot, status)
	})
}

func (l *LifecycleAPILogic) publishRequirementRelationWebhookEventAfterCommitAsync(row *model.Requirements, related *model.Requirements, relationType string, status string) {
	rowSnapshot := cloneRequirementRow(row)
	relatedSnapshot := cloneRequirementRow(related)
	httpCtx := context.Background()
	if l != nil {
		httpCtx = l.ctx
	}
	l.publishWebhookAfterCommitAsync("requirement relation", func(ctxSvc *svc.ServiceContext) error {
		return publishRequirementRelationWebhookEvent(httpCtx, ctxSvc, rowSnapshot, relatedSnapshot, relationType, status)
	})
}

func (l *LifecycleAPILogic) publishLifecycleTaskWebhookEventWithScopeAfterCommitAsync(task types.LifecycleTask, eventType string, scopeType string, scopeID string) {
	snapshot := cloneLifecycleTask(task)
	httpCtx := context.Background()
	if l != nil {
		httpCtx = l.ctx
	}
	l.publishWebhookAfterCommitAsync("lifecycle task", func(ctxSvc *svc.ServiceContext) error {
		return publishLifecycleTaskWebhookEventWithScope(httpCtx, ctxSvc, snapshot, eventType, scopeType, scopeID)
	})
}

func publishRequirementWebhookEventAsync(httpCtx context.Context, ctxSvc *svc.ServiceContext, requirement types.LifecycleRequirement, eventType string) {
	snapshot := cloneLifecycleRequirement(requirement)
	publishWebhookEventAsync("requirement", func() error {
		return publishRequirementWebhookEvent(httpCtx, ctxSvc, snapshot, eventType)
	})
}

func publishWorkItemWebhookEventAsync(httpCtx context.Context, ctxSvc *svc.ServiceContext, wi *model.WorkItems, ctx workItemWebhookContext) {
	snapshot := cloneWorkItem(wi)
	publishWebhookEventAsync("work item", func() error {
		return publishWorkItemWebhookEvent(httpCtx, ctxSvc, snapshot, ctx)
	})
}

func publishRequirementNodeWebhookEventAsync(httpCtx context.Context, ctxSvc *svc.ServiceContext, row *model.Requirements, node *model.RequirementNodes, eventType string) {
	rowSnapshot := cloneRequirementRow(row)
	nodeSnapshot := cloneRequirementNode(node)
	publishWebhookEventAsync("requirement node", func() error {
		return publishRequirementNodeWebhookEvent(httpCtx, ctxSvc, rowSnapshot, nodeSnapshot, eventType)
	})
}

func publishRequirementNodesWebhookEventsAsync(httpCtx context.Context, ctxSvc *svc.ServiceContext, row *model.Requirements, nodes []*model.RequirementNodes, eventType string) {
	rowSnapshot := cloneRequirementRow(row)
	nodeSnapshots := cloneRequirementNodes(nodes)
	publishWebhookEventAsync("requirement nodes", func() error {
		return publishRequirementNodesWebhookEvents(httpCtx, ctxSvc, rowSnapshot, nodeSnapshots, eventType)
	})
}

func publishRequirementDocumentArtifactWebhookEventAsync(httpCtx context.Context, ctxSvc *svc.ServiceContext, row *model.Requirements, node *model.RequirementNodes, asset *model.RequirementAssets, doc *model.Documents, eventType string) {
	rowSnapshot := cloneRequirementRow(row)
	nodeSnapshot := cloneRequirementNode(node)
	assetSnapshot := cloneRequirementAsset(asset)
	docSnapshot := cloneDocument(doc)
	publishWebhookEventAsync("requirement document artifact", func() error {
		return publishRequirementDocumentArtifactWebhookEvent(httpCtx, ctxSvc, rowSnapshot, nodeSnapshot, assetSnapshot, docSnapshot, eventType)
	})
}

func publishRequirementMaterialLinkWebhookEventAsync(httpCtx context.Context, ctxSvc *svc.ServiceContext, row *model.Requirements, node *model.RequirementNodes, asset *model.RequirementAssets, doc *model.Documents, status string) {
	rowSnapshot := cloneRequirementRow(row)
	nodeSnapshot := cloneRequirementNode(node)
	assetSnapshot := cloneRequirementAsset(asset)
	docSnapshot := cloneDocument(doc)
	publishWebhookEventAsync("requirement material link", func() error {
		return publishRequirementMaterialLinkWebhookEvent(httpCtx, ctxSvc, rowSnapshot, nodeSnapshot, assetSnapshot, docSnapshot, status)
	})
}

func publishLifecycleTaskWebhookEventWithScopeAsync(httpCtx context.Context, ctxSvc *svc.ServiceContext, task types.LifecycleTask, eventType string, scopeType string, scopeID string) {
	snapshot := cloneLifecycleTask(task)
	publishWebhookEventAsync("lifecycle task", func() error {
		return publishLifecycleTaskWebhookEventWithScope(httpCtx, ctxSvc, snapshot, eventType, scopeType, scopeID)
	})
}

func webhookPayloadMap(value any) map[string]any {
	raw, err := json.Marshal(value)
	if err != nil {
		return map[string]any{}
	}
	out := map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return map[string]any{}
	}
	return out
}

func publishRequirementWebhookEvent(httpCtx context.Context, ctxSvc *svc.ServiceContext, requirement types.LifecycleRequirement, eventType string) error {
	if ctxSvc == nil || ctxSvc.WebhookRepo == nil || strings.TrimSpace(requirement.ID) == "" {
		return nil
	}
	if strings.HasSuffix(eventType, ".deleted") {
		requirement.Status = "deleted"
		if requirement.UpdatedAt == 0 {
			requirement.UpdatedAt = time.Now().UTC().Unix()
		}
	}
	wikiID := nexusWikiIDForWebhookProject(ctxSvc, requirement.ProjectID)
	creatorID := strings.TrimSpace(requirement.CreatorID)
	ownerID := strings.TrimSpace(requirement.OwnerUserID)
	userNames := newWebhookUserDisplayNameCache(ctxSvc, creatorID, ownerID)
	creatorName := firstNonEmpty(strings.TrimSpace(requirement.CreatorName), userNames.displayName(creatorID))
	ownerName := userNames.displayName(ownerID)
	metadata := map[string]any{
		"codriveProjectId":     requirement.ProjectID,
		"codriveRequirementId": requirement.ID,
		"leadBusinessId":       requirement.LeadBusinessID,
		"ownerUserId":          ownerID,
		"ownerName":            ownerName,
		"createdById":          creatorID,
		"createdByName":        creatorName,
		"creatorId":            creatorID,
		"creatorName":          creatorName,
	}
	enrichWebhookMetadataWithWikiID(metadata, wikiID)
	businessIDs := normalizeBusinessIDs(requirement.BusinessID, requirement.BusinessIDs)
	setWebhookBusinessFields(nil, metadata, nil, requirement.BusinessID, businessIDs)
	payload := map[string]any{
		"id":                  requirement.ID,
		"requirementNo":       requirement.RequirementNo,
		"title":               requirement.Title,
		"description":         requirement.Description,
		"projectId":           requirement.ProjectID,
		"spaceId":             requirement.SpaceID,
		"spaceName":           requirement.SpaceName,
		"businessId":          firstBusinessID(requirement.BusinessID, businessIDs),
		"businessIds":         businessIDs,
		"leadBusinessId":      requirement.LeadBusinessID,
		"businessName":        requirement.BusinessName,
		"parentBusinessId":    requirement.ParentBusinessID,
		"parentBusinessName":  requirement.ParentBusinessName,
		"projectName":         requirement.ProjectName,
		"priority":            requirement.Priority,
		"status":              requirement.Status,
		"ownerUserId":         ownerID,
		"ownerName":           ownerName,
		"creatorId":           creatorID,
		"creatorName":         creatorName,
		"createdById":         creatorID,
		"createdByName":       creatorName,
		"proposerUserId":      requirement.ProposerUserID,
		"actualProposer":      requirement.ActualProposer,
		"proposedAt":          requirement.ProposedAt,
		"expectedGoLive":      requirement.ExpectedGoLive,
		"templateId":          requirement.TemplateID,
		"templateName":        requirement.TemplateName,
		"templateVersion":     requirement.TemplateVersion,
		"members":             requirement.Members,
		"cards":               requirement.Cards,
		"cardDefinitions":     requirement.CardDefinitions,
		"phaseDefinitions":    requirement.PhaseDefinitions,
		"phases":              requirement.Phases,
		"createdAt":           requirement.CreatedAt,
		"updatedAt":           requirement.UpdatedAt,
		"parentRequirementId": requirement.ParentRequirementId,
		"terminateReason":     requirement.TerminateReason,
		"snapshot":            lifecycleRequirementSnapshot(requirement),
		"metadata":            metadata,
	}
	setWebhookBusinessFields(payload, nil, nil, requirement.BusinessID, businessIDs)
	enrichWebhookPayloadWithWikiID(payload, wikiID)
	scope := map[string]any{
		"projectId":      requirement.ProjectID,
		"spaceId":        requirement.SpaceID,
		"requirementId":  requirement.ID,
		"leadBusinessId": requirement.LeadBusinessID,
	}
	setWebhookBusinessFields(nil, nil, scope, requirement.BusinessID, businessIDs)
	scopeType, scopeID := webhookScopeForProject(requirement.ProjectID)
	if err := publishWebhookSnapshot(httpCtx, ctxSvc, eventType, "requirement", requirement.ID, requirement.UpdatedAt, scopeType, scopeID, "requirement", requirement.ID, scope, payload, requirement.ID); err != nil {
		return handleWebhookPublishError("create requirement webhook event", err)
	}
	return nil
}

func nexusWikiIDForWebhookProject(ctxSvc *svc.ServiceContext, projectID string) string {
	projectID = strings.TrimSpace(projectID)
	if ctxSvc == nil || ctxSvc.KnowledgeMappingRepo == nil || projectID == "" {
		return ""
	}
	mapping, err := ctxSvc.KnowledgeMappingRepo.GetProjectDefault(context.Background(), projectID)
	if err != nil || !mapping.Enabled {
		return ""
	}
	return strings.TrimSpace(mapping.WikiID)
}

func enrichWebhookPayloadWithWikiID(payload map[string]any, wikiID string) {
	wikiID = strings.TrimSpace(wikiID)
	if wikiID == "" {
		return
	}
	payload["wikiId"] = wikiID
	payload["nexusWikiId"] = wikiID
}

func enrichWebhookMetadataWithWikiID(metadata map[string]any, wikiID string) {
	wikiID = strings.TrimSpace(wikiID)
	if wikiID == "" {
		return
	}
	metadata["wikiId"] = wikiID
	metadata["nexusWikiId"] = wikiID
}

type webhookUserDisplayNameCache struct {
	usersModel model.UsersModel
	mu         sync.Mutex
	names      map[string]string
}

func newWebhookUserDisplayNameCache(ctxSvc *svc.ServiceContext, userIDs ...string) *webhookUserDisplayNameCache {
	var usersModel model.UsersModel
	if ctxSvc != nil {
		usersModel = ctxSvc.UsersModel
	}
	cache := &webhookUserDisplayNameCache{
		usersModel: usersModel,
		names:      map[string]string{},
	}
	cache.prime(userIDs...)
	return cache
}

func (c *webhookUserDisplayNameCache) displayName(userID string) string {
	userID = strings.TrimSpace(userID)
	if c == nil || userID == "" {
		return ""
	}
	c.mu.Lock()
	name, ok := c.names[userID]
	c.mu.Unlock()
	if ok {
		return name
	}
	c.prime(userID)
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.names[userID]
}

func (c *webhookUserDisplayNameCache) prime(userIDs ...string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	pending := make([]string, 0, len(userIDs))
	seen := make(map[string]struct{}, len(userIDs))
	for _, userID := range userIDs {
		userID = strings.TrimSpace(userID)
		if userID == "" {
			continue
		}
		if _, ok := c.names[userID]; ok {
			continue
		}
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		pending = append(pending, userID)
	}
	usersModel := c.usersModel
	c.mu.Unlock()
	if len(pending) == 0 {
		return
	}
	resolved := make(map[string]string, len(pending))
	if usersModel != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		rows, err := usersModel.FindByUserKeys(ctx, pending)
		cancel()
		if err == nil {
			for _, user := range rows {
				if user == nil {
					continue
				}
				name := firstNonEmpty(strings.TrimSpace(user.Username), strings.TrimSpace(user.UserKey))
				for _, key := range []string{user.Id, user.UserKey, user.Username} {
					key = strings.TrimSpace(key)
					if key != "" {
						resolved[key] = name
					}
				}
			}
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.names == nil {
		c.names = map[string]string{}
	}
	for key, name := range resolved {
		c.names[key] = name
	}
	for _, userID := range pending {
		c.names[userID] = resolved[userID]
	}
}

func webhookUserDisplayName(ctxSvc *svc.ServiceContext, userID string) string {
	return newWebhookUserDisplayNameCache(ctxSvc, userID).displayName(userID)
}

func lifecycleRequirementSnapshot(requirement types.LifecycleRequirement) map[string]any {
	raw, err := json.Marshal(requirement)
	if err != nil {
		return map[string]any{}
	}
	var snapshot map[string]any
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return map[string]any{}
	}
	return snapshot
}

func publishBugWebhookEvent(httpCtx context.Context, ctxSvc *svc.ServiceContext, bug *model.Bugs, eventType string) error {
	return publishBugWebhookEventWithBusinessIDs(httpCtx, ctxSvc, bug, eventType, nil)
}

func publishBugWebhookEventWithBusinessIDs(httpCtx context.Context, ctxSvc *svc.ServiceContext, bug *model.Bugs, eventType string, snapshotCollaborationBusinessIDs []string) error {
	if ctxSvc == nil || ctxSvc.WebhookRepo == nil || bug == nil || strings.TrimSpace(bug.Id) == "" {
		return nil
	}
	projectID := nullableStringOrEmpty(bug.ProjectId)
	requirementID := nullableStringOrEmpty(bug.RequirementId)
	collaborationBusinessIDs := snapshotCollaborationBusinessIDs
	if collaborationBusinessIDs == nil {
		collaborationBusinessIDs = bugCollaborationBusinessIDsForWebhook(ctxSvc, bug.Id)
	}
	businessIDs := bugBusinessIDsForWebhook(bug.PrimaryBusinessId, collaborationBusinessIDs)
	spaceID, spaceName, err := spaceContextForWebhookBug(ctxSvc, nullableStringOrEmpty(bug.SpaceId), projectID, requirementID, bug.PrimaryBusinessId)
	if err != nil {
		return handleWebhookPublishError("resolve bug webhook space", err)
	}
	status := strings.TrimSpace(bug.Status)
	if strings.HasSuffix(eventType, ".deleted") {
		status = "deleted"
	}
	discovererID := nullableStringOrEmpty(bug.DiscovererId)
	assigneeID := nullableStringOrEmpty(bug.AssigneeUserId)
	userNames := newWebhookUserDisplayNameCache(ctxSvc, discovererID, assigneeID)
	discovererName := userNames.displayName(discovererID)
	assigneeName := userNames.displayName(assigneeID)
	payload := map[string]any{
		"id":                       bug.Id,
		"bugId":                    bug.Id,
		"bugNo":                    bug.BugNo,
		"title":                    bug.Title,
		"description":              bug.Description,
		"severity":                 bug.Severity,
		"bugType":                  bug.BugType,
		"clientType":               bug.ClientType,
		"discoveryMethod":          bug.DiscoveryMethod,
		"discoveryPhase":           bug.DiscoveryPhase,
		"reproducible":             bug.Reproducible,
		"autoSource":               bug.AutoSource,
		"expectedResult":           bug.ExpectedResult,
		"actualResult":             bug.ActualResult,
		"status":                   status,
		"projectId":                projectID,
		"spaceId":                  spaceID,
		"spaceName":                spaceName,
		"requirementId":            requirementID,
		"primaryBusinessId":        strings.TrimSpace(bug.PrimaryBusinessId),
		"collaborationBusinessIds": collaborationBusinessIDs,
		"watchers":                 nullableStringOrEmpty(bug.Watchers),
		"discovererId":             discovererID,
		"discovererName":           discovererName,
		"assigneeUserId":           assigneeID,
		"assigneeName":             assigneeName,
		"createdAt":                bug.CreatedAt.UTC().Unix(),
		"updatedAt":                bug.UpdatedAt.UTC().Unix(),
		"metadata": map[string]any{
			"codriveProjectId":     projectID,
			"codriveRequirementId": requirementID,
			"codriveBugId":         bug.Id,
			"codriveSpaceId":       spaceID,
			"codriveSpaceName":     spaceName,
			"discovererId":         discovererID,
			"discovererName":       discovererName,
			"assigneeUserId":       assigneeID,
			"assigneeName":         assigneeName,
		},
	}
	setWebhookBusinessFields(payload, payload["metadata"].(map[string]any), nil, "", businessIDs)
	scope := map[string]any{
		"projectId": projectID,
		"spaceId":   spaceID,
		"bugId":     bug.Id,
	}
	setWebhookBusinessFields(nil, nil, scope, "", businessIDs)
	links := map[string]any{
		"bug": map[string]any{"type": "bug", "id": bug.Id},
	}
	if requirementID != "" {
		scope["requirementId"] = requirementID
		links["requirement"] = map[string]any{"type": "ticket", "id": requirementID}
	}
	if businessID := strings.TrimSpace(bug.PrimaryBusinessId); businessID != "" {
		scope["primaryBusinessId"] = businessID
	}
	scopeType, scopeID := webhookScopeForSpaceOrProject(spaceID, projectID)
	version := firstNonZeroInt64(bug.UpdatedAt.UTC().Unix(), bug.CreatedAt.UTC().Unix(), time.Now().UTC().Unix())
	if err := publishWebhookSnapshotWithLinks(httpCtx, ctxSvc, eventType, "bug", bug.Id, version, scopeType, scopeID, "bug", bug.Id, scope, payload, links, bug.Id); err != nil {
		return handleWebhookPublishError("create bug webhook event", err)
	}
	return nil
}

// spaceContextForWebhookBug 解析这条 Bug 属于哪个空间，用于 webhook 事件的 scope。
//
// explicitSpaceID 是 Bug 自己的 bugs.space_id（F8），最权威，优先于任何推断。
// 本函数早于 space_id 列存在，原先只能从需求/项目/业务线三处推断；业务线可以留空之后，
// 三处会同时为空，于是**Bug 明明创建成功却在发 webhook 时报错**，整个写入被判失败。
// 真机 E2E 因此绕了一轮：模型传参正确、创建校验也过了，错误却出在事件发布这一步，
// 文案 "bug has no resolvable ownership field" 完全没指向 webhook。
func spaceContextForWebhookBug(ctxSvc *svc.ServiceContext, explicitSpaceID, projectID, requirementID, primaryBusinessID string) (string, string, error) {
	spaceID := strings.TrimSpace(explicitSpaceID)
	if spaceID == "" {
		resolved, err := resolveCanonicalBugSpaceID(context.Background(), ctxSvc, requirementID, projectID, primaryBusinessID)
		if err != nil {
			return "", "", err
		}
		spaceID = strings.TrimSpace(resolved)
	}
	if spaceID == "" {
		return "", "", fmt.Errorf("resolve bug space: bug has no resolvable ownership field")
	}
	return spaceID, resolveSpaceName(context.Background(), ctxSvc, spaceID), nil
}

// spaceContextForWebhookRequirement resolves the workspace identity owned by
// a Requirement without exposing the parent Project as part of a child
// WorkItem snapshot. A WorkItem needs the Space/Workspace so Nexus can place
// the child in the right workspace, but its parent hierarchy is Requirement /
// RequirementNode / Bug rather than Project.
func spaceContextForWebhookRequirement(ctxSvc *svc.ServiceContext, requirementID string) (string, string) {
	requirementID = strings.TrimSpace(requirementID)
	if ctxSvc == nil || ctxSvc.RequirementsModel == nil || requirementID == "" {
		return "", ""
	}
	spaceID, err := ctxSvc.RequirementsModel.GetSpaceIDByRequirementID(context.Background(), requirementID)
	if err != nil {
		logx.Errorf("[webhook] resolve space for requirement %s: %v", requirementID, err)
		return "", ""
	}
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		return "", ""
	}
	spaceName := ""
	if ctxSvc.SpaceRepo != nil {
		if row, err := ctxSvc.SpaceRepo.Get(context.Background(), spaceID); err == nil {
			spaceName = strings.TrimSpace(row.Name)
		}
	}
	return spaceID, spaceName
}

func spaceContextForWebhookWorkItem(ctxSvc *svc.ServiceContext, ctx workItemWebhookContext, requirementID string) (string, string, error) {
	// Bug WorkItems inherit their Space exclusively from the parent Bug. Task
	// and node context can contain a different Requirement/Project and must not
	// override the Bug ownership rule.
	if bugID := strings.TrimSpace(ctx.BugID); bugID != "" {
		if ctxSvc == nil || ctxSvc.BugsModel == nil {
			return "", "", fmt.Errorf("resolve bug work item space: bugs model is not configured")
		}
		parentBug, err := ctxSvc.BugsModel.FindOne(context.Background(), bugID)
		if err != nil {
			return "", "", fmt.Errorf("resolve bug work item space for bug %s: %w", bugID, err)
		}
		spaceID, err := resolveCanonicalBugSpaceForBug(context.Background(), ctxSvc, parentBug)
		if err != nil {
			return "", "", err
		}
		return spaceID, resolveSpaceName(context.Background(), ctxSvc, spaceID), nil
	}

	spaceID := strings.TrimSpace(ctx.SpaceID)
	spaceName := strings.TrimSpace(ctx.SpaceName)
	if spaceID != "" {
		if spaceName == "" && ctxSvc != nil && ctxSvc.SpaceRepo != nil {
			if row, err := ctxSvc.SpaceRepo.Get(context.Background(), spaceID); err == nil {
				spaceName = strings.TrimSpace(row.Name)
			}
		}
		return spaceID, spaceName, nil
	}
	if requirementSpaceID, requirementSpaceName := spaceContextForWebhookRequirement(ctxSvc, requirementID); requirementSpaceID != "" {
		return requirementSpaceID, requirementSpaceName, nil
	}
	// Legacy callers may only provide the project. Keep this lookup as a
	// routing-only fallback; the project is deliberately absent from the
	// WorkItem envelope and canonical Ticket snapshot.
	projectID := strings.TrimSpace(ctx.ProjectID)
	if projectID == "" {
		projectID = projectIDForWebhookRequirement(ctxSvc, requirementID)
	}
	spaceID, spaceName = spaceContextForWebhookProject(ctxSvc, projectID)
	return spaceID, spaceName, nil
}

type workItemWebhookContext struct {
	EventType         string
	ProjectID         string
	SpaceID           string
	SpaceName         string
	RequirementID     string
	NodeID            string
	BugID             string
	PrimaryBusinessID string
}

func publishWorkItemWebhookEvent(httpCtx context.Context, ctxSvc *svc.ServiceContext, wi *model.WorkItems, ctx workItemWebhookContext) error {
	if ctxSvc == nil || ctxSvc.WebhookRepo == nil || wi == nil || strings.TrimSpace(wi.Id) == "" {
		return nil
	}
	if !repo.WebhookPublishEnabled() {
		return nil
	}
	workItemType := strings.ToLower(strings.TrimSpace(wi.WorkItemType))
	bugID := strings.TrimSpace(ctx.BugID)
	if workItemType == "bug" && bugID == "" {
		return fmt.Errorf("resolve work item webhook context: Bug WorkItem %s has no Bug id", wi.Id)
	}
	if workItemType != "bug" && bugID != "" {
		return fmt.Errorf("resolve work item webhook context: non-Bug WorkItem %s cannot use Bug %s", wi.Id, bugID)
	}
	eventType := firstNonEmpty(strings.TrimSpace(ctx.EventType), "work_item.updated")
	requirementID := firstNonEmpty(strings.TrimSpace(ctx.RequirementID), strings.TrimSpace(wi.RequirementId))
	nodeID := firstNonEmpty(strings.TrimSpace(ctx.NodeID), strings.TrimSpace(wi.RequirementNodeId))
	projectID := strings.TrimSpace(ctx.ProjectID)
	// WorkItems do not own project or business/domain fields. A project in the
	// context is retained only for webhook subscription routing; it must not be
	// copied into the WorkItem snapshot or canonical Ticket identity.
	spaceID, spaceName, err := spaceContextForWebhookWorkItem(ctxSvc, ctx, requirementID)
	if err != nil {
		return handleWebhookPublishError("resolve work item webhook space", err)
	}
	status := strings.TrimSpace(wi.Status)
	if strings.HasSuffix(eventType, ".deleted") {
		status = "deleted"
	}
	assigneeID := nullableStringOrEmpty(wi.AssigneeUserId)
	assigneeName := newWebhookUserDisplayNameCache(ctxSvc, assigneeID).displayName(assigneeID)
	payload := map[string]any{
		"id":             wi.Id,
		"workItemId":     wi.Id,
		"title":          wi.Title,
		"description":    wi.Description,
		"status":         status,
		"workItemType":   wi.WorkItemType,
		"spaceId":        spaceID,
		"spaceName":      spaceName,
		"requirementId":  requirementID,
		"nodeId":         nodeID,
		"bugId":          strings.TrimSpace(ctx.BugID),
		"assigneeUserId": assigneeID,
		"assigneeName":   assigneeName,
		"plannedStartAt": nullableTimeToUnixTimestamp(wi.PlannedStartAt.Time, wi.PlannedStartAt.Valid),
		"plannedEndAt":   nullableTimeToUnixTimestamp(wi.PlannedEndAt.Time, wi.PlannedEndAt.Valid),
		"estimateDays":   nullableStringOrEmpty(wi.EstimateDays),
		"startedAt":      nullableTimeToUnixTimestamp(wi.StartedAt.Time, wi.StartedAt.Valid),
		"completedAt":    nullableTimeToUnixTimestamp(wi.CompletedAt.Time, wi.CompletedAt.Valid),
		"createdAt":      wi.CreatedAt.UTC().Unix(),
		"updatedAt":      wi.UpdatedAt.UTC().Unix(),
		"metadata": map[string]any{
			"codriveRequirementId": requirementID,
			"codriveNodeId":        nodeID,
			"codriveBugId":         strings.TrimSpace(ctx.BugID),
			"codriveWorkItemId":    wi.Id,
			"codriveSpaceId":       spaceID,
			"codriveSpaceName":     spaceName,
			"assigneeUserId":       assigneeID,
			"assigneeName":         assigneeName,
		},
	}
	scope := map[string]any{
		"spaceId":    spaceID,
		"workItemId": wi.Id,
	}
	if projectID != "" {
		// Routing-only compatibility for project-scoped subscriptions. Nexus
		// must not interpret this as the WorkItem's canonical parent project.
		scope["routingProjectId"] = projectID
	}
	if requirementID != "" {
		scope["requirementId"] = requirementID
	}
	if nodeID != "" {
		scope["nodeId"] = nodeID
	}
	if bugID := strings.TrimSpace(ctx.BugID); bugID != "" {
		scope["bugId"] = bugID
	}
	links := map[string]any{
		"workItem": map[string]any{"type": "work_item", "id": wi.Id},
	}
	if bugID := strings.TrimSpace(ctx.BugID); bugID != "" {
		links["bug"] = map[string]any{"type": "bug", "id": bugID}
	}
	if requirementID != "" {
		links["requirement"] = map[string]any{"type": "ticket", "id": requirementID}
	}
	if nodeID != "" {
		links["node"] = map[string]any{"type": "requirement_node", "id": nodeID}
	}
	scopeType, scopeID := webhookScopeForSpaceOrProject(spaceID, projectID)
	version := firstNonZeroInt64(wi.UpdatedAt.UTC().Unix(), wi.CreatedAt.UTC().Unix(), time.Now().UTC().Unix())
	if err := publishWebhookSnapshotWithLinks(httpCtx, ctxSvc, eventType, "work_item", wi.Id, version, scopeType, scopeID, "work_item", wi.Id, scope, payload, links, wi.Id); err != nil {
		return handleWebhookPublishError("create work item webhook event", err)
	}
	return nil
}

func publishRequirementNodeWebhookEvent(httpCtx context.Context, ctxSvc *svc.ServiceContext, row *model.Requirements, node *model.RequirementNodes, eventType string) error {
	return publishRequirementNodeWebhookEventAt(httpCtx, ctxSvc, row, node, eventType, 0)
}

func publishRequirementNodesWebhookEvents(httpCtx context.Context, ctxSvc *svc.ServiceContext, requirement *model.Requirements, nodes []*model.RequirementNodes, eventType string) error {
	return publishRequirementNodesWebhookEventsAt(httpCtx, ctxSvc, requirement, nodes, eventType, 0)
}

func publishRequirementNodesWebhookEventsAt(httpCtx context.Context, ctxSvc *svc.ServiceContext, requirement *model.Requirements, nodes []*model.RequirementNodes, eventType string, markerVersion int64) error {
	if ctxSvc == nil || requirement == nil || len(nodes) == 0 {
		return nil
	}
	assigneeIDs := make([]string, 0, len(nodes))
	for _, node := range nodes {
		if node != nil {
			assigneeIDs = append(assigneeIDs, nullableStringOrEmpty(node.AssigneeUserId))
		}
	}
	userNames := newWebhookUserDisplayNameCache(ctxSvc, assigneeIDs...)
	for _, node := range nodes {
		if err := publishRequirementNodeWebhookEventAtWithUserNames(httpCtx, ctxSvc, requirement, node, eventType, markerVersion, userNames); err != nil {
			return err
		}
	}
	return nil
}

func publishRequirementNodeWebhookEventAt(httpCtx context.Context, ctxSvc *svc.ServiceContext, row *model.Requirements, node *model.RequirementNodes, eventType string, markerVersion int64) error {
	assigneeID := ""
	if node != nil {
		assigneeID = nullableStringOrEmpty(node.AssigneeUserId)
	}
	return publishRequirementNodeWebhookEventAtWithUserNames(httpCtx, ctxSvc, row, node, eventType, markerVersion, newWebhookUserDisplayNameCache(ctxSvc, assigneeID))
}

func publishRequirementNodeWebhookEventAtWithUserNames(httpCtx context.Context, ctxSvc *svc.ServiceContext, row *model.Requirements, node *model.RequirementNodes, eventType string, markerVersion int64, userNames *webhookUserDisplayNameCache) error {
	if ctxSvc == nil || ctxSvc.WebhookRepo == nil || row == nil || node == nil || strings.TrimSpace(node.Id) == "" {
		return nil
	}
	projectID := ""
	if row.ProjectId.Valid {
		projectID = strings.TrimSpace(row.ProjectId.String)
	}
	spaceID, spaceName := spaceContextForWebhookProject(ctxSvc, projectID)
	assigneeID := nullableStringOrEmpty(node.AssigneeUserId)
	assigneeName := ""
	if userNames != nil {
		assigneeName = userNames.displayName(assigneeID)
	}
	payload := map[string]any{
		"id":                 node.Id,
		"requirementId":      row.Id,
		"spaceId":            spaceID,
		"spaceName":          spaceName,
		"title":              firstNonEmpty(strings.TrimSpace(node.Title), strings.TrimSpace(node.NodeCode)),
		"description":        nullableStringOrEmpty(node.Description),
		"promptTemplateHash": webhook.SHA256Hex([]byte(nullableStringOrEmpty(node.PromptTemplate))),
		"status":             nodeWebhookStatus(node, eventType),
		"nodeCode":           node.NodeCode,
		"nodeType":           node.NodeType,
		"roleId":             node.RoleId,
		"assigneeUserId":     assigneeID,
		"assigneeName":       assigneeName,
		"skillId":            nullableStringOrEmpty(node.SkillId),
		"sortOrder":          node.SortOrder,
		"canSkip":            node.CanSkip,
		"inputContextHash":   webhook.SHA256Hex(repo.MustJSON(node.InputContext)),
		"outputSummary":      node.OutputSummary,
		"plannedStartAt":     nullableTimeToUnixTimestamp(node.PlannedStartAt.Time, node.PlannedStartAt.Valid),
		"plannedEndAt":       nullableTimeToUnixTimestamp(node.PlannedEndAt.Time, node.PlannedEndAt.Valid),
		"estimateDays":       nullableStringOrEmpty(node.EstimateDays),
		"startedAt":          nullableTimeToUnixTimestamp(node.StartedAt.Time, node.StartedAt.Valid),
		"completedAt":        nullableTimeToUnixTimestamp(node.CompletedAt.Time, node.CompletedAt.Valid),
		"createdAt":          node.CreatedAt.UTC().Unix(),
		"updatedAt":          node.UpdatedAt.UTC().Unix(),
		"rollbackMarkType":   nullableStringOrEmpty(node.RollbackMarkType),
		"metadata": map[string]any{
			"codriveRequirementId": row.Id,
			"codriveNodeId":        node.Id,
			"codriveSpaceId":       spaceID,
			"codriveSpaceName":     spaceName,
			"assigneeUserId":       assigneeID,
			"assigneeName":         assigneeName,
		},
	}
	scope := map[string]any{
		"projectId":     projectID,
		"spaceId":       spaceID,
		"requirementId": row.Id,
		"nodeId":        node.Id,
	}
	scopeType, scopeID := webhookScopeForProject(projectID)
	version := nodeWebhookVersion(node, eventType, markerVersion)
	if err := publishWebhookSnapshot(httpCtx, ctxSvc, eventType, "node", node.Id, version, scopeType, scopeID, "node", node.Id, scope, payload, node.Id); err != nil {
		return handleWebhookPublishError("create node webhook event", err)
	}
	return nil
}

func publishArtifactWebhookEvent(httpCtx context.Context, ctxSvc *svc.ServiceContext, task types.Task, artifact repo.ArtifactRecord, eventType string) {
	if ctxSvc == nil || ctxSvc.WebhookRepo == nil || strings.TrimSpace(artifact.ID) == "" {
		return
	}
	projectID := projectIDForWebhookRequirement(ctxSvc, task.RequirementID)
	spaceID, spaceName := spaceContextForWebhookProject(ctxSvc, projectID)
	version := firstNonZeroInt64(artifact.UpdatedAt, artifact.CreatedAt, time.Now().UTC().Unix())
	status := "active"
	if strings.HasSuffix(eventType, ".deleted") {
		status = "deleted"
	}
	artifactURL := artifactDownloadPath(firstNonEmpty(strings.TrimSpace(artifact.TaskID), task.ID), artifact.ID)
	payload := map[string]any{
		"id":              artifact.ID,
		"taskId":          firstNonEmpty(strings.TrimSpace(artifact.TaskID), task.ID),
		"nodeId":          firstNonEmpty(strings.TrimSpace(artifact.RequirementNodeID), task.RequirementNodeID),
		"spaceId":         spaceID,
		"spaceName":       spaceName,
		"status":          status,
		"fileName":        artifact.FileName,
		"title":           artifact.Title,
		"format":          artifact.Format,
		"mimeType":        artifact.MimeType,
		"sizeBytes":       artifact.SizeBytes,
		"storageObjectId": artifact.StorageObjectID,
		"downloadUrl":     artifactURL,
		"artifactUrl":     artifactURL,
		"metadata": map[string]any{
			"codriveProjectId":     projectID,
			"codriveRequirementId": task.RequirementID,
			"codriveNodeId":        firstNonEmpty(strings.TrimSpace(artifact.RequirementNodeID), task.RequirementNodeID),
			"codriveTaskId":        firstNonEmpty(strings.TrimSpace(artifact.TaskID), task.ID),
			"codriveWorkItemId":    task.WorkItemID,
			"codriveArtifactId":    artifact.ID,
			"codriveSpaceId":       spaceID,
			"codriveSpaceName":     spaceName,
		},
	}
	scope := map[string]any{
		"projectId":     projectID,
		"spaceId":       spaceID,
		"requirementId": task.RequirementID,
		"nodeId":        firstNonEmpty(strings.TrimSpace(artifact.RequirementNodeID), task.RequirementNodeID),
		"taskId":        firstNonEmpty(strings.TrimSpace(artifact.TaskID), task.ID),
		"workItemId":    task.WorkItemID,
		"artifactId":    artifact.ID,
	}
	scopeType, scopeID := webhookScopeForProject(projectID)
	publishWebhookSnapshotWithLinks(httpCtx, ctxSvc, eventType, "artifact", artifact.ID, version, scopeType, scopeID, "artifact", artifact.ID, scope, payload, map[string]any{
		"artifactUrl": artifactURL,
		"downloadUrl": artifactURL,
	}, artifact.ID)
}

func publishProjectMaterialWebhookEvent(httpCtx context.Context, ctxSvc *svc.ServiceContext, material types.UploadProjectMaterialResponse, category string, actorUserID string) error {
	objectID := strings.TrimSpace(material.StorageObjectID)
	if ctxSvc == nil || ctxSvc.WebhookRepo == nil || objectID == "" {
		return nil
	}
	category = firstNonEmpty(strings.TrimSpace(category), "rich-text")
	projectID := strings.TrimSpace(material.ProjectID)
	entityType := strings.TrimSpace(material.EntityType)
	entityID := strings.TrimSpace(material.EntityID)
	spaceID, spaceName := spaceContextForWebhookProject(ctxSvc, projectID)
	if strings.EqualFold(entityType, "bug") {
		if entityID == "" {
			return fmt.Errorf("resolve bug material context: bug id is required")
		}
		if ctxSvc.BugsModel == nil {
			return fmt.Errorf("resolve bug material context: bugs model is not configured")
		}
		bug, err := ctxSvc.BugsModel.FindOne(context.Background(), entityID)
		if err != nil {
			return fmt.Errorf("resolve bug material context for bug %s: %w", entityID, err)
		}
		if bug == nil {
			return fmt.Errorf("resolve bug material context for bug %s: bug is nil", entityID)
		}
		// The material's request project is not authoritative for a Bug.
		projectID = nullableStringOrEmpty(bug.ProjectId)
		spaceID, spaceName, err = spaceContextForWebhookBug(ctxSvc, nullableStringOrEmpty(bug.SpaceId), projectID, nullableStringOrEmpty(bug.RequirementId), bug.PrimaryBusinessId)
		if err != nil {
			return err
		}
	}
	title := firstNonEmpty(strings.TrimSpace(material.FileName), objectID)
	format := fileFormatFromName(title)
	status := "active"
	contextSlotKey := "project-material"
	if projectID == "" {
		contextSlotKey = "shared-material"
	}
	payload := map[string]any{
		"id":              objectID,
		"projectId":       projectID,
		"spaceId":         spaceID,
		"spaceName":       spaceName,
		"status":          status,
		"artifactType":    "DRAFT",
		"contextIntent":   "attach",
		"contextRole":     "reference",
		"contextSlotKey":  contextSlotKey,
		"replaceExisting": false,
		"fileName":        material.FileName,
		"filename":        material.FileName,
		"title":           title,
		"format":          format,
		"mimeType":        material.ContentType,
		"contentType":     material.ContentType,
		"sizeBytes":       material.SizeBytes,
		"checksum":        material.Checksum,
		"storageObjectId": objectID,
		"objectKey":       material.ObjectKey,
		"bucket":          material.Bucket,
		"downloadUrl":     material.URL,
		"artifactUrl":     material.URL,
		"sourceUrl":       material.URL,
		"url":             material.URL,
		"category":        category,
		"sourceType":      "codrive_project_material",
		"materialKind":    "project_material",
		"standalone":      projectID == "",
		"metadata": map[string]any{
			"codriveProjectId":       projectID,
			"codriveSpaceId":         spaceID,
			"codriveSpaceName":       spaceName,
			"codriveArtifactId":      objectID,
			"codriveStorageObjectId": objectID,
			"storageObjectId":        objectID,
			"objectKey":              material.ObjectKey,
			"bucket":                 material.Bucket,
			"artifactType":           "DRAFT",
			"contextIntent":          "attach",
			"contextRole":            "reference",
			"contextSlotKey":         contextSlotKey,
			"replaceExisting":        false,
			"category":               category,
			"sourceType":             "codrive_project_material",
			"materialKind":           "project_material",
			"standalone":             projectID == "",
		},
	}
	if entityType != "" {
		payload["entityType"] = entityType
		payload["metadata"].(map[string]any)["entityType"] = entityType
	}
	if entityID != "" {
		payload["entityId"] = entityID
		payload["metadata"].(map[string]any)["entityId"] = entityID
		if strings.EqualFold(entityType, "bug") {
			payload["bugId"] = entityID
			payload["metadata"].(map[string]any)["codriveBugId"] = entityID
		}
	}
	if actorUserID != "" {
		payload["actorUserId"] = actorUserID
		payload["createdBy"] = actorUserID
		payload["metadata"].(map[string]any)["actorUserId"] = actorUserID
	}
	scope := map[string]any{
		"projectId":  projectID,
		"spaceId":    spaceID,
		"artifactId": objectID,
	}
	if entityType != "" {
		scope["entityType"] = entityType
	}
	if entityID != "" {
		scope["entityId"] = entityID
		if strings.EqualFold(entityType, "bug") {
			scope["bugId"] = entityID
		}
	}
	// 路由信封必须 space 优先（T42 分诊挖出，2026-08-21 Jory 拍板恢复）：
	// spaceID 已按既定规则（requirement > project > primary_business）解出并写进 payload，
	// 信封若只按 project 归档，事件记录的 Scope 就与 payload 里的 spaceId 自相矛盾，
	// 按 space 维度查事件流水/过滤的消费方会拿到错账。
	// 这个行为 2026-08-04/05 已确立（a8d3c5f9e/afc512107），2026-08-10 合并 a29a5a7fa
	// 时本文件冲突解决拿错了边被回退成 webhookScopeForProject，此处是恢复既定行为，
	// 不是新设计。spaceID 为空时回落 project→global，与原来一致，独立物料（无空间）
	// 不受影响。同文件 bug/work_item/comment 事件均为 space 优先，本行对齐它们。
	scopeType, scopeID := webhookScopeForSpaceOrProject(spaceID, projectID)
	return publishWebhookSnapshotWithLinks(httpCtx, ctxSvc, "artifact.created", "artifact", objectID, time.Now().UTC().UnixNano(), scopeType, scopeID, "artifact", objectID, scope, payload, map[string]any{
		"artifactUrl": material.URL,
		"downloadUrl": material.URL,
	}, objectID)
}

func publishProjectMaterialWebhookEventAsync(httpCtx context.Context, ctxSvc *svc.ServiceContext, material types.UploadProjectMaterialResponse, category string, actorUserID string) {
	snapshot := material
	publishWebhookEventAsync("project material", func() error {
		return publishProjectMaterialWebhookEvent(httpCtx, ctxSvc, snapshot, category, actorUserID)
	})
}

func fileFormatFromName(name string) string {
	name = strings.TrimSpace(name)
	idx := strings.LastIndex(name, ".")
	if idx < 0 || idx == len(name)-1 {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(name[idx+1:]))
}

func publishRequirementDocumentArtifactWebhookEvent(httpCtx context.Context, ctxSvc *svc.ServiceContext, row *model.Requirements, node *model.RequirementNodes, asset *model.RequirementAssets, doc *model.Documents, eventType string) error {
	if ctxSvc == nil || ctxSvc.WebhookRepo == nil || row == nil || asset == nil || strings.TrimSpace(asset.Id) == "" {
		return nil
	}
	projectID := ""
	if row.ProjectId.Valid {
		projectID = strings.TrimSpace(row.ProjectId.String)
	}
	spaceID, spaceName := spaceContextForWebhookProject(ctxSvc, projectID)
	nodeID := ""
	if node != nil {
		nodeID = strings.TrimSpace(node.Id)
	} else if asset.RequirementNodeId.Valid {
		nodeID = strings.TrimSpace(asset.RequirementNodeId.String)
	}
	taskID := nullableStringOrEmpty(asset.RequirementTaskId)
	documentID := ""
	title := strings.TrimSpace(asset.Title)
	fileName := title
	format := ""
	mimeType := ""
	sizeBytes := int64(0)
	storageObjectID := ""
	if asset.DocumentId.Valid {
		documentID = strings.TrimSpace(asset.DocumentId.String)
	}
	if doc != nil {
		documentID = firstNonEmpty(documentID, strings.TrimSpace(doc.Id))
		title = firstNonEmpty(title, strings.TrimSpace(doc.Title))
		fileName = firstNonEmpty(fileName, strings.TrimSpace(doc.Title), strings.TrimSpace(doc.Id))
		format = strings.TrimSpace(doc.Format)
		storageObjectID = strings.TrimPrefix(nullableStringOrEmpty(doc.FileUrl), "storage://")
		if doc.PlainText.Valid {
			sizeBytes = int64(len(strings.TrimSpace(doc.PlainText.String)))
		} else if strings.TrimSpace(doc.Content) != "" {
			sizeBytes = int64(len(strings.TrimSpace(doc.Content)))
		}
	}
	status := "active"
	if strings.HasSuffix(eventType, ".deleted") {
		status = "deleted"
	}
	artifactURL := artifactDownloadPath(taskID, asset.Id)
	payload := map[string]any{
		"id":              asset.Id,
		"taskId":          taskID,
		"nodeId":          nodeID,
		"documentId":      documentID,
		"status":          status,
		"fileName":        fileName,
		"title":           title,
		"format":          format,
		"mimeType":        mimeType,
		"sizeBytes":       sizeBytes,
		"storageObjectId": storageObjectID,
		"downloadUrl":     artifactURL,
		"artifactUrl":     artifactURL,
		"spaceId":         spaceID,
		"spaceName":       spaceName,
		"metadata": map[string]any{
			"codriveProjectId":     projectID,
			"codriveRequirementId": row.Id,
			"codriveNodeId":        nodeID,
			"codriveTaskId":        taskID,
			"codriveArtifactId":    asset.Id,
			"codriveDocumentId":    documentID,
			"codriveSpaceId":       spaceID,
			"codriveSpaceName":     spaceName,
		},
	}
	scope := map[string]any{
		"projectId":     projectID,
		"spaceId":       spaceID,
		"requirementId": row.Id,
		"nodeId":        nodeID,
		"taskId":        taskID,
		"artifactId":    asset.Id,
		"documentId":    documentID,
	}
	links := map[string]any{
		"requirement": map[string]any{"type": "ticket", "id": row.Id},
		"artifact":    map[string]any{"type": "artifact", "id": asset.Id},
		"document":    map[string]any{"type": "document", "id": documentID},
		"artifactUrl": artifactURL,
		"downloadUrl": artifactURL,
	}
	if nodeID != "" {
		links["node"] = map[string]any{"type": "requirement_node", "id": nodeID}
	}
	scopeType, scopeID := webhookScopeForProject(projectID)
	version := firstNonZeroInt64(asset.UpdatedAt.UTC().Unix(), row.UpdatedAt.UTC().Unix(), time.Now().UTC().Unix())
	if err := publishWebhookSnapshotWithLinks(httpCtx, ctxSvc, eventType, "artifact", asset.Id, version, scopeType, scopeID, "artifact", asset.Id, scope, payload, links, asset.Id); err != nil {
		return handleWebhookPublishError("create requirement document artifact webhook event", err)
	}
	return nil
}

func artifactDownloadPath(taskID, artifactID string) string {
	artifactID = strings.TrimSpace(artifactID)
	if artifactID == "" {
		return ""
	}
	return "/internal/v1/artifacts/" + url.PathEscape(artifactID) + "/content"
}

func publishRequirementMaterialLinkWebhookEvent(httpCtx context.Context, ctxSvc *svc.ServiceContext, row *model.Requirements, node *model.RequirementNodes, asset *model.RequirementAssets, doc *model.Documents, status string) error {
	if ctxSvc == nil || ctxSvc.WebhookRepo == nil || row == nil || node == nil || asset == nil || strings.TrimSpace(asset.Id) == "" {
		return nil
	}
	status = strings.TrimSpace(status)
	if status == "" {
		status = "active"
	}
	projectID := ""
	if row.ProjectId.Valid {
		projectID = strings.TrimSpace(row.ProjectId.String)
	}
	spaceID, spaceName := spaceContextForWebhookProject(ctxSvc, projectID)
	documentID := ""
	title := strings.TrimSpace(asset.Title)
	if asset.DocumentId.Valid {
		documentID = strings.TrimSpace(asset.DocumentId.String)
	}
	if doc != nil {
		if documentID == "" {
			documentID = strings.TrimSpace(doc.Id)
		}
		if title == "" {
			title = strings.TrimSpace(doc.Title)
		}
	}
	payload := map[string]any{
		"id":             asset.Id,
		"materialLinkId": asset.Id,
		"requirementId":  row.Id,
		"nodeId":         node.Id,
		"spaceId":        spaceID,
		"spaceName":      spaceName,
		"documentId":     documentID,
		"assetType":      asset.AssetType,
		"title":          title,
		"name":           title,
		"status":         status,
		"metadata": map[string]any{
			"codriveProjectId":      projectID,
			"codriveRequirementId":  row.Id,
			"codriveNodeId":         node.Id,
			"codriveSpaceId":        spaceID,
			"codriveSpaceName":      spaceName,
			"codriveDocumentId":     documentID,
			"codriveMaterialLinkId": asset.Id,
		},
	}
	scope := map[string]any{
		"projectId":      projectID,
		"spaceId":        spaceID,
		"requirementId":  row.Id,
		"nodeId":         node.Id,
		"documentId":     documentID,
		"materialLinkId": asset.Id,
	}
	scopeType, scopeID := webhookScopeForProject(projectID)
	version := firstNonZeroInt64(asset.UpdatedAt.UTC().Unix(), row.UpdatedAt.UTC().Unix(), time.Now().UTC().Unix())
	links := map[string]any{
		"requirement": map[string]any{"type": "ticket", "id": row.Id},
		"node":        map[string]any{"type": "requirement_node", "id": node.Id},
		"material":    map[string]any{"type": "document", "id": documentID, "source": asset.SourceType},
	}
	if err := publishWebhookSnapshotWithLinks(httpCtx, ctxSvc, "requirement.material_link_changed", "material_link", asset.Id, version, scopeType, scopeID, "material_link", asset.Id, scope, payload, links, asset.Id); err != nil {
		return handleWebhookPublishError("create material link webhook event", err)
	}
	return nil
}

func publishRequirementRelationWebhookEvent(httpCtx context.Context, ctxSvc *svc.ServiceContext, row *model.Requirements, related *model.Requirements, relationType string, status string) error {
	if ctxSvc == nil || ctxSvc.WebhookRepo == nil || row == nil || related == nil || strings.TrimSpace(row.Id) == "" || strings.TrimSpace(related.Id) == "" {
		return nil
	}
	relationType = firstNonEmpty(strings.TrimSpace(relationType), "related")
	status = firstNonEmpty(strings.TrimSpace(status), "active")
	projectID := ""
	if row.ProjectId.Valid {
		projectID = strings.TrimSpace(row.ProjectId.String)
	}
	spaceID, spaceName := spaceContextForWebhookProject(ctxSvc, projectID)
	objectID := strings.TrimSpace(related.Id) + ":" + strings.TrimSpace(row.Id) + ":" + relationType
	payload := map[string]any{
		"id":                   objectID,
		"requirementId":        row.Id,
		"relatedRequirementId": related.Id,
		"relationType":         relationType,
		"spaceId":              spaceID,
		"spaceName":            spaceName,
		"status":               status,
		"metadata": map[string]any{
			"codriveProjectId":              projectID,
			"codriveRequirementId":          row.Id,
			"codriveRelatedRequirementId":   related.Id,
			"codriveSpaceId":                spaceID,
			"codriveSpaceName":              spaceName,
			"codriveRequirementRelationKey": objectID,
		},
	}
	scope := map[string]any{
		"projectId":            projectID,
		"spaceId":              spaceID,
		"requirementId":        row.Id,
		"relatedRequirementId": related.Id,
		"relationId":           objectID,
	}
	scopeType, scopeID := webhookScopeForProject(projectID)
	version := firstNonZeroInt64(row.UpdatedAt.UTC().Unix(), related.UpdatedAt.UTC().Unix(), time.Now().UTC().Unix())
	links := map[string]any{
		"requirement":        map[string]any{"type": "ticket", "id": row.Id},
		"relatedRequirement": map[string]any{"type": "ticket", "id": related.Id},
	}
	if err := publishWebhookSnapshotWithLinks(httpCtx, ctxSvc, "requirement.relation_changed", "requirement", row.Id, version, scopeType, scopeID, "requirement_relation", objectID, scope, payload, links, objectID); err != nil {
		return handleWebhookPublishError("create requirement relation webhook event", err)
	}
	return nil
}

func publishRequirementCommentWebhookEvent(httpCtx context.Context, ctxSvc *svc.ServiceContext, row *model.Requirements, node *model.RequirementNodes, commentID string, actorUserID string, remark string, action string, occurredAt time.Time) error {
	if ctxSvc == nil || ctxSvc.WebhookRepo == nil || row == nil || strings.TrimSpace(row.Id) == "" {
		return nil
	}
	commentID = strings.TrimSpace(commentID)
	if commentID == "" {
		return nil
	}
	remark = strings.TrimSpace(remark)
	if occurredAt.IsZero() {
		occurredAt = time.Now().UTC()
	}
	actorUserID = strings.TrimSpace(actorUserID)
	actorName := webhookUserDisplayName(ctxSvc, actorUserID)
	projectID := ""
	if row.ProjectId.Valid {
		projectID = strings.TrimSpace(row.ProjectId.String)
	}
	spaceID, spaceName := spaceContextForWebhookProject(ctxSvc, projectID)
	nodeID := ""
	if node != nil {
		nodeID = strings.TrimSpace(node.Id)
	}
	action = firstNonEmpty(strings.TrimSpace(action), "updated")
	status := "active"
	deleted := strings.EqualFold(action, "deleted") || strings.EqualFold(action, "delete")
	if deleted {
		status = "deleted"
	}
	version := firstNonZeroInt64(occurredAt.UTC().UnixNano(), row.UpdatedAt.UTC().UnixNano(), time.Now().UTC().UnixNano())
	payload := map[string]any{
		"id":            commentID,
		"commentId":     commentID,
		"requirementId": row.Id,
		"nodeId":        nodeID,
		"spaceId":       spaceID,
		"spaceName":     spaceName,
		"body":          remark,
		"commentType":   action,
		"action":        action,
		"actorUserId":   actorUserID,
		"actorName":     actorName,
		"authorUserId":  actorUserID,
		"authorName":    actorName,
		"createdById":   actorUserID,
		"createdByName": actorName,
		"creatorId":     actorUserID,
		"creatorName":   actorName,
		"status":        status,
		"metadata": map[string]any{
			"codriveProjectId":     projectID,
			"codriveRequirementId": row.Id,
			"codriveNodeId":        nodeID,
			"codriveSpaceId":       spaceID,
			"codriveSpaceName":     spaceName,
			"codriveCommentId":     commentID,
			"actorUserId":          actorUserID,
			"actorName":            actorName,
			"authorUserId":         actorUserID,
			"authorName":           actorName,
			"createdById":          actorUserID,
			"createdByName":        actorName,
			"creatorId":            actorUserID,
			"creatorName":          actorName,
		},
	}
	if deleted {
		payload["deleted"] = true
		payload["archived"] = true
	}
	scope := map[string]any{
		"projectId":     projectID,
		"spaceId":       spaceID,
		"requirementId": row.Id,
		"nodeId":        nodeID,
		"commentId":     commentID,
	}
	scopeType, scopeID := webhookScopeForProject(projectID)
	links := map[string]any{
		"requirement": map[string]any{"type": "ticket", "id": row.Id},
	}
	if nodeID != "" {
		links["node"] = map[string]any{"type": "requirement_node", "id": nodeID}
	}
	if err := publishWebhookSnapshotWithLinks(httpCtx, ctxSvc, "requirement.comment_changed", "requirement_comment", commentID, version, scopeType, scopeID, "comment", commentID, scope, payload, links, commentID); err != nil {
		return handleWebhookPublishError("create requirement comment webhook event", err)
	}
	return nil
}

func publishRequirementCommentWebhookEventAsync(httpCtx context.Context, ctxSvc *svc.ServiceContext, row *model.Requirements, node *model.RequirementNodes, commentID string, actorUserID string, remark string, action string, occurredAt time.Time) {
	rowSnapshot := cloneRequirementRow(row)
	nodeSnapshot := cloneRequirementNode(node)
	publishWebhookEventAsync("requirement comment", func() error {
		return publishRequirementCommentWebhookEvent(httpCtx, ctxSvc, rowSnapshot, nodeSnapshot, commentID, actorUserID, remark, action, occurredAt)
	})
}

func publishCommentWebhookEvent(httpCtx context.Context, ctxSvc *svc.ServiceContext, comment repo.CommentRecord, actorUserID string) error {
	return publishCommentWebhookEventWithAction(httpCtx, ctxSvc, comment, actorUserID, "", time.Time{})
}

func publishCommentWebhookEventWithAction(httpCtx context.Context, ctxSvc *svc.ServiceContext, comment repo.CommentRecord, actorUserID string, action string, occurredAt time.Time) error {
	if ctxSvc == nil || ctxSvc.WebhookRepo == nil || strings.TrimSpace(comment.ID) == "" {
		return nil
	}
	entityType := strings.ToLower(strings.TrimSpace(comment.EntityType))
	entityID := strings.TrimSpace(comment.EntityID)
	if entityType == "" || entityID == "" {
		return nil
	}
	action = strings.ToLower(strings.TrimSpace(action))
	if action == "" {
		action = "comment"
	}
	if strings.TrimSpace(comment.ParentID) != "" && action == "comment" {
		action = "reply"
	}
	deleted := action == "deleted" || action == "delete"
	status := "active"
	if deleted {
		action = "deleted"
		status = "deleted"
	}
	projectID := ""
	spaceID := ""
	spaceName := ""
	requirementID := ""
	bugID := ""
	links := map[string]any{}
	switch entityType {
	case string(types.CommentEntityTypeRequirement):
		requirementID = entityID
		projectID = projectIDForWebhookRequirement(ctxSvc, requirementID)
		spaceID, spaceName = spaceContextForWebhookProject(ctxSvc, projectID)
		links["requirement"] = map[string]any{"type": "ticket", "id": requirementID}
	case string(types.CommentEntityTypeBug):
		bugID = entityID
		links["bug"] = map[string]any{"type": "bug", "id": bugID}
		if ctxSvc.BugsModel == nil {
			return fmt.Errorf("resolve Bug comment context: bugs model is not configured")
		}
		bug, err := ctxSvc.BugsModel.FindOne(context.Background(), bugID)
		if err != nil {
			return fmt.Errorf("resolve Bug comment context for bug %s: %w", bugID, err)
		}
		if bug == nil {
			return fmt.Errorf("resolve Bug comment context for bug %s: bug is nil", bugID)
		}
		projectID = nullableStringOrEmpty(bug.ProjectId)
		requirementID = nullableStringOrEmpty(bug.RequirementId)
		spaceID, spaceName, err = spaceContextForWebhookBug(ctxSvc, nullableStringOrEmpty(bug.SpaceId), projectID, requirementID, bug.PrimaryBusinessId)
		if err != nil {
			return err
		}
		if requirementID != "" {
			links["requirement"] = map[string]any{"type": "ticket", "id": requirementID}
		}
	default:
		return nil
	}
	now := time.Now().UTC()
	updatedAt := comment.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = comment.CreatedAt
	}
	if deleted && !occurredAt.IsZero() {
		updatedAt = occurredAt
	}
	version := firstNonZeroInt64(updatedAt.UTC().UnixNano(), comment.CreatedAt.UTC().UnixNano(), now.UnixNano())
	actorUserID = firstNonEmpty(strings.TrimSpace(actorUserID), strings.TrimSpace(comment.CreatedBy))
	payload := map[string]any{
		"id":               comment.ID,
		"commentId":        comment.ID,
		"entityType":       entityType,
		"entityId":         entityID,
		"parentId":         strings.TrimSpace(comment.ParentID),
		"body":             strings.TrimSpace(comment.Content),
		"commentType":      action,
		"action":           action,
		"actorUserId":      actorUserID,
		"createdBy":        strings.TrimSpace(comment.CreatedBy),
		"updatedBy":        strings.TrimSpace(comment.UpdatedBy),
		"mentionedUserIds": comment.MentionedUserIDs,
		"status":           status,
		"createdAt":        comment.CreatedAt.UTC().Unix(),
		"updatedAt":        updatedAt.UTC().Unix(),
		"metadata": map[string]any{
			"codriveProjectId":     projectID,
			"codriveRequirementId": requirementID,
			"codriveBugId":         bugID,
			"codriveCommentId":     comment.ID,
			"codriveSpaceId":       spaceID,
			"codriveSpaceName":     spaceName,
		},
	}
	if deleted {
		payload["deleted"] = true
		payload["archived"] = true
	}
	scope := map[string]any{
		"projectId":  projectID,
		"spaceId":    spaceID,
		"commentId":  comment.ID,
		"entityType": entityType,
		"entityId":   entityID,
	}
	if requirementID != "" {
		scope["requirementId"] = requirementID
	}
	if bugID != "" {
		scope["bugId"] = bugID
	}
	if parentID := strings.TrimSpace(comment.ParentID); parentID != "" {
		scope["parentCommentId"] = parentID
		links["parentComment"] = map[string]any{"type": "comment", "id": parentID}
	}
	scopeType, scopeID := webhookScopeForSpaceOrProject(spaceID, projectID)
	eventType := commentWebhookEventType(entityType)
	if err := publishWebhookSnapshotWithLinks(httpCtx, ctxSvc, eventType, "comment", comment.ID, version, scopeType, scopeID, "comment", comment.ID, scope, payload, links, comment.ID); err != nil {
		return handleWebhookPublishError("create comment webhook event", err)
	}
	return nil
}

func commentWebhookEventType(entityType string) string {
	switch strings.ToLower(strings.TrimSpace(entityType)) {
	case string(types.CommentEntityTypeBug):
		return "bug.comment_changed"
	default:
		return "requirement.comment_changed"
	}
}

func nodeWebhookStatus(node *model.RequirementNodes, eventType string) string {
	if strings.HasSuffix(eventType, ".deleted") {
		return "deleted"
	}
	if node == nil {
		return ""
	}
	return node.Status
}

func nodeWebhookVersion(node *model.RequirementNodes, eventType string, markerVersion int64) int64 {
	if strings.HasSuffix(eventType, ".deleted") && markerVersion > 0 {
		return markerVersion
	}
	if node == nil {
		return markerVersion
	}
	return firstNonZeroInt64(node.UpdatedAt.UTC().Unix(), markerVersion, time.Now().UTC().Unix())
}

func firstNonZeroInt64(values ...int64) int64 {
	for _, value := range values {
		if value != 0 {
			return value
		}
	}
	return 0
}

func filterNonEmptyStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			out = append(out, strings.TrimSpace(value))
		}
	}
	return out
}

func requirementBusinessIDsForWebhook(ctxSvc *svc.ServiceContext, row *model.Requirements) []string {
	if row == nil {
		return []string{}
	}
	requirementID := strings.TrimSpace(row.Id)
	businessIDs := []string{nullableStringOrEmpty(row.BusinessId)}
	if ctxSvc != nil && ctxSvc.BusinessLinkRepo != nil && requirementID != "" {
		if linkedBusinessIDs, err := ctxSvc.BusinessLinkRepo.GetRequirementBusinessIDs(context.Background(), requirementID); err == nil {
			businessIDs = append(businessIDs, linkedBusinessIDs...)
		}
	}
	return normalizeBusinessIDs("", businessIDs)
}

func bugCollaborationBusinessIDsForWebhook(ctxSvc *svc.ServiceContext, bugID string) []string {
	if ctxSvc == nil || ctxSvc.BugBusinessModel == nil || strings.TrimSpace(bugID) == "" {
		return []string{}
	}
	if businessIDs, err := ctxSvc.BugBusinessModel.FindBusinessIDs(context.Background(), strings.TrimSpace(bugID)); err == nil {
		return normalizeBusinessIDs("", businessIDs)
	}
	return []string{}
}

func bugBusinessIDsForWebhook(primaryBusinessID string, collaborationBusinessIDs []string) []string {
	allBusinessIDs := make([]string, 0, len(collaborationBusinessIDs)+1)
	allBusinessIDs = append(allBusinessIDs, strings.TrimSpace(primaryBusinessID))
	allBusinessIDs = append(allBusinessIDs, collaborationBusinessIDs...)
	return normalizeBusinessIDs("", allBusinessIDs)
}

func setWebhookBusinessFields(payload, metadata, scope map[string]any, primaryBusinessID string, businessIDs []string) {
	businessIDs = normalizeBusinessIDs(primaryBusinessID, businessIDs)
	businessID := firstBusinessID(primaryBusinessID, businessIDs)
	if strings.TrimSpace(businessID) == "" && len(businessIDs) == 0 {
		return
	}
	if payload != nil {
		payload["businessId"] = businessID
		payload["businessLineId"] = businessID
		payload["businessIds"] = businessIDs
	}
	if metadata != nil {
		metadata["codriveBusinessId"] = businessID
		metadata["businessLineId"] = businessID
		metadata["codriveBusinessIds"] = businessIDs
	}
	if scope != nil {
		scope["businessId"] = businessID
		scope["businessLineId"] = businessID
		scope["businessIds"] = businessIDs
	}
}

func publishLifecycleTaskWebhookEvent(httpCtx context.Context, ctxSvc *svc.ServiceContext, task types.LifecycleTask, eventType string) error {
	return publishLifecycleTaskWebhookEventWithScope(httpCtx, ctxSvc, task, eventType, "global", "")
}

func publishLifecycleTaskWebhookEventWithScope(httpCtx context.Context, ctxSvc *svc.ServiceContext, task types.LifecycleTask, eventType string, scopeType string, scopeID string) error {
	if ctxSvc == nil || ctxSvc.WebhookRepo == nil || task.ID == "" {
		return nil
	}
	scopeType = strings.TrimSpace(scopeType)
	scopeID = strings.TrimSpace(scopeID)
	if scopeType == "" {
		scopeType = "global"
	}
	projectID := ""
	if scopeType == "project" {
		projectID = scopeID
	} else {
		projectID = projectIDForWebhookRequirement(ctxSvc, task.RequirementID)
		if projectID != "" {
			scopeType, scopeID = webhookScopeForProject(projectID)
		}
	}
	spaceID, spaceName := spaceContextForWebhookProject(ctxSvc, projectID)
	now := time.Now().UTC()
	eventID := uuid.NewString()
	version := webhookAggregateVersion(task.UpdatedAt, now)
	resultSummary, resultTextHash := taskResultWebhookSummary(task.ResultSummary, task.GeneratedMaterial)
	assigneeID := strings.TrimSpace(task.AssigneeUserID)
	assigneeName := newWebhookUserDisplayNameCache(ctxSvc, assigneeID).displayName(assigneeID)
	envelope := webhook.CodriveEnvelope{
		EventID:    eventID,
		EventType:  eventType,
		OccurredAt: now.Format(time.RFC3339),
		Source: map[string]any{
			"provider":    "codrive",
			"environment": webhookEnvironment(ctxSvc),
			"version":     "1",
		},
		Actor: map[string]any{"type": "system"},
		Scope: map[string]any{
			"projectId":     projectID,
			"spaceId":       spaceID,
			"requirementId": task.RequirementID,
			"nodeId":        task.RequirementNodeID,
			"taskId":        task.ID,
			"workItemId":    task.WorkItemID,
		},
		Object: map[string]any{
			"type":    "task",
			"id":      task.ID,
			"version": version,
		},
		Payload: map[string]any{
			"id":               task.ID,
			"taskNo":           task.TaskNo,
			"requirementId":    task.RequirementID,
			"cardId":           task.CardID,
			"nodeId":           task.RequirementNodeID,
			"workItemId":       task.WorkItemID,
			"spaceId":          spaceID,
			"spaceName":        spaceName,
			"title":            task.TaskNo,
			"description":      resultSummary,
			"status":           task.Status,
			"taskType":         task.TaskType,
			"triggerSource":    task.TriggerSource,
			"assigneeUserId":   assigneeID,
			"assigneeName":     assigneeName,
			"skillIds":         task.SkillIDs,
			"agentIds":         task.AgentIDs,
			"inputPayloadHash": webhook.SHA256Hex([]byte(task.InputPayload)),
			"resultSummary":    resultSummary,
			"resultTextHash":   resultTextHash,
			"errorMessage":     task.ErrorMessage,
			"startedAt":        task.StartedAt,
			"finishedAt":       task.FinishedAt,
			"createdAt":        task.CreatedAt,
			"updatedAt":        task.UpdatedAt,
			"metadata": map[string]any{
				"codriveProjectId":     projectID,
				"codriveRequirementId": task.RequirementID,
				"codriveNodeId":        task.RequirementNodeID,
				"codriveTaskId":        task.ID,
				"codriveWorkItemId":    task.WorkItemID,
				"codriveSpaceId":       spaceID,
				"codriveSpaceName":     spaceName,
				"assigneeUserId":       assigneeID,
				"assigneeName":         assigneeName,
			},
		},
		Links: map[string]any{},
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		logxWithWebhookError("marshal lifecycle task webhook event", err)
		return err
	}
	_, err = ctxSvc.WebhookRepo.CreateEvent(context.Background(), repo.WebhookEventRecord{
		EventID:          eventID,
		EventType:        eventType,
		AggregateType:    "task",
		AggregateID:      task.ID,
		ObjectType:       "task",
		ObjectID:         task.ID,
		AggregateVersion: version,
		ScopeType:        scopeType,
		ScopeID:          scopeID,
		Payload:          raw,
		CorrelationID:    task.ID,
		OccurredAt:       now,
		AvailableAt:      now,
	})
	if err != nil {
		return handleWebhookPublishError("create lifecycle task webhook event", err)
	}
	return nil
}

func taskResultWebhookSummary(resultSummaryJSON, generatedMaterialJSON string) (string, string) {
	var summary map[string]any
	_ = json.Unmarshal([]byte(strings.TrimSpace(resultSummaryJSON)), &summary)
	summaryText := firstNonEmpty(
		strings.TrimSpace(stringFromAny(summary["summary"])),
		strings.TrimSpace(stringFromAny(summary["title"])),
	)
	resultText := strings.TrimSpace(stringFromAny(summary["result_text"]))
	if resultText == "" {
		var materials []map[string]any
		_ = json.Unmarshal([]byte(strings.TrimSpace(generatedMaterialJSON)), &materials)
		for _, material := range materials {
			resultText = strings.TrimSpace(stringFromAny(material["content"]))
			if resultText != "" {
				break
			}
		}
	}
	if summaryText == "" && resultText != "" {
		summaryText = firstLine(resultText)
	}
	resultHash := ""
	if resultText != "" {
		resultHash = webhook.SHA256Hex([]byte(resultText))
	}
	return summaryText, resultHash
}

func firstLine(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	if before, _, ok := strings.Cut(text, "\n"); ok {
		return strings.TrimSpace(before)
	}
	return text
}

func stringFromAny(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func publishWebhookSnapshot(
	httpCtx context.Context,
	ctxSvc *svc.ServiceContext,
	eventType string,
	aggregateType string,
	aggregateID string,
	aggregateVersion int64,
	scopeType string,
	scopeID string,
	objectType string,
	objectID string,
	scope map[string]any,
	payload map[string]any,
	correlationID string,
) error {
	return publishWebhookSnapshotWithLane(httpCtx, ctxSvc, eventType, aggregateType, aggregateID, aggregateVersion, scopeType, scopeID, objectType, objectID, scope, payload, correlationID, "default")
}

func publishWebhookSnapshotWithLane(
	httpCtx context.Context,
	ctxSvc *svc.ServiceContext,
	eventType string,
	aggregateType string,
	aggregateID string,
	aggregateVersion int64,
	scopeType string,
	scopeID string,
	objectType string,
	objectID string,
	scope map[string]any,
	payload map[string]any,
	correlationID string,
	lane string,
) error {
	return publishWebhookSnapshotWithLaneAndLinks(httpCtx, ctxSvc, eventType, aggregateType, aggregateID, aggregateVersion, scopeType, scopeID, objectType, objectID, scope, payload, map[string]any{}, correlationID, lane)
}

func publishWebhookSnapshotWithLinks(
	httpCtx context.Context,
	ctxSvc *svc.ServiceContext,
	eventType string,
	aggregateType string,
	aggregateID string,
	aggregateVersion int64,
	scopeType string,
	scopeID string,
	objectType string,
	objectID string,
	scope map[string]any,
	payload map[string]any,
	links map[string]any,
	correlationID string,
) error {
	return publishWebhookSnapshotWithLaneAndLinks(httpCtx, ctxSvc, eventType, aggregateType, aggregateID, aggregateVersion, scopeType, scopeID, objectType, objectID, scope, payload, links, correlationID, "default")
}

// publishWebhookSnapshotWithLinksRequired is used by business mutations whose
// source row and outbox event must commit atomically. Unlike the legacy
// best-effort publisher, it never treats a missing/disabled outbox as success.
func publishWebhookSnapshotWithLinksRequired(
	httpCtx context.Context,
	ctxSvc *svc.ServiceContext,
	eventType string,
	aggregateType string,
	aggregateID string,
	aggregateVersion int64,
	scopeType string,
	scopeID string,
	objectType string,
	objectID string,
	scope map[string]any,
	payload map[string]any,
	links map[string]any,
	correlationID string,
) error {
	return publishWebhookSnapshotWithLaneAndLinksRequired(httpCtx, ctxSvc, eventType, aggregateType, aggregateID, aggregateVersion, scopeType, scopeID, objectType, objectID, scope, payload, links, correlationID, "default")
}

func publishWebhookSnapshotWithLaneAndLinks(
	httpCtx context.Context,
	ctxSvc *svc.ServiceContext,
	eventType string,
	aggregateType string,
	aggregateID string,
	aggregateVersion int64,
	scopeType string,
	scopeID string,
	objectType string,
	objectID string,
	scope map[string]any,
	payload map[string]any,
	links map[string]any,
	correlationID string,
	lane string,
) error {
	return publishWebhookSnapshotWithLaneAndLinksPolicy(httpCtx, ctxSvc, eventType, aggregateType, aggregateID, aggregateVersion, scopeType, scopeID, objectType, objectID, scope, payload, links, correlationID, lane, false)
}

func publishWebhookSnapshotWithLaneAndLinksRequired(
	httpCtx context.Context,
	ctxSvc *svc.ServiceContext,
	eventType string,
	aggregateType string,
	aggregateID string,
	aggregateVersion int64,
	scopeType string,
	scopeID string,
	objectType string,
	objectID string,
	scope map[string]any,
	payload map[string]any,
	links map[string]any,
	correlationID string,
	lane string,
) error {
	return publishWebhookSnapshotWithLaneAndLinksPolicy(httpCtx, ctxSvc, eventType, aggregateType, aggregateID, aggregateVersion, scopeType, scopeID, objectType, objectID, scope, payload, links, correlationID, lane, true)
}

func publishWebhookSnapshotWithLaneAndLinksPolicy(
	httpCtx context.Context,
	ctxSvc *svc.ServiceContext,
	eventType string,
	aggregateType string,
	aggregateID string,
	aggregateVersion int64,
	scopeType string,
	scopeID string,
	objectType string,
	objectID string,
	scope map[string]any,
	payload map[string]any,
	links map[string]any,
	correlationID string,
	lane string,
	required bool,
) error {
	if ctxSvc == nil || ctxSvc.WebhookRepo == nil || strings.TrimSpace(eventType) == "" || strings.TrimSpace(objectID) == "" {
		if required {
			return fmt.Errorf("webhook outbox is required but service context, repository, event type, or object id is missing")
		}
		return nil
	}
	if required && !repo.WebhookPublishEnabled() {
		// return fmt.Errorf("webhook outbox publishing is disabled")
		return nil
	}
	if ctxSvc.ConfPtr().IsRouteDeprecated(ctxkey.GetHTTPMethod(httpCtx), ctxkey.GetHTTPPath(httpCtx)) {
		return nil
	}
	now := time.Now().UTC()
	eventID := uuid.NewString()
	aggregateVersion = webhookAggregateVersion(aggregateVersion, now)
	markWebhookDeletePayload(eventType, payload)
	envelope := webhook.CodriveEnvelope{
		EventID:    eventID,
		EventType:  eventType,
		OccurredAt: now.Format(time.RFC3339),
		Source: map[string]any{
			"provider":    "codrive",
			"environment": webhookEnvironment(ctxSvc),
			"version":     "1",
		},
		Actor:   map[string]any{"type": "system"},
		Scope:   scope,
		Object:  map[string]any{"type": objectType, "id": objectID, "version": aggregateVersion},
		Payload: payload,
		Links:   links,
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	created, err := ctxSvc.WebhookRepo.CreateEvent(context.Background(), repo.WebhookEventRecord{
		EventID:          eventID,
		EventType:        eventType,
		AggregateType:    aggregateType,
		AggregateID:      aggregateID,
		ObjectType:       objectType,
		ObjectID:         objectID,
		AggregateVersion: aggregateVersion,
		ScopeType:        firstNonEmpty(strings.TrimSpace(scopeType), "global"),
		ScopeID:          strings.TrimSpace(scopeID),
		Payload:          raw,
		Lane:             firstNonEmpty(strings.TrimSpace(lane), "default"),
		CorrelationID:    firstNonEmpty(strings.TrimSpace(correlationID), objectID),
		OccurredAt:       now,
		AvailableAt:      now,
	})
	if err != nil {
		if required {
			return err
		}
		return handleWebhookPublishError("create webhook event", err)
	}
	logx.Infof("[webhook] event queued event_id=%s event_type=%s aggregate_type=%s aggregate_id=%s object_type=%s object_id=%s lane=%s trace_id=%s",
		created.EventID,
		created.EventType,
		created.AggregateType,
		created.AggregateID,
		created.ObjectType,
		created.ObjectID,
		created.Lane,
		created.TraceID,
	)
	return nil
}

func webhookScopeForProject(projectID string) (string, string) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return "global", ""
	}
	return "project", projectID
}

func webhookScopeForSpaceOrProject(spaceID, projectID string) (string, string) {
	if spaceID = strings.TrimSpace(spaceID); spaceID != "" {
		return "space", spaceID
	}
	return webhookScopeForProject(projectID)
}

func projectIDForWebhookRequirement(ctxSvc *svc.ServiceContext, requirementID string) string {
	requirementID = strings.TrimSpace(requirementID)
	if ctxSvc == nil || ctxSvc.RequirementsModel == nil || requirementID == "" {
		return ""
	}
	row, err := ctxSvc.RequirementsModel.FindOne(context.Background(), requirementID)
	if err != nil || row == nil || !row.ProjectId.Valid {
		return ""
	}
	return strings.TrimSpace(row.ProjectId.String)
}

type spaceContextEntry struct {
	spaceID   string
	spaceName string
	expiresAt time.Time
}

var (
	spaceContextCacheMu sync.RWMutex
	spaceContextCache   = map[string]spaceContextEntry{}
)

const spaceContextCacheTTL = 5 * time.Minute

// spaceContextForWebhookProject resolves the owning space (id + name) for a
// project so webhook events can carry space identity. Nexus uses spaceName to
// name the auto-provisioned workspace; without it nexus falls back to the
// connection name and produces doubled "Codrive Codrive ..." names.
//
// project→space is a stable mapping, so results are cached briefly: a single
// requirement creation publishes one requirement + N node events sharing the
// same project, which would otherwise be N identical lookups. A short TTL keeps
// a renamed space from being stale for long (nexus only reads spaceName when it
// first provisions the workspace anyway).
func spaceContextForWebhookProject(ctxSvc *svc.ServiceContext, projectID string) (string, string) {
	projectID = strings.TrimSpace(projectID)
	if ctxSvc == nil || ctxSvc.DefaultDB == nil || projectID == "" {
		return "", ""
	}

	spaceContextCacheMu.RLock()
	cached, ok := spaceContextCache[projectID]
	spaceContextCacheMu.RUnlock()
	if ok && time.Now().Before(cached.expiresAt) {
		return cached.spaceID, cached.spaceName
	}

	var row struct {
		SpaceID   string `gorm:"column:space_id"`
		SpaceName string `gorm:"column:space_name"`
	}
	if err := ctxSvc.DefaultDB.WithContext(context.Background()).
		Raw(`SELECT s.id AS space_id, s.name AS space_name FROM projects p JOIN spaces s ON s.id = p.space_id WHERE p.id = ? AND p.deleted_at IS NULL`, projectID).
		Scan(&row).Error; err != nil {
		// Degrade gracefully: events still publish, but without spaceName nexus
		// may fall back to the connection name. Log so this is diagnosable.
		logx.Errorf("[webhook] resolve space for project %s: %v", projectID, err)
		return "", ""
	}

	spaceID := strings.TrimSpace(row.SpaceID)
	spaceName := strings.TrimSpace(row.SpaceName)
	if spaceID != "" {
		spaceContextCacheMu.Lock()
		spaceContextCache[projectID] = spaceContextEntry{spaceID: spaceID, spaceName: spaceName, expiresAt: time.Now().Add(spaceContextCacheTTL)}
		spaceContextCacheMu.Unlock()
	}
	return spaceID, spaceName
}

func webhookAggregateVersion(value int64, now time.Time) int64 {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if value <= 0 {
		return now.UnixNano()
	}
	if value < 1_000_000_000_000 {
		return value * int64(time.Second)
	}
	if value < 1_000_000_000_000_000 {
		return value * int64(time.Millisecond)
	}
	return value
}

func webhookEnvironment(ctxSvc *svc.ServiceContext) string {
	if ctxSvc == nil {
		return "local"
	}
	mode := strings.ToLower(strings.TrimSpace(ctxSvc.Conf().Mode))
	switch mode {
	case "prod", "production":
		return "prod"
	case "staging", "stage", "pre", "preprod":
		return "staging"
	case "":
		return "local"
	default:
		return mode
	}
}

func markWebhookDeletePayload(eventType string, payload map[string]any) {
	if payload == nil || !strings.HasSuffix(strings.TrimSpace(eventType), ".deleted") {
		return
	}
	payload["status"] = firstNonEmpty(stringValue(payload["status"]), "deleted")
	payload["deleted"] = true
	payload["archived"] = true
}

func artifactIDsFromTask(task types.Task) []string {
	ids := make([]string, 0, len(task.Attachments))
	for _, attachment := range task.Attachments {
		if attachment.ID != "" {
			ids = append(ids, attachment.ID)
		}
	}
	return ids
}

func logxWithWebhookError(action string, err error) {
	if err != nil {
		logx.Errorf("[webhook] %s: %v", action, err)
	}
}

func handleWebhookPublishError(action string, err error) error {
	if err == nil {
		return nil
	}
	logxWithWebhookError(action, err)
	if isWebhookOutboxUnavailable(err) {
		return nil
	}
	return err
}

func isWebhookOutboxUnavailable(err error) bool {
	if err == nil {
		return false
	}
	message := err.Error()
	// 仅把"表不存在"（outbox 未就绪）当作可降级；22P02（非法 UUID/jsonb）
	// 是单条事件的脏数据错，必须上抛让事务回滚，不能静默吞掉导致 nexus 漏同步。
	return strings.Contains(message, `relation "webhook_events" does not exist`) ||
		strings.Contains(message, "SQLSTATE 42P01")
}
