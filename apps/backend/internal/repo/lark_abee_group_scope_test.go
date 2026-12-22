package repo

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestAbeeGroupScopeUsesActiveBindingSource(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	for _, tc := range []struct {
		chatID string
		auto   bool
		bound  bool
		want   string
	}{
		{"oc_auto", true, true, "auto_requirement"},
		{"oc_bound", false, true, "other_binding"},
		{"oc_unbound", false, false, "unbound"},
	} {
		mock.ExpectQuery(`(?s)FROM lark_chat_bindings.*chat_id = \$1.*deleted_at IS NULL`).
			WithArgs(tc.chatID).
			WillReturnRows(sqlmock.NewRows([]string{"auto_requirement", "has_binding"}).AddRow(tc.auto, tc.bound))
		got, err := AbeeGroupScopeForChat(context.Background(), db, tc.chatID)
		if err != nil || got != tc.want {
			t.Fatalf("chat=%s got=%q err=%v want=%q", tc.chatID, got, err, tc.want)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeAutoRequirementsForChatKeepsDistinctActiveBindings(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	mock.ExpectQuery(`(?s)FROM lark_chat_bindings b.*JOIN requirements r.*JOIN projects p.*b.chat_id = \$1.*bind_source = 'auto'.*LIMIT 2`).
		WithArgs("oc_group").
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_no", "title", "space_id"}).
			AddRow("req-1", "REQ-5237", "群聊日报总结", "space-1").
			AddRow("req-2", "REQ-5300", "其他需求", "space-1"))
	rows, err := AbeeAutoRequirementsForChat(context.Background(), db, "oc_group")
	if err != nil || len(rows) != 2 || rows[0].No != "REQ-5237" || rows[1].ID != "req-2" {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
