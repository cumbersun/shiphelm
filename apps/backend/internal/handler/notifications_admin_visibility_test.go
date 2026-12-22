package handler

import (
	"context"
	"database/sql"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestNotificationRequirementAdminVisibility(t *testing.T) {
	for _, tc := range []struct {
		name       string
		permission map[string]interface{}
		want       bool
	}{
		{"system admin without list scope", map[string]interface{}{"is_system_admin": true}, true},
		{"system admin with unrelated scope", map[string]interface{}{"is_system_admin": true, "authorized_business_ids": []string{"other"}}, true},
		{"ordinary without scope", nil, false},
		{"ordinary outside scope", map[string]interface{}{"authorized_business_ids": []string{"other"}}, false},
		{"ordinary authorized scope", map[string]interface{}{"authorized_business_ids": []string{"biz"}}, true},
		{"space admin without authorized scope", map[string]interface{}{"is_space_admin": true}, false},
		{"invalid admin flag", map[string]interface{}{"is_system_admin": "true"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reqs := &summaryRequirements{batchRequirementsModel: &batchRequirementsModel{rows: map[string]*model.Requirements{
				"req": {Id: "req", Title: "Mentioned requirement", BusinessId: sql.NullString{String: "biz", Valid: true}},
			}}}
			s := &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: reqs}}
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "me")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, tc.permission)
			groups := []notifications.Group{{ID: "mention", ObjectType: "requirement", ObjectID: "req"}, {ID: "deleted", ObjectType: "requirement", ObjectID: "deleted"}}
			for _, summary := range []bool{false, true} {
				got, err := notificationVisibleMode(ctx, s, groups, summary)
				if err != nil {
					t.Fatal(err)
				}
				if tc.want {
					if len(got) != 1 || got[0].ID != "mention" {
						t.Fatalf("summary=%v: wanted only live requirement, got %+v", summary, got)
					}
				} else if len(got) != 0 {
					t.Fatalf("summary=%v: unauthorized messages %+v", summary, got)
				}
			}
		})
	}
}
