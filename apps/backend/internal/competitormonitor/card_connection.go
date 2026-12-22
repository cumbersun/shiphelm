package competitormonitor

import (
	"context"
	"fmt"
	"strings"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
	larkws "github.com/larksuite/oapi-sdk-go/v3/ws"
	"github.com/zeromicro/go-zero/core/logx"
)

// CardActionCallback isolates handler panics from both standalone and shared SDK transports.
func (s *Service) CardActionCallback(ctx context.Context, e *callback.CardActionTriggerEvent) (reply *callback.CardActionTriggerResponse, err error) {
	defer func() {
		if recover() != nil {
			logx.Error("[competitor-monitor] card callback panicked; other backend services remain available")
			reply = &callback.CardActionTriggerResponse{Toast: &callback.Toast{Type: "error", Content: "详情暂时不可用，请稍后重试"}}
			err = nil
		}
	}()
	return s.HandleCardAction(ctx, e)
}

// RunCardConnection owns one fresh official SDK client per lease acquisition.
// The caller owns app-scoped election, retry and process cancellation.
func (s *Service) RunCardConnection(ctx context.Context, appID, appSecret, domain string) (err error) {
	defer func() {
		if recover() != nil {
			err = fmt.Errorf("card connection stopped unexpectedly")
		}
	}()
	if strings.TrimSpace(domain) == "" {
		domain = lark.LarkBaseUrl
	}
	handler := dispatcher.NewEventDispatcher("", "").OnP2CardActionTrigger(s.CardActionCallback)
	client := larkws.NewClient(appID, appSecret, larkws.WithDomain(strings.TrimRight(domain, "/")), larkws.WithEventHandler(handler), larkws.WithLogLevel(larkcore.LogLevelWarn), larkws.WithLogger(cardConnectionLogger{}))
	client.SetOnReady(func() { logx.Info("[competitor-monitor] card long connection ready") })
	client.SetOnDisconnected(func() { logx.Info("[competitor-monitor] card long connection disconnected") })
	return client.Start(ctx)
}

// Vendor diagnostics can contain URLs and bootstrap credentials. Report only
// lifecycle/error classes; never log SDK arguments or whole card callbacks.
type cardConnectionLogger struct{}

func (cardConnectionLogger) Debug(context.Context, ...interface{}) {}
func (cardConnectionLogger) Info(context.Context, ...interface{})  {}
func (cardConnectionLogger) Warn(context.Context, ...interface{}) {
	logx.Info("[competitor-monitor] card transport reconnecting or unavailable")
}
func (cardConnectionLogger) Error(context.Context, ...interface{}) {
	logx.Error("[competitor-monitor] card transport failed; retrying independently")
}
