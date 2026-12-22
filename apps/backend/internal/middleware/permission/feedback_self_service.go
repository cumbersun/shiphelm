package permission

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// Only registered feedback routes delegate the final decision to the existing
// authenticated space, ticket participant, node/stage and version guards.
func isFeedbackSelfServiceAPI(apiPath, method string) bool {
	parts := strings.Split(apiPath, "/")
	if len(parts) < 3 || parts[0] != "" || parts[1] != "api" || parts[2] != "feedbacks" {
		return false
	}
	if len(parts) == 3 {
		return method == http.MethodPost
	}
	if parts[3] == "" {
		return false
	}
	if len(parts) == 4 {
		return method == http.MethodGet || method == http.MethodPatch || method == http.MethodDelete
	}
	if len(parts) == 5 {
		switch parts[4] {
		case "history":
			return method == http.MethodGet
		case "actions", "links", "bugs":
			return method == http.MethodPost
		}
	}
	return len(parts) == 6 && parts[4] == "links" && parts[5] != "" && method == http.MethodDelete
}

// Shared endpoints remain on their original API gate for other entity types.
// These checks select the feedback handler only; they do not grant object access.
func (v *APIPermissionValidator) isFeedbackSharedRequest(ctx context.Context, r *http.Request) bool {
	if r.Method == http.MethodPost && (r.URL.Path == "/api/requirements" || r.URL.Path == "/api/attachments") {
		if r.Body == nil {
			return false
		}
		// Restore even malformed/oversized input so the downstream handler sees
		// exactly the same bytes. Its own size and JSON validation stay in force.
		body, err := io.ReadAll(io.LimitReader(r.Body, (8<<20)+1))
		r.Body = feedbackRequestBody{Reader: io.MultiReader(bytes.NewReader(body), r.Body), Closer: r.Body}
		if err != nil || len(body) > 8<<20 {
			return false
		}
		var marker struct {
			FeedbackID string `json:"feedbackId"`
			EntityType string `json:"entityType"`
			EntityID   string `json:"entityId"`
		}
		if json.Unmarshal(body, &marker) != nil {
			return false
		}
		if r.URL.Path == "/api/requirements" {
			return strings.TrimSpace(marker.FeedbackID) != ""
		}
		return marker.EntityType == "feedback" && strings.TrimSpace(marker.EntityID) != ""
	}
	parts := strings.Split(r.URL.Path, "/")
	if r.Method == http.MethodDelete && len(parts) == 4 && parts[1] == "api" && parts[2] == "attachments" && parts[3] != "" && v.svcCtx != nil && v.svcCtx.AttachmentsModel != nil {
		file, err := v.svcCtx.AttachmentsModel.FindOne(ctx, parts[3])
		return err == nil && file != nil && file.EntityType == "feedback" && file.EntityId != ""
	}
	return false
}

type feedbackRequestBody struct {
	io.Reader
	io.Closer
}
