package logic

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestContextV1DocumentQueryBindsLargeIDSetsAsArrays(t *testing.T) {
	var capturedSQL string
	matcher := sqlmock.QueryMatcherFunc(func(_ string, actualSQL string) error {
		capturedSQL = actualSQL
		if !strings.Contains(actualSQL, "FROM documents AS d") {
			return fmt.Errorf("unexpected query: %s", actualSQL)
		}
		return nil
	})
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(matcher))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	tree := contextV1LargeDocumentQueryTree()
	assets := make([]contextV1AssetRow, contextV1MaxBrowseCandidates)
	for index := range assets {
		assets[index].DocumentID = sql.NullString{String: fmt.Sprintf("00000000-0000-4000-8005-%012d", index), Valid: true}
	}

	// Nine ID sets (including repeated aliases) plus LIMIT must remain ten
	// driver parameters regardless of how many IDs each array contains.
	args := make([]driver.Value, 10)
	for index := range args {
		args[index] = sqlmock.AnyArg()
	}
	mock.ExpectQuery("context-v1 document array query").
		WithArgs(args...).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "doc_key", "version_no", "biz_type", "biz_id", "doc_type", "title", "format", "summary", "updated_at",
		}))

	logicSvc := NewContextV1Logic(context.Background(), &svc.ServiceContext{DefaultDB: db})
	rows, err := logicSvc.loadContextV1Documents(tree, assets)
	if err != nil {
		t.Fatalf("loadContextV1Documents() error = %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("loadContextV1Documents() rows = %d, want 0", len(rows))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	if count := strings.Count(capturedSQL, "= ANY("); count != 9 {
		t.Fatalf("document query contains %d array predicates, want 9: %s", count, capturedSQL)
	}
	if !strings.Contains(capturedSQL, "upper(d.biz_type) = 'WORK_ITEM' AND d.biz_id::text = ANY($6::text[])") {
		t.Fatalf("opaque work-item IDs are not bound through the text-safe predicate: %s", capturedSQL)
	}
	placeholderPattern := regexp.MustCompile(`\$(\d+)`)
	matches := placeholderPattern.FindAllStringSubmatch(capturedSQL, -1)
	maxPlaceholder := 0
	for _, match := range matches {
		value, conversionErr := strconv.Atoi(match[1])
		if conversionErr != nil {
			t.Fatal(conversionErr)
		}
		if value > maxPlaceholder {
			maxPlaceholder = value
		}
	}
	if maxPlaceholder != 10 {
		t.Fatalf("document query max placeholder = $%d, want $10: %s", maxPlaceholder, capturedSQL)
	}
}

func contextV1LargeDocumentQueryTree() *contextV1ScopeTree {
	tree := &contextV1ScopeTree{
		Requirements: make([]contextV1RequirementRow, contextV1MaxRequirementsPerScope),
		Phases:       make([]contextV1PhaseRow, contextV1MaxBrowseCandidates),
		Nodes:        make([]contextV1NodeRow, contextV1MaxBrowseCandidates),
		WorkItems:    make([]contextV1WorkItemRow, contextV1MaxBrowseCandidates),
		Tasks:        make([]contextV1TaskRow, contextV1MaxBrowseCandidates),
	}
	for index := range tree.Requirements {
		tree.Requirements[index].ID = fmt.Sprintf("00000000-0000-4000-8000-%012d", index)
	}
	for index := range tree.Phases {
		tree.Phases[index].ID = fmt.Sprintf("00000000-0000-4000-8001-%012d", index)
		tree.Nodes[index].ID = fmt.Sprintf("00000000-0000-4000-8002-%012d", index)
		tree.WorkItems[index].ID = fmt.Sprintf("legacy-work-item-%d", index)
		tree.Tasks[index].ID = fmt.Sprintf("00000000-0000-4000-8004-%012d", index)
	}
	return tree
}
