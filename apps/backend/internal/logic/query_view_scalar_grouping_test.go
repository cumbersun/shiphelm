package logic

import (
	"context"
	"strings"
	"testing"
)

func TestViewTitleGroupingUsesTitleWithoutNumber(t *testing.T) {
	logic := NewSearchQueryLogic(context.Background(), nil)
	for _, entity := range []string{"requirement", "mission"} {
		resource, err := getQueryResource(entity)
		if err != nil {
			t.Fatal(err)
		}
		expression, _, err := logic.viewGroupExpression(&QuerySearchRequest{Entity: entity}, resource, "title")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(expression, "vg_owner.title") || strings.Contains(expression, "_no") {
			t.Fatalf("group by title must not split equal titles by number: %s", expression)
		}
		condition, args, err := logic.viewGroupPathSQL(&QuerySearchRequest{Entity: entity}, resource, []QueryGroupPath{{Key: "title", Value: []string{"同名任务"}}})
		if err != nil || !strings.Contains(condition, expression) || len(args) != 1 {
			t.Fatalf("group detail must use the same expression: %s %v %v", condition, args, err)
		}
	}
}
