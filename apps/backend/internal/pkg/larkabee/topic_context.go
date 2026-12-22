package larkabee

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
)

// TopicHistory reuses the same complete, cursor-checked reader as the daily
// collector. Reading a chat window is deliberately not part of this interface.
type TopicHistory interface {
	GetMessageContents(context.Context, string) ([]larkopenapi.ChatMessage, error)
	ListThreadMessages(context.Context, string) ([]larkopenapi.ChatMessage, error)
}

type TopicContext struct {
	ThreadID string `json:"thread_id"`
	RootID   string `json:"root_id"`
	Complete bool   `json:"complete"`
	// Omitted 是因撤回原帖、单条异常或超出预算而未放入的消息数；>0 时 Complete 为 false。
	Omitted  int            `json:"omitted_count,omitempty"`
	Messages []TopicMessage `json:"messages"`
}

type TopicMessage struct {
	MessageID  string `json:"message_id"`
	SenderID   string `json:"sender_id"`
	SenderType string `json:"sender_type"`
	CreatedAt  string `json:"created_at"`
	Text       string `json:"text"`
}

type topicFiles struct {
	messageID   string
	attachments []LarkAttachment
}

const maxTopicContextBytes = 64 << 10
const topicUnavailableReply = "暂时未能完整读取当前话题，本次没有根据不完整内容创建需求或 Bug。请稍后在该话题内再次 @Abee，或引用需要处理的具体消息。"

func (w *Worker) WithTopicHistory(history TopicHistory) *Worker { w.topicHistory = history; return w }

func messageTopic(message *channeltypes.NormalizedMessage) (*larkim.EventMessage, bool) {
	if message == nil || message.ChatType != "group" || !message.MentionedBot {
		return nil, false
	}
	event, ok := message.RawEvent.(*larkim.P2MessageReceiveV1)
	if !ok || event == nil || event.Event == nil || event.Event.Message == nil {
		return nil, false
	}
	raw := event.Event.Message
	return raw, strings.TrimSpace(valueOrEmpty(raw.ThreadId)) != ""
}

// topicContext is only called for a real, explicitly mentioned agent event.
// The complete topic is a source document, never a new author/delegation scope.
// 读取失败（接口故障）或原帖属于别的群时整轮放弃；原帖撤回/读不到、单条消息异常、
// 超出预算这些会一直存在的问题只降级为不完整话题（Complete=false、记 Omitted），
// 否则这个话题此后每次 @Abee 都会失败且永远好不了。
func (w *Worker) topicContext(ctx context.Context, message *channeltypes.NormalizedMessage) (*TopicContext, []topicFiles, error) {
	raw, ok := messageTopic(message)
	if !ok {
		return nil, nil, nil
	}
	if w.topicHistory == nil || valueOrEmpty(raw.ChatId) != message.ChatID || valueOrEmpty(raw.MessageId) != message.MessageID {
		return nil, nil, errors.New("topic source unavailable")
	}
	created, err := strconv.ParseInt(valueOrEmpty(raw.CreateTime), 10, 64)
	if err != nil || created <= 0 {
		return nil, nil, errors.New("topic source time unavailable")
	}
	thread := strings.TrimSpace(valueOrEmpty(raw.ThreadId))
	root := strings.TrimSpace(valueOrEmpty(raw.RootId))
	if root == "" {
		root = message.MessageID
	}
	readCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	roots, err := w.topicHistory.GetMessageContents(readCtx, root)
	if err != nil {
		return nil, nil, err
	}
	var rootMessage *larkopenapi.ChatMessage
	for i := range roots {
		if roots[i].MessageID == root {
			rootMessage = &roots[i]
			break
		}
	}
	if rootMessage != nil && (rootMessage.ChatID != message.ChatID || (rootMessage.ThreadID != "" && rootMessage.ThreadID != thread)) {
		return nil, nil, errors.New("topic root mismatch")
	}
	omitted := 0
	replies, err := w.topicHistory.ListThreadMessages(readCtx, thread)
	if err != nil {
		return nil, nil, err
	}
	items := replies
	if rootMessage == nil || rootMessage.Deleted {
		omitted++
	} else {
		items = append([]larkopenapi.ChatMessage{*rootMessage}, replies...)
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, _ := strconv.ParseInt(items[i].CreateTime, 10, 64)
		b, _ := strconv.ParseInt(items[j].CreateTime, 10, 64)
		return a < b
	})
	topic := &TopicContext{ThreadID: thread, RootID: root, Complete: true, Messages: []TopicMessage{}}
	seen := map[string]bool{}
	var files []topicFiles
	for _, item := range items {
		if item.ChatID != message.ChatID || (item.ThreadID != "" && item.ThreadID != thread) || (item.RootID != "" && item.RootID != root) || (item.MessageID != root && item.ThreadID != thread && item.RootID != root) || item.MessageID == "" {
			omitted++ // 不属于本话题或缺 ID 的条目不进入资料，也不让整个话题失效
			continue
		}
		if seen[item.MessageID] {
			continue
		}
		seen[item.MessageID] = true
		if item.Deleted || item.MessageID == message.MessageID {
			continue
		}
		at, err := strconv.ParseInt(item.CreateTime, 10, 64)
		if err != nil || at <= 0 {
			omitted++
			continue
		}
		if at > created {
			continue
		}
		text, attachments := quotedContent(item.MsgType, item.Body.Content)
		topic.Messages = append(topic.Messages, TopicMessage{MessageID: item.MessageID, SenderID: item.Sender.ID, SenderType: item.Sender.SenderType, CreatedAt: time.UnixMilli(at).UTC().Format(time.RFC3339Nano), Text: text})
		if len(attachments) > 0 {
			files = append(files, topicFiles{messageID: item.MessageID, attachments: attachments})
		}
	}
	// 超出预算时从最早的消息开始丢，保留离提问最近的内容；Abee 自己的长回答会让话题越聊越大，
	// 整个话题直接失效会让之后每次 @Abee 都失败。
	for {
		encoded, err := json.Marshal(topic)
		if err != nil {
			return nil, nil, errors.New("topic snapshot cannot be encoded")
		}
		if len(encoded) <= maxTopicContextBytes || len(topic.Messages) == 0 {
			break
		}
		dropped := topic.Messages[0].MessageID
		topic.Messages = topic.Messages[1:]
		omitted++
		kept := files[:0]
		for _, f := range files {
			if f.messageID != dropped {
				kept = append(kept, f)
			}
		}
		files = kept
	}
	if omitted > 0 {
		topic.Complete, topic.Omitted = false, omitted
	}
	return topic, files, nil
}

func (w *Worker) downloadTopicAttachments(ctx context.Context, groups []topicFiles, existing int, alreadyRead map[string]bool) ([]UploadFile, int, []string) {
	var files []UploadFile
	failed := 0
	var issues []string
	for _, group := range groups {
		if alreadyRead[group.messageID] {
			continue
		}
		attachments := group.attachments
		remaining := maxAttachmentsPerMessage - existing - len(files)
		if remaining < 0 {
			remaining = 0
		}
		if len(attachments) > remaining {
			failed += len(attachments) - remaining
			issues = append(issues, "本轮话题附件超过可处理数量，未读取的附件不能作为结论或创建依据")
			attachments = attachments[:remaining]
		}
		more, n, reasons := w.downloadAttachments(ctx, group.messageID, attachments)
		files = append(files, more...)
		failed += n
		issues = append(issues, reasons...)
	}
	return files, failed, issues
}
