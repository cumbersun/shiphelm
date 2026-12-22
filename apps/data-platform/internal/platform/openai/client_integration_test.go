package openai_test

import (
	"context"
	_ "embed"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	dataplatformconfig "gateai_aicp/apps/data-platform/internal/config"
	platformopenai "gateai_aicp/apps/data-platform/internal/platform/openai"
)

// aiSkillContext is a stable user-message prefix, loaded at build time rather
// than from the process working directory. Only TaskEngine injects this skill.
// When its semantics change, bump PromptVersion to invalidate old AI reuse.
//
//go:embed test_data/abee-task-progress-ai-context/SKILL.md
var aiSkillContext string

const runRealLLMTestEnv = "RUN_DATA_PLATFORM_OPENAI_INTEGRATION_TEST"

func TestAnalyzeRealLLMFromLocalConfig(t *testing.T) {
	if strings.TrimSpace(os.Getenv(runRealLLMTestEnv)) != "1" {
		t.Skipf("set %s=1 to call the real LLM endpoint", runRealLLMTestEnv)
	}

	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve integration test source path")
	}
	configPath := filepath.Join(filepath.Dir(currentFile), "..", "..", "..", "etc", "data-platform-local-l.yaml")
	loaded, err := dataplatformconfig.Load(configPath)
	if err != nil {
		t.Fatalf("load %s: %v", configPath, err)
	}
	openAIConfig := loaded.Modules.TaskEngine.OpenAI
	if strings.TrimSpace(openAIConfig.APIKey) == "" {
		t.Fatal("modules.taskEngine.openai.apiKey is empty after loading data-platform-local-l.yaml")
	}
	if strings.TrimSpace(openAIConfig.BaseURL) == "" {
		t.Fatal("modules.taskEngine.openai.baseUrl is empty after loading data-platform-local.yaml")
	}
	if strings.TrimSpace(openAIConfig.Model) == "" {
		t.Fatal("modules.taskEngine.openai.model is empty after loading data-platform-local.yaml")
	}
	timeout, err := time.ParseDuration(openAIConfig.Timeout)
	if err != nil || timeout <= 0 {
		t.Fatalf("modules.taskEngine.openai.timeout must be a positive duration, got %q", openAIConfig.Timeout)
	}

	client, err := platformopenai.NewClient(platformopenai.Config{
		APIKey:          openAIConfig.APIKey,
		BaseURL:         openAIConfig.BaseURL,
		Model:           openAIConfig.Model,
		Timeout:         timeout,
		MaxOutputTokens: openAIConfig.MaxOutputTokens,
		ResponseFormat:  openAIConfig.ResponseFormat,
		Headers:         openAIConfig.Headers,
		UseResponsesAPI: openAIConfig.UseResponseAPI,
	})
	if err != nil {
		t.Fatalf("create real OpenAI client: %v", err)
	}

	const targetCommentID = "integration-comment-1"
	response, err := client.Analyze(context.Background(), platformopenai.AnalyzeRequest{
		Stream:       false,
		Instructions: `你是任务推进引擎的上下文分析插件。只返回符合 JSON Schema 的指标，不给出最终紧迫度或行动决策。targetComment 必须原样返回输入中的 commentId 和 commentRevision。`,
		SkillContext: aiSkillContext,
		Input: `上下文：
{
			"analysisScope":"WORK_ITEM",
			"workItem":{"id":"integration-work-item-1","title":"验证真实 LLM 接入","status":"in_progress"},
			"targetComment":{"commentId":"integration-comment-1","commentRevision":1,"content":"当前任务被测试环境故障阻塞，需要等待环境负责人恢复后继续。"},
			"allowedEvidenceCommentIds":["integration-comment-1"]
		}
		请按要求输出
`,
		Schema: platformopenai.AIContextSchema(),
	})
	if err != nil {
		t.Fatalf("call real LLM using %s: %v", configPath, err)
	}

	var output struct {
		SchemaVersion string `json:"schemaVersion"`
		TargetComment struct {
			CommentID       string `json:"commentId"`
			CommentRevision int64  `json:"commentRevision"`
		} `json:"targetComment"`
	}
	if err := json.Unmarshal(response.Output, &output); err != nil {
		t.Fatalf("decode real LLM output: %v; output=%s", err, response.Output)
	}
	if response.ResponseID == "" {
		t.Fatal("real LLM responseId is empty")
	}
	if output.SchemaVersion != "ai-context.v1" {
		t.Fatalf("schemaVersion = %q, want ai-context.v1; output=%s", output.SchemaVersion, response.Output)
	}
	if output.TargetComment.CommentID != targetCommentID || output.TargetComment.CommentRevision != 1 {
		t.Fatalf("targetComment = %#v, want commentId=%s commentRevision=1; output=%s", output.TargetComment, targetCommentID, response.Output)
	}
	if response.Usage.TotalTokens <= 0 {
		t.Fatalf("real LLM totalTokens = %d, want a positive value", response.Usage.TotalTokens)
	}

	headerNames := make([]string, 0, len(openAIConfig.Headers))
	for name, value := range openAIConfig.Headers {
		if strings.TrimSpace(name) != "" && strings.TrimSpace(value) != "" {
			headerNames = append(headerNames, name)
		}
	}
	sort.Strings(headerNames)
	t.Logf("config=%s base_url=%s model=%s use_response_api=%t response_format=%s headers=%v", configPath, openAIConfig.BaseURL, response.Model, openAIConfig.UseResponseAPI, openAIConfig.ResponseFormat, headerNames)
	t.Logf("response_id=%s input_tokens=%d cached_input_tokens=%d output_tokens=%d reasoning_tokens=%d total_tokens=%d cache_hit=%t cache_hit_ratio=%.4f",
		response.ResponseID, response.Usage.InputTokens, response.Usage.CachedInputTokens, response.Usage.OutputTokens,
		response.Usage.ReasoningTokens, response.Usage.TotalTokens, response.Usage.CacheHit, response.Usage.CacheHitRatio)
	t.Logf("output=%s", response.Output)
}
