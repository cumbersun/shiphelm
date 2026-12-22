package logic

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestBugNotificationSpaceIDPrefersBugSpace(t *testing.T) {
	projects := &bugSpaceProjectsModel{spaceID: "space-project"}
	l := NewBugLogic(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{ProjectsModel: projects}})

	got := l.notificationSpaceID(&model.Bugs{
		Id:        "bug-1",
		SpaceId:   sql.NullString{String: "space-real", Valid: true},
		ProjectId: sql.NullString{String: "project-1", Valid: true},
	})
	if got != "space-real" {
		t.Fatalf("notificationSpaceID() = %q, want bug.space_id %q", got, "space-real")
	}
	if projects.calls != 0 {
		t.Fatalf("project resolver calls = %d, want 0 when bug.space_id is set", projects.calls)
	}
}

func TestBugNotificationSpaceIDFallsBackToProjectSpaceNotProjectID(t *testing.T) {
	projects := &bugSpaceProjectsModel{spaceID: "space-project"}
	l := NewBugLogic(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{ProjectsModel: projects}})

	got := l.notificationSpaceID(&model.Bugs{
		Id:        "bug-1",
		ProjectId: sql.NullString{String: "project-1", Valid: true},
	})
	if got != "space-project" {
		t.Fatalf("notificationSpaceID() = %q, want project's space %q", got, "space-project")
	}
}

func TestBugNotificationSpaceIDEmptyWhenUnresolvable(t *testing.T) {
	projects := &bugSpaceProjectsModel{err: errors.New("project missing")}
	l := NewBugLogic(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{ProjectsModel: projects}})

	got := l.notificationSpaceID(&model.Bugs{
		Id:        "bug-1",
		ProjectId: sql.NullString{String: "project-1", Valid: true},
	})
	if got != "" {
		t.Fatalf("notificationSpaceID() = %q, want empty so the link omits spaceId", got)
	}
}

func TestBugNotificationSpaceIDByBugIDLoadsBug(t *testing.T) {
	bugs := newFakeBugsModel()
	bugs.store["bug-1"] = &model.Bugs{Id: "bug-1", SpaceId: sql.NullString{String: "space-real", Valid: true}}
	l := NewBugLogic(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{BugsModel: bugs}})

	if got := l.notificationSpaceIDByBugID("bug-1"); got != "space-real" {
		t.Fatalf("notificationSpaceIDByBugID() = %q, want %q", got, "space-real")
	}
	if got := l.notificationSpaceIDByBugID("bug-missing"); got != "" {
		t.Fatalf("notificationSpaceIDByBugID(missing) = %q, want empty", got)
	}
}

// Bug 通知链接的 ?spaceId= 必须是 Bug 所属空间；项目 ID 在前端匹配不到空间，
// 详情页会沿用用户上次选中的空间（BUG-9259）。
func TestBugNotificationsDoNotUseProjectIDAsSpace(t *testing.T) {
	bugLogicSrc, err := os.ReadFile("bug_logic.go")
	if err != nil {
		t.Fatalf("read bug_logic.go: %v", err)
	}
	if strings.Contains(string(bugLogicSrc), "spaceID = bug.ProjectId.String") {
		t.Error("bug_logic.go 仍把 bug.ProjectId 当作通知链接的 spaceId")
	}
	batchSrc, err := os.ReadFile("agent_mcp_bug_batch_logic.go")
	if err != nil {
		t.Fatalf("read agent_mcp_bug_batch_logic.go: %v", err)
	}
	if !strings.Contains(string(batchSrc), "notificationSpaceIDByBugID(") {
		t.Error("批量导入汇总通知没有带上 Bug 所属空间")
	}
}
