package logic

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
)

// 这一组钉的是「需求 / Bug / 项目三处走的是同一套规则」。
//
// 2026-09-21 的 MCP 审查暴露的正是反面：需求侧有打标签能力、Bug 与项目侧没有，
// 两轮审查都因为"同资源族下有 agent 路由"而当成已覆盖跳过，直到用户撞上。
// 补齐时如果在三处各写一份合并/校验，规则会再次各走各的——所以实现只有一份，
// 这里就钉住"三处共用"这件事本身。

// applyAgentTagChanges 是读→合并→写回三步的唯一实现；三个对象只提供两个绑定。
// 这条用例不碰数据库，直接把绑定换成内存桩，验证三步的顺序与传参。
func TestApplyAgentTagChangesReadsMergesThenWrites(t *testing.T) {
	var wroteNames []string
	tags, before, err := applyAgentTagChanges(
		[]types.AgentTagChange{tagChange("add", "宣发"), tagChange("remove", "SP25")},
		func() ([]string, error) { return []string{"协作已确认", "SP25"}, nil },
		func(names []string) ([]types.Tag, error) {
			wroteNames = names
			out := make([]types.Tag, 0, len(names))
			for _, n := range names {
				out = append(out, types.Tag{Name: n, Kind: "CUSTOM"})
			}
			return out, nil
		},
	)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	// 写回的是**合并后的完整列表**：没提到的「协作已确认」必须还在，
	// 否则平台自动打的标签会被模型的一次增量悄悄删掉。
	if len(wroteNames) != 2 || wroteNames[0] != "协作已确认" || wroteNames[1] != "宣发" {
		t.Fatalf("写回的名字 = %v, want [协作已确认 宣发]", wroteNames)
	}
	if len(before) != 2 || before[0] != "协作已确认" || before[1] != "SP25" {
		t.Fatalf("before = %v，change_records 要靠它显示改之前是什么", before)
	}
	if len(tags) != 2 {
		t.Fatalf("tags = %v, want 2 条", tags)
	}
}

// 读失败就不该写：否则"读不到现有标签"会被当成"现在一个标签都没有"，
// 一次 add 就把其余标签全删了。
func TestApplyAgentTagChangesDoesNotWriteWhenReadFails(t *testing.T) {
	wrote := false
	_, _, err := applyAgentTagChanges(
		[]types.AgentTagChange{tagChange("add", "宣发")},
		func() ([]string, error) { return nil, errors.New("boom") },
		func([]string) ([]types.Tag, error) { wrote = true; return nil, nil },
	)
	if err == nil {
		t.Fatal("读失败必须报错")
	}
	if wrote {
		t.Fatal("读失败还写回去了——会把现有标签清空")
	}
}

// 校验对三处是同一份：Bug 与项目的 patch 里也是同一个 *[]AgentTagChange，
// 传 nil 表示本次不动标签，必须放行而不是报"至少 1 条"。
func TestValidateAgentTagChangesSharedAcrossObjects(t *testing.T) {
	if err := validateAgentTagChanges(nil); err != nil {
		t.Fatalf("nil 表示不动标签，应放行，得到 %v", err)
	}
	empty := []types.AgentTagChange{}
	if err := validateAgentTagChanges(&empty); err == nil {
		t.Fatal("空数组是模型写错了，应拒绝")
	}
	conflict := []types.AgentTagChange{tagChange("add", "宣发"), tagChange("remove", "宣发")}
	if err := validateAgentTagChanges(&conflict); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("同一标签又加又删应拒绝，得到 %v", err)
	}
	ok := []types.AgentTagChange{tagChange("add", "宣发")}
	if err := validateAgentTagChanges(&ok); err != nil {
		t.Fatalf("正常增量被拒了: %v", err)
	}
}

// Bug 与项目的 patch 结构体必须真的带上 tag_changes，且 JSON 键与需求侧一致——
// 键名写错的话模型传了也进不来，而且不会报错，属于最难发现的一类。
func TestBugAndProjectPatchesCarryTagChanges(t *testing.T) {
	changes := []types.AgentTagChange{tagChange("add", "宣发")}

	bug := types.AgentBugUpdatePatch{TagChanges: &changes}
	if bug.TagChanges == nil || (*bug.TagChanges)[0].Name != "宣发" {
		t.Fatal("AgentBugUpdatePatch 没带上 tag_changes")
	}
	project := types.AgentProjectPatch{TagChanges: &changes}
	if project.TagChanges == nil || (*project.TagChanges)[0].Name != "宣发" {
		t.Fatal("AgentProjectPatch 没带上 tag_changes")
	}
	assertJSONKeyIsTagChanges(t, bug)
	assertJSONKeyIsTagChanges(t, project)
}

func assertJSONKeyIsTagChanges(t *testing.T, patch any) {
	t.Helper()
	encoded, err := json.Marshal(patch)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(encoded), `"tag_changes"`) {
		t.Fatalf("JSON 键不是 tag_changes，模型传了也进不来: %s", encoded)
	}
}

// 「只改标签」必须算一次有效更新。
//
// 这三条是 2026-09-22 test e2e 撞出来的：确认票照发、用户点了确认，带票重发却被
// "patch 至少要有一个字段" 判成空更新——只打标签这件事整个做不成。
// 单测原先覆盖不到，是因为它在**解码/校验层**，不在 apply 层；apply 的单测再全也照不到。
func TestTagOnlyPatchCountsAsAnUpdate(t *testing.T) {
	changes := []types.AgentTagChange{tagChange("add", "宣发")}

	if !hasAgentBugUpdatePatch(types.AgentBugUpdatePatch{TagChanges: &changes}) {
		t.Fatal("Bug：只给 tag_changes 被判成空更新")
	}
	if err := validateAgentProjectPatch(types.AgentProjectPatch{TagChanges: &changes}); err != nil {
		t.Fatalf("项目：只给 tag_changes 被拒: %v", err)
	}
	if err := validateAgentRequirementPatch(types.AgentRequirementPatch{TagChanges: &changes}); err != nil {
		t.Fatalf("需求：只给 tag_changes 被拒: %v", err)
	}
	// 第四层（行为验证）：完整执行 UpdateBug 事务链路，验证：
	// 1. tag-only PATCH 走回读分支并计为有效更新，写入标签、change_records 与审计日志并提交；
	// 2. tags + 普通字段组合 PATCH 同时生效并记录两类 change_records 与审计日志；
	// 3. 完全空 PATCH 在校验层被拒，不开启事务也不改标签或写审计。
	t.Run("tag_only_patch_commits_tags_change_record_and_audit", func(t *testing.T) {
		const (
			bugID    = "00000000-0000-4000-8000-000000000201"
			spaceID  = "00000000-0000-4000-8000-000000000202"
			actionID = "act_1720000020000_00000000-0000-4000-8000-000000000201"
		)
		now := time.Date(2026, 9, 22, 12, 0, 0, 0, time.UTC)
		logic, mock, closeDB := newAgentAuditTestLogic(t)
		defer closeDB()
		tagRepo, bugTagRepo := newInMemoryBugTagRepos(spaceID, []repo.TagRecord{
			{ID: "tag-existing", SpaceID: spaceID, Name: "既有标签", Kind: "CUSTOM"},
			{ID: "tag-promo", SpaceID: spaceID, Name: "宣发", Kind: "CUSTOM"},
		}, []string{"tag-existing"})
		logic.svcCtx.TagRepo = tagRepo
		logic.svcCtx.BugTagRepo = bugTagRepo

		mock.ExpectBegin()
		expectAgentBugLockRow(mock, bugID, spaceID, "原标题", now)
		expectAgentBugEmptyWorkItems(mock, bugID)
		// tag-only PATCH 不触发 bugs UPDATE，而是回读 Bug（BugLogic.Get）
		expectAgentBugFindOneRow(mock, bugID, spaceID, "原标题", now)
		expectAgentBugEmptyWorkItemsByAssignee(mock, bugID, "user-1")
		expectAgentBugEmptyWorkItems(mock, bugID)
		expectAgentBugEmptyBusinesses(mock, bugID)
		expectAgentBugEmptyAttachments(mock, bugID)
		expectAgentBugEmptyWorkItems(mock, bugID)
		// PutBugTags 回读 Bug 解析 space_id，并在事务内解析标签名称
		expectAgentBugFindOneRow(mock, bugID, spaceID, "原标题", now)
		expectAgentTagLookup(mock, spaceID, "tag-existing", "既有标签", now)
		expectAgentTagLookup(mock, spaceID, "tag-promo", "宣发", now)
		expectAgentBugActionAuditInsert(mock, bugID, actionID)
		mock.ExpectCommit()

		argsJSON, err := json.Marshal(types.AgentBugUpdateArguments{
			BugID: bugID,
			Patch: types.AgentBugUpdatePatch{TagChanges: &changes},
		})
		if err != nil {
			t.Fatal(err)
		}
		resp, err := logic.UpdateBug(bugID, &types.AgentBugUpdateRequest{
			Arguments: argsJSON,
			MCPContext: types.AgentMCPContext{
				ActionID:    actionID,
				SourceApp:   "agent-mcp",
				MCPClientID: "agent-orchestrator",
				RequestID:   "req-tag-only",
				MCPTool:     "codrive.bug.update",
			},
		})
		if err != nil {
			t.Fatalf("tag-only UpdateBug failed: %v", err)
		}
		if !resp.OK || resp.Status != "succeeded" || resp.ActionID != actionID {
			t.Fatalf("unexpected response: %+v", resp)
		}
		if bugTagRepo.replaceCalls != 1 || !reflect.DeepEqual(bugTagRepo.replacedIDs, []string{"tag-existing", "tag-promo"}) {
			t.Fatalf("bug tags replaceCalls=%d replacedIDs=%v", bugTagRepo.replaceCalls, bugTagRepo.replacedIDs)
		}
		if len(resp.ChangeRecords) != 1 || resp.ChangeRecords[0].Field != "tags" ||
			!reflect.DeepEqual(resp.ChangeRecords[0].Before, []string{"既有标签"}) ||
			!reflect.DeepEqual(resp.ChangeRecords[0].After, []string{"既有标签", "宣发"}) {
			t.Fatalf("unexpected change records: %+v", resp.ChangeRecords)
		}
		result, ok := resp.Result.(map[string]any)
		if !ok || result["id"] != bugID || result["title"] != "原标题" {
			t.Fatalf("unexpected result payload: %#v", resp.Result)
		}
		resultTags, ok := result["tags"].([]types.AgentRequirementTag)
		if !ok || len(resultTags) != 2 || resultTags[0].Name != "既有标签" || resultTags[1].Name != "宣发" {
			t.Fatalf("unexpected result tags: %#v", result["tags"])
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("tags_and_ordinary_field_patch_commits_both_and_records_changes", func(t *testing.T) {
		const (
			bugID    = "00000000-0000-4000-8000-000000000203"
			spaceID  = "00000000-0000-4000-8000-000000000202"
			actionID = "act_1720000020000_00000000-0000-4000-8000-000000000203"
		)
		now := time.Date(2026, 9, 22, 12, 0, 0, 0, time.UTC)
		logic, mock, closeDB := newAgentAuditTestLogic(t)
		defer closeDB()
		tagRepo, bugTagRepo := newInMemoryBugTagRepos(spaceID, []repo.TagRecord{
			{ID: "tag-existing", SpaceID: spaceID, Name: "既有标签", Kind: "CUSTOM"},
			{ID: "tag-promo", SpaceID: spaceID, Name: "宣发", Kind: "CUSTOM"},
		}, []string{"tag-existing"})
		logic.svcCtx.TagRepo = tagRepo
		logic.svcCtx.BugTagRepo = bugTagRepo

		mock.ExpectBegin()
		expectAgentBugLockRow(mock, bugID, spaceID, "原标题", now)
		expectAgentBugEmptyWorkItems(mock, bugID)
		// 普通字段更新路径：BugLogic.Update
		expectAgentBugFindOneRow(mock, bugID, spaceID, "原标题", now)
		mock.ExpectExec(`(?is)update "public"\."bugs" set .* where id = \$1`).WillReturnResult(sqlmock.NewResult(0, 1))
		expectAgentBugEmptyWorkItems(mock, bugID)
		expectAgentBugEmptyWorkItems(mock, bugID)
		expectAgentBugEmptyBusinesses(mock, bugID)
		expectAgentBugEmptyAttachments(mock, bugID)
		expectAgentBugEmptyWorkItems(mock, bugID)
		// PutBugTags 回读 Bug 解析 space_id，并在事务内解析标签名称
		expectAgentBugFindOneRow(mock, bugID, spaceID, "修复后标题", now)
		expectAgentTagLookup(mock, spaceID, "tag-existing", "既有标签", now)
		expectAgentTagLookup(mock, spaceID, "tag-promo", "宣发", now)
		expectAgentBugActionAuditInsert(mock, bugID, actionID)
		mock.ExpectCommit()

		argsJSON, err := json.Marshal(types.AgentBugUpdateArguments{
			BugID: bugID,
			Patch: types.AgentBugUpdatePatch{
				Title:      "修复后标题",
				TagChanges: &changes,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		resp, err := logic.UpdateBug(bugID, &types.AgentBugUpdateRequest{
			Arguments: argsJSON,
			MCPContext: types.AgentMCPContext{
				ActionID:    actionID,
				SourceApp:   "agent-mcp",
				MCPClientID: "agent-orchestrator",
				RequestID:   "req-tags-and-title",
				MCPTool:     "codrive.bug.update",
			},
		})
		if err != nil {
			t.Fatalf("combined tags+title UpdateBug failed: %v", err)
		}
		if !resp.OK || resp.Status != "succeeded" {
			t.Fatalf("unexpected response: %+v", resp)
		}
		result := resp.Result.(map[string]any)
		if result["title"] != "修复后标题" {
			t.Fatalf("title not updated: %#v", result)
		}
		var sawTitleChange, sawTagsChange bool
		for _, rec := range resp.ChangeRecords {
			switch rec.Field {
			case "bug.title":
				sawTitleChange = rec.Before == "原标题" && rec.After == "修复后标题"
			case "tags":
				sawTagsChange = reflect.DeepEqual(rec.Before, []string{"既有标签"}) &&
					reflect.DeepEqual(rec.After, []string{"既有标签", "宣发"})
			}
		}
		if !sawTitleChange || !sawTagsChange {
			t.Fatalf("expected both bug.title and tags change records, got %+v", resp.ChangeRecords)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("empty_patch_is_rejected_without_db_or_tag_writes", func(t *testing.T) {
		const (
			bugID    = "00000000-0000-4000-8000-000000000204"
			spaceID  = "00000000-0000-4000-8000-000000000202"
			actionID = "act_1720000020000_00000000-0000-4000-8000-000000000204"
		)
		logic, mock, closeDB := newAgentAuditTestLogic(t)
		defer closeDB()
		tagRepo, bugTagRepo := newInMemoryBugTagRepos(spaceID, nil, nil)
		logic.svcCtx.TagRepo = tagRepo
		logic.svcCtx.BugTagRepo = bugTagRepo

		_, err := logic.UpdateBug(bugID, &types.AgentBugUpdateRequest{
			Arguments: json.RawMessage(`{"bug_id":"` + bugID + `","patch":{}}`),
			MCPContext: types.AgentMCPContext{
				ActionID:    actionID,
				SourceApp:   "agent-mcp",
				MCPClientID: "agent-orchestrator",
				RequestID:   "req-empty",
				MCPTool:     "codrive.bug.update",
			},
		})
		if !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("empty UpdateBug patch error = %v, want ErrAgentValidation", err)
		}
		if bugTagRepo.replaceCalls != 0 {
			t.Fatalf("empty patch must not replace tags, got %d calls", bugTagRepo.replaceCalls)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})

	// 反向：真正的空 patch 仍要被拒，别为了放行标签把这道校验废掉。
	if hasAgentBugUpdatePatch(types.AgentBugUpdatePatch{}) {
		t.Fatal("Bug：空 patch 应判成空更新")
	}
	if err := validateAgentProjectPatch(types.AgentProjectPatch{}); err == nil {
		t.Fatal("项目：空 patch 应被拒")
	}
}

type inMemoryTagRepository struct {
	stubInteractionTagRepository
	bySpaceName map[string]repo.TagRecord
	byID        map[string]repo.TagRecord
}

func (r *inMemoryTagRepository) FindVisibleByName(_ context.Context, spaceID, name string) (repo.TagRecord, error) {
	key := spaceID + "\x00" + strings.ToLower(strings.TrimSpace(name))
	if rec, ok := r.bySpaceName[key]; ok {
		return rec, nil
	}
	return repo.TagRecord{}, repo.ErrTagNotFound
}

type recordingBugTagRepository struct {
	tagRepo      *inMemoryTagRepository
	current      []repo.TagRecord
	replacedIDs  []string
	replaceCalls int
}

func (r *recordingBugTagRepository) ListByBugID(_ context.Context, _ string) ([]repo.TagRecord, error) {
	return append([]repo.TagRecord(nil), r.current...), nil
}

func (r *recordingBugTagRepository) ListByBugIDs(_ context.Context, bugIDs []string) (map[string][]repo.TagRecord, error) {
	out := make(map[string][]repo.TagRecord, len(bugIDs))
	for _, id := range bugIDs {
		out[id] = append([]repo.TagRecord(nil), r.current...)
	}
	return out, nil
}

func (r *recordingBugTagRepository) Replace(_ context.Context, _ string, tagIDs []string, _ string) error {
	r.replaceCalls++
	r.replacedIDs = append([]string(nil), tagIDs...)
	next := make([]repo.TagRecord, 0, len(tagIDs))
	for _, id := range tagIDs {
		if rec, ok := r.tagRepo.byID[id]; ok {
			next = append(next, rec)
		}
	}
	r.current = next
	return nil
}

func newInMemoryBugTagRepos(spaceID string, catalog []repo.TagRecord, initialIDs []string) (*inMemoryTagRepository, *recordingBugTagRepository) {
	tagRepo := &inMemoryTagRepository{
		bySpaceName: make(map[string]repo.TagRecord, len(catalog)),
		byID:        make(map[string]repo.TagRecord, len(catalog)),
	}
	for _, rec := range catalog {
		tagRepo.bySpaceName[spaceID+"\x00"+strings.ToLower(strings.TrimSpace(rec.Name))] = rec
		tagRepo.byID[rec.ID] = rec
	}
	current := make([]repo.TagRecord, 0, len(initialIDs))
	for _, id := range initialIDs {
		if rec, ok := tagRepo.byID[id]; ok {
			current = append(current, rec)
		}
	}
	return tagRepo, &recordingBugTagRepository{tagRepo: tagRepo, current: current}
}

var agentBugTestColumns = []string{
	"id", "bug_no", "bug_seq", "title", "description", "severity", "bug_type", "client_type",
	"discovery_method", "discovery_phase", "reproducible", "auto_source", "expected_result", "actual_result",
	"status", "resolution", "requirement_id", "project_id", "space_id", "primary_business_id", "watchers", "discoverer_id",
	"assignee_user_id", "created_by", "updated_by", "resolved_at", "closed_at", "created_at", "updated_at", "deleted_at", "iteration_id", "note", "retrospective",
}

func agentBugTestRows(bugID, spaceID, title string, now time.Time) *sqlmock.Rows {
	return sqlmock.NewRows(agentBugTestColumns).AddRow(
		bugID, "BUG-201", int64(201), title, "复现描述", "major", "functional", "web",
		"manual", "test", "consistent", "manual", "", "", types.BugStatusNew,
		nil, nil, nil, spaceID, "", nil, nil, nil, "user-1", "user-1", nil, nil, now, now, nil, nil, nil, nil,
	)
}

func expectAgentBugLockRow(mock sqlmock.Sqlmock, bugID, spaceID, title string, now time.Time) {
	mock.ExpectQuery(`(?is)select \* from "bugs" where id = \$1 and deleted_at is null for update`).
		WithArgs(bugID).WillReturnRows(agentBugTestRows(bugID, spaceID, title, now))
}

func expectAgentBugFindOneRow(mock sqlmock.Sqlmock, bugID, spaceID, title string, now time.Time) {
	mock.ExpectQuery(`(?is)select .* from "public"\."bugs" where id = \$1 limit 1`).
		WithArgs(bugID).WillReturnRows(agentBugTestRows(bugID, spaceID, title, now))
}

func expectAgentBugEmptyWorkItems(mock sqlmock.Sqlmock, bugID string) {
	mock.ExpectQuery(`(?is)select bwi\.work_item_id from "public"\."bug_work_items" bwi.*where bwi\.bug_id = \$1`).
		WithArgs(bugID).WillReturnRows(sqlmock.NewRows([]string{"work_item_id"}))
}

func expectAgentBugEmptyWorkItemsByAssignee(mock sqlmock.Sqlmock, bugID, userID string) {
	mock.ExpectQuery(`(?is)select wi\.id from "public"\."bug_work_items" bwi.*where bwi\.bug_id = \$1.*assignee_user_id = \$2`).
		WithArgs(bugID, userID).WillReturnRows(sqlmock.NewRows([]string{"id"}))
}

func expectAgentBugEmptyBusinesses(mock sqlmock.Sqlmock, bugID string) {
	mock.ExpectQuery(`(?is)select business_id from "public"\."bug_business" where bug_id = \$1`).
		WithArgs(bugID).WillReturnRows(sqlmock.NewRows([]string{"business_id"}))
}

func expectAgentBugEmptyAttachments(mock sqlmock.Sqlmock, bugID string) {
	mock.ExpectQuery(`(?is)select count\(\*\) from "public"\."attachments" where entity_type = \$1 and entity_id = \$2`).
		WithArgs("bug", bugID).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`(?is)select id, entity_type, entity_id, file_url, file_name, created_at from "public"\."attachments" where entity_type = \$1 and entity_id = \$2 order by created_at desc limit \$3 offset \$4`).
		WithArgs("bug", bugID, 100, 0).WillReturnRows(sqlmock.NewRows([]string{"id", "entity_type", "entity_id", "file_url", "file_name", "created_at"}))
}

func expectAgentTagLookup(mock sqlmock.Sqlmock, spaceID, tagID, name string, now time.Time) {
	mock.ExpectQuery(`(?is)SELECT \* FROM "tags" WHERE deleted_at IS NULL AND \(name = \$1 AND \(\(kind = 'SYSTEM' AND space_id IS NULL\) OR \(kind = 'CUSTOM' AND space_id = \$2\)\)\) ORDER BY CASE WHEN kind = 'SYSTEM' THEN 0 ELSE 1 END LIMIT \$3`).
		WithArgs(name, spaceID, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "space_id", "name", "code", "kind", "created_by", "updated_by", "created_at", "updated_at", "deleted_at"}).
			AddRow(tagID, spaceID, name, nil, "CUSTOM", "user-1", "user-1", now, now, nil))
}

func expectAgentBugActionAuditInsert(mock sqlmock.Sqlmock, bugID, actionID string) {
	query := `insert into "public"."audit_logs" (resource_type, resource_id, action_type, actor_id, actor_name, actor_ip, prev_state, context, created_at) values ($1, $2, $3, $4, $5, $6, $7, $8, $9) returning id`
	mock.ExpectExec(regexp.QuoteMeta(query)).WithArgs(
		"BUG", bugID, "AGENT_BUG_UPDATE", "user-1", nil, nil, "{}",
		agentAuditContextMatcher{status: "succeeded", actionID: actionID, expectedMCPClientID: "agent-orchestrator"},
		sqlmock.AnyArg(),
	).WillReturnResult(sqlmock.NewResult(1, 1))
}
