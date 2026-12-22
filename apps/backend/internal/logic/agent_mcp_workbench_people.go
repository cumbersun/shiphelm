package logic

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

// Presentation enrichment is deliberately best-effort and bounded: none of these
// queries participates in deciding which cards the caller is allowed to see.
func (l *AgentMCPLogic) enrichWorkbenchPeople(board *types.AgentWorkbenchBoardResponse, userID string) (map[string]*types.AgentWorkbenchPerson, map[string]string) {
	if board == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(l.ctx, 800*time.Millisecond)
	defer cancel()
	db := l.svcCtx.DefaultDB.WithContext(ctx)
	requirements, bugs, users := map[string]bool{}, map[string]bool{}, map[string]bool{}
	if userID != "" {
		users[userID] = true
	}
	for _, col := range board.Columns {
		for _, row := range col.Rows {
			if row.Assignee != nil && row.Assignee.ID != "" {
				users[row.Assignee.ID] = true
			}
			if row.Requirement != nil && row.Requirement.ID != "" {
				requirements[row.Requirement.ID] = true
			}
			if row.BugID != "" {
				bugs[row.BugID] = true
			}
		}
	}
	type relation struct {
		ID     string
		UserID string
	}
	pdByRequirement, creatorByBug, assigneeByBug := map[string]string{}, map[string]string{}, map[string]string{}
	if len(requirements) > 0 {
		var rows []relation
		err := db.Raw(`SELECT id::text AS id, COALESCE(pm_user_id::text, '') AS user_id FROM requirements WHERE id IN ? AND deleted_at IS NULL`, workbenchPeopleKeys(requirements)).Scan(&rows).Error
		if err != nil {
			logx.Errorf("workbench optional PD lookup failed: %v", err)
		} else {
			for _, r := range rows {
				if r.UserID != "" {
					pdByRequirement[r.ID] = r.UserID
					users[r.UserID] = true
				}
			}
		}
	}
	if len(bugs) > 0 {
		var rows []struct{ ID, UserID, AssigneeID string }
		err := db.Raw(`SELECT id::text AS id, COALESCE(created_by::text, '') AS user_id, COALESCE(assignee_user_id::text, '') AS assignee_id FROM bugs WHERE id IN ? AND deleted_at IS NULL`, workbenchPeopleKeys(bugs)).Scan(&rows).Error
		if err != nil {
			logx.Errorf("workbench optional bug creator lookup failed: %v", err)
		} else {
			for _, r := range rows {
				if r.AssigneeID != "" {
					assigneeByBug[r.ID] = r.AssigneeID
					users[r.AssigneeID] = true
				}
				if r.UserID != "" {
					creatorByBug[r.ID] = r.UserID
					users[r.UserID] = true
				}
			}
		}
	}
	if len(users) == 0 {
		return nil, nil
	}
	type userRow struct{ ID, Name, AvatarURL, Extra string }
	var rows []userRow
	if err := db.Raw(`SELECT id::text AS id, COALESCE(username, '') AS name, COALESCE(avatar_url, '') AS avatar_url, COALESCE(extra::text, '{}') AS extra FROM users WHERE id IN ? AND deleted_at IS NULL`, workbenchPeopleKeys(users)).Scan(&rows).Error; err != nil {
		logx.Errorf("workbench optional user lookup failed: %v", err)
		return nil, nil
	}
	people := map[string]*types.AgentWorkbenchPerson{}
	for _, u := range rows {
		var extra map[string]any
		_ = json.Unmarshal([]byte(u.Extra), &extra)
		id, _ := extra["feishu_open_id"].(string)
		people[u.ID] = &types.AgentWorkbenchPerson{ID: u.ID, Name: u.Name, AvatarURL: u.AvatarURL, LarkOpenID: workbenchValidOpenID(id)}
	}
	// to_jsonb avoids referring to a possibly absent lark_open_id column.
	// A missing table or failed optional lookup must not hide already loaded avatars.
	type profileRow struct{ UserID, OpenID string }
	var profiles []profileRow
	profileUsers := make([]string, 0, len(users))
	for id := range users {
		if _, err := uuid.Parse(id); err == nil {
			profileUsers = append(profileUsers, id)
		}
	}
	if len(profileUsers) == 0 {
		// Resource-pool profiles use UUID keys; legacy non-UUID users have no profile.
	} else if err := db.Raw(`SELECT user_id::text AS user_id, COALESCE(to_jsonb(p)->>'lark_open_id', '') AS open_id FROM resource_pool_profiles p WHERE user_id IN ?`, profileUsers).Scan(&profiles).Error; err != nil {
		logx.Errorf("workbench optional Lark profile lookup failed: %v", err)
	} else {
		for _, profile := range profiles {
			if person := people[profile.UserID]; person != nil {
				if id := workbenchValidOpenID(profile.OpenID); id != "" {
					person.LarkOpenID = id
				}
			}
		}
	}
	board.CurrentUser = people[userID]
	for ci := range board.Columns {
		for ri := range board.Columns[ci].Rows {
			row := &board.Columns[ci].Rows[ri]
			if row.Requirement != nil {
				row.PD = people[pdByRequirement[row.Requirement.ID]]
			}
			row.BugCreator = people[creatorByBug[row.BugID]]
		}
	}
	return people, assigneeByBug
}

func workbenchPeopleKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for value := range values {
		keys = append(keys, value)
	}
	return keys
}

func workbenchValidOpenID(value string) string {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "ou_") || len(value) <= 3 {
		return ""
	}
	return value
}
