package competitormonitor

import (
	"context"
	"errors"
	"time"

	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
	"github.com/zeromicro/go-zero/core/logx"
)

// HandleCardAction is called only by the authenticated official SDK connection.
// HTTP callbacks retain their independent signature verification in CallbackHTTP.
func (s *Service) HandleCardAction(ctx context.Context, event *callback.CardActionTriggerEvent) (*callback.CardActionTriggerResponse, error) {
	toast := func(kind, message string) (*callback.CardActionTriggerResponse, error) {
		return &callback.CardActionTriggerResponse{Toast: &callback.Toast{Type: kind, Content: message}}, nil
	}
	if event == nil || event.Event == nil || event.Event.Action == nil {
		return &callback.CardActionTriggerResponse{}, nil
	}
	action, _ := event.Event.Action.Value["action"].(string)
	if action != "competitor_monitor.show_detail" && action != "competitor_monitor.requirement_entry_unavailable" {
		return &callback.CardActionTriggerResponse{}, nil
	}
	if s == nil || s.Config == nil || !s.Config().Enabled || !s.Config().LongConnectionEnabled {
		return toast("error", "竞品详情接收暂未启用")
	}
	cfg := s.Config()
	if event.EventV2Base == nil || event.EventV2Base.Header == nil || event.EventV2Base.Header.AppID != cfg.AppID || event.EventV2Base.Header.EventType != "card.action.trigger" {
		return toast("error", "应用身份不匹配")
	}
	data := event.Event
	if action == "competitor_monitor.requirement_entry_unavailable" {
		return toast("info", "请通过详情中的创建需求单链接进入 Codrive")
	}
	id, _ := data.Action.Value["delivery_id"].(string)
	item, _ := data.Action.Value["item_id"].(string)
	if data.Context == nil {
		return toast("error", "缺少卡片来源")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	err := s.QueueDetail(ctx, id, item, data.Context.OpenChatID, data.Context.OpenMessageID)
	if errors.Is(err, ErrForbidden) {
		return toast("error", "卡片来源不匹配或消息已过期，请在原群卡片查看")
	}
	if err != nil {
		logx.Error("[competitor-monitor] card detail queue failed; click can be retried")
		return toast("error", "详情暂时无法发送，请稍后重试")
	}
	logx.Info("[competitor-monitor] card detail queued or already present")
	return toast("info", "详情正在发送或已在当前话题中")
}
