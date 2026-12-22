package logic

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"reflect"
	"testing"
)

func TestV4FeedbackValidationRetainsFieldErrors(t *testing.T) {
	err := fmt.Errorf("feedback create: %w", feedbackFieldError("attributes.site", "请选择有效的所属站点"))
	classification := ClassifyAgentMCPError(err)
	want := map[string]any{"fieldErrors": map[string]string{"attributes.site": "请选择有效的所属站点"}}
	if classification.Code != "VALIDATION_FAILED" || !reflect.DeepEqual(classification.Details, want) {
		t.Fatalf("field validation details lost: %+v", classification)
	}
	response := failedAgentActionResponse("act", err)
	if response.Error == nil || !reflect.DeepEqual(response.Error.Details, want) {
		t.Fatal("persisted action result lost field errors")
	}
}

func TestV4FeedbackEnumsMatchNativeValidation(t *testing.T) {
	l := NewAgentMCPLogic(context.Background(), &svc.ServiceContext{})
	result, err := l.ListEnums(&types.AgentEnumListRequest{EntityType: "feedback"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Fields) != 3 {
		t.Fatal("feedback dictionary missing")
	}
	for _, field := range result.Fields {
		if len(field.Items) == 0 {
			t.Fatal("empty required feedback dictionary")
		}
		for _, item := range field.Items {
			attributes := types.FeedbackAttributes{Site: []string{feedbackSites[0]}, ClientTypes: []string{feedbackClients[0]}, TagIDs: []string{feedbackTags[0]}}
			switch field.FieldKey {
			case "attributes.site":
				attributes.Site = []string{item.ItemKey}
			case "attributes.clientTypes":
				attributes.ClientTypes = []string{item.ItemKey}
			case "attributes.tagIds":
				attributes.TagIDs = []string{item.ItemKey}
			default:
				t.Fatal("unknown advertised attribute", field.FieldKey)
			}
			if item.IsDefault || validateFeedbackAttributeChoices(attributes, nil) != nil {
				t.Fatal("discovery does not match native choices")
			}
		}
	}
	filtered, err := l.ListEnums(&types.AgentEnumListRequest{EntityType: "feedback", Keys: []string{"attributes.tagIds", "not_a_field"}})
	if err != nil || len(filtered.Fields) != 2 || filtered.Fields[0].FieldKey != "attributes.tagIds" || len(filtered.Fields[1].Items) != 0 {
		t.Fatal("explicit key filtering/empty unknown key changed")
	}
}
