package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	storex "github.com/zeromicro/go-zero/core/stores/sqlx"
)

var ErrRequirementTemplateNotFound = errors.New("requirement template not found")

type RequirementTemplateRepository interface {
	List(ctx context.Context, status string, selectable *bool) ([]RequirementTemplateSummary, error)
	FindByID(ctx context.Context, templateID string) (*RequirementTemplate, error)
	FindPublishedByID(ctx context.Context, templateID string) (*RequirementTemplate, error)
	FindDefaultPublished(ctx context.Context) (*RequirementTemplate, error)
	Create(ctx context.Context, input RequirementTemplateWriteInput) (*RequirementTemplate, error)
	Replace(ctx context.Context, templateID string, input RequirementTemplateWriteInput) (*RequirementTemplate, error)
	SoftDelete(ctx context.Context, templateID string) error
}

type ModelRequirementTemplateRepository struct {
	conn storex.SqlConn
}

type RequirementTemplateSummary struct {
	ID          string
	TemplateKey string
	Name        string
	Description string
	Version     int
	Status      string
	IsDefault   bool
	Selectable  bool
}

type RequirementTemplate struct {
	RequirementTemplateSummary
	LegacyRegionalFlow bool
	Phases             []RequirementTemplatePhase
	DevelopmentFlow    *types.LifecycleDevelopmentFlowConfig
}

type RequirementTemplatePhase struct {
	ID          string
	TemplateID  string
	OwnerRoleID string
	PhaseCode   string
	PhaseName   string
	PhaseOrder  int
	Nodes       []RequirementTemplateNode
}

type RequirementTemplateNode struct {
	ID                 string
	TemplatePhaseID    string
	RoleID             string
	RoleKey            string
	Category           string
	NodeCode           string
	Title              string
	Description        string
	Series             string
	NodeType           string
	SortOrder          int
	CanSkip            bool
	DefaultTaskRules   string
	SkipTaskGeneration bool
	PromptTemplate     string
	InputContext       string
	OutputSummary      string
	Skills             []RequirementTemplateNodeSkill
	StatusText         string
}

type RequirementTemplateNodeSkill struct {
	ID         string
	NodeID     string
	SkillID    string
	SkillKey   string
	Name       string
	Visibility string
	SortOrder  int
	IsDefault  bool
}

type RequirementTemplateWriteInput struct {
	DevelopmentFlow *types.LifecycleDevelopmentFlowConfig
	TemplateKey     string
	Name            string
	Description     string
	Version         int
	Status          string
	IsDefault       bool
	CreatedBy       string
	UpdatedBy       string
	Phases          []RequirementTemplatePhaseWriteInput
}

type RequirementTemplatePhaseWriteInput struct {
	OwnerRoleID string
	PhaseCode   string
	PhaseName   string
	PhaseOrder  int
	Nodes       []RequirementTemplateNodeWriteInput
}

type RequirementTemplateNodeWriteInput struct {
	RoleID             string
	Category           string
	NodeCode           string
	Title              string
	Description        string
	Series             string
	NodeType           string
	SortOrder          int
	CanSkip            bool
	DefaultTaskRules   string
	SkipTaskGeneration bool
	PromptTemplate     string
	InputContext       string
	OutputSummary      string
	Skills             []RequirementTemplateNodeSkillWriteInput
	StatusText         string
}

type RequirementTemplateNodeSkillWriteInput struct {
	SkillID   string
	SortOrder int
	IsDefault bool
}

type templateRow struct {
	ID          string         `db:"id"`
	TemplateKey string         `db:"template_key"`
	Name        string         `db:"name"`
	Description sql.NullString `db:"description"`
	Version     int64          `db:"version"`
	Status      string         `db:"status"`
	IsDefault   bool           `db:"is_default"`
	Selectable  bool           `db:"selectable"`
}

type templateDetailRow struct {
	templateRow
	DevelopmentFlow    sql.NullString `db:"development_flow"`
	LegacyRegionalFlow bool           `db:"legacy_regional_flow"`
}

type templatePhaseRow struct {
	ID          string         `db:"id"`
	TemplateID  string         `db:"template_id"`
	OwnerRoleID sql.NullString `db:"owner_role_id"`
	PhaseCode   string         `db:"phase_code"`
	PhaseName   string         `db:"phase_name"`
	PhaseOrder  int64          `db:"phase_order"`
}

type templateNodeRow struct {
	ID                 string         `db:"id"`
	TemplatePhaseID    string         `db:"template_phase_id"`
	RoleID             string         `db:"role_id"`
	RoleKey            sql.NullString `db:"role_key"`
	Category           sql.NullString `db:"category"`
	NodeCode           string         `db:"node_code"`
	Title              string         `db:"title"`
	Description        sql.NullString `db:"description"`
	Series             string         `db:"series"`
	NodeType           string         `db:"node_type"`
	SortOrder          int64          `db:"sort_order"`
	CanSkip            bool           `db:"can_skip"`
	DefaultTaskRules   sql.NullString `db:"default_task_rules"`
	SkipTaskGeneration bool           `db:"skip_task_generation"`
	PromptTemplate     sql.NullString `db:"prompt_template"`
	InputContext       string         `db:"input_context"`
	OutputSummary      string         `db:"output_summary"`
	StatusText         sql.NullString `db:"status_text"`
}

type templateNodeSkillRow struct {
	ID         string         `db:"id"`
	NodeID     string         `db:"template_node_id"`
	SkillID    string         `db:"skill_id"`
	SkillKey   sql.NullString `db:"skill_key"`
	Name       sql.NullString `db:"name"`
	Visibility sql.NullString `db:"visibility"`
	SortOrder  int64          `db:"sort_order"`
	IsDefault  bool           `db:"is_default"`
}

func NewModelRequirementTemplateRepository(conn storex.SqlConn) RequirementTemplateRepository {
	return &ModelRequirementTemplateRepository{conn: conn}
}

func (r *ModelRequirementTemplateRepository) List(ctx context.Context, status string, selectable *bool) ([]RequirementTemplateSummary, error) {
	if r == nil || r.conn == nil {
		return nil, ErrTaskRepositoryNotConfigured
	}
	query := `
select id, template_key, name, description, version, status, is_default, selectable
from public.requirement_templates
	where deleted_at is null`
	args := make([]any, 0, 2)
	if selectable != nil {
		query += fmt.Sprintf(" and selectable = $%d", len(args)+1)
		args = append(args, *selectable)
	}
	if status = strings.TrimSpace(status); status != "" {
		query += fmt.Sprintf(" and status = $%d", len(args)+1)
		args = append(args, status)
	}
	query += ` order by is_default desc, updated_at desc, name asc, version desc`
	var rows []templateRow
	if err := r.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	resp := make([]RequirementTemplateSummary, 0, len(rows))
	for _, row := range rows {
		resp = append(resp, mapTemplateSummaryRow(row))
	}
	return resp, nil
}

const templateDetailSelect = `
select id, template_key, name, description, version, status, is_default, selectable,
       extra -> 'developmentFlow' as development_flow,
       coalesce(extra @> '{"legacyRegionalFlow": true}'::jsonb, false) as legacy_regional_flow
from public.requirement_templates`

func (r *ModelRequirementTemplateRepository) FindByID(ctx context.Context, templateID string) (*RequirementTemplate, error) {
	return r.findOne(ctx, templateDetailSelect+`
where deleted_at is null and id = $1
limit 1`, strings.TrimSpace(templateID))
}

func (r *ModelRequirementTemplateRepository) FindPublishedByID(ctx context.Context, templateID string) (*RequirementTemplate, error) {
	return r.findOne(ctx, templateDetailSelect+`
where deleted_at is null and status = 'PUBLISHED' and id = $1
limit 1`, strings.TrimSpace(templateID))
}

func (r *ModelRequirementTemplateRepository) FindDefaultPublished(ctx context.Context) (*RequirementTemplate, error) {
	return r.findOne(ctx, templateDetailSelect+`
where deleted_at is null and status = 'PUBLISHED' and is_default = true
order by updated_at desc
limit 1`)
}

func (r *ModelRequirementTemplateRepository) Create(ctx context.Context, input RequirementTemplateWriteInput) (*RequirementTemplate, error) {
	if r == nil || r.conn == nil {
		return nil, ErrTaskRepositoryNotConfigured
	}
	templateID := ""
	err := r.conn.TransactCtx(ctx, func(ctx context.Context, session storex.Session) error {
		id, err := r.writeTemplate(ctx, storex.NewSqlConnFromSession(session), "", input)
		if err != nil {
			return err
		}
		templateID = id
		return nil
	})
	if err != nil {
		return nil, err
	}
	return r.FindByID(ctx, templateID)
}

func (r *ModelRequirementTemplateRepository) Replace(ctx context.Context, templateID string, input RequirementTemplateWriteInput) (*RequirementTemplate, error) {
	if r == nil || r.conn == nil {
		return nil, ErrTaskRepositoryNotConfigured
	}
	templateID = strings.TrimSpace(templateID)
	err := r.conn.TransactCtx(ctx, func(ctx context.Context, session storex.Session) error {
		_, err := r.writeTemplate(ctx, storex.NewSqlConnFromSession(session), templateID, input)
		return err
	})
	if err != nil {
		return nil, err
	}
	return r.FindByID(ctx, templateID)
}

func (r *ModelRequirementTemplateRepository) SoftDelete(ctx context.Context, templateID string) error {
	if r == nil || r.conn == nil {
		return ErrTaskRepositoryNotConfigured
	}
	templateID = strings.TrimSpace(templateID)
	nowExpr := "now()"
	return r.conn.TransactCtx(ctx, func(ctx context.Context, session storex.Session) error {
		conn := storex.NewSqlConnFromSession(session)
		queries := []struct {
			query string
			args  []any
		}{
			{query: `update public.requirement_template_node_skills set deleted_at = ` + nowExpr + `, updated_at = ` + nowExpr + ` where deleted_at is null and template_node_id in (
				select n.id from public.requirement_template_nodes n
				join public.requirement_template_phases p on p.id = n.template_phase_id
				where n.deleted_at is null and p.deleted_at is null and p.template_id = $1
			)`, args: []any{templateID}},
			{query: `update public.requirement_template_nodes set deleted_at = ` + nowExpr + `, updated_at = ` + nowExpr + ` where deleted_at is null and template_phase_id in (
				select id from public.requirement_template_phases where deleted_at is null and template_id = $1
			)`, args: []any{templateID}},
			{query: `update public.requirement_template_phases set deleted_at = ` + nowExpr + `, updated_at = ` + nowExpr + ` where deleted_at is null and template_id = $1`, args: []any{templateID}},
			{query: `update public.requirement_templates set deleted_at = ` + nowExpr + `, updated_at = ` + nowExpr + `, is_default = false where deleted_at is null and id = $1`, args: []any{templateID}},
		}
		for _, item := range queries {
			if _, err := conn.ExecCtx(ctx, item.query, item.args...); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *ModelRequirementTemplateRepository) findOne(ctx context.Context, query string, args ...any) (*RequirementTemplate, error) {
	if r == nil || r.conn == nil {
		return nil, ErrTaskRepositoryNotConfigured
	}
	var row templateDetailRow
	if err := r.conn.QueryRowCtx(ctx, &row, query, args...); err != nil {
		if errors.Is(err, storex.ErrNotFound) {
			return nil, ErrRequirementTemplateNotFound
		}
		return nil, err
	}
	tpl := &RequirementTemplate{RequirementTemplateSummary: mapTemplateSummaryRow(row.templateRow), LegacyRegionalFlow: row.LegacyRegionalFlow}
	if row.DevelopmentFlow.Valid {
		if err := json.Unmarshal([]byte(row.DevelopmentFlow.String), &tpl.DevelopmentFlow); err != nil {
			return nil, fmt.Errorf("decode template development flow: %w", err)
		}
	}
	phases, err := r.loadPhases(ctx, tpl.ID)
	if err != nil {
		return nil, err
	}
	tpl.Phases = phases
	return tpl, nil
}

func (r *ModelRequirementTemplateRepository) loadPhases(ctx context.Context, templateID string) ([]RequirementTemplatePhase, error) {
	query := `
select id, template_id, owner_role_id, phase_code, phase_name, phase_order
from public.requirement_template_phases
where deleted_at is null and template_id = $1
order by phase_order asc`
	var phaseRows []templatePhaseRow
	if err := r.conn.QueryRowsCtx(ctx, &phaseRows, query, templateID); err != nil {
		return nil, err
	}
	phaseIDs := make([]string, 0, len(phaseRows))
	phaseIndex := make(map[string]int, len(phaseRows))
	phases := make([]RequirementTemplatePhase, 0, len(phaseRows))
	for _, row := range phaseRows {
		phaseIndex[row.ID] = len(phases)
		phaseIDs = append(phaseIDs, row.ID)
		phases = append(phases, RequirementTemplatePhase{
			ID:          row.ID,
			TemplateID:  row.TemplateID,
			OwnerRoleID: row.OwnerRoleID.String,
			PhaseCode:   row.PhaseCode,
			PhaseName:   row.PhaseName,
			PhaseOrder:  int(row.PhaseOrder),
			Nodes:       []RequirementTemplateNode{},
		})
	}
	if len(phaseIDs) == 0 {
		return phases, nil
	}
	nodes, err := r.loadNodes(ctx, templateID)
	if err != nil {
		return nil, err
	}
	for _, node := range nodes {
		idx, ok := phaseIndex[node.TemplatePhaseID]
		if !ok {
			continue
		}
		phases[idx].Nodes = append(phases[idx].Nodes, node)
	}
	return phases, nil
}

func (r *ModelRequirementTemplateRepository) loadNodes(ctx context.Context, templateID string) ([]RequirementTemplateNode, error) {
	query := `
	select n.id, n.template_phase_id, n.role_id, r.role_key, n.category, n.node_code, n.title, n.series, n.node_type, n.sort_order,
       n.default_task_rules, n.description, n.can_skip, n.skip_task_generation, n.prompt_template, n.input_context, n.output_summary,
       coalesce(to_jsonb(n) ->> 'status_text', '') as status_text
from public.requirement_template_nodes n
join public.requirement_template_phases p on p.id = n.template_phase_id
left join public.roles r on r.id = n.role_id
where n.deleted_at is null and p.deleted_at is null and p.template_id = $1
order by p.phase_order asc, n.sort_order asc`
	var rows []templateNodeRow
	if err := r.conn.QueryRowsCtx(ctx, &rows, query, templateID); err != nil {
		return nil, err
	}
	nodes := make([]RequirementTemplateNode, 0, len(rows))
	nodeIndex := make(map[string]int, len(rows))
	for _, row := range rows {
		nodeIndex[row.ID] = len(nodes)
		nodes = append(nodes, RequirementTemplateNode{
			ID:                 row.ID,
			TemplatePhaseID:    row.TemplatePhaseID,
			RoleID:             row.RoleID,
			RoleKey:            row.RoleKey.String,
			Category:           row.Category.String,
			NodeCode:           row.NodeCode,
			Title:              row.Title,
			Description:        row.Description.String,
			Series:             row.Series,
			NodeType:           row.NodeType,
			SortOrder:          int(row.SortOrder),
			CanSkip:            row.CanSkip,
			DefaultTaskRules:   row.DefaultTaskRules.String,
			SkipTaskGeneration: row.SkipTaskGeneration,
			PromptTemplate:     row.PromptTemplate.String,
			InputContext:       row.InputContext,
			OutputSummary:      row.OutputSummary,
			StatusText:         row.StatusText.String,
			Skills:             []RequirementTemplateNodeSkill{},
		})
	}
	if len(nodes) == 0 {
		return nodes, nil
	}
	skills, err := r.loadNodeSkills(ctx, templateID)
	if err != nil {
		return nil, err
	}
	for _, skill := range skills {
		idx, ok := nodeIndex[skill.NodeID]
		if !ok {
			continue
		}
		nodes[idx].Skills = append(nodes[idx].Skills, skill)
	}
	return nodes, nil
}

func (r *ModelRequirementTemplateRepository) loadNodeSkills(ctx context.Context, templateID string) ([]RequirementTemplateNodeSkill, error) {
	query := `
select tns.id, tns.template_node_id, tns.skill_id, s.skill_key, s.name, s.visibility, tns.sort_order, tns.is_default
from public.requirement_template_node_skills tns
join public.requirement_template_nodes n on n.id = tns.template_node_id
join public.requirement_template_phases p on p.id = n.template_phase_id
left join public.skills s on s.id = tns.skill_id and s.deleted_at is null
where tns.deleted_at is null and n.deleted_at is null and p.deleted_at is null and p.template_id = $1
order by p.phase_order asc, n.sort_order asc, tns.sort_order asc`
	var rows []templateNodeSkillRow
	if err := r.conn.QueryRowsCtx(ctx, &rows, query, templateID); err != nil {
		return nil, err
	}
	resp := make([]RequirementTemplateNodeSkill, 0, len(rows))
	for _, row := range rows {
		resp = append(resp, RequirementTemplateNodeSkill{
			ID:         row.ID,
			NodeID:     row.NodeID,
			SkillID:    row.SkillID,
			SkillKey:   row.SkillKey.String,
			Name:       row.Name.String,
			Visibility: row.Visibility.String,
			SortOrder:  int(row.SortOrder),
			IsDefault:  row.IsDefault,
		})
	}
	return resp, nil
}

func mapTemplateSummaryRow(row templateRow) RequirementTemplateSummary {
	return RequirementTemplateSummary{
		ID:          row.ID,
		TemplateKey: row.TemplateKey,
		Name:        row.Name,
		Description: row.Description.String,
		Version:     int(row.Version),
		Status:      row.Status,
		IsDefault:   row.IsDefault,
		Selectable:  row.Selectable,
	}
}

func (t RequirementTemplate) String() string {
	return fmt.Sprintf("template<%s:%d>", t.TemplateKey, t.Version)
}

func (r *ModelRequirementTemplateRepository) writeTemplate(ctx context.Context, conn storex.SqlConn, templateID string, input RequirementTemplateWriteInput) (string, error) {
	now := time.Now()
	phaseIDs := map[string]string{}
	nodeIDs := map[string]string{}
	templateID = strings.TrimSpace(templateID)
	if conn == nil {
		return "", ErrTaskRepositoryNotConfigured
	}
	if templateID == "" {
		templateID = uuid.New().String()
		query := `
insert into public.requirement_templates (
    id, template_key, name, description, version, status, is_default,
    created_at, updated_at, created_by, updated_by, extra
) values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, '{}'::jsonb)`
		if _, err := conn.ExecCtx(ctx, query,
			templateID,
			input.TemplateKey,
			input.Name,
			nilIfBlank(input.Description),
			input.Version,
			input.Status,
			input.IsDefault,
			now,
			now,
			nilIfBlank(input.CreatedBy),
			nilIfBlank(input.UpdatedBy),
		); err != nil {
			return "", err
		}
	} else {
		var exists string
		if err := conn.QueryRowCtx(ctx, &exists, `select id from public.requirement_templates where deleted_at is null and id = $1 limit 1 for update`, templateID); err != nil {
			if errors.Is(err, storex.ErrNotFound) {
				return "", ErrRequirementTemplateNotFound
			}
			return "", err
		}
		query := `
update public.requirement_templates
set template_key = $2,
    name = $3,
    description = $4,
    version = $5,
    status = $6,
    is_default = $7,
    updated_at = $8,
    updated_by = $9
where id = $1 and deleted_at is null`
		if _, err := conn.ExecCtx(ctx, query,
			templateID,
			input.TemplateKey,
			input.Name,
			nilIfBlank(input.Description),
			input.Version,
			input.Status,
			input.IsDefault,
			now,
			nilIfBlank(input.UpdatedBy),
		); err != nil {
			return "", err
		}
		var err error
		phaseIDs, nodeIDs, err = reconcileTemplateIdentity(ctx, conn, templateID, input)
		if err != nil {
			return "", err
		}

	}
	if input.DevelopmentFlow != nil {
		config, err := json.Marshal(input.DevelopmentFlow)
		if err != nil {
			return "", err
		}
		if _, err := conn.ExecCtx(ctx, `
update public.requirement_templates
set extra = jsonb_set(coalesce(extra, '{}'::jsonb), '{developmentFlow}', $2::jsonb, true)
where id = $1`, templateID, string(config)); err != nil {
			return "", err
		}
	}
	if input.IsDefault && strings.EqualFold(input.Status, "PUBLISHED") {
		if _, err := conn.ExecCtx(ctx, `update public.requirement_templates set is_default = false, updated_at = $2 where deleted_at is null and id <> $1`, templateID, now); err != nil {
			return "", err
		}
		if _, err := conn.ExecCtx(ctx, `update public.requirement_templates set is_default = true, updated_at = $2 where deleted_at is null and id = $1`, templateID, now); err != nil {
			return "", err
		}
	}
	for _, phase := range input.Phases {
		phaseID := phaseIDs[phase.PhaseCode]
		if phaseID == "" {
			phaseID = uuid.NewString()
		}
		if _, err := conn.ExecCtx(ctx, `
insert into public.requirement_template_phases (
    id, template_id, owner_role_id, phase_code, phase_name, phase_order,
    created_at, updated_at, created_by, updated_by, extra
) values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, '{}'::jsonb)
on conflict (id) do update set owner_role_id=EXCLUDED.owner_role_id, phase_name=EXCLUDED.phase_name,
 phase_order=EXCLUDED.phase_order, updated_at=EXCLUDED.updated_at, updated_by=EXCLUDED.updated_by`,
			phaseID,
			templateID,
			nilIfBlank(phase.OwnerRoleID),
			phase.PhaseCode,
			phase.PhaseName,
			phase.PhaseOrder,
			now,
			now,
			nilIfBlank(input.CreatedBy),
			nilIfBlank(input.UpdatedBy),
		); err != nil {
			return "", err
		}
		for _, node := range phase.Nodes {
			nodeID := nodeIDs[node.NodeCode]
			if nodeID == "" {
				nodeID = uuid.NewString()
			}
			roleID, err := resolveTemplateNodeRoleID(ctx, conn, node.RoleID, node.Series)
			if err != nil {
				return "", err
			}
			if _, err := conn.ExecCtx(ctx, `
insert into public.requirement_template_nodes (
    id, template_phase_id, role_id, category, node_code, title, description, series, node_type,
    sort_order, can_skip, skip_task_generation, prompt_template, input_context, output_summary, status_text,
    created_at, updated_at, created_by, updated_by, default_task_rules, extra
			) values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14::jsonb, $15::jsonb, $16, $17, $18, $19, $20, $21::jsonb, '{}'::jsonb)
on conflict (id) do update set template_phase_id=EXCLUDED.template_phase_id, role_id=EXCLUDED.role_id,
 category=EXCLUDED.category, title=EXCLUDED.title, description=EXCLUDED.description, series=EXCLUDED.series,
 node_type=EXCLUDED.node_type, sort_order=EXCLUDED.sort_order, can_skip=EXCLUDED.can_skip,
 skip_task_generation=EXCLUDED.skip_task_generation, prompt_template=EXCLUDED.prompt_template,
 input_context=EXCLUDED.input_context, output_summary=EXCLUDED.output_summary, status_text=EXCLUDED.status_text,
 updated_at=EXCLUDED.updated_at, updated_by=EXCLUDED.updated_by, default_task_rules=EXCLUDED.default_task_rules`,
				nodeID,
				phaseID,
				roleID,
				nilIfBlank(node.Category),
				node.NodeCode,
				node.Title,
				nilIfBlank(node.Description),
				node.Series,
				node.NodeType,
				node.SortOrder,
				node.CanSkip,
				node.SkipTaskGeneration,
				nilIfBlank(node.PromptTemplate),
				jsonOrDefault(node.InputContext, "{}"),
				jsonOrDefault(node.OutputSummary, "{}"),
				nilIfBlank(node.StatusText),
				now,
				now,
				nilIfBlank(input.CreatedBy),
				nilIfBlank(input.UpdatedBy),
				nilIfBlank(node.DefaultTaskRules),
			); err != nil {
				return "", err
			}
			for _, skill := range node.Skills {
				if _, err := conn.ExecCtx(ctx, `
insert into public.requirement_template_node_skills (
    id, template_node_id, skill_id, sort_order, is_default,
    created_at, updated_at, created_by, updated_by, extra
) values ($1, $2, $3, $4, $5, $6, $7, $8, $9, '{}'::jsonb)`,
					uuid.New().String(),
					nodeID,
					skill.SkillID,
					skill.SortOrder,
					skill.IsDefault,
					now,
					now,
					nilIfBlank(input.CreatedBy),
					nilIfBlank(input.UpdatedBy),
				); err != nil {
					return "", err
				}
			}
		}
	}

	for code, id := range phaseIDs {
		keep := false
		for _, phase := range input.Phases {
			if phase.PhaseCode == code {
				keep = true
				break
			}
		}
		if !keep {
			if _, err := conn.ExecCtx(ctx, "delete from public.requirement_template_phases where id=$1", id); err != nil {
				return "", err
			}
		}
	}
	return templateID, nil
}

// The existing write contract identifies phases/nodes by their stable codes,
// not display names or client-supplied database IDs.
func reconcileTemplateIdentity(ctx context.Context, conn storex.SqlConn, templateID string, input RequirementTemplateWriteInput) (map[string]string, map[string]string, error) {
	phases := map[string]string{}
	nodes := map[string]string{}
	var oldPhases []struct {
		ID   string `db:"id"`
		Code string `db:"phase_code"`
	}
	var oldNodes []struct {
		ID    string `db:"id"`
		Code  string `db:"node_code"`
		Title string `db:"title"`
	}
	if err := conn.QueryRowsCtx(ctx, &oldPhases, "select id, phase_code from public.requirement_template_phases where template_id=$1 and deleted_at is null for update", templateID); err != nil {
		return nil, nil, err
	}
	if err := conn.QueryRowsCtx(ctx, &oldNodes, `select n.id,n.node_code,n.title from public.requirement_template_nodes n join public.requirement_template_phases p on p.id=n.template_phase_id where p.template_id=$1 and p.deleted_at is null and n.deleted_at is null for update of n`, templateID); err != nil {
		return nil, nil, err
	}
	wanted := map[string]bool{}
	for _, p := range input.Phases {
		for _, n := range p.Nodes {
			if wanted[n.NodeCode] {
				return nil, nil, fmt.Errorf("nodeCode must be unique within a template")
			}
			wanted[n.NodeCode] = true
		}
	}
	for _, p := range oldPhases {
		phases[p.Code] = p.ID
	}
	for _, n := range oldNodes {
		if nodes[n.Code] != "" {
			return nil, nil, fmt.Errorf("template has duplicate nodeCode: %s", n.Code)
		}
		nodes[n.Code] = n.ID
	}
	for _, n := range oldNodes {
		if _, err := conn.ExecCtx(ctx, "delete from public.requirement_template_node_skills where template_node_id=$1", n.ID); err != nil {
			return nil, nil, err
		}
		if !wanted[n.Code] {
			// Remove obsolete references before deleting a node (legacy FK compatibility).
			if _, err := conn.ExecCtx(ctx, "delete from public.workflow_node_bindings where node_id=$1", n.ID); err != nil {
				return nil, nil, err
			}
			if _, err := conn.ExecCtx(ctx, "delete from public.requirement_template_nodes where id=$1", n.ID); err != nil {
				return nil, nil, err
			}
		}
	}
	return phases, nodes, nil
}

func resolveTemplateNodeRoleID(ctx context.Context, conn storex.SqlConn, roleID, series string) (string, error) {
	roleID = strings.TrimSpace(roleID)
	if roleID != "" {
		return roleID, nil
	}
	roleKey := defaultRoleKeyForTemplateSeries(series)
	if roleKey == "" {
		return "", fmt.Errorf("node roleId is required")
	}
	var resolved string
	if err := conn.QueryRowCtx(ctx, &resolved, `select id from public.roles where deleted_at is null and role_key = $1 limit 1`, roleKey); err != nil {
		return "", fmt.Errorf("node role %s not found", roleKey)
	}
	return resolved, nil
}

func defaultRoleKeyForTemplateSeries(series string) string {
	switch strings.ToUpper(strings.TrimSpace(series)) {
	case "P":
		return "PD"
	case "D", "U":
		return "UI"
	case "V":
		return "BE"
	case "T":
		return "QC"
	case "M":
		return "PM"
	case "O":
		return "OPS"
	default:
		return ""
	}
}

func nilIfBlank(raw string) any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	return raw
}

func jsonOrDefault(raw, fallback string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	return raw
}
