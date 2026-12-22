package logic

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

const (
	maxAbeeDailyAttachmentsPerMessage = 5
	maxAbeeDailyAttachmentBytes       = 64 << 20
	// 多份长文本资料叠加会让审稿与核对的输入、输出一起膨胀；文本资料先按字数截断兜底。
	maxAbeeDailyTextEvidenceRunes = 5000
)

// CollectAbeeDailyAttachments downloads readable message attachments for one
// frozen summary input. Any omitted/unread attachment becomes a warning so the
// caller cannot publish a complete-looking card from partial evidence.
func CollectAbeeDailyAttachments(ctx context.Context, lookup larkabee.LarkResourceLookup, messages []larkopenapi.ChatMessage) ([]AbeeDailyAttachment, []string) {
	var attachments []AbeeDailyAttachment
	var warnings []string
	var totalBytes int64
	for _, message := range messages {
		if message.Deleted {
			continue
		}
		if message.MsgType == "audio" || message.MsgType == "media" || message.MsgType == "video" {
			continue
		}
		found := larkabee.ExtractLarkMessageAttachments(message.MsgType, message.Body.Content)
		if len(found) == 0 {
			if message.MsgType == "file" || message.MsgType == "image" || message.MsgType == "media" || message.MsgType == "video" {
				warnings = append(warnings, "群消息附件格式无法解析，无法确认资料内容")
			}
			continue
		}
		supported := found[:0]
		for _, resource := range found {
			if abeeDailyAttachmentSupported(resource) {
				supported = append(supported, resource)
			}
		}
		found = supported
		if len(found) == 0 {
			continue
		}
		if lookup == nil {
			warnings = append(warnings, "群消息含附件，但 Lark 资源读取客户端不可用")
			continue
		}
		if len(found) > maxAbeeDailyAttachmentsPerMessage {
			warnings = append(warnings, "单条群消息附件超过读取上限，剩余附件未纳入总结")
			found = found[:maxAbeeDailyAttachmentsPerMessage]
		}
		for resourceIndex, resource := range found {
			// One run references at most this many originals; keep the earliest
			// sources and disclose the rest instead of failing the whole window.
			if len(attachments) >= maxAbeeEvidenceFilesPerRun {
				warnings = append(warnings, fmt.Sprintf("群消息附件超过本次读取上限（%d 份），其余附件未纳入总结", maxAbeeEvidenceFilesPerRun))
				return attachments, warnings
			}
			readCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			file, err := lookup.GetMessageResource(readCtx, message.MessageID, resource)
			cancel()
			if err != nil {
				warnings = append(warnings, "群消息附件未能读取")
				continue
			}
			if len(file.Data) == 0 {
				warnings = append(warnings, "群消息附件读取为空")
				continue
			}
			if totalBytes+int64(len(file.Data)) > maxAbeeDailyAttachmentBytes {
				warnings = append(warnings, "群消息附件总量超过本次安全读取上限，部分附件未纳入总结")
				return attachments, warnings
			}
			totalBytes += int64(len(file.Data))
			file.Data = truncateAbeeDailyTextEvidence(resource.Name, file.Data)
			file.Name = safeAbeeDailyAttachmentName(file.Name)
			if file.Name == "" {
				file.Name = safeAbeeDailyAttachmentName(resource.Name)
			}
			if file.Name == "" {
				file.Name = "lark-attachment"
			}
			// Downloads from one rich-text message can share a filename (for
			// example image.png). Preserve each frozen attachment's position so
			// uploads and read receipts cannot overwrite or substitute each other.
			if len(found) > 1 {
				file.Name = fmt.Sprintf("%s_%02d_%s", message.MessageID, resourceIndex+1, file.Name)
			} else {
				file.Name = message.MessageID + "_" + file.Name
			}
			attachments = append(attachments, AbeeDailyAttachment{SourceMessageID: message.MessageID, File: file})
		}
	}
	return attachments, warnings
}

func safeAbeeDailyAttachmentName(value string) string {
	value = filepath.Base(strings.TrimSpace(value))
	value = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, value)
	runes := []rune(value)
	if len(runes) > 80 {
		value = string(runes[len(runes)-80:])
	}
	return value
}

// The daily PRD is narrower than the interactive @Abee attachment capability.
func abeeDailyAttachmentSupported(resource larkabee.LarkAttachment) bool {
	if resource.Type == "image" {
		return true
	}
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(resource.Name))) {
	case ".csv", ".xlsx", ".xls", ".html", ".htm", ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return true
	default:
		return false
	}
}

// Excluded standalone media cannot create work for the summarizer, even when
// Lark includes an audio transcript. Text discussion about an attachment remains.
func excludeAbeeDailyUnsupportedMessages(messages []larkopenapi.ChatMessage) []larkopenapi.ChatMessage {
	out := make([]larkopenapi.ChatMessage, 0, len(messages))
	for _, m := range messages {
		switch m.MsgType {
		case "audio", "media", "video":
			continue
		case "file":
			resources := larkabee.ExtractLarkMessageAttachments(m.MsgType, m.Body.Content)
			if len(resources) > 0 && !abeeDailyAttachmentSupported(resources[0]) {
				continue
			}
		}
		out = append(out, m)
	}
	return out
}

// truncateAbeeDailyTextEvidence 只截断 UTF-8 的 csv/html 资料：保留前 maxAbeeDailyTextEvidenceRunes 字，
// csv 退到最近的整行，并在文件内写明截断。不产生输入告警——告警会让整份日报拒发。
// 表格、图片和非 UTF-8 数据原样返回。
func truncateAbeeDailyTextEvidence(name string, data []byte) []byte {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(name)))
	if ext != ".csv" && ext != ".html" && ext != ".htm" {
		return data
	}
	if !utf8.Valid(data) {
		return data
	}
	total := utf8.RuneCount(data)
	if total <= maxAbeeDailyTextEvidenceRunes {
		return data
	}
	runes := []rune(string(data))
	kept := string(runes[:maxAbeeDailyTextEvidenceRunes])
	if ext == ".csv" {
		if cut := strings.LastIndex(kept, "\n"); cut >= 0 {
			kept = kept[:cut+1]
		}
	}
	marker := fmt.Sprintf("\n\n【资料已截断：原文共 %d 字，以上仅为前 %d 字，以下内容未读取】\n", total, utf8.RuneCountInString(kept))
	return []byte(kept + marker)
}
