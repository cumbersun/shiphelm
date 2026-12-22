/**
 * @file apps/backend/internal/types/vibe_share_types.go
 * @module VibeCoding 议题提报领域模型
 * @description 定义议题字段、枚举、状态及提交校验；供 vibe-share 接口与前端契约复用。
 * @owner Steve-Tools-FE
 */
package types

import (
	"errors"
	"strings"
	"unicode/utf8"
)

type VibeShareTopicStatus string

const (
	VibeShareTopicStatusDraft     VibeShareTopicStatus = "draft"
	VibeShareTopicStatusSubmitted VibeShareTopicStatus = "submitted"
)

type VibeShareFunction string

const (
	VibeShareFunctionFE    VibeShareFunction = "FE"
	VibeShareFunctionQC    VibeShareFunction = "QC"
	VibeShareFunctionAPP   VibeShareFunction = "APP"
	VibeShareFunctionPMO   VibeShareFunction = "PMO"
	VibeShareFunctionAPPQC VibeShareFunction = "APPQC"
	VibeShareFunctionBE    VibeShareFunction = "BE"
	VibeShareFunctionWBE   VibeShareFunction = "WBE"
	VibeShareFunctionWEB3  VibeShareFunction = "WEB3"
	VibeShareFunctionPD    VibeShareFunction = "PD"
	VibeShareFunctionAI    VibeShareFunction = "AI"
	VibeShareFunctionDATA  VibeShareFunction = "DATA"
	VibeShareFunctionDS    VibeShareFunction = "DS"
	VibeShareFunctionAIQC  VibeShareFunction = "AIQC"
)

var VibeShareFunctions = []VibeShareFunction{
	VibeShareFunctionFE, VibeShareFunctionQC, VibeShareFunctionAPP, VibeShareFunctionPMO,
	VibeShareFunctionAPPQC, VibeShareFunctionBE, VibeShareFunctionWBE, VibeShareFunctionWEB3,
	VibeShareFunctionPD, VibeShareFunctionAI, VibeShareFunctionDATA, VibeShareFunctionDS,
	VibeShareFunctionAIQC,
}

type VibeShareCategory string

const (
	VibeShareCategoryAIProduct  VibeShareCategory = "ai_product"
	VibeShareCategoryEfficiency VibeShareCategory = "internal_efficiency"
	VibeShareCategoryCodrive    VibeShareCategory = "codrive"
)

// VibeShareTopic is the stable cross-page representation of a submitted topic.
// VibeShareSpeakerInfo is the display-ready speaker representation.
type VibeShareSpeakerInfo struct {
	ID        string `json:"id"` // Empty for a historical speaker without a matched local user.
	Name      string `json:"name"`
	AvatarURL string `json:"avatarUrl,omitempty"`
	SortOrder int    `json:"sortOrder"`
}

// VibeShareTopic is the stable cross-page representation of a submitted topic.
type VibeShareTopic struct {
	ID                  string                        `json:"id"`
	SpaceID             string                        `json:"spaceId"`
	Title               string                        `json:"title"`
	Function            VibeShareFunction             `json:"function"`
	Category            VibeShareCategory             `json:"category"`
	DurationMinutes     int                           `json:"durationMinutes"`
	SpeakerIDs          []string                      `json:"speakerIds"`
	Speakers            []VibeShareSpeakerInfo        `json:"speakers,omitempty"`
	ShareDate           string                        `json:"shareDate"`
	MaterialURL         string                        `json:"materialUrl,omitempty"`
	MaterialDescription string                        `json:"materialDescription,omitempty"`
	AttachmentIDs       []string                      `json:"attachmentIds,omitempty"`
	Attachments         []VibeShareAttachmentResponse `json:"attachments,omitempty"`
	IntegratesCodrive   bool                          `json:"integratesCodrive"`
	Implemented         bool                          `json:"implemented"`
	NeedsFollowUp       bool                          `json:"needsFollowUp"`
	Displayed           bool                          `json:"displayed"`
	Status              VibeShareTopicStatus          `json:"status"`
	Version             int64                         `json:"version"`
}

func (t VibeShareTopic) Validate(submit bool) error {
	t.Title = strings.TrimSpace(t.Title)
	if t.Title == "" {
		return errors.New("title must not be blank")
	}
	if utf8.RuneCountInString(t.Title) > 100 {
		return errors.New("title must be at most 100 characters")
	}
	if submit {
		if !validVibeShareFunction(t.Function) {
			return errors.New("function is invalid")
		}
		if !validVibeShareCategory(t.Category) {
			return errors.New("category is invalid")
		}
		if len(t.SpeakerIDs) == 0 {
			return errors.New("at least one speaker is required")
		}
	} else if t.Function != "" && !validVibeShareFunction(t.Function) {
		return errors.New("function is invalid")
	} else if t.Category != "" && !validVibeShareCategory(t.Category) {
		return errors.New("category is invalid")
	}
	if t.DurationMinutes <= 0 {
		return errors.New("durationMinutes must be a positive integer")
	}
	return nil
}

func NewVibeShareDraft() VibeShareTopic {
	return VibeShareTopic{DurationMinutes: 20, Displayed: true, Status: VibeShareTopicStatusDraft}
}

func validVibeShareFunction(value VibeShareFunction) bool {
	for _, item := range VibeShareFunctions {
		if item == value {
			return true
		}
	}
	return false
}

func validVibeShareCategory(value VibeShareCategory) bool {
	return value == VibeShareCategoryAIProduct || value == VibeShareCategoryEfficiency || value == VibeShareCategoryCodrive
}
