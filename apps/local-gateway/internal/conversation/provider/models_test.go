/**
 * @file apps/local-gateway/internal/conversation/provider/models_test.go
 * @module local-gateway/conversation/provider
 * @description 验证动态模型目录只接受 Provider 实际返回值且 Codex 隐藏模型被过滤。
 * @owner Snow-Web3-BE
 */
package provider

import "testing"

func TestParseCursorModels(t *testing.T) {
	models := parseCursorModels([]byte("auto - Auto\nclaude-4 - Claude 4\n"))
	if len(models) != 2 || models[1].ID != "claude-4" || models[1].Label != "Claude 4" {
		t.Fatalf("models=%+v", models)
	}
}

func TestParseCodexModelsFiltersHidden(t *testing.T) {
	models, err := parseCodexModels([]byte(`{"models":[{"slug":"visible","display_name":"Visible"},{"slug":"secret","visibility":"hide"}]}`))
	if err != nil || len(models) != 1 || models[0].ID != "visible" {
		t.Fatalf("models=%+v err=%v", models, err)
	}
}
