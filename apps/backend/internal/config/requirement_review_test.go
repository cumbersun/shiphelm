package config

import (
	"github.com/zeromicro/go-zero/core/conf"
	"testing"
)

func TestRequirementReviewInfoSkipUserIDs(t *testing.T) {
	for _, tc := range []struct {
		name, yaml, actor string
		want              bool
	}{
		{"default", "Enabled: true", "user-1", false},
		{"matched", "InfoReviewSkipUserIDs: [user-1]", "user-1", true},
		{"other actor", "InfoReviewSkipUserIDs: [user-1]", "user-2", false},
		{"blank actor", "InfoReviewSkipUserIDs: ['']", "", false},
		{"trim", "InfoReviewSkipUserIDs: [' user-1 ']", " user-1 ", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cfg RequirementReviewAIConf
			if err := conf.LoadFromYamlBytes([]byte(tc.yaml), &cfg); err != nil {
				t.Fatal(err)
			}
			if got := cfg.ShouldSkipInfoReview(tc.actor); got != tc.want {
				t.Fatalf("skip = %v, want %v", got, tc.want)
			}
		})
	}
}
