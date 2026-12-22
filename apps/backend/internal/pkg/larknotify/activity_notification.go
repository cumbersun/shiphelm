package larknotify

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"

	"github.com/zeromicro/go-zero/core/logx"
)

const (
	// SceneReplyNotification and SceneTopicResolved reuse the existing lifecycle webhook.
	SceneReplyNotification = SceneRequirementLifecycle
	SceneTopicResolved     = SceneRequirementLifecycle
)

// ReplyNotificationPush describes a reply made to a comment, topic, or system event.
type ReplyNotificationPush struct {
	EntityID        string
	EntityURL       string
	EntityNo        string
	EntityTitle     string
	ParentItemType  string
	ParentItemID    string
	ReplyID         string
	ReplierName     string
	Content         string
	ReplyTime       time.Time
	RecipientUserID string
}

// TopicResolvedPush describes an open topic being resolved.
type TopicResolvedPush struct {
	EntityID        string
	EntityURL       string
	EntityNo        string
	EntityTitle     string
	TopicTitle      string
	ResolverName    string
	ResolvedTime    time.Time
	RecipientUserID string
}

// ResolveSingleUserDMTarget resolves a notification recipient before the
// asynchronous send begins. It deliberately shares the canonical
// ExtractUserLarkOpenID fallback chain with other Lark notifications.
func ResolveSingleUserDMTarget(ctx context.Context, userID string, usersModel model.UsersModel) []string {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil
	}
	if strings.HasPrefix(userID, "ou_") || strings.HasPrefix(userID, "on_") {
		return []string{userID}
	}
	if usersModel == nil {
		return nil
	}
	users, err := usersModel.FindByIDs(ctx, []string{userID})
	if err != nil {
		logx.Errorf("[larknotify] resolve DM recipient user=%s: %v", userID, err)
		return nil
	}
	for _, user := range users {
		if user != nil && strings.TrimSpace(user.Id) == userID {
			if target := ExtractUserLarkOpenID(user); target != "" {
				return []string{target}
			}
		}
	}
	return nil
}

// SendReplyNotificationAsync sends an interactive reply notification through
// Dispatcher. dmTargets must be resolved synchronously by the caller.
func SendReplyNotificationAsync(cfg *config.Config, push ReplyNotificationPush, dmClient OpenAPIMessenger, dmTargets []string) {
	sendActivityNotificationAsync(cfg, SceneReplyNotification, buildReplyNotificationCard, push, dmClient, dmTargets)
}

// SendTopicResolvedAsync sends an interactive topic-resolution notification
// through Dispatcher. dmTargets must be resolved synchronously by the caller.
func SendTopicResolvedAsync(cfg *config.Config, push TopicResolvedPush, dmClient OpenAPIMessenger, dmTargets []string) {
	sendActivityNotificationAsync(cfg, SceneTopicResolved, buildTopicResolvedCard, push, dmClient, dmTargets)
}

func sendActivityNotificationAsync[T any](cfg *config.Config, scene string, buildCard func(*config.Config, T) map[string]interface{}, push T, dmClient OpenAPIMessenger, dmTargets []string) {
	if cfg == nil {
		return
	}
	cli := NewFromConfig(cfg)
	hasWebhook := cli.IsWebhookEnabled() && cli.WebhookForScene(scene) != ""
	hasDM := cli.IsDMEnabled() && dmClient != nil && dmClient.Ready() && len(dmTargets) > 0
	if !hasWebhook && !hasDM {
		return
	}
	snapshot := *cfg
	targets := append([]string(nil), dmTargets...)
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				logx.Errorf("[larknotify] activity notification panic: %v", recovered)
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), sendCommentAsyncTimeout)
		defer cancel()
		card, err := json.Marshal(buildCard(&snapshot, push))
		if err != nil {
			logx.Errorf("[larknotify] marshal activity notification card: %v", err)
			return
		}
		(&Dispatcher{cli: NewFromConfig(&snapshot), openAPICli: dmClient}).Dispatch(ctx, &PreparedMessage{
			MsgType: "interactive",
			Content: string(card),
		}, scene, targets)
	}()
}

func buildReplyNotificationCard(cfg *config.Config, push ReplyNotificationPush) map[string]interface{} {
	parent := map[string]string{"comment": "评论", "topic": "话题", "system_event": "系统变更"}[strings.TrimSpace(push.ParentItemType)]
	if parent == "" {
		parent = "动态"
	}
	entityURL := strings.TrimSpace(push.EntityURL)
	if entityURL != "" && strings.TrimSpace(push.ReplyID) != "" {
		entityURL = AppendActivityItemAnchor(entityURL, ActivityItemAnchor{
			ItemType:       "reply",
			ItemID:         push.ReplyID,
			ParentItemType: push.ParentItemType,
			ParentItemID:   push.ParentItemID,
		})
	}
	return buildActivityNotificationCard(cfg, "💬 评论回复通知", "green", push.EntityID, entityURL, push.EntityNo, push.EntityTitle, []string{
		fmt.Sprintf("💬 %s 回复了你的%s", firstActivityText(push.ReplierName, "协作者"), parent),
		"📝 内容：" + activityPreview(push.Content),
		"🕐 时间：" + activityNotificationTime(push.ReplyTime),
	})
}

func buildTopicResolvedCard(cfg *config.Config, push TopicResolvedPush) map[string]interface{} {
	return buildActivityNotificationCard(cfg, "✅ 话题已解决", "green", push.EntityID, push.EntityURL, push.EntityNo, push.EntityTitle, []string{
		"💬 话题：" + firstActivityText(push.TopicTitle, "（未命名话题）"),
		"👤 解决人：" + firstActivityText(push.ResolverName, "协作者"),
		"🕐 时间：" + activityNotificationTime(push.ResolvedTime),
	})
}

func buildActivityNotificationCard(cfg *config.Config, header, template, entityID, entityURL, entityNo, entityTitle string, lines []string) map[string]interface{} {
	detailURL := strings.TrimSpace(entityURL)
	if detailURL == "" && cfg != nil {
		detailURL = RequirementBoardURL(cfg, entityID)
	}
	objectText := "📌 对象：" + firstActivityText(entityTitle, "当前对象")
	if strings.TrimSpace(entityNo) != "" {
		objectText += "（#" + strings.TrimSpace(entityNo) + "）"
	}
	elements := make([]json.RawMessage, 0, len(lines)+3)
	elements = append(elements, mustJSON(map[string]interface{}{"tag": "div", "text": map[string]string{"tag": "lark_md", "content": objectText}}))
	for _, line := range lines {
		elements = append(elements, mustJSON(map[string]interface{}{"tag": "div", "text": map[string]string{"tag": "lark_md", "content": line}}))
	}
	if detailURL != "" {
		elements = append(elements, mustJSON(map[string]interface{}{"tag": "action", "actions": []interface{}{map[string]interface{}{"tag": "button", "type": "primary", "text": map[string]string{"tag": "plain_text", "content": "查看详情"}, "url": detailURL}}}))
	}
	card := map[string]interface{}{
		"config":   map[string]bool{"wide_screen_mode": false},
		"header":   map[string]interface{}{"title": map[string]string{"tag": "plain_text", "content": header}, "template": template},
		"elements": elements,
	}
	if detailURL != "" {
		card["card_link"] = map[string]string{"url": detailURL}
	}
	return card
}

func activityNotificationTime(value time.Time) string {
	if value.IsZero() {
		value = time.Now()
	}
	return value.In(time.FixedZone("GMT+8", 8*3600)).Format("2006-01-02 15:04:05 (GMT+8)")
}

func activityPreview(value string) string {
	return activityMarkdownPreview(value, commentContentPreviewMaxLen)
}

func firstActivityText(value, fallback string) string {
	if value = strings.TrimSpace(value); value != "" {
		return value
	}
	return fallback
}
