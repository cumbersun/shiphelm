package backfilljob

import (
	"fmt"
	"strings"
	"time"
)

type Type string

const (
	TypeS3History          Type = "s3-history"
	TypeS3Reconcile        Type = "s3-reconcile"
	TypeMongoContextSearch Type = "mongo-context-search"
)

func (t Type) Valid() bool {
	switch t {
	case TypeS3History, TypeS3Reconcile, TypeMongoContextSearch:
		return true
	default:
		return false
	}
}

type Status string

const (
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
)

type Options struct {
	Source                    string `json:"source,omitempty" bson:"source,omitempty"`
	Collection                string `json:"collection,omitempty" bson:"collection,omitempty"`
	BatchSize                 int    `json:"batch_size" bson:"batchSize"`
	Concurrency               int    `json:"concurrency,omitempty" bson:"concurrency,omitempty"`
	RatePerSecond             int    `json:"rate_per_second,omitempty" bson:"ratePerSecond,omitempty"`
	MaxItems                  int    `json:"max_items,omitempty" bson:"maxItems,omitempty"`
	DryRun                    bool   `json:"dry_run" bson:"dryRun"`
	EnsureIndexes             bool   `json:"ensure_indexes,omitempty" bson:"ensureIndexes,omitempty"`
	TaskAfterID               string `json:"task_after_id,omitempty" bson:"taskAfterId,omitempty"`
	RequirementAssetAfterID   string `json:"requirement_asset_after_id,omitempty" bson:"requirementAssetAfterId,omitempty"`
	ActivityAttachmentAfterID string `json:"activity_attachment_after_id,omitempty" bson:"activityAttachmentAfterId,omitempty"`
	StateAfterID              string `json:"state_after_id,omitempty" bson:"stateAfterId,omitempty"`
}

type OptionsInput struct {
	Source                    string `json:"source"`
	Collection                string `json:"collection"`
	BatchSize                 int    `json:"batch_size"`
	Concurrency               int    `json:"concurrency"`
	RatePerSecond             *int   `json:"rate_per_second"`
	MaxItems                  int    `json:"max_items"`
	DryRun                    *bool  `json:"dry_run"`
	EnsureIndexes             *bool  `json:"ensure_indexes"`
	TaskAfterID               string `json:"task_after_id"`
	RequirementAssetAfterID   string `json:"requirement_asset_after_id"`
	ActivityAttachmentAfterID string `json:"activity_attachment_after_id"`
	StateAfterID              string `json:"state_after_id"`
}

type CreateRequest struct {
	Type    Type         `json:"type"`
	Options OptionsInput `json:"options"`
}

type Failure struct {
	Source string `json:"source" bson:"source"`
	ID     string `json:"id" bson:"id"`
	Error  string `json:"error" bson:"error"`
}

type Progress struct {
	Phase                     string    `json:"phase,omitempty" bson:"phase,omitempty"`
	Discovered                int       `json:"discovered" bson:"discovered"`
	Processed                 int       `json:"processed" bson:"processed"`
	Created                   int       `json:"created" bson:"created"`
	Updated                   int       `json:"updated" bson:"updated"`
	Deleted                   int       `json:"deleted" bson:"deleted"`
	Unchanged                 int       `json:"unchanged" bson:"unchanged"`
	Unsupported               int       `json:"unsupported" bson:"unsupported"`
	WouldUpdate               int       `json:"would_update" bson:"wouldUpdate"`
	Stale                     int       `json:"stale" bson:"stale"`
	Failed                    int       `json:"failed" bson:"failed"`
	TaskAfterID               string    `json:"task_after_id,omitempty" bson:"taskAfterId,omitempty"`
	RequirementAssetAfterID   string    `json:"requirement_asset_after_id,omitempty" bson:"requirementAssetAfterId,omitempty"`
	ActivityAttachmentAfterID string    `json:"activity_attachment_after_id,omitempty" bson:"activityAttachmentAfterId,omitempty"`
	StateAfterID              string    `json:"state_after_id,omitempty" bson:"stateAfterId,omitempty"`
	RecentFailures            []Failure `json:"recent_failures,omitempty" bson:"recentFailures,omitempty"`
}

type Job struct {
	ID             string     `json:"id" bson:"_id"`
	Type           Type       `json:"type" bson:"type"`
	Status         Status     `json:"status" bson:"status"`
	Options        Options    `json:"options" bson:"options"`
	Progress       Progress   `json:"progress" bson:"progress"`
	RequestedBy    string     `json:"requested_by,omitempty" bson:"requestedBy,omitempty"`
	IdempotencyKey string     `json:"-" bson:"idempotencyKey,omitempty"`
	Attempts       int        `json:"attempts" bson:"attempts"`
	WorkerID       string     `json:"worker_id,omitempty" bson:"workerId,omitempty"`
	Error          string     `json:"error,omitempty" bson:"error,omitempty"`
	CreatedAt      time.Time  `json:"created_at" bson:"createdAt"`
	UpdatedAt      time.Time  `json:"updated_at" bson:"updatedAt"`
	StartedAt      *time.Time `json:"started_at,omitempty" bson:"startedAt,omitempty"`
	FinishedAt     *time.Time `json:"finished_at,omitempty" bson:"finishedAt,omitempty"`
	HeartbeatAt    *time.Time `json:"heartbeat_at,omitempty" bson:"heartbeatAt,omitempty"`
	LeaseUntil     *time.Time `json:"-" bson:"leaseUntil,omitempty"`
}

func NormalizeOptions(jobType Type, input OptionsInput) (Options, error) {
	if !jobType.Valid() {
		return Options{}, fmt.Errorf("unsupported backfill job type %q", jobType)
	}
	dryRun := true
	if input.DryRun != nil {
		dryRun = *input.DryRun
	}
	batchSize := input.BatchSize
	if batchSize == 0 {
		if jobType == TypeMongoContextSearch {
			batchSize = 200
		} else {
			batchSize = 100
		}
	}
	if batchSize < 1 || batchSize > 1000 {
		return Options{}, fmt.Errorf("options.batch_size must be between 1 and 1000")
	}

	result := Options{BatchSize: batchSize, DryRun: dryRun}
	if jobType == TypeMongoContextSearch {
		if strings.TrimSpace(input.Source) != "" || input.Concurrency != 0 || input.RatePerSecond != nil || input.MaxItems != 0 ||
			strings.TrimSpace(input.TaskAfterID) != "" || strings.TrimSpace(input.RequirementAssetAfterID) != "" || strings.TrimSpace(input.ActivityAttachmentAfterID) != "" || strings.TrimSpace(input.StateAfterID) != "" {
			return Options{}, fmt.Errorf("S3 source, worker, rate, limit, and cursor options are not valid for mongo-context-search")
		}
		collection := strings.ToLower(strings.TrimSpace(input.Collection))
		if collection == "" {
			collection = "all"
		}
		switch collection {
		case "all", "topic_documents", "topic_artifacts", "activity_comments", "ctx_file_chunks":
		default:
			return Options{}, fmt.Errorf("options.collection must be all, topic_documents, topic_artifacts, activity_comments, or ctx_file_chunks")
		}
		ensureIndexes := true
		if input.EnsureIndexes != nil {
			ensureIndexes = *input.EnsureIndexes
		}
		result.Collection = collection
		result.EnsureIndexes = ensureIndexes
		return result, nil
	}
	if strings.TrimSpace(input.Collection) != "" || input.EnsureIndexes != nil {
		return Options{}, fmt.Errorf("options.collection and options.ensure_indexes are only valid for mongo-context-search")
	}

	source := strings.ToLower(strings.TrimSpace(input.Source))
	if source == "" {
		source = "all"
	}
	switch source {
	case "all", "task_artifact", "requirement_asset", "activity_attachment":
	default:
		return Options{}, fmt.Errorf("options.source must be all, task_artifact, requirement_asset, or activity_attachment")
	}
	concurrency := input.Concurrency
	if concurrency == 0 {
		concurrency = 2
	}
	if concurrency < 1 || concurrency > 128 {
		return Options{}, fmt.Errorf("options.concurrency must be between 1 and 128")
	}
	ratePerSecond := 2
	if input.RatePerSecond != nil {
		ratePerSecond = *input.RatePerSecond
	}
	if ratePerSecond < 0 || ratePerSecond > 10000 {
		return Options{}, fmt.Errorf("options.rate_per_second must be between 0 and 10000")
	}
	if input.MaxItems < 0 {
		return Options{}, fmt.Errorf("options.max_items cannot be negative")
	}
	result.Source = source
	result.Concurrency = concurrency
	result.RatePerSecond = ratePerSecond
	result.MaxItems = input.MaxItems
	result.TaskAfterID = strings.TrimSpace(input.TaskAfterID)
	result.RequirementAssetAfterID = strings.TrimSpace(input.RequirementAssetAfterID)
	result.ActivityAttachmentAfterID = strings.TrimSpace(input.ActivityAttachmentAfterID)
	result.StateAfterID = strings.TrimSpace(input.StateAfterID)
	return result, nil
}
