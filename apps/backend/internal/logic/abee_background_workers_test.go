package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/svc"
	"testing"
)

func TestAbeeInstanceStopPreventsAllBackgroundStarts(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  int
	}{
		{"false", 0}, {"0", 0}, {"no", 0}, {"off", 0}, {" FALSE ", 0},
		{"", 3}, {"true", 3}, {"1", 3}, {"flase", 3},
	} {
		t.Run(tc.value, func(t *testing.T) {
			t.Setenv(LarkAbeeEnabledEnv, tc.value)
			calls := 0
			s := &svc.ServiceContext{}
			ctx := context.Background()
			starter := func(got context.Context, gotS *svc.ServiceContext) {
				if got != ctx || gotS != s {
					t.Fatal("worker context or service changed")
				}
				calls++
			}
			startAbeeBackgroundWorkers(ctx, s, []func(context.Context, *svc.ServiceContext){starter, starter, starter})
			if calls != tc.want {
				t.Fatalf("instance setting %q started %d workers, want %d", tc.value, calls, tc.want)
			}
		})
	}
}
