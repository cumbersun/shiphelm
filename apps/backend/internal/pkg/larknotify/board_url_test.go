package larknotify

import (
	"testing"

	"gateai_aicp/apps/backend/internal/config"
)

func TestRequirementBoardURL(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	cfg.LarkNotify.BoardBaseURL = "http://gate-aicp.dev.halftrust.xyz"
	got := RequirementBoardURL(cfg, "51f63d6e-c5a9-4dee-99e1-e45e044acc1e")
	want := "http://gate-aicp.dev.halftrust.xyz/board/51f63d6e-c5a9-4dee-99e1-e45e044acc1e"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestRequirementBoardURL_CustomPath(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	cfg.LarkNotify.BoardBaseURL = "https://x.com/"
	cfg.LarkNotify.BoardPathFormat = "/r/%s/detail"
	got := RequirementBoardURL(cfg, "abc")
	if got != "https://x.com/r/abc/detail" {
		t.Fatalf("got %q", got)
	}
}

func TestRequirementBoardURL_Empty(t *testing.T) {
	t.Parallel()
	if RequirementBoardURL(nil, "id") != "" {
		t.Fatal()
	}
	if RequirementBoardURL(&config.Config{}, "id") != "" {
		t.Fatal()
	}
	if RequirementBoardURL(&config.Config{LarkNotify: config.LarkNotifyConf{BoardBaseURL: "http://h"}}, "") != "" {
		t.Fatal()
	}
}
