package logic

import (
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
)

// F12：业务线为空的 Bug 不得向前推进流程，但收尾动作要放行。
//
// 这两半都要守住。只拦不放会更糟：想关掉一条误报的 Bug 还得先给它挑个业务线，
// 用户会卡在原地，而"挂起/关闭"根本不进入排期与交付口径，没有拦的理由。
func TestBusinessRequiredOnlyWhenAdvancing(t *testing.T) {
	l := &BugLogic{}

	for _, tc := range []struct {
		name     string
		business string
		target   string
		blocked  bool
	}{
		// 业务线为空 —— 向前推进要拦
		{"空业务线不得进入处理中", "", types.BugStatusHandling, true},
		{"空业务线不得判定已解决", "", types.BugStatusResolved, true},
		{"空业务线不得重新打开", "", types.BugStatusReopened, true},

		// 业务线为空 —— 收尾动作要放行
		{"空业务线可以挂起", "", types.BugStatusSuspended, false},
		{"空业务线可以关闭", "", types.BugStatusClosed, false},

		// 有业务线 —— 一律放行
		{"有业务线可进入处理中", "biz-1", types.BugStatusHandling, false},
		{"有业务线可判定已解决", "biz-1", types.BugStatusResolved, false},

		// 只有空白字符等同于空
		{"纯空格视为没有业务线", "   ", types.BugStatusHandling, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bug := &model.Bugs{PrimaryBusinessId: tc.business}
			err := l.ensureBusinessResolvedBeforeAdvance(bug, tc.target)
			if tc.blocked {
				if err == nil {
					t.Fatal("应当被拦住，实际放行了")
				}
				if !errors.Is(err, ErrAgentBusinessRule) {
					t.Errorf("错误类型应为 ErrAgentBusinessRule（Abee 据此分类为业务规则而非系统故障），实际 %v", err)
				}
			} else if err != nil {
				t.Fatalf("不应被拦，实际 %v", err)
			}
		})
	}
}
