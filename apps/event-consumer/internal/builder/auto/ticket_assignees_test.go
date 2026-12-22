package auto

import (
	"context"
	"encoding/json"
	"testing"

	"gateai_aicp/apps/event-consumer/internal/builder"
)

func TestTicketAssigneeListBuilders(t *testing.T) {
	for _, resource := range []string{"node", "workitem"} {
		t.Run(resource, func(t *testing.T) {
			for _, test := range []struct{ id, name, want string }{
				{"user-1", "Tech Owner", `[{"id":"user-1","name":"Tech Owner"}]`},
				{"", "Old name", `[]`},
			} {
				base := map[string]any{"assigneeUserId": test.id, "assigneeName": test.name}
				payload, err := builder.Build(context.Background(), nil, resource, "ticket-1", "updated", base)
				if err != nil {
					t.Fatal(err)
				}
				encoded, err := json.Marshal(payload["assignees"])
				if err != nil || string(encoded) != test.want {
					t.Fatalf("assignees = %s, err = %v; want %s", encoded, err, test.want)
				}
				if payload["assigneesMode"] != "snapshot" {
					t.Fatal("assignees missing snapshot mode")
				}
				if payload["assigneeUserId"] != test.id {
					t.Fatal("legacy assigneeUserId changed")
				}
			}
		})
	}
}
