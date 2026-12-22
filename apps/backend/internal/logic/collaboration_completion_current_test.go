package logic

import (
	"context"
	"database/sql/driver"
	"errors"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/gorm"
	"strings"
	"testing"
	"time"
)

type containsCollaborationSnapshot string

func (m containsCollaborationSnapshot) Match(v driver.Value) bool {
	s, ok := v.(string)
	return ok && strings.Contains(s, string(m))
}
func TestCollaborationCompletionUsesCurrentTagsWithoutMongo(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "commit", true: "notification_failure_rolls_back"}[fail], func(t *testing.T) {
			db, m, closeDB := newCollaborationNotificationClaimDB(t)
			defer closeDB()
			sc := &svc.ServiceContext{}
			c := config.Config{}
			c.LarkNotify.CollaborationRules = []config.LarkNotifyCollaborationRuleConf{{RuleCode: "promo_rule", TagCodes: []string{"promo"}, ChatID: "test-chat"}}
			sc.SetLiveConfig(&c)
			row := &model.Requirements{Id: "req", Status: "DONE", UpdatedAt: time.Now()}
			m.ExpectBegin()
			m.ExpectQuery("SELECT t.code").WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"code"}).AddRow("promo"))
			m.ExpectExec("INSERT INTO collaboration_completion_events").WithArgs(
				sqlmock.AnyArg(), "req", "req", sqlmock.AnyArg(), "", "", "", "", "",
				containsCollaborationSnapshot(`"tagCodes":["promo"]`), "ACTIVE", sqlmock.AnyArg(), "", sqlmock.AnyArg(),
			).WillReturnResult(sqlmock.NewResult(0, 1))
			e := m.ExpectExec("INSERT INTO collaboration_notification_tasks").WithArgs(sqlmock.AnyArg(), "req", "promo_rule", "test-chat", sqlmock.AnyArg())
			if fail {
				e.WillReturnError(errors.New("notification storage unavailable"))
				m.ExpectRollback()
			} else {
				e.WillReturnResult(sqlmock.NewResult(0, 1))
				m.ExpectCommit()
			}
			err := db.Transaction(func(tx *gorm.DB) error {
				return createCollaborationCompletionEventInTx(context.Background(), tx, sc, row, "ACTIVE")
			})
			if (err != nil) != fail {
				t.Fatalf("unexpected result: %v", err)
			}
			if err := m.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
