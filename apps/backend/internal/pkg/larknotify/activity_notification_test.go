package larknotify

import (
	"context"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestResolveCommentMentionDMTargetsIncludesCommenterWhenMentioned(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	users := model.NewUsersModel(sqlx.NewSqlConnFromDB(db))
	query := `select .* from "public"\."users" where id in \(\$1,\$2\) and deleted_at is null order by created_at desc`
	mock.ExpectQuery(query).WithArgs("user-1", "user-2").WillReturnRows(sqlmock.NewRows([]string{
		"id", "user_key", "username", "avatar_url", "department", "status", "last_login_at", "created_at", "updated_at", "created_by", "updated_by", "deleted_at", "extra",
	}).
		AddRow("user-1", "ou_user_1", "User One", nil, nil, "ACTIVE", nil, time.Now(), time.Now(), nil, nil, nil, "{}").
		AddRow("user-2", "ou_user_2", "User Two", nil, nil, "ACTIVE", nil, time.Now(), time.Now(), nil, nil, nil, "{}"))

	targets := ResolveCommentMentionDMTargets(context.Background(), CommentMentionPush{
		CommenterUserID:  "user-1",
		MentionedUserIDs: []string{"user-1", "user-2"},
	}, users)
	if len(targets) != 2 {
		t.Fatalf("targets len = %d, want 2 (%#v)", len(targets), targets)
	}
	targetSet := map[string]struct{}{}
	for _, target := range targets {
		targetSet[target] = struct{}{}
	}
	if _, ok := targetSet["ou_user_1"]; !ok {
		t.Fatalf("targets missing ou_user_1: %#v", targets)
	}
	if _, ok := targetSet["ou_user_2"]; !ok {
		t.Fatalf("targets missing ou_user_2: %#v", targets)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sql expectations: %v", err)
	}
}
