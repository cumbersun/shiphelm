package handler

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"gorm.io/gorm"
)

type executionCatalogItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"displayName,omitempty"`
	Description string `json:"description,omitempty"`
}

// ExecutionCatalogHandler filters metadata only. Selection and sending still
// authorize resources and resolve the actual package; listing never reads ZIPs.
func ExecutionCatalogHandler(s *svc.ServiceContext, kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		if strings.TrimSpace(user) == "" {
			writeExecutionError(r, w, 401, "unauthorized", "请先登录平台")
			return
		}
		items, err := executionCatalog(r, s, user, kind)
		if err != nil {
			writeExecutionError(r, w, 503, "execution_catalog_unavailable", "读取可用资源失败，请稍后重试")
			return
		}
		writeLifecycleSuccess(r, w, 200, map[string]any{"list": items})
	}
}

func executionAgentScope(r *http.Request, q *gorm.DB, user string) *gorm.DB {
	permissions, _ := r.Context().Value(ctxkey.PermissionDataKey).(map[string]interface{})
	for _, key := range []string{"is_system_admin", "is_super_admin", "is_space_admin"} {
		if allowed, _ := permissions[key].(bool); allowed {
			return q
		}
	}
	return q.Where("scope_type = ? or (scope_type = ? and owner_user_id = ?)", "PUBLIC", "PRIVATE", user)
}

func executionCatalog(r *http.Request, s *svc.ServiceContext, user, kind string) ([]executionCatalogItem, error) {
	result := []executionCatalogItem{}
	accessible, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), s).ListAccessibleSkills()
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(accessible.List))
	for _, skill := range accessible.List {
		ids = append(ids, skill.ID)
	}
	usable := map[string]bool{}
	if len(ids) > 0 {
		var rows []struct{ SkillID string }
		// Pick the same latest packaged version as the final resolver. Do not fall
		// back to an older package when the newest one's object is invalid.
		err = s.DefaultDB.WithContext(r.Context()).Raw(`SELECT v.skill_id FROM skill_versions v
 JOIN storage_objects o ON o.id = v.package_object_id
 WHERE v.skill_id IN ? AND v.version_no = (SELECT MAX(newer.version_no) FROM skill_versions newer WHERE newer.skill_id=v.skill_id AND newer.package_object_id IS NOT NULL)
 AND o.deleted_at IS NULL AND o.status='ACTIVE' AND o.object_key <> '' AND o.size_bytes > 0 AND o.size_bytes <= ?`, ids, protocol.MaxSkillPackageBytes).Scan(&rows).Error
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			usable[row.SkillID] = true
		}
	}
	if kind == "skills" {
		for _, row := range accessible.List {
			if usable[row.ID] {
				result = append(result, executionCatalogItem{ID: row.ID, Name: row.Name, DisplayName: row.DisplayName, Description: row.Description})
			}
		}
		return result, nil
	}
	var agents []agentRow
	err = executionAgentScope(r, s.DefaultDB.WithContext(r.Context()).Where("deleted_at is null"), user).Order("updated_at desc").Find(&agents).Error
	if err != nil {
		return nil, err
	}
	byID := map[string]agentRow{}
	agentIDs := make([]string, 0, len(agents))
	for _, agent := range agents {
		byID[agent.ID] = agent
		agentIDs = append(agentIDs, agent.ID)
	}
	bindings := []agentSkillBindingRow{}
	if len(agentIDs) > 0 {
		err = s.DefaultDB.WithContext(r.Context()).Where("deleted_at is null and disabled = false and agent_id IN ?", agentIDs).Find(&bindings).Error
		if err != nil {
			return nil, err
		}
	}
	dependencies := map[string]map[string]bool{}
	for _, binding := range bindings {
		if dependencies[binding.AgentID] == nil {
			dependencies[binding.AgentID] = map[string]bool{}
		}
		dependencies[binding.AgentID][binding.SkillID] = true
	}
	for _, row := range agents {
		source := row
		if linked := linkedPlatformAgentID(row.Extra); linked != "" {
			// Personal references belong to their owner, even for administrators.
			if row.OwnerUserID.String != user {
				continue
			}
			var ok bool
			source, ok = byID[linked]
			if !ok {
				continue
			}
		}
		if strings.TrimSpace(source.Instruction) == "" || len(source.Instruction) > 128*1024 || len(dependencies[source.ID]) > 8 {
			continue
		}
		valid := true
		for id := range dependencies[source.ID] {
			if !usable[id] {
				valid = false
				break
			}
		}
		if valid {
			result = append(result, executionCatalogItem{ID: row.ID, Name: source.Name, Description: source.Description})
		}
	}
	return result, nil
}
