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

// SendRequirementStatusInteractiveCard 发送需求状态更新的 interactive 卡片消息（100% 还原截图样式）
func SendRequirementStatusInteractiveCard(
	reqCtx context.Context,
	cfg *config.Config,
	requirementID, requirementNo, requirementTitle string,
	nodeName, prevStatus, newStatus string,
	operatorUserID, operatorUsername, assigneeUserID, assigneeUsername string,
	updateTime time.Time,
	followerUserIDs []string,
	detailURL string,
	usersModel model.UsersModel,
) {
	if cfg == nil {
		return
	}
	cli := NewFromConfig(cfg)
	if !cli.IsWebhookEnabled() || cli.WebhookForScene(SceneRequirementLifecycle) == "" {
		return
	}

	// 构建卡片（使用默认标题；Webhook 场景，forDM=false）
	card := buildRequirementStatusCard(
		requirementNo, requirementTitle, nodeName, prevStatus, newStatus,
		operatorUserID, operatorUsername, assigneeUserID, assigneeUsername,
		updateTime, followerUserIDs, detailURL, "", false,
	)

	// 异步发送
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logx.Errorf("[larknotify] requirement status interactive card panic: %v", r)
			}
		}()
		workCtx, cancel := context.WithTimeout(context.Background(), sendLifecycleAsyncTimeout)
		defer cancel()

		// 输出卡片 JSON 用于调试
		if cardJSON, err := json.Marshal(card); err == nil {
			logx.Infof("[larknotify] requirement status card JSON: %s", string(cardJSON))
		} else {
			logx.Errorf("[larknotify] marshal card JSON failed: %v", err)
		}

		if err := cli.SendInteractiveCardMap(workCtx, SceneRequirementLifecycle, card); err != nil {
			logx.Errorf("[larknotify] requirement status interactive card failed: %v", err)
		}
	}()
}

// buildRequirementStatusCard 构建需求状态卡片（100% 还原截图）
func buildRequirementStatusCard(
	requirementNo, requirementTitle, nodeName, prevStatus, newStatus string,
	operatorUserID, operatorUsername, assigneeUserID, assigneeUsername string,
	updateTime time.Time,
	followerUserIDs []string,
	detailURL string,
	cardTitle string,
	forDM bool, // forDM=true 时用纯文本 @username 替代 <at> 标签（DM API 不认 DB UUID）
) map[string]interface{} {

	// 格式化更新时间
	gmt8 := time.FixedZone("GMT+8", 8*3600)
	localTime := updateTime.In(gmt8)
	timeStr := localTime.Format("2006-01-02 15:04:05 (GMT+8)")

	// 构建元素数组（使用 json.RawMessage 确保正确序列化）
	elements := []json.RawMessage{}

	// 1. 次要文本区：Gate-RDJ · 需求 · #REQ-20260429-57a877（使用 note 组件实现灰化）
	businessLine := "Gate-RDJ · 需求 · #" + requirementNo
	elements = append(elements, mustJSON(map[string]interface{}{
		"tag": "note",
		"elements": []interface{}{
			map[string]interface{}{
				"tag":     "plain_text",
				"content": businessLine,
			},
		},
	}))

	// 2. 高亮主题区：【需求标题】以下节点状态变更（带链接）
	var themeText string
	if detailURL != "" {
		// 使用 Markdown 链接语法
		themeText = fmt.Sprintf("[%s](%s) 以下节点状态变更", requirementTitle, detailURL)
	} else {
		themeText = requirementTitle + " 以下节点状态变更"
	}
	elements = append(elements, mustJSON(map[string]interface{}{
		"tag": "div",
		"text": map[string]interface{}{
			"content": themeText,
			"tag":     "lark_md",
		},
	}))

	// 3. 字段详情区
	// 操作人（@提及）
	operatorAt := ""
	if forDM {
		// DM API 不认 DB UUID，使用纯文本 @username
		if operatorUsername != "" {
			operatorAt = "@" + operatorUsername
		}
	} else if operatorUserID != "" {
		// Webhook 自定义机器人使用 open_id/DB UUID
		operatorAt = fmt.Sprintf("<at id=\"%s\">%s</at>", operatorUserID, operatorUsername)
	} else if operatorUsername != "" {
		operatorAt = "@" + operatorUsername
	}
	elements = append(elements, mustJSON(map[string]interface{}{
		"tag": "div",
		"text": map[string]interface{}{
			"content": "**操作人:** " + operatorAt,
			"tag":     "lark_md",
		},
	}))

	// 节点名称
	elements = append(elements, mustJSON(map[string]interface{}{
		"tag": "div",
		"text": map[string]interface{}{
			"content": "**节点名称:** " + nodeName,
			"tag":     "lark_md",
		},
	}))

	// 状态流转
	statusFlow := fmt.Sprintf("%s 👉 %s", prevStatus, newStatus)
	elements = append(elements, mustJSON(map[string]interface{}{
		"tag": "div",
		"text": map[string]interface{}{
			"content": "**状态:** " + statusFlow,
			"tag":     "lark_md",
		},
	}))

	// 当前负责人（@提及）
	assigneeText := "未设置"
	if forDM {
		if assigneeUsername != "" {
			assigneeText = "@" + assigneeUsername
		}
	} else if assigneeUserID != "" && assigneeUsername != "" {
		assigneeText = fmt.Sprintf("<at id=\"%s\">%s</at>", assigneeUserID, assigneeUsername)
	} else if assigneeUsername != "" {
		assigneeText = "@" + assigneeUsername
	}
	elements = append(elements, mustJSON(map[string]interface{}{
		"tag": "div",
		"text": map[string]interface{}{
			"content": "**当前负责人:** " + assigneeText,
			"tag":     "lark_md",
		},
	}))

	// 更新人（@提及）
	updaterAt := ""
	if forDM {
		if operatorUsername != "" {
			updaterAt = "@" + operatorUsername
		}
	} else if operatorUserID != "" {
		updaterAt = fmt.Sprintf("<at id=\"%s\">%s</at>", operatorUserID, operatorUsername)
	} else if operatorUsername != "" {
		updaterAt = "@" + operatorUsername
	}
	elements = append(elements, mustJSON(map[string]interface{}{
		"tag": "div",
		"text": map[string]interface{}{
			"content": "**更新人:** " + updaterAt,
			"tag":     "lark_md",
		},
	}))

	// 更新时间
	elements = append(elements, mustJSON(map[string]interface{}{
		"tag": "div",
		"text": map[string]interface{}{
			"content": "**更新时间:** " + timeStr,
			"tag":     "lark_md",
		},
	}))

	// 关注人（多个@）
	followersText := "未设置"
	if len(followerUserIDs) > 0 {
		var ats []string
		for _, followerStr := range followerUserIDs {
			// 解析格式：open_id:username 或直接 open_id
			openID := followerStr
			displayName := "用户"

			if parts := strings.SplitN(followerStr, ":", 2); len(parts) == 2 {
				openID = parts[0]
				displayName = parts[1]
			} else if len(followerStr) > 8 {
				// 兼容旧格式：直接使用 open_id，用户名用后 8 位
				displayName = "用户" + followerStr[len(followerStr)-8:]
			}

			if forDM {
				// DM API 不认 DB UUID，使用纯文本 @username
				ats = append(ats, "@"+displayName)
			} else {
				ats = append(ats, fmt.Sprintf("<at id=\"%s\">%s</at>", openID, displayName))
			}
		}
		followersText = strings.Join(ats, " ")
	}
	elements = append(elements, mustJSON(map[string]interface{}{
		"tag": "div",
		"text": map[string]interface{}{
			"content": "**关注人:** " + followersText,
			"tag":     "lark_md",
		},
	}))

	// 4. 分隔线
	elements = append(elements, mustJSON(map[string]interface{}{
		"tag": "hr",
	}))

	// 5. 底部文案
	elements = append(elements, mustJSON(map[string]interface{}{
		"tag": "div",
		"text": map[string]interface{}{
			"content": "当前需求更新至最新状态，请及时关注，有问题请及时沟通～",
			"tag":     "lark_md",
		},
	}))

	// 6. 底部按钮：查看详情（使用 primary 主题色）
	if detailURL != "" {
		elements = append(elements, mustJSON(map[string]interface{}{
			"tag": "action",
			"actions": []json.RawMessage{
				mustJSON(map[string]interface{}{
					"tag":  "button",
					"text": map[string]interface{}{
						"content": "查看详情",
						"tag":     "plain_text",
					},
					"type": "primary",
					"url":  detailURL,
				}),
			},
		}))
	}

	// 使用传入的卡片标题，如果没有则使用默认值
	if cardTitle == "" {
		cardTitle = "🔄 需求当前状态更新通知"
	}
	
	// 构建完整卡片
	card := map[string]interface{}{
		"config": map[string]interface{}{
			"wide_screen_mode": false,
		},
		"header": map[string]interface{}{
			"title": map[string]interface{}{
				"content": cardTitle,
				"tag":     "plain_text",
			},
			"template": "blue",
		},
		"elements": elements,
	}

	// 如果有详情链接，添加 card_link
	if detailURL != "" {
		card["card_link"] = map[string]interface{}{
			"url": detailURL,
		}
	}

	return card
}

// buildRequirementStatusCardFromPush 基于 LifecyclePush 构建需求状态卡片（用于 SendLifecyclePushAsync）。
// forDM=true 时使用纯文本 @username 替代 <at> 标签（DM API 不认 DB UUID）。
func buildRequirementStatusCardFromPush(cfg *config.Config, p LifecyclePush, requirementID string, forDM bool) map[string]interface{} {
	// 解析更新时间
	var updateTime time.Time
	if p.UpdateTime != "" {
		// 尝试解析时间：2006-01-02 15:04:05 (GMT+8)
		gmt8 := time.FixedZone("GMT+8", 8*3600)
		if t, err := time.ParseInLocation("2006-01-02 15:04:05 (GMT+8)", p.UpdateTime, gmt8); err == nil {
			updateTime = t
		} else {
			// 如果解析失败，使用当前时间
			updateTime = time.Now()
		}
	} else {
		updateTime = time.Now()
	}

	// 构建详情链接
	detailURL := ""
	if cfg != nil {
		detailURL = RequirementBoardURL(cfg, requirementID)
	}

	// 调用已有的卡片构建方法
	return buildRequirementStatusCard(
		p.RequirementNo,
		p.RequirementTitle,
		p.NodeName,
		p.PrevStatus,
		p.NewStatus,
		p.OperatorUserID,
		p.OperatorUsername,
		p.AssigneeUserID,
		p.AssigneeDisplay,
		updateTime,
		p.FollowerUserIDs,
		detailURL,
		p.CardTitle,
		forDM,
	)
}
