package auto

import (
	"context"
	"strings"

	"gateai_aicp/apps/event-consumer/internal/builder"
)

func init() {
	builder.Register("node", buildTicketAssignees)
	builder.Register("workitem", buildTicketAssignees)
}

func buildTicketAssignees(_ context.Context, _ *builder.BuilderContext, _, _ string, base map[string]any) (map[string]any, error) {
	assignees := make([]map[string]string, 0, 1)
	if id := strings.TrimSpace(stringValue(base["assigneeUserId"])); id != "" {
		name := strings.TrimSpace(stringValue(base["assigneeName"]))
		if name == "" {
			name = id
		}
		assignees = append(assignees, map[string]string{"id": id, "name": name})
	}
	base["assignees"] = assignees
	base["assigneesMode"] = "snapshot"
	return base, nil
}
