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

// BugNotificationPush Bug 通知推送模板。
// 创建、叮人等场景复用同一结构，由调用方填充差异化字段。
type BugNotificationPush struct {
	BugID         string // Bug ID，用于拼跳转 URL
	BugNo         string // Bug 编号（如 BUG-123）
	BugTitle      string // Bug 标题
	CreatorName   string // 创建者展示名
	AssigneeNames string // 经办人列表（已拼接，如"张三、李四"）
	StatusLabel   string // 状态中文（如"新建"）
	ActionLine    string // 操作说明（如"状态：新建 → 处理中"）
	Note          string // 附加说明（叮人场景用）
	SpaceID       string // 项目空间 ID，用于拼详情页 URL
	DMClient      OpenAPIMessenger
	DMTargets     []string // 预计算的 Lark open_id 列表
}

// SceneBugNotification Bug 通知场景，复用 RequirementLifecycle 的 Webhook 配置。
const SceneBugNotification = SceneRequirementLifecycle

const sendBugNotificationTimeout = 15 * time.Second

// SendBugNotificationAsync 异步发送 Bug 飞书通知（interactive 卡片 + DM 私信）。
// 与 SendCommentMentionAsync 采用相同的投递模式：larknotify 包内创建 Dispatcher，
// 确保 cli 和 openAPICli 正确注入。
func SendBugNotificationAsync(
	reqCtx context.Context,
	cfg *config.Config,
	push BugNotificationPush,
) {
	if cfg == nil {
		return
	}
	cli := NewFromConfig(cfg)

	hasWebhook := cli.IsWebhookEnabled() && cli.WebhookForScene(SceneBugNotification) != ""
	hasDM := push.DMClient != nil && push.DMClient.Ready() && len(push.DMTargets) > 0
	if !hasWebhook && !hasDM {
		logx.Infof("[larknotify] bug notification: no channel available (webhook=%v, dm=%v), skip", hasWebhook, hasDM)
		return
	}

	snap := *cfg
	dmClient := push.DMClient
	dmTargets := push.DMTargets

	go func(p BugNotificationPush, targets []string) {
		defer func() {
			if r := recover(); r != nil {
				logx.Errorf("[larknotify] bug notification push panic: %v", r)
			}
		}()

		workCtx, cancel := context.WithTimeout(context.Background(), sendBugNotificationTimeout)
		defer cancel()

		// 构建 interactive 卡片消息
		card := buildBugNotificationCard(&snap, p)
		cardJSON, err := json.Marshal(card)
		if err != nil {
			logx.Errorf("[larknotify] bug notification marshal card: %v", err)
			return
		}
		prepared := &PreparedMessage{
			MsgType: "interactive",
			Content: string(cardJSON),
		}

		// 通过 Dispatcher 并发投递 Webhook + DM
		c := NewFromConfig(&snap)
		dispatcher := &Dispatcher{cli: c, openAPICli: dmClient}
		dispatcher.Dispatch(workCtx, prepared, SceneBugNotification, targets)
	}(push, dmTargets)
}

// buildBugNotificationCard 构建 Bug 通知 interactive 卡片消息。
// 与现有 buildCreatedCard / buildRemindCard 内容一致，改为由 larknotify 包内部管理。
func buildBugNotificationCard(cfg *config.Config, p BugNotificationPush) map[string]interface{} {
	return buildWorkItemNotificationCard(workItemNotificationCard{Kind: "Bug", Number: p.BugNo, Title: p.BugTitle, CreatorName: p.CreatorName, AssigneeNames: p.AssigneeNames, StatusLabel: p.StatusLabel, ActionLine: p.ActionLine, Note: p.Note, DefaultNote: "请及时处理该 Bug", Heading: "🐛 Bug 通知", ButtonLabel: "查看 Bug"}, buildBugDetailURL(cfg, p.BugID, p.SpaceID))
}

// Both work-item notifications use the original Codrive card layout.
type workItemNotificationCard struct {
	Kind, Number, Title, CreatorName, AssigneeNames, StatusLabel, ActionLine, Note, DefaultNote, Heading, ButtonLabel string
}

func buildWorkItemNotificationCard(p workItemNotificationCard, detailURL string) map[string]interface{} {
	var elements []interface{}

	// 主题区
	var themeText string
	if detailURL != "" && p.Title != "" {
		themeText = fmt.Sprintf("**%s #%s**\n[%s](%s)", p.Kind, p.Number, p.Title, detailURL)
	} else if p.Title != "" {
		themeText = fmt.Sprintf("**%s #%s**\n%s", p.Kind, p.Number, p.Title)
	} else {
		themeText = fmt.Sprintf("**%s #%s**", p.Kind, p.Number)
	}
	elements = append(elements, map[string]interface{}{
		"tag": "div",
		"text": map[string]interface{}{
			"tag":     "lark_md",
			"content": themeText,
		},
	})

	// 创建者
	if p.CreatorName != "" {
		elements = append(elements, map[string]interface{}{
			"tag": "div",
			"text": map[string]interface{}{
				"tag":     "lark_md",
				"content": "**创建者:** " + p.CreatorName,
			},
		})
	}

	// 状态
	if p.StatusLabel != "" {
		elements = append(elements, map[string]interface{}{
			"tag": "div",
			"text": map[string]interface{}{
				"tag":     "lark_md",
				"content": "**当前状态:** " + p.StatusLabel,
			},
		})
	}

	// 经办人
	if p.AssigneeNames != "" {
		elements = append(elements, map[string]interface{}{
			"tag": "div",
			"text": map[string]interface{}{
				"tag":     "lark_md",
				"content": "**经办人:** " + p.AssigneeNames,
			},
		})
	}

	// 操作说明（状态变更等）
	if p.ActionLine != "" {
		elements = append(elements, map[string]interface{}{
			"tag": "div",
			"text": map[string]interface{}{
				"tag":     "lark_md",
				"content": "**操作：** " + p.ActionLine,
			},
		})
	}

	// 附加说明（叮人场景）
	if p.Note != "" {
		elements = append(elements, map[string]interface{}{
			"tag": "div",
			"text": map[string]interface{}{
				"tag":     "lark_md",
				"content": p.Note,
			},
		})
	} else {
		elements = append(elements, map[string]interface{}{
			"tag": "div",
			"text": map[string]interface{}{
				"tag":     "lark_md",
				"content": p.DefaultNote,
			},
		})
	}

	// 按钮
	if detailURL != "" {
		elements = append(elements, map[string]interface{}{
			"tag": "action",
			"actions": []interface{}{
				map[string]interface{}{
					"tag": "button",
					"text": map[string]interface{}{
						"tag":     "plain_text",
						"content": p.ButtonLabel,
					},
					"url":  detailURL,
					"type": "primary",
				},
			},
		})
	}

	return map[string]interface{}{
		"config": map[string]interface{}{
			"wide_screen_mode": false,
		},
		"header": map[string]interface{}{
			"title": map[string]interface{}{
				"tag":     "plain_text",
				"content": p.Heading,
			},
			"template": "blue",
		},
		"elements": elements,
	}
}

// buildBugDetailURL 拼 Bug 详情页 URL。
// spaceID 非空时带上 ?spaceId 参数；spaceID 为空时仅返回路径，保证通知卡片始终渲染「查看 Bug」按钮。
func buildBugDetailURL(cfg *config.Config, bugID, spaceID string) string {
	if cfg == nil || bugID == "" {
		return ""
	}
	base := strings.TrimSuffix(cfg.LarkNotify.BoardBaseURL, "/")
	if base == "" {
		return ""
	}
	if spaceID == "" {
		return fmt.Sprintf("%s/project-space/bugs/%s", base, bugID)
	}
	return fmt.Sprintf("%s/project-space/bugs/%s?spaceId=%s", base, bugID, spaceID)
}

// ExtractUserLarkOpenIDs 批量将 DB UUID 列表转换为 Lark open_id 列表。
// 内部调用 ExtractUserLarkOpenID，查库失败时静默跳过该用户。
func ExtractUserLarkOpenIDs(
	ctx context.Context,
	userIDs []string,
	usersModel model.UsersModel,
) []string {
	if usersModel == nil || len(userIDs) == 0 {
		return nil
	}

	var dbIDs []string
	for _, id := range userIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			dbIDs = append(dbIDs, id)
		}
	}
	if len(dbIDs) == 0 {
		return nil
	}

	rows, err := usersModel.FindByIDs(ctx, dbIDs)
	if err != nil {
		logx.Errorf("[larknotify] ExtractUserLarkOpenIDs FindByIDs failed: %v", err)
		return nil
	}

	seen := make(map[string]bool)
	var targets []string
	for _, row := range rows {
		if row == nil {
			continue
		}
		larkID := ExtractUserLarkOpenID(row)
		if larkID == "" {
			logx.Infof("[larknotify] ExtractUserLarkOpenIDs user=%q has no lark ID, skip", row.Id)
			continue
		}
		if !seen[larkID] {
			seen[larkID] = true
			targets = append(targets, larkID)
		}
	}
	return targets
}
