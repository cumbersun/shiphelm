package logic

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
)

// Explicit allowlist: never serialize the complete configuration or credentials.
// The fingerprint is of loaded worker settings, not a claim that workers passed
// their scope checks or that the currently saved Nacos values were reloaded.
func abeeRuntimeConfigSnapshot(environment string, c config.LarkAbeeConf) ([]byte, string) {
	fields := map[string]any{
		"environment": environment, "AppID": c.AppID,
		"TodoBatchCollectAt": c.TodoBatchCollectAt, "TodoBatchSendAt": c.TodoBatchSendAt, "TodoBatchTestStart": c.TodoBatchTestStart, "TodoBatchTestEnd": c.TodoBatchTestEnd,
		"TodoDebugIntervalMinutes": c.TodoDebugIntervalMinutes, "TodoDebugBufferMinutes": c.TodoDebugBufferMinutes, "TodoDebugCadenceStart": c.TodoDebugCadenceStart, "TodoDebugPreviousIntervalMinutes": c.TodoDebugPreviousIntervalMinutes, "TodoDebugPreviousBufferMinutes": c.TodoDebugPreviousBufferMinutes,
		"DailySummaryDebugIntervalMinutes": c.DailySummaryDebugIntervalMinutes, "DailySummaryDebugWindowMinutes": c.DailySummaryDebugWindowMinutes, "DailySummaryDebugBufferMinutes": c.DailySummaryDebugBufferMinutes,
		"TodoEnabled": c.TodoEnabled, "TodoDebugEnabled": c.TodoDebugEnabled, "TodoContractDigest": c.TodoContractDigest, "TodoCompatibleSingleOwnerContractDigests": c.TodoCompatibleSingleOwnerContractDigests, "TodoCompatibleReviewedContractDigests": c.TodoCompatibleReviewedContractDigests,
		"TodoDebugRunID": c.TodoDebugRunID, "TodoDebugWindowStart": c.TodoDebugWindowStart, "TodoDebugWindowEnd": c.TodoDebugWindowEnd, "TodoDebugCreateAfter": c.TodoDebugCreateAfter, "TodoDebugChatIDs": c.TodoDebugChatIDs,
		"TodoTaskRecoveryTasklistGUID": c.TodoTaskRecoveryTasklistGUID,
		"TodoTaskDispatchEnabled":      c.TodoTaskDispatchEnabled, "TodoTaskCleanupEnabled": c.TodoTaskCleanupEnabled, "TodoTaskDebugDispatchEnd": c.TodoTaskDebugDispatchEnd,
		"MessageReactionsAllChats": (environment == "prod" || environment == "test"), "MessageReactionsEnabled": c.MessageReactionsEnabled, "MessageReactionsChatIDs": c.MessageReactionsChatIDs,
		"TodoDoneAllChats": (environment == "prod" || environment == "test"), "TodoDoneEnabled": c.TodoDoneEnabled, "TodoDoneDebugRunID": c.TodoDoneDebugRunID, "TodoDoneActivationTime": c.TodoDoneActivationTime, "TodoDoneWindowEnd": c.TodoDoneWindowEnd, "TodoDoneChatIDs": c.TodoDoneChatIDs,
		"TodoTaskStatusSyncEnabled": c.TodoTaskStatusSyncEnabled, "TodoSourceEditEnabled": c.TodoSourceEditEnabled,
		"DailySummaryDebugAllChatsEnabled": c.DailySummaryDebugAllChatsEnabled, "DailySummaryDebugAllChatsStart": c.DailySummaryDebugAllChatsStart,
		"DailySummaryEnabled": c.DailySummaryEnabled, "DailySummaryCollectEnabled": c.DailySummaryCollectEnabled, "DailySummaryOrdinaryEnabled": c.DailySummaryOrdinaryEnabled,
		"DailySummaryDebugEnabled": c.DailySummaryDebugEnabled, "DailySummaryDebugRunID": c.DailySummaryDebugRunID, "DailySummaryDebugWindowStart": c.DailySummaryDebugWindowStart, "DailySummaryDebugWindowEnd": c.DailySummaryDebugWindowEnd,
		"DailySummarySendTime": c.DailySummarySendTime, "DailySummaryDebugAllAutoChatsEnabled": c.DailySummaryDebugAllAutoChatsEnabled, "DailySummaryDebugChatIDs": c.DailySummaryDebugChatIDs, "DailySummaryOrdinaryTestChatIDs": c.DailySummaryOrdinaryTestChatIDs,
	}
	raw, _ := json.Marshal(fields)
	return raw, fmt.Sprintf("%x", sha256.Sum256(raw))
}

// LogAbeeRuntimeConfiguration runs once before the Abee workers are wired. It
// makes the startup snapshot independently comparable with a saved config.
func LogAbeeRuntimeConfiguration(s *svc.ServiceContext) {
	if s == nil {
		return
	}
	budget := abeeInferenceBudget(s.Config)
	logx.Infof("[abee-inference-budget] model_calls=%d tool_calls=%d reported_tokens=%d retry_config=%d evidence_attempt_config=%d retry_default=4 retry_max=20", budget.MaxModelCalls, budget.MaxToolCalls, budget.MaxReportedTokens, s.Config.LarkAbee.TodoResourceRetryMaxAttempts, s.Config.LarkAbee.TodoInferenceMaxAttempts)
	raw, digest := abeeRuntimeConfigSnapshot(webhookEnvironment(s), s.Config.LarkAbee)
	host, _ := os.Hostname()
	logx.Infof("[abee-runtime-config] pod=%s loaded_at=%s fingerprint=%s settings=%s", host, time.Now().UTC().Format(time.RFC3339Nano), digest, raw)
}
