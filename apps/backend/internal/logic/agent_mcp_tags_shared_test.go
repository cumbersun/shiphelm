package logic

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/types"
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
	// 第四层：UpdateBug 事务里还有一条 "bug == nil 就是空更新" 的兜底。只改标签时
	// Bug 主记录不动、两条更新路径都不跑，bug 自然是 nil——那一层要单独放行并回读，
	// 否则前三层全放行了还是做不成。这里用源码守卫钉住那段分支存在（它要进事务、
	// 要打库，单测跑不到），删掉就会红。
	source, readErr := os.ReadFile("agent_mcp_bug_logic.go")
	if readErr != nil {
		t.Fatalf("读源码失败: %v", readErr)
	}
	if !strings.Contains(string(source), "if bug == nil && arguments.Patch.TagChanges != nil {") {
		t.Fatal("UpdateBug 少了「只改标签时回读 Bug」那条分支——只打标签会被判成空更新")
	}

	// 反向：真正的空 patch 仍要被拒，别为了放行标签把这道校验废掉。
	if hasAgentBugUpdatePatch(types.AgentBugUpdatePatch{}) {
		t.Fatal("Bug：空 patch 应判成空更新")
	}
	if err := validateAgentProjectPatch(types.AgentProjectPatch{}); err == nil {
		t.Fatal("项目：空 patch 应被拒")
	}
}
