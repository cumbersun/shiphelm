package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"testing"
)

func TestAcceptanceCreationReusesOrdinaryMissionNotification(t *testing.T) {
	conn, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	service := NewMissionService(context.Background(), &svc.ServiceContext{})
	service.svcCtx.DefaultDB = db
	service.svcCtx.UsersModel = ordinaryAcceptanceNoticeUsers{}
	mock.ExpectQuery(`SELECT id, user_key, username, avatar_url, department FROM "users"`).WithArgs("reviewer").WillReturnRows(sqlmock.NewRows([]string{"id", "user_key", "username", "avatar_url", "department"}).AddRow("reviewer", "reviewer-key", "复核人", nil, nil))
	calls := 0
	service.sendMissionNotification = func(_ *MissionService, push larknotify.MissionNotificationPush) {
		calls++
		if push.MissionID != "mission" || push.MissionNo != "MIS-0008" || push.AssigneeNames != "复核人" || push.StatusLabel != "待处理" || push.ActionLine != "" || len(push.DMTargets) != 1 {
			t.Fatal("ordinary task notification contract changed", push)
		}
	}
	service.notifyAcceptanceMissionCreated(&model.Mission{ID: "mission", MissionNo: "8", Title: "复检", Status: "pending", SpaceID: "space"}, []model.MissionMember{{UserID: "reviewer", MemberType: "OWNER"}})
	if calls != 1 {
		t.Fatal("ordinary notifier not called", calls)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

type ordinaryAcceptanceNoticeUsers struct{ model.UsersModel }

func (ordinaryAcceptanceNoticeUsers) FindByIDs(context.Context, []string) ([]*model.Users, error) {
	return []*model.Users{{Id: "reviewer", Status: "ACTIVE", Extra: `{"feishu_open_id":"ou_reviewer"}`}}, nil
}
