package logic

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
)

func TestMissionStatusSetOnlyThreeValues(t *testing.T) {
	t.Parallel()
	if missionStatusSet["canceled"] {
		t.Fatal("canceled is not a mission status")
	}
	for _, status := range []string{"pending", "in_progress", "completed"} {
		if !missionStatusSet[status] {
			t.Fatalf("missing status %q", status)
		}
	}
}

func TestFormatMissionNo(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in, want string
	}{
		{"", ""},
		{"1", "MIS-0001"},
		{"12", "MIS-0012"},
		{" 472 ", "MIS-0472"},
		{"MIS-0001", "MIS-0001"},
		{"mis-9", "mis-9"},
	}
	for _, tc := range cases {
		if got := formatMissionNo(tc.in); got != tc.want {
			t.Fatalf("formatMissionNo(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestToMissionDataPrefixesMissionNo(t *testing.T) {
	t.Parallel()
	data := toMissionData(&model.Mission{
		ID:        "6d22a6e1-2ff4-4fc6-b1ad-8c0584bcaa3f",
		SpaceID:   "3c1c0d2a-7b4e-4d5f-9a21-8f6e2c1b0a99",
		MissionNo: "1",
		Title:     "完善任务中心筛选体验",
		Priority:  "P1",
		Status:    "pending",
	}, nil, nil, nil)
	if data.MissionNo != "MIS-0001" {
		t.Fatalf("MissionNo = %q, want MIS-0001", data.MissionNo)
	}
}

func TestToMissionDataIncludesMemberProfile(t *testing.T) {
	data := toMissionData(
		&model.Mission{ID: "mission-1", CreatedBy: sql.NullString{String: "creator", Valid: true}},
		nil,
		[]model.MissionMember{{ID: "member-1", UserID: "watcher", MemberType: "WATCHER"}},
		map[string]types.LifecycleProjectRoleUser{
			"watcher": {ID: "watcher", UserID: "watcher", Username: "关注人", AvatarURL: "https://example.com/watcher.png"},
			"creator": {ID: "creator", UserID: "creator", Username: "创建人", AvatarURL: "https://example.com/creator.png"},
		},
	)
	if data.Members[0].Username != "关注人" || data.Members[0].AvatarURL != "https://example.com/watcher.png" {
		t.Fatalf("member profile = %#v", data.Members[0])
	}
	if data.Creator.Username != "创建人" || data.Creator.AvatarURL != "https://example.com/creator.png" {
		t.Fatalf("creator profile = %#v", data.Creator)
	}
}

func TestMissionServiceListRequiresSpaceID(t *testing.T) {
	service := NewMissionService(context.Background(), &svc.ServiceContext{})
	_, err := service.List(&types.MissionListQuery{Page: 1, PageSize: 20})
	if !errors.Is(err, ErrMissionInvalidInput) {
		t.Fatalf("List without spaceId error = %v, want ErrMissionInvalidInput", err)
	}
	if err == nil || !strings.Contains(err.Error(), "spaceId") {
		t.Fatalf("List without spaceId error = %v, want spaceId in message", err)
	}
}

func TestMissionServiceListRejectsInvalidSpaceID(t *testing.T) {
	service := NewMissionService(context.Background(), &svc.ServiceContext{})
	_, err := service.List(&types.MissionListQuery{SpaceID: "not-a-uuid"})
	if !errors.Is(err, ErrMissionInvalidInput) {
		t.Fatalf("List invalid spaceId error = %v, want ErrMissionInvalidInput", err)
	}
}

func TestMissionServiceListAcceptsCanceledReadStatus(t *testing.T) {
	service := NewMissionService(context.Background(), &svc.ServiceContext{})
	_, err := service.List(&types.MissionListQuery{SpaceID: "6d22a6e1-2ff4-4fc6-b1ad-8c0584bcaa3f", Status: "canceled"})
	if err == nil || !strings.Contains(err.Error(), "missions model not configured") {
		t.Fatalf("List canceled read status must pass validation before accessing the model, error = %v", err)
	}
}

func TestMissionServiceListAcceptsValidSpaceID(t *testing.T) {
	service := NewMissionService(context.Background(), &svc.ServiceContext{})
	_, err := service.List(&types.MissionListQuery{SpaceID: "6d22a6e1-2ff4-4fc6-b1ad-8c0584bcaa3f"})
	if err == nil || !strings.Contains(err.Error(), "missions model not configured") {
		t.Fatalf("List valid spaceId error = %v, want model not configured after validation", err)
	}
}

func TestMissionServiceCreateRequiresSpaceID(t *testing.T) {
	service := NewMissionService(context.Background(), &svc.ServiceContext{})
	_, err := service.Create(&types.CreateMissionRequest{Title: "临时任务"})
	if !errors.Is(err, ErrMissionInvalidInput) {
		t.Fatalf("Create without spaceId error = %v, want ErrMissionInvalidInput", err)
	}
}

func TestMissionServiceCreateSkipsBusinessPermission(t *testing.T) {
	const (
		spaceID    = "0b155ebd-0f1e-4708-8b3e-307201275ce9"
		businessID = "00e84adb-6aa8-4e2e-8213-9e964392d477"
	)
	ctx := ctxWithUserAndPermission("d1503264-e48c-4d79-a5ab-535b365555e1", map[string]interface{}{
		"is_system_admin":         false,
		"is_space_admin":          false,
		"authorized_business_ids": []string{"11111111-1111-1111-1111-111111111111"},
	})
	service := NewMissionService(ctx, &svc.ServiceContext{
		DefaultDB: &gorm.DB{},
		BusinessRepo: &businessRepositoryBusinessRepo{
			rows: map[string]repo.BusinessRecord{businessID: {ID: businessID, Name: "跨空间业务线"}},
		},
		ModelStores: svc.ModelStores{MissionsModel: &model.MissionModel{}},
	})
	_, err := service.Create(&types.CreateMissionRequest{
		SpaceID: spaceID,
		Title:   "跨空间临时任务",
		Businesses: []types.MissionBusinessInput{
			{BusinessID: businessID, BusinessType: "LEAD"},
		},
	})
	if errors.Is(err, ErrMissionPermissionDenied) {
		t.Fatal("Create must not require authorized business scope")
	}
	if err == nil || !strings.Contains(err.Error(), "missions model not configured") {
		t.Fatalf("Create error = %v, want persistence after skipping business permission", err)
	}
}

func TestMissionAccessAllowed(t *testing.T) {
	t.Parallel()
	const (
		totoroSpace = "11111111-1111-1111-1111-111111111111"
		rina03Space = "22222222-2222-2222-2222-222222222222"
		creatorID   = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
		assigneeID  = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
		strangerID  = "cccccccc-cccc-cccc-cccc-cccccccccccc"
	)
	mission := &model.Mission{
		ID:        "33333333-3333-3333-3333-333333333333",
		SpaceID:   rina03Space,
		CreatedBy: sql.NullString{String: creatorID, Valid: true},
	}
	owner := []model.MissionMember{{UserID: assigneeID, MemberType: "OWNER"}}
	participant := []model.MissionMember{{UserID: strangerID, MemberType: "PARTICIPANT"}}

	cases := []struct {
		name            string
		userID          string
		perm            map[string]interface{}
		members         []model.MissionMember
		inBusinessScope bool
		want            bool
	}{
		{
			name:   "system admin",
			userID: strangerID,
			perm:   map[string]interface{}{"is_system_admin": true, "is_space_admin": true},
			want:   true,
		},
		{
			name:   "other space admin cannot skip",
			userID: strangerID,
			perm: map[string]interface{}{
				"is_system_admin":   false,
				"is_space_admin":    true,
				"managed_space_ids": []string{totoroSpace},
			},
			want: false,
		},
		{
			name:   "admin of mission space",
			userID: strangerID,
			perm: map[string]interface{}{
				"is_system_admin":   false,
				"is_space_admin":    true,
				"managed_space_ids": []string{rina03Space},
			},
			want: true,
		},
		{
			name:    "creator without business",
			userID:  creatorID,
			perm:    map[string]interface{}{"is_system_admin": false, "is_space_admin": false},
			members: owner,
			want:    true,
		},
		{
			name:    "assignee without business",
			userID:  assigneeID,
			perm:    map[string]interface{}{"is_system_admin": false, "is_space_admin": false},
			members: owner,
			want:    true,
		},
		{
			name:    "participant can read like the unified mission list",
			userID:  strangerID,
			perm:    map[string]interface{}{"is_system_admin": false, "is_space_admin": false},
			members: participant,
			want:    true,
		},
		{
			name:            "authorized business",
			userID:          strangerID,
			perm:            map[string]interface{}{"is_system_admin": false, "is_space_admin": false},
			inBusinessScope: true,
			want:            true,
		},
		{
			name:    "lark share stranger denied",
			userID:  strangerID,
			perm:    map[string]interface{}{"is_system_admin": false, "is_space_admin": true, "managed_space_ids": []string{totoroSpace}},
			members: owner,
			want:    false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := ctxWithUserAndPermission(tc.userID, tc.perm)
			got := missionAccessAllowed(ctx, mission, tc.userID, tc.members, tc.inBusinessScope)
			if got != tc.want {
				t.Fatalf("missionAccessAllowed = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMissionServiceListUsesManagedSpaceNotGlobalSpaceAdmin(t *testing.T) {
	t.Parallel()
	rina03 := "22222222-2222-2222-2222-222222222222"
	totoro := "11111111-1111-1111-1111-111111111111"
	svcCtx := &svc.ServiceContext{ModelStores: svc.ModelStores{MissionsModel: &model.MissionModel{}}}

	otherAdmin := NewMissionService(ctxWithUserAndPermission("user-1", map[string]interface{}{
		"is_system_admin":         false,
		"is_space_admin":          true,
		"managed_space_ids":       []string{totoro},
		"authorized_business_ids": []string{},
		"authorized_space_ids":    []string{totoro},
	}), svcCtx)
	empty, err := otherAdmin.List(&types.MissionListQuery{SpaceID: rina03, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("other space admin listing rina03: %v", err)
	}
	if empty == nil || empty.Total != 0 || len(empty.List) != 0 {
		t.Fatalf("other space admin must not bypass rina03 list, got %+v", empty)
	}

	spaceAdmin := NewMissionService(ctxWithUserAndPermission("user-1", map[string]interface{}{
		"is_system_admin":   false,
		"is_space_admin":    true,
		"managed_space_ids": []string{rina03},
	}), svcCtx)
	_, err = spaceAdmin.List(&types.MissionListQuery{SpaceID: rina03, Page: 1, PageSize: 20})
	if err == nil || !strings.Contains(err.Error(), "missions model not configured") {
		t.Fatalf("managed space admin should skip business filter, error = %v", err)
	}
}
