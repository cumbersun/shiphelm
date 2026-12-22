package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

var ErrTaskProgressTargetUnavailable = errors.New("task progress target is unavailable or outside processing scope")

type Config struct {
	BaseURL string
	Timeout time.Duration
	Headers map[string]string
}

type Comment struct {
	CommentID       string    `json:"commentId"`
	CommentRevision int64     `json:"commentRevision"`
	SourceType      string    `json:"sourceType"`
	AuthorUserID    string    `json:"authorUserId"`
	AuthorName      string    `json:"authorName"`
	Content         string    `json:"content"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

type RequirementContext struct {
	RequirementID     string     `json:"requirementId"`
	Title             string     `json:"title"`
	Description       string     `json:"description"`
	Status            string     `json:"status"`
	Priority          string     `json:"priority"`
	ExpectedReleaseAt *time.Time `json:"expectedReleaseAt"`
	ProjectID         string     `json:"projectId"`
	ProjectName       string     `json:"projectName"`
}

type WorkItemContext struct {
	WorkspaceID         string              `json:"workspaceId"`
	Timezone            string              `json:"timezone"`
	WorkItemID          string              `json:"workItemId"`
	Title               string              `json:"title"`
	Description         string              `json:"description"`
	CreatedAt           time.Time           `json:"createdAt"`
	AssigneeUserID      string              `json:"assigneeUserId"`
	Status              string              `json:"status"`
	TaskKind            string              `json:"taskKind,omitempty"`
	Priority            string              `json:"priority"`
	PlannedStartAt      *time.Time          `json:"plannedStartAt"`
	PlannedEndAt        *time.Time          `json:"plannedEndAt"`
	HasFinalArtifact    bool                `json:"hasFinalArtifact"`
	RequirementID       string              `json:"requirementId"`
	RequirementNodeID   string              `json:"requirementNodeId"`
	RequirementNodeName string              `json:"requirementNodeName"`
	Requirement         *RequirementContext `json:"requirement"`
	WorkItemComments    []Comment           `json:"workItemComments"`
	RequirementComments []Comment           `json:"requirementComments"`
	EvidenceCommentIDs  []string            `json:"evidenceCommentIds"`
	RequestedUserID     string              `json:"requestedUserId"`
	IsCurrentAssignee   bool                `json:"isCurrentAssignee"`
	WorkItemUpdatedAt   time.Time           `json:"workItemUpdatedAt"`
	FetchedAt           time.Time           `json:"fetchedAt"`
}

type RequirementBundle struct {
	Requirement        RequirementContext    `json:"requirement"`
	Comments           []Comment             `json:"comments"`
	CandidateWorkItems []RequirementWorkItem `json:"candidateWorkItems"`
	FetchedAt          time.Time             `json:"fetchedAt"`
}

type RequirementWorkItem struct {
	WorkItemID          string     `json:"workItemId"`
	Title               string     `json:"title"`
	Description         string     `json:"description"`
	Status              string     `json:"status"`
	Priority            string     `json:"priority"`
	AssigneeUserID      string     `json:"assigneeUserId"`
	RequirementNodeID   string     `json:"requirementNodeId"`
	RequirementNodeName string     `json:"requirementNodeName"`
	PlannedStartAt      *time.Time `json:"plannedStartAt"`
	PlannedEndAt        *time.Time `json:"plannedEndAt"`
}

type DailyRefreshItem struct {
	WorkspaceID    string `json:"workspaceId"`
	WorkItemID     string `json:"workItemId"`
	RequirementID  string `json:"requirementId"`
	AssigneeUserID string `json:"assigneeUserId"`
}

type DailyRefreshPage struct {
	Items      []DailyRefreshItem `json:"items"`
	NextCursor string             `json:"nextCursor"`
	HasMore    bool               `json:"hasMore"`
	LocalDate  string             `json:"localDate"`
}

type FinalResult struct {
	RuleID             string            `json:"ruleId"`
	RuleVersion        string            `json:"ruleVersion"`
	ResultType         string            `json:"resultType"`
	Urgency            string            `json:"urgency"`
	NextHandlerUserID  string            `json:"nextHandlerUserId"`
	ActionRequired     bool              `json:"actionRequired"`
	ActionCode         string            `json:"actionCode"`
	ActionText         string            `json:"actionText"`
	ActionArgs         map[string]string `json:"actionArgs,omitempty"`
	ReasonText         string            `json:"reasonText"`
	EvidenceCommentIDs []string          `json:"evidenceCommentIds"`
	SemanticHash       string            `json:"semanticHash"`
}

type AbeeCommentIntent struct {
	ShouldWrite bool   `json:"shouldWrite"`
	Reason      string `json:"reason"`
}

type ResultRequest struct {
	WorkspaceID         string            `json:"workspaceId"`
	WorkItemID          string            `json:"workItemId"`
	RequirementID       string            `json:"requirementId,omitempty"`
	CalculationID       string            `json:"calculationId"`
	EngineGeneration    int64             `json:"engineGeneration"`
	ContextFetchedAt    time.Time         `json:"contextFetchedAt"`
	TriggerType         string            `json:"triggerType"`
	TriggerOperation    string            `json:"triggerOperation,omitempty"`
	TriggerLocalDate    string            `json:"triggerLocalDate,omitempty"`
	Result              FinalResult       `json:"result"`
	AIIndicators        json.RawMessage   `json:"aiIndicators,omitempty"`
	AIResultID          string            `json:"aiResultId,omitempty"`
	AIJobID             string            `json:"aiJobId,omitempty"`
	AIAttemptID         string            `json:"aiAttemptId,omitempty"`
	AIPluginStatus      string            `json:"aiPluginStatus"`
	ContextCompleteness string            `json:"contextCompleteness"`
	AbeeComment         AbeeCommentIntent `json:"abeeComment"`
	EvaluatedAt         time.Time         `json:"evaluatedAt"`
}

type ResultResponse struct {
	ResultID             string `json:"resultId"`
	EngineGeneration     int64  `json:"engineGeneration"`
	Replayed             bool   `json:"replayed"`
	AbeeProjectionStatus string `json:"abeeProjectionStatus"`
	AbeeCommentID        string `json:"abeeCommentId"`
	AbeeLocatable        bool   `json:"abeeLocatable"`
}

type TaskProgressClient struct {
	baseURL string
	client  *http.Client
	headers map[string]string
}

func NewTaskProgressClient(config Config) (*TaskProgressClient, error) {
	parsed, err := url.Parse(strings.TrimRight(strings.TrimSpace(config.BaseURL), "/"))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, errors.New("backend base URL must be an absolute URL")
	}
	if config.Timeout <= 0 {
		config.Timeout = 15 * time.Second
	}
	return &TaskProgressClient{baseURL: parsed.String(), client: &http.Client{Timeout: config.Timeout}, headers: cloneHeaders(config.Headers)}, nil
}

func (client *TaskProgressClient) GetWorkItemContext(ctx context.Context, workItemID, userID string, headers map[string]string) (WorkItemContext, error) {
	endpoint := client.baseURL + "/internal/v1/task-progress/work-items/" + url.PathEscape(strings.TrimSpace(workItemID)) + "/context"
	query := url.Values{}
	if strings.TrimSpace(userID) != "" {
		query.Set("userId", strings.TrimSpace(userID))
	}
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	var result WorkItemContext
	if err := client.doJSON(ctx, http.MethodGet, endpoint, nil, headers, &result); err != nil {
		return WorkItemContext{}, err
	}
	return result, nil
}

func (client *TaskProgressClient) GetRequirementContext(ctx context.Context, requirementID string, headers map[string]string) (RequirementBundle, error) {
	endpoint := client.baseURL + "/internal/v1/task-progress/requirements/" + url.PathEscape(strings.TrimSpace(requirementID)) + "/context"
	var result RequirementBundle
	if err := client.doJSON(ctx, http.MethodGet, endpoint, nil, headers, &result); err != nil {
		return RequirementBundle{}, err
	}
	return result, nil
}

func (client *TaskProgressClient) GetDailyRefresh(ctx context.Context, localDate, cursor string, pageSize int, headers map[string]string) (DailyRefreshPage, error) {
	endpoint := client.baseURL + "/internal/v1/task-progress/work-items/daily-refresh"
	query := url.Values{}
	query.Set("localDate", strings.TrimSpace(localDate))
	query.Set("pageSize", fmt.Sprintf("%d", pageSize))
	if strings.TrimSpace(cursor) != "" {
		query.Set("cursor", strings.TrimSpace(cursor))
	}
	endpoint += "?" + query.Encode()
	var result DailyRefreshPage
	if err := client.doJSON(ctx, http.MethodGet, endpoint, nil, headers, &result); err != nil {
		return DailyRefreshPage{}, err
	}
	return result, nil
}

func (client *TaskProgressClient) PutResult(ctx context.Context, workItemID string, body ResultRequest, headers map[string]string) (ResultResponse, error) {
	endpoint := client.baseURL + "/internal/v1/task-progress/work-items/" + url.PathEscape(strings.TrimSpace(workItemID)) + "/result"
	var result ResultResponse
	if err := client.doJSON(ctx, http.MethodPut, endpoint, body, headers, &result); err != nil {
		return ResultResponse{}, err
	}
	return result, nil
}

func (client *TaskProgressClient) doJSON(ctx context.Context, method, endpoint string, body any, headers map[string]string, response any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	applyHeaders(request.Header, client.headers)
	applyHeaders(request.Header, headers)
	result, err := client.client.Do(request)
	if err != nil {
		return fmt.Errorf("backend task progress request: %w", err)
	}
	defer result.Body.Close()
	if result.StatusCode < 200 || result.StatusCode >= 300 {
		limited, _ := io.ReadAll(io.LimitReader(result.Body, 2048))
		// A missing route or proxy-generated 404 must remain retryable. Only
		// the Backend's target-not-found contract terminates an existing job.
		var failure struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		if result.StatusCode == http.StatusNotFound && json.Unmarshal(limited, &failure) == nil &&
			failure.Code == http.StatusNotFound && failure.Message == "task progress work item not found" {
			return fmt.Errorf("%w: %s", ErrTaskProgressTargetUnavailable, failure.Message)
		}
		return &responseError{status: result.StatusCode, message: strings.TrimSpace(string(limited))}
	}
	if response != nil {
		decoder := json.NewDecoder(io.LimitReader(result.Body, 8*1024*1024))
		if err := decoder.Decode(response); err != nil {
			return fmt.Errorf("decode backend task progress response: %w", err)
		}
	}
	return nil
}

func cloneHeaders(input map[string]string) map[string]string {
	result := make(map[string]string, len(input))
	for key, value := range input {
		result[key] = value
	}
	return result
}

func applyHeaders(target http.Header, values map[string]string) {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if strings.TrimSpace(key) != "" && values[key] != "" {
			target.Set(key, values[key])
		}
	}
}
