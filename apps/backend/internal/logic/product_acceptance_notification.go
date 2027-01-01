package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"net/url"
	"strings"
	"time"
)

type acceptanceMessageClient interface {
	SendMessageWithUUID(context.Context, string, string, string, string, string) (string, error)
}
type acceptanceNotificationSender struct {
	users  model.UsersModel
	client acceptanceMessageClient
	config *config.Config
}

func (s acceptanceNotificationSender) Send(ctx context.Context, d productacceptance.Delivery) (string, error) {
	var payload productacceptance.DeliveryPayload
	if err := json.Unmarshal(d.Payload, &payload); err != nil {
		return "", err
	}
	if payload.MissionID != d.MissionID || strings.TrimSpace(payload.Title) == "" || d.ID == "" {
		return "", fmt.Errorf("invalid acceptance notification payload")
	}
	source, err := url.Parse(payload.RequirementURL)
	if err != nil || source.Host == "" || (source.Scheme != "http" && source.Scheme != "https") {
		return "", fmt.Errorf("invalid acceptance source link")
	}
	link := larknotify.MissionDetailURL(s.config, d.MissionID, payload.SpaceID)
	target, err := url.Parse(link)
	if err != nil || target.Host == "" || (target.Scheme != "http" && target.Scheme != "https") {
		return "", fmt.Errorf("acceptance task link is not configured")
	}
	user, err := s.users.FindOne(ctx, d.RecipientID)
	if err != nil {
		return "", err
	}
	if user == nil || user.Id != d.RecipientID || user.DeletedAt.Valid || !strings.EqualFold(user.Status, "ACTIVE") {
		return "", fmt.Errorf("acceptance notification recipient is inactive")
	}
	recipient, recipientType := larknotify.ExtractUserLarkReceiveIdentity(user)
	if recipient == "" {
		return "", fmt.Errorf("acceptance notification recipient has no Lark identity")
	}
	workingDays := payload.WorkingDays
	if workingDays == 0 {
		// Pending intents created before differentiated deadlines retain their
		// original five-day schedule and message when retried.
		workingDays = 5
	}
	text := payload.Title + " · " + formatMissionNo(payload.MissionNo) + fmt.Sprintf("\n请在创建日起 %d 个工作日内完成，不阻塞上线。", workingDays)
	if !payload.PlannedEndAt.IsZero() {
		zone, err := time.LoadLocation("Asia/Shanghai")
		if err != nil {
			return "", err
		}
		text += "\n截止日期：" + payload.PlannedEndAt.Add(-time.Nanosecond).In(zone).Format("2006-01-02")
	}
	if payload.AssignmentState == "pending_pmo" {
		text += "\n此任务待 PMO 指派，请先转派给实际复核人，再填写结果或完成。"
	}
	text += "\n任务：" + link + "\n需求：" + payload.RequirementURL
	// Existing intents may have an uncertain provider acknowledgement. Preserve
	// their original body and UUID instead of changing format during a retry.
	if payload.NotificationFormat == "" {
		body, err := json.Marshal(map[string]string{"text": text})
		if err != nil {
			return "", err
		}
		return s.client.SendMessageWithUUID(ctx, recipient, recipientType, "text", string(body), d.ID)
	}
	if payload.NotificationFormat != "mission" {
		return "", fmt.Errorf("unsupported task notification format")
	}
	assignee := strings.TrimSpace(user.Username)
	if assignee == "" {
		assignee = user.UserKey
	}
	if assignee == "" {
		assignee = user.Id
	}
	prepared, err := larknotify.PrepareMissionNotification(s.config, larknotify.MissionNotificationPush{
		MissionID: d.MissionID, MissionNo: formatMissionNo(payload.MissionNo), MissionTitle: payload.Title,
		SpaceID: payload.SpaceID, AssigneeNames: assignee, StatusLabel: formatMissionStatusLabel("pending"), ActionLine: text,
	})
	if err != nil {
		return "", err
	}
	return s.client.SendMessageWithUUID(ctx, recipient, recipientType, prepared.MsgType, prepared.Content, d.ID)
}
type acceptanceNotificationStore interface {
	RefreshAlerts(context.Context, productacceptance.AlertScope) (productacceptance.AlertRefreshResult, error)
	ProcessDelivery(context.Context, string, productacceptance.DeliverySender) (bool, error)
	ProcessAlertDelivery(context.Context, string, func() (productacceptance.AlertScope, error), productacceptance.AlertSender) (bool, error)
}

func productAcceptanceNotificationEnabled(c *config.Config) bool {
	return c != nil && c.ProductAcceptanceReview.Enabled
}

func larkDMNotificationEnabled(c *config.Config) bool {
	return c != nil && c.LarkNotify.Enabled && (c.LarkNotify.DMEnabled == nil || *c.LarkNotify.DMEnabled)
}

func StartProductAcceptanceNotificationWorker(ctx context.Context, s *svc.ServiceContext) {
	if s == nil || s.DefaultDB == nil {
		return
	}
	go runProductAcceptanceNotificationWorker(ctx, s)
}
func runProductAcceptanceNotificationWorker(ctx context.Context, s *svc.ServiceContext) {
	owner := "acceptance-notice/" + uuid.NewString()
	store := productacceptance.NewStore(s.DefaultDB)
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	var lastAlertRefresh time.Time
	for {
		runProductAcceptanceNotificationStep(ctx, s, store, owner, &lastAlertRefresh, time.Now)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func runProductAcceptanceNotificationStep(ctx context.Context, s *svc.ServiceContext, store acceptanceNotificationStore, owner string, lastAlertRefresh *time.Time, now func() time.Time) {
	if s == nil || store == nil {
		return
	}
	current := s.ConfPtr()
	if !productAcceptanceNotificationEnabled(current) {
		if lastAlertRefresh != nil {
			*lastAlertRefresh = time.Time{}
		}
		return
	}
	if lastAlertRefresh == nil || lastAlertRefresh.IsZero() || now().Sub(*lastAlertRefresh) >= 15*time.Second {
		scope, err := acceptanceAlertScope(s)
		if err == nil {
			var result productacceptance.AlertRefreshResult
			refreshCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			result, err = store.RefreshAlerts(refreshCtx, scope)
			cancel()
			if err == nil && result.Unrouted > 0 {
				logx.WithContext(ctx).Errorf("product acceptance exceptions await an eligible administrator")
			}
		}
		if err != nil {
			logx.WithContext(ctx).Errorf("product acceptance alert refresh failed error_type=%T", err)
		} else if lastAlertRefresh != nil {
			*lastAlertRefresh = now()
		}
	}
	current = s.ConfPtr()
	if !productAcceptanceNotificationEnabled(current) {
		if lastAlertRefresh != nil {
			*lastAlertRefresh = time.Time{}
		}
		return
	}
	if larkDMNotificationEnabled(current) && s.UsersModel != nil && s.LarkOpenAPIClient != nil && s.LarkOpenAPIClient.Ready() {
		sender := acceptanceNotificationSender{users: s.UsersModel, client: s.LarkOpenAPIClient, config: current}
		for i := 0; i < 20 && ctx.Err() == nil; i++ {
			handled, err := store.ProcessDelivery(ctx, owner, sender)
			if err != nil {
				logx.WithContext(ctx).Errorf("product acceptance notification delivery: %v", err)
			}
			if !handled {
				break
			}
		}
		alertSender := acceptanceAlertSender{users: s.UsersModel, client: s.LarkOpenAPIClient, config: current}
		for i := 0; i < 20 && ctx.Err() == nil; i++ {
			handled, err := store.ProcessAlertDelivery(ctx, owner, func() (productacceptance.AlertScope, error) { return acceptanceAlertScope(s) }, alertSender)
			if err != nil {
				var failure *productacceptance.AlertProcessError
				if errors.As(err, &failure) {
					logx.WithContext(ctx).Errorf("product acceptance alert delivery failed id=%s stage=%s error_type=%T", failure.DeliveryID, failure.Stage, failure.Err)
				} else {
					logx.WithContext(ctx).Errorf("product acceptance alert delivery failed error_type=%T", err)
				}
			}
			if !handled {
				break
			}
		}
	}
}

// Called only after the review creation transaction commits. Reuse the same
// notification entry point as ordinary tasks, with the task's actual members.
func (s *MissionService) notifyAcceptanceMissionCreated(mission *model.Mission, members []model.MissionMember) {
	ids := make([]string, 0, len(members))
	for _, member := range members {
		ids = append(ids, member.UserID)
	}
	users, err := s.batchLoadMissionUsers(ids)
	if err != nil {
		logx.WithContext(s.ctx).Errorf("review task notification user lookup failed: %v", err)
		return
	}
	s.notifyMissionMembers(mission, members, users, "")
}
