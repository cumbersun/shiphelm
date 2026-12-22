package larkabee

import (
	"context"
	"net/http"
	"testing"
	"time"

	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
)

func TestNewRuntimeIsDisabledByDefault(t *testing.T) {
	worker, err := newRuntime(RuntimeConfig{}, nil, nil, func(LarkChannelConfig) (channeltypes.Channel, error) {
		t.Fatal("disabled runtime must not construct a Lark channel")
		return nil, nil
	})
	if err != nil {
		t.Fatalf("newRuntime() error = %v", err)
	}
	if worker != nil {
		t.Fatalf("newRuntime() worker = %#v, want nil", worker)
	}
}

func TestNewRuntimeRejectsMissingBoardURL(t *testing.T) {
	_, err := newRuntime(RuntimeConfig{Enabled: true}, nil, &fakeUserIdentityResolver{}, func(LarkChannelConfig) (channeltypes.Channel, error) {
		t.Fatal("missing site origin must fail before opening Lark")
		return nil, nil
	})
	if err == nil {
		t.Fatal("missing LarkAbee.BoardBaseURL must be rejected")
	}
}

func TestNewRuntimeBuildsBackendOwnedWorker(t *testing.T) {
	uploader := &recordingImageUploader{}
	channel := newFakeChannel()
	var gotChannelConfig LarkChannelConfig
	worker, err := newRuntime(RuntimeConfig{
		ImageUploader: uploader,
		Enabled:       true,
		AppID:         "cli_local",
		AppSecret:     "secret-local",
		OpenBaseURL:   "https://open.larksuite.com",
		BoardBaseURL:  "https://codrive.example.com",
		Limen: ServerClientConfig{
			BaseURL:     "https://limen.example",
			AssistantID: "assistant-local",
		},
		SpaceName: "本地空间",
	}, &http.Client{}, &fakeUserIdentityResolver{}, func(config LarkChannelConfig) (channeltypes.Channel, error) {
		gotChannelConfig = config
		return channel, nil
	})
	if err != nil {
		t.Fatalf("newRuntime() error = %v", err)
	}
	if worker == nil || channel.onMessage == nil {
		t.Fatal("newRuntime() did not build a message worker")
	}
	if worker.service.config.ImageUploader != uploader {
		t.Fatal("runtime dropped platform image uploader")
	}
	if gotChannelConfig.AppID != "cli_local" || gotChannelConfig.AppSecret != "secret-local" {
		t.Fatalf("unexpected Lark config: %+v", gotChannelConfig)
	}
}

func TestNewRuntimePassesDailyObserversToLarkChannel(t *testing.T) {
	channel := newFakeChannel()
	var got LarkChannelConfig
	worker, err := newRuntime(RuntimeConfig{Enabled: true, AppID: "app", AppSecret: "secret", BoardBaseURL: "https://codrive.example.com", Limen: ServerClientConfig{BaseURL: "https://limen.example", AssistantID: "assistant"},
		SilentObserver: func(context.Context, *channeltypes.NormalizedMessage) error { return nil },
		RecallObserver: func(context.Context, string, string, time.Time) error { return nil },
	}, nil, &fakeUserIdentityResolver{}, func(config LarkChannelConfig) (channeltypes.Channel, error) { got = config; return channel, nil })
	if err != nil || worker == nil {
		t.Fatalf("worker=%v err=%v", worker, err)
	}
	if got.RecallObserver == nil {
		t.Fatal("recall observer was not passed to the Lark transport")
	}
	if channel.GetPolicy().RequireMention == nil || *channel.GetPolicy().RequireMention {
		t.Fatal("silent observer was not installed")
	}
}

func TestNewRuntimeRejectsMissingLimenEndpoint(t *testing.T) {
	_, err := newRuntime(RuntimeConfig{
		Enabled:      true,
		BoardBaseURL: "https://codrive.example.com",
		AppID:        "cli_local",
		AppSecret:    "secret-local",
		Limen: ServerClientConfig{
			AssistantID: "assistant-local",
		},
	}, nil, &fakeUserIdentityResolver{}, func(LarkChannelConfig) (channeltypes.Channel, error) {
		t.Fatal("invalid Limen config must fail before constructing a Lark channel")
		return nil, nil
	})
	if err == nil {
		t.Fatal("newRuntime() error = nil, want Limen configuration error")
	}
}

func TestNewRuntimeAllowsNoLimenTokenOrHookUser(t *testing.T) {
	channel := newFakeChannel()
	worker, err := newRuntime(RuntimeConfig{
		Enabled:      true,
		BoardBaseURL: "https://codrive.example.com",
		AppID:        "cli_local",
		AppSecret:    "secret-local",
		Limen: ServerClientConfig{
			BaseURL:     "https://limen.example",
			AssistantID: "assistant-local",
		},
	}, nil, &fakeUserIdentityResolver{}, func(LarkChannelConfig) (channeltypes.Channel, error) {
		return channel, nil
	})
	if err != nil || worker == nil {
		t.Fatalf("newRuntime() worker=%#v error=%v", worker, err)
	}
}
