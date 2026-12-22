package repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/webhook"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	storex "github.com/zeromicro/go-zero/core/stores/sqlx"
)

// webhookPublishEnabled 是 webhook outbox 写入的总开关（默认开启）。由启动时
// SetWebhookPublishEnabled 按配置设置；关闭时所有 outbox 写入（CreateEvent /
// insertWebhookEventSQLX）直接 no-op，业务变更不再触发任何 webhook_events 写库。
var webhookPublishEnabled atomic.Bool

func init() { webhookPublishEnabled.Store(true) }

// SetWebhookPublishEnabled 设置 webhook outbox 总开关；false 时彻底不写 webhook_events。
func SetWebhookPublishEnabled(enabled bool) { webhookPublishEnabled.Store(enabled) }

// WebhookPublishEnabled 当前是否允许写 webhook outbox。
func WebhookPublishEnabled() bool { return webhookPublishEnabled.Load() }

const insertWebhookEventSQLXStatement = `insert into webhook_events
			(event_id, event_type, aggregate_type, aggregate_id, object_type, object_id, aggregate_version, scope_type, scope_id, payload, payload_hash, actor_user_id, status, lane, trace_id, correlation_id, causation_id, occurred_at, available_at, created_at)
			values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)
			on conflict (event_type, aggregate_type, aggregate_id, aggregate_version, lane, payload_hash) do nothing`

func insertWebhookEventSQLX(ctx context.Context, conn storex.SqlConn, rec WebhookEventRecord) error {
	if !webhookPublishEnabled.Load() {
		return nil
	}
	if conn == nil || strings.TrimSpace(rec.EventType) == "" || strings.TrimSpace(rec.ObjectID) == "" {
		return nil
	}
	now := time.Now().UTC()
	rec.EventID = firstNonEmpty(rec.EventID, uuid.NewString())
	rec.Status = firstNonEmpty(rec.Status, "pending")
	rec.Lane = firstNonEmpty(rec.Lane, "default")
	rec.TraceID = firstNonEmpty(rec.TraceID, rec.CorrelationID, rec.EventID)
	if rec.OccurredAt.IsZero() {
		rec.OccurredAt = now
	}
	if rec.AvailableAt.IsZero() {
		rec.AvailableAt = now
	}
	rec.CreatedAt = now
	rec.PayloadHash = firstNonEmpty(rec.PayloadHash, sha256HexBytes(rec.Payload))
	_, err := conn.ExecCtx(ctx, insertWebhookEventSQLXStatement,
		rec.EventID, rec.EventType, rec.AggregateType, rec.AggregateID, rec.ObjectType, rec.ObjectID, rec.AggregateVersion, rec.ScopeType, rec.ScopeID, string(rec.Payload), rec.PayloadHash, rec.ActorUserID, rec.Status, rec.Lane, rec.TraceID, rec.CorrelationID, rec.CausationID, rec.OccurredAt, rec.AvailableAt, rec.CreatedAt)
	return err
}

// resolveWebhookSpaceForProject resolves the owning space (id + name) for a
// project. Nexus uses spaceName to resolve/name the workspace; without it
// task/artifact events resolve to workspace_unresolved on the nexus side.
func resolveWebhookSpaceForProject(ctx context.Context, conn storex.SqlConn, projectID string) (string, string) {
	projectID = strings.TrimSpace(projectID)
	if conn == nil || projectID == "" {
		return "", ""
	}
	var row struct {
		SpaceID   string `db:"space_id"`
		SpaceName string `db:"space_name"`
	}
	const query = `select s.id as space_id, s.name as space_name from projects p join spaces s on s.id = p.space_id where p.id = $1 and p.deleted_at is null`
	if err := conn.QueryRowCtx(ctx, &row, query, projectID); err != nil {
		return "", ""
	}
	return strings.TrimSpace(row.SpaceID), strings.TrimSpace(row.SpaceName)
}

type webhookTaskContext struct {
	ProjectID     string `db:"project_id"`
	RequirementID string `db:"requirement_id"`
	NodeID        string `db:"node_id"`
	SpaceID       string `db:"space_id"`
	SpaceName     string `db:"space_name"`
}

type webhookBugWorkItemContext struct {
	BugID         string `db:"bug_id"`
	ProjectID     string `db:"project_id"`
	RequirementID string `db:"requirement_id"`
	SpaceID       string `db:"space_id"`
	SpaceName     string `db:"space_name"`
}

type webhookWorkItemIdentity struct {
	WorkItemType  string `db:"work_item_type"`
	RequirementID string `db:"requirement_id"`
	NodeID        string `db:"node_id"`
}

type webhookWorkItemContext struct {
	WorkItemType  string
	BugID         string
	ProjectID     string
	RequirementID string
	NodeID        string
	SpaceID       string
	SpaceName     string
}

// resolveWebhookTaskContext resolves a task's full requirement/project/space
// context from its id. Artifact callers frequently pass an empty context, which
// would otherwise drop the event to global scope (no subscription matches).
func resolveWebhookTaskContext(ctx context.Context, conn storex.SqlConn, taskID string) (webhookTaskContext, bool) {
	taskID = strings.TrimSpace(taskID)
	if conn == nil || taskID == "" {
		return webhookTaskContext{}, false
	}
	var row webhookTaskContext
	// LEFT JOIN projects/spaces：project_id 为空、project 被软删或 space 缺失时，
	// 仍能解析出 requirement/node/project，避免整段上下文丢失而掉到 global scope。
	const query = `select coalesce(r.project_id::text, '') as project_id, t.requirement_id::text as requirement_id, coalesce(t.requirement_node_id::text, '') as node_id, coalesce(s.id::text, '') as space_id, coalesce(s.name, '') as space_name
from requirement_tasks t
join requirements r on r.id = t.requirement_id
left join projects p on p.id = r.project_id and p.deleted_at is null
left join spaces s on s.id = p.space_id
where t.id = $1`
	if err := conn.QueryRowCtx(ctx, &row, query, taskID); err != nil {
		return webhookTaskContext{}, false
	}
	return row, true
}

// resolveWebhookNodeContext resolves a requirement node's requirement/project/
// space context from its id. Artifacts attached directly to a node (e.g. a
// material uploaded against the node, not produced by a task run) carry only a
// nodeId, so without this they would drop to global scope and never deliver.
func resolveWebhookNodeContext(ctx context.Context, conn storex.SqlConn, nodeID string) (webhookTaskContext, bool) {
	nodeID = strings.TrimSpace(nodeID)
	if conn == nil || nodeID == "" {
		return webhookTaskContext{}, false
	}
	var row webhookTaskContext
	// LEFT JOIN projects/spaces：同 resolveWebhookTaskContext，project/space 缺失时
	// 仍保留 requirement/node/project，避免节点级物料掉到 global scope 零投递。
	const query = `select coalesce(r.project_id::text, '') as project_id, n.requirement_id::text as requirement_id, n.id::text as node_id, coalesce(s.id::text, '') as space_id, coalesce(s.name, '') as space_name
from requirement_nodes n
join requirements r on r.id = n.requirement_id
left join projects p on p.id = r.project_id and p.deleted_at is null
left join spaces s on s.id = p.space_id
where n.id = $1`
	if err := conn.QueryRowCtx(ctx, &row, query, nodeID); err != nil {
		return webhookTaskContext{}, false
	}
	return row, true
}

func resolveWebhookRequirementContext(ctx context.Context, conn storex.SqlConn, requirementID string) (webhookTaskContext, bool, error) {
	requirementID = strings.TrimSpace(requirementID)
	if conn == nil || requirementID == "" {
		return webhookTaskContext{}, false, nil
	}
	var row webhookTaskContext
	const query = `select coalesce(r.project_id::text, '') as project_id,
		r.id::text as requirement_id,
		'' as node_id,
		coalesce(s.id::text, '') as space_id,
		coalesce(s.name, '') as space_name
from requirements r
left join projects p on p.id = r.project_id and p.deleted_at is null
left join spaces s on s.id = p.space_id
where r.id = $1 and r.deleted_at is null
limit 1`
	if err := conn.QueryRowCtx(ctx, &row, query, requirementID); err != nil {
		if errors.Is(err, storex.ErrNotFound) {
			return webhookTaskContext{}, false, nil
		}
		return webhookTaskContext{}, false, fmt.Errorf("resolve requirement webhook context: %w", err)
	}
	if strings.TrimSpace(row.SpaceID) == "" {
		return row, true, fmt.Errorf("resolve requirement webhook context: requirement %s has empty space", requirementID)
	}
	return row, true, nil
}

// resolveWebhookBugContext resolves project/space context from an explicit Bug
// identity or, for execution-task callers, its WorkItem. Explicit bugID wins so
// stale task relations cannot select a different Bug. Bugs do not persist
// space_id directly, so routing must use requirement_id first, otherwise
// project_id, otherwise primary_business_id. CASE is intentional: COALESCE
// would incorrectly fall through when a selected relation is broken.
func resolveWebhookBugContext(ctx context.Context, conn storex.SqlConn, bugID, workItemID string) (webhookBugWorkItemContext, bool, error) {
	bugID = strings.TrimSpace(bugID)
	workItemID = strings.TrimSpace(workItemID)
	if conn == nil || (bugID == "" && workItemID == "") {
		return webhookBugWorkItemContext{}, false, nil
	}
	var row webhookBugWorkItemContext
	const queryBase = `select b.id::text as bug_id,
		coalesce(b.project_id::text, '') as project_id,
		coalesce(b.requirement_id::text, '') as requirement_id,
		case
			when b.requirement_id is not null then coalesce(requirement_space.id::text, '')
			when b.project_id is not null then coalesce(project_space.id::text, '')
			else coalesce(business_space.id::text, parent_business_space.id::text, '')
		end as space_id,
		case
			when b.requirement_id is not null then coalesce(requirement_space.name, '')
			when b.project_id is not null then coalesce(project_space.name, '')
			else coalesce(business_space.name, parent_business_space.name, '')
		end as space_name
from bugs b
left join bug_work_items bwi on bwi.bug_id = b.id
left join projects p on p.id = b.project_id and p.deleted_at is null
left join spaces project_space on project_space.id = p.space_id
left join requirements parent_requirement on parent_requirement.id = b.requirement_id and parent_requirement.deleted_at is null
left join projects requirement_project on requirement_project.id = parent_requirement.project_id and requirement_project.deleted_at is null
left join spaces requirement_space on requirement_space.id = requirement_project.space_id
left join lateral (
	select sb.space_id
	from space_business sb
	where sb.business_id::text = b.primary_business_id::text
	  and sb.deleted_at is null
	order by sb.created_at desc
	limit 1
) business_scope on true
left join spaces business_space on business_space.id = business_scope.space_id
left join lateral (
	select pbi.space_id
	from parent_business_info pbi
	where pbi.business_id::text = b.primary_business_id::text
	   or pbi.id::text = b.primary_business_id::text
	limit 1
) parent_business_scope on true
left join spaces parent_business_space on parent_business_space.id::text = parent_business_scope.space_id
`
	query, selector := queryBase+"where bwi.work_item_id = $1 and b.deleted_at is null\nlimit 1", workItemID
	if bugID != "" {
		query, selector = queryBase+"where b.id = $1 and b.deleted_at is null\nlimit 1", bugID
	}
	if err := conn.QueryRowCtx(ctx, &row, query, selector); err != nil {
		if errors.Is(err, storex.ErrNotFound) {
			return webhookBugWorkItemContext{}, false, nil
		}
		return webhookBugWorkItemContext{}, false, fmt.Errorf("resolve bug webhook context: %w", err)
	}
	if strings.TrimSpace(row.SpaceID) == "" {
		return webhookBugWorkItemContext{}, true, fmt.Errorf("resolve bug webhook context: bug %s has empty canonical space", row.BugID)
	}
	return row, true, nil
}

// resolveWebhookWorkItemContext first reads the WorkItem's own type. A
// work_item_id is not a Bug identity: requirement WorkItems and Bug WorkItems
// share the same table and must follow different ownership chains.
func resolveWebhookWorkItemContext(ctx context.Context, conn storex.SqlConn, workItemID string) (webhookWorkItemContext, bool, error) {
	workItemID = strings.TrimSpace(workItemID)
	if conn == nil || workItemID == "" {
		return webhookWorkItemContext{}, false, nil
	}
	var identity webhookWorkItemIdentity
	const query = `select coalesce(work_item_type, '') as work_item_type,
		coalesce(requirement_id::text, '') as requirement_id,
		coalesce(requirement_node_id::text, '') as node_id
from work_items
where id = $1
limit 1`
	if err := conn.QueryRowCtx(ctx, &identity, query, workItemID); err != nil {
		if errors.Is(err, storex.ErrNotFound) {
			return webhookWorkItemContext{}, false, nil
		}
		return webhookWorkItemContext{}, false, fmt.Errorf("resolve work item webhook identity: %w", err)
	}

	workItemType := strings.ToLower(strings.TrimSpace(identity.WorkItemType))
	if workItemType == "bug" {
		bugContext, ok, err := resolveWebhookBugContext(ctx, conn, "", workItemID)
		if err != nil {
			return webhookWorkItemContext{}, true, err
		}
		if !ok {
			return webhookWorkItemContext{}, true, fmt.Errorf("resolve work item webhook context: Bug WorkItem %s has no active Bug relation", workItemID)
		}
		return webhookWorkItemContext{
			WorkItemType:  workItemType,
			BugID:         strings.TrimSpace(bugContext.BugID),
			ProjectID:     strings.TrimSpace(bugContext.ProjectID),
			RequirementID: strings.TrimSpace(bugContext.RequirementID),
			SpaceID:       strings.TrimSpace(bugContext.SpaceID),
			SpaceName:     strings.TrimSpace(bugContext.SpaceName),
		}, true, nil
	}

	requirementID := strings.TrimSpace(identity.RequirementID)
	if requirementID == "" {
		return webhookWorkItemContext{}, true, fmt.Errorf("resolve work item webhook context: non-Bug WorkItem %s has no requirement", workItemID)
	}
	requirementContext, ok, err := resolveWebhookRequirementContext(ctx, conn, requirementID)
	if err != nil {
		return webhookWorkItemContext{}, true, err
	}
	if !ok {
		return webhookWorkItemContext{}, true, fmt.Errorf("resolve work item webhook context: requirement %s not found", requirementID)
	}
	return webhookWorkItemContext{
		WorkItemType:  firstNonEmpty(workItemType, "requirement"),
		ProjectID:     strings.TrimSpace(requirementContext.ProjectID),
		RequirementID: requirementID,
		NodeID:        strings.TrimSpace(identity.NodeID),
		SpaceID:       strings.TrimSpace(requirementContext.SpaceID),
		SpaceName:     strings.TrimSpace(requirementContext.SpaceName),
	}, true, nil
}

func insertTaskWebhookEvent(ctx context.Context, conn storex.SqlConn, task types.Task, projectID string, eventType string) error {
	spaceID, spaceName := resolveWebhookSpaceForProject(ctx, conn, projectID)
	if strings.TrimSpace(task.WorkItemID) != "" {
		workItemContext, ok, err := resolveWebhookWorkItemContext(ctx, conn, task.WorkItemID)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("resolve task webhook context: work item %s not found", task.WorkItemID)
		}
		if workItemContext.WorkItemType == "bug" {
			// A Bug WorkItem is the task's authoritative owner. Its Space must
			// follow the Bug ownership chain, even when the task carries stale
			// requirement fields.
			projectID = strings.TrimSpace(workItemContext.ProjectID)
			task.RequirementID = strings.TrimSpace(workItemContext.RequirementID)
			task.RequirementNodeID = strings.TrimSpace(workItemContext.NodeID)
			spaceID, spaceName = strings.TrimSpace(workItemContext.SpaceID), strings.TrimSpace(workItemContext.SpaceName)
		} else {
			// Requirement lifecycle tasks may retain an older WorkItem link after
			// the WorkItem moves. Keep the task's explicit owner and use the
			// WorkItem only to fill fields that the task does not persist.
			if strings.TrimSpace(task.RequirementID) == "" {
				task.RequirementID = strings.TrimSpace(workItemContext.RequirementID)
				projectID = firstNonEmpty(strings.TrimSpace(projectID), strings.TrimSpace(workItemContext.ProjectID))
				if spaceID == "" {
					spaceID, spaceName = strings.TrimSpace(workItemContext.SpaceID), strings.TrimSpace(workItemContext.SpaceName)
				}
			}
			if strings.TrimSpace(task.RequirementNodeID) == "" {
				task.RequirementNodeID = strings.TrimSpace(workItemContext.NodeID)
			}
		}
	}
	event, err := buildTaskWebhookEventRecord(task, projectID, spaceID, spaceName, eventType)
	if err != nil {
		return err
	}
	return insertWebhookEventSQLX(ctx, conn, event)
}

func buildTaskWebhookEventRecord(task types.Task, projectID string, spaceID string, spaceName string, eventType string) (WebhookEventRecord, error) {
	if strings.TrimSpace(task.ID) == "" {
		return WebhookEventRecord{}, nil
	}
	now := time.Now().UTC()
	scopeType, scopeID := "global", ""
	if strings.TrimSpace(spaceID) != "" {
		scopeType, scopeID = "space", strings.TrimSpace(spaceID)
	} else {
		scopeType, scopeID = webhookScopeForProjectID(projectID)
	}
	eventID := uuid.NewString()
	version := webhookEventVersion(task.UpdatedAt, now)
	envelope := webhook.CodriveEnvelope{
		EventID:    eventID,
		EventType:  eventType,
		OccurredAt: now.Format(time.RFC3339),
		Source: map[string]any{
			"provider":    "codrive",
			"environment": webhookRepoEnvironment(),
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
			"id":             task.ID,
			"requirementId":  task.RequirementID,
			"nodeId":         task.RequirementNodeID,
			"spaceId":        spaceID,
			"spaceName":      spaceName,
			"cardId":         task.CardID,
			"title":          task.SkillDisplayName,
			"description":    task.Summary,
			"status":         task.Status,
			"statusNote":     task.StatusNote,
			"skillId":        task.SkillID,
			"skillIds":       task.SkillIDs,
			"skillKey":       task.SkillKey,
			"skillName":      task.SkillName,
			"skills":         task.Skills,
			"agentId":        task.AgentID,
			"expectedOutput": task.ExpectedOutput,
			"resultTextHash": sha256HexBytes([]byte(task.ResultText)),
			"resultSummary":  task.Summary,
			"artifactIds":    artifactIDsFromTaskRecord(task),
			"createdAt":      task.CreatedAt,
			"updatedAt":      task.UpdatedAt,
			"startedAt":      task.StartedAt,
			"completedAt":    task.CompletedAt,
			"failedAt":       task.FailedAt,
			"workspaceHint":  task.WorkspaceHint,
			"metadata": map[string]any{
				"codriveProjectId":     projectID,
				"codriveRequirementId": task.RequirementID,
				"codriveNodeId":        task.RequirementNodeID,
				"codriveTaskId":        task.ID,
				"codriveWorkItemId":    task.WorkItemID,
				"codriveSpaceId":       spaceID,
				"codriveSpaceName":     spaceName,
			},
		},
		Links: map[string]any{},
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return WebhookEventRecord{}, err
	}
	return WebhookEventRecord{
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
	}, nil
}

func insertArtifactWebhookEvent(ctx context.Context, conn storex.SqlConn, artifact ArtifactRecord, eventContext ArtifactWebhookContext, eventType string) error {
	if agentMissionArtifactUsesRequestEvents(ctx) {
		return nil
	}
	if !WebhookPublishEnabled() {
		return nil
	}
	taskID := firstNonEmpty(strings.TrimSpace(eventContext.TaskID), strings.TrimSpace(artifact.TaskID))
	workItemID := firstNonEmpty(strings.TrimSpace(eventContext.WorkItemID), strings.TrimSpace(artifact.WorkItemID))
	spaceID, spaceName := "", ""
	bugID := strings.TrimSpace(eventContext.BugID)
	ownerResolved := false
	if bugID != "" {
		bugContext, ok, err := resolveWebhookBugContext(ctx, conn, bugID, "")
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("resolve artifact webhook context: Bug %s not found", bugID)
		}
		bugID = strings.TrimSpace(bugContext.BugID)
		eventContext.ProjectID = strings.TrimSpace(bugContext.ProjectID)
		eventContext.RequirementID = strings.TrimSpace(bugContext.RequirementID)
		eventContext.RequirementNodeID = ""
		spaceID, spaceName = strings.TrimSpace(bugContext.SpaceID), strings.TrimSpace(bugContext.SpaceName)
		ownerResolved = true
	} else if workItemID != "" {
		workItemContext, ok, err := resolveWebhookWorkItemContext(ctx, conn, workItemID)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("resolve artifact webhook context: work item %s not found", workItemID)
		}
		if workItemContext.WorkItemType == "bug" {
			bugID = strings.TrimSpace(workItemContext.BugID)
			eventContext.ProjectID = strings.TrimSpace(workItemContext.ProjectID)
			eventContext.RequirementID = strings.TrimSpace(workItemContext.RequirementID)
			eventContext.RequirementNodeID = strings.TrimSpace(workItemContext.NodeID)
			spaceID, spaceName = strings.TrimSpace(workItemContext.SpaceID), strings.TrimSpace(workItemContext.SpaceName)
		} else {
			explicitRequirementID := strings.TrimSpace(eventContext.RequirementID)
			if explicitRequirementID == "" {
				eventContext.ProjectID = firstNonEmpty(strings.TrimSpace(eventContext.ProjectID), strings.TrimSpace(workItemContext.ProjectID))
				eventContext.RequirementID = strings.TrimSpace(workItemContext.RequirementID)
				spaceID, spaceName = strings.TrimSpace(workItemContext.SpaceID), strings.TrimSpace(workItemContext.SpaceName)
			} else if explicitRequirementID == strings.TrimSpace(workItemContext.RequirementID) {
				eventContext.ProjectID = firstNonEmpty(strings.TrimSpace(eventContext.ProjectID), strings.TrimSpace(workItemContext.ProjectID))
				spaceID, spaceName = strings.TrimSpace(workItemContext.SpaceID), strings.TrimSpace(workItemContext.SpaceName)
			} else if strings.TrimSpace(eventContext.ProjectID) == "" {
				// The WorkItem has moved to another Requirement. Resolve the
				// artifact's explicit Requirement instead of borrowing the
				// WorkItem's current Project/Space.
				requirementContext, found, resolveErr := resolveWebhookRequirementContext(ctx, conn, explicitRequirementID)
				if resolveErr != nil {
					return resolveErr
				}
				if !found {
					return fmt.Errorf("resolve artifact webhook context: requirement %s not found", explicitRequirementID)
				}
				eventContext.ProjectID = strings.TrimSpace(requirementContext.ProjectID)
				spaceID, spaceName = strings.TrimSpace(requirementContext.SpaceID), strings.TrimSpace(requirementContext.SpaceName)
			}
			eventContext.RequirementNodeID = firstNonEmpty(strings.TrimSpace(eventContext.RequirementNodeID), strings.TrimSpace(workItemContext.NodeID))
		}
		ownerResolved = true
	}

	// Artifacts without an explicit Bug/WorkItem owner may still inherit their
	// webhook routing context from a requirement task or node.
	if !ownerResolved && (strings.TrimSpace(eventContext.ProjectID) == "" || strings.TrimSpace(eventContext.RequirementID) == "") {
		if tc, ok := resolveWebhookTaskContext(ctx, conn, taskID); ok {
			eventContext.ProjectID = firstNonEmpty(strings.TrimSpace(eventContext.ProjectID), tc.ProjectID)
			eventContext.RequirementID = firstNonEmpty(strings.TrimSpace(eventContext.RequirementID), tc.RequirementID)
			eventContext.RequirementNodeID = firstNonEmpty(strings.TrimSpace(eventContext.RequirementNodeID), tc.NodeID)
			spaceID, spaceName = tc.SpaceID, tc.SpaceName
		}
	}
	// Artifacts uploaded directly against a node have no owning task, so the
	// task lookup above resolves nothing. Fall back to resolving the missing
	// context (and the space) from the node itself.
	if !ownerResolved && (strings.TrimSpace(eventContext.ProjectID) == "" || strings.TrimSpace(eventContext.RequirementID) == "") {
		nodeID := firstNonEmpty(strings.TrimSpace(eventContext.RequirementNodeID), strings.TrimSpace(artifact.RequirementNodeID))
		if nc, ok := resolveWebhookNodeContext(ctx, conn, nodeID); ok {
			eventContext.ProjectID = firstNonEmpty(strings.TrimSpace(eventContext.ProjectID), nc.ProjectID)
			eventContext.RequirementID = firstNonEmpty(strings.TrimSpace(eventContext.RequirementID), nc.RequirementID)
			eventContext.RequirementNodeID = firstNonEmpty(strings.TrimSpace(eventContext.RequirementNodeID), nc.NodeID)
			if spaceID == "" {
				spaceID, spaceName = nc.SpaceID, nc.SpaceName
			}
		}
	}
	if spaceID == "" {
		spaceID, spaceName = resolveWebhookSpaceForProject(ctx, conn, eventContext.ProjectID)
	}
	eventContext.TaskID = taskID
	eventContext.WorkItemID = workItemID
	eventContext.BugID = bugID
	// Artifacts do not persist business/domain ownership. Their requirement,
	// task, work item, or bug context is routing context only and must never be
	// copied into the artifact event as business fields.
	eventContext.BusinessID = ""
	eventContext.BusinessIDs = nil
	sequence, err := nextArtifactWebhookEventSequence(ctx, conn, artifact.ID)
	if err != nil {
		return err
	}
	artifact.EventSequence = sequence
	duplicate, err := artifactWebhookEventAlreadyExists(ctx, conn, artifact, eventContext, spaceID, eventType, taskID)
	if err != nil {
		return err
	}
	if duplicate {
		return nil
	}
	event, err := buildArtifactWebhookEventRecord(artifact, eventContext, spaceID, spaceName, eventType, bugID)
	if err != nil {
		return err
	}
	return insertWebhookEventSQLX(ctx, conn, event)
}

type artifactWebhookEventDedupRow struct {
	DownloadURL string `db:"download_url"`
	SpaceID     string `db:"space_id"`
}

func artifactWebhookEventAlreadyExists(ctx context.Context, conn storex.SqlConn, artifact ArtifactRecord, eventContext ArtifactWebhookContext, spaceID, eventType, taskID string) (bool, error) {
	contentVersionHash := artifactContentVersionHash(artifact)
	if conn == nil || strings.TrimSpace(artifact.ID) == "" || strings.TrimSpace(eventType) == "" || contentVersionHash == "" {
		return false, nil
	}
	var row artifactWebhookEventDedupRow
	const query = `select payload #>> '{payload,downloadUrl}' as download_url,
		coalesce(payload #>> '{scope,spaceId}', payload #>> '{payload,spaceId}', '') as space_id
	from webhook_events
	where event_type = $1
	  and aggregate_type = 'artifact'
	  and aggregate_id = $2
	  and payload #>> '{payload,contentVersionHash}' = $3
	  and payload #>> '{payload,artifactType}' = $4
	order by aggregate_version desc, id desc
	limit 1`
	err := conn.QueryRowCtx(ctx, &row, query, strings.TrimSpace(eventType), strings.TrimSpace(artifact.ID), contentVersionHash, firstNonEmptyArtifactType(artifact.ArtifactType))
	if err != nil {
		if errors.Is(err, storex.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	desiredURL := firstNonEmpty(
		strings.TrimSpace(eventContext.DownloadURL),
		strings.TrimSpace(eventContext.ArtifactURL),
		strings.TrimSpace(eventContext.SourceURL),
		artifactDownloadPath(taskID, artifact.ID),
	)
	// A previously accepted artifact event may be unroutable because it was
	// emitted before the owning Bug's business space could be resolved. Allow a
	// later ensure/backfill call to create one corrected event for that context.
	if strings.TrimSpace(row.SpaceID) == "" && strings.TrimSpace(spaceID) != "" {
		return false, nil
	}
	// A relative URL cannot improve an existing event.  If a later caller has
	// a presigned absolute URL, allow one context-upgrade event through.
	return !isAbsoluteWebhookURL(desiredURL) || isAbsoluteWebhookURL(row.DownloadURL), nil
}

func isAbsoluteWebhookURL(value string) bool {
	parsed, err := url.Parse(strings.TrimSpace(value))
	return err == nil && parsed.Scheme != "" && parsed.Host != ""
}

// nextArtifactWebhookEventSequence reuses the existing webhook outbox as the
// durable lifecycle counter. It deliberately does not require a new column
// on task_artifacts: the transaction-level advisory lock serializes mutations
// for one artifact. Include the legacy aggregate_version floor so the first
// sequenced event cannot restart at 1 after timestamp-based events already
// exist for the artifact.
func nextArtifactWebhookEventSequence(ctx context.Context, conn storex.SqlConn, artifactID string) (int64, error) {
	artifactID = strings.TrimSpace(artifactID)
	if conn == nil || artifactID == "" {
		return 1, nil
	}
	var sequence int64
	const lockQuery = `select 1
	from (select pg_advisory_xact_lock(hashtextextended($1, 0))) as artifact_lock`
	var locked int
	if err := conn.QueryRowCtx(ctx, &locked, lockQuery, artifactID); err != nil {
		return 0, err
	}
	const sequenceQuery = `select greatest(
		coalesce(max(case
			when payload #>> '{object,eventSequence}' ~ '^[0-9]+$'
			then (payload #>> '{object,eventSequence}')::bigint
			else 0
		end), 0),
		coalesce(max(aggregate_version), 0)
	) + 1
	from webhook_events
	where aggregate_type = 'artifact' and aggregate_id = $1`
	if err := conn.QueryRowCtx(ctx, &sequence, sequenceQuery, artifactID); err != nil {
		return 0, err
	}
	if sequence < 1 {
		return 1, nil
	}
	return sequence, nil
}

func buildArtifactWebhookEventRecord(artifact ArtifactRecord, eventContext ArtifactWebhookContext, spaceID string, spaceName string, eventType string, bugIDs ...string) (WebhookEventRecord, error) {
	if strings.TrimSpace(artifact.ID) == "" {
		return WebhookEventRecord{}, nil
	}
	now := time.Now().UTC()
	eventSequence := artifact.EventSequence
	sourceTimeMs := now.UnixMilli()
	eventTimeVersion := webhookEventVersion(firstNonZeroInt64(artifact.UpdatedAt, artifact.CreatedAt, now.Unix()), now)
	aggregateVersion := eventTimeVersion
	if eventSequence > 0 {
		// The outbox aggregate version remains monotonic with the durable
		// sequence, but this sequence is not a provider/source version.
		aggregateVersion = eventSequence
	}
	sourceVersion := artifactWebhookSourceVersion(artifact, eventType, eventTimeVersion)
	contentVersionHash := artifactContentVersionHash(artifact)
	status := "active"
	if strings.HasSuffix(eventType, ".deleted") {
		status = "deleted"
	}
	taskID := firstNonEmpty(strings.TrimSpace(eventContext.TaskID), strings.TrimSpace(artifact.TaskID))
	nodeID := firstNonEmpty(strings.TrimSpace(eventContext.RequirementNodeID), strings.TrimSpace(artifact.RequirementNodeID))
	workItemID := firstNonEmpty(strings.TrimSpace(eventContext.WorkItemID), strings.TrimSpace(artifact.WorkItemID))
	bugID := strings.TrimSpace(eventContext.BugID)
	if len(bugIDs) > 0 {
		bugID = firstNonEmpty(strings.TrimSpace(bugIDs[0]), bugID)
	}
	scopeType, scopeID := "global", ""
	if strings.TrimSpace(spaceID) != "" {
		scopeType, scopeID = "space", strings.TrimSpace(spaceID)
	} else {
		scopeType, scopeID = webhookScopeForProjectID(eventContext.ProjectID)
	}
	eventID := uuid.NewString()
	artifactType := firstNonEmptyArtifactType(artifact.ArtifactType)
	targetID := firstNonEmpty(bugID, workItemID)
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
	internalArtifactURL := artifactDownloadPath(taskID, artifact.ID)
	downloadURL := firstNonEmpty(strings.TrimSpace(eventContext.DownloadURL), strings.TrimSpace(eventContext.ArtifactURL), strings.TrimSpace(eventContext.SourceURL), internalArtifactURL)
	artifactURL := firstNonEmpty(strings.TrimSpace(eventContext.ArtifactURL), downloadURL)
	sourceURL := firstNonEmpty(strings.TrimSpace(eventContext.SourceURL), downloadURL)
	payload := map[string]any{
		"id":                 artifact.ID,
		"ticketId":           targetID,
		"targetId":           targetID,
		"bugId":              bugID,
		"taskId":             taskID,
		"nodeId":             nodeID,
		"workItemId":         workItemID,
		"spaceId":            spaceID,
		"spaceName":          spaceName,
		"status":             status,
		"artifactType":       artifactType,
		"sourceVersion":      sourceVersion,
		"sourceTimeMs":       sourceTimeMs,
		"eventSequence":      eventSequence,
		"lifecycleVersion":   eventSequence,
		"contentVersionHash": contentVersionHash,
		"contextIntent":      contextIntent,
		"contextRole":        contextRole,
		"contextSlotKey":     contextSlotKey,
		"replaceExisting":    replaceExisting,
		"fileName":           artifact.FileName,
		"title":              artifact.Title,
		"format":             artifact.Format,
		"mimeType":           artifact.MimeType,
		"sizeBytes":          artifact.SizeBytes,
		"checksum":           artifact.ChecksumSHA256,
		"checksumSha256":     artifact.ChecksumSHA256,
		"storageObjectId":    artifact.StorageObjectID,
		"objectKey":          artifact.ObjectKey,
		"bucket":             artifact.Bucket,
		"downloadUrl":        downloadURL,
		"artifactUrl":        artifactURL,
		"sourceUrl":          sourceURL,
		"metadata": map[string]any{
			"codriveProjectId":       eventContext.ProjectID,
			"codriveRequirementId":   eventContext.RequirementID,
			"codriveNodeId":          nodeID,
			"codriveTaskId":          taskID,
			"codriveWorkItemId":      workItemID,
			"codriveBugId":           bugID,
			"codriveArtifactId":      artifact.ID,
			"codriveStorageObjectId": artifact.StorageObjectID,
			"objectKey":              artifact.ObjectKey,
			"bucket":                 artifact.Bucket,
			"sourceVersion":          sourceVersion,
			"sourceTimeMs":           sourceTimeMs,
			"eventSequence":          eventSequence,
			"lifecycleVersion":       eventSequence,
			"contentVersionHash":     contentVersionHash,
			"checksum":               artifact.ChecksumSHA256,
			"checksumSha256":         artifact.ChecksumSHA256,
			"artifactType":           artifactType,
			"contextIntent":          contextIntent,
			"contextRole":            contextRole,
			"contextSlotKey":         contextSlotKey,
			"replaceExisting":        replaceExisting,
			"codriveSpaceId":         spaceID,
			"codriveSpaceName":       spaceName,
		},
	}
	markRepoWebhookDeletePayload(eventType, payload)
	envelope := webhook.CodriveEnvelope{
		EventID:    eventID,
		EventType:  eventType,
		OccurredAt: now.Format(time.RFC3339Nano),
		Source: map[string]any{
			"provider":    "codrive",
			"environment": webhookRepoEnvironment(),
			"version":     "1",
		},
		Actor: map[string]any{"type": "system"},
		Scope: map[string]any{
			"projectId":     eventContext.ProjectID,
			"spaceId":       spaceID,
			"requirementId": eventContext.RequirementID,
			"nodeId":        nodeID,
			"taskId":        taskID,
			"workItemId":    workItemID,
			"bugId":         bugID,
			"artifactId":    artifact.ID,
		},
		Object: map[string]any{
			"type": "artifact",
			"id":   artifact.ID,
			// Nexus maps Object.version to the provider sourceVersion. Keep the
			// lifecycle sequence in its dedicated field instead of exposing 1/2
			// as the business version.
			"version":       sourceVersion,
			"sourceVersion": sourceVersion,
			"sourceTimeMs":  sourceTimeMs,
			"eventSequence": eventSequence,
		},
		Payload: payload,
		Links: map[string]any{
			"artifactUrl": artifactURL,
			"downloadUrl": downloadURL,
			"sourceUrl":   sourceURL,
		},
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return WebhookEventRecord{}, err
	}
	return WebhookEventRecord{
		EventID:          eventID,
		EventType:        eventType,
		AggregateType:    "artifact",
		AggregateID:      artifact.ID,
		ObjectType:       "artifact",
		ObjectID:         artifact.ID,
		AggregateVersion: aggregateVersion,
		ScopeType:        scopeType,
		ScopeID:          scopeID,
		Payload:          raw,
		CorrelationID:    artifact.ID,
		OccurredAt:       now,
		AvailableAt:      now,
	}, nil
}

func artifactDownloadPath(taskID, artifactID string) string {
	artifactID = strings.TrimSpace(artifactID)
	if artifactID == "" {
		return ""
	}
	return "/internal/v1/artifacts/" + url.PathEscape(artifactID) + "/content"
}

func insertMaterialLinkWebhookEventSQLX(ctx context.Context, conn storex.SqlConn, requirementRow *model.Requirements, nodeRow *model.RequirementNodes, assetRow *model.RequirementAssets, documentRow *model.Documents) error {
	event, err := buildMaterialLinkWebhookEventRecord(requirementRow, nodeRow, assetRow, documentRow)
	if err != nil {
		return err
	}
	return insertWebhookEventSQLX(ctx, conn, event)
}

func buildMaterialLinkWebhookEventRecord(requirementRow *model.Requirements, nodeRow *model.RequirementNodes, assetRow *model.RequirementAssets, documentRow *model.Documents) (WebhookEventRecord, error) {
	if requirementRow == nil || nodeRow == nil || assetRow == nil || strings.TrimSpace(assetRow.Id) == "" {
		return WebhookEventRecord{}, nil
	}
	now := time.Now().UTC()
	projectID := nullableString(requirementRow.ProjectId)
	documentID := nullableString(assetRow.DocumentId)
	title := strings.TrimSpace(assetRow.Title)
	if documentRow != nil {
		documentID = firstNonEmpty(documentID, strings.TrimSpace(documentRow.Id))
		title = firstNonEmpty(title, strings.TrimSpace(documentRow.Title))
	}
	version := webhookEventVersion(firstNonZeroInt64(assetRow.UpdatedAt.UTC().Unix(), requirementRow.UpdatedAt.UTC().Unix(), now.Unix()), now)
	scopeType, scopeID := webhookScopeForProjectID(projectID)
	eventID := uuid.NewString()
	envelope := webhook.CodriveEnvelope{
		EventID:    eventID,
		EventType:  "requirement.material_link_changed",
		OccurredAt: now.Format(time.RFC3339),
		Source: map[string]any{
			"provider":    "codrive",
			"environment": webhookRepoEnvironment(),
			"version":     "1",
		},
		Actor: map[string]any{"type": "system"},
		Scope: map[string]any{
			"projectId":      projectID,
			"requirementId":  requirementRow.Id,
			"nodeId":         strings.TrimSpace(nodeRow.Id),
			"taskId":         nullableString(assetRow.RequirementTaskId),
			"documentId":     documentID,
			"materialLinkId": assetRow.Id,
		},
		Object: map[string]any{
			"type":    "material_link",
			"id":      assetRow.Id,
			"version": version,
		},
		Payload: map[string]any{
			"id":             assetRow.Id,
			"materialLinkId": assetRow.Id,
			"requirementId":  requirementRow.Id,
			"nodeId":         strings.TrimSpace(nodeRow.Id),
			"taskId":         nullableString(assetRow.RequirementTaskId),
			"documentId":     documentID,
			"assetType":      assetRow.AssetType,
			"title":          title,
			"name":           title,
			"status":         "active",
			"metadata": map[string]any{
				"codriveProjectId":      projectID,
				"codriveRequirementId":  requirementRow.Id,
				"codriveNodeId":         strings.TrimSpace(nodeRow.Id),
				"codriveTaskId":         nullableString(assetRow.RequirementTaskId),
				"codriveDocumentId":     documentID,
				"codriveMaterialLinkId": assetRow.Id,
			},
		},
		Links: map[string]any{
			"requirement": map[string]any{"type": "ticket", "id": requirementRow.Id},
			"node":        map[string]any{"type": "requirement_node", "id": strings.TrimSpace(nodeRow.Id)},
			"material":    map[string]any{"type": "document", "id": documentID, "source": assetRow.SourceType},
		},
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return WebhookEventRecord{}, err
	}
	return WebhookEventRecord{
		EventID:          eventID,
		EventType:        "requirement.material_link_changed",
		AggregateType:    "material_link",
		AggregateID:      assetRow.Id,
		ObjectType:       "material_link",
		ObjectID:         assetRow.Id,
		AggregateVersion: version,
		ScopeType:        scopeType,
		ScopeID:          scopeID,
		Payload:          raw,
		CorrelationID:    assetRow.Id,
		OccurredAt:       now,
		AvailableAt:      now,
	}, nil
}

func webhookScopeForProjectID(projectID string) (string, string) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return "global", ""
	}
	return "project", projectID
}

func webhookEventVersion(value int64, now time.Time) int64 {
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

const artifactWebhookSourceVersionMax int64 = 2_147_483_647
const artifactWebhookSourceVersionSuffixWindow int64 = 4096

func artifactWebhookSourceVersion(artifact ArtifactRecord, eventType string, fallbackVersion int64) int64 {
	base := compactArtifactWebhookSourceVersion(firstNonZeroInt64(artifact.UpdatedAt, artifact.CreatedAt, fallbackVersion))
	identity := artifactWebhookVersionIdentity(artifact, eventType)
	if identity == "" {
		return base
	}
	suffix := artifactSourceVersionSuffix(identity)
	if base > artifactWebhookSourceVersionMax-artifactWebhookSourceVersionSuffixWindow {
		base = artifactWebhookSourceVersionMax - artifactWebhookSourceVersionSuffixWindow
	}
	return base + suffix
}

func compactArtifactWebhookSourceVersion(value int64) int64 {
	if value <= 0 {
		return 1
	}
	normalized := value
	for normalized > artifactWebhookSourceVersionMax {
		next := normalized / 1000
		if next == normalized {
			break
		}
		normalized = next
	}
	if normalized < 1 {
		return 1
	}
	if normalized > artifactWebhookSourceVersionMax {
		return artifactWebhookSourceVersionMax
	}
	return normalized
}

func artifactContentVersionHash(artifact ArtifactRecord) string {
	identity := artifactContentVersionIdentity(artifact)
	if identity == "" {
		return ""
	}
	return sha256HexBytes([]byte(identity))
}

func artifactWebhookVersionIdentity(artifact ArtifactRecord, eventType string) string {
	fields := []string{
		"event:" + strings.TrimSpace(eventType),
		"artifact:" + strings.TrimSpace(artifact.ID),
		"artifactType:" + firstNonEmptyArtifactType(artifact.ArtifactType),
		"format:" + strings.TrimSpace(artifact.Format),
		"mimeType:" + strings.TrimSpace(artifact.MimeType),
		"fileName:" + strings.TrimSpace(artifact.FileName),
		"title:" + strings.TrimSpace(artifact.Title),
		"content:" + artifactContentVersionIdentity(artifact),
	}
	return strings.Join(fields, "|")
}

func artifactContentVersionIdentity(artifact ArtifactRecord) string {
	if checksum := strings.TrimSpace(artifact.ChecksumSHA256); checksum != "" {
		return "sha256:" + checksum
	}
	return strings.Join([]string{
		"storageObject:" + strings.TrimSpace(artifact.StorageObjectID),
		"objectKey:" + strings.TrimSpace(artifact.ObjectKey),
		"bucket:" + strings.TrimSpace(artifact.Bucket),
	}, "|")
}

func artifactSourceVersionSuffix(identity string) int64 {
	sum := sha256.Sum256([]byte(identity))
	return int64((int(sum[0])<<8 | int(sum[1])) % int(artifactWebhookSourceVersionSuffixWindow))
}

func webhookRepoEnvironment() string {
	for _, key := range []string{"CODRIVE_ENV", "AICP_ENV", "APP_ENV", "GO_ZERO_ENV"} {
		mode := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
		switch mode {
		case "prod", "production":
			return "prod"
		case "staging", "stage", "pre", "preprod":
			return "staging"
		case "":
			continue
		default:
			return mode
		}
	}
	return "local"
}

func markRepoWebhookDeletePayload(eventType string, payload map[string]any) {
	if payload == nil || !strings.HasSuffix(strings.TrimSpace(eventType), ".deleted") {
		return
	}
	payload["status"] = firstNonEmpty(stringValue(payload["status"]), "deleted")
	payload["deleted"] = true
	payload["archived"] = true
}

func artifactIDsFromTaskRecord(task types.Task) []string {
	ids := make([]string, 0, len(task.Attachments))
	for _, attachment := range task.Attachments {
		if strings.TrimSpace(attachment.ID) != "" {
			ids = append(ids, strings.TrimSpace(attachment.ID))
		}
	}
	return ids
}

func firstNonZeroInt64(values ...int64) int64 {
	for _, value := range values {
		if value != 0 {
			return value
		}
	}
	return 0
}

func sha256HexBytes(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}
