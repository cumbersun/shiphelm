package logic

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/queryviews"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

var errMemberValidationPersist = errors.New("member validation reached persistence")

type memberValidationViews struct {
	model.QueryViewModel
	writes  int
	members []*model.QueryViewMembers
}

func (*memberValidationViews) FindOne(context.Context, string) (*model.QueryView, error) {
	return &model.QueryView{Id: "source", Name: "source", Entity: "project", Scope: "space", Visibility: "custom", CreatedBy: "owner", SpaceId: sql.NullString{String: "space", Valid: true}, Filter: "{}", GroupBy: "[]", Sort: "[]", Columns: "[]"}, nil
}
func (m *memberValidationViews) CreateWithMembers(_ context.Context, _ *model.QueryView, members []*model.QueryViewMembers) error {
	m.writes++
	m.members = members
	return errMemberValidationPersist
}
func (m *memberValidationViews) UpdateWithMembers(ctx context.Context, row *model.QueryView, members []*model.QueryViewMembers) error {
	return m.CreateWithMembers(ctx, row, members)
}
func (m *memberValidationViews) CreateWithMembersAndQuickFilters(ctx context.Context, row *model.QueryView, members []*model.QueryViewMembers, _ []*model.QueryViewQuickFilter) error {
	return m.CreateWithMembers(ctx, row, members)
}

type memberValidationSpaces struct{ repo.SpaceRepository }

func (*memberValidationSpaces) Get(context.Context, string) (repo.SpaceRecord, error) {
	return repo.SpaceRecord{ID: "space"}, nil
}

type memberValidationFilters struct {
	model.QueryViewQuickFilterModel
}

func (*memberValidationFilters) ListByViewID(context.Context, string) ([]*model.QueryViewQuickFilter, error) {
	return nil, nil
}

// Exercise each real logic entry; fake only persistence, never the membership validator.
func TestQueryViewMemberValidationAcrossWriteEntries(t *testing.T) {
	for _, entry := range []string{"create", "save-as", "patch"} {
		for _, tc := range []struct {
			name                                           string
			readUsers, writeUsers, readGroups, writeGroups []string
			allow                                          bool
			permission                                     string
		}{
			{name: "read-user", readUsers: []string{"reader"}, allow: true, permission: "read"},
			{name: "read-group", readGroups: []string{"read-group"}, allow: true, permission: "read"},
			{name: "write-user-only", writeUsers: []string{"editor"}, allow: true, permission: "write"},
			{name: "write-group-only", writeGroups: []string{"edit-group"}, allow: true, permission: "write"},
			{name: "write-wins", readUsers: []string{"editor"}, writeUsers: []string{"editor"}, allow: true, permission: "write"},
			{name: "no-members"},
			{name: "blank-write-user", writeUsers: []string{"  "}},
			{name: "blank-write-group", writeGroups: []string{"  "}},
		} {
			t.Run(entry+"/"+tc.name, func(t *testing.T) {
				store := &memberValidationViews{}
				ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "owner")
				ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_space_ids": []string{"space"}})
				l := NewQueryViewLogic(ctx, &svc.ServiceContext{SpaceRepo: &memberValidationSpaces{}, ModelStores: svc.ModelStores{QueryViewModel: store, QueryViewQuickFilterModel: &memberValidationFilters{}}})
				var err error
				switch entry {
				case "create":
					_, err = l.Create(&CreateQueryViewRequest{Name: "new", Entity: "project", Scope: "space", Visibility: "custom", SpaceID: "space", ReadUserIDs: tc.readUsers, WriteUserIDs: tc.writeUsers, ReadGroupIds: tc.readGroups, WriteGroupIds: tc.writeGroups})
				case "save-as":
					_, err = l.SaveAs("source", &SaveAsQueryViewRequest{Name: "copy", Scope: "space", Visibility: "custom", ReadUserIDs: tc.readUsers, WriteUserIDs: tc.writeUsers, ReadGroupIds: tc.readGroups, WriteGroupIds: tc.writeGroups})
				case "patch":
					_, err = l.Patch("source", &PatchQueryViewRequest{ReadUserIDs: &tc.readUsers, WriteUserIDs: &tc.writeUsers, ReadGroupIds: &tc.readGroups, WriteGroupIds: &tc.writeGroups})
				}
				if tc.allow && entry == "create" {
					// Valid members do not bypass space-creation role/folder requirements.
					if !errors.Is(err, queryviews.ErrForbidden) || store.writes != 0 {
						t.Fatalf("creation gate bypassed: %v writes=%d", err, store.writes)
					}
					return
				}
				if tc.allow {
					if !errors.Is(err, errMemberValidationPersist) || store.writes != 1 {
						t.Fatalf("valid members rejected before persistence: err=%v writes=%d", err, store.writes)
					}
					if len(store.members) != 1 || store.members[0].Permission != tc.permission {
						t.Fatalf("unexpected persisted grant: %+v", store.members)
					}
				} else if err == nil || err.Error() != errCustomVisibilityMembersRequired || store.writes != 0 {
					t.Fatalf("empty members must fail without persistence: err=%v writes=%d", err, store.writes)
				}
			})
		}
	}
}

type personalConversionViews struct{ memberValidationViews }

func (*personalConversionViews) FindOne(ctx context.Context, id string) (*model.QueryView, error) {
	row, err := (&memberValidationViews{}).FindOne(ctx, id)
	row.Scope = "personal"
	return row, err
}

func TestQueryViewPersonalToSpaceFailsClosedWithoutManagementStorage(t *testing.T) {
	views := &personalConversionViews{}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "owner")
	l := NewQueryViewLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{QueryViewModel: views}})
	scope := "space"
	if _, err := l.Patch("source", &PatchQueryViewRequest{Scope: &scope}); !errors.Is(err, queryviews.ErrForbidden) || views.writes != 0 {
		t.Fatalf("conversion bypassed creation gate: %v writes=%d", err, views.writes)
	}
}

type readableCopyViews struct {
	memberValidationViews
	visibility string
}

func (m *readableCopyViews) FindOne(ctx context.Context, id string) (*model.QueryView, error) {
	row, err := m.memberValidationViews.FindOne(ctx, id)
	row.Visibility = m.visibility
	return row, err
}

func TestSaveAsOnlyRequiresSourceReadAccess(t *testing.T) {
	for _, visibility := range []string{"all", "custom"} {
		t.Run(visibility, func(t *testing.T) {
			store := &readableCopyViews{visibility: visibility}
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "reader")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_space_ids": []string{"space"}})
			l := NewQueryViewLogic(ctx, &svc.ServiceContext{
				SpaceRepo:   &memberValidationSpaces{},
				ModelStores: svc.ModelStores{QueryViewModel: store, QueryViewQuickFilterModel: &memberValidationFilters{}},
			})
			row, _ := store.FindOne(ctx, "source")
			if err := l.ensureWritable(row, "reader"); err == nil {
				t.Fatal("reader unexpectedly has source write access")
			}
			_, err := l.SaveAs("source", &SaveAsQueryViewRequest{Name: "副本", Scope: "space", Visibility: "all"})
			if visibility == "all" {
				if !errors.Is(err, errMemberValidationPersist) || store.writes != 1 {
					t.Fatalf("readable source rejected: err=%v writes=%d", err, store.writes)
				}
			} else if !errors.Is(err, ErrPermUserGroupSpace) || store.writes != 0 {
				t.Fatalf("unreadable source copied: err=%v writes=%d", err, store.writes)
			}
		})
	}
}
