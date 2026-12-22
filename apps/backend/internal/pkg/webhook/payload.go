package webhook

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

type CodriveEnvelope struct {
	EventID    string         `json:"eventId"`
	EventType  string         `json:"eventType"`
	OccurredAt string         `json:"occurredAt"`
	Source     map[string]any `json:"source"`
	Actor      map[string]any `json:"actor,omitempty"`
	Scope      map[string]any `json:"scope"`
	Object     map[string]any `json:"object"`
	Payload    map[string]any `json:"payload"`
	Links      map[string]any `json:"links,omitempty"`
	// Changes 变更块（对标 GitLab 的 changes）：目前只有 status: {from,to,from_label,to_label}，
	// 由扇出时的信封增强写入。不放进结构体的话，原始 JSON 格式在重新 Marshal 时会把它丢掉。
	Changes map[string]any `json:"changes,omitempty"`
	// ChangeLines 给人看的一行一条（"状态：重新打开 → 已挂起"、"关注人：+王五"），
	// 由扇出时按字段性质渲染。Lark 消息和投递记录共用，群里和页面上是同一句话。
	ChangeLines []string `json:"change_lines,omitempty"`
}

func BuildTestEnvelope(eventID, eventType, objectID string) CodriveEnvelope {
	objectType := objectTypeFromEvent(eventType)
	return CodriveEnvelope{
		EventID:    strings.TrimSpace(eventID),
		EventType:  strings.TrimSpace(eventType),
		OccurredAt: "",
		Source: map[string]any{
			"provider":    "codrive",
			"environment": "test",
			"version":     "1",
		},
		Actor: map[string]any{"type": "system"},
		Scope: map[string]any{
			"projectId": objectID,
		},
		Object: map[string]any{
			"type":    objectType,
			"id":      objectID,
			"version": 1,
		},
		Payload: map[string]any{
			"id":          objectID,
			"title":       "Webhook test event",
			"description": "Codrive webhook subscription test payload",
			"status":      "DOING",
			"metadata": map[string]any{
				"codriveObjectId": objectID,
			},
		},
		Links: map[string]any{},
	}
}

func TransformNexusPreset(envelope CodriveEnvelope, payloadTemplate map[string]any) (map[string]any, error) {
	objectID := stringValue(envelope.Object["id"])
	objectType := stringValue(envelope.Object["type"])
	if objectID == "" {
		objectID = stringValue(envelope.Payload["id"])
	}
	if objectType == "" {
		objectType = objectTypeFromEvent(envelope.EventType)
	}
	externalObjectType := externalType(envelope.EventType, objectType)
	normalizedObjectType := nexusObjectType(envelope.EventType, externalObjectType, objectType)
	action := nexusAction(envelope)
	externalBaseURL := firstNonEmpty(
		stringValue(payloadTemplate["externalBaseUrl"]),
		stringValue(payloadTemplate["artifactBaseUrl"]),
		stringValue(payloadTemplate["codriveBaseUrl"]),
	)
	sourceURL := absoluteURL(firstNonEmpty(
		stringValue(envelope.Links["requirementUrl"]),
		stringValue(envelope.Links["projectUrl"]),
		stringValue(envelope.Links["artifactUrl"]),
		stringValue(envelope.Payload["artifactUrl"]),
		stringValue(envelope.Payload["downloadUrl"]),
	), externalBaseURL)
	body := map[string]any{
		"provider":           "Codrive",
		"externalId":         externalID(envelope, objectID),
		"externalType":       externalObjectType,
		"eventType":          envelope.EventType,
		"providerEventType":  envelope.EventType,
		"nexusEventType":     nexusEventTypeForAction(envelope.EventType, normalizedObjectType, action),
		"objectType":         normalizedObjectType,
		"providerObjectType": objectType,
		"action":             action,
		"operation":          nexusOperationForAction(action),
		"sourceVersion":      envelope.Object["version"],
		"object":             nexusObject(envelope, objectID),
		"relations":          nexusRelations(envelope),
		"provenance": map[string]any{
			"sourceUrl": sourceURL,
		},
	}
	if externalBaseURL != "" {
		body["externalBaseUrl"] = strings.TrimRight(externalBaseURL, "/")
	}
	provenance := body["provenance"].(map[string]any)
	if downloadURL := firstNonEmpty(
		stringValue(envelope.Links["downloadUrl"]),
		stringValue(envelope.Links["artifactDownloadUrl"]),
		stringValue(envelope.Payload["downloadUrl"]),
	); downloadURL != "" {
		provenance["downloadUrl"] = absoluteURL(downloadURL, externalBaseURL)
	}
	if externalBaseURL != "" {
		provenance["externalBaseUrl"] = strings.TrimRight(externalBaseURL, "/")
	}
	return body, nil
}

// larkWebBaseURL 是拼详情页链接用的站点地址，由 SetLarkWebBaseURL 在服务启动时
// 从 Nacos 注入（开发宪法⑤：配置走配置中心，不在代码里写死）。
// 没注入就是空——变换会整行省掉链接，而不是贴一个点不开的相对路径。
var larkWebBaseURL string

// SetLarkWebBaseURL 注入站点地址。进程级只写一次，读多写少。
func SetLarkWebBaseURL(base string) { larkWebBaseURL = strings.TrimSpace(base) }

func MarshalDeliveryBody(preset string, envelope CodriveEnvelope, payloadTemplate map[string]any, payloadMode ...string) ([]byte, error) {
	mode := "standard"
	if len(payloadMode) > 0 && strings.TrimSpace(payloadMode[0]) != "" {
		mode = strings.TrimSpace(payloadMode[0])
	}
	preset = strings.TrimSpace(preset)
	if preset == "nexus-platform" {
		if mode != "transformed" {
			return nil, fmt.Errorf("nexus-platform preset requires transformed payload mode")
		}
		body, err := TransformNexusPreset(envelope, payloadTemplate)
		if err != nil {
			return nil, err
		}
		return json.Marshal(body)
	}
	if preset == PresetLarkBot {
		// 输出格式 = Lark 群消息（C′）。这是"包装"不是"过滤"：
		// 平台仍然把每一条订阅了的事件都推过去，只是换成收件端认得的形状。
		body, err := TransformLarkBot(envelope, larkWebBaseURL)
		if err != nil {
			return nil, err
		}
		return json.Marshal(body)
	}
	if mode == "transformed" {
		return nil, fmt.Errorf("transformed payload mode requires nexus-platform preset")
	}
	return json.Marshal(envelope)
}

func objectTypeFromEvent(eventType string) string {
	if before, _, ok := strings.Cut(strings.TrimSpace(eventType), "."); ok {
		if before == "task" {
			return "task"
		}
		return before
	}
	return "event"
}

// objectOwnsProject reports whether the source object itself owns a project.
// Child events may still carry projectId in Scope for webhook subscription
// routing, but that routing context must never become the child's project
// snapshot or canonical Ticket.projectId.
func objectOwnsProject(objectType string) bool {
	switch strings.TrimSpace(objectType) {
	case "requirement", "bug", "project":
		return true
	default:
		return false
	}
}

func externalID(envelope CodriveEnvelope, fallback string) string {
	switch envelope.EventType {
	case "requirement.relation_changed":
		return firstNonEmpty(stringValue(envelope.Payload["relationId"]), stringValue(envelope.Payload["relation_id"]), fallback)
	case "requirement.comment_changed", "bug.comment_changed":
		return firstNonEmpty(stringValue(envelope.Payload["commentId"]), stringValue(envelope.Payload["comment_id"]), fallback)
	case "requirement.material_link_changed":
		return firstNonEmpty(stringValue(envelope.Payload["materialLinkId"]), stringValue(envelope.Payload["material_link_id"]), fallback)
	default:
		return fallback
	}
}

func externalType(eventType, objectType string) string {
	switch eventType {
	case "project.members_changed":
		return "project_acl"
	case "requirement.relation_changed":
		return "ticket_relation"
	case "requirement.comment_changed", "bug.comment_changed":
		return "comment"
	case "requirement.material_link_changed":
		return "material_link"
	}
	switch objectType {
	case "node":
		return "requirement_node"
	case "task":
		return "agent_run"
	case "space":
		return "workspace"
	case "business", "business_line", "domain":
		return "domain"
	default:
		return objectType
	}
}

func nexusObjectType(eventType, externalObjectType, providerObjectType string) string {
	switch strings.TrimSpace(externalObjectType) {
	case "requirement", "requirement_node", "bug", "work_item":
		return "ticket"
	case "workspace":
		return "workspace"
	case "domain":
		return "domain"
	case "ticket_relation":
		return "ticket_relation"
	case "material_link":
		return "material_link"
	case "comment":
		return "comment"
	case "project_acl":
		return "project_acl"
	case "agent_run":
		return "agent_run"
	}
	switch strings.TrimSpace(providerObjectType) {
	case "requirement", "node", "bug", "work_item":
		return "ticket"
	case "task":
		return "agent_run"
	case "space", "workspace":
		return "workspace"
	case "business", "business_line", "domain":
		return "domain"
	case "project", "artifact":
		return providerObjectType
	}
	if before, _, ok := strings.Cut(strings.TrimSpace(eventType), "."); ok {
		return before
	}
	return strings.TrimSpace(providerObjectType)
}

func nexusEventType(eventType, objectType string) string {
	return nexusEventTypeForAction(eventType, objectType, eventAction(eventType))
}

func nexusEventTypeForAction(eventType, objectType, action string) string {
	switch strings.TrimSpace(eventType) {
	case "project.members_changed":
		return "project_acl.updated"
	case "requirement.relation_changed":
		return "ticket_relation.updated"
	case "requirement.comment_changed", "bug.comment_changed":
		switch action {
		case "created":
			return "comment.created"
		case "deleted":
			return "comment.deleted"
		default:
			return "comment.updated"
		}
	case "requirement.material_link_changed":
		return "material_link.updated"
	}
	objectType = strings.TrimSpace(objectType)
	if objectType == "" || action == "" {
		return strings.TrimSpace(eventType)
	}
	switch action {
	case "created":
		return objectType + ".created"
	case "updated":
		return objectType + ".updated"
	case "status_changed":
		return objectType + ".status_changed"
	case "deleted":
		return objectType + ".deleted"
	case "completed":
		return objectType + ".completed"
	default:
		return objectType + "." + action
	}
}

func eventAction(eventType string) string {
	if _, after, ok := strings.Cut(strings.TrimSpace(eventType), "."); ok {
		return after
	}
	return ""
}

func nexusAction(envelope CodriveEnvelope) string {
	if envelope.EventType == "requirement.comment_changed" || envelope.EventType == "bug.comment_changed" {
		raw := strings.ToLower(firstNonEmpty(
			stringValue(envelope.Payload["action"]),
			stringValue(envelope.Payload["commentType"]),
			stringValue(envelope.Payload["operation"]),
		))
		switch raw {
		case "create", "created":
			return "created"
		case "delete", "deleted", "remove", "removed":
			return "deleted"
		case "update", "updated", "comment_changed":
			return "updated"
		}
		if boolValue(envelope.Payload["deleted"]) || boolValue(envelope.Payload["archived"]) || strings.EqualFold(stringValue(envelope.Payload["status"]), "deleted") {
			return "deleted"
		}
		return "updated"
	}
	return eventAction(envelope.EventType)
}

func nexusOperation(eventType string) string {
	return nexusOperationForAction(eventAction(eventType))
}

func nexusOperationForAction(action string) string {
	switch action {
	case "deleted":
		return "delete"
	case "status_changed":
		return "transition"
	case "completed":
		return "complete"
	default:
		return "upsert"
	}
}

func nexusObject(envelope CodriveEnvelope, objectID string) map[string]any {
	payload := envelope.Payload
	payloadMetadata := anyMap(payload["metadata"])
	metadata := map[string]any{
		"codriveObjectId": objectID,
	}
	objectType := stringValue(envelope.Object["type"])
	if objectType == "" {
		objectType = objectTypeFromEvent(envelope.EventType)
	}
	if ticketKind := ticketKind(objectType); ticketKind != "" {
		metadata["ticketKind"] = ticketKind
	}
	if objectType == "requirement" {
		if snapshot, ok := payload["snapshot"]; ok {
			metadata["codriveSnapshot"] = snapshot
		}
	}
	if objectType == "project" || objectType == "space" || objectType == "business" || objectType == "business_line" || objectType == "domain" {
		if snapshot, ok := payload["snapshot"]; ok {
			metadata["codriveSnapshot"] = snapshot
		}
	}
	if scopeID := stringValue(envelope.Scope["projectId"]); scopeID != "" && objectOwnsProject(objectType) {
		metadata["codriveProjectId"] = scopeID
	}
	if wikiID := firstNonEmpty(
		stringValue(payload["wikiId"]),
		stringValue(payload["nexusWikiId"]),
		stringValue(payloadMetadata["wikiId"]),
		stringValue(payloadMetadata["nexusWikiId"]),
	); wikiID != "" {
		metadata["wikiId"] = wikiID
		metadata["nexusWikiId"] = wikiID
	}
	for key, value := range map[string]any{
		"codriveSpaceId":        envelope.Scope["spaceId"],
		"codriveRequirementId":  envelope.Scope["requirementId"],
		"codriveNodeId":         envelope.Scope["nodeId"],
		"codriveTaskId":         envelope.Scope["taskId"],
		"codriveWorkItemId":     envelope.Scope["workItemId"],
		"codriveArtifactId":     envelope.Scope["artifactId"],
		"codriveDocumentId":     envelope.Scope["documentId"],
		"codriveMaterialLinkId": envelope.Scope["materialLinkId"],
		"codriveBugId":          envelope.Scope["bugId"],
	} {
		if text := stringValue(value); text != "" {
			metadata[key] = text
		}
	}
	status := mapStatus(stringValue(payload["status"]), objectType)
	if objectType == "space" || objectType == "business" || objectType == "business_line" || objectType == "domain" {
		status = stringValue(payload["status"])
	}
	object := map[string]any{
		"id":          strings.TrimSpace(objectID),
		"title":       firstNonEmpty(stringValue(payload["title"]), stringValue(payload["name"])),
		"description": stringValue(payload["description"]),
		"status":      status,
		"metadata":    metadata,
	}
	if ticketKind := ticketKind(objectType); ticketKind != "" {
		object["ticketKind"] = ticketKind
	}
	if strings.HasSuffix(strings.TrimSpace(envelope.EventType), ".deleted") {
		object["deleted"] = true
		object["archived"] = true
		object["status"] = "Deleted"
	}
	for _, key := range []string{
		"requirementNo",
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
		"primaryBusinessId",
		"spaceId",
		"codriveSpaceId",
		"externalWorkspaceId",
		"spaceName",
		"projectId",
		"projectKey",
		"key",
		"projectName",
		"businessId",
		"businessIds",
		"businessName",
		"businessLineId",
		"businessLineName",
		"domainExternalId",
		"externalDomainId",
		"externalKey",
		"parentId",
		"parentExternalId",
		"parentDomainId",
		"parentDomainExternalId",
		"parentBusinessId",
		"parentBusinessName",
		"priority",
		"plannedDeliveryDate",
		"plannedClosedDate",
		"approvalDate",
		"closedDate",
		"projectClosed",
		"knowledgeBaseId",
		"members",
		"spaceAdmins",
		"cards",
		"cardDefinitions",
		"phaseDefinitions",
		"phases",
		"ownerUserId",
		"ownerUserIds",
		"ownerName",
		"creatorId",
		"creatorName",
		"creatorUserId",
		"proposerUserId",
		"actualProposer",
		"proposedAt",
		"expectedGoLive",
		"templateId",
		"templateName",
		"templateVersion",
		"parentRequirementId",
		"requirementId",
		"terminateReason",
		"wikiId",
		"nexusWikiId",
		"externalType",
		"domainWikiBindingAuthority",
		"bugNo",
		"severity",
		"bugType",
		"clientType",
		"discoveryMethod",
		"discoveryPhase",
		"reproducible",
		"autoSource",
		"expectedResult",
		"actualResult",
		"assigneeUserId",
		"assigneeName",
		"discovererId",
		"discovererName",
		"watchers",
		"bugId",
		"nodeId",
		"workItemId",
		"workItemType",
		"plannedStartAt",
		"plannedEndAt",
		"estimateDays",
		"startedAt",
		"completedAt",
		"artifactType",
		"contextIntent",
		"contextRole",
		"contextSlotKey",
		"replaceExisting",
		"fileName",
		"filename",
		"format",
		"mimeType",
		"contentType",
		"sizeBytes",
		"checksum",
		"storageObjectId",
		"objectKey",
		"bucket",
		"downloadUrl",
		"artifactUrl",
		"sourceUrl",
		"fileUrl",
		"contentUrl",
		"rawUrl",
		"url",
		"sourceType",
		"materialKind",
		"category",
		"standalone",
		"skillIds",
		"agentIds",
		"resultSummary",
		"resultTextHash",
		"outputSummary",
		"commentId",
		"comment_id",
		"body",
		"content",
		"text",
		"commentBody",
		"commentText",
		"message",
		"commentType",
		"action",
		"actorUserId",
		"actorName",
		"authorUserId",
		"authorName",
		"createdById",
		"createdByName",
		"createdBy",
		"updatedBy",
		"deleted",
		"archived",
		"deletedAt",
		"createdAt",
		"updatedAt",
		"completedAt",
	} {
		if !objectOwnsProject(objectType) && isProjectSnapshotField(key) {
			continue
		}
		if value, ok := payload[key]; ok {
			object[key] = value
		}
	}
	// Space is routing/ownership context for every Codrive object, including a
	// child WorkItem. Older envelopes sometimes put it only in scope, so keep
	// the transformed object self-contained for Nexus Intake even when the raw
	// payload did not duplicate the field.
	spaceID := firstNonEmpty(
		stringValue(object["spaceId"]),
		stringValue(object["codriveSpaceId"]),
		stringValue(object["externalWorkspaceId"]),
		envelopeReference(envelope, "spaceId", "codriveSpaceId", "codriveWorkspaceId", "externalWorkspaceId", "ownerSpaceId", "ownerWorkspaceId"),
	)
	if spaceID != "" {
		object["spaceId"] = spaceID
		object["codriveSpaceId"] = spaceID
		object["externalWorkspaceId"] = spaceID
		if _, ok := metadata["codriveSpaceId"]; !ok {
			metadata["codriveSpaceId"] = spaceID
		}
	}
	spaceName := firstNonEmpty(
		stringValue(object["spaceName"]),
		envelopeReference(envelope, "spaceName", "codriveSpaceName", "codriveWorkspaceName", "externalWorkspaceName"),
	)
	if spaceName != "" {
		object["spaceName"] = spaceName
	}
	if objectType == "project" || objectType == "space" || objectType == "business" || objectType == "business_line" || objectType == "domain" {
		if value, ok := payload["snapshot"]; ok {
			object["snapshot"] = value
		}
	}
	return object
}

func isProjectSnapshotField(key string) bool {
	switch key {
	case "projectId", "projectKey", "projectName", "projectNo", "projectCode", "projectSource":
		return true
	default:
		return false
	}
}

func envelopeReference(envelope CodriveEnvelope, keys ...string) string {
	metadata := anyMap(envelope.Payload["metadata"])
	for _, key := range keys {
		for _, source := range []map[string]any{envelope.Scope, envelope.Payload, metadata} {
			if value := stringValue(source[key]); value != "" {
				return value
			}
		}
	}
	return ""
}

func nexusRelations(envelope CodriveEnvelope) []any {
	objectType := stringValue(envelope.Object["type"])
	if objectType == "" {
		objectType = objectTypeFromEvent(envelope.EventType)
	}
	added := map[string]struct{}{}
	relations := make([]any, 0, 4)
	add := func(kind, targetType, targetID string) {
		targetID = strings.TrimSpace(targetID)
		if targetID == "" {
			return
		}
		key := kind + ":" + targetType + ":" + targetID
		if _, ok := added[key]; ok {
			return
		}
		added[key] = struct{}{}
		relations = append(relations, map[string]any{
			"type":       kind,
			"targetType": targetType,
			"targetId":   targetID,
		})
	}
	switch envelope.EventType {
	case "requirement.comment_changed":
		add("belongs_to", "requirement", envelopeReference(envelope, "requirementId", "codriveRequirementId"))
		return relations
	case "bug.comment_changed":
		add("belongs_to", "bug", envelopeReference(envelope, "bugId", "codriveBugId", "entityId"))
		add("belongs_to", "requirement", envelopeReference(envelope, "requirementId", "codriveRequirementId"))
		return relations
	case "requirement.material_link_changed":
		add("links_material", "document", envelopeReference(envelope, "documentId", "codriveDocumentId"))
		add("links_ticket", "requirement", envelopeReference(envelope, "requirementId", "codriveRequirementId"))
		add("belongs_to", "requirement_node", envelopeReference(envelope, "nodeId", "requirementNodeId", "codriveNodeId"))
		return relations
	case "requirement.relation_changed":
		add("from", "requirement", envelopeReference(envelope, "requirementId", "codriveRequirementId"))
		add("to", "requirement", envelopeReference(envelope, "relatedRequirementId", "codriveRelatedRequirementId"))
		return relations
	}
	switch objectType {
	case "requirement":
		add("belongs_to", "project", envelopeReference(envelope, "projectId", "codriveProjectId"))
	case "bug":
		requirementID := envelopeReference(envelope, "requirementId", "codriveRequirementId")
		if requirementID != "" {
			add("belongs_to", "requirement", requirementID)
		}
		add("belongs_to", "project", envelopeReference(envelope, "projectId", "codriveProjectId"))
	case "work_item":
		bugID := envelopeReference(envelope, "bugId", "codriveBugId")
		nodeID := envelopeReference(envelope, "nodeId", "requirementNodeId", "codriveNodeId")
		requirementID := envelopeReference(envelope, "requirementId", "codriveRequirementId")
		if bugID != "" {
			add("belongs_to", "bug", bugID)
		}
		if nodeID != "" {
			add("belongs_to", "requirement_node", nodeID)
		}
		if requirementID != "" {
			add("belongs_to", "requirement", requirementID)
		}
	case "node":
		add("contained_by", "requirement", envelopeReference(envelope, "requirementId", "codriveRequirementId"))
	case "task":
		nodeID := envelopeReference(envelope, "nodeId", "requirementNodeId", "codriveNodeId")
		requirementID := envelopeReference(envelope, "requirementId", "codriveRequirementId")
		if nodeID != "" {
			add("runs_on", "requirement_node", nodeID)
			add("belongs_to", "requirement", requirementID)
		} else {
			add("runs_on", "requirement", requirementID)
		}
	case "artifact":
		add("produced_by", "agent_run", envelopeReference(envelope, "taskId", "codriveTaskId"))
		add("belongs_to", "requirement_node", envelopeReference(envelope, "nodeId", "requirementNodeId", "codriveNodeId"))
		add("belongs_to", "requirement", envelopeReference(envelope, "requirementId", "codriveRequirementId"))
	case "project":
	default:
		add("belongs_to", "project", envelopeReference(envelope, "projectId", "codriveProjectId"))
	}
	return relations
}

func ticketKind(objectType string) string {
	switch strings.TrimSpace(objectType) {
	case "requirement":
		return "Requirement"
	case "node":
		return "RequirementNode"
	case "task":
		return "Task"
	case "artifact":
		return "Artifact"
	case "bug":
		return "Bug"
	case "work_item":
		return "WorkItem"
	default:
		return ""
	}
}

func mapStatus(status, objectType string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "todo", "pending", "backlog":
		return "Backlog"
	case "created", "opened", "open", "ready", "new", "reopened":
		return "Ready"
	case "doing", "active", "running", "in_progress", "in-progress", "handling":
		return "InProgress"
	case "resolved":
		if strings.EqualFold(strings.TrimSpace(objectType), "bug") {
			return "InReview"
		}
		return "Done"
	case "done", "complete", "completed", "success", "succeeded", "finished", "skipped", "closed":
		// 节点 skipped 在后端与 done 同样处理（写 CompletedAt + 关闭节点），
		// nexus 无 Skipped 态，故归一到 Done，避免落成非法状态串。
		return "Done"
	case "failed", "failure", "error":
		return "Blocked"
	case "terminated", "cancelled", "canceled", "stopped", "aborted":
		return "Canceled"
	case "blocked", "suspended":
		return "Blocked"
	default:
		return status
	}
}

func stringValue(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text)
	}
	return ""
}

func anyMap(value any) map[string]any {
	if value == nil {
		return map[string]any{}
	}
	if out, ok := value.(map[string]any); ok {
		return out
	}
	return map[string]any{}
}

func boolValue(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "true", "1", "yes", "y":
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func absoluteURL(value, base string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	parsed, err := url.Parse(value)
	if err == nil && parsed.IsAbs() {
		return parsed.String()
	}
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return value
	}
	baseURL, err := url.Parse(base + "/")
	if err != nil || !baseURL.IsAbs() {
		return value
	}
	joined, err := url.Parse(value)
	if err != nil {
		return value
	}
	return baseURL.ResolveReference(joined).String()
}
