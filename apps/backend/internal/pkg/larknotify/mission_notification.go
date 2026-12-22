package larknotify

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"

	"github.com/zeromicro/go-zero/core/logx"
)

// MissionNotificationPush 临时任务飞书卡片。创建、加人、加关注者复用同一结构。
type MissionNotificationPush struct {
	MissionID     string
	MissionNo     string
	MissionTitle  string
	CreatorName   string
	AssigneeNames string
	StatusLabel   string
	ActionLine    string
	SpaceID       string
	DMClient      OpenAPIMessenger
	DMTargets     []string
}

const sendMissionNotificationTimeout = 15 * time.Second

// SendMissionNotificationAsync 异步发送临时任务飞书通知。通道与 Bug/需求共用 RequirementLifecycle webhook。
func SendMissionNotificationAsync(
	reqCtx context.Context,
	cfg *config.Config,
	push MissionNotificationPush,
) {
	if cfg == nil {
		return
	}
	cli := NewFromConfig(cfg)

	hasWebhook := cli.IsWebhookEnabled() && cli.WebhookForScene(SceneRequirementLifecycle) != ""
	hasDM := push.DMClient != nil && push.DMClient.Ready() && len(push.DMTargets) > 0
	if !hasWebhook && !hasDM {
		logx.Infof("[larknotify] mission notification: no channel available (webhook=%v, dm=%v), skip", hasWebhook, hasDM)
		return
	}

	snap := *cfg
	dmClient := push.DMClient
	dmTargets := push.DMTargets

	go func(p MissionNotificationPush, targets []string) {
		defer func() {
			if r := recover(); r != nil {
				logx.Errorf("[larknotify] mission notification push panic: %v", r)
			}
		}()

		workCtx, cancel := context.WithTimeout(context.Background(), sendMissionNotificationTimeout)
		defer cancel()

		prepared, err := PrepareMissionNotification(&snap, p)
		if err != nil {
			logx.Errorf("[larknotify] mission notification marshal card: %v", err)
			return
		}
		c := NewFromConfig(&snap)
		dispatcher := &Dispatcher{cli: c, openAPICli: dmClient}
		dispatcher.Dispatch(workCtx, prepared, SceneRequirementLifecycle, targets)
	}(push, dmTargets)
}

// PrepareMissionNotification shares the existing task-assignee card with
// reliable callers that need to persist send acknowledgements themselves.
// Ordinary asynchronous notifications retain their existing dispatch behavior.
func PrepareMissionNotification(cfg *config.Config, push MissionNotificationPush) (*PreparedMessage, error) {
	body, err := json.Marshal(buildMissionNotificationCard(cfg, push))
	if err != nil {
		return nil, err
	}
	return &PreparedMessage{MsgType: "interactive", Content: string(body)}, nil
}

func buildMissionNotificationCard(cfg *config.Config, p MissionNotificationPush) map[string]interface{} {
	detailURL := buildMissionDetailURL(cfg, p.MissionID, p.SpaceID)

	var elements []interface{}
	var themeText string
	if detailURL != "" && p.MissionTitle != "" {
		themeText = fmt.Sprintf("**任务 #%s**\n[%s](%s)", p.MissionNo, p.MissionTitle, detailURL)
	} else if p.MissionTitle != "" {
		themeText = fmt.Sprintf("**任务 #%s**\n%s", p.MissionNo, p.MissionTitle)
	} else {
		themeText = fmt.Sprintf("**任务 #%s**", p.MissionNo)
	}
	elements = append(elements, map[string]interface{}{
		"tag": "div",
		"text": map[string]interface{}{
			"tag":     "lark_md",
			"content": themeText,
		},
	})
	if p.CreatorName != "" {
		elements = append(elements, map[string]interface{}{
			"tag": "div",
			"text": map[string]interface{}{
				"tag":     "lark_md",
				"content": "**创建者:** " + p.CreatorName,
			},
		})
	}
	if p.StatusLabel != "" {
		elements = append(elements, map[string]interface{}{
			"tag": "div",
			"text": map[string]interface{}{
				"tag":     "lark_md",
				"content": "**当前状态:** " + p.StatusLabel,
			},
		})
	}
	if p.AssigneeNames != "" {
		elements = append(elements, map[string]interface{}{
			"tag": "div",
			"text": map[string]interface{}{
				"tag":     "lark_md",
				"content": "**经办人:** " + p.AssigneeNames,
			},
		})
	}
	if p.ActionLine != "" {
		elements = append(elements, map[string]interface{}{
			"tag": "div",
			"text": map[string]interface{}{
				"tag":     "lark_md",
				"content": "**操作：** " + p.ActionLine,
			},
		})
	} else {
		elements = append(elements, map[string]interface{}{
			"tag": "div",
			"text": map[string]interface{}{
				"tag":     "lark_md",
				"content": "请及时处理该任务",
			},
		})
	}
	if detailURL != "" {
		elements = append(elements, map[string]interface{}{
			"tag": "action",
			"actions": []interface{}{
				map[string]interface{}{
					"tag": "button",
					"text": map[string]interface{}{
						"tag":     "plain_text",
						"content": "查看任务",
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
				"content": "📋 任务通知",
			},
			"template": "blue",
		},
		"elements": elements,
	}
}

// MissionDetailURL shares the existing task-management navigation contract.
func MissionDetailURL(cfg *config.Config, missionID, spaceID string) string {
	return buildMissionDetailURL(cfg, missionID, spaceID)
}

func buildMissionDetailURL(cfg *config.Config, missionID, spaceID string) string {
	if cfg == nil || strings.TrimSpace(missionID) == "" {
		return ""
	}
	base := strings.TrimSuffix(strings.TrimSpace(cfg.LarkNotify.BoardBaseURL), "/")
	if base == "" {
		return ""
	}
	missionID = url.QueryEscape(strings.TrimSpace(missionID))
	spaceID = url.QueryEscape(strings.TrimSpace(spaceID))
	if spaceID == "" {
		return base + "/project-space/tasks?independentTask=" + missionID
	}
	return base + "/project-space/tasks?spaceId=" + spaceID + "&independentTask=" + missionID
}
