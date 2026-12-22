package logic

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/types"
	"gorm.io/gorm"
	"strings"
)

type AgentProjectSectionOptions struct {
	Limit           int
	ScheduleCursor  string
	MaterialsCursor string
	scheduleAfter   string
	materialsAfter  string
	fingerprint     string
}
type agentProjectSectionCursor struct {
	After       string `json:"after"`
	Fingerprint string `json:"fingerprint"`
	Section     string `json:"section"`
}

func normalizeAgentProjectSectionOptions(project, actor string, o AgentProjectSectionOptions) (AgentProjectSectionOptions, error) {
	if o.Limit == 0 {
		o.Limit = 10
	}
	if o.Limit < 1 || o.Limit > 100 {
		return o, ErrAgentValidation
	}
	digest := sha256.Sum256([]byte(project + "\x00" + actor))
	o.fingerprint = hex.EncodeToString(digest[:])
	decode := func(raw, section string) (string, error) {
		if raw == "" {
			return "", nil
		}
		b, e := base64.RawURLEncoding.DecodeString(raw)
		var c agentProjectSectionCursor
		if e != nil || json.Unmarshal(b, &c) != nil || c.Fingerprint != o.fingerprint || c.Section != section || c.After == "" {
			return "", ErrAgentValidation
		}
		return c.After, nil
	}
	var e error
	o.scheduleAfter, e = decode(o.ScheduleCursor, "schedule")
	if e != nil {
		return o, e
	}
	o.materialsAfter, e = decode(o.MaterialsCursor, "materials")
	return o, e
}
func (o AgentProjectSectionOptions) cursor(section, after string) string {
	b, _ := json.Marshal(agentProjectSectionCursor{after, o.fingerprint, section})
	return base64.RawURLEncoding.EncodeToString(b)
}
func (l *AgentMCPLogic) projectVisibleRequirements(project, space string) (*gorm.DB, error) {
	if _, ok := ctxkey.GetListScope(l.ctx); !ok && !IsAdminFromCtx(l.ctx) {
		return nil, ErrMissionPermissionDenied
	}
	ids, e := l.agentWorkloadQueryIDs("requirement", &QuerySearchRequest{SpaceID: space})
	if e != nil {
		return nil, e
	}
	return l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirements r").Where("r.project_id=? AND r.deleted_at IS NULL AND r.id IN (?)", project, ids).Select("r.id"), nil
}
func (l *AgentMCPLogic) loadAgentProjectSchedule(visible *gorm.DB, o AgentProjectSectionOptions) (*types.AgentProjectScheduleSection, error) {
	var rows []struct {
		ID    string
		Title string
	}
	q := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirements r").Select("r.id,r.title").Where("r.id IN (?)", visible)
	if o.scheduleAfter != "" {
		q = q.Where("r.id::text < ?", o.scheduleAfter)
	}
	if err := q.Order("r.id::text DESC").Limit(o.Limit + 1).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := &types.AgentProjectScheduleSection{Items: []types.LifecycleProjectScheduleRequirement{}, Limit: o.Limit, HasMore: len(rows) > o.Limit, CountBasis: "current node planned dates; authorized requirements only, no historical schedule reconstruction"}
	if out.HasMore {
		rows = rows[:o.Limit]
		out.NextCursor = o.cursor("schedule", rows[len(rows)-1].ID)
	}
	ids := []string{}
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	schedules, e := l.lifecycle.ListProjectRequirementNodeSchedules(ids)
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		nodes := schedules[r.ID]
		if nodes == nil {
			nodes = []types.LifecycleRequirementNodeSchedule{}
		}
		start, end := projectScheduleBoundsFromNodes(nodes)
		out.Items = append(out.Items, types.LifecycleProjectScheduleRequirement{ID: r.ID, Title: r.Title, PlannedStartAt: formatRFC3339Ptr(start), PlannedEndAt: formatRFC3339Ptr(end), NodeSchedules: nodes})
	}
	return out, nil
}

// Build a bounded metadata union. Materialized authorized requirements are shared
// by all legacy document/phase/node/task and artifact branches; no body or ZIP is fetched.
func (l *AgentMCPLogic) loadAgentProjectMaterials(project string, visible *gorm.DB, o AgentProjectSectionOptions) (*types.AgentProjectMaterialsSection, error) {
	sql := `WITH authorized_requirements AS MATERIALIZED (?), scoped_nodes AS MATERIALIZED (
 SELECT rn.id FROM requirement_nodes rn JOIN requirement_phases rp ON rp.id=rn.requirement_phase_id WHERE rn.deleted_at IS NULL AND rp.deleted_at IS NULL AND rp.requirement_id IN (SELECT id FROM authorized_requirements)),
 materials AS (
 SELECT 'project_material'::text AS material_kind,so.id::text AS id,''::text AS artifact_id,so.id::text AS storage_object_id,COALESCE(so.extra->>'title',so.extra->>'fileName','') AS title,COALESCE(so.extra->>'fileName','') AS file_name,COALESCE(so.content_type,'') AS content_type,so.size_bytes,''::text AS source_url,so.object_key
 FROM storage_objects so WHERE so.status='ACTIVE' AND so.deleted_at IS NULL AND so.extra->>'projectId'=?
 UNION ALL
 SELECT 'project_document',d.id::text,'',COALESCE(d.storage_object_id::text,''),d.title,d.title,COALESCE(so.content_type,''),so.size_bytes,'',COALESCE(so.object_key,'')
 FROM documents d LEFT JOIN storage_objects so ON so.id=d.storage_object_id AND so.deleted_at IS NULL AND so.status='ACTIVE'
 WHERE d.deleted_at IS NULL AND ((d.biz_type='REQUIREMENT' AND d.biz_id IN (SELECT id FROM authorized_requirements)) OR (d.biz_type='PHASE' AND d.biz_id IN (SELECT id FROM requirement_phases WHERE deleted_at IS NULL AND requirement_id IN (SELECT id FROM authorized_requirements))) OR (d.biz_type='NODE' AND d.biz_id IN (SELECT id FROM scoped_nodes)) OR (d.biz_type='REQUIREMENT_TASK' AND d.biz_id IN (SELECT id FROM requirement_tasks WHERE deleted_at IS NULL AND requirement_node_id IN (SELECT id FROM scoped_nodes))))
 UNION ALL
 SELECT 'task_artifact',ta.id::text,ta.id::text,COALESCE(ta.storage_object_id::text,''),COALESCE(ta.title,ta.file_name,''),COALESCE(ta.file_name,''),ta.mime_type,ta.size_bytes,COALESCE(ta.source_url,''),COALESCE(so.object_key,'')
 FROM task_artifacts ta LEFT JOIN storage_objects so ON so.id=ta.storage_object_id AND so.deleted_at IS NULL AND so.status='ACTIVE'
 WHERE ta.deleted_at IS NULL AND ta.status='ACTIVE' AND (ta.requirement_id IN (SELECT id FROM authorized_requirements) OR ta.requirement_node_id IN (SELECT id FROM scoped_nodes))
 ) SELECT *, material_kind || ':' || id AS cursor_key FROM materials WHERE material_kind || ':' || id > ? ORDER BY material_kind,id LIMIT ?`
	var rows []struct {
		types.AgentProjectMaterial
		ObjectKey string
		CursorKey string
	}
	if e := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(sql, visible, project, o.materialsAfter, o.Limit+1).Scan(&rows).Error; e != nil {
		return nil, e
	}
	out := &types.AgentProjectMaterialsSection{Items: []types.AgentProjectMaterial{}, Limit: o.Limit, HasMore: len(rows) > o.Limit, CountBasis: "one row per (material_kind,id); shared storage may be referenced by multiple documents", Export: map[string]string{"method": "GET", "path": "/api/projects/" + project + "/materials-export", "delivery": "authenticated file download; ZIP bytes never enter model context; native export includes requirement material sources"}}
	if out.HasMore {
		rows = rows[:o.Limit]
		out.NextCursor = o.cursor("materials", rows[len(rows)-1].CursorKey)
	}
	for _, r := range rows {
		item := r.AgentProjectMaterial
		if item.MaterialKind == "task_artifact" {
			item.ReadRef = map[string]any{"tool": "codrive.artifact.get", "artifact_id": item.ID}
		} else if strings.TrimSpace(r.ObjectKey) != "" {
			if item.MaterialKind == "project_material" {
				item.ReadRef = map[string]any{"tool": "codrive.artifact.get", "artifact_id": item.ID, "target": types.AgentArtifactTarget{Type: "project", ID: project}}
			}
			url, e := l.agentDocumentDownload(r.ObjectKey, item.FileName, item.ContentType)
			if e != nil {
				return nil, fmt.Errorf("material download: %w", e)
			}
			item.Download = url
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}
