package logic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

// AbeeTodoResource is a source-bound, byte-verified input for both experts.
// The bytes stay local; only the digest and source identity belong in a run.
type AbeeTodoResource struct {
	SourceMessageID string
	SourceVersion   string
	ResourceKey     string
	ResourceType    string
	SHA256          string
	File            larkabee.UploadFile
}

// ReadAbeeTodoResources requires complete attachment bytes for each source.
// Formal object URLs are references, verified later under the author's identity;
// accepting their visible text does not assert that the linked page was read.
func ReadAbeeTodoResources(ctx context.Context, lookup larkabee.LarkResourceLookup, messages []larkopenapi.ChatMessage) ([]AbeeTodoResource, error) {
	var result []AbeeTodoResource
	var total int64
	for _, message := range messages {
		if message.Deleted || strings.TrimSpace(message.MessageID) == "" {
			return nil, fmt.Errorf("Abee TODO resource source is missing or recalled")
		}
		// A referenced app card is quoted background. Its visible card JSON is
		// read, but a hyperlink is not proof of the linked document's contents.
		// BuildAbeeTodoEvidence separately enforces its context-only origin.
		if message.Sender.SenderType == "app" && message.MsgType == "interactive" {
			if !json.Valid([]byte(message.Body.Content)) {
				return nil, fmt.Errorf("Abee TODO app context has unreadable card")
			}
			continue
		}
		if message.MsgType != "text" && message.MsgType != "post" && message.MsgType != "merge_forward" && message.MsgType != "image" && message.MsgType != "file" {
			return nil, fmt.Errorf("Abee TODO source %s has unsupported message type", message.MessageID)
		}
		found := larkabee.ExtractLarkMessageAttachments(message.MsgType, message.Body.Content)
		var body any
		if err := json.Unmarshal([]byte(message.Body.Content), &body); err != nil {
			return nil, fmt.Errorf("Abee TODO source %s has unreadable resource metadata", message.MessageID)
		}
		if message.MsgType == "post" {
			expected, other := abeeTodoCanonicalPostInventory(body)
			if other || expected != len(found) {
				return nil, fmt.Errorf("Abee TODO source %s has an unparsed or unsupported rich resource", message.MessageID)
			}
		}
		if len(found) == 0 && abeeTodoNeedsResourceRead(message.MsgType, body) {
			return nil, fmt.Errorf("Abee TODO source %s has an unparsed or unsupported resource", message.MessageID)
		}
		if (message.MsgType == "image" || message.MsgType == "file") && len(found) == 0 {
			return nil, fmt.Errorf("Abee TODO source %s has an unparseable resource", message.MessageID)
		}
		if len(found) > maxAbeeDailyAttachmentsPerMessage {
			return nil, fmt.Errorf("Abee TODO source %s exceeds resource count limit", message.MessageID)
		}
		if len(found) == 0 {
			continue
		}
		if lookup == nil {
			return nil, fmt.Errorf("Abee TODO resource reader is unavailable")
		}
		version, err := abeeTodoMessageVersion(message)
		if err != nil {
			return nil, fmt.Errorf("version Abee TODO resource source: %w", err)
		}
		for ordinal, attachment := range found {
			if strings.TrimSpace(attachment.Key) == "" || !abeeDailyAttachmentSupported(attachment) {
				return nil, fmt.Errorf("Abee TODO source %s has an unsupported resource", message.MessageID)
			}
			readCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			file, err := lookup.GetMessageResource(readCtx, message.MessageID, attachment)
			cancel()
			if err != nil || len(file.Data) == 0 {
				return nil, fmt.Errorf("Abee TODO source %s resource download failed", message.MessageID)
			}
			if total+int64(len(file.Data)) > maxAbeeDailyAttachmentBytes {
				return nil, fmt.Errorf("Abee TODO resources exceed byte limit")
			}
			total += int64(len(file.Data))
			file.Name = safeAbeeDailyAttachmentName(file.Name)
			if file.Name == "" {
				file.Name = safeAbeeDailyAttachmentName(attachment.Name)
			}
			if file.Name == "" {
				file.Name = "lark-attachment"
			}
			file.Name = fmt.Sprintf("%s_%d_%s", message.MessageID, ordinal, file.Name)
			digest := sha256.Sum256(file.Data)
			result = append(result, AbeeTodoResource{SourceMessageID: message.MessageID, SourceVersion: version, ResourceKey: attachment.Key, ResourceType: attachment.Type, SHA256: hex.EncodeToString(digest[:]), File: file})
		}
	}
	return result, nil
}

func abeeTodoHasExternalLink(body any) bool {
	switch value := body.(type) {
	case string:
		lower := strings.ToLower(value)
		if strings.Contains(lower, "feishu://") || strings.Contains(lower, "lark://") {
			return true
		}
		for _, raw := range abeeDailyURL.FindAllString(value, -1) {
			raw = strings.TrimRight(raw, ".,;:!?，。；：！？)]}")
			if !abeeTodoFormalObjectLink(raw) {
				return true
			}
		}
		return false
	case []any:
		for _, child := range value {
			if abeeTodoHasExternalLink(child) {
				return true
			}
		}
	case map[string]any:
		for key, child := range value {
			if strings.EqualFold(key, "href") || strings.EqualFold(key, "url") {
				if child != nil && child != "" && !abeeTodoFormalObjectLink(child) {
					return true
				}
			}
			if abeeTodoHasExternalLink(child) {
				return true
			}
		}
	}
	return false
}

func abeeTodoFormalObjectLink(value any) bool {
	raw, ok := value.(string)
	return ok && (isAbeeDailyObjectURL(raw) || isAbeeTodoTaskReferenceURL(raw))
}

// A native Task detail URL names an existing object; it is not a document whose
// contents were read. Exact group/campaign/identity and source-receipt checks
// still happen in Task context lookup and independent review before any update.
func isAbeeTodoTaskReferenceURL(raw string) bool {
	if at := strings.IndexAny(raw, "（）"); at >= 0 {
		raw = raw[:at] // Chinese prose delimiters are outside the reference URL.
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Path != "/client/todo/detail" || (u.Host != "applink.larksuite.com" && u.Host != "applink.feishu.cn") {
		return false
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q["guid"]) != 1 || len(q["suite_entity_num"]) > 1 {
		return false
	}
	for key := range q {
		if key != "guid" && key != "suite_entity_num" {
			return false
		}
	}
	id, err := uuid.Parse(q.Get("guid"))
	return err == nil && id.String() == strings.ToLower(q.Get("guid"))
}

// Parsing a valid attachment does not prove its siblings were parsed too.
func abeeTodoPostResourceInventory(body any) (int, bool) {
	count, unsupported := 0, false
	var walk func(any)
	walk = func(node any) {
		switch value := node.(type) {
		case []any:
			for _, child := range value {
				walk(child)
			}
		case map[string]any:
			if tag, _ := value["tag"].(string); tag != "" {
				switch tag {
				case "img", "media":
					count++
				case "a":
					// Visible links are references, not downloaded attachments.
					if href, ok := value["href"].(string); !ok || strings.TrimSpace(href) == "" {
						unsupported = true
					}
				case "file", "audio", "video":
					unsupported = true
				}
			}
			tag, _ := value["tag"].(string)
			if key, ok := value["image_key"]; ok && key != nil && key != "" && tag != "img" {
				unsupported = true
			}
			if key, ok := value["file_key"]; ok && key != nil && key != "" && tag != "media" {
				unsupported = true
			}
			for _, child := range value {
				walk(child)
			}
		}
	}
	walk(body)
	return count, unsupported
}

// RequireAbeeTodoResourceFreshness prevents an unchanged message wrapper from
// masking changed or now inaccessible bytes between download and submission.
func RequireAbeeTodoResourceFreshness(ctx context.Context, evidence AbeeTodoEvidence) error {
	if len(evidence.Resources) == 0 {
		return nil
	}
	if evidence.resourceLookup == nil {
		return fmt.Errorf("Abee TODO resource freshness reader is unavailable")
	}
	for _, resource := range evidence.Resources {
		readCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		file, err := evidence.resourceLookup.GetMessageResource(readCtx, resource.SourceMessageID, larkabee.LarkAttachment{Type: resource.ResourceType, Key: resource.ResourceKey})
		cancel()
		if err != nil || len(file.Data) == 0 {
			return fmt.Errorf("Abee TODO resource %s cannot be rechecked", resource.Handle)
		}
		digest := sha256.Sum256(file.Data)
		if hex.EncodeToString(digest[:]) != resource.SHA256 {
			return fmt.Errorf("Abee TODO resource %s changed after review", resource.Handle)
		}
	}
	return nil
}
