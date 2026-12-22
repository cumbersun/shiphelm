package handler

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/gorm"
	"testing"
	"time"
)

func TestAgentHistoryDTOContract(t *testing.T) {
	dto := toAgentDTO(agentRow{ID: "a1", Extra: `{"change_logs":[{"version":"1.0.0","note":"更新指令","createdAt":1789000000}]}`}, agentOwner{})
	body, err := json.Marshal(dto)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		ChangeLogs []struct {
			Version   string
			Note      string
			CreatedAt int64
		}
	}
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	if len(result.ChangeLogs) != 1 || result.ChangeLogs[0].Note != "更新指令" || result.ChangeLogs[0].CreatedAt != 1789000000 {
		t.Fatalf("missing history: %s", body)
	}
}

func TestNextAgentVersion(t *testing.T) {
	for current, expected := range map[string]string{
		"0.0.1": "0.0.2", "v1.2.3": "v1.2.4", "1.2": "1.2.1", "legacy.1": "legacy.2", "": "0.0.2",
	} {
		if actual := nextAgentVersion(current); actual != expected {
			t.Errorf("nextAgentVersion(%q) = %q, want %q", current, actual, expected)
		}
	}
}

func TestAgentHistoryAppendPreservesExistingMetadata(t *testing.T) {
	raw := `{"platformAgentId":"p1","overview":{"oneLineOverview":"保留"},"change_logs":[{"version":"0.0.1","note":"创建 Agent","createdAt":1}]}`
	updated, err := appendAgentChangeLog(raw, "0.0.1", "更新 Agent 配置", time.Unix(2, 0))
	if err != nil {
		t.Fatal(err)
	}
	logs := agentChangeLogsFromExtra(updated)
	if len(logs) != 2 || logs[0].Note != "更新 Agent 配置" || logs[1].CreatedAt != 1 {
		t.Fatalf("history lost: %s", updated)
	}
	if linkedPlatformAgentID(updated) != "p1" || agentOverviewFromExtra(updated).OneLineOverview != "保留" {
		t.Fatalf("metadata lost: %s", updated)
	}
	linked := linkedAgentDisplayExtra(`{"platformAgentId":"p1"}`, updated)
	if len(agentChangeLogsFromExtra(linked)) != 2 || linkedPlatformAgentID(linked) != "p1" {
		t.Fatalf("linked history missing: %s", linked)
	}
}

func TestSaveAgentChangeCommitsHistoryWithConfigOrRollsBack(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			db, mock := newAgentFavoriteSQLMock(t)
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT .*FROM "agents".*FOR UPDATE`).WithArgs("a1", 1).
				WillReturnRows(sqlmock.NewRows([]string{"id", "version", "extra"}).AddRow("a1", "1.0.0", `{"change_logs":[{"version":"0.9.0","note":"old","createdAt":1}]}`))
			update := mock.ExpectExec(`UPDATE "agents" SET "extra"=\$1,"instruction"=\$2,"version"=\$3,"updated_at"=\$4 WHERE id = \$5`).
				WithArgs(historyArgument{}, "new instruction", "1.0.1", sqlmock.AnyArg(), "a1")
			if fail {
				update.WillReturnError(errors.New("write failed"))
				mock.ExpectRollback()
			} else {
				update.WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			}
			err := db.Transaction(func(tx *gorm.DB) error {
				return saveAgentChange(tx, "a1", map[string]any{"instruction": "new instruction"}, "更新 Agent 配置", false)
			})
			if (err != nil) != fail {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

type historyArgument struct{}

func (historyArgument) Match(value driver.Value) bool {
	raw, ok := value.(string)
	if !ok {
		return false
	}
	logs := agentChangeLogsFromExtra(raw)
	return len(logs) == 2 && logs[0].Version == "1.0.1" && logs[0].Note == "更新 Agent 配置" && logs[1].Note == "old"
}

type editedVersionHistoryArgument struct{}

func (editedVersionHistoryArgument) Match(value driver.Value) bool {
	raw, ok := value.(string)
	if !ok {
		return false
	}
	logs := agentChangeLogsFromExtra(raw)
	return len(logs) == 1 && logs[0].Version == "2.0.0"
}
func TestSaveAgentVersionAndHistoryTogether(t *testing.T) {
	db, mock := newAgentFavoriteSQLMock(t)
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .*FROM "agents".*FOR UPDATE`).WillReturnRows(sqlmock.NewRows([]string{"id", "version", "extra"}).AddRow("a1", "1.0.0", "{}"))
	mock.ExpectExec(`UPDATE "agents" SET "extra"=\$1,"version"=\$2,"updated_at"=\$3 WHERE id = \$4`).WithArgs(editedVersionHistoryArgument{}, "2.0.0", sqlmock.AnyArg(), "a1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := db.Transaction(func(tx *gorm.DB) error {
		return saveAgentChange(tx, "a1", map[string]any{"version": "2.0.0"}, "更新 Agent 配置", false)
	}); err != nil {
		t.Fatal(err)
	}
}

type incrementedVersionHistoryArgument struct{}

func (incrementedVersionHistoryArgument) Match(value driver.Value) bool {
	raw, ok := value.(string)
	if !ok {
		return false
	}
	logs := agentChangeLogsFromExtra(raw)
	return len(logs) == 1 && logs[0].Version == "1.2.4"
}

func TestSaveAgentContentChangeIncrementsVersion(t *testing.T) {
	db, mock := newAgentFavoriteSQLMock(t)
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .*FROM "agents".*FOR UPDATE`).WillReturnRows(sqlmock.NewRows([]string{"id", "version", "instruction", "extra"}).AddRow("a1", "1.2.3", "old", "{}"))
	mock.ExpectExec(`UPDATE "agents" SET "extra"=\$1,"instruction"=\$2,"version"=\$3,"updated_at"=\$4 WHERE id = \$5`).WithArgs(incrementedVersionHistoryArgument{}, "new", "1.2.4", sqlmock.AnyArg(), "a1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := db.Transaction(func(tx *gorm.DB) error {
		return saveAgentChange(tx, "a1", map[string]any{"instruction": "new"}, "更新 Agent 配置", false)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSaveAgentOverviewAndSkillChangesIncrementVersion(t *testing.T) {
	for _, tc := range []struct {
		name, extra string
		updates     map[string]any
		skills      bool
	}{
		{name: "overview", extra: `{"overview":{"oneLineOverview":"old"}}`, updates: map[string]any{"extra": `{"overview":{"oneLineOverview":"new"}}`}},
		{name: "skills", extra: `{}`, updates: map[string]any{}, skills: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newAgentFavoriteSQLMock(t)
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT .*FROM "agents".*FOR UPDATE`).WillReturnRows(sqlmock.NewRows([]string{"id", "version", "extra"}).AddRow("a1", "1.2.3", tc.extra))
			mock.ExpectExec(`UPDATE "agents".*"version"=`).WithArgs(sqlmock.AnyArg(), "1.2.4", sqlmock.AnyArg(), "a1").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			if err := db.Transaction(func(tx *gorm.DB) error {
				return saveAgentChange(tx, "a1", tc.updates, "更新 Agent 配置", tc.skills)
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSaveAgentUnchangedContentDoesNotIncrementVersion(t *testing.T) {
	db, mock := newAgentFavoriteSQLMock(t)
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .*FROM "agents".*FOR UPDATE`).WillReturnRows(sqlmock.NewRows([]string{"id", "version", "instruction", "extra"}).AddRow("a1", "1.2.3", "same", "{}"))
	mock.ExpectCommit()
	if err := db.Transaction(func(tx *gorm.DB) error {
		return saveAgentChange(tx, "a1", map[string]any{"instruction": "same"}, "更新 Agent 配置", false)
	}); err != nil {
		t.Fatal(err)
	}
}
