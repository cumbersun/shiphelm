package logic

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type favoriteWorkItemsModel struct {
	model.WorkItemsModel
	row *model.WorkItems
	err error
}

func (m *favoriteWorkItemsModel) FindOne(_ context.Context, _ string) (*model.WorkItems, error) {
	return m.row, m.err
}

type favoriteRequirementsModel struct {
	model.RequirementsModel
	spaceID string
	row     *model.Requirements
	err     error
}

type favoriteSkillGrantsModel struct {
	model.SkillGrantsModel
	grantedSkillIDs []string
	spaceIDs        []string
	businessIDs     []string
	userID          string
}

func (m *favoriteSkillGrantsModel) FindGrantedSkillIDs(_ context.Context, spaceIDs, businessIDs []string, userID string) ([]string, error) {
	m.spaceIDs = append([]string(nil), spaceIDs...)
	m.businessIDs = append([]string(nil), businessIDs...)
	m.userID = userID
	return append([]string(nil), m.grantedSkillIDs...), nil
}

func (m *favoriteRequirementsModel) GetSpaceIDByRequirementID(_ context.Context, _ string) (string, error) {
	return m.spaceID, m.err
}

func (m *favoriteRequirementsModel) FindOne(_ context.Context, _ string) (*model.Requirements, error) {
	return m.row, m.err
}

func newSkillFavoriteSQLMock(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet sql expectations: %v", err)
		}
		_ = sqlDB.Close()
	})
	gdb, err := gorm.Open(postgres.New(postgres.Config{
		Conn:                 sqlDB,
		PreferSimpleProtocol: true,
	}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}
	return gdb, mock
}

func TestEnsureSkillVisibleForFavoriteRejectsInvisibleSkill(t *testing.T) {
	err := ensureSkillVisibleForFavorite("skill-1", map[string]bool{"skill-2": true}, false)
	if !errors.Is(err, errSkillNotFound) {
		t.Fatalf("error = %v, want errSkillNotFound", err)
	}
}

func TestEnsureSkillVisibleForFavoriteAllowsVisibleSkillAndAdmin(t *testing.T) {
	if err := ensureSkillVisibleForFavorite("skill-1", map[string]bool{"skill-1": true}, false); err != nil {
		t.Fatalf("visible skill error = %v", err)
	}
	if err := ensureSkillVisibleForFavorite("skill-1", nil, true); err != nil {
		t.Fatalf("admin skill error = %v", err)
	}
}

func TestResolveFavoriteWorkItemScopeAllowsAssignedRequirementWorkItem(t *testing.T) {
	const (
		userID        = "f24aee62-fd31-4f83-a3f0-233dca49bb1e"
		requirementID = "276a453f-c557-4a75-ab1f-688c6aab8a59"
		spaceID       = "6fe15f2e-dd48-4fe4-8ec3-6211b7b3cb26"
		businessID    = "00427249-22a2-4149-a70f-502a1a89469c"
	)
	l := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{
		WorkItemsModel: &favoriteWorkItemsModel{row: &model.WorkItems{
			Id:             "work-item-1",
			RequirementId:  requirementID,
			WorkItemType:   "requirement",
			AssigneeUserId: sql.NullString{String: userID, Valid: true},
		}},
		RequirementsModel: &favoriteRequirementsModel{
			spaceID: spaceID,
			row: &model.Requirements{
				Id:         requirementID,
				BusinessId: sql.NullString{String: businessID, Valid: true},
			},
		},
	}})

	gotSpaceID, gotBusinessID, err := l.resolveFavoriteWorkItemScope("work-item-1", userID)
	if err != nil {
		t.Fatalf("resolveFavoriteWorkItemScope() error = %v", err)
	}
	if gotSpaceID != spaceID || gotBusinessID != businessID {
		t.Fatalf("scope = (%q, %q), want (%q, %q)", gotSpaceID, gotBusinessID, spaceID, businessID)
	}
}

func TestResolveFavoriteWorkItemScopeRejectsDeletedWorkItem(t *testing.T) {
	l := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{
		WorkItemsModel: &favoriteWorkItemsModel{row: &model.WorkItems{
			Id:             "work-item-1",
			RequirementId:  "requirement-1",
			WorkItemType:   "requirement",
			AssigneeUserId: sql.NullString{String: "current-user", Valid: true},
			DeletedAt:      sql.NullTime{Time: time.Now(), Valid: true},
		}},
		RequirementsModel: &favoriteRequirementsModel{spaceID: "space-1", row: &model.Requirements{Id: "requirement-1"}},
	}})

	if _, _, err := l.resolveFavoriteWorkItemScope("work-item-1", "current-user"); !errors.Is(err, errSkillNotFound) {
		t.Fatalf("error = %v, want errSkillNotFound", err)
	}
}

func TestFavoriteVisibleSkillIDsUsesWorkItemSpaceGrant(t *testing.T) {
	const (
		userID     = "f24aee62-fd31-4f83-a3f0-233dca49bb1e"
		skillID    = "00427249-22a2-4149-a70f-502a1a89469c"
		spaceID    = "6fe15f2e-dd48-4fe4-8ec3-6211b7b3cb26"
		businessID = "d31f42e8-bacf-4d02-a11b-c2e43dd0ce24"
	)
	db, mock := newSkillFavoriteSQLMock(t)
	for _, visibility := range []string{"PUBLIC", "PRIVATE", "USERS_GRANTS"} {
		mock.ExpectQuery(`SELECT .*FROM skills s.*` + visibility).
			WillReturnRows(sqlmock.NewRows([]string{"id"}))
	}
	grants := &favoriteSkillGrantsModel{grantedSkillIDs: []string{skillID}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, userID)
	l := NewLifecycleAPILogic(ctx, &svc.ServiceContext{
		DefaultDB: db,
		ModelStores: svc.ModelStores{
			WorkItemsModel: &favoriteWorkItemsModel{row: &model.WorkItems{
				Id:             "work-item-1",
				RequirementId:  "requirement-1",
				WorkItemType:   "requirement",
				AssigneeUserId: sql.NullString{String: userID, Valid: true},
			}},
			RequirementsModel: &favoriteRequirementsModel{
				spaceID: spaceID,
				row: &model.Requirements{
					Id:         "requirement-1",
					BusinessId: sql.NullString{String: businessID, Valid: true},
				},
			},
			SkillGrantsModel: grants,
		},
	})

	visible, allowAll, err := l.favoriteVisibleSkillIDs(skillID, userID, "work-item-1")
	if err != nil {
		t.Fatalf("favoriteVisibleSkillIDs() error = %v", err)
	}
	if allowAll || !visible[skillID] {
		t.Fatalf("visible = %#v, allowAll = %v, want scoped skill", visible, allowAll)
	}
	if len(grants.spaceIDs) != 1 || grants.spaceIDs[0] != spaceID {
		t.Fatalf("grant spaceIDs = %#v, want [%s]", grants.spaceIDs, spaceID)
	}
	if len(grants.businessIDs) != 1 || grants.businessIDs[0] != businessID {
		t.Fatalf("grant businessIDs = %#v, want [%s]", grants.businessIDs, businessID)
	}
	if grants.userID != userID {
		t.Fatalf("grant userID = %q, want %q", grants.userID, userID)
	}
}

func TestNormalizeSkillFavoriteIDRejectsMalformedPathValues(t *testing.T) {
	if _, err := normalizeSkillFavoriteID("not-a-uuid"); !errors.Is(err, errSkillNotFound) {
		t.Fatalf("malformed id error = %v, want errSkillNotFound", err)
	}
	const valid = "4f555cb8-fd67-4daa-8f6c-8e426fa66f2b"
	got, err := normalizeSkillFavoriteID("  " + valid + "  ")
	if err != nil || got != valid {
		t.Fatalf("normalize valid id = %q, %v", got, err)
	}
}

func TestSetSkillFavoriteRowAddsIdempotentlyAndReturnsCount(t *testing.T) {
	db, mock := newSkillFavoriteSQLMock(t)
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO public.skill_favorites (skill_id, user_id) VALUES ($1, $2) ON CONFLICT (user_id, skill_id) DO NOTHING")).
		WithArgs("skill-1", "user-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT count(*) FROM "skill_favorites" WHERE skill_id = $1`)).
		WithArgs("skill-1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(7))

	count, err := setSkillFavoriteRow(db, "user-1", "skill-1", true)
	if err != nil {
		t.Fatalf("setSkillFavoriteRow() error = %v", err)
	}
	if count != 7 {
		t.Fatalf("count = %d, want 7", count)
	}
}

func TestSetSkillFavoriteRowDeletesIdempotentlyAndReturnsCount(t *testing.T) {
	db, mock := newSkillFavoriteSQLMock(t)
	mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM public.skill_favorites WHERE user_id = $1 AND skill_id = $2`)).
		WithArgs("user-1", "skill-1").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT count(*) FROM "skill_favorites" WHERE skill_id = $1`)).
		WithArgs("skill-1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

	count, err := setSkillFavoriteRow(db, "user-1", "skill-1", false)
	if err != nil {
		t.Fatalf("setSkillFavoriteRow() error = %v", err)
	}
	if count != 0 {
		t.Fatalf("count = %d, want 0", count)
	}
}
