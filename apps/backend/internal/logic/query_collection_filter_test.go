package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/svc"
	"testing"
)

func TestQueryCollectionCapabilities(t *testing.T) {
	logic := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	for _, target := range [][2]string{{"requirement", "tags"}, {"bug", "tags"}, {"bug", "client_type"}, {"requirement", "involved_roles"}, {"requirement", "user"}, {"requirement", "pd"}, {"requirement", "pmo"}, {"requirement", "qc"}, {"requirement", "ui"}, {"requirement", "dev"}, {"bug", "assignee_user"}, {"feedback", "current_assignees"}, {"project", "collaborator_business"}, {"requirement", "collaborator_business"}} {
		r, _ := getQueryResource(target[0])
		for _, op := range []string{"contains_all", "not_contains_all", "set_equals"} {
			t.Run(target[0]+"/"+target[1]+"/"+op, func(t *testing.T) {
				for _, bad := range []any{nil, "id", []any{}, []any{""}, []any{"id", nil}} {
					if _, _, err := logic.buildFilterSQL(&QueryFilterNode{Field: target[1], Operator: op, Value: bad}, newQueryBuildState(r)); err == nil {
						t.Fatalf("accepted invalid list %#v", bad)
					}
				}
				if _, _, err := logic.buildFilterSQL(&QueryFilterNode{Field: target[1], Operator: op, Value: []any{"00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002"}}, newQueryBuildState(r)); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
