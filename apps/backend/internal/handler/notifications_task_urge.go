package handler

import (
	"context"
	"slices"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
)

const taskUrgeNotificationPrefix = "task_urge:"

type notificationTaskUrgeRow struct {
	ID, WorkItemID, RequirementID, RequirementNo, RequirementTitle string
	TaskTitle, TaskNo, TaskStatus, NodeCode                        string
	ProjectID, ProjectName, SpaceID                                string
	AuthorID, Author, AvatarURL                                    string
	CreatedAt                                                      time.Time
	Read                                                           bool
}

// Read only the original recipient's recent urges. Each urge is an independent
// event; task reassignment must never transfer an earlier recipient's inbox.
// A non-nil targets slice scopes reads by primary key, including snapshot pages.
func notificationTaskUrges(ctx context.Context, s *svc.ServiceContext, user string, targets []notifications.Target) ([]notifications.Group, error) {
	groups, err := notificationTaskUrgeCandidates(ctx, s, user, targets, false)
	if err != nil {
		return nil, err
	}
	return notificationVisibleUrges(ctx, s, groups)
}

func notificationVisibleUrges(ctx context.Context, s *svc.ServiceContext, groups []notifications.Group) ([]notifications.Group, error) {
	requirements := make([]string, 0, len(groups))
	for _, group := range groups {
		requirements = append(requirements, group.RequirementID)
	}
	// A recipient must still have access to the associated requirement.
	visible, err := batchWorkbenchRequirementVisibilityWithReader(ctx, s, requirements, &workbenchObjectReader{service: s, permissionOnly: true})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(groups, func(group notifications.Group) bool { return !visible[group.RequirementID] }), nil
}

func notificationTaskUrgeCandidates(ctx context.Context, s *svc.ServiceContext, user string, targets []notifications.Target, compact bool) ([]notifications.Group, error) {
	ids := []string{}
	if targets != nil {
		for _, t := range targets {
			if strings.HasPrefix(t.ID, taskUrgeNotificationPrefix) {
				id := strings.TrimPrefix(t.ID, taskUrgeNotificationPrefix)
				if isNonNilUUID(id) {
					ids = append(ids, id)
				}
			}
		}
		if len(ids) == 0 {
			return nil, nil
		}
	}
	where := ""
	args := []any{user, time.Now().UTC().Add(-7 * 24 * time.Hour)}
	if targets != nil {
		where = " AND u.id IN ?"
		args = append(args, ids)
	}
	columns := `u.id::text AS id, u.requirement_id::text AS requirement_id, u.created_at, u.read_at IS NOT NULL AS read`
	joins := ""
	order := ""
	if !compact {
		columns += `, u.work_item_id::text AS work_item_id,
 COALESCE(r.requirement_no,'') AS requirement_no, r.title AS requirement_title,
 wi.title AS task_title, COALESCE(wi.work_item_no,'') AS task_no, wi.status AS task_status,
 COALESCE(n.node_code,'') AS node_code, COALESCE(p.id::text,'') AS project_id,
 COALESCE(p.name,'') AS project_name, COALESCE(p.space_id::text,'') AS space_id,
 u.operator_user_id::text AS author_id, COALESCE(op.username,'') AS author, COALESCE(op.avatar_url,'') AS avatar_url`
		joins = ` LEFT JOIN requirement_nodes n ON n.id::text=wi.requirement_node_id::text
 LEFT JOIN projects p ON p.id=r.project_id
 LEFT JOIN users op ON op.id=u.operator_user_id`
		order = " ORDER BY u.created_at DESC,u.id DESC"
	}
	var rows []notificationTaskUrgeRow
	err := s.DefaultDB.WithContext(ctx).Raw(`SELECT `+columns+`
 FROM task_urges u
 JOIN work_items wi ON wi.id=u.work_item_id AND wi.deleted_at IS NULL
 JOIN requirements r ON r.id=u.requirement_id AND r.deleted_at IS NULL
`+joins+` WHERE u.recipient_user_id=? AND u.created_at>=?`+where+order, args...).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	groups := make([]notifications.Group, 0, len(rows))
	for _, row := range rows {
		version := notifications.Version(row.CreatedAt, 0, row.ID)
		if compact {
			groups = append(groups, notifications.Group{ID: taskUrgeNotificationPrefix + row.ID, Kind: "task_urge", RequirementID: row.RequirementID, Version: version, UnreadVersion: version, LegacyRead: row.Read})
			continue
		}
		groups = append(groups, notifications.Group{
			ID: taskUrgeNotificationPrefix + row.ID, Kind: "task_urge", Reason: "task_urge", Category: "collaboration",
			ObjectType: "task", ObjectID: row.WorkItemID, ObjectTitle: row.TaskTitle, ObjectNo: row.TaskNo,
			RequirementID: row.RequirementID, RequirementTitle: row.RequirementTitle, RequirementNo: row.RequirementNo,
			ProjectID: row.ProjectID, ProjectName: row.ProjectName, ContextLabel: row.ProjectName, SpaceID: row.SpaceID,
			RootID: row.ID, RootType: "task_urge", LatestID: row.ID, LatestType: "task_urge",
			AuthorID: row.AuthorID, Author: row.Author, AvatarURL: row.AvatarURL,
			Preview: strings.TrimSpace(row.Author) + " 催了你一下，请尽快完成任务 " + row.TaskTitle,
			At:      row.CreatedAt.UnixMilli(), Count: 1, Version: version, UnreadVersion: version, LegacyRead: row.Read,
			NodeCode: row.NodeCode, TaskCompleted: strings.EqualFold(row.TaskStatus, "completed"),
		})
	}
	return groups, nil
}

func notificationStateWithLegacyRead(g notifications.Group, state notifications.State) notifications.State {
	if g.Kind == "task_urge" && g.LegacyRead && state.Revision == 0 {
		return notifications.State{Value: notifications.Value{ReadThrough: g.Version}}
	}
	return state
}
