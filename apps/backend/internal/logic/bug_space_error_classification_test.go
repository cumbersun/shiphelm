package logic

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// 「推断不出空间」是**用户补一个字段就能解决**的输入问题，必须分类成 VALIDATION_FAILED / 400。
//
// 裸 fmt.Errorf 会落到 PLATFORM_5XX——那是「平台故障」的语义，模型看到 5xx 既不会追问用户、
// 也不会换参数重试，只会当成系统挂了。2026-09-22 Lark e2e 实测代价：群里让 Abee 一次建 3 条 Bug，
// `新对话` 之后没有页面上下文、空间推断不出来，三条全挂，审计里三行 AGENT_BUG_CREATE 的
// resource_id 都是 NULL、error.code = PLATFORM_5XX。这正是此前被记成「批量建单在 Lark 全军覆没」的真因。
func TestBugSpaceUnresolvedIsAValidationErrorNotPlatform5xx(t *testing.T) {
	// 与 bug_logic.go 里那处返回保持同一形状：带 ErrAgentValidation 前缀的中文说明。
	err := fmt.Errorf("%w: 无法确定这条 Bug 属于哪个空间：业务线留空时，"+
		"需要能从当前页面、关联需求或所属项目推断出空间归属。"+
		"请指定业务线，或在创建时带上所属空间", ErrAgentValidation)

	got := ClassifyAgentMCPError(err)
	if got.Code != "VALIDATION_FAILED" {
		t.Fatalf("用户可修的输入问题必须是 VALIDATION_FAILED，实际 %q", got.Code)
	}
	if got.Status != http.StatusBadRequest {
		t.Fatalf("应当是 400，实际 %d", got.Status)
	}
	// 说明文字要留在错误里——模型据此去追问用户，丢了就只剩一个干巴巴的错误码。
	if !strings.Contains(err.Error(), "请指定业务线") {
		t.Fatal("错误信息里要保留「怎么补救」的说法")
	}
	if !errors.Is(err, ErrAgentValidation) {
		t.Fatal("必须能被 errors.Is 认出来，否则分类不到这一支")
	}
}

// 反向：没包 ErrAgentValidation 的裸错误确实会掉进 PLATFORM_5XX——这条用来说明
// 「为什么必须包」，也防止有人日后把包装去掉却以为没差别。
func TestBareErrorStillFallsIntoPlatform5xx(t *testing.T) {
	got := ClassifyAgentMCPError(errors.New("无法确定这条 Bug 属于哪个空间"))
	if got.Code != "PLATFORM_5XX" {
		t.Fatalf("裸错误的兜底分类应当是 PLATFORM_5XX，实际 %q——若这里变了，上面那条用例的前提也要重估", got.Code)
	}
}
