package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
	"testing"
)

func TestFeedbackSiteEditsRejectEmptyAndUnknownWithoutMutation(t *testing.T) {
	for _, input := range []string{`""`, `"随意站点"`, `[]`, `["主站","随意站点"]`} {
		t.Run(input, func(t *testing.T) {
			row := workflowRow("suggestion", "processing", "suggestion_evaluation")
			row.Attributes = repo.JSONBytes(`{"site":"主站"}`)
			var attributes types.FeedbackAttributes
			if err := json.Unmarshal([]byte(`{"site":`+input+`}`), &attributes); err != nil {
				t.Fatal(err)
			}
			before, _ := json.Marshal(row)
			if err := applyFeedbackDraft(row, FeedbackDraftRequest{Attributes: &attributes}); err == nil {
				t.Fatal("accepted invalid site")
			}
			after, _ := json.Marshal(row)
			if string(before) != string(after) {
				t.Fatal("invalid edit mutated ticket")
			}
		})
	}
}

func TestFeedback8929OptionalModuleAndSites(t *testing.T) {
	for _, site := range []string{"主站CEX", "主站DEX（Web3）", "全局", "欧洲站"} {
		a := types.FeedbackAttributes{Site: types.FeedbackSites{site}, ClientTypes: []string{"FE"}, TagIDs: []string{"其他"}}
		if err := validateFeedbackAttributeChoices(a, nil); err != nil {
			t.Errorf("%s: %v", site, err)
		}
	}
}
