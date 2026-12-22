package webhook

import (
	"encoding/json"
	"testing"
)

func TestTransformNexusPresetRequirement(t *testing.T) {
	envelope := BuildTestEnvelope("event-1", "requirement.updated", "req-1")
	envelope.Scope["projectId"] = "project-1"
	envelope.Scope["requirementId"] = "req-1"
	envelope.Object["version"] = 12
	envelope.Payload["title"] = "需求标题"
	envelope.Payload["status"] = "DOING"
	envelope.Payload["ownerUserId"] = "owner-1"
	envelope.Payload["ownerName"] = "负责人"
	envelope.Payload["members"] = []any{map[string]any{"userId": "user-1"}}
	envelope.Payload["cards"] = map[string]any{"P1": map[string]any{"status": "done"}}
	envelope.Payload["phases"] = []any{map[string]any{"code": "phase-1"}}
	envelope.Payload["snapshot"] = map[string]any{
		"id":        "req-1",
		"title":     "需求标题",
		"creatorId": "creator-1",
		"cards":     map[string]any{"P1": map[string]any{"status": "done"}},
	}

	body, err := TransformNexusPreset(envelope, map[string]any{
		"workspaceId":  "workspace-1",
		"connectionId": "conn-1",
	})
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	if body["provider"] != "Codrive" || body["externalId"] != "req-1" {
		t.Fatalf("unexpected body: %#v", body)
	}
	if body["workspaceId"] != nil || body["connectionId"] != nil {
		t.Fatalf("nexus internal ids should not be included: %#v", body)
	}
	if body["externalType"] != "requirement" || body["eventType"] != "requirement.updated" || body["sourceVersion"] != 12 {
		t.Fatalf("unexpected mapping: %#v", body)
	}
	if body["providerEventType"] != "requirement.updated" || body["nexusEventType"] != "ticket.updated" {
		t.Fatalf("unexpected event projection: %#v", body)
	}
	if body["objectType"] != "ticket" || body["providerObjectType"] != "requirement" || body["operation"] != "upsert" || body["action"] != "updated" {
		t.Fatalf("unexpected object projection: %#v", body)
	}
	obj := body["object"].(map[string]any)
	if obj["id"] != "req-1" || obj["status"] != "InProgress" || obj["title"] != "需求标题" || obj["ownerName"] != "负责人" {
		t.Fatalf("unexpected object: %#v", obj)
	}
	metadata := obj["metadata"].(map[string]any)
	if metadata["codriveProjectId"] != "project-1" || metadata["codriveRequirementId"] != "req-1" {
		t.Fatalf("unexpected metadata: %#v", metadata)
	}
	if obj["ticketKind"] != "Requirement" {
		t.Fatalf("ticketKind = %q", obj["ticketKind"])
	}
	if _, ok := obj["members"].([]any); !ok {
		t.Fatalf("members not preserved: %#v", obj)
	}
	if _, ok := obj["cards"].(map[string]any); !ok {
		t.Fatalf("cards not preserved: %#v", obj)
	}
	if _, ok := obj["phases"].([]any); !ok {
		t.Fatalf("phases not preserved: %#v", obj)
	}
	if metadata["ticketKind"] != "Requirement" {
		t.Fatalf("metadata ticketKind = %q", metadata["ticketKind"])
	}
	snapshot, ok := metadata["codriveSnapshot"].(map[string]any)
	if !ok || snapshot["creatorId"] != "creator-1" {
		t.Fatalf("snapshot not preserved: %#v", metadata["codriveSnapshot"])
	}
	relations := body["relations"].([]any)
	if len(relations) != 1 {
		t.Fatalf("relations = %#v", relations)
	}
	relation := relations[0].(map[string]any)
	if relation["type"] != "belongs_to" || relation["targetType"] != "project" || relation["targetId"] != "project-1" {
		t.Fatalf("unexpected relation: %#v", relation)
	}
}

func TestTransformNexusPresetCreatedRequirementProjectsTicketCreate(t *testing.T) {
	envelope := BuildTestEnvelope("event-create", "requirement.created", "req-1")
	envelope.Scope["projectId"] = "project-1"
	envelope.Scope["requirementId"] = "req-1"
	envelope.Payload["title"] = "新需求"

	body, err := TransformNexusPreset(envelope, map[string]any{"workspaceId": "workspace-1", "externalBaseUrl": "https://codrive.example"})
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	if body["eventType"] != "requirement.created" || body["providerEventType"] != "requirement.created" {
		t.Fatalf("raw event type should be preserved: %#v", body)
	}
	if body["nexusEventType"] != "ticket.created" || body["objectType"] != "ticket" {
		t.Fatalf("created requirement should project to ticket.created: %#v", body)
	}
	if body["externalType"] != "requirement" || body["providerObjectType"] != "requirement" || body["operation"] != "upsert" || body["action"] != "created" {
		t.Fatalf("unexpected created requirement mapping: %#v", body)
	}
	obj := body["object"].(map[string]any)
	if obj["ticketKind"] != "Requirement" || obj["title"] != "新需求" {
		t.Fatalf("unexpected created requirement object: %#v", obj)
	}
}

func TestTransformNexusPresetChildDoesNotPromoteRoutingProject(t *testing.T) {
	envelope := BuildTestEnvelope("event-node", "node.updated", "node-1")
	envelope.Scope["projectId"] = "parent-project"
	envelope.Scope["spaceId"] = "space-1"
	envelope.Payload["projectId"] = "parent-project"
	envelope.Payload["projectName"] = "Parent project"

	body, err := TransformNexusPreset(envelope, nil)
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	object := body["object"].(map[string]any)
	if _, ok := object["projectId"]; ok {
		t.Fatalf("child object inherited projectId: %#v", object)
	}
	metadata := object["metadata"].(map[string]any)
	if _, ok := metadata["codriveProjectId"]; ok {
		t.Fatalf("child metadata inherited codriveProjectId: %#v", metadata)
	}
	if object["spaceId"] != "space-1" || object["externalWorkspaceId"] != "space-1" || metadata["codriveSpaceId"] != "space-1" {
		t.Fatalf("child object must retain Space routing context: %#v", object)
	}
}

func TestTransformNexusPresetChildReadsSpaceAndParentsFromPayloadMetadata(t *testing.T) {
	envelope := BuildTestEnvelope("event-work-item-metadata", "work_item.created", "work-item-metadata")
	delete(envelope.Scope, "projectId")
	envelope.Payload["metadata"] = map[string]any{
		"codriveSpaceId":       "space-1",
		"codriveRequirementId": "requirement-1",
		"codriveNodeId":        "node-1",
	}

	body, err := TransformNexusPreset(envelope, nil)
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	object := body["object"].(map[string]any)
	metadata := object["metadata"].(map[string]any)
	if object["spaceId"] != "space-1" || object["externalWorkspaceId"] != "space-1" || metadata["codriveSpaceId"] != "space-1" {
		t.Fatalf("child object must retain metadata Space: %#v", object)
	}
	relations := body["relations"].([]any)
	if len(relations) != 2 {
		t.Fatalf("relations = %#v", relations)
	}
}

func TestTransformNexusPresetPreservesNexusWikiID(t *testing.T) {
	envelope := BuildTestEnvelope("event-wiki", "project.created", "project-1")
	envelope.Object["type"] = "project"
	envelope.Scope["projectId"] = "project-1"
	envelope.Payload["wikiId"] = "wiki-1"
	envelope.Payload["nexusWikiId"] = "wiki-1"
	envelope.Payload["metadata"] = map[string]any{
		"codriveProjectId": "project-1",
		"wikiId":           "wiki-1",
		"nexusWikiId":      "wiki-1",
	}

	body, err := TransformNexusPreset(envelope, map[string]any{"externalBaseUrl": "https://codrive.example"})
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	obj := body["object"].(map[string]any)
	if obj["wikiId"] != "wiki-1" || obj["nexusWikiId"] != "wiki-1" {
		t.Fatalf("wiki id not preserved on object: %#v", obj)
	}
	metadata := obj["metadata"].(map[string]any)
	if metadata["wikiId"] != "wiki-1" || metadata["nexusWikiId"] != "wiki-1" {
		t.Fatalf("wiki id not preserved in metadata: %#v", metadata)
	}
}

func TestTransformNexusPresetProjectPreservesLifecycleFields(t *testing.T) {
	envelope := BuildTestEnvelope("event-project", "project.created", "project-1")
	envelope.Object["type"] = "project"
	envelope.Object["version"] = 3
	envelope.Scope["projectId"] = "project-1"
	envelope.Scope["spaceId"] = "space-1"
	envelope.Payload["name"] = "Benchmark"
	envelope.Payload["title"] = "Benchmark"
	envelope.Payload["projectNo"] = "PRJ-2026-001"
	envelope.Payload["projectCode"] = "BENCH"
	envelope.Payload["projectSource"] = "strategy"
	envelope.Payload["fiscalQuarter"] = "2026Q3"
	envelope.Payload["background"] = "benchmark background"
	envelope.Payload["includeScope"] = "include payment"
	envelope.Payload["excludeScope"] = "exclude BI"
	envelope.Payload["businessGoal"] = "grow revenue"
	envelope.Payload["positioning"] = "platform"
	envelope.Payload["benefitAchievement"] = "benefit target"
	envelope.Payload["leadBusinessId"] = "biz-lead"
	envelope.Payload["spaceId"] = "space-1"
	envelope.Payload["spaceName"] = "Main Space"
	envelope.Payload["plannedClosedDate"] = float64(1782864000)
	envelope.Payload["closedDate"] = float64(1785456000)
	envelope.Payload["projectClosed"] = true
	envelope.Payload["knowledgeBaseId"] = "kb-1"
	envelope.Payload["snapshot"] = map[string]any{"id": "project-1", "projectNo": "PRJ-2026-001"}

	body, err := TransformNexusPreset(envelope, map[string]any{"externalBaseUrl": "https://codrive.example"})
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	if body["externalType"] != "project" || body["objectType"] != "project" || body["nexusEventType"] != "project.created" {
		t.Fatalf("unexpected project projection: %#v", body)
	}
	obj := body["object"].(map[string]any)
	for _, key := range []string{
		"projectNo",
		"projectCode",
		"projectSource",
		"fiscalQuarter",
		"background",
		"includeScope",
		"excludeScope",
		"businessGoal",
		"positioning",
		"benefitAchievement",
		"leadBusinessId",
		"spaceName",
		"plannedClosedDate",
		"closedDate",
		"projectClosed",
		"knowledgeBaseId",
		"snapshot",
	} {
		if _, ok := obj[key]; !ok {
			t.Fatalf("project object missing %s: %#v", key, obj)
		}
	}
	metadata := obj["metadata"].(map[string]any)
	if metadata["codriveProjectId"] != "project-1" {
		t.Fatalf("unexpected project metadata: %#v", metadata)
	}
	if snapshot, ok := metadata["codriveSnapshot"].(map[string]any); !ok || snapshot["projectNo"] != "PRJ-2026-001" {
		t.Fatalf("project snapshot not preserved in metadata: %#v", metadata)
	}
}

func TestTransformNexusPresetSpaceMapsWorkspace(t *testing.T) {
	envelope := BuildTestEnvelope("event-space", "space.created", "space-1")
	envelope.Object["type"] = "space"
	envelope.Object["version"] = 2
	delete(envelope.Scope, "projectId")
	envelope.Scope["spaceId"] = "space-1"
	envelope.Payload["id"] = "space-1"
	envelope.Payload["spaceId"] = "space-1"
	envelope.Payload["codriveSpaceId"] = "space-1"
	envelope.Payload["externalWorkspaceId"] = "space-1"
	envelope.Payload["name"] = "Main Space"
	envelope.Payload["title"] = "Main Space"
	envelope.Payload["spaceName"] = "Main Space"
	envelope.Payload["description"] = "Primary delivery space"
	envelope.Payload["status"] = "ACTIVE"
	envelope.Payload["spaceAdmins"] = []any{map[string]any{"userId": "admin-1"}}

	body, err := TransformNexusPreset(envelope, map[string]any{"externalBaseUrl": "https://codrive.example"})
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	if body["externalType"] != "workspace" || body["objectType"] != "workspace" || body["providerObjectType"] != "space" {
		t.Fatalf("space should project to workspace: %#v", body)
	}
	if body["nexusEventType"] != "workspace.created" || body["sourceVersion"] != 2 {
		t.Fatalf("unexpected workspace event mapping: %#v", body)
	}
	obj := body["object"].(map[string]any)
	if obj["id"] != "space-1" || obj["spaceId"] != "space-1" || obj["codriveSpaceId"] != "space-1" || obj["externalWorkspaceId"] != "space-1" {
		t.Fatalf("unexpected workspace object ids: %#v", obj)
	}
	if obj["title"] != "Main Space" || obj["description"] != "Primary delivery space" || obj["status"] != "ACTIVE" {
		t.Fatalf("unexpected workspace object text: %#v", obj)
	}
	if _, ok := obj["spaceAdmins"].([]any); !ok {
		t.Fatalf("space admins not preserved: %#v", obj)
	}
	metadata := obj["metadata"].(map[string]any)
	if metadata["codriveSpaceId"] != "space-1" {
		t.Fatalf("unexpected workspace metadata: %#v", metadata)
	}
}

func TestTransformNexusPresetBusinessMapsDomain(t *testing.T) {
	envelope := BuildTestEnvelope("event-business", "business.created", "business-1")
	envelope.Object["type"] = "business"
	envelope.Object["version"] = 3
	envelope.Scope = map[string]any{"spaceId": "space-1"}
	envelope.Payload = map[string]any{
		"id":                     "business-1",
		"name":                   "Payments",
		"title":                  "Payments",
		"description":            "Payment domain",
		"status":                 "ACTIVE",
		"businessId":             "business-1",
		"domainExternalId":       "business-1",
		"externalWorkspaceId":    "space-1",
		"parentExternalId":       "parent-1",
		"parentDomainExternalId": "parent-1",
	}

	body, err := TransformNexusPreset(envelope, map[string]any{"externalBaseUrl": "https://codrive.example"})
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	if body["externalType"] != "domain" || body["objectType"] != "domain" || body["providerObjectType"] != "business" {
		t.Fatalf("business should project to domain: %#v", body)
	}
	if body["nexusEventType"] != "domain.created" || body["sourceVersion"] != int64(3) && body["sourceVersion"] != 3 {
		t.Fatalf("unexpected domain event mapping: %#v", body)
	}
	envelope.EventType = "business.updated"
	updatedBody, err := TransformNexusPreset(envelope, map[string]any{"externalBaseUrl": "https://codrive.example"})
	if err != nil {
		t.Fatalf("transform business.updated: %v", err)
	}
	if updatedBody["eventType"] != "business.updated" || updatedBody["providerEventType"] != "business.updated" || updatedBody["nexusEventType"] != "domain.updated" {
		t.Fatalf("business update must keep the provider lifecycle event name: %#v", updatedBody)
	}
	obj := body["object"].(map[string]any)
	if obj["id"] != "business-1" || obj["externalWorkspaceId"] != "space-1" || obj["parentExternalId"] != "parent-1" {
		t.Fatalf("unexpected domain object: %#v", obj)
	}
}

func TestMarshalDeliveryBodyRespectsPayloadMode(t *testing.T) {
	envelope := BuildTestEnvelope("event-std", "requirement.updated", "req-1")
	envelope.Scope["projectId"] = "project-1"

	standard, err := MarshalDeliveryBody("custom", envelope, map[string]any{"workspaceId": "workspace-1"}, "standard")
	if err != nil {
		t.Fatalf("marshal standard: %v", err)
	}
	var standardBody map[string]any
	if err := json.Unmarshal(standard, &standardBody); err != nil {
		t.Fatalf("decode standard: %v", err)
	}
	if standardBody["eventId"] != "event-std" || standardBody["provider"] != nil {
		t.Fatalf("standard mode should send Codrive envelope: %#v", standardBody)
	}

	transformed, err := MarshalDeliveryBody("nexus-platform", envelope, map[string]any{"workspaceId": "workspace-1"}, "transformed")
	if err != nil {
		t.Fatalf("marshal transformed: %v", err)
	}
	var transformedBody map[string]any
	if err := json.Unmarshal(transformed, &transformedBody); err != nil {
		t.Fatalf("decode transformed: %v", err)
	}
	if transformedBody["provider"] != "Codrive" || transformedBody["eventId"] != nil {
		t.Fatalf("transformed mode should send Nexus body: %#v", transformedBody)
	}
	if transformedBody["workspaceId"] != nil || transformedBody["connectionId"] != nil {
		t.Fatalf("transformed mode should not send Nexus internal ids: %#v", transformedBody)
	}

	if _, err := MarshalDeliveryBody("nexus-platform", envelope, map[string]any{"workspaceId": "workspace-1"}, "standard"); err == nil {
		t.Fatalf("nexus preset should fail closed unless payload mode is transformed")
	}
	if _, err := MarshalDeliveryBody("custom", envelope, map[string]any{"workspaceId": "workspace-1"}, "transformed"); err == nil {
		t.Fatalf("transformed payload mode should require nexus preset")
	}
}

func TestTransformNexusPresetTaskMapsSubTicket(t *testing.T) {
	envelope := BuildTestEnvelope("event-2", "task.completed", "task-1")
	envelope.Object["type"] = "task"
	envelope.Scope["taskId"] = "task-1"
	envelope.Scope["nodeId"] = "node-1"
	envelope.Payload["generatedMaterial"] = []any{map[string]any{"type": "text", "content": "secret result body"}}
	envelope.Payload["resultTextHash"] = "hash-1"

	body, err := TransformNexusPreset(envelope, map[string]any{"workspaceId": "workspace-1", "externalBaseUrl": "https://codrive.example"})
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	if _, ok := body["payload"]; ok {
		t.Fatalf("transformed Nexus body must not include raw payload: %#v", body)
	}
	if body["externalType"] != "agent_run" {
		t.Fatalf("externalType = %q", body["externalType"])
	}
	if body["objectType"] != "agent_run" || body["nexusEventType"] != "agent_run.completed" || body["operation"] != "complete" {
		t.Fatalf("unexpected task projection: %#v", body)
	}
	obj := body["object"].(map[string]any)
	if obj["ticketKind"] != "Task" {
		t.Fatalf("ticketKind = %q", obj["ticketKind"])
	}
	metadata := obj["metadata"].(map[string]any)
	if metadata["ticketKind"] != "Task" || metadata["codriveTaskId"] != "task-1" || metadata["codriveNodeId"] != "node-1" {
		t.Fatalf("unexpected metadata: %#v", metadata)
	}
	if _, ok := obj["snapshot"]; ok {
		t.Fatalf("Nexus object must not include raw snapshot: %#v", obj)
	}
	if _, ok := obj["generatedMaterial"]; ok {
		t.Fatalf("Nexus object must not include generatedMaterial body: %#v", obj)
	}
	if obj["resultTextHash"] != "hash-1" {
		t.Fatalf("resultTextHash = %q", obj["resultTextHash"])
	}
	relations := body["relations"].([]any)
	if len(relations) != 1 {
		t.Fatalf("relations = %#v", relations)
	}
	relation := relations[0].(map[string]any)
	if relation["type"] != "runs_on" || relation["targetType"] != "requirement_node" || relation["targetId"] != "node-1" {
		t.Fatalf("unexpected task relation: %#v", relation)
	}
}

func TestTransformNexusPresetTaskFallsBackToRequirementParent(t *testing.T) {
	envelope := BuildTestEnvelope("event-5", "task.completed", "task-1")
	envelope.Object["type"] = "task"
	envelope.Scope["taskId"] = "task-1"
	envelope.Scope["requirementId"] = "req-1"

	body, err := TransformNexusPreset(envelope, map[string]any{"workspaceId": "workspace-1"})
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	relations := body["relations"].([]any)
	if len(relations) != 1 {
		t.Fatalf("relations = %#v", relations)
	}
	parentRelation := relations[0].(map[string]any)
	if parentRelation["type"] != "runs_on" || parentRelation["targetType"] != "requirement" || parentRelation["targetId"] != "req-1" {
		t.Fatalf("unexpected task fallback relation: %#v", parentRelation)
	}
}

func TestTransformNexusPresetNodeMapsChildTicket(t *testing.T) {
	envelope := BuildTestEnvelope("event-3", "node.status_changed", "node-1")
	envelope.Object["type"] = "node"
	envelope.Scope["projectId"] = "project-1"
	envelope.Scope["requirementId"] = "req-1"
	envelope.Scope["nodeId"] = "node-1"
	envelope.Payload["title"] = "技术方案"
	envelope.Payload["status"] = "active"

	body, err := TransformNexusPreset(envelope, map[string]any{"workspaceId": "workspace-1"})
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	if body["externalType"] != "requirement_node" {
		t.Fatalf("externalType = %q", body["externalType"])
	}
	obj := body["object"].(map[string]any)
	if obj["status"] != "InProgress" || obj["title"] != "技术方案" {
		t.Fatalf("unexpected object: %#v", obj)
	}
	metadata := obj["metadata"].(map[string]any)
	if obj["ticketKind"] != "RequirementNode" {
		t.Fatalf("ticketKind = %q", obj["ticketKind"])
	}
	if metadata["ticketKind"] != "RequirementNode" || metadata["codriveNodeId"] != "node-1" {
		t.Fatalf("unexpected metadata: %#v", metadata)
	}
	relations := body["relations"].([]any)
	if len(relations) != 1 {
		t.Fatalf("relations = %#v", relations)
	}
	if relations[0].(map[string]any)["type"] != "contained_by" || relations[0].(map[string]any)["targetId"] != "req-1" {
		t.Fatalf("unexpected first relation: %#v", relations[0])
	}
}

func TestTransformNexusPresetArtifactMapsProducedByTask(t *testing.T) {
	envelope := BuildTestEnvelope("event-4", "artifact.created", "artifact-1")
	envelope.Object["type"] = "artifact"
	envelope.Scope["artifactId"] = "artifact-1"
	envelope.Scope["taskId"] = "task-1"
	envelope.Scope["nodeId"] = "node-1"
	envelope.Scope["requirementId"] = "req-1"
	envelope.Payload["title"] = "result.md"
	envelope.Payload["status"] = "success"
	envelope.Payload["downloadUrl"] = "/internal/v1/artifacts/artifact-1/content"
	envelope.Links["artifactUrl"] = "/internal/v1/artifacts/artifact-1/content"

	body, err := TransformNexusPreset(envelope, map[string]any{"workspaceId": "workspace-1", "externalBaseUrl": "https://codrive.example"})
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	if body["externalType"] != "artifact" || body["externalId"] != "artifact-1" {
		t.Fatalf("unexpected artifact mapping: %#v", body)
	}
	provenance := body["provenance"].(map[string]any)
	if provenance["sourceUrl"] != "https://codrive.example/internal/v1/artifacts/artifact-1/content" || provenance["downloadUrl"] != "https://codrive.example/internal/v1/artifacts/artifact-1/content" {
		t.Fatalf("unexpected artifact provenance: %#v", provenance)
	}
	if body["externalBaseUrl"] != "https://codrive.example" || provenance["externalBaseUrl"] != "https://codrive.example" {
		t.Fatalf("external base url should be preserved: body=%#v provenance=%#v", body, provenance)
	}
	obj := body["object"].(map[string]any)
	if obj["id"] != "artifact-1" {
		t.Fatalf("artifact object id should be preserved: %#v", obj)
	}
	metadata := obj["metadata"].(map[string]any)
	if metadata["codriveArtifactId"] != "artifact-1" || metadata["codriveTaskId"] != "task-1" {
		t.Fatalf("unexpected metadata: %#v", metadata)
	}
	relations := body["relations"].([]any)
	if len(relations) != 3 {
		t.Fatalf("relations = %#v", relations)
	}
	if relations[0].(map[string]any)["type"] != "produced_by" || relations[0].(map[string]any)["targetType"] != "agent_run" || relations[0].(map[string]any)["targetId"] != "task-1" {
		t.Fatalf("unexpected produced_by relation: %#v", relations[0])
	}
}

func TestTransformNexusPresetDeletedEventMarksArchive(t *testing.T) {
	envelope := BuildTestEnvelope("event-8", "artifact.deleted", "artifact-1")
	envelope.Object["type"] = "artifact"
	envelope.Payload["status"] = "deleted"

	body, err := TransformNexusPreset(envelope, map[string]any{"workspaceId": "workspace-1"})
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	obj := body["object"].(map[string]any)
	if obj["deleted"] != true || obj["archived"] != true || obj["status"] != "Deleted" {
		t.Fatalf("deleted event should mark archive/delete: %#v", obj)
	}
}

func TestTransformNexusPresetMaterialLinkMapsTicketAndMaterial(t *testing.T) {
	envelope := BuildTestEnvelope("event-6", "requirement.material_link_changed", "link-1")
	envelope.Object["type"] = "requirement"
	envelope.Object["id"] = "link-1"
	envelope.Scope["materialLinkId"] = "link-1"
	envelope.Scope["documentId"] = "doc-1"
	envelope.Scope["requirementId"] = "req-1"
	envelope.Scope["nodeId"] = "node-1"
	envelope.Payload["materialLinkId"] = "link-1"
	envelope.Payload["title"] = "result.md"

	body, err := TransformNexusPreset(envelope, map[string]any{"workspaceId": "workspace-1"})
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	if body["externalType"] != "material_link" || body["externalId"] != "link-1" {
		t.Fatalf("unexpected material link mapping: %#v", body)
	}
	relations := body["relations"].([]any)
	if len(relations) != 3 {
		t.Fatalf("relations = %#v", relations)
	}
	if relations[0].(map[string]any)["type"] != "links_material" || relations[0].(map[string]any)["targetId"] != "doc-1" {
		t.Fatalf("unexpected material relation: %#v", relations[0])
	}
	if relations[1].(map[string]any)["type"] != "links_ticket" || relations[1].(map[string]any)["targetId"] != "req-1" {
		t.Fatalf("unexpected ticket relation: %#v", relations[1])
	}
}

func TestTransformNexusPresetRequirementRelationMapsBothTickets(t *testing.T) {
	envelope := BuildTestEnvelope("event-7", "requirement.relation_changed", "old:req:replaces")
	envelope.Object["type"] = "requirement"
	envelope.Scope["requirementId"] = "req-new"
	envelope.Scope["relatedRequirementId"] = "req-old"
	envelope.Payload["relationId"] = "old:req:replaces"
	envelope.Payload["relationType"] = "replaces"

	body, err := TransformNexusPreset(envelope, map[string]any{"workspaceId": "workspace-1"})
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	if body["externalType"] != "ticket_relation" || body["externalId"] != "old:req:replaces" {
		t.Fatalf("unexpected relation mapping: %#v", body)
	}
	relations := body["relations"].([]any)
	if len(relations) != 2 {
		t.Fatalf("relations = %#v", relations)
	}
	if relations[0].(map[string]any)["type"] != "from" || relations[0].(map[string]any)["targetId"] != "req-new" {
		t.Fatalf("unexpected from relation: %#v", relations[0])
	}
	if relations[1].(map[string]any)["type"] != "to" || relations[1].(map[string]any)["targetId"] != "req-old" {
		t.Fatalf("unexpected to relation: %#v", relations[1])
	}
}

func TestTransformNexusPresetRequirementCommentMapsTicket(t *testing.T) {
	envelope := BuildTestEnvelope("event-9", "requirement.comment_changed", "comment-1")
	envelope.Scope["requirementId"] = "req-1"
	envelope.Payload["commentId"] = "comment-1"
	envelope.Payload["body"] = "PM comment"
	envelope.Payload["action"] = "updated"
	envelope.Payload["actorUserId"] = "user-1"
	envelope.Payload["actorName"] = "EK-MARKET-FE-RDJ"
	envelope.Payload["authorUserId"] = "user-1"
	envelope.Payload["authorName"] = "EK-MARKET-FE-RDJ"
	envelope.Payload["createdById"] = "user-1"
	envelope.Payload["createdByName"] = "EK-MARKET-FE-RDJ"

	body, err := TransformNexusPreset(envelope, map[string]any{"workspaceId": "workspace-1"})
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	if body["externalType"] != "comment" || body["externalId"] != "comment-1" {
		t.Fatalf("unexpected comment mapping: %#v", body)
	}
	if body["nexusEventType"] != "comment.updated" || body["objectType"] != "comment" || body["action"] != "updated" || body["operation"] != "upsert" {
		t.Fatalf("unexpected comment projection: %#v", body)
	}
	object := body["object"].(map[string]any)
	if object["body"] != "PM comment" || object["actorUserId"] != "user-1" || object["authorName"] != "EK-MARKET-FE-RDJ" || object["createdById"] != "user-1" || object["commentId"] != "comment-1" {
		t.Fatalf("comment payload should preserve body and actor: %#v", object)
	}
	relations := body["relations"].([]any)
	if len(relations) != 1 {
		t.Fatalf("relations = %#v", relations)
	}
	if relations[0].(map[string]any)["type"] != "belongs_to" || relations[0].(map[string]any)["targetType"] != "requirement" || relations[0].(map[string]any)["targetId"] != "req-1" {
		t.Fatalf("unexpected comment relation: %#v", relations[0])
	}
}

func TestTransformNexusPresetDeletedRequirementCommentProjectsDelete(t *testing.T) {
	envelope := BuildTestEnvelope("event-comment-delete", "requirement.comment_changed", "comment-1")
	envelope.Scope["requirementId"] = "req-1"
	envelope.Payload["commentId"] = "comment-1"
	envelope.Payload["body"] = "removed comment"
	envelope.Payload["action"] = "deleted"
	envelope.Payload["status"] = "deleted"
	envelope.Payload["deleted"] = true
	envelope.Payload["archived"] = true

	body, err := TransformNexusPreset(envelope, map[string]any{"workspaceId": "workspace-1"})
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	if body["nexusEventType"] != "comment.deleted" || body["action"] != "deleted" || body["operation"] != "delete" {
		t.Fatalf("deleted comment should project delete: %#v", body)
	}
	object := body["object"].(map[string]any)
	if object["deleted"] != true || object["archived"] != true || object["body"] != "removed comment" {
		t.Fatalf("deleted comment object should preserve delete markers and body: %#v", object)
	}
}

func TestTransformNexusPresetBugWithRequirementMapsTicketRelation(t *testing.T) {
	envelope := BuildTestEnvelope("event-bug-1", "bug.created", "bug-1")
	envelope.Object["type"] = "bug"
	envelope.Scope["projectId"] = "project-1"
	envelope.Scope["bugId"] = "bug-1"
	envelope.Scope["requirementId"] = "req-1"
	envelope.Payload["bugNo"] = "BUG-101"
	envelope.Payload["title"] = "登录按钮无响应"
	envelope.Payload["description"] = "点击登录按钮后页面没有反馈"
	envelope.Payload["status"] = "new"
	envelope.Payload["severity"] = "critical"
	envelope.Payload["bugType"] = "functional"
	envelope.Payload["clientType"] = "web"
	envelope.Payload["discoveryMethod"] = "manual"
	envelope.Payload["discoveryPhase"] = "uat"
	envelope.Payload["requirementId"] = "req-1"
	envelope.Payload["discovererId"] = "discoverer-1"
	envelope.Payload["discovererName"] = "发现人"

	body, err := TransformNexusPreset(envelope, map[string]any{"workspaceId": "workspace-1"})
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	if body["externalId"] != "bug-1" || body["externalType"] != "bug" {
		t.Fatalf("unexpected bug mapping: %#v", body)
	}
	if body["objectType"] != "ticket" || body["providerObjectType"] != "bug" || body["nexusEventType"] != "ticket.created" {
		t.Fatalf("bug should project to ticket.created: %#v", body)
	}
	obj := body["object"].(map[string]any)
	if obj["id"] != "bug-1" || obj["ticketKind"] != "Bug" || obj["status"] != "Ready" {
		t.Fatalf("unexpected bug object: %#v", obj)
	}
	for _, key := range []string{"bugNo", "severity", "bugType", "clientType", "discoveryMethod", "discoveryPhase", "requirementId", "discovererId", "discovererName"} {
		if _, ok := obj[key]; !ok {
			t.Fatalf("bug object missing %s: %#v", key, obj)
		}
	}
	metadata := obj["metadata"].(map[string]any)
	if metadata["ticketKind"] != "Bug" || metadata["codriveBugId"] != "bug-1" || metadata["codriveRequirementId"] != "req-1" {
		t.Fatalf("unexpected bug metadata: %#v", metadata)
	}
	relations := body["relations"].([]any)
	if len(relations) != 2 {
		t.Fatalf("relations = %#v", relations)
	}
	if relations[0].(map[string]any)["type"] != "belongs_to" || relations[0].(map[string]any)["targetType"] != "requirement" || relations[0].(map[string]any)["targetId"] != "req-1" {
		t.Fatalf("unexpected requirement relation: %#v", relations[0])
	}
	if relations[1].(map[string]any)["type"] != "belongs_to" || relations[1].(map[string]any)["targetType"] != "project" || relations[1].(map[string]any)["targetId"] != "project-1" {
		t.Fatalf("unexpected project relation: %#v", relations[1])
	}
}

func TestTransformNexusPresetStandaloneBugOnlyBelongsToProject(t *testing.T) {
	envelope := BuildTestEnvelope("event-bug-2", "bug.updated", "bug-standalone")
	envelope.Object["type"] = "bug"
	envelope.Scope["projectId"] = "project-1"
	envelope.Scope["bugId"] = "bug-standalone"
	envelope.Payload["title"] = "独立缺陷"
	envelope.Payload["status"] = "handling"

	body, err := TransformNexusPreset(envelope, map[string]any{"workspaceId": "workspace-1"})
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	if body["nexusEventType"] != "ticket.updated" || body["action"] != "updated" {
		t.Fatalf("unexpected standalone bug projection: %#v", body)
	}
	obj := body["object"].(map[string]any)
	if obj["ticketKind"] != "Bug" || obj["status"] != "InProgress" {
		t.Fatalf("unexpected standalone bug object: %#v", obj)
	}
	relations := body["relations"].([]any)
	if len(relations) != 1 {
		t.Fatalf("relations = %#v", relations)
	}
	if relations[0].(map[string]any)["type"] != "belongs_to" || relations[0].(map[string]any)["targetType"] != "project" || relations[0].(map[string]any)["targetId"] != "project-1" {
		t.Fatalf("unexpected standalone bug relation: %#v", relations[0])
	}
}

func TestTransformNexusPresetBugStatusMapsResolvedToReviewAndClosedToDone(t *testing.T) {
	for _, tc := range []struct {
		status string
		want   string
	}{
		{status: "resolved", want: "InReview"},
		{status: "closed", want: "Done"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			envelope := BuildTestEnvelope("event-bug-status-"+tc.status, "bug.status_changed", "bug-status-"+tc.status)
			envelope.Object["type"] = "bug"
			envelope.Scope["projectId"] = "project-1"
			envelope.Scope["bugId"] = "bug-status-" + tc.status
			envelope.Payload["status"] = tc.status

			body, err := TransformNexusPreset(envelope, map[string]any{"workspaceId": "workspace-1"})
			if err != nil {
				t.Fatalf("transform: %v", err)
			}
			obj := body["object"].(map[string]any)
			if obj["status"] != tc.want {
				t.Fatalf("status = %#v, want %q", obj["status"], tc.want)
			}
		})
	}
}

func TestTransformNexusPresetPreservesPrimaryBusinessID(t *testing.T) {
	for _, tc := range []struct {
		name       string
		eventType  string
		objectType string
		objectID   string
	}{
		{name: "bug", eventType: "bug.created", objectType: "bug", objectID: "bug-1"},
		{name: "bug work item", eventType: "work_item.created", objectType: "work_item", objectID: "wi-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			envelope := BuildTestEnvelope("event-"+tc.objectID, tc.eventType, tc.objectID)
			envelope.Object["type"] = tc.objectType
			envelope.Scope["primaryBusinessId"] = "business-1"
			envelope.Payload["primaryBusinessId"] = "business-1"

			body, err := TransformNexusPreset(envelope, map[string]any{"workspaceId": "workspace-1"})
			if err != nil {
				t.Fatalf("transform: %v", err)
			}
			object := body["object"].(map[string]any)
			if object["primaryBusinessId"] != "business-1" {
				t.Fatalf("primaryBusinessId = %#v, want %q; object = %#v", object["primaryBusinessId"], "business-1", object)
			}
		})
	}
}

func TestTransformNexusPresetBugWorkItemMapsTicketAndBugRelation(t *testing.T) {
	envelope := BuildTestEnvelope("event-work-item-1", "work_item.created", "wi-1")
	envelope.Object["type"] = "work_item"
	envelope.Scope["projectId"] = "project-1"
	envelope.Scope["requirementId"] = "req-1"
	envelope.Scope["bugId"] = "bug-1"
	envelope.Scope["workItemId"] = "wi-1"
	envelope.Payload["title"] = "修复登录按钮"
	envelope.Payload["status"] = "pending"
	envelope.Payload["workItemType"] = "bug"
	envelope.Payload["assigneeUserId"] = "user-1"
	envelope.Payload["assigneeName"] = "执行人"
	envelope.Payload["requirementId"] = "req-1"
	envelope.Payload["bugId"] = "bug-1"

	body, err := TransformNexusPreset(envelope, map[string]any{"workspaceId": "workspace-1"})
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	if body["externalType"] != "work_item" || body["objectType"] != "ticket" || body["nexusEventType"] != "ticket.created" {
		t.Fatalf("unexpected work item projection: %#v", body)
	}
	obj := body["object"].(map[string]any)
	if obj["id"] != "wi-1" || obj["ticketKind"] != "WorkItem" || obj["status"] != "Backlog" {
		t.Fatalf("unexpected work item object: %#v", obj)
	}
	if obj["workItemType"] != "bug" || obj["bugId"] != "bug-1" || obj["requirementId"] != "req-1" || obj["assigneeName"] != "执行人" {
		t.Fatalf("work item fields not preserved: %#v", obj)
	}
	metadata := obj["metadata"].(map[string]any)
	if metadata["ticketKind"] != "WorkItem" || metadata["codriveWorkItemId"] != "wi-1" || metadata["codriveBugId"] != "bug-1" {
		t.Fatalf("unexpected work item metadata: %#v", metadata)
	}
	relations := body["relations"].([]any)
	if len(relations) != 2 {
		t.Fatalf("relations = %#v", relations)
	}
	if relations[0].(map[string]any)["type"] != "belongs_to" || relations[0].(map[string]any)["targetType"] != "bug" || relations[0].(map[string]any)["targetId"] != "bug-1" {
		t.Fatalf("unexpected bug relation: %#v", relations[0])
	}
	if relations[1].(map[string]any)["type"] != "belongs_to" || relations[1].(map[string]any)["targetType"] != "requirement" || relations[1].(map[string]any)["targetId"] != "req-1" {
		t.Fatalf("unexpected requirement relation: %#v", relations[1])
	}
}

func TestTransformNexusPresetRequirementWorkItemMapsNodeRelation(t *testing.T) {
	envelope := BuildTestEnvelope("event-work-item-2", "work_item.status_changed", "wi-2")
	envelope.Object["type"] = "work_item"
	envelope.Scope["projectId"] = "project-1"
	envelope.Scope["requirementId"] = "req-1"
	envelope.Scope["nodeId"] = "node-1"
	envelope.Scope["workItemId"] = "wi-2"
	envelope.Payload["title"] = "完成技术方案"
	envelope.Payload["status"] = "completed"
	envelope.Payload["workItemType"] = "requirement"

	body, err := TransformNexusPreset(envelope, map[string]any{"workspaceId": "workspace-1"})
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	if body["nexusEventType"] != "ticket.status_changed" || body["operation"] != "transition" {
		t.Fatalf("unexpected status projection: %#v", body)
	}
	obj := body["object"].(map[string]any)
	if obj["ticketKind"] != "WorkItem" || obj["status"] != "Done" {
		t.Fatalf("unexpected object: %#v", obj)
	}
	relations := body["relations"].([]any)
	if len(relations) != 2 {
		t.Fatalf("relations = %#v", relations)
	}
	if relations[0].(map[string]any)["type"] != "belongs_to" || relations[0].(map[string]any)["targetType"] != "requirement_node" || relations[0].(map[string]any)["targetId"] != "node-1" {
		t.Fatalf("unexpected node relation: %#v", relations[0])
	}
}
