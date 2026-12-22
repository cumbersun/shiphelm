package logic

import (
	"os"
	"strings"
	"testing"
)

// TestUnknownSpaceIsDistinguishedFromMissingPlaceholder 锁死「空间不存在」与
// 「空间存在但没准备占位实体」必须分开报。
//
// 2026-08-30 真机实测：模型把 space_id 第 4 位 c 写成了 f
// （6c6c376f… → 6c6f376f…）。当时的表现是：
//   - codrive.business.list 静默返回 total:0（模型据此认定"该空间没有任何业务线"）
//   - 建需求报"该空间还没有启用「无归属」默认项目，请管理员执行 manual__t32…sql"
// 于是排查方向被带成"给一个根本不存在的空间跑初始化脚本"，整轮 E2E 白跑。
//
// 一位之差的 UUID 靠肉眼几乎看不出来，所以必须由系统把这种情况直接点名。
func TestUnknownSpaceIsDistinguishedFromMissingPlaceholder(t *testing.T) {
	raw, err := os.ReadFile("requirement_placeholder.go")
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	src := string(raw)

	if !strings.Contains(src, "func errUnknownSpaceOrPlaceholderMissing(") {
		t.Fatal("缺少「空间不存在 vs 占位未准备」的区分函数")
	}
	// 必须真的去查 spaces 表，而不是只改文案
	if !strings.Contains(src, `Table("spaces")`) {
		t.Error("区分函数没有实际查询 spaces 表，等于没区分")
	}
	// 必须用 id::text 比较——space_id 可能不是合法 UUID，直接比 uuid 列会抛类型错误，
	// 那样又会变成另一条看不懂的报错
	if !strings.Contains(src, `id::text = ?`) {
		t.Error("必须用 id::text 比较：非法 UUID 直接比 uuid 列会报类型错误，换来另一条看不懂的报错")
	}
	// 文案必须点名「ID 可能抄错」，并明确阻止去跑初始化脚本
	for _, want := range []string{"指定的空间不存在", "抄错", "不要为这个 ID 执行任何初始化脚本"} {
		if !strings.Contains(src, want) {
			t.Errorf("错误文案缺少关键信息 %q——它会被 Abee 原样转述给用户", want)
		}
	}

	// 调用点：显式单一 space_id 的地方必须走新函数
	rawBatch, err := os.ReadFile("agent_mcp_requirement_batch_logic.go")
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if strings.Contains(string(rawBatch), "return errPlaceholderNotPreparedForSpace(spaceID)") {
		t.Error("仍有显式 space_id 的调用点直接返回「占位未准备」，没有先判断空间是否存在")
	}
}

// TestExplicitSpaceIDMustBeAuthorized 锁死：显式传来的 space_id 必须在授权范围内。
//
// 这是"打错一位"的第一道拦截——比占位解析那道更靠前，能在真正做事之前就挡住。
// 刻意**不**替模型改成别的空间：用户可能有多个空间，猜错会把需求建到错误的空间里，
// 比直接报错严重得多。错误里列出有效 ID，让模型自行纠正。
func TestExplicitSpaceIDMustBeAuthorized(t *testing.T) {
	raw, err := os.ReadFile("agent_mcp_requirement_batch_logic.go")
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	src := string(raw)

	if !strings.Contains(src, "不在当前用户可访问的空间范围内") {
		t.Error("显式 space_id 没有做授权范围校验——打错一位的 ID 会一路走到占位解析")
	}
	if !strings.Contains(src, "当前可用的空间 ID：%s") {
		t.Error("错误里必须列出有效空间 ID，否则模型无法自行纠正")
	}
	// 授权范围为空时必须保持原行为（系统管理员会跳过业务线隔离校验，scope 为空）
	if !strings.Contains(src, "hasScope && len(scope.SpaceIDs) > 0") {
		t.Error("必须在 scope 非空时才做校验，否则会误伤跳过隔离校验的系统管理员")
	}
	// 绝不能悄悄换成别的空间
	if strings.Contains(src, "return scope.SpaceIDs[0], nil") {
		t.Error("不得在 space_id 无效时静默回退到别的空间——可能把需求建到错误的空间里")
	}
}

