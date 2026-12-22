/*
 * @file internal/logic/query_view_fixed_membership_test.go
 * @module query-views
 * @description 查询视图归档、权限与配置支持。
 * @owner hankin
 */
package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/svc"
	"strings"
	"testing"
)

func TestQueryViewFixedMembershipBuildsBoundIDPredicate(t *testing.T) {
	for _, entity := range []string{"requirement", "project", "bug", "mission", "feedback"} {
		t.Run(entity, func(t *testing.T) {
			resource, e := getQueryResource(entity)
			if e != nil {
				t.Fatal(e)
			}
			logic := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
			query, args, e := logic.buildFilterSQL(&QueryFilterNode{Field: "id", Operator: "in", Value: []any{"item-one", "item-two"}}, newQueryBuildState(resource))
			if e != nil {
				t.Fatal(e)
			}
			if !strings.Contains(query, resource.Alias+".id") || !strings.Contains(strings.ToUpper(query), "IN") || len(args) != 2 || args[0] != "item-one" || args[1] != "item-two" {
				t.Fatalf("membership predicate %q %#v", query, args)
			}
			if strings.Contains(query, "item-one") {
				t.Fatal("IDs interpolated into SQL")
			}
		})
	}
}
