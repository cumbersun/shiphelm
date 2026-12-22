/**
 * @file apps/backend/internal/types/vibe_share_api_types.go
 * @module VibeCoding 议题提报 API
 * @description Topics API 请求与响应结构。
 * @owner Steve-Tools-FE
 */
package types

type VibeShareTopicQuery struct {
	SpaceID       string `json:"spaceId"`
	Keyword       string `json:"keyword"`
	FunctionKey   string `json:"functionKey"`
	ShareCategory string `json:"shareCategory"`
	IncludeHidden bool   `json:"includeHidden"`
}

type VibeShareTopicWriteRequest struct {
	SpaceID             string   `json:"spaceId"`
	Title               string   `json:"title"`
	FunctionKey         string   `json:"functionKey"`
	ShareCategory       string   `json:"shareCategory"`
	DurationMinutes     int      `json:"durationMinutes"`
	ShareDate           string   `json:"shareDate"`
	SpeakerIDs          []string `json:"speakerIds"`
	MaterialURL         string   `json:"materialUrl"`
	MaterialDescription string   `json:"materialDescription"`
	IsCodriveIntegrated bool     `json:"isCodriveIntegrated"`
	IsDelivered         bool     `json:"isDelivered"`
	NeedsFollowUp       bool     `json:"needsFollowUp"`
	IsVisible           *bool    `json:"isVisible"`
	Submit              bool     `json:"submit"`
	Version             *int64   `json:"version"`
	AttachmentIDs       []string `json:"attachmentIds,omitempty"`
	DraftKey            string   `json:"draftKey,omitempty"`
}

type VibeShareTopicPatchRequest struct {
	SpaceID             *string   `json:"spaceId"`
	Title               *string   `json:"title"`
	FunctionKey         *string   `json:"functionKey"`
	ShareCategory       *string   `json:"shareCategory"`
	DurationMinutes     *int      `json:"durationMinutes"`
	ShareDate           *string   `json:"shareDate"`
	SpeakerIDs          *[]string `json:"speakerIds"`
	MaterialURL         *string   `json:"materialUrl"`
	MaterialDescription *string   `json:"materialDescription"`
	IsCodriveIntegrated *bool     `json:"isCodriveIntegrated"`
	IsDelivered         *bool     `json:"isDelivered"`
	NeedsFollowUp       *bool     `json:"needsFollowUp"`
	IsVisible           *bool     `json:"isVisible"`
	Submit              *bool     `json:"submit"`
	Version             *int64    `json:"version"`
}

type VibeShareTopicListResponse struct {
	Items []VibeShareTopic `json:"items"`
	Total int64            `json:"total"`
}

type VibeShareMaterialResolveRequest struct {
	TopicID string `json:"topicId"`
	URL     string `json:"url"`
}
type VibeShareMaterialResolveResponse struct {
	TopicID     string `json:"topicId"`
	URL         string `json:"url"`
	Title       string `json:"title,omitempty"`
	TitleStatus string `json:"titleStatus"`
	Provider    string `json:"provider"`
}
type VibeShareAttachmentResponse struct {
	ID           string `json:"id"`
	FileName     string `json:"fileName"`
	ContentType  string `json:"contentType"`
	SizeBytes    int64  `json:"sizeBytes"`
	UploadStatus string `json:"uploadStatus"`
}
type VibeShareSession struct {
	ID               string                  `json:"id"`
	SpaceID          string                  `json:"spaceId"`
	SessionNo        int                     `json:"sessionNo"`
	ShareDate        string                  `json:"shareDate"`
	Status           string                  `json:"status"`
	ArchiveStatus    string                  `json:"archiveStatus"`
	MeetingVideoName string                  `json:"meetingVideoName,omitempty"`
	MeetingVideoURL  string                  `json:"meetingVideoUrl,omitempty"`
	TopicCount       int                     `json:"topicCount"`
	SpeakerCount     int                     `json:"speakerCount"`
	TotalMinutes     int                     `json:"totalMinutes"`
	Groups           []VibeShareSessionGroup `json:"groups,omitempty"`
	Items            []VibeShareSessionItem  `json:"items,omitempty"`
}
type VibeShareSessionGroup struct {
	Category     VibeShareCategory      `json:"category"`
	TopicCount   int                    `json:"topicCount"`
	TotalMinutes int                    `json:"totalMinutes"`
	Items        []VibeShareSessionItem `json:"items"`
}
type VibeShareSessionItem struct {
	Sequence string         `json:"sequence"`
	Topic    VibeShareTopic `json:"topic"`
}
type VibeShareCopywriting struct {
	ID            string  `json:"id"`
	SessionID     string  `json:"sessionId"`
	CopyType      string  `json:"copyType"`
	GeneratedText string  `json:"generatedText"`
	EditedText    *string `json:"editedText,omitempty"`
	Text          string  `json:"text"`
}
type VibeShareCopywritingRequest struct {
	CopyType   string            `json:"copyType"`
	Variables  map[string]string `json:"variables"`
	EditedText *string           `json:"editedText"`
}
type VibeShareSessionOrderRequest struct {
	TopicIDs []string `json:"topicIds"`
}
type VibeShareMeetingVideoRequest struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}
type VibeShareStatisticsQuery struct {
	SpaceID     string `json:"spaceId"`
	FunctionKey string `json:"functionKey"`
}

type VibeShareStatisticsMetrics struct {
	Submitted int64 `json:"submitted"`
	Delivered int64 `json:"delivered"`
	Codrive   int64 `json:"codrive"`
}

type VibeShareStatisticsRates struct {
	Delivered  float64 `json:"delivered"`
	Codrive    float64 `json:"codrive"`
	Conversion float64 `json:"conversion"`
}

type VibeShareStatisticsFunction struct {
	FunctionKey string                     `json:"functionKey"`
	Metrics     VibeShareStatisticsMetrics `json:"metrics"`
	Rates       VibeShareStatisticsRates   `json:"rates"`
}

type VibeShareStatisticsDetail struct {
	Topic     string               `json:"topic"`
	Speakers  []string             `json:"speakers"`
	ShareDate string               `json:"shareDate"`
	Status    VibeShareTopicStatus `json:"status"`
}

type VibeShareStatisticsResponse struct {
	Metrics   VibeShareStatisticsMetrics    `json:"metrics"`
	Rates     VibeShareStatisticsRates      `json:"rates"`
	Functions []VibeShareStatisticsFunction `json:"functions"`
	Funnel    []string                      `json:"funnel"`
	Details   []VibeShareStatisticsDetail   `json:"details"`
}
type VibeShareLegacyAttachment struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	ContentType string `json:"contentType"`
	DownloadURL string `json:"downloadUrl"`
	Source      string `json:"source"`
}

type VibeShareLegacyMatch struct {
	Label     string `json:"label"`
	Note      string `json:"note"`
	SourceURL string `json:"sourceUrl"`
}

type VibeShareLegacyTopic struct {
	ID                  string                      `json:"id"`
	Title               string                      `json:"title"`
	Speaker             string                      `json:"speaker"`
	SpeakerIDs          []string                    `json:"speakerIds"`
	Platform            string                      `json:"platform"`
	Material            string                      `json:"material"`
	MaterialTitle       string                      `json:"materialTitle"`
	MaterialURL         string                      `json:"materialUrl"`
	Attachments         []VibeShareLegacyAttachment `json:"attachments"`
	Status              string                      `json:"status"`
	ShareDate           string                      `json:"shareDate"`
	ShareDuration       int                         `json:"shareDuration"`
	ShareCategory       string                      `json:"shareCategory"`
	IncludedInCodrive   bool                        `json:"includedInCodrive"`
	IsImplemented       bool                        `json:"isImplemented"`
	NeedsFollowUp       bool                        `json:"needsFollowUp"`
	ImplementationMatch *VibeShareLegacyMatch       `json:"implementationMatch"`
	CodriveMatch        *VibeShareLegacyMatch       `json:"codriveMatch"`
	AIAnalysis          any                         `json:"aiAnalysis"`
	SubmittedAt         string                      `json:"submittedAt"`
}
type VibeShareLegacyMeetingTodo struct {
	ID        string `json:"id"`
	TopicID   string `json:"topicId"`
	Text      string `json:"text"`
	Owner     string `json:"owner"`
	DueDate   string `json:"dueDate"`
	Completed bool   `json:"completed"`
}

type VibeShareLegacyPeriodAsset struct {
	MeetingTaskTitle      string                       `json:"meetingTaskTitle"`
	MeetingTaskURL        string                       `json:"meetingTaskUrl"`
	MeetingNotes          string                       `json:"meetingNotes"`
	MeetingTodos          []VibeShareLegacyMeetingTodo `json:"meetingTodos"`
	MeetingNotesUpdatedAt string                       `json:"meetingNotesUpdatedAt"`
	VideoTitle            string                       `json:"videoTitle"`
	VideoURL              string                       `json:"videoUrl"`
}

type VibeShareImportRequest struct {
	SpaceID      string                                `json:"spaceId"` // UUID；使用 "*" 时导入所有空间，仅系统管理员可用。
	Source       string                                `json:"source"`
	Mode         string                                `json:"mode"`
	Items        []VibeShareLegacyTopic                `json:"items"`
	PeriodAssets map[string]VibeShareLegacyPeriodAsset `json:"periodAssets,omitempty"`
}

type VibeShareImportItemResult struct {
	SourceID   string                      `json:"sourceId"`
	TopicID    string                      `json:"topicId,omitempty"`
	Action     string                      `json:"action"`
	Warnings   []string                    `json:"warnings,omitempty"`
	Errors     []string                    `json:"errors,omitempty"`
	Normalized *VibeShareTopicWriteRequest `json:"normalized,omitempty"`
}

type VibeShareImportResponse struct {
	Mode    string                      `json:"mode"`
	Total   int                         `json:"total"`
	Valid   int                         `json:"valid"`
	Created int                         `json:"created"`
	Updated int                         `json:"updated"`
	Skipped int                         `json:"skipped"`
	Failed  int                         `json:"failed"`
	Items   []VibeShareImportItemResult `json:"items"`
}
