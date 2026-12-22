package logic

import (
	"context"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/queryengine"
	queryrequirement "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestReadsRequirementBusinessFromNewTable(t *testing.T) {
	cases := []struct {
		value string
		want  bool
	}{
		{value: "", want: false},
		{value: config.RequirementBusinessReadFromOldTable, want: false},
		{value: "other", want: false},
		{value: config.RequirementBusinessReadFromNewTable, want: true},
	}
	for _, tc := range cases {
		cfg := config.Config{RequirementBusinessReadFromTable: tc.value}
		if got := cfg.ReadsRequirementBusinessFromNewTable(); got != tc.want {
			t.Fatalf("value %q => %v, want %v", tc.value, got, tc.want)
		}
	}
}

func TestOverlayRequirementBusinessLinesReplacesOnlyWhenConfigured(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`
CREATE TABLE requirement_business_line (
    requirement_id text NOT NULL,
    business_id text NOT NULL,
    business_type text NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL,
    deleted_at datetime,
    PRIMARY KEY (requirement_id, business_id, business_type)
)`).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := model.ReplaceRequirementBusinessLines(ctx, db, "req-1", "A", "A", []string{"B"}); err != nil {
		t.Fatal(err)
	}

	oldLogic := &LifecycleAPILogic{ctx: ctx, svcCtx: &svc.ServiceContext{
		Config:    config.Config{RequirementBusinessReadFromTable: config.RequirementBusinessReadFromOldTable},
		DefaultDB: db,
	}}
	businessID, leadID, collaborations, err := oldLogic.overlayRequirementBusinessLines("req-1", "old-initiator", "old-lead", []string{"old-collab"})
	if err != nil {
		t.Fatal(err)
	}
	if businessID != "old-initiator" || leadID != "old-lead" || len(collaborations) != 1 || collaborations[0] != "old-collab" {
		t.Fatalf("old path was replaced: %q %q %#v", businessID, leadID, collaborations)
	}

	newLogic := &LifecycleAPILogic{ctx: ctx, svcCtx: &svc.ServiceContext{
		Config:    config.Config{RequirementBusinessReadFromTable: config.RequirementBusinessReadFromNewTable},
		DefaultDB: db,
	}}
	businessID, leadID, collaborations, err = newLogic.overlayRequirementBusinessLines("req-1", "old-initiator", "old-lead", []string{"old-collab"})
	if err != nil {
		t.Fatal(err)
	}
	if businessID != "A" || leadID != "A" || len(collaborations) != 1 || collaborations[0] != "B" {
		t.Fatalf("new table = %q %q %#v, want A A [B]", businessID, leadID, collaborations)
	}
}

func TestRequirementBusinessFieldResolverSwitchesQuerySQL(t *testing.T) {
	lead := queryengine.BusinessHierarchyResolver{
		BaseResolver: queryengine.DirectColumnResolver{Expression: "r.lead_business_id"},
		LeafAlias:    "r_lead_business_leaf",
	}
	collaborator := queryengine.BusinessHierarchyResolver{
		BaseResolver: queryrequirement.RequirementBusinessResolver{Alias: "rb"},
		LeafAlias:    "r_collaborator_business_leaf",
	}
	logic := &SearchQueryLogic{svcCtx: &svc.ServiceContext{
		Config: config.Config{RequirementBusinessReadFromTable: config.RequirementBusinessReadFromNewTable},
	}}

	switchedLead := logic.requirementBusinessFieldResolver("requirement", "lead_business", lead).(queryengine.BusinessHierarchyResolver)
	resolved, err := switchedLead.BaseResolver.Resolve(queryengine.ResolveContext{ResourceAlias: "r"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resolved.Expression, "requirement_business_line") || !strings.Contains(resolved.Expression, "LEAD") {
		t.Fatalf("lead SQL = %s", resolved.Expression)
	}

	switchedCollaborator := logic.requirementBusinessFieldResolver("requirement", "collaborator_business", collaborator).(queryengine.BusinessHierarchyResolver)
	resolved, err = switchedCollaborator.BaseResolver.Resolve(queryengine.ResolveContext{ResourceAlias: "r"})
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved.Joins) != 1 || resolved.Joins[0].Table != "requirement_business_line" || !strings.Contains(resolved.Joins[0].On, "COLLABORATION") {
		t.Fatalf("collaborator join = %#v", resolved.Joins)
	}

	unchanged := logic.requirementBusinessFieldResolver("project", "lead_business", lead).(queryengine.BusinessHierarchyResolver)
	resolved, err = unchanged.BaseResolver.Resolve(queryengine.ResolveContext{ResourceAlias: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Expression != "r.lead_business_id" {
		t.Fatalf("project lead changed: %s", resolved.Expression)
	}

	oldLogic := &SearchQueryLogic{svcCtx: &svc.ServiceContext{
		Config: config.Config{RequirementBusinessReadFromTable: config.RequirementBusinessReadFromOldTable},
	}}
	kept := oldLogic.requirementBusinessFieldResolver("requirement", "lead_business", lead).(queryengine.BusinessHierarchyResolver)
	resolved, err = kept.BaseResolver.Resolve(queryengine.ResolveContext{ResourceAlias: "r"})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Expression != "r.lead_business_id" {
		t.Fatalf("old config changed lead SQL: %s", resolved.Expression)
	}
}
