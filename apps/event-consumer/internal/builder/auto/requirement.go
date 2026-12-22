package auto

import (
	"context"
	"encoding/json"

	"gateai_aicp/apps/event-consumer/internal/builder"
	"gateai_aicp/apps/event-consumer/internal/builder/helpers"
)

func init() {
	builder.Register("requirement", buildRequirement)
}

// buildRequirement handles complex aggregations that cannot be expressed declaratively:
// - members (participants → roles → grouped by role)
// - cards (requirement_nodes with assignee name resolution)
// - phases (requirement_phases aggregation)
// - wiki ID resolution
// - extra JSONB parsing
// Space/project/user/businessIds are now handled by YAML lookups.
func buildRequirement(ctx context.Context, bctx *builder.BuilderContext, resourceID, eventType string, base map[string]any) (map[string]any, error) {
	reqID, _ := base["id"].(string)
	if reqID == "" {
		return base, nil
	}

	// Resolve members from requirement_participants.
	type participantRow struct {
		UserID    string
		RoleID    string
		IsPrimary bool
		SortOrder int64
	}
	var participants []participantRow
	if err := bctx.DB.WithContext(ctx).Table("requirement_participants").
		Select("user_id, role_id, is_primary, sort_order").
		Where("requirement_id = ? AND deleted_at IS NULL AND user_id IS NOT NULL", reqID).
		Order("sort_order ASC, created_at ASC").
		Find(&participants).Error; err != nil {
		return nil, err
	}

	base["members"] = []any{}
	if len(participants) > 0 {
		userSet := make(map[string]bool)
		roleSet := make(map[string]bool)
		for _, p := range participants {
			if p.UserID != "" {
				userSet[p.UserID] = true
			}
			if p.RoleID != "" {
				roleSet[p.RoleID] = true
			}
		}
		userIDs := make([]string, 0, len(userSet))
		for uid := range userSet {
			userIDs = append(userIDs, uid)
		}
		names := bctx.ResolveUserNames(userIDs)

		roleIDs := make([]string, 0, len(roleSet))
		for rid := range roleSet {
			roleIDs = append(roleIDs, rid)
		}
		type roleRow struct {
			ID   string
			Name string
			Key  string
		}
		var roles []roleRow
		if err := bctx.DB.WithContext(ctx).Table("roles").Select("id, name, role_key AS key").
			Where("id IN ?", roleIDs).Find(&roles).Error; err != nil {
			return nil, err
		}
		roleMap := make(map[string]roleRow)
		for _, r := range roles {
			roleMap[r.ID] = r
		}

		type memberUser struct {
			UserID    string `json:"userId"`
			Username  string `json:"username"`
			IsPrimary bool   `json:"isPrimary"`
		}
		type memberRole struct {
			RoleID   string       `json:"roleId"`
			RoleKey  string       `json:"roleKey"`
			RoleName string       `json:"roleName"`
			Users    []memberUser `json:"users"`
		}
		roleGroups := make(map[string]*memberRole)
		roleOrder := make([]string, 0)
		for _, p := range participants {
			rg, exists := roleGroups[p.RoleID]
			if !exists {
				r := roleMap[p.RoleID]
				rg = &memberRole{
					RoleID:   p.RoleID,
					RoleKey:  r.Key,
					RoleName: r.Name,
				}
				roleGroups[p.RoleID] = rg
				roleOrder = append(roleOrder, p.RoleID)
			}
			rg.Users = append(rg.Users, memberUser{
				UserID:    p.UserID,
				Username:  names[p.UserID],
				IsPrimary: p.IsPrimary,
			})
		}

		var members []memberRole
		for _, rid := range roleOrder {
			members = append(members, *roleGroups[rid])
		}
		base["members"] = members
	}
	if eventType != "requirement.deleted" {
		if err := buildTicketTags(ctx, bctx, "requirement", reqID, base); err != nil {
			return nil, err
		}
	}

	// Resolve cards (requirement_nodes grouped by phase).
	type cardRow struct {
		ID             string
		NodeCode       string
		Title          string
		Status         string
		NodeType       string
		SortOrder      int64
		CanSkip        bool
		AssigneeUserID string
		PhaseID        string
		RoleID         string
		Extra          string
	}
	var cards []cardRow
	if err := bctx.DB.WithContext(ctx).Table("requirement_nodes").
		Select("id, node_code, title, status, node_type, sort_order, can_skip, assignee_user_id, requirement_phase_id as phase_id, role_id, extra").
		Where("requirement_id = ? AND deleted_at IS NULL", reqID).
		Order("sort_order ASC").
		Find(&cards).Error; err != nil {
		return nil, err
	}

	base["cards"] = []any{}
	if len(cards) > 0 {
		cardUserIDs := make([]string, 0)
		for _, c := range cards {
			if c.AssigneeUserID != "" {
				cardUserIDs = append(cardUserIDs, c.AssigneeUserID)
			}
		}
		cardNames := bctx.ResolveUserNames(cardUserIDs)

		type cardOut struct {
			ID           string `json:"id"`
			NodeCode     string `json:"nodeCode"`
			Title        string `json:"title"`
			Status       string `json:"status"`
			NodeType     string `json:"nodeType"`
			SortOrder    int64  `json:"sortOrder"`
			CanSkip      bool   `json:"canSkip"`
			AssigneeID   string `json:"assigneeUserId,omitempty"`
			AssigneeName string `json:"assigneeName,omitempty"`
			PhaseID      string `json:"phaseId"`
			RoleID       string `json:"roleId"`
		}
		var cardList []cardOut
		for _, c := range cards {
			co := cardOut{
				ID:        c.ID,
				NodeCode:  c.NodeCode,
				Title:     c.Title,
				Status:    c.Status,
				NodeType:  c.NodeType,
				SortOrder: c.SortOrder,
				CanSkip:   c.CanSkip,
				PhaseID:   c.PhaseID,
				RoleID:    c.RoleID,
			}
			if c.AssigneeUserID != "" {
				co.AssigneeID = c.AssigneeUserID
				co.AssigneeName = cardNames[c.AssigneeUserID]
			}
			cardList = append(cardList, co)
		}
		base["cards"] = cardList
	}

	// Resolve phases from requirement_phases.
	type phaseRow struct {
		ID              string
		PhaseCode       string
		PhaseName       string
		PhaseOrder      int64
		Status          string
		ProgressPercent float64
		OwnerRoleID     string
	}
	var phases []phaseRow
	if err := bctx.DB.WithContext(ctx).Table("requirement_phases").
		Select("id, phase_code, phase_name, phase_order, status, progress_percent, owner_role_id").
		Where("requirement_id = ? AND deleted_at IS NULL", reqID).
		Order("phase_order ASC").
		Find(&phases).Error; err != nil {
		return nil, err
	}

	base["phases"] = []any{}
	if len(phases) > 0 {
		type phaseOut struct {
			ID              string  `json:"id"`
			PhaseCode       string  `json:"phaseCode"`
			PhaseName       string  `json:"phaseName"`
			PhaseOrder      int64   `json:"phaseOrder"`
			Status          string  `json:"status"`
			ProgressPercent float64 `json:"progressPercent"`
			OwnerRoleID     string  `json:"ownerRoleId,omitempty"`
		}
		var phaseList []phaseOut
		for _, p := range phases {
			phaseList = append(phaseList, phaseOut{
				ID:              p.ID,
				PhaseCode:       p.PhaseCode,
				PhaseName:       p.PhaseName,
				PhaseOrder:      p.PhaseOrder,
				Status:          p.Status,
				ProgressPercent: p.ProgressPercent,
				OwnerRoleID:     p.OwnerRoleID,
			})
		}
		base["phases"] = phaseList
	}

	// Requirement events use the project's Nexus wiki as their knowledge scope.
	projectID, _ := base["projectId"].(string)
	wikiID, nexusWikiID := helpers.ResolveWikiIDs(bctx, "project", projectID)
	// Keep the legacy payload contract stable even when a project does not yet
	// have a Nexus mapping.
	base["wikiId"] = wikiID
	base["nexusWikiId"] = nexusWikiID

	// Parse the lifecycle bucket from extra JSONB.
	var extraRaw string
	bctx.DB.Table("requirements").Select("extra").Where("id = ?", reqID).Row().Scan(&extraRaw)
	if extraRaw != "" {
		ef := helpers.ParseExtra(extraRaw)
		if ef.ActualProposer != "" {
			base["actualProposer"] = ef.ActualProposer
		}
		var root map[string]any
		if json.Unmarshal([]byte(extraRaw), &root) == nil {
			if lifecycle, ok := root["lifecycle"].(map[string]any); ok {
				for _, key := range []string{
					"actualProposer",
					"expectedGoLive",
					"parentBusinessId",
					"parentBusinessName",
				} {
					if value, exists := lifecycle[key]; exists {
						base[key] = value
					}
				}
			}
		}
	}

	for _, key := range []string{"actualProposer", "cardDefinitions", "phaseDefinitions", "parentBusinessId", "parentBusinessName"} {
		if _, exists := base[key]; !exists {
			base[key] = nil
		}
	}
	if _, exists := base["businessId"]; !exists {
		base["businessId"] = ""
	}
	if _, exists := base["businessName"]; !exists {
		base["businessName"] = ""
	}
	return base, nil
}
