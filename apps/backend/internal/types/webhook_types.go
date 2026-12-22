package types

type WebhookScope struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type WebhookTarget struct {
	URL            string            `json:"url"`
	Method         string            `json:"method"`
	Headers        map[string]string `json:"headers,omitempty"`
	TimeoutSeconds int               `json:"timeoutSeconds"`
}

type WebhookAuth struct {
	Type             string `json:"type"`
	Header           string `json:"header"`
	Secret           string `json:"secret,omitempty"`
	SecretConfigured bool   `json:"secretConfigured,omitempty"`
}

type WebhookSubscriptionDTO struct {
	ID                   string         `json:"id"`
	Name                 string         `json:"name"`
	Scope                WebhookScope   `json:"scope"`
	Preset               string         `json:"preset"`
	Target               WebhookTarget  `json:"target"`
	Events               []string       `json:"events"`
	Filters              map[string]any `json:"filters"`
	Auth                 WebhookAuth    `json:"auth"`
	PayloadMode          string         `json:"payloadMode"`
	PayloadTemplate      map[string]any `json:"payloadTemplate"`
	MaxConcurrency       int            `json:"maxConcurrency,omitempty"`
	MaxRequestsPerMinute int            `json:"maxRequestsPerMinute,omitempty"`
	Enabled              bool           `json:"enabled"`
	PausedBySystem       bool           `json:"pausedBySystem"`
	PausedReason         string         `json:"pausedReason,omitempty"`
	ConsecutiveFailures  int            `json:"consecutiveFailures,omitempty"`
	LastDeliveryStatus   string         `json:"lastDeliveryStatus,omitempty"`
	LastDeliveredAt      string         `json:"lastDeliveredAt,omitempty"`
	CreatedAt            string         `json:"createdAt"`
	UpdatedAt            string         `json:"updatedAt"`
}

type WebhookSubscriptionListReq struct {
	ScopeType string `form:"scopeType,optional"`
	ScopeID   string `form:"scopeId,optional"`
	Preset    string `form:"preset,optional"`
	Enabled   string `form:"enabled,optional"`
	Page      int    `form:"page,optional"`
	PageSize  int    `form:"pageSize,optional"`
}

type WebhookSubscriptionListResp struct {
	Items    []WebhookSubscriptionDTO `json:"items"`
	Page     int                      `json:"page"`
	PageSize int                      `json:"pageSize"`
	Total    int64                    `json:"total"`
}

type CreateWebhookSubscriptionReq struct {
	Name                 string         `json:"name"`
	Scope                WebhookScope   `json:"scope"`
	Preset               string         `json:"preset"`
	Target               WebhookTarget  `json:"target"`
	Events               []string       `json:"events"`
	Filters              map[string]any `json:"filters"`
	Auth                 WebhookAuth    `json:"auth"`
	PayloadMode          string         `json:"payloadMode"`
	PayloadTemplate      map[string]any `json:"payloadTemplate"`
	MaxConcurrency       int            `json:"maxConcurrency,omitempty"`
	MaxRequestsPerMinute int            `json:"maxRequestsPerMinute,omitempty"`
	Enabled              *bool          `json:"enabled,omitempty"`
}

type PatchWebhookSubscriptionReq struct {
	Name                 *string        `json:"name,omitempty"`
	Scope                *WebhookScope  `json:"scope,omitempty"`
	Preset               *string        `json:"preset,omitempty"`
	Target               *WebhookTarget `json:"target,omitempty"`
	Events               []string       `json:"events,omitempty"`
	Filters              map[string]any `json:"filters,omitempty"`
	Auth                 *WebhookAuth   `json:"auth,omitempty"`
	PayloadMode          *string        `json:"payloadMode,omitempty"`
	PayloadTemplate      map[string]any `json:"payloadTemplate,omitempty"`
	MaxConcurrency       *int           `json:"maxConcurrency,omitempty"`
	MaxRequestsPerMinute *int           `json:"maxRequestsPerMinute,omitempty"`
	Enabled              *bool          `json:"enabled,omitempty"`
}

type RotateWebhookSecretReq struct {
	Secret string `json:"secret"`
}

type TestWebhookSubscriptionReq struct {
	EventType      string `json:"eventType"`
	DryRun         bool   `json:"dryRun"`
	SampleObjectID string `json:"sampleObjectId,omitempty"`
}

type WebhookDeliveryDTO struct {
	ID               string `json:"id"`
	SubscriptionID   string `json:"subscriptionId"`
	EventID          string `json:"eventId"`
	EventType        string `json:"eventType"`
	ObjectType       string `json:"objectType"`
	ObjectID         string `json:"objectId"`
	Status           string `json:"status"`
	AttemptCount     int    `json:"attemptCount"`
	NextAttemptAt    string `json:"nextAttemptAt"`
	RequestHash      string `json:"requestHash"`
	ResponseStatus   int    `json:"responseStatus"`
	ResponseBodyHash string `json:"responseBodyHash"`
	// RequestBodyExcerpt 当时真正发出去的请求体（截断）。排查"你们发给我的是什么"用。
	RequestBodyExcerpt string `json:"requestBodyExcerpt,omitempty"`
	// ResponseBodyExcerpt 对方响应体原文（截断）。用于判断「回了 2xx 但其实没收下」。
	ResponseBodyExcerpt string `json:"responseBodyExcerpt,omitempty"`
	ErrorMessage        string `json:"errorMessage"`
	TraceID             string `json:"traceId"`
	CreatedAt           string `json:"createdAt"`
	UpdatedAt           string `json:"updatedAt"`
}

type WebhookDeliveryListReq struct {
	SubscriptionID string `form:"subscriptionId,optional"`
	EventType      string `form:"eventType,optional"`
	Status         string `form:"status,optional"`
	ObjectID       string `form:"objectId,optional"`
	CreatedFrom    string `form:"createdFrom,optional"`
	CreatedTo      string `form:"createdTo,optional"`
	Page           int    `form:"page,optional"`
	PageSize       int    `form:"pageSize,optional"`
}

type WebhookDeliveryListResp struct {
	Items    []WebhookDeliveryDTO `json:"items"`
	Page     int                  `json:"page"`
	PageSize int                  `json:"pageSize"`
	Total    int64                `json:"total"`
}

type ReplayWebhookDeliveryResp struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type BackfillWebhookEventsReq struct {
	Scope    WebhookScope `json:"scope,omitempty"`
	Entities []string     `json:"entities,omitempty"`
	Limit    int          `json:"limit,omitempty"`
}

type BackfillWebhookEventsResp struct {
	Lane          string         `json:"lane"`
	Scope         WebhookScope   `json:"scope"`
	Counts        map[string]int `json:"counts"`
	TotalEnqueued int            `json:"totalEnqueued"`
}

type WebhookMetricsResp struct {
	PendingEvents            int64   `json:"pendingEvents"`
	RetryWaitDeliveries      int64   `json:"retryWaitDeliveries"`
	FailedFinalDeliveries    int64   `json:"failedFinalDeliveries"`
	PausedSubscriptions      int64   `json:"pausedSubscriptions"`
	OldestPendingAgeSeconds  int64   `json:"oldestPendingAgeSeconds"`
	DeliveryLatencyP95Millis int64   `json:"deliveryLatencyP95Millis"`
	SuccessRate              float64 `json:"successRate"`
	NexusPresetFailureRate   float64 `json:"nexusPresetFailureRate"`
}
