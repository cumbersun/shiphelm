/**
 * @file apps/backend/internal/types/vibe_share_types_test.go
 * @module VibeCoding 议题提报领域模型测试
 * @description 验证默认值、标题边界、枚举和提交材料规则。
 * @owner Steve-Tools-FE
 */
package types

import (
	"strings"
	"testing"
)

func validVibeShareTopic() VibeShareTopic {
	return VibeShareTopic{
		Title: "议题", Function: VibeShareFunctionFE, Category: VibeShareCategoryCodrive,
		DurationMinutes: 20, SpeakerIDs: []string{"u1"}, ShareDate: "2026-09-25",
		MaterialURL: "https://example.com/material",
	}
}

func TestNewVibeShareDraftDefaults(t *testing.T) {
	draft := NewVibeShareDraft()
	if draft.DurationMinutes != 20 || !draft.Displayed || draft.Status != VibeShareTopicStatusDraft {
		t.Fatalf("unexpected defaults: %+v", draft)
	}
}

func TestVibeShareTopicValidate(t *testing.T) {
	t.Run("draft only requires title and valid fields", func(t *testing.T) {
		topic := validVibeShareTopic()
		topic.SpeakerIDs = nil
		topic.MaterialURL = ""
		if err := topic.Validate(false); err != nil {
			t.Fatalf("Validate() error = %v", err)
		}
	})
	t.Run("submit allows no material or attachment", func(t *testing.T) {
		topic := validVibeShareTopic()
		topic.MaterialURL = ""
		topic.AttachmentIDs = nil
		if err := topic.Validate(true); err != nil {
			t.Fatalf("Validate() error = %v", err)
		}
	})
	t.Run("title is trimmed before length check", func(t *testing.T) {
		topic := validVibeShareTopic()
		topic.Title = "  " + strings.Repeat("议", 100) + "  "
		if err := topic.Validate(false); err != nil {
			t.Fatalf("Validate() error = %v", err)
		}
		topic.Title = strings.Repeat("议", 101)
		if err := topic.Validate(false); err == nil {
			t.Fatal("Validate() error = nil")
		}
	})
}
