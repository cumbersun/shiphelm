package logic

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func tagChange(op, name string) types.AgentRequirementTagChange {
	return types.AgentRequirementTagChange{Operation: op, Name: name}
}

// 这一组钉的是「Agent 打标签不能误删别人的标签」。
//
// 人工接口 PUT /api/requirements/:id/tags 传的是完整列表、直接 Replace；需求上还有
// 平台按协作规则自动打的标签。若把 Agent 侧也做成整体替换，模型没回传就等于删掉——
// 与 codrive.node.assign「整体替换顶掉原有成员」同一个坑。所以入参是增量，
// 合并规则必须保证"没提到的原样保留"。
func TestMergeAgentRequirementTagNames(t *testing.T) {
	cases := []struct {
		name    string
		current []string
		changes []types.AgentRequirementTagChange
		want    []string
	}{
		{
			name:    "只加一个：原有的全部保留",
			current: []string{"协作已确认", "SP25"},
			changes: []types.AgentRequirementTagChange{tagChange("add", "SP26")},
			want:    []string{"协作已确认", "SP25", "SP26"},
		},
		{
			name:    "只去一个：其余原样保留",
			current: []string{"协作已确认", "SP25", "SP26"},
			changes: []types.AgentRequirementTagChange{tagChange("remove", "SP25")},
			want:    []string{"协作已确认", "SP26"},
		},
		{
			name:    "加已存在的不重复",
			current: []string{"SP26"},
			changes: []types.AgentRequirementTagChange{tagChange("add", "SP26")},
			want:    []string{"SP26"},
		},
		{
			name:    "去掉不存在的是空操作，不报错",
			current: []string{"SP26"},
			changes: []types.AgentRequirementTagChange{tagChange("remove", "从来没有过")},
			want:    []string{"SP26"},
		},
		{
			name:    "大小写不敏感：remove sp26 能去掉 SP26",
			current: []string{"SP26"},
			changes: []types.AgentRequirementTagChange{tagChange("remove", "sp26")},
			want:    []string{},
		},
		{
			name:    "大小写不敏感去重，但保留已有的原始写法",
			current: []string{"SP26"},
			changes: []types.AgentRequirementTagChange{tagChange("add", "sp26")},
			want:    []string{"SP26"},
		},
		{
			name:    "空名与纯空格忽略，不会写进去",
			current: []string{"SP26"},
			changes: []types.AgentRequirementTagChange{tagChange("add", "   ")},
			want:    []string{"SP26"},
		},
		{
			name:    "一次加多个，顺序稳定",
			current: []string{"A"},
			changes: []types.AgentRequirementTagChange{tagChange("add", "B"), tagChange("add", "C")},
			want:    []string{"A", "B", "C"},
		},
		{
			name:    "加和去混在一次调用里",
			current: []string{"A", "B"},
			changes: []types.AgentRequirementTagChange{tagChange("remove", "A"), tagChange("add", "C")},
			want:    []string{"B", "C"},
		},
		{
			name:    "没有任何当前标签时也能加",
			current: []string{},
			changes: []types.AgentRequirementTagChange{tagChange("add", "SP26")},
			want:    []string{"SP26"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mergeAgentTagNames(tc.current, tc.changes)
			if strings.Join(got, "|") != strings.Join(tc.want, "|") {
				t.Fatalf("合并结果不对\n  当前: %v\n  变更: %+v\n  得到: %v\n  期望: %v", tc.current, tc.changes, got, tc.want)
			}
		})
	}
}

// 平台自动打的标签，Agent 完全没提到时必须活下来——这条单独列出来，
// 因为它就是这个设计存在的理由。
func TestMergeAgentRequirementTagNamesKeepsUntouchedAutoTags(t *testing.T) {
	current := []string{"角色协同已确认", "需要跨端联调"}
	got := mergeAgentTagNames(current, []types.AgentRequirementTagChange{tagChange("add", "SP26")})
	for _, want := range current {
		found := false
		for _, g := range got {
			if g == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("自动标签 %q 被弄丢了，得到 %v", want, got)
		}
	}
}

func TestValidateAgentRequirementPatchTagChanges(t *testing.T) {
	ptr := func(v []types.AgentRequirementTagChange) *[]types.AgentRequirementTagChange { return &v }

	t.Run("只传 tag_changes 是合法的 patch", func(t *testing.T) {
		if err := validateAgentRequirementPatch(types.AgentRequirementPatch{
			TagChanges: ptr([]types.AgentRequirementTagChange{tagChange("add", "SP26")}),
		}); err != nil {
			t.Fatalf("应当通过，却报错: %v", err)
		}
	})

	t.Run("operation 必须是 add 或 remove", func(t *testing.T) {
		err := validateAgentRequirementPatch(types.AgentRequirementPatch{
			TagChanges: ptr([]types.AgentRequirementTagChange{tagChange("replace", "SP26")}),
		})
		if err == nil || !strings.Contains(err.Error(), "operation must be add or remove") {
			t.Fatalf("期望 operation 校验失败，得到: %v", err)
		}
	})

	t.Run("name 不能为空", func(t *testing.T) {
		err := validateAgentRequirementPatch(types.AgentRequirementPatch{
			TagChanges: ptr([]types.AgentRequirementTagChange{tagChange("add", "  ")}),
		})
		if err == nil || !strings.Contains(err.Error(), "name is required") {
			t.Fatalf("期望 name 校验失败，得到: %v", err)
		}
	})

	t.Run("同一个标签既加又去要直接拒绝，不能靠遍历顺序决定", func(t *testing.T) {
		err := validateAgentRequirementPatch(types.AgentRequirementPatch{
			TagChanges: ptr([]types.AgentRequirementTagChange{tagChange("add", "SP26"), tagChange("remove", "sp26")}),
		})
		if err == nil || !strings.Contains(err.Error(), "conflicting operations") {
			t.Fatalf("期望冲突校验失败，得到: %v", err)
		}
	})

	t.Run("空数组与超过 50 条都拒绝", func(t *testing.T) {
		if err := validateAgentRequirementPatch(types.AgentRequirementPatch{
			TagChanges: ptr([]types.AgentRequirementTagChange{}),
		}); err == nil {
			t.Fatal("空数组应当被拒绝")
		}
		many := make([]types.AgentRequirementTagChange, 51)
		for i := range many {
			many[i] = tagChange("add", string(rune('A'+i%26))+string(rune('a'+i/26)))
		}
		if err := validateAgentRequirementPatch(types.AgentRequirementPatch{TagChanges: ptr(many)}); err == nil {
			t.Fatal("51 条应当被拒绝")
		}
	})

	t.Run("status 与 tag_changes 互斥", func(t *testing.T) {
		status := "terminated"
		err := validateAgentRequirementPatch(types.AgentRequirementPatch{
			Status:     &status,
			TagChanges: ptr([]types.AgentRequirementTagChange{tagChange("add", "SP26")}),
		})
		if err == nil || !strings.Contains(err.Error(), "cannot be combined") {
			t.Fatalf("期望互斥校验失败，得到: %v", err)
		}
	})
}

// 打标签（tag_changes）是写能力，但模型改完得能读回来确认，用户也会直接问
// "这条需求有哪些标签"。context 里没有 tags 的话，这两件事都做不到。
func TestAgentRequirementTagsMapsNameCodeKind(t *testing.T) {
	tags := &recordingRequirementTagRepository{
		current: []repo.TagRecord{
			{ID: "t1", Name: "SP26", Code: "sp26", Kind: "CUSTOM"},
			{ID: "t2", Name: "gatepay-l0无感", Code: "gatepay_l0_no_impact", Kind: "SYSTEM"},
		},
	}
	l := &AgentMCPLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{RequirementTagRepo: tags}}

	got := l.agentRequirementTags("requirement-1")

	want := []types.AgentRequirementTag{
		{Name: "SP26", Code: "sp26", Kind: "CUSTOM"},
		{Name: "gatepay-l0无感", Code: "gatepay_l0_no_impact", Kind: "SYSTEM"},
	}
	if len(got) != len(want) {
		t.Fatalf("tags = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("tags[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// **必须序列化成 []，不能是 null。** 模型看到 "tags": null 会当成"读不到标签"，
// 进而退回去猜或者说这条需求没有标签；空数组才明确表示"确实一个都没有"。
func TestAgentRequirementTagsSerializesEmptyAsArrayNotNull(t *testing.T) {
	cases := map[string]*svc.ServiceContext{
		"仓库未配置":  {},
		"仓库报错":   {RequirementTagRepo: failingRequirementTagRepository{}},
		"确实没有标签": {RequirementTagRepo: &recordingRequirementTagRepository{}},
	}
	for name, svcCtx := range cases {
		t.Run(name, func(t *testing.T) {
			l := &AgentMCPLogic{ctx: context.Background(), svcCtx: svcCtx}

			got := l.agentRequirementTags("requirement-1")

			if got == nil {
				t.Fatal("tags 是 nil，会被序列化成 null")
			}
			if len(got) != 0 {
				t.Fatalf("tags = %+v, want 空", got)
			}
			encoded, err := json.Marshal(types.AgentRequirementContextResponse{Tags: got})
			if err != nil {
				t.Fatalf("marshal error = %v", err)
			}
			if !strings.Contains(string(encoded), `"tags":[]`) {
				t.Fatalf("序列化结果不含 \"tags\":[]，实际 = %s", encoded)
			}
		})
	}
}

type failingRequirementTagRepository struct {
	repo.RequirementTagRepository
}

func (failingRequirementTagRepository) ListByRequirementID(context.Context, string) ([]repo.TagRecord, error) {
	return nil, errors.New("database unavailable")
}

// 写侧返回的 tags 必须与 requirement.context 的 tags 同构。
// 直接吐 types.Tag 会漏出 `spaceId` 驼峰键（MCP 契约全是蛇形，且这里恒为空串），
// 还多一个对调用方无用的 id——2026-09-21 test 实测在 requirement.save 的返回里看到过。
// 读写两侧形状不一致，模型会以为是两种东西。
func TestAgentRequirementTagsOfMatchesContextShape(t *testing.T) {
	out := agentTagsOf([]types.Tag{
		{ID: "tag-1", SpaceID: "", Name: "seo验收", Code: "seo_acceptance", Kind: "SYSTEM"},
	})

	encoded, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal error = %v", err)
	}
	got := string(encoded)
	if strings.Contains(got, "spaceId") || strings.Contains(got, `"id"`) {
		t.Fatalf("写侧 tags 漏出了内部字段: %s", got)
	}
	if got != `[{"name":"seo验收","code":"seo_acceptance","kind":"SYSTEM"}]` {
		t.Fatalf("写侧 tags 形状 = %s", got)
	}
}

// 空集合同样要是 []，理由同 context 那条。
func TestAgentRequirementTagsOfEmptyIsArray(t *testing.T) {
	encoded, err := json.Marshal(agentTagsOf(nil))
	if err != nil {
		t.Fatalf("marshal error = %v", err)
	}
	if string(encoded) != "[]" {
		t.Fatalf("空 tags 序列化 = %s，want []", encoded)
	}
}
