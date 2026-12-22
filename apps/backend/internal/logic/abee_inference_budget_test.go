package logic

import (
	"gateai_aicp/apps/backend/internal/config"
	"testing"
)

func TestAbeeInferenceBudgetIsConfiguredAndCannotBecomeUnlimited(t *testing.T) {
	conf := config.Config{}
	defaults := abeeInferenceBudget(conf)
	if defaults.MaxModelCalls != 16 || defaults.MaxToolCalls != 32 || defaults.MaxReportedTokens != 300000 {
		t.Fatal(defaults)
	}
	conf.LarkAbee.InferenceMaxModelCalls = 3
	conf.LarkAbee.InferenceMaxToolCalls = 7
	conf.LarkAbee.InferenceMaxReportedTokens = 4000
	got := abeeInferenceBudget(conf)
	if got.MaxModelCalls != 3 || got.MaxToolCalls != 7 || got.MaxReportedTokens != 4000 {
		t.Fatal(got)
	}
	conf.LarkAbee.InferenceMaxModelCalls = -1
	conf.LarkAbee.InferenceMaxToolCalls = 999
	conf.LarkAbee.InferenceMaxReportedTokens = 99999999
	got = abeeInferenceBudget(conf)
	if got.MaxModelCalls != 16 || got.MaxToolCalls != 128 || got.MaxReportedTokens != 1000000 {
		t.Fatal(got)
	}
}
