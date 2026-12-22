package logic

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const nimbusInspectionTriggerTimeout = 10 * time.Second

// nimbusInspectionTriggerAsync is true in production so Kafka commit is not
// blocked by qcinfra. Tests flip it to false for deterministic assertions.
var nimbusInspectionTriggerAsync = true

var nimbusInspectionHTTPClient = &http.Client{Timeout: nimbusInspectionTriggerTimeout}

// Overridable in tests so HTTP paths can run without a real DB claim.
var tryClaimNimbusInspectionTrigger = claimNimbusInspectionTriggerOnOrders
var releaseNimbusInspectionTrigger = releaseNimbusInspectionTriggerOnOrders

type nimbusInspectionTriggerPayload struct {
	Initiator string `json:"initiator"`
	Reason    string `json:"reason"`
}

func nimbusInspectionTriggerReady(conf config.NimbusInspectionTriggerConf) bool {
	return conf.Enabled &&
		conf.AppID != 0 &&
		strings.TrimSpace(conf.URL) != "" &&
		strings.TrimSpace(conf.Token) != ""
}

func shouldScheduleNimbusInspection(status, result string) bool {
	return strings.EqualFold(strings.TrimSpace(status), types.NimbusStatusPublished) &&
		!strings.EqualFold(strings.TrimSpace(result), "duplicate")
}

func nimbusInspectionAppIDMatched(confAppID, messageAppID int64) bool {
	return confAppID != 0 && messageAppID != 0 && confAppID == messageAppID
}

// maybeTriggerInspectionAfterPublish fires the qcinfra webhook after a
// successful non-duplicate PUBLISHED apply for the configured AppID only.
// One ticket_no triggers at most once; failures release the stamp so a later
// association message can retry.
func (s *NimbusIntegrationService) maybeTriggerInspectionAfterPublish(command types.NimbusReleaseStatusCommand, result *types.NimbusCallbackResult) {
	if s == nil || s.svcCtx == nil || result == nil {
		return
	}
	if !shouldScheduleNimbusInspection(command.Status, result.Result) {
		return
	}
	conf := s.svcCtx.Config.NimbusIntegration.InspectionTrigger
	if !nimbusInspectionTriggerReady(conf) {
		return
	}
	if !nimbusInspectionAppIDMatched(conf.AppID, command.AppID) {
		logx.Infof("[nimbus-inspection] trigger_skipped_app_mismatch ticket=%s conf_app_id=%d message_app_id=%d object_type=%s object_id=%s",
			command.TicketNo, conf.AppID, command.AppID, command.ObjectType, command.ObjectID)
		return
	}

	svcCtx := s.svcCtx
	objectType := command.ObjectType
	objectID := command.ObjectID
	initiator := strings.TrimSpace(command.CreatorUserKey)
	ticketNo := command.TicketNo
	appID := conf.AppID
	claimCommand := command

	run := func() {
		ctx, cancel := context.WithTimeout(context.Background(), nimbusInspectionTriggerTimeout)
		defer cancel()

		claimed, err := tryClaimNimbusInspectionTrigger(ctx, svcCtx, claimCommand)
		if err != nil {
			logx.Errorf("[nimbus-inspection] claim_failed ticket=%s object_type=%s object_id=%s app_id=%d err=%v",
				ticketNo, objectType, objectID, appID, err)
			return
		}
		if !claimed {
			logx.Infof("[nimbus-inspection] trigger_skipped_duplicate_ticket ticket=%s object_type=%s object_id=%s app_id=%d",
				ticketNo, objectType, objectID, appID)
			return
		}

		reason, err := lookupNimbusInspectionReason(ctx, svcCtx, objectType, objectID)
		if err != nil {
			logx.Errorf("[nimbus-inspection] reason_lookup_failed ticket=%s object_type=%s object_id=%s app_id=%d err=%v",
				ticketNo, objectType, objectID, appID, err)
			releaseNimbusInspectionTrigger(ctx, svcCtx, ticketNo)
			notifyNimbusInspectionLark(ctx, conf.LarkWebhookURL, nimbusInspectionLarkText(ticketNo, initiator, "", false, err))
			return
		}
		if err := postNimbusInspectionTrigger(ctx, conf, initiator, reason); err != nil {
			logx.Errorf("[nimbus-inspection] trigger_failed ticket=%s object_type=%s object_id=%s app_id=%d err=%v",
				ticketNo, objectType, objectID, appID, err)
			releaseNimbusInspectionTrigger(ctx, svcCtx, ticketNo)
			notifyNimbusInspectionLark(ctx, conf.LarkWebhookURL, nimbusInspectionLarkText(ticketNo, initiator, reason, false, err))
			return
		}
		logx.Infof("[nimbus-inspection] trigger_ok ticket=%s object_type=%s object_id=%s app_id=%d",
			ticketNo, objectType, objectID, appID)
		notifyNimbusInspectionLark(ctx, conf.LarkWebhookURL, nimbusInspectionLarkText(ticketNo, initiator, reason, true, nil))
	}

	if nimbusInspectionTriggerAsync {
		go run()
		return
	}
	run()
}

func claimNimbusInspectionTriggerOnOrders(ctx context.Context, svcCtx *svc.ServiceContext, command types.NimbusReleaseStatusCommand) (bool, error) {
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		return false, fmt.Errorf("database not configured")
	}
	ticketNo := strings.TrimSpace(command.TicketNo)
	if ticketNo == "" {
		return false, fmt.Errorf("ticket_no is empty")
	}
	command = normalizeNimbusReleaseStatusCommand(command)

	var claimed bool
	err := svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []nimbusReleaseOrderRow
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("ticket_no = ?", ticketNo).
			Order("created_at ASC, id ASC").
			Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return fmt.Errorf("release order not found for ticket %s", ticketNo)
		}
		for _, row := range rows {
			if row.InspectionTriggeredAt.Valid {
				claimed = false
				return nil
			}
		}
		targetID := nimbusInspectionClaimTargetID(rows, command)
		now := time.Now().UTC()
		res := tx.Model(&nimbusReleaseOrderRow{}).
			Where("id = ? AND inspection_triggered_at IS NULL", targetID).
			Update("inspection_triggered_at", now)
		if res.Error != nil {
			return res.Error
		}
		claimed = res.RowsAffected > 0
		return nil
	})
	return claimed, err
}

func nimbusInspectionClaimTargetID(rows []nimbusReleaseOrderRow, command types.NimbusReleaseStatusCommand) string {
	for _, row := range rows {
		if row.ObjectType != command.ObjectType || row.ObjectID != command.ObjectID {
			continue
		}
		if command.TaskID == "" {
			if !row.WorkItemID.Valid {
				return row.ID
			}
			continue
		}
		if row.WorkItemID.Valid && row.WorkItemID.String == command.TaskID {
			return row.ID
		}
	}
	return rows[0].ID
}

func releaseNimbusInspectionTriggerOnOrders(ctx context.Context, svcCtx *svc.ServiceContext, ticketNo string) {
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		return
	}
	ticketNo = strings.TrimSpace(ticketNo)
	if ticketNo == "" {
		return
	}
	if err := svcCtx.DefaultDB.WithContext(ctx).
		Model(&nimbusReleaseOrderRow{}).
		Where("ticket_no = ? AND inspection_triggered_at IS NOT NULL", ticketNo).
		Update("inspection_triggered_at", nil).Error; err != nil {
		logx.Errorf("[nimbus-inspection] release_failed ticket=%s err=%v", ticketNo, err)
	}
}

func lookupNimbusInspectionReason(ctx context.Context, svcCtx *svc.ServiceContext, objectType, objectID string) (string, error) {
	if svcCtx == nil {
		return "", fmt.Errorf("service context is nil")
	}
	objectID = strings.TrimSpace(objectID)
	if objectID == "" {
		return "", fmt.Errorf("object id is empty")
	}
	switch strings.ToLower(strings.TrimSpace(objectType)) {
	case types.NimbusObjectTypeFeat:
		if svcCtx.RequirementsModel == nil {
			return "", fmt.Errorf("requirements model is not configured")
		}
		row, err := svcCtx.RequirementsModel.FindOne(ctx, objectID)
		if err != nil || row == nil {
			return "", fmt.Errorf("requirement not found: %w", err)
		}
		return strings.TrimSpace(row.Title), nil
	case types.NimbusObjectTypeBug:
		if svcCtx.BugsModel == nil {
			return "", fmt.Errorf("bugs model is not configured")
		}
		row, err := svcCtx.BugsModel.FindOne(ctx, objectID)
		if err != nil || row == nil {
			return "", fmt.Errorf("bug not found: %w", err)
		}
		return strings.TrimSpace(row.Title), nil
	default:
		return "", fmt.Errorf("unsupported object type %q", objectType)
	}
}

func postNimbusInspectionTrigger(ctx context.Context, conf config.NimbusInspectionTriggerConf, initiator, reason string) error {
	url := strings.TrimSpace(conf.URL)
	token := strings.TrimSpace(conf.Token)
	if url == "" || token == "" {
		return fmt.Errorf("inspection trigger url or token is empty")
	}
	body, err := json.Marshal(nimbusInspectionTriggerPayload{
		Initiator: initiator,
		Reason:    reason,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Inspection-Token", token)

	resp, err := nimbusInspectionHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("status=%d", resp.StatusCode)
	}
	return nil
}

func nimbusInspectionLarkText(ticketNo, initiator, reason string, ok bool, triggerErr error) string {
	var b strings.Builder
	b.WriteString("云枢发布巡检触发")
	if ok {
		b.WriteString("成功")
	} else {
		b.WriteString("失败")
	}
	b.WriteString("\n工单号：")
	b.WriteString(strings.TrimSpace(ticketNo))
	if initiator = strings.TrimSpace(initiator); initiator != "" {
		b.WriteString("\n发起人：")
		b.WriteString(initiator)
	}
	if reason = strings.TrimSpace(reason); reason != "" {
		b.WriteString("\n需求：")
		b.WriteString(reason)
	}
	if !ok && triggerErr != nil {
		b.WriteString("\n原因：")
		b.WriteString(triggerErr.Error())
	}
	return b.String()
}

// notifyNimbusInspectionLark posts a text message to the dedicated Feishu bot
// webhook. Empty URL is a no-op; failures are logged and never released as
// trigger errors (claim/release already decided).
func notifyNimbusInspectionLark(ctx context.Context, webhookURL, text string) {
	webhookURL = strings.TrimSpace(webhookURL)
	text = strings.TrimSpace(text)
	if webhookURL == "" || text == "" {
		return
	}
	if err := postNimbusInspectionLarkText(ctx, webhookURL, text); err != nil {
		logx.Errorf("[nimbus-inspection] lark_notify_failed err=%v", err)
	}
}

func postNimbusInspectionLarkText(ctx context.Context, webhookURL, text string) error {
	payload := struct {
		MsgType string `json:"msg_type"`
		Content struct {
			Text string `json:"text"`
		} `json:"content"`
	}{MsgType: "text"}
	payload.Content.Text = text
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := nimbusInspectionHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status=%d body=%s", resp.StatusCode, string(respBody))
	}
	var api struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if json.Unmarshal(respBody, &api) != nil {
		return nil
	}
	if api.Code != 0 {
		return fmt.Errorf("code=%d msg=%s", api.Code, api.Msg)
	}
	return nil
}
