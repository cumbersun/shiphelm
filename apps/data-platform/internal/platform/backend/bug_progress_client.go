package backend

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
)

var ErrBugProgressConflict = errors.New("bug progress source or generation changed")

type responseError struct {
	status  int
	message string
}

func (e *responseError) Error() string {
	return fmt.Sprintf("backend task progress response status %d: %s", e.status, e.message)
}

func (c *TaskProgressClient) GetBugContext(ctx context.Context, id string, headers map[string]string) (bugv1.Context, error) {
	var result bugv1.Context
	err := c.doJSON(ctx, http.MethodGet, c.baseURL+"/internal/v1/task-progress/bugs/"+url.PathEscape(strings.TrimSpace(id))+"/context", nil, headers, &result)
	return result, err
}
func (c *TaskProgressClient) PutBugResult(ctx context.Context, id string, body bugv1.ResultRequest, headers map[string]string) (bugv1.ResultResponse, error) {
	var result bugv1.ResultResponse
	err := c.doJSON(ctx, http.MethodPut, c.baseURL+"/internal/v1/task-progress/bugs/"+url.PathEscape(strings.TrimSpace(id))+"/result", body, headers, &result)
	var response *responseError
	if errors.As(err, &response) && response.status == http.StatusConflict {
		err = fmt.Errorf("%w: %s", ErrBugProgressConflict, response.message)
	}
	return result, err
}
func (c *TaskProgressClient) ScanBugs(ctx context.Context, body bugv1.ScanRequest, headers map[string]string) (bugv1.ScanResponse, error) {
	var result bugv1.ScanResponse
	err := c.doJSON(ctx, http.MethodPost, c.baseURL+"/internal/v1/task-progress/bugs/scan", body, headers, &result)
	return result, err
}
