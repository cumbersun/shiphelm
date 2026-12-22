package logic

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/queryviews"
	"gateai_aicp/apps/backend/internal/svc"
)

type scheduleCreationViews struct {
	model.QueryViewModel
	row     *model.QueryView
	members []*model.QueryViewMembers
}

func (m *scheduleCreationViews) CreateWithMembers(_ context.Context, row *model.QueryView, members []*model.QueryViewMembers) error {
	m.row, m.members = row, members
	return nil
}

func TestScheduleViewCreationWithoutFolder(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		permission                map[string]interface{}
		entity, space, visibility string
		readUsers                 []string
		management                *queryviews.Settings
		wantErr                   error
	}{
		{name: "member-public", entity: "schedule", space: "space", visibility: "all"},
		{name: "member-custom", entity: "schedule", space: "space", visibility: "custom", readUsers: []string{"reader"}},
		{name: "system-admin", entity: "schedule", space: "space", visibility: "all", permission: map[string]interface{}{"is_system_admin": true}},
		{name: "space-admin", entity: "schedule", space: "space", visibility: "all", permission: map[string]interface{}{"is_space_admin": true, "managed_space_ids": []string{"space"}, "authorized_space_ids": []string{"space"}}},
		{name: "foreign-space", entity: "schedule", space: "other", visibility: "all", wantErr: ErrPermUserGroupSpace},
		{name: "missing-space", entity: "schedule", visibility: "all", wantErr: queryviews.ErrForbidden},
		{name: "managed-schedule", entity: "schedule", space: "space", visibility: "all", management: &queryviews.Settings{}, wantErr: queryviews.ErrForbidden},
		{name: "ordinary-view", entity: "project", space: "space", visibility: "all", wantErr: queryviews.ErrForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &scheduleCreationViews{}
			permission := tc.permission
			if permission == nil {
				permission = map[string]interface{}{"authorized_space_ids": []string{"space"}}
			}
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "owner")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, permission)
			l := NewQueryViewLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{QueryViewModel: store}})
			filter := json.RawMessage(`{"scopePersonIds":["owner"],"timeRangeStart":"2026-11-05","timeRangeEnd":"2026-12-02"}`)
			result, err := l.Create(&CreateQueryViewRequest{Name: "资源日历", Entity: tc.entity, Scope: "space", SpaceID: tc.space, Visibility: tc.visibility, ReadUserIDs: tc.readUsers, Filter: filter, Management: tc.management})
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) || store.row != nil {
					t.Fatalf("err=%v persisted=%+v", err, store.row)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if result == nil || store.row == nil || result.ID != store.row.Id || result.CreatedBy != "owner" || result.SpaceID != "space" || result.Entity != "schedule" || result.Visibility != tc.visibility || !result.EnableWrite {
				t.Fatalf("unexpected created view: %+v persisted=%+v", result, store.row)
			}
			var gotFilter, wantFilter interface{}
			if err := json.Unmarshal(result.Filter, &gotFilter); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(filter, &wantFilter); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(gotFilter, wantFilter) || store.row.Filter != string(result.Filter) {
				t.Fatalf("schedule filter changed: %s", result.Filter)
			}
			if tc.visibility == "custom" && (len(store.members) != 1 || store.members[0].UserId.String != "reader" || store.members[0].Permission != "read") {
				t.Fatalf("missing read grant: %+v", store.members)
			}
		})
	}
}
