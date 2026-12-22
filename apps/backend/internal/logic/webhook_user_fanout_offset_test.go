package logic

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"gateai_aicp/apps/backend/internal/repo"
)

// 这三条断言的是 repo 层的 GORM 语义，本该放在 internal/repo。
// 放不了：那个包的测试目前编译不过（task_repo_test.go 引用了并不存在的
// resolveTaskCompletionArtifactIDs，origin/test 上同样如此），整包测试一条都跑不了。
// 放在这里是为了让它**真的会被执行**——测试不跑等于没有测试。
// 等 internal/repo 的测试包修好，把本文件挪回去。

func newFanoutOffsetSQLMock(t *testing.T) (repo.WebhookRepository, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}
	return repo.NewWebhookRepository(gdb), mock, func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet sql expectations: %v", err)
		}
		_ = sqlDB.Close()
	}
}

// 游标行不存在时**必须报错**，不能返回 0。
//
// 0 的含义是"从 nexus_outbox 最早一条开始扇出"：真按 0 跑下去，
// 第一轮就会把几个月前的历史事件推给所有订阅者，而且因为 UPDATE 命不中任何行、
// 插入又都是 ON CONFLICT DO NOTHING，之后会永远停在同一批上——一次刷屏 + 永久静默停摆。
// 迁移脚本 add_webhook_user_subscriptions.sql 第 5 步负责建这一行；脚本漏跑就得在这里拦住。
func TestReadUserFanoutOffsetMissingRowIsAnError(t *testing.T) {
	repository, mock, cleanup := newFanoutOffsetSQLMock(t)
	defer cleanup()

	mock.ExpectQuery(`SELECT offset_id FROM "webhook_fanout_offsets"`).
		WillReturnRows(sqlmock.NewRows([]string{"offset_id"}))

	got, err := repository.ReadUserFanoutOffset(context.Background())
	if !repo.IsWebhookFanoutOffsetMissing(err) {
		t.Fatalf("缺行应返回 offset-missing，得到 err=%v offset=%d", err, got)
	}
}

func TestReadUserFanoutOffsetReturnsStoredValue(t *testing.T) {
	repository, mock, cleanup := newFanoutOffsetSQLMock(t)
	defer cleanup()

	mock.ExpectQuery(`SELECT offset_id FROM "webhook_fanout_offsets"`).
		WillReturnRows(sqlmock.NewRows([]string{"offset_id"}).AddRow(91024))

	got, err := repository.ReadUserFanoutOffset(context.Background())
	if err != nil || got != 91024 {
		t.Fatalf("offset = %d, err = %v", got, err)
	}
}

// 推进没命中任何行 = 别的实例抢先推进了，或这一行不在。
// 都不能当成"推进成功"——那会把这一批记成已处理，实际谁也没处理。
// pre 与 prod 共用一个库、各跑一套 worker，这种竞争是常态。
func TestAdvanceUserFanoutOffsetNoRowsMeansMoved(t *testing.T) {
	repository, mock, cleanup := newFanoutOffsetSQLMock(t)
	defer cleanup()

	mock.ExpectExec(`UPDATE webhook_fanout_offsets SET offset_id`).
		WillReturnResult(sqlmock.NewResult(0, 0))

	err := repository.AdvanceUserFanoutOffset(context.Background(), 100, 200)
	if !repo.IsWebhookFanoutOffsetMoved(err) {
		t.Fatalf("0 行受影响应返回 offset-moved，得到 %v", err)
	}
}
