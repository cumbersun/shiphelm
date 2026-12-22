package larkabee

import (
	"context"
	"errors"
	"log"
	"strconv"
	"strings"
	"time"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	"github.com/larksuite/oapi-sdk-go/v3/channel"
	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	larkws "github.com/larksuite/oapi-sdk-go/v3/ws"
)

// LarkChannelConfig contains the application credentials needed by the official SDK channel.
type LarkChannelConfig struct {
	CardActionObserver CardActionObserver
	AppID              string
	AppSecret          string
	OpenBaseURL        string
	RecallObserver     func(context.Context, string, string, time.Time) error
	ReactionObserver   ReactionObserver
	TaskUpdateObserver TaskUpdateObserver
}

// NewLarkChannel constructs the official SDK channel and installs lifecycle diagnostics.
func NewLarkChannel(config LarkChannelConfig) (channeltypes.Channel, error) {
	var err error
	config, err = normalizeLarkChannelConfig(config)
	if err != nil {
		return nil, err
	}

	apiClient := newLarkAPIClient(config)
	wsClient := newLarkWSClientWithObservers(config)
	botChannel := channel.NewChannel(apiClient, wsClient, configureMessageDelivery)
	botChannel.OnReady(func() {
		log.Printf("Lark long connection is ready: domain=%s; group messages require an explicit @bot", config.OpenBaseURL)
	})
	botChannel.OnReconnecting(func() { log.Printf("Lark long connection is reconnecting") })
	botChannel.OnReconnected(func() { log.Printf("Lark long connection reconnected") })
	botChannel.OnDisconnected(func() { log.Printf("Lark long connection disconnected") })
	botChannel.OnError(func(err error) { log.Printf("Lark channel error: %s", dependencyErrorClass(err)) })
	botChannel.OnReject(func(_ context.Context, event *channeltypes.RejectEvent) error {
		log.Printf("Lark message ignored by channel policy: reason=%s", event.Reason)
		return nil
	})
	return botChannel, nil
}

func configureMessageDelivery(config *channeltypes.ChannelConfig) {
	// SDK batching is chat-scoped and takes the last sender's identity. Keep each
	// event intact; the Worker serializes turns by chat + user instead.
	config.Safety.Batch.MaxMessages = 1
	config.Safety.Batch.DelayMs = 0
	config.Safety.Batch.LongDelayMs = 0
}

func normalizeLarkChannelConfig(config LarkChannelConfig) (LarkChannelConfig, error) {
	config.AppID = strings.TrimSpace(config.AppID)
	config.AppSecret = strings.TrimSpace(config.AppSecret)
	config.OpenBaseURL = strings.TrimRight(strings.TrimSpace(config.OpenBaseURL), "/")
	if config.AppID == "" || config.AppSecret == "" {
		return LarkChannelConfig{}, errors.New("LarkAbee AppID and AppSecret are required")
	}
	if config.OpenBaseURL == "" {
		config.OpenBaseURL = lark.LarkBaseUrl
	}

	return config, nil
}

func newLarkAPIClient(config LarkChannelConfig) *lark.Client {
	return lark.NewClient(config.AppID, config.AppSecret,
		lark.WithOpenBaseUrl(config.OpenBaseURL),
		lark.WithLogLevel(larkcore.LogLevelInfo),
	)
}

func newLarkWSClient(appID, appSecret, openBaseURL string) *larkws.Client {
	return newLarkWSClientWithRecall(appID, appSecret, openBaseURL, nil)
}

func newLarkWSClientWithRecall(appID, appSecret, openBaseURL string, observer func(context.Context, string, string, time.Time) error) *larkws.Client {
	return newLarkWSClientWithObservers(LarkChannelConfig{AppID: appID, AppSecret: appSecret, OpenBaseURL: openBaseURL, RecallObserver: observer})
}

func newLarkWSClientWithObservers(config LarkChannelConfig) *larkws.Client {
	return larkws.NewClient(config.AppID, config.AppSecret,
		larkws.WithEventHandler(newLarkEventDispatcher(config)),
		larkws.WithDomain(config.OpenBaseURL),
		larkws.WithLogLevel(larkcore.LogLevelInfo),
	)
}

func handleAbeeRecallEvent(ctx context.Context, event *larkim.P2MessageRecalledV1, observer func(context.Context, string, string, time.Time) error) error {
	if observer == nil {
		return nil
	}
	if event == nil || event.Event == nil || event.Event.MessageId == nil || event.Event.ChatId == nil || event.Event.RecallTime == nil {
		return errors.New("Lark recall event is missing message, chat, or time")
	}
	ms, err := strconv.ParseInt(*event.Event.RecallTime, 10, 64)
	if err != nil || ms <= 0 {
		return errors.New("Lark recall event has invalid recall time")
	}
	return observer(ctx, *event.Event.ChatId, *event.Event.MessageId, time.UnixMilli(ms))
}
