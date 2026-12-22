package logic

import (
	"context"
	"database/sql"
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
	"testing"
)

type bugReadPageModel struct {
	model.BugsModel
	rows          []*model.Bugs
	filters       []model.BugsFilter
	offset, limit int
	detailReads   int
}

func (m *bugReadPageModel) FindList(_ context.Context, f model.BugsFilter, offset, limit int) ([]*model.Bugs, int64, error) {
	m.filters = append(m.filters, f)
	m.offset = offset
	m.limit = limit
	return m.rows, 125, nil
}
func (m *bugReadPageModel) CountGrouped(_ context.Context, f model.BugsFilter) ([]model.BugsGroupCount, error) {
	m.filters = append(m.filters, f)
	return []model.BugsGroupCount{{Status: "new", Severity: "major", Count: 100}, {Status: "closed", Severity: "major", Count: 25}}, nil
}

func TestBugReadSearchUsesAllScopeAndBoundedPages(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		l, _, cleanup := newAgentNodeSQLTestLogic(t)
		m := &bugReadPageModel{}
		l.svcCtx.BugsModel = m
		if fallback {
			l.svcCtx.ProjectsModel = nil
		}
		l.ctx = ctxkey.WithAgentBugReadAll(context.WithValue(l.ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{}}))
		result, err := l.SearchBugs(&types.AgentBugSearchRequest{Page: 2, PageSize: 50, ProjectID: "33333333-3333-4333-8333-333333333333", RequirementID: "44444444-4444-4444-8444-444444444444"})
		if err != nil {
			t.Fatal(err)
		}
		if m.offset != 50 || m.limit != 50 || result.Total != 125 || result.OpenCount != 100 || result.Page != 2 || result.HasMore == nil || !*result.HasMore {
			t.Fatalf("pagination lost: %+v, offset=%d limit=%d", result, m.offset, m.limit)
		}
		for _, f := range m.filters {
			if f.BusinessIDs != nil || f.CurrentUserID != "" || f.ProjectId == "" || f.RequirementId == "" {
				t.Fatalf("wrong scope or filters: %+v", f)
			}
		}
		cleanup()
	}
}

func TestBugReadSearchDefaultsAndSummary(t *testing.T) {
	for _, summary := range []bool{false, true} {
		l, _, cleanup := newAgentNodeSQLTestLogic(t)
		m := &bugReadPageModel{}
		l.svcCtx.BugsModel = m
		l.ctx = ctxkey.WithAgentBugReadAll(l.ctx)
		result, err := l.SearchBugs(&types.AgentBugSearchRequest{SummaryOnly: summary})
		if err != nil {
			t.Fatal(err)
		}
		if result.Total != 125 || result.OpenCount != 100 {
			t.Fatalf("wrong totals %+v", result)
		}
		if !summary && (m.limit != 50 || result.Page != 1) {
			t.Fatalf("unbounded default: %d %+v", m.limit, result)
		}
		if summary && (m.limit != 0 || result.Summary == nil) {
			t.Fatal("summary must aggregate without fetching rows")
		}
		cleanup()
	}
}

func TestBugReadPaginationValidatesBeforeQuery(t *testing.T) {
	for _, req := range []types.AgentBugSearchRequest{{Page: -1}, {PageSize: 101}, {Page: 21474837}} {
		l := &AgentMCPLogic{ctx: context.Background()}
		if _, err := l.SearchBugs(&req); err == nil {
			t.Fatal("invalid pagination accepted")
		}
	}
}

func TestBugReadFallbackReturnsRowsWithoutUnboundedDetailReads(t *testing.T) {
	l, mock, cleanup := newAgentNodeSQLTestLogic(t)
	defer cleanup()
	l.ctx = ctxkey.WithAgentBugReadAll(l.ctx)
	m := &bugReadPageModel{rows: []*model.Bugs{{Id: "bug-1", BugNo: "BUG-1", Title: "cross-space bug", Status: "new", Severity: "major"}}}
	l.svcCtx.BugsModel = m
	l.svcCtx.ProjectsModel = nil
	mock.ExpectQuery(`(?is)select .* from .*bug_work_items.*`).WillReturnRows(sqlmock.NewRows([]string{"work_item_id"}))
	result, err := l.SearchBugs(&types.AgentBugSearchRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != 1 || result.Items[0].Title != "cross-space bug" || m.limit != 50 {
		t.Fatalf("wrong result: %+v", result)
	}
	if m.detailReads != 0 {
		t.Fatal("fallback fetched full detail for list rows")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func (m *bugReadPageModel) FindOne(_ context.Context, id string) (*model.Bugs, error) {
	m.detailReads++
	for _, row := range m.rows {
		if row.Id == id {
			return row, nil
		}
	}
	return nil, model.ErrNotFound
}

func TestBugReadDetailRejectsDeletedAndMissing(t *testing.T) {
	for _, rows := range [][]*model.Bugs{nil, {{Id: "11111111-1111-4111-8111-111111111111", DeletedAt: sql.NullTime{Valid: true}}}} {
		l, _, cleanup := newAgentNodeSQLTestLogic(t)
		l.ctx = ctxkey.WithAgentBugReadAll(l.ctx)
		l.svcCtx.BugsModel = &bugReadPageModel{rows: rows}
		_, err := l.GetBugDetail("11111111-1111-4111-8111-111111111111")
		if !errors.Is(err, model.ErrNotFound) {
			t.Fatalf("deleted/missing returned: %v", err)
		}
		cleanup()
	}
}

func TestBugReadNumberResolutionAndOrdinaryScope(t *testing.T) {
	for _, special := range []bool{false, true} {
		l, _, cleanup := newAgentNodeSQLTestLogic(t)
		l.ctx = context.WithValue(l.ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"business-own"}})
		if special {
			l.ctx = ctxkey.WithAgentBugReadAll(l.ctx)
		}
		m := &bugReadPageModel{rows: []*model.Bugs{{Id: "bug-other", BugNo: "BUG-123"}}}
		l.svcCtx.BugsModel = m
		id, err := l.resolveAgentBugRef("BUG-123")
		if err != nil || id != "bug-other" {
			t.Fatalf("%s %v", id, err)
		}
		f := m.filters[0]
		if special && (f.BusinessIDs != nil || f.CurrentUserID != "") {
			t.Fatal("special scope narrowed")
		}
		if !special && (len(f.BusinessIDs) != 1 || f.CurrentUserID != "actor-1") {
			t.Fatal("ordinary scope lost")
		}
		if m.limit != 5 {
			t.Fatal("unbounded resolution")
		}
		cleanup()
	}
}

type bugReadRelations struct {
	model.BugWorkItemsModel
	model.BugBusinessModel
}

func (bugReadRelations) DeleteByBugID(context.Context, string) error               { return nil }
func (bugReadRelations) FindWorkItemIDs(context.Context, string) ([]string, error) { return nil, nil }
func (bugReadRelations) FindWorkItemIDsByAssignee(context.Context, string, string) ([]string, error) {
	return nil, nil
}
func (bugReadRelations) FindBusinessIDs(context.Context, string) ([]string, error) { return nil, nil }

func TestBugReadDetailReturnsCrossScopeContentFromCheckedRow(t *testing.T) {
	for _, ref := range []string{"11111111-1111-4111-8111-111111111111", "BUG-123"} {
		l, _, cleanup := newAgentNodeSQLTestLogic(t)
		l.ctx = ctxkey.WithAgentBugReadAll(context.WithValue(l.ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{}}))
		m := &bugReadPageModel{rows: []*model.Bugs{{
			Id: "11111111-1111-4111-8111-111111111111", BugNo: "BUG-123", Title: "Other space",
			Description: "Full bug detail", Status: "closed", Severity: "major", DiscoveryPhase: "test",
			Resolution: sql.NullString{String: `{"reason":"duplicate","note":"旧的解决说明"}`, Valid: true},
			Note:       sql.NullString{String: "筛选缓存未失效", Valid: true},
		}}}
		l.svcCtx.BugsModel = m
		l.svcCtx.BugWorkItemsModel = bugReadRelations{}
		l.svcCtx.BugBusinessModel = bugReadRelations{}
		l.svcCtx.AttachmentsModel = nil
		l.svcCtx.BugTagRepo = nil
		result, err := l.GetBugDetail(ref)
		if err != nil || result.Description != "Full bug detail" {
			t.Fatalf("%+v %v", result, err)
		}
		if result.ResolutionReason != "duplicate" || result.Note != "筛选缓存未失效" {
			t.Fatalf("resolution fields on %s: %+v", ref, result)
		}
		if m.detailReads != 1 {
			t.Fatal("detail must use the exact row checked for deletion")
		}
		cleanup()
	}
}

func TestBugReadOrdinaryDetailStillDeniesOtherBusiness(t *testing.T) {
	l, mock, cleanup := newAgentNodeSQLTestLogic(t)
	defer cleanup()
	l.ctx = context.WithValue(l.ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{}})
	l.lifecycle = NewLifecycleAPILogic(l.ctx, l.svcCtx)
	const bugID = "11111111-1111-4111-8111-111111111111"
	l.svcCtx.BugsModel = &bugReadPageModel{rows: []*model.Bugs{{Id: bugID, PrimaryBusinessId: "other-business"}}}
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM bug_work_items bw JOIN work_items wi`).
		WithArgs(bugID, "actor-1").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	_, err := l.GetBugDetail(bugID)
	if !errors.Is(err, ErrAgentBugPermissionDenied) {
		t.Fatalf("ordinary permission bypassed: %v", err)
	}
}
