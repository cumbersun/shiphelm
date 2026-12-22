package larknotify

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
)

// CommentMentionPush 评论 @提及 飞书推送模版。
// 来源：需求【7期】增加评论/备注，可以@对应同学 (V2)
// Spec：docs/specs/FUNC-c0m7-comment-mention.spec.md
type CommentMentionPush struct {
	EntityID         string    // 实体 ID（需求/Bug 等），用于拼跳转 URL
	EntityURL        string    // 实体详情页完整 URL（如传入则优先使用）
	EntityNo         string    // 实体编号（如 REQ-123、BUG-001）
	EntityTitle      string    // 实体标题
	CommentID        string    // 评论/回复 ID（动态条目 ID）
	ItemType         string    // comment | topic | reply
	ParentItemType   string    // 回复线程根类型（comment/topic）
	ParentItemID     string    // 回复线程根 ID
	CommenterUserID  string    // 评论者用户 ID
	CommenterName    string    // 评论者展示名
	Content          string    // 评论内容（推送时截取前 200 字）
	CommentTime      time.Time // 评论时间
	MentionedUserIDs []string  // 被@的用户 ID（推送目标）
}

const commentContentPreviewMaxLen = 500

// SceneCommentMention 评论 @提及 通知场景（复用 RequirementLifecycle 的 Webhook 配置）。
const SceneCommentMention = SceneRequirementLifecycle

// buildCommentMentionCard 构建评论 @提及 interactive 卡片消息，与节点推送卡片风格一致。
func buildCommentMentionCard(cfg *config.Config, p CommentMentionPush) map[string]interface{} {
	// 格式化评论时间
	gmt8 := time.FixedZone("GMT+8", 8*3600)
	commentTime := p.CommentTime
	if commentTime.IsZero() {
		commentTime = time.Now()
	}
	timeStr := commentTime.In(gmt8).Format("2006-01-02 15:04:05 (GMT+8)")

	detailURL := p.EntityURL
	if detailURL == "" && cfg != nil {
		detailURL = RequirementBoardURL(cfg, p.EntityID)
	}
	if detailURL != "" && strings.TrimSpace(p.CommentID) != "" {
		itemType := strings.TrimSpace(p.ItemType)
		if itemType == "" {
			itemType = "comment"
		}
		detailURL = AppendActivityItemAnchor(detailURL, ActivityItemAnchor{
			ItemType:       itemType,
			ItemID:         p.CommentID,
			ParentItemType: p.ParentItemType,
			ParentItemID:   p.ParentItemID,
		})
	}

	elements := []json.RawMessage{}

	// 1. note 灰字：Gate-RDJ · #编号
	businessLine := "Gate-RDJ"
	if p.EntityNo != "" {
		businessLine += " · #" + p.EntityNo
	}
	elements = append(elements, mustJSON(map[string]interface{}{
		"tag": "note",
		"elements": []interface{}{
			map[string]interface{}{
				"tag":     "plain_text",
				"content": businessLine,
			},
		},
	}))

	// 2. 主题区：[需求标题](url) 有新评论提及你
	var themeText string
	if detailURL != "" && p.EntityTitle != "" {
		themeText = fmt.Sprintf("[%s](%s) 有新评论提及你", p.EntityTitle, detailURL)
	} else if p.EntityTitle != "" {
		themeText = p.EntityTitle + " 有新评论提及你"
	} else {
		themeText = "有新评论提及你"
	}
	elements = append(elements, mustJSON(map[string]interface{}{
		"tag": "div",
		"text": map[string]interface{}{
			"content": themeText,
			"tag":     "lark_md",
		},
	}))

	// 3. 评论人
	elements = append(elements, mustJSON(map[string]interface{}{
		"tag": "div",
		"text": map[string]interface{}{
			"content": "**评论人:** " + p.CommenterName,
			"tag":     "lark_md",
		},
	}))

	// 4. 评论时间
	elements = append(elements, mustJSON(map[string]interface{}{
		"tag": "div",
		"text": map[string]interface{}{
			"content": "**评论时间:** " + timeStr,
			"tag":     "lark_md",
		},
	}))

	// 5. 分隔线
	elements = append(elements, mustJSON(map[string]interface{}{
		"tag": "hr",
	}))

	contentElements := buildCommentContentElements(p.Content, commentContentPreviewMaxLen)
	elements = append(elements, contentElements...)

	// 7. 分隔线
	elements = append(elements, mustJSON(map[string]interface{}{
		"tag": "hr",
	}))

	// 8. 底部提示
	elements = append(elements, mustJSON(map[string]interface{}{
		"tag": "div",
		"text": map[string]interface{}{
			"content": "你被提及了，请及时查看并回复～",
			"tag":     "lark_md",
		},
	}))

	// 9. 按钮
	if detailURL != "" {
		elements = append(elements, mustJSON(map[string]interface{}{
			"tag": "action",
			"actions": []json.RawMessage{
				mustJSON(map[string]interface{}{
					"tag": "button",
					"text": map[string]interface{}{
						"content": "查看评论",
						"tag":     "plain_text",
					},
					"type": "primary",
					"url":  detailURL,
				}),
			},
		}))
	}

	card := map[string]interface{}{
		"config": map[string]interface{}{
			"wide_screen_mode": false,
		},
		"header": map[string]interface{}{
			"title": map[string]interface{}{
				"content": "💬 评论提及通知",
				"tag":     "plain_text",
			},
			"template": "green",
		},
		"elements": elements,
	}

	if detailURL != "" {
		card["card_link"] = map[string]interface{}{
			"url": detailURL,
		}
	}

	return card
}
