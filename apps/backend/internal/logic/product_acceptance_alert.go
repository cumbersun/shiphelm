package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"net/url"
	"strings"
	"time"
)

type acceptanceAlertSender struct {
	users  model.UsersModel
	client acceptanceMessageClient
	config *config.Config
}

func (s acceptanceAlertSender) Send(ctx context.Context, n productacceptance.AlertNotice) (string, error) {
	if s.users == nil || s.client == nil || s.config == nil || n.ID == "" || n.RecipientID == "" || (!n.HasActive && !n.HasResolved) {
		return "", fmt.Errorf("invalid acceptance alert notification")
	}
	link := strings.TrimRight(strings.TrimSpace(s.config.LarkNotify.BoardBaseURL), "/") + "/project-space/tasks"
	target, err := url.Parse(link)
	if err != nil || target.Host == "" || (target.Scheme != "http" && target.Scheme != "https") || target.User != nil {
		return "", fmt.Errorf("acceptance management link is not configured")
	}
	user, err := s.users.FindOne(ctx, n.RecipientID)
	if err != nil {
		return "", err
	}
	if user == nil || user.Id != n.RecipientID || user.DeletedAt.Valid || !strings.EqualFold(user.Status, "ACTIVE") {
		return "", fmt.Errorf("acceptance alert recipient is inactive")
	}
	recipient, kind := larknotify.ExtractUserLarkReceiveIdentity(user)
	if recipient == "" {
		return "", fmt.Errorf("acceptance alert recipient has no Lark identity")
	}
	text := "产品验收复核"
	if n.HasActive {
		text += "存在需人工处理的异常。"
	}
	if n.HasResolved {
		text += "异常状态已更新。"
	}
	if n.Environment != "" {
		text += "\n运行环境：" + acceptanceAlertEnvironment(n.Environment)
	}
	if !n.ScheduledAt.IsZero() {
		text += "\n计划执行时间：" + n.ScheduledAt.In(time.FixedZone("Asia/Shanghai", 8*60*60)).Format("2006-01-02 15:04") + "（上海时间）"
	}
	for i, detail := range n.Details {
		if i >= 10 {
			break
		}
		description, advice := acceptanceAlertDetail(detail)
		text += "\n- " + description
		if advice != "" {
			text += "\n  建议：" + advice
		}
	}
	if n.HasActive && len(n.Details) == 0 {
		text += "\n请核查复核配置及后台日志，处理异常原因。"
	}
	text += "\n通知编号：" + n.ID
	text += "\n任务列表（查看已生成任务）：" + link
	body, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return "", err
	}
	return s.client.SendMessageWithUUID(ctx, recipient, kind, "text", string(body), n.ID)
}
func acceptanceAlertScope(s *svc.ServiceContext) (productacceptance.AlertScope, error) {
	if s == nil {
		return productacceptance.AlertScope{}, fmt.Errorf("acceptance service not configured")
	}
	return productacceptance.AlertScope{Environment: config.NormalizeUploadEnvSegment(s.Config.Mode), PolicyKey: acceptancePolicyKey, AlertRecipientUserKey: s.ConfPtr().ProductAcceptanceReview.AlertRecipientKey()}, nil
}
