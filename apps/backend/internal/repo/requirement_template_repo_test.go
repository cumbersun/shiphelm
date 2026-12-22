package repo

import (
	"context"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	storex "github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestFindByIDLoadsNonPublicNodeSkills(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	repository := &ModelRequirementTemplateRepository{conn: storex.NewSqlConnFromDB(db)}
	templateID := "template-1"

	mock.ExpectQuery(regexp.QuoteMeta("select id, template_key, name, description, version, status, is_default")).
		WithArgs(templateID).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "template_key", "name", "description", "version", "status", "is_default", "selectable", "development_flow", "legacy_regional_flow",
		}).AddRow(templateID, "tpl", "Template", "", int64(1), "DRAFT", false, true, nil, false))

	mock.ExpectQuery(regexp.QuoteMeta("select id, template_id, owner_role_id, phase_code, phase_name, phase_order")).
		WithArgs(templateID).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "template_id", "owner_role_id", "phase_code", "phase_name", "phase_order",
		}).AddRow("phase-1", templateID, "", "DESIGN", "设计", int64(1)))

	mock.ExpectQuery(regexp.QuoteMeta("select n.id, n.template_phase_id, n.role_id, r.role_key, n.category, n.node_code, n.title, n.series, n.node_type, n.sort_order,")).
		WithArgs(templateID).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "template_phase_id", "role_id", "role_key", "category", "node_code", "title", "series", "node_type", "sort_order",
			"default_task_rules", "description", "can_skip", "skip_task_generation", "prompt_template", "input_context", "output_summary", "status_text",
		}).AddRow("node-1", "phase-1", "role-1", "QC", "QC", "design_1", "需求测试1", "P", "WORKFLOW_CARD", int64(1), "", "", false, false, "", "{}", "{}", "需求测试"))

	mock.ExpectQuery(regexp.QuoteMeta(`where tns.deleted_at is null and n.deleted_at is null and p.deleted_at is null and p.template_id = $1
order by p.phase_order asc, n.sort_order asc, tns.sort_order asc`)).
		WithArgs(templateID).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "template_node_id", "skill_id", "skill_key", "name", "visibility", "sort_order", "is_default",
		}).AddRow("node-skill-1", "node-1", "skill-1", "private-skill", "private-skill", "PRIVATE", int64(1), true))

	tpl, err := repository.FindByID(context.Background(), templateID)
	if err != nil {
		t.Fatalf("FindByID() error = %v", err)
	}
	if len(tpl.Phases) != 1 || len(tpl.Phases[0].Nodes) != 1 {
		t.Fatalf("unexpected template shape: %+v", tpl.Phases)
	}
	skills := tpl.Phases[0].Nodes[0].Skills
	if len(skills) != 1 {
		t.Fatalf("skills len = %d, want 1", len(skills))
	}
	if skills[0].Visibility != "PRIVATE" {
		t.Fatalf("skill visibility = %q, want PRIVATE", skills[0].Visibility)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sql expectations: %v", err)
	}
}
