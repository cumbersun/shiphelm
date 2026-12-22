package logic

import (
	"context"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestLarkDocOpenAPIClientUsesDedicatedApp(t *testing.T) {
	shared := larkopenapi.NewClient(larkopenapi.Config{
		Enabled: true, BaseURL: "https://open.larksuite.com", AppID: "cli_shared", AppSecret: "shared-secret",
	})
	svcCtx := &svc.ServiceContext{
		Config: config.Config{
			LarkOpenAPI: config.LarkOpenAPIConf{BaseURL: "https://open.larksuite.com", TimeoutSeconds: 15},
			LarkDocUnfurl: config.LarkDocUnfurlConf{
				AppID: "cli_aaf7ff6dfe785e15", AppSecret: "doc-secret",
			},
		},
		LarkOpenAPIClient: shared,
	}
	got := larkDocOpenAPIClient(svcCtx)
	if got == nil || got == shared || !got.Ready() {
		t.Fatalf("dedicated client = %v shared = %v", got, shared)
	}
	if svcCtx.LarkOpenAPIClient != shared {
		t.Fatal("shared LarkOpenAPI client was replaced")
	}
}

func TestLarkDocOpenAPIClientFallsBackWhenUnset(t *testing.T) {
	shared := larkopenapi.NewClient(larkopenapi.Config{
		Enabled: true, BaseURL: "https://open.larksuite.com", AppID: "cli_shared", AppSecret: "shared-secret",
	})
	svcCtx := &svc.ServiceContext{LarkOpenAPIClient: shared}
	if got := larkDocOpenAPIClient(svcCtx); got != shared {
		t.Fatalf("got %v", got)
	}
}

func TestLarkDocOpenAPIClientRejectsPartialCredentials(t *testing.T) {
	shared := larkopenapi.NewClient(larkopenapi.Config{
		Enabled: true, BaseURL: "https://open.larksuite.com", AppID: "cli_shared", AppSecret: "shared-secret",
	})
	svcCtx := &svc.ServiceContext{
		Config:            config.Config{LarkDocUnfurl: config.LarkDocUnfurlConf{AppID: "cli_doc"}},
		LarkOpenAPIClient: shared,
	}
	if got := larkDocOpenAPIClient(svcCtx); got != nil {
		t.Fatalf("partial credentials got %v", got)
	}
	if svcCtx.LarkOpenAPIClient != shared {
		t.Fatal("shared LarkOpenAPI client was replaced")
	}
}

func TestStartLarkDocUnfurlWorker_AttachesRewriteWithoutDB(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	shared := larkopenapi.NewClient(larkopenapi.Config{
		Enabled: true, BaseURL: "https://open.larksuite.com", AppID: "cli_shared", AppSecret: "shared-secret",
	})
	svcCtx := &svc.ServiceContext{
		Config:            config.Config{LarkDocUnfurl: config.LarkDocUnfurlConf{Enabled: true}},
		LarkOpenAPIClient: shared,
	}
	StartLarkDocUnfurlWorker(ctx, svcCtx)
	if svcCtx.LarkDocEditQueue == nil {
		t.Fatal("rewrite queue should attach without DefaultDB")
	}
}

func TestRunLarkDocCrawler_IncrementalNotBlockedByFull(t *testing.T) {
	hold := make(chan struct{})
	notify := make(chan struct{}, 1)
	api := &fakeDocAPI{
		spaces:       []larkopenapi.WikiSpace{{SpaceID: "sp1", SpaceType: "team"}},
		nodes:        map[string][]larkopenapi.LarkWikiNode{"sp1": {}},
		listHold:     hold,
		searchNotify: notify,
	}
	s := &larkDocSubscribeSync{api: api, qps: 50}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		runLarkDocCrawler(ctx, s, nil, 20*time.Millisecond, 20*time.Millisecond)
		close(done)
	}()
	select {
	case <-notify:
	case <-time.After(400 * time.Millisecond):
		close(hold)
		t.Fatal("incremental search blocked by full walk")
	}
	close(hold)
	cancel()
	<-done
}
