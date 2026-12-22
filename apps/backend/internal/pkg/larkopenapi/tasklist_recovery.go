package larkopenapi

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
	"net/http"
	"net/url"
	"strings"
)

// ListTodoTasklistTasks returns a complete bounded snapshot, never a prefix.
// Tasklist pages contain summaries, so each GUID needs a detail read before
// the caller can compare extra and origin. No Task create endpoint is used.
func (c *Client) ListTodoTasklistTasks(ctx context.Context, listGUID string, maxItems int) ([]*larktask.Task, error) {
	if !c.Ready() || maxItems < 1 || maxItems > 10000 {
		return nil, fmt.Errorf("TODO tasklist recovery requires client and bounded limit")
	}
	if _, err := uuid.Parse(listGUID); err != nil {
		return nil, fmt.Errorf("invalid TODO recovery tasklist identity")
	}
	guids := []string{}
	seenGUID := map[string]bool{}
	seenPage := map[string]bool{}
	token := ""
	for {
		q := url.Values{"user_id_type": {"open_id"}, "page_size": {"100"}}
		if token != "" {
			q.Set("page_token", token)
		}
		var out struct {
			Code *int `json:"code"`
			Data *struct {
				Items     []*larktask.TaskSummary `json:"items"`
				HasMore   *bool                   `json:"has_more"`
				PageToken string                  `json:"page_token"`
			} `json:"data"`
		}
		endpoint := strings.TrimRight(c.cfg.BaseURL, "/") + "/open-apis/task/v2/tasklists/" + url.PathEscape(listGUID) + "/tasks?" + q.Encode()
		if err := c.doJSON(ctx, http.MethodGet, endpoint, nil, &out); err != nil {
			return nil, fmt.Errorf("read TODO recovery tasklist: %w", err)
		}
		if out.Code == nil {
			return nil, fmt.Errorf("incomplete TODO recovery tasklist response")
		}
		if *out.Code != 0 {
			return nil, &TodoTaskAPIError{Code: *out.Code}
		}
		if out.Data == nil || out.Data.HasMore == nil {
			return nil, fmt.Errorf("incomplete TODO recovery tasklist response")
		}
		for _, t := range out.Data.Items {
			if t == nil || t.Guid == nil || strings.TrimSpace(*t.Guid) == "" {
				return nil, fmt.Errorf("TODO tasklist omitted task identity")
			}
			if !seenGUID[*t.Guid] {
				seenGUID[*t.Guid] = true
				guids = append(guids, *t.Guid)
			}
			if len(guids) > maxItems {
				return nil, fmt.Errorf("TODO recovery tasklist exceeds bounded limit")
			}
		}
		if !*out.Data.HasMore {
			break
		}
		token = out.Data.PageToken
		if token == "" || seenPage[token] {
			return nil, fmt.Errorf("TODO recovery tasklist pagination incomplete")
		}
		seenPage[token] = true
		if len(seenPage) > (maxItems+99)/100+1 {
			return nil, fmt.Errorf("TODO recovery tasklist page bound exceeded")
		}
	}
	tasks := make([]*larktask.Task, 0, len(guids))
	for _, guid := range guids {
		t, err := c.GetTodoTask(ctx, guid)
		if err != nil {
			return nil, err
		}
		if t == nil || t.Guid == nil || *t.Guid != guid {
			return nil, fmt.Errorf("TODO recovery detail identity mismatch")
		}
		tasks = append(tasks, t)
	}
	return tasks, nil
}
