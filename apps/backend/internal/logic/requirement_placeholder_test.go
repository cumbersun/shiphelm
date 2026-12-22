package logic

import (
	"context"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
)

// T37：占位判定的唯一依据是 project_key。这组测试钉死键的构造与识别，
// 以及"占位归属在展示层一律为空、ID 照常保留"这条 PD 口径。

func TestPlaceholderProjectKeyIsPerSpaceAndFitsColumn(t *testing.T) {
	t.Parallel()

	const spaceID = "6c6c376f-d0c1-49e3-a708-64c7b11f43fc"
	key := placeholderProjectKeyForSpace(spaceID)

	if !strings.HasSuffix(key, spaceID) {
		t.Fatalf("key must carry the space id, got %q", key)
	}
	// 不同空间必须是不同的键——这正是 T32 配置方案做不到、导致跨空间串号的地方。
	if key == placeholderProjectKeyForSpace("10000000-0000-0000-0000-000000000001") {
		t.Fatal("different spaces must get different placeholder project keys")
	}
	// projects.project_key 是 varchar(64)（2026-08-20 连测试库核实），超了会插入失败。
	if len(key) > 64 {
		t.Fatalf("placeholder project_key must fit varchar(64), got %d chars: %q", len(key), key)
	}
}

func TestIsPlaceholderProjectKey(t *testing.T) {
	t.Parallel()

	if !isPlaceholderProjectKey(placeholderProjectKeyForSpace("space-1")) {
		t.Fatal("generated key must be recognized")
	}
	// 真实项目的 key 绝不能被误判——误判会把用户的项目名在界面上抹成空白。
	for _, key := range []string{"", "AICP-DEMO", "placeholder", "__placeholder_no_owner_", "no_owner"} {
		if isPlaceholderProjectKey(key) {
			t.Fatalf("real project key %q must not be treated as placeholder", key)
		}
	}
}

func TestPlaceholderDisplayNamesAreBlanked(t *testing.T) {
	t.Parallel()

	placeholderKey := placeholderProjectKeyForSpace("space-1")

	if got := placeholderAwareProjectName(placeholderKey, "无"); got != "" {
		t.Fatalf("placeholder project name must render blank, got %q", got)
	}
	if got := placeholderAwareProjectName("AICP-DEMO", "支付项目"); got != "支付项目" {
		t.Fatalf("real project name must be untouched, got %q", got)
	}
	// 业务线跟着项目走：占位项目下的业务线一律不显示名字。
	if got := placeholderAwareBusinessName(placeholderKey, "无"); got != "" {
		t.Fatalf("business under placeholder project must render blank, got %q", got)
	}
	if got := placeholderAwareBusinessName("AICP-DEMO", "支付业务线"); got != "支付业务线" {
		t.Fatalf("real business name must be untouched, got %q", got)
	}
}

func TestRequirementOwnershipStatusMissingFields(t *testing.T) {
	t.Parallel()

	if fields := (requirementOwnershipStatus{}).missingFields(); len(fields) != 0 {
		t.Fatalf("clean ownership must report nothing missing, got %v", fields)
	}
	// F19：字段从 BusinessIsPlaceholder 更名为 BusinessIsUnresolved——
	// 语义由「业务线是占位业务线」变成「业务线为空」，名字必须跟着变，
	// 否则下一个人会照旧理解成"还挂着占位实体"。
	fields := requirementOwnershipStatus{ProjectIsPlaceholder: true, BusinessIsUnresolved: true}.missingFields()
	if len(fields) != 2 {
		t.Fatalf("want both fields reported, got %v", fields)
	}
	// 错误文案会被 Abee 原样转述给用户，必须说清缺什么、去哪补。
	err := errRequirementOwnershipUnresolved(fields)
	for _, want := range []string{"所属项目", "主导业务线", "需求详情页", "补全"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q missing %q", err.Error(), want)
		}
	}
}

// 空间推断的三层兜底。多空间时**绝不能随便挑一个**——挑错了需求会静默建到别人空间里。
func TestResolveRequirementBatchSpaceID(t *testing.T) {
	t.Parallel()

	logicFor := func(ctx context.Context) *AgentMCPLogic {
		return NewAgentMCPLogic(ctx, &svc.ServiceContext{})
	}

	t.Run("显式传入且在授权范围内_优先采用", func(t *testing.T) {
		ctx := ctxWithPermission(map[string]interface{}{"authorized_space_ids": []string{"space-a", "space-b"}})
		got, err := logicFor(ctx).resolveRequirementBatchSpaceID("  space-b  ")
		if err != nil || got != "space-b" {
			t.Fatalf("授权范围内的显式空间必须优先采用，got %q err=%v", got, err)
		}
	})

	t.Run("显式传入但不在授权范围内_必须报错并列出有效ID", func(t *testing.T) {
		// 2026-08-30 真机实测：模型把 space_id 第 4 位 c 写成了 f
		// （6c6c376f… → 6c6f376f…）。原来这里"显式的一律优先"，坏 ID 一路走到占位解析，
		// 报出"该空间还没启用占位项目，请管理员执行 manual__t32…sql"，
		// 把排查方向带成"给一个不存在的空间跑初始化脚本"。
		ctx := ctxWithPermission(map[string]interface{}{"authorized_space_ids": []string{"space-a", "space-b"}})
		got, err := logicFor(ctx).resolveRequirementBatchSpaceID("space-typo")
		if err == nil {
			t.Fatalf("不在授权范围内的 space_id 必须报错，却返回了 %q", got)
		}
		// 错误要能让模型自行纠正：点名坏 ID + 列出有效 ID
		for _, want := range []string{"space-typo", "抄错", "space-a", "space-b"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("错误缺少 %q，模型无法据此纠正：%v", want, err)
			}
		}
		// 绝不能悄悄换成别的空间——用户可能有多个空间，猜错会把需求建到错误的空间里
		if got != "" {
			t.Fatalf("不得在 ID 无效时返回替代空间，却返回了 %q", got)
		}
	})

	t.Run("授权范围为空时保持原行为", func(t *testing.T) {
		// 系统管理员会跳过业务线隔离校验，scope 为空——此时不做授权判断，避免误伤。
		ctx := ctxWithPermission(map[string]interface{}{})
		got, err := logicFor(ctx).resolveRequirementBatchSpaceID("space-any")
		if err != nil || got != "space-any" {
			t.Fatalf("scope 为空时应原样采用显式 space_id，got %q err=%v", got, err)
		}
	})

	t.Run("只有一个授权空间时自动推断", func(t *testing.T) {
		ctx := ctxWithPermission(map[string]interface{}{"authorized_space_ids": []string{"space-only", "space-only"}})
		got, err := logicFor(ctx).resolveRequirementBatchSpaceID("")
		if err != nil || got != "space-only" {
			t.Fatalf("single space must be inferred (after dedupe), got %q err=%v", got, err)
		}
	})

	t.Run("多个授权空间必须报错请用户指明", func(t *testing.T) {
		ctx := ctxWithPermission(map[string]interface{}{"authorized_space_ids": []string{"space-a", "space-b"}})
		got, err := logicFor(ctx).resolveRequirementBatchSpaceID("")
		if err == nil {
			t.Fatalf("ambiguous space must not be guessed, got %q", got)
		}
		if !strings.Contains(err.Error(), "space_id") {
			t.Fatalf("error must tell the model how to fix it, got %q", err.Error())
		}
	})

	t.Run("没有任何授权空间也要报错", func(t *testing.T) {
		if _, err := logicFor(context.Background()).resolveRequirementBatchSpaceID(""); err == nil {
			t.Fatal("missing space must be an actionable error, not a silent default")
		}
	})
}

// 审查抓到的回归点：列表路径构造项目上下文时曾漏掉 ProjectKey，导致置空整条失效。
// 这条测试盯住"上下文里没有 key 就等于没有判定能力"这个事实，提醒任何新增构造点都必须带上它。
func TestProjectContextWithoutKeyCannotDetectPlaceholder(t *testing.T) {
	t.Parallel()

	// 模拟漏填 ProjectKey 的上下文——展示名不会被置空，用户就会看到"无"。
	blind := lifecycleRequirementProjectContext{ProjectID: "p-1", ProjectName: "无"}
	if placeholderAwareProjectName(blind.ProjectKey, blind.ProjectName) == "" {
		t.Fatal("without ProjectKey there is no way to detect a placeholder — this test guards that assumption")
	}

	// 带上 key 才能正确置空。凡是构造该上下文的地方都必须填 ProjectKey。
	seeing := lifecycleRequirementProjectContext{
		ProjectID:   "p-1",
		ProjectKey:  placeholderProjectKeyForSpace("space-1"),
		ProjectName: "无",
	}
	if got := placeholderAwareProjectName(seeing.ProjectKey, seeing.ProjectName); got != "" {
		t.Fatalf("with ProjectKey the placeholder name must be blanked, got %q", got)
	}
}

// 前缀匹配绝不能用 LIKE：project_key 前缀含下划线，而下划线是 LIKE 的单字符通配符。
func TestPlaceholderPrefixIsNotLikePatternSafe(t *testing.T) {
	t.Parallel()

	// 这些字符串在 LIKE '__placeholder_no_owner__:%' 下会被误匹配，但按前缀比较不会。
	for _, decoy := range []string{
		"XXplaceholderXnoXownerXX:space-1",
		"abplaceholder_no_owner__:space-1",
	} {
		if isPlaceholderProjectKey(decoy) {
			t.Fatalf("decoy key %q must not be treated as placeholder — 前缀判定不能退化成 LIKE 通配", decoy)
		}
	}
}


// TestRequirementOwnershipFieldsAreIndependent 锁死 F19 解开的耦合：
// 项目占位 与 业务线为空 是两件独立的事，missingFields 必须能分别报告。
//
// 旧代码在项目占位时直接把业务线也标成占位并 return，F18 之后占位项目不再绑业务线，
// 那个前提不成立——会把「项目占位但业务线已补全」误报成两个字段都缺，
// 用户补完业务线仍被拦，而提示还在让他补一个已经补过的字段。
func TestRequirementOwnershipFieldsAreIndependent(t *testing.T) {
	t.Parallel()

	onlyProject := requirementOwnershipStatus{ProjectIsPlaceholder: true}.missingFields()
	if len(onlyProject) != 1 || onlyProject[0] != "所属项目" {
		t.Fatalf("只有项目未归属时应只报「所属项目」，实际 %v", onlyProject)
	}
	onlyBusiness := requirementOwnershipStatus{BusinessIsUnresolved: true}.missingFields()
	if len(onlyBusiness) != 1 || onlyBusiness[0] != "主导业务线" {
		t.Fatalf("只有业务线为空时应只报「主导业务线」，实际 %v", onlyBusiness)
	}
}
