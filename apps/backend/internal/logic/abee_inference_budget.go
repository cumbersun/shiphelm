package logic

import (
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
)

func abeeInferenceBudget(conf config.Config) larkabee.RunBudget {
	bound := func(n, fallback, max int) int {
		if n <= 0 {
			return fallback
		}
		if n > max {
			return max
		}
		return n
	}
	return larkabee.RunBudget{
		MaxModelCalls:     bound(conf.LarkAbee.InferenceMaxModelCalls, 16, 64),
		MaxToolCalls:      bound(conf.LarkAbee.InferenceMaxToolCalls, 32, 128),
		MaxReportedTokens: bound(conf.LarkAbee.InferenceMaxReportedTokens, 300000, 1000000),
	}
}
