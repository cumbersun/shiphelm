package logic

import (
	"context"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestTemplateBoundNodeDeletionMessage(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	l := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{DefaultDB: gdb})
	existing := &repo.RequirementTemplate{Phases: []repo.RequirementTemplatePhase{{Nodes: []repo.RequirementTemplateNode{{ID: "node-id", NodeCode: "design", Title: "需求设计"}}}}}
	err = l.validateTemplateCardDeletion(existing, nil)
	if err == nil || !strings.Contains(err.Error(), "effective template card cannot be deleted") {
		t.Fatalf("existing deletion restriction lost: %v", err)
	}
	kept := []repo.RequirementTemplatePhaseWriteInput{{Nodes: []repo.RequirementTemplateNodeWriteInput{{NodeCode: "design", Title: "新名称"}}}}
	if err = l.validateTemplateCardDeletion(existing, kept); err != nil {
		t.Fatalf("retained node should not query bindings or fail: %v", err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
