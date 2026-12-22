package logic

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
)

const webhookBackfillLane = "backfill"

func (l *WebhookLogic) BackfillEvents(req types.BackfillWebhookEventsReq) (*types.BackfillWebhookEventsResp, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database is not configured")
	}
	if l.svcCtx.WebhookRepo == nil {
		return nil, fmt.Errorf("webhook repository is not configured")
	}
	scope, err := normalizeBackfillScope(req.Scope)
	if err != nil {
		return nil, err
	}
	if err := l.requireWebhookScopeAccess(scope, true); err != nil {
		return nil, err
	}
	entities, err := normalizeBackfillEntities(req.Entities)
	if err != nil {
		return nil, err
	}
	limit := req.Limit
	if limit <= 0 || limit > 5000 {
		limit = 1000
	}
	publishScope := scope
	counts := map[string]int{}
	for _, entity := range entities {
		var count int
		switch entity {
		case "project":
			count, err = l.backfillProjects(scope, publishScope, limit)
		case "requirement":
			count, err = l.backfillRequirements(scope, publishScope, limit)
		case "node":
			count, err = l.backfillNodes(scope, publishScope, limit)
		case "task":
			count, err = l.backfillTasks(scope, publishScope, limit)
		case "artifact":
			count, err = l.backfillArtifacts(scope, publishScope, limit)
		}
		if err != nil {
			return nil, fmt.Errorf("backfill %s: %w", entity, err)
		}
		counts[entity] = count
	}
	total := 0
	for _, count := range counts {
		total += count
	}
	return &types.BackfillWebhookEventsResp{
		Lane:          webhookBackfillLane,
		Scope:         scope,
		Counts:        counts,
		TotalEnqueued: total,
	}, nil
}

func (l *WebhookLogic) backfillProjects(scope types.WebhookScope, publishScope types.WebhookScope, limit int) (int, error) {
	if scope.Type == "requirement_template" {
		return 0, nil
	}
	total := 0
	for {
		var rows []webhookBackfillProject
		query := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("projects").
			Joins("LEFT JOIN knowledge_source_mappings ksm ON ksm.project_id = projects.id AND ksm.skill_id IS NULL AND ksm.enabled = TRUE").
			Select("projects.id, projects.project_key, projects.name, projects.description, projects.status, projects.space_id, projects.business_id, projects.priority, projects.updated_at, ksm.wiki_id").
			Where("deleted_at IS NULL")
		query = applyBackfillProjectScope(query, scope, "projects")
		if total > 0 {
			query = query.Offset(total)
		}
		if err := query.Order("updated_at ASC, id ASC").Limit(limit).Scan(&rows).Error; err != nil {
			return 0, err
		}
		for _, row := range rows {
			scopeType, scopeID := backfillPublishScope(publishScope, row.ID)
			wikiID := nullableStringOrEmpty(row.WikiID)
			metadata := map[string]any{
				"codriveProjectId": row.ID,
				"backfill":         true,
			}
			enrichWebhookMetadataWithWikiID(metadata, wikiID)
			payload := map[string]any{
				"id":          row.ID,
				"projectKey":  row.ProjectKey,
				"name":        row.Name,
				"title":       row.Name,
				"description": nullableStringOrEmpty(row.Description),
				"spaceId":     nullableStringOrEmpty(row.SpaceID),
				"businessId":  nullableStringOrEmpty(row.BusinessID),
				"status":      row.Status,
				"priority":    nullableStringOrEmpty(row.Priority),
				"metadata":    metadata,
			}
			enrichWebhookPayloadWithWikiID(payload, wikiID)
			scopeMap := map[string]any{"projectId": row.ID, "spaceId": nullableStringOrEmpty(row.SpaceID)}
			if err := publishWebhookSnapshotWithLane(l.ctx, l.svcCtx, "project.updated", "project", row.ID, unixVersion(row.UpdatedAt), scopeType, scopeID, "project", row.ID, scopeMap, payload, row.ID, webhookBackfillLane); err != nil {
				return 0, err
			}
		}
		total += len(rows)
		if len(rows) < limit {
			break
		}
	}
	return total, nil
}

func (l *WebhookLogic) backfillRequirements(scope types.WebhookScope, publishScope types.WebhookScope, limit int) (int, error) {
	total := 0
	for {
		var rows []webhookBackfillRequirement
		query := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirements r").
			Joins("LEFT JOIN projects p ON p.id = r.project_id").
			Joins("LEFT JOIN knowledge_source_mappings ksm ON ksm.project_id = r.project_id AND ksm.skill_id IS NULL AND ksm.enabled = TRUE").
			Select("r.id, r.requirement_no, r.project_id, p.space_id, r.business_id, r.pm_user_id, r.title, r.description, r.priority, r.status, r.template_id, r.updated_at, ksm.wiki_id").
			Where("r.deleted_at IS NULL")
		query = applyBackfillRequirementScope(query, scope, "r", "p")
		if total > 0 {
			query = query.Offset(total)
		}
		if err := query.Order("r.updated_at ASC, r.id ASC").Limit(limit).Scan(&rows).Error; err != nil {
			return 0, err
		}
		businessIDsByRequirement, err := l.loadBackfillRequirementBusinessIDs(backfillRequirementIDs(rows))
		if err != nil {
			return 0, err
		}
		for _, row := range rows {
			projectID := nullableStringOrEmpty(row.ProjectID)
			scopeType, scopeID := backfillPublishScope(publishScope, projectID)
			wikiID := nullableStringOrEmpty(row.WikiID)
			businessIDs := normalizeBusinessIDs(nullableStringOrEmpty(row.BusinessID), businessIDsByRequirement[row.ID])
			metadata := map[string]any{
				"codriveProjectId":     projectID,
				"codriveRequirementId": row.ID,
				"backfill":             true,
			}
			enrichWebhookMetadataWithWikiID(metadata, wikiID)
			payload := map[string]any{
				"id":            row.ID,
				"requirementNo": row.RequirementNo,
				"title":         row.Title,
				"description":   row.Description,
				"projectId":     projectID,
				"spaceId":       nullableStringOrEmpty(row.SpaceID),
				"businessId":    nullableStringOrEmpty(row.BusinessID),
				"priority":      row.Priority,
				"status":        row.Status,
				"ownerUserId":   nullableStringOrEmpty(row.PmUserID),
				"templateId":    nullableStringOrEmpty(row.TemplateID),
				"metadata":      metadata,
			}
			enrichWebhookPayloadWithWikiID(payload, wikiID)
			scopeMap := map[string]any{"projectId": projectID, "spaceId": nullableStringOrEmpty(row.SpaceID), "requirementId": row.ID}
			setWebhookBusinessFields(payload, metadata, scopeMap, "", businessIDs)
			if err := publishWebhookSnapshotWithLane(l.ctx, l.svcCtx, "requirement.updated", "requirement", row.ID, unixVersion(row.UpdatedAt), scopeType, scopeID, "requirement", row.ID, scopeMap, payload, row.ID, webhookBackfillLane); err != nil {
				return 0, err
			}
		}
		total += len(rows)
		if len(rows) < limit {
			break
		}
	}
	return total, nil
}

func (l *WebhookLogic) backfillNodes(scope types.WebhookScope, publishScope types.WebhookScope, limit int) (int, error) {
	total := 0
	for {
		var rows []webhookBackfillNode
		query := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_nodes n").
			Joins("JOIN requirements r ON r.id = n.requirement_id").
			Joins("LEFT JOIN projects p ON p.id = r.project_id").
			Select("n.id, n.requirement_id, r.project_id, p.space_id, n.node_code, n.title, n.description, n.node_type, n.status, n.sort_order, n.updated_at").
			Where("n.deleted_at IS NULL AND r.deleted_at IS NULL")
		query = applyBackfillRequirementScope(query, scope, "r", "p")
		if total > 0 {
			query = query.Offset(total)
		}
		if err := query.Order("n.updated_at ASC, n.id ASC").Limit(limit).Scan(&rows).Error; err != nil {
			return 0, err
		}
		for _, row := range rows {
			projectID := nullableStringOrEmpty(row.ProjectID)
			scopeType, scopeID := backfillPublishScope(publishScope, projectID)
			payload := map[string]any{
				"id":            row.ID,
				"requirementId": row.RequirementID,
				"title":         firstNonEmpty(row.Title, row.NodeCode),
				"description":   nullableStringOrEmpty(row.Description),
				"status":        row.Status,
				"nodeType":      row.NodeType,
				"nodeCode":      row.NodeCode,
				"sortOrder":     row.SortOrder,
				"metadata": map[string]any{
					"codriveRequirementId": row.RequirementID,
					"codriveNodeId":        row.ID,
					"backfill":             true,
				},
			}
			scopeMap := map[string]any{"projectId": projectID, "spaceId": nullableStringOrEmpty(row.SpaceID), "requirementId": row.RequirementID, "nodeId": row.ID}
			if err := publishWebhookSnapshotWithLane(l.ctx, l.svcCtx, "node.updated", "node", row.ID, unixVersion(row.UpdatedAt), scopeType, scopeID, "node", row.ID, scopeMap, payload, row.ID, webhookBackfillLane); err != nil {
				return 0, err
			}
		}
		total += len(rows)
		if len(rows) < limit {
			break
		}
	}
	return total, nil
}

func (l *WebhookLogic) backfillTasks(scope types.WebhookScope, publishScope types.WebhookScope, limit int) (int, error) {
	total := 0
	for {
		var rows []webhookBackfillTask
		query := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_tasks t").
			Joins("LEFT JOIN work_items wi ON wi.id::text = t.work_item_id::text").
			Joins("LEFT JOIN bug_work_items bwi ON bwi.work_item_id = wi.id AND LOWER(BTRIM(COALESCE(wi.work_item_type, ''))) = 'bug'").
			Joins("LEFT JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL").
			Joins("LEFT JOIN requirements task_requirement ON task_requirement.id::text = COALESCE(t.requirement_id::text, CASE WHEN LOWER(BTRIM(COALESCE(wi.work_item_type, ''))) <> 'bug' THEN wi.requirement_id::text END) AND task_requirement.deleted_at IS NULL").
			Joins("LEFT JOIN projects task_project ON task_project.id = task_requirement.project_id AND task_project.deleted_at IS NULL").
			Joins("LEFT JOIN requirements bug_requirement ON bug_requirement.id = b.requirement_id AND bug_requirement.deleted_at IS NULL").
			Joins("LEFT JOIN projects bug_requirement_project ON bug_requirement_project.id = bug_requirement.project_id AND bug_requirement_project.deleted_at IS NULL").
			Joins("LEFT JOIN projects bug_project ON bug_project.id = b.project_id AND bug_project.deleted_at IS NULL").
			Joins(`LEFT JOIN LATERAL (
				SELECT sb.space_id
				FROM space_business sb
				WHERE sb.business_id::text = b.primary_business_id::text
				  AND sb.deleted_at IS NULL
				ORDER BY sb.created_at DESC
				LIMIT 1
			) business_scope ON TRUE`).
			Joins(`LEFT JOIN LATERAL (
				SELECT pbi.space_id
				FROM parent_business_info pbi
				WHERE pbi.business_id::text = b.primary_business_id::text
				   OR pbi.id::text = b.primary_business_id::text
				LIMIT 1
			) parent_business_scope ON TRUE`).
			Joins(`LEFT JOIN spaces s ON s.id::text = CASE
				WHEN b.id IS NOT NULL THEN CASE
					WHEN b.requirement_id IS NOT NULL THEN bug_requirement_project.space_id::text
					WHEN b.project_id IS NOT NULL THEN bug_project.space_id::text
					ELSE COALESCE(business_scope.space_id::text, parent_business_scope.space_id::text)
				END
				ELSE task_project.space_id::text
			END`).
			Select(`t.id,
				t.task_no,
				CASE WHEN b.id IS NOT NULL THEN COALESCE(b.requirement_id::text, '') ELSE COALESCE(t.requirement_id::text, wi.requirement_id::text, '') END AS requirement_id,
				COALESCE(t.requirement_node_id::text, wi.requirement_node_id::text, '') AS requirement_node_id,
				t.work_item_id,
				CASE WHEN b.id IS NOT NULL THEN b.project_id::text ELSE task_requirement.project_id::text END AS project_id,
				s.id AS space_id,
				s.name AS space_name,
				COALESCE(b.id::text, '') AS bug_id,
				t.result_summary,
				t.status,
				t.updated_at`).
			Where("t.deleted_at IS NULL AND (task_requirement.id IS NOT NULL OR b.id IS NOT NULL)")
		query = applyBackfillWorkItemOwnedScope(query, scope)
		if total > 0 {
			query = query.Offset(total)
		}
		if err := query.Order("t.updated_at ASC, t.id ASC").Limit(limit).Scan(&rows).Error; err != nil {
			return 0, err
		}
		for _, row := range rows {
			projectID := nullableStringOrEmpty(row.ProjectID)
			spaceID := nullableStringOrEmpty(row.SpaceID)
			if strings.TrimSpace(row.BugID) != "" && spaceID == "" {
				return total, fmt.Errorf("backfill Bug task %s: bug %s has empty canonical space", row.ID, row.BugID)
			}
			scopeType, scopeID := backfillArtifactPublishScope(publishScope, spaceID, projectID)
			eventType := "task.status_changed"
			if isCompletedWebhookTaskStatus(row.Status) {
				eventType = "task.completed"
			}
			resultSummary, resultTextHash := taskResultWebhookSummary(row.ResultSummary, "")
			payload := map[string]any{
				"id":             row.ID,
				"requirementId":  row.RequirementID,
				"nodeId":         row.RequirementNodeID,
				"workItemId":     nullableStringOrEmpty(row.WorkItemID),
				"bugId":          row.BugID,
				"spaceId":        spaceID,
				"spaceName":      nullableStringOrEmpty(row.SpaceName),
				"title":          row.TaskNo,
				"description":    resultSummary,
				"status":         row.Status,
				"resultSummary":  resultSummary,
				"resultTextHash": resultTextHash,
				"metadata": map[string]any{
					"codriveProjectId":     projectID,
					"codriveRequirementId": row.RequirementID,
					"codriveNodeId":        row.RequirementNodeID,
					"codriveTaskId":        row.ID,
					"codriveWorkItemId":    nullableStringOrEmpty(row.WorkItemID),
					"codriveBugId":         row.BugID,
					"codriveSpaceId":       spaceID,
					"codriveSpaceName":     nullableStringOrEmpty(row.SpaceName),
					"backfill":             true,
				},
			}
			scopeMap := map[string]any{"projectId": projectID, "spaceId": spaceID, "requirementId": row.RequirementID, "nodeId": row.RequirementNodeID, "taskId": row.ID, "workItemId": nullableStringOrEmpty(row.WorkItemID), "bugId": row.BugID}
			if err := publishWebhookSnapshotWithLane(l.ctx, l.svcCtx, eventType, "task", row.ID, unixVersion(row.UpdatedAt), scopeType, scopeID, "task", row.ID, scopeMap, payload, row.ID, webhookBackfillLane); err != nil {
				return 0, err
			}
		}
		total += len(rows)
		if len(rows) < limit {
			break
		}
	}
	return total, nil
}

func (l *WebhookLogic) backfillArtifacts(scope types.WebhookScope, publishScope types.WebhookScope, limit int) (int, error) {
	total := 0
	for {
		var rows []webhookBackfillArtifact
		query := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("task_artifacts a").
			Joins("JOIN requirement_tasks t ON t.id = a.task_id").
			Joins("LEFT JOIN work_items wi ON wi.id::text = COALESCE(a.work_item_id::text, t.work_item_id::text)").
			Joins("LEFT JOIN bug_work_items bwi ON bwi.work_item_id = wi.id AND LOWER(BTRIM(COALESCE(wi.work_item_type, ''))) = 'bug'").
			Joins("LEFT JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL").
			Joins("LEFT JOIN requirements task_requirement ON task_requirement.id::text = COALESCE(t.requirement_id::text, CASE WHEN LOWER(BTRIM(COALESCE(wi.work_item_type, ''))) <> 'bug' THEN wi.requirement_id::text END) AND task_requirement.deleted_at IS NULL").
			Joins("LEFT JOIN projects task_project ON task_project.id = task_requirement.project_id AND task_project.deleted_at IS NULL").
			Joins("LEFT JOIN requirements bug_requirement ON bug_requirement.id = b.requirement_id AND bug_requirement.deleted_at IS NULL").
			Joins("LEFT JOIN projects bug_requirement_project ON bug_requirement_project.id = bug_requirement.project_id AND bug_requirement_project.deleted_at IS NULL").
			Joins("LEFT JOIN projects bug_project ON bug_project.id = b.project_id AND bug_project.deleted_at IS NULL").
			Joins(`LEFT JOIN LATERAL (
				SELECT sb.space_id
				FROM space_business sb
				WHERE sb.business_id::text = b.primary_business_id::text
				  AND sb.deleted_at IS NULL
				ORDER BY sb.created_at DESC
				LIMIT 1
			) business_scope ON TRUE`).
			Joins(`LEFT JOIN LATERAL (
				SELECT pbi.space_id
				FROM parent_business_info pbi
				WHERE pbi.business_id::text = b.primary_business_id::text
				   OR pbi.id::text = b.primary_business_id::text
				LIMIT 1
			) parent_business_scope ON TRUE`).
			Joins(`LEFT JOIN spaces s ON s.id::text = CASE
				WHEN b.id IS NOT NULL THEN CASE
					WHEN b.requirement_id IS NOT NULL THEN bug_requirement_project.space_id::text
					WHEN b.project_id IS NOT NULL THEN bug_project.space_id::text
					ELSE COALESCE(business_scope.space_id::text, parent_business_scope.space_id::text)
				END
				ELSE task_project.space_id::text
			END`).
			Joins("LEFT JOIN storage_objects so ON so.id = a.storage_object_id").
			Select(`a.id,
				a.task_id,
				COALESCE(a.requirement_node_id::text, t.requirement_node_id::text, wi.requirement_node_id::text, '') AS requirement_node_id,
				COALESCE(a.work_item_id::text, t.work_item_id::text, '') AS work_item_id,
				a.storage_object_id,
				CASE WHEN b.id IS NOT NULL THEN COALESCE(b.requirement_id::text, '') ELSE COALESCE(t.requirement_id::text, wi.requirement_id::text, '') END AS requirement_id,
				CASE WHEN b.id IS NOT NULL THEN b.project_id::text ELSE task_requirement.project_id::text END AS project_id,
				s.id AS space_id,
				s.name AS space_name,
				COALESCE(b.id::text, '') AS bug_id,
				b.primary_business_id,
				a.file_name,
				a.title,
				a.artifact_type,
				a.format,
				a.mime_type,
				a.size_bytes,
				a.checksum_sha256,
				a.status,
				a.updated_at,
				so.object_key,
				so.bucket`).
			Where("a.deleted_at IS NULL AND t.deleted_at IS NULL AND (task_requirement.id IS NOT NULL OR b.id IS NOT NULL)")
		query = applyBackfillWorkItemOwnedScope(query, scope)
		if total > 0 {
			query = query.Offset(total)
		}
		if err := query.Order("a.updated_at ASC, a.id ASC").Limit(limit).Scan(&rows).Error; err != nil {
			return 0, err
		}
		for _, row := range rows {
			projectID := nullableStringOrEmpty(row.ProjectID)
			spaceID := nullableStringOrEmpty(row.SpaceID)
			if strings.TrimSpace(row.BugID) != "" && spaceID == "" {
				return total, fmt.Errorf("backfill Bug artifact %s: bug %s has empty canonical space", row.ID, row.BugID)
			}
			scopeType, scopeID := backfillArtifactPublishScope(publishScope, spaceID, projectID)
			artifactURL := artifactDownloadPath(row.TaskID, row.ID)
			workItemID := nullableStringOrEmpty(row.WorkItemID)
			artifactType := normalizeBackfillArtifactType(row.ArtifactType)
			targetID := firstNonEmpty(strings.TrimSpace(row.BugID), workItemID)
			contextIntent := "attach"
			contextRole := "reference"
			contextSlotKey := "draft"
			replaceExisting := false
			if artifactType == "FINAL" {
				contextIntent = "adopt"
				contextRole = "attachment"
				contextSlotKey = "final"
				replaceExisting = true
			}
			sourceVersion := unixVersion(row.UpdatedAt)
			metadata := map[string]any{
				"codriveProjectId":       projectID,
				"codriveRequirementId":   row.RequirementID,
				"codriveNodeId":          row.RequirementNodeID,
				"codriveTaskId":          row.TaskID,
				"codriveWorkItemId":      workItemID,
				"codriveBugId":           row.BugID,
				"codriveArtifactId":      row.ID,
				"codriveStorageObjectId": nullableStringOrEmpty(row.StorageObjectID),
				"codriveSpaceId":         spaceID,
				"codriveSpaceName":       nullableStringOrEmpty(row.SpaceName),
				"artifactType":           artifactType,
				"contextIntent":          contextIntent,
				"contextRole":            contextRole,
				"contextSlotKey":         contextSlotKey,
				"replaceExisting":        replaceExisting,
				"checksum":               nullableStringOrEmpty(row.ChecksumSHA256),
				"checksumSha256":         nullableStringOrEmpty(row.ChecksumSHA256),
				"objectKey":              nullableStringOrEmpty(row.ObjectKey),
				"bucket":                 nullableStringOrEmpty(row.Bucket),
				"sourceVersion":          sourceVersion,
				"sourceTimeMs":           row.UpdatedAt.UTC().UnixMilli(),
				"backfill":               true,
			}
			payload := map[string]any{
				"id":              row.ID,
				"ticketId":        targetID,
				"targetId":        targetID,
				"bugId":           row.BugID,
				"taskId":          row.TaskID,
				"nodeId":          row.RequirementNodeID,
				"workItemId":      workItemID,
				"spaceId":         spaceID,
				"spaceName":       nullableStringOrEmpty(row.SpaceName),
				"status":          strings.ToLower(firstNonEmpty(row.Status, "active")),
				"artifactType":    artifactType,
				"contextIntent":   contextIntent,
				"contextRole":     contextRole,
				"contextSlotKey":  contextSlotKey,
				"replaceExisting": replaceExisting,
				"sourceVersion":   sourceVersion,
				"sourceTimeMs":    row.UpdatedAt.UTC().UnixMilli(),
				"fileName":        nullableStringOrEmpty(row.FileName),
				"title":           nullableStringOrEmpty(row.Title),
				"format":          row.Format,
				"mimeType":        row.MimeType,
				"sizeBytes":       nullableInt64OrZero(row.SizeBytes),
				"storageObjectId": nullableStringOrEmpty(row.StorageObjectID),
				"checksum":        nullableStringOrEmpty(row.ChecksumSHA256),
				"checksumSha256":  nullableStringOrEmpty(row.ChecksumSHA256),
				"objectKey":       nullableStringOrEmpty(row.ObjectKey),
				"bucket":          nullableStringOrEmpty(row.Bucket),
				"downloadUrl":     artifactURL,
				"artifactUrl":     artifactURL,
				"sourceUrl":       artifactURL,
				"metadata":        metadata,
			}
			scopeMap := map[string]any{"projectId": projectID, "spaceId": spaceID, "requirementId": row.RequirementID, "nodeId": row.RequirementNodeID, "taskId": row.TaskID, "workItemId": workItemID, "bugId": row.BugID, "artifactId": row.ID}
			setWebhookBusinessFields(payload, metadata, scopeMap, nullableStringOrEmpty(row.PrimaryBusinessID), nil)
			if err := publishWebhookSnapshotWithLaneAndLinks(l.ctx, l.svcCtx, "artifact.updated", "artifact", row.ID, unixVersion(row.UpdatedAt), scopeType, scopeID, "artifact", row.ID, scopeMap, payload, map[string]any{
				"artifactUrl": artifactURL,
				"downloadUrl": artifactURL,
				"sourceUrl":   artifactURL,
			}, row.ID, webhookBackfillLane); err != nil {
				return 0, err
			}
		}
		total += len(rows)
		if len(rows) < limit {
			break
		}
	}
	return total, nil
}

type webhookBackfillBusinessLink struct {
	RequirementID string `gorm:"column:requirement_id"`
	BusinessID    string `gorm:"column:business_id"`
}

func (l *WebhookLogic) loadBackfillRequirementBusinessIDs(requirementIDs []string) (map[string][]string, error) {
	result := make(map[string][]string, len(requirementIDs))
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return result, fmt.Errorf("database is not configured")
	}
	ids := uniqueBackfillIDs(requirementIDs)
	if len(ids) == 0 {
		return result, nil
	}
	var rows []webhookBackfillBusinessLink
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("requirement_business").
		Select("requirement_id::text AS requirement_id, business_id::text AS business_id").
		Where("requirement_id IN ?", ids).
		Order("requirement_id, business_id").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		requirementID := strings.TrimSpace(row.RequirementID)
		businessID := strings.TrimSpace(row.BusinessID)
		if requirementID == "" || businessID == "" {
			continue
		}
		result[requirementID] = append(result[requirementID], businessID)
	}
	return result, nil
}

func uniqueBackfillIDs(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func backfillRequirementIDs(rows []webhookBackfillRequirement) []string {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return uniqueBackfillIDs(ids)
}

func backfillNodeIDs(rows []webhookBackfillNode) []string {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.RequirementID)
	}
	return uniqueBackfillIDs(ids)
}

func backfillTaskIDs(rows []webhookBackfillTask) []string {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.RequirementID)
	}
	return uniqueBackfillIDs(ids)
}

func backfillArtifactIDs(rows []webhookBackfillArtifact) []string {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.RequirementID)
	}
	return uniqueBackfillIDs(ids)
}

func normalizeBackfillScope(scope types.WebhookScope) (types.WebhookScope, error) {
	scope.Type = strings.TrimSpace(scope.Type)
	scope.ID = strings.TrimSpace(scope.ID)
	if scope.Type == "" {
		scope.Type = "global"
	}
	switch scope.Type {
	case "global":
		if scope.ID != "" {
			return scope, fmt.Errorf("global backfill scope cannot include id")
		}
	case "space", "project", "requirement_template":
		if scope.ID == "" {
			return scope, fmt.Errorf("%s backfill scope requires id", scope.Type)
		}
	default:
		return scope, fmt.Errorf("unsupported backfill scope: %s", scope.Type)
	}
	return scope, nil
}

func normalizeBackfillEntities(values []string) ([]string, error) {
	if len(values) == 0 {
		return []string{"project", "requirement", "node", "task", "artifact"}, nil
	}
	allowed := map[string]struct{}{"project": {}, "requirement": {}, "node": {}, "task": {}, "artifact": {}}
	seen := map[string]struct{}{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(strings.ToLower(value))
		if value == "" {
			continue
		}
		if _, ok := allowed[value]; !ok {
			return nil, fmt.Errorf("unsupported backfill entity: %s", value)
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("entities is empty")
	}
	return out, nil
}

func applyBackfillProjectScope(query *gorm.DB, scope types.WebhookScope, projectAlias string) *gorm.DB {
	column := func(name string) string { return projectAlias + "." + name }
	if projectAlias == "projects" {
		column = func(name string) string { return name }
	}
	switch scope.Type {
	case "space":
		return query.Where(column("space_id")+" = ?", scope.ID)
	case "project":
		return query.Where(column("id")+" = ?", scope.ID)
	default:
		return query
	}
}

func applyBackfillRequirementScope(query *gorm.DB, scope types.WebhookScope, requirementAlias string, projectAlias string) *gorm.DB {
	switch scope.Type {
	case "space":
		return query.Where(projectAlias+".space_id = ?", scope.ID)
	case "project":
		return query.Where(requirementAlias+".project_id = ?", scope.ID)
	case "requirement_template":
		return query.Where(requirementAlias+".template_id = ?", scope.ID)
	default:
		return query
	}
}

func applyBackfillWorkItemOwnedScope(query *gorm.DB, scope types.WebhookScope) *gorm.DB {
	switch scope.Type {
	case "space":
		return query.Where(`CASE
			WHEN b.id IS NOT NULL THEN CASE
				WHEN b.requirement_id IS NOT NULL THEN bug_requirement_project.space_id::text
				WHEN b.project_id IS NOT NULL THEN bug_project.space_id::text
				ELSE COALESCE(business_scope.space_id::text, parent_business_scope.space_id::text)
			END
			ELSE task_project.space_id::text
		END = ?`, scope.ID)
	case "project":
		return query.Where(`CASE
			WHEN b.id IS NOT NULL THEN CASE
				WHEN b.requirement_id IS NOT NULL THEN bug_requirement.project_id::text
				WHEN b.project_id IS NOT NULL THEN b.project_id::text
				ELSE NULL
			END
			ELSE task_requirement.project_id::text
		END = ?`, scope.ID)
	case "requirement_template":
		return query.Where("CASE WHEN b.id IS NOT NULL THEN bug_requirement.template_id::text ELSE task_requirement.template_id::text END = ?", scope.ID)
	default:
		return query
	}
}

func backfillPublishScope(scope types.WebhookScope, projectID string) (string, string) {
	if scope.Type == "global" {
		return webhookScopeForProject(projectID)
	}
	return scope.Type, scope.ID
}

func backfillArtifactPublishScope(scope types.WebhookScope, spaceID, projectID string) (string, string) {
	if scope.Type == "global" {
		return webhookScopeForSpaceOrProject(spaceID, projectID)
	}
	return scope.Type, scope.ID
}

func normalizeBackfillArtifactType(value string) string {
	if strings.EqualFold(strings.TrimSpace(value), "FINAL") {
		return "FINAL"
	}
	return "DRAFT"
}

func unixVersion(value time.Time) int64 {
	if value.IsZero() {
		return time.Now().UTC().UnixNano()
	}
	return value.UTC().UnixNano()
}

func isCompletedWebhookTaskStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "completed", "success", "done":
		return true
	default:
		return false
	}
}

func nullableInt64OrZero(value sql.NullInt64) int64 {
	if value.Valid {
		return value.Int64
	}
	return 0
}

type webhookBackfillProject struct {
	ID          string
	ProjectKey  string
	Name        string
	Description sql.NullString
	Status      string
	SpaceID     sql.NullString
	BusinessID  sql.NullString
	Priority    sql.NullString
	WikiID      sql.NullString
	UpdatedAt   time.Time
}

type webhookBackfillRequirement struct {
	ID            string
	RequirementNo string
	ProjectID     sql.NullString
	SpaceID       sql.NullString
	BusinessID    sql.NullString
	PmUserID      sql.NullString
	Title         string
	Description   string
	Priority      string
	Status        string
	TemplateID    sql.NullString
	WikiID        sql.NullString
	UpdatedAt     time.Time
}

type webhookBackfillNode struct {
	ID            string
	RequirementID string
	ProjectID     sql.NullString
	SpaceID       sql.NullString
	NodeCode      string
	Title         string
	Description   sql.NullString
	NodeType      string
	Status        string
	SortOrder     int64
	UpdatedAt     time.Time
}

type webhookBackfillTask struct {
	ID                string
	TaskNo            string
	RequirementID     string
	RequirementNodeID string
	WorkItemID        sql.NullString
	ProjectID         sql.NullString
	SpaceID           sql.NullString
	SpaceName         sql.NullString
	BugID             string
	ResultSummary     string
	Status            string
	UpdatedAt         time.Time
}

type webhookBackfillArtifact struct {
	ID                string
	TaskID            string
	RequirementNodeID string
	WorkItemID        sql.NullString
	StorageObjectID   sql.NullString
	RequirementID     string
	ProjectID         sql.NullString
	SpaceID           sql.NullString
	SpaceName         sql.NullString
	BugID             string
	PrimaryBusinessID sql.NullString
	FileName          sql.NullString
	Title             sql.NullString
	ArtifactType      string
	Format            string
	MimeType          string
	SizeBytes         sql.NullInt64
	ChecksumSHA256    sql.NullString
	Status            string
	UpdatedAt         time.Time
	ObjectKey         sql.NullString
	Bucket            sql.NullString
}
