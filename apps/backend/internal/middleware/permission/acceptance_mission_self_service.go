package permission

import (
	"context"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
)

// Only exact registered operations on a committed review task delegate to the
// domain service. This does not grant a user permission to read/write the task;
// current assignment, management role and action/version checks remain there.
func publishedAcceptanceMissionRequest(ctx context.Context, service *svc.ServiceContext, apiPath, method string) (bool, error) {
	parts := strings.Split(apiPath, "/")
	var id string
	registered := false
	if len(parts) >= 4 && parts[0] == "" && parts[1] == "api" && parts[2] == "missions" {
		id = parts[3]
		switch {
		case len(parts) == 4:
			registered = method == http.MethodGet || method == http.MethodPatch
		case len(parts) == 5 && parts[4] == "artifacts":
			registered = method == http.MethodGet || method == http.MethodPost
		case len(parts) == 7 && parts[4] == "artifacts" && parts[6] == "content":
			artifact, err := uuid.Parse(parts[5])
			registered = err == nil && artifact != uuid.Nil && method == http.MethodGet
		case len(parts) == 6 && parts[4] == "artifacts":
			if parts[5] == "links" {
				registered = method == http.MethodPost
			} else if artifact, err := uuid.Parse(parts[5]); err == nil && artifact != uuid.Nil {
				registered = method == http.MethodPatch || method == http.MethodDelete
			}
		case len(parts) == 5 && parts[4] == "acceptance":
			registered = method == http.MethodGet
		case len(parts) == 6 && parts[4] == "acceptance":
			registered = parts[5] == "result" && method == http.MethodPut || parts[5] == "history" && method == http.MethodGet
		}
	} else if len(parts) >= 5 && parts[0] == "" && parts[1] == "api" && parts[2] == "agent" && parts[3] == "missions" {
		id = parts[4]
		registered = len(parts) == 5 && method == http.MethodGet || len(parts) == 7 && parts[5] == "acceptance" && (parts[6] == "result" || parts[6] == "actions") && method == http.MethodPost
	}
	parsed, err := uuid.Parse(id)
	if !registered || err != nil || parsed == uuid.Nil || service == nil || service.DefaultDB == nil {
		return false, nil
	}
	var published bool
	err = service.DefaultDB.WithContext(ctx).Raw(`SELECT EXISTS (
 SELECT 1 FROM missions m JOIN mission_acceptance_records a ON a.mission_id=m.id
 WHERE m.id=? AND m.task_type='acceptance' AND m.deleted_at IS NULL)`, parsed.String()).Scan(&published).Error
	return published, err
}
