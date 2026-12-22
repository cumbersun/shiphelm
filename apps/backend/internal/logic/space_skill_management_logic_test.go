package logic

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"regexp"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestCanReadGlobalSkillDetailAllowsAuthorizedHistoricalSpaceSkill(t *testing.T) {
	skill := &model.Skills{
		Id:      "skill-1",
		SpaceId: sql.NullString{String: "space-1", Valid: true},
	}

	if !canReadGlobalSkillDetail(skill, false, map[string]bool{"skill-1": true}) {
		t.Fatalf("expected authorized global detail access for historical space skill")
	}
}

func TestCanReadGlobalSkillDetailRejectsUnauthorizedSkill(t *testing.T) {
	skill := &model.Skills{Id: "skill-1"}

	if canReadGlobalSkillDetail(skill, false, map[string]bool{"skill-2": true}) {
		t.Fatalf("expected unauthorized global detail access to be rejected")
	}
}

func TestCanReadGlobalSkillDetailDoesNotBypassPrivateAccessForAdmin(t *testing.T) {
	skill := &model.Skills{Id: "skill-1"}

	if canReadGlobalSkillDetail(skill, true, nil) {
		t.Fatalf("expected admin access to require visibility authorization")
	}
}

func TestNormalizeSkillVersionLabelUsesTwoPartVersion(t *testing.T) {
	cases := map[string]string{
		"":                                 "",
		"1.1":                              "v1.1",
		"v1.1":                             "v1.1",
		"1.0.1":                            "v1.1",
		"v1.0.5":                           "v1.5",
		"v2.1.0":                           "v2.1",
		"v1.99":                            "v1.99",
		"v1.100":                           "v1.0",
		"v100.0":                           "v1.0",
		"v1234.0.1":                        "v1.1",
		"v999999999999999999999999999.0.1": "v1.1",
		"随便输入一段很长很长的版本号": "v1.0",
	}
	for input, want := range cases {
		if got := normalizeSkillVersionLabel(input); got != want {
			t.Fatalf("normalizeSkillVersionLabel(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestSkillVisibilitySupportsOnlyPrivateAndPublic(t *testing.T) {
	for _, visibility := range []string{types.SkillVisibilityPrivate, types.SkillVisibilityPublic, " private ", "public"} {
		if !isSupportedSkillVisibility(visibility) {
			t.Fatalf("expected %q to be supported", visibility)
		}
	}
	if isSupportedSkillVisibility(types.SkillVisibilityUsersGrants) {
		t.Fatal("USERS_GRANTS must no longer be accepted")
	}
	if got := normalizeVisibility(types.SkillVisibilityUsersGrants); got != types.SkillVisibilityPrivate {
		t.Fatalf("legacy USERS_GRANTS normalized to %q, want PRIVATE", got)
	}
}

func TestRequestedCreateSkillVisibilityIsAlwaysPrivate(t *testing.T) {
	for _, requested := range []string{"", types.SkillVisibilityPrivate, types.SkillVisibilityPublic, types.SkillVisibilityUsersGrants} {
		if got := requestedCreateSkillVisibility(requested); got != types.SkillVisibilityPrivate {
			t.Fatalf("requestedCreateSkillVisibility(%q) = %q, want PRIVATE", requested, got)
		}
	}
}

func TestSkillVisibilityUpgradeRequiresSystemAdmin(t *testing.T) {
	spaceAdminContext := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_space_admin": true})
	if (&LifecycleAPILogic{ctx: spaceAdminContext}).isSystemAdmin() {
		t.Fatal("space administrator must not be allowed to upgrade Skill visibility")
	}
	systemAdminContext := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	if !(&LifecycleAPILogic{ctx: systemAdminContext}).isSystemAdmin() {
		t.Fatal("system administrator should be allowed to upgrade Skill visibility")
	}
}

func TestSkillVisibilityChangeLogRoundTripsThroughExtra(t *testing.T) {
	payload := appendSkillVisibilityChangeLog(map[string]any{}, types.SkillVisibilityPrivate, types.SkillVisibilityPublic, "admin-1")
	logs := skillVisibilityChangeLogsFromExtra(skillExtraPayloadJSON(payload))
	if len(logs) != 1 {
		t.Fatalf("expected one visibility change log, got %d", len(logs))
	}
	if logs[0].FromVisibility != types.SkillVisibilityPrivate || logs[0].ToVisibility != types.SkillVisibilityPublic || logs[0].ChangedBy != "admin-1" || logs[0].ChangedAt == 0 {
		t.Fatalf("unexpected visibility change log: %#v", logs[0])
	}
}

func TestSkillVisibilityChangeLogSkipsNoop(t *testing.T) {
	payload := appendSkillVisibilityChangeLog(map[string]any{}, types.SkillVisibilityPrivate, types.SkillVisibilityPrivate, "admin-1")
	if logs := skillVisibilityChangeLogsFromExtra(skillExtraPayloadJSON(payload)); len(logs) != 0 {
		t.Fatalf("no-op visibility update should not be logged: %#v", logs)
	}
}

func TestLoadSkillUsageRecordsOnlyReturnsCurrentUsersRecentCalls(t *testing.T) {
	db, mock := newSkillFavoriteSQLMock(t)
	createdAt := time.Date(2026, 9, 8, 8, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`SELECT sue\.task_id.*FROM public\.skill_usage_events sue.*WHERE sue\.skill_id = \$1 AND sue\.user_id = \$2.*ORDER BY sue\.created_at DESC LIMIT \$3`).
		WithArgs("skill-1", "user-1", 20).
		WillReturnRows(sqlmock.NewRows([]string{"task_id", "work_item_id", "task_title", "user_id", "user_name", "user_avatar_url", "created_at"}).
			AddRow("task-1", "work-1", "检查发布风险", "user-1", "Molly", "https://example.com/molly.png", createdAt))

	logic := &LifecycleAPILogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{DefaultDB: db}}
	records := logic.loadSkillUsageRecords("skill-1", "user-1")
	if len(records) != 1 || records[0].TaskTitle != "检查发布风险" || records[0].UserID != "user-1" || records[0].CreatedAt != createdAt.Unix() {
		t.Fatalf("unexpected usage records: %#v", records)
	}
}

func TestFriendlySkillWriteErrorHidesPostgresLengthError(t *testing.T) {
	rawErr := errors.New("ERROR: value too long for type character varying(128) (SQLSTATE 22001)")

	got := friendlySkillWriteError(rawErr)

	if strings.Contains(got, "SQLSTATE") || strings.Contains(got, "character varying") {
		t.Fatalf("expected database details to be hidden, got %q", got)
	}
	if !strings.Contains(got, "长度超过限制") {
		t.Fatalf("expected friendly length error, got %q", got)
	}
}

func TestFriendlySkillWriteErrorKeepsOtherErrors(t *testing.T) {
	rawErr := errors.New("skill key already exists")

	if got := friendlySkillWriteError(rawErr); got != rawErr.Error() {
		t.Fatalf("friendlySkillWriteError() = %q, want %q", got, rawErr.Error())
	}
}

func TestSkillChangeLogsFromPayloadEnrichesCreatorAvatar(t *testing.T) {
	payload := map[string]any{
		"change_logs": []any{
			map[string]any{
				"version":   "v1.2",
				"note":      "更新说明",
				"createdAt": float64(1782798551),
				"createdBy": "user-1",
			},
		},
	}

	logs := skillChangeLogsFromPayload(payload, map[string]skillCreatorInfo{
		"user-1": {Name: "Joi", AvatarURL: "https://example.com/avatar.png"},
	})

	if len(logs) != 1 {
		t.Fatalf("expected one change log, got %d", len(logs))
	}
	if logs[0].CreatedByName != "Joi" || logs[0].CreatedByAvatarURL != "https://example.com/avatar.png" {
		t.Fatalf("unexpected creator enrichment: %#v", logs[0])
	}
}

func TestLoadSkillCreatorInfoReturnsOwnerAvatar(t *testing.T) {
	db, mock := newSkillFavoriteSQLMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT username, COALESCE(avatar_url, '') AS avatar_url FROM "public"."users" WHERE id = $1 AND deleted_at IS NULL LIMIT $2`)).
		WithArgs("user-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"username", "avatar_url"}).
			AddRow("Molly-UTA-PD", " https://example.com/molly.png "))

	logic := &LifecycleAPILogic{
		ctx:    context.Background(),
		svcCtx: &svc.ServiceContext{DefaultDB: db},
	}

	creator := logic.loadSkillCreatorInfo("user-1")
	if creator.Name != "Molly-UTA-PD" || creator.AvatarURL != "https://example.com/molly.png" {
		t.Fatalf("unexpected creator info: %#v", creator)
	}
}

func TestSkillOverviewRoundTripsThroughExtra(t *testing.T) {
	overview := &types.SkillOverview{
		OneLineOverview:     "检查需求并输出可评审结果",
		Capabilities:        []types.SkillOverviewCard{{Title: "检查需求", Description: "识别需求中的问题。"}},
		Outcomes:            []types.SkillOverviewCard{{Title: "形成评审结论", Description: "输出清晰的评审意见。"}},
		SuitableScenarios:   []string{"目标明确", "材料齐全"},
		UnsuitableScenarios: []string{"缺少访问权限"},
		RequiredInputs:      []string{"任务目标", "需求材料"},
		ExpectedOutputs:     []string{"结构化结果", "风险提示"},
	}
	payload := map[string]any{}
	appendSkillOverview(payload, overview)

	got := skillOverviewFromExtra(skillExtraPayloadJSON(payload))
	if got == nil {
		t.Fatal("expected overview to be restored from skill extra")
	}
	if got.OneLineOverview != overview.OneLineOverview || got.Capabilities[0].Title != "检查需求" || got.Outcomes[0].Title != "形成评审结论" || len(got.RequiredInputs) != 2 || got.ExpectedOutputs[1] != "风险提示" {
		t.Fatalf("unexpected overview round trip: %#v", got)
	}
}

func TestSkillOverviewFromExtraKeepsLegacyRowsCompatible(t *testing.T) {
	if got := skillOverviewFromExtra(`{"change_logs":[]}`); got != nil {
		t.Fatalf("legacy skill extra should not synthesize overview: %#v", got)
	}
	if got := skillOverviewFromExtra("not-json"); got != nil {
		t.Fatalf("invalid skill extra should not expose overview: %#v", got)
	}
}

func TestNormalizeSkillPackageRootUsesUniqueSkillDirectory(t *testing.T) {
	body := buildSkillZipForTest(t, map[string]string{
		"bundle/architect/SKILL.md":       "---\nname: architect\ndescription: test\n---\nbody\n",
		"bundle/architect/scripts/run.sh": "#!/bin/sh\n",
		"bundle/README.md":                "not part of the skill\n",
	})

	normalized, err := normalizeSkillPackageRoot(body, "architect")
	if err != nil {
		t.Fatalf("normalizeSkillPackageRoot() error = %v", err)
	}

	got := readSkillZipForTest(t, normalized)
	if _, ok := got["architect/SKILL.md"]; !ok {
		t.Fatalf("normalized package entries = %v, want architect/SKILL.md", skillZipMapKeys(got))
	}
	if _, ok := got["architect/scripts/run.sh"]; !ok {
		t.Fatalf("normalized package entries = %v, want architect/scripts/run.sh", skillZipMapKeys(got))
	}
	if _, ok := got["architect/architect/SKILL.md"]; ok {
		t.Fatalf("normalized package retained duplicate root: %v", skillZipMapKeys(got))
	}
	if _, ok := got["architect/README.md"]; ok {
		t.Fatalf("normalized package retained file outside skill directory: %v", skillZipMapKeys(got))
	}
}

func TestNormalizeSkillPackageRootRejectsMultipleSkills(t *testing.T) {
	body := buildSkillZipForTest(t, map[string]string{
		"first/SKILL.md":  "---\nname: first\ndescription: test\n---\nbody\n",
		"second/SKILL.md": "---\nname: second\ndescription: test\n---\nbody\n",
	})

	if _, err := normalizeSkillPackageRoot(body, "architect"); err == nil {
		t.Fatal("normalizeSkillPackageRoot() expected multiple SKILL.md error")
	}
}

func buildSkillZipForTest(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		writer, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %q: %v", name, err)
		}
		if _, err := writer.Write([]byte(content)); err != nil {
			t.Fatalf("write zip entry %q: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func readSkillZipForTest(t *testing.T, body []byte) map[string]string {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	result := make(map[string]string, len(reader.File))
	for _, file := range reader.File {
		if file.FileInfo().IsDir() {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			t.Fatalf("open zip entry %q: %v", file.Name, err)
		}
		data, readErr := io.ReadAll(rc)
		closeErr := rc.Close()
		if readErr != nil {
			t.Fatalf("read zip entry %q: %v", file.Name, readErr)
		}
		if closeErr != nil {
			t.Fatalf("close zip entry %q: %v", file.Name, closeErr)
		}
		result[file.Name] = string(data)
	}
	return result
}

func skillZipMapKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	return keys
}

func TestSkillUsageFallsBackToTasksWhenEventQueryFails(t *testing.T) {
	db, mock := newSkillFavoriteSQLMock(t)
	mock.ExpectQuery(`SELECT sue.*FROM public\.skill_usage_events`).WillReturnError(errors.New("events unavailable"))
	mock.ExpectQuery(`SELECT rt.*FROM public\.requirement_tasks`).WithArgs("skill-1", "user-1", 20).WillReturnRows(sqlmock.NewRows([]string{"task_id", "user_id", "task_title", "created_at"}).AddRow("task-1", "user-1", "已完成任务", time.Now()))
	l := &LifecycleAPILogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{DefaultDB: db}}
	records := l.loadSkillUsageRecords("skill-1", "user-1")
	if len(records) != 1 || records[0].TaskID != "task-1" {
		t.Fatalf("missing task usage: %+v", records)
	}
}
