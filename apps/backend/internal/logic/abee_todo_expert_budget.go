package logic

import (
	"context"
	"fmt"
	"sync/atomic"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
)

type abeeTodoExpertCallLimitKey struct{}
type abeeTodoExpertBudgetKey struct{}
type abeeTodoExpertBudget struct {
	used  atomic.Int32
	limit int32
}

func withAbeeTodoExpertBudget(ctx context.Context, limit int) context.Context {
	if _, ok := ctx.Value(abeeTodoExpertBudgetKey{}).(*abeeTodoExpertBudget); ok {
		return ctx
	}
	if limit == 0 {
		limit = 16
	}
	return context.WithValue(ctx, abeeTodoExpertBudgetKey{}, &abeeTodoExpertBudget{limit: int32(limit)})
}

type abeeTodoBudgetedExpert struct {
	expert abeeTodoAgentAsker
	used   *atomic.Int32
	limit  int32
}

func (a abeeTodoBudgetedExpert) AskWithSnapshot(ctx context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	if a.used.Add(1) > a.limit {
		return "", nil, fmt.Errorf("TODO_EXPERT_CALL_BUDGET_EXHAUSTED")
	}
	return a.expert.AskWithSnapshot(ctx, in)
}
func (a abeeTodoBudgetedExpert) UploadFiles(ctx context.Context, in larkabee.AskInput, files []larkabee.UploadFile) ([]map[string]any, error) {
	u, ok := a.expert.(abeeTodoAgentUploader)
	if !ok {
		return nil, fmt.Errorf("expert does not support resource upload")
	}
	return u.UploadFiles(ctx, in, files)
}

func budgetAbeeTodoExperts(ctx context.Context, x, r abeeTodoAgentAsker) (abeeTodoAgentAsker, abeeTodoAgentAsker) {
	n, _ := ctx.Value(abeeTodoExpertCallLimitKey{}).(int)
	if n == 0 {
		n = 16
	}
	ctx = withAbeeTodoExpertBudget(ctx, n)
	budget := ctx.Value(abeeTodoExpertBudgetKey{}).(*abeeTodoExpertBudget)
	return abeeTodoBudgetedExpert{x, &budget.used, budget.limit}, abeeTodoBudgetedExpert{r, &budget.used, budget.limit}
}
