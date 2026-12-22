package logic

import (
	"context"
	"database/sql"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type priorityCreateStore struct {
	model.RequirementsModel
	inserted *model.Requirements
}

func (m *priorityCreateStore) Insert(_ context.Context, row *model.Requirements) (sql.Result, error) {
	m.inserted = row
	return nil, nil
}

func TestLegacyRequirementCreateDefaultAndExplicitPriority(t *testing.T) {
	for _, tc := range []struct{ input, want string }{{"", "P2"}, {" ", "P2"}, {"P0", "P0"}, {"P1", "P1"}, {"P2", "P2"}, {"P3", "P3"}, {"P4", ""}} {
		t.Run(tc.input, func(t *testing.T) {
			store := &priorityCreateStore{}
			l := NewCreateRequirementLogic(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: store}})
			got, err := l.CreateRequirement(&types.CreateRequirementRequest{ProjectID: "project-1", Title: "Title", Description: "Description", Priority: tc.input})
			if tc.want == "" {
				if err == nil || store.inserted != nil {
					t.Fatal("invalid priority must not write")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Priority != tc.want || store.inserted == nil || store.inserted.Priority != tc.want {
				t.Fatalf("response=%+v stored=%+v", got, store.inserted)
			}
		})
	}
}
