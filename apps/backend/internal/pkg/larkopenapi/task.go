package larkopenapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

// TodoTaskAPIError contains only the structured server code, never raw bodies.
type TodoTaskAPIError struct{ Code int }

func (e *TodoTaskAPIError) Error() string {
	return fmt.Sprintf("Lark TODO API rejected request: code=%d", e.Code)
}

// IsTodoTaskScopeDenied recognizes only a parsed, definitive scope rejection.
// Transport failures and arbitrary error text remain ambiguous.
func IsTodoTaskScopeDenied(err error) bool {
	var apiErr *TodoTaskAPIError
	return errors.As(err, &apiErr) && apiErr.Code == 99991672
}

// IsTodoTaskCreateDenied recognizes an explicit refusal, not a lost POST result.
// Task access denial is distinct from a missing application API scope.
func IsTodoTaskCreateDenied(err error) bool {
	var apiErr *TodoTaskAPIError
	return errors.As(err, &apiErr) && (apiErr.Code == 99991672 || apiErr.Code == 1470403)
}

// IsTodoTaskNotFound recognizes only Lark's structured missing-task response.
func IsTodoTaskNotFound(err error) bool {
	var apiErr *TodoTaskAPIError
	return errors.As(err, &apiErr) && apiErr.Code == 1470404
}

// TodoTaskInput intentionally has no completion field: group messages may
// change task details but only Lark task completion is authoritative.
type TodoTaskInput struct {
	Summary              string
	Description          string
	AssigneeOpenID       string
	AssigneeOpenIDs      []string
	DueUnixMillis        int64
	DueHasTime           bool
	SourceURL            string
	ClientToken          string
	Extra                string
	RecoveryTasklistGUID string
}

// TodoTaskPatch contains only fields explicitly changed in the source.
// A nil field is never sent, so an older group snapshot cannot overwrite a
// change made directly in Lark. An empty description explicitly clears it.
type TodoTaskPatch struct {
	Summary       *string
	Description   *string
	DueUnixMillis *int64
	DueHasTime    bool
}

func todoTaskFields(in TodoTaskInput) (*larktask.InputTask, error) {
	if strings.TrimSpace(in.Summary) == "" || in.DueUnixMillis <= 0 {
		return nil, fmt.Errorf("Lark TODO requires summary and deadline")
	}
	return larktask.NewInputTaskBuilder().Summary(in.Summary).Description(in.Description).
		Due(larktask.NewDueBuilder().Timestamp(strconv.FormatInt(in.DueUnixMillis, 10)).IsAllDay(!in.DueHasTime).Build()).Build(), nil
}

// CreateTodoTask performs one request only. The caller must persist the frozen
// payload and client token before sending, and reconcile ambiguous outcomes;
// Lark's client-token deduplication must not be assumed to last indefinitely.
func (c *Client) CreateTodoTask(ctx context.Context, in TodoTaskInput) (*larktask.Task, error) {
	payload, err := todoTaskFields(in)
	if err != nil {
		return nil, err
	}
	owners, err := todoTaskAssignees(in)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.ClientToken) == "" || strings.TrimSpace(in.Extra) == "" {
		return nil, fmt.Errorf("Lark TODO requires stable creation intent, local identity and assignee")
	}
	source, err := url.Parse(in.SourceURL)
	if err != nil || source.Scheme != "https" || source.Host == "" {
		return nil, fmt.Errorf("Lark TODO requires HTTPS source URL")
	}
	payload.ClientToken = &in.ClientToken
	payload.Extra = &in.Extra
	if in.RecoveryTasklistGUID != "" {
		if _, err := uuid.Parse(in.RecoveryTasklistGUID); err != nil {
			return nil, fmt.Errorf("invalid TODO recovery tasklist identity")
		}
		payload.Tasklists = []*larktask.TaskInTasklistInfo{{TasklistGuid: &in.RecoveryTasklistGUID}}
	}
	for _, owner := range owners {
		payload.Members = append(payload.Members, todoTaskMember(owner))
	}
	if len(owners) > 1 {
		mode := 1
		payload.Mode = &mode
	}
	payload.Origin = larktask.NewOriginBuilder().PlatformI18nName(larktask.NewI18nTextBuilder().ZhCn("Abee 群待办").EnUs("Abee group TODO").Build()).Href(larktask.NewHrefBuilder().Url(in.SourceURL).Title("原消息").Build()).Build()
	return c.todoTaskRequest(ctx, http.MethodPost, "", payload, true)
}

func (c *Client) GetTodoTask(ctx context.Context, taskGUID string) (*larktask.Task, error) {
	path, err := todoTaskPath(taskGUID)
	if err != nil {
		return nil, err
	}
	task, err := c.todoTaskRequest(ctx, http.MethodGet, path, nil, true)
	var limited *TodoTaskRateLimitError
	if errors.As(err, &limited) {
		c.deferTodoTaskReads(limited.RetryAfterSeconds)
	}
	return task, err
}

// UpdateTodoTask cannot change origin, members or completion. Member changes
// have separate APIs; the existing task identity is retained.
func (c *Client) UpdateTodoTask(ctx context.Context, taskGUID string, patch TodoTaskPatch) (*larktask.Task, error) {
	path, err := todoTaskPath(taskGUID)
	if err != nil {
		return nil, err
	}
	payload := &larktask.InputTask{}
	fields := make([]string, 0, 3)
	if patch.Summary != nil {
		if strings.TrimSpace(*patch.Summary) == "" {
			return nil, fmt.Errorf("Lark TODO summary cannot be empty")
		}
		payload.Summary = patch.Summary
		fields = append(fields, "summary")
	}
	if patch.Description != nil {
		payload.Description = patch.Description
		fields = append(fields, "description")
	}
	if patch.DueUnixMillis != nil {
		if *patch.DueUnixMillis <= 0 {
			return nil, fmt.Errorf("Lark TODO deadline must be positive")
		}
		payload.Due = larktask.NewDueBuilder().Timestamp(strconv.FormatInt(*patch.DueUnixMillis, 10)).IsAllDay(!patch.DueHasTime).Build()
		fields = append(fields, "due")
	}
	if len(fields) == 0 {
		return nil, fmt.Errorf("Lark TODO update requires at least one changed field")
	}
	return c.todoTaskRequest(ctx, http.MethodPatch, path, &larktask.PatchTaskReqBody{Task: payload, UpdateFields: fields}, true)
}

func (c *Client) DeleteTodoTask(ctx context.Context, taskGUID string) error {
	path, err := todoTaskPath(taskGUID)
	if err != nil {
		return err
	}
	_, err = c.todoTaskRequest(ctx, http.MethodDelete, path, nil, false)
	return err
}

// CompleteTodoTask sends a dedicated, one-way completion patch. It cannot
// reopen a task or update its details. The caller must first persist and
// authorize a completion intent, and always GET the task afterwards: a nil
// error acknowledges this request, not a verified final task state. Ambiguous
// outcomes must be reconciled rather than blindly replayed.
func (c *Client) CompleteTodoTask(ctx context.Context, taskGUID string, completedAtMillis int64) error {
	path, err := todoTaskPath(taskGUID)
	if err != nil {
		return err
	}
	if completedAtMillis <= 0 {
		return fmt.Errorf("Lark TODO completion requires a positive millisecond timestamp")
	}
	completedAt := strconv.FormatInt(completedAtMillis, 10)
	_, err = c.todoTaskRequest(ctx, http.MethodPatch, path, &larktask.PatchTaskReqBody{
		Task: &larktask.InputTask{CompletedAt: &completedAt}, UpdateFields: []string{"completed_at"},
	}, false)
	return err
}

func todoTaskMember(openID string) *larktask.Member {
	return larktask.NewMemberBuilder().Id(openID).Type("user").Role("assignee").Build()
}

func (c *Client) AddTodoAssignee(ctx context.Context, taskGUID, openID, clientToken string) error {
	path, err := todoTaskPath(taskGUID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(openID) == "" || strings.TrimSpace(clientToken) == "" {
		return fmt.Errorf("Lark TODO member and intent are required")
	}
	_, err = c.todoTaskRequest(ctx, http.MethodPost, path+"/add_members", &larktask.AddMembersTaskReqBody{Members: []*larktask.Member{todoTaskMember(openID)}, ClientToken: &clientToken}, false)
	return err
}

func (c *Client) RemoveTodoAssignee(ctx context.Context, taskGUID, openID string) error {
	path, err := todoTaskPath(taskGUID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(openID) == "" {
		return fmt.Errorf("Lark TODO member is required")
	}
	_, err = c.todoTaskRequest(ctx, http.MethodPost, path+"/remove_members", &larktask.RemoveMembersTaskReqBody{Members: []*larktask.Member{todoTaskMember(openID)}}, false)
	return err
}

func todoTaskPath(guid string) (string, error) {
	if strings.TrimSpace(guid) == "" {
		return "", fmt.Errorf("Lark TODO task GUID is required")
	}
	return "/" + url.PathEscape(guid), nil
}

func (c *Client) todoTaskRequest(ctx context.Context, method, path string, payload any, requireTask bool) (*larktask.Task, error) {
	if !c.Ready() {
		return nil, fmt.Errorf("Lark TODO client is not ready")
	}
	var result struct {
		Code *int `json:"code"`
		Data struct {
			Task *larktask.Task `json:"task"`
		} `json:"data"`
	}
	endpoint := strings.TrimRight(c.cfg.BaseURL, "/") + "/open-apis/task/v2/tasks" + path + "?user_id_type=open_id"
	var gate func(context.Context) error
	if method == http.MethodGet {
		gate = c.waitTodoTaskRead
	}
	if method == http.MethodPost && path == "" && c.cfg.TaskCreateIntervalMillis > 0 {
		gate = c.waitTodoTaskCreate
	}
	if err := c.doJSONWithSendGate(ctx, method, endpoint, payload, &result, gate); err != nil {
		var apiErr *chatAPIError
		if errors.As(err, &apiErr) && apiErr.Code == 99991400 && (apiErr.statusCode == 429 || apiErr.statusCode == 400) {
			return nil, &TodoTaskRateLimitError{RetryAfterSeconds: apiErr.retryAfterSeconds}
		}
		if errors.As(err, &apiErr) && (apiErr.Code == 99991672 ||
			(apiErr.Code == 1470403 && apiErr.statusCode == http.StatusForbidden) ||
			(apiErr.Code == 1470404 && apiErr.statusCode != http.StatusForbidden)) {
			return nil, &TodoTaskAPIError{Code: apiErr.Code}
		}
		return nil, fmt.Errorf("Lark TODO request: %w", err)
	}
	if result.Code == nil {
		return nil, fmt.Errorf("Lark TODO response omitted code")
	}
	if *result.Code == 99991400 {
		return nil, &TodoTaskRateLimitError{RetryAfterSeconds: 60}
	}
	if *result.Code != 0 {
		return nil, &TodoTaskAPIError{Code: *result.Code}
	}
	if requireTask && (result.Data.Task == nil || result.Data.Task.Guid == nil || strings.TrimSpace(*result.Data.Task.Guid) == "") {
		return nil, fmt.Errorf("Lark TODO response omitted task identity")
	}
	return result.Data.Task, nil
}

// todoTaskAssignees keeps legacy single-owner payloads compatible. A plural
// owner set is canonical and must not contradict its legacy primary owner.
func todoTaskAssignees(in TodoTaskInput) ([]string, error) {
	if len(in.AssigneeOpenIDs) == 0 {
		if strings.TrimSpace(in.AssigneeOpenID) == "" {
			return nil, fmt.Errorf("Lark TODO requires assignee")
		}
		return []string{in.AssigneeOpenID}, nil
	}
	seen := map[string]bool{}
	for _, id := range in.AssigneeOpenIDs {
		if !strings.HasPrefix(id, "ou_") || len(id) <= 3 || strings.TrimSpace(id) != id {
			return nil, fmt.Errorf("Lark TODO invalid assignee identity")
		}
		seen[id] = true
	}
	if in.AssigneeOpenID != "" && !seen[in.AssigneeOpenID] {
		return nil, fmt.Errorf("Lark TODO conflicting assignee identities")
	}
	owners := make([]string, 0, len(seen))
	for id := range seen {
		owners = append(owners, id)
	}
	sort.Strings(owners)
	return owners, nil
}
