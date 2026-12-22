package logic

import (
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
)

// The TODO inference experts have no Codrive MCP tools. The Limen platform
// token permits model execution; it is not an end-user credential. The reviewed
// run supplies a non-human Limen owner through scopeAbeeTodoAgent. Per-author
// Codrive verification must use the separate delegated daily verify path.
func NewAbeeTodoExtractLimenClient(conf config.Config) (*larkabee.ServerClient, error) {
	return newAbeeTodoExpertLimenClient(conf, conf.LarkAbee.TodoThinkingDisabled, conf.Limen.TodoExtractExpertKey, conf.Limen.TodoExtractTextExpertKey)
}

func NewAbeeTodoReviewLimenClient(conf config.Config) (*larkabee.ServerClient, error) {
	return newAbeeTodoExpertLimenClient(conf, conf.LarkAbee.TodoThinkingDisabled, conf.Limen.TodoReviewExpertKey, conf.Limen.TodoReviewTextExpertKey)
}

func newAbeeTodoLimenClient(conf config.Config, expertKey string, textExpertKeys ...string) (*larkabee.ServerClient, error) {
	return newAbeeTodoExpertLimenClient(conf, false, expertKey, textExpertKeys...)
}

// The thinking switch belongs to the TODO extract/review experts only; other
// dedicated experts built here keep the model default.
func newAbeeTodoExpertLimenClient(conf config.Config, disableThinking bool, expertKey string, textExpertKeys ...string) (*larkabee.ServerClient, error) {
	if strings.TrimSpace(expertKey) == "" || strings.TrimSpace(conf.Limen.Token) == "" {
		return nil, fmt.Errorf("Abee TODO requires a dedicated expert key and Limen platform token")
	}
	textExpertKey := ""
	if len(textExpertKeys) > 0 {
		textExpertKey = strings.TrimSpace(textExpertKeys[0])
	}
	return larkabee.NewServerClient(larkabee.ServerClientConfig{
		CancelOnDisconnect: true,
		DisableThinking:    disableThinking,
		RunBudget:          abeeInferenceBudget(conf),
		SandboxBaseURL:     conf.Limen.SandboxBaseURL,
		BaseURL:            conf.Limen.BaseURL, AssistantID: conf.Limen.AssistantID,
		ModelName: conf.Limen.ModelName, ExpertKey: expertKey, TextExpertKey: textExpertKey, LimenToken: conf.Limen.Token,
	}, nil)
}
