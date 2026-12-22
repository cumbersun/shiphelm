package config

import "testing"

func TestInnerArtifactRequestEventEnabledFollowsGlobalSwitch(t *testing.T) {
	t.Parallel()
	trueValue := true
	falseValue := false
	tests := []struct {
		name   string
		config *Config
		want   bool
	}{
		{name: "nil config", config: nil, want: false},
		{name: "both omitted", config: &Config{}, want: false},
		{name: "global only", config: &Config{RequestEvent: RequestEventConf{Enabled: &trueValue}}, want: true},
		{name: "inner only", config: &Config{RequestEvent: RequestEventConf{InnerArtifactEnabled: &trueValue}}, want: false},
		{name: "global disabled", config: &Config{RequestEvent: RequestEventConf{Enabled: &falseValue, InnerArtifactEnabled: &trueValue}}, want: false},
		{name: "both enabled", config: &Config{RequestEvent: RequestEventConf{Enabled: &trueValue, InnerArtifactEnabled: &trueValue}}, want: true},
		{name: "deprecated inner false cannot disable global", config: &Config{RequestEvent: RequestEventConf{Enabled: &trueValue, InnerArtifactEnabled: &falseValue}}, want: true},
	}
	for _, tt := range tests {
		testCase := tt
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			if got := testCase.config.InnerArtifactRequestEventEnabled(); got != testCase.want {
				t.Fatalf("InnerArtifactRequestEventEnabled() = %v, want %v", got, testCase.want)
			}
		})
	}
}
