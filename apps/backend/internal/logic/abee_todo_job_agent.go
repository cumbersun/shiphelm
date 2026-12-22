package logic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
)

// Limen requires an owner for thread/file isolation even without a Codrive
// session. A durable run owns its own namespace; no group member is impersonated.
type abeeTodoJobAgent struct {
	asker abeeTodoAgentAsker
	owner string
}

func scopeAbeeTodoAgent(asker abeeTodoAgentAsker, environment, appID, runID string) (*abeeTodoJobAgent, error) {
	if asker == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" || strings.TrimSpace(runID) == "" {
		return nil, fmt.Errorf("Abee TODO inference requires a frozen app-scoped run")
	}
	scope, err := json.Marshal([3]string{environment, appID, runID})
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(scope)
	return &abeeTodoJobAgent{asker: asker, owner: "codrive-abee-todo-job-" + hex.EncodeToString(sum[:])}, nil
}

func (a *abeeTodoJobAgent) input(input larkabee.AskInput) (larkabee.AskInput, error) {
	if input.UserID != "" || input.SessionToken != "" {
		return larkabee.AskInput{}, fmt.Errorf("Abee TODO job cannot carry a human identity or delegated session")
	}
	input.UserID = a.owner
	return input, nil
}

func (a *abeeTodoJobAgent) AskWithSnapshot(ctx context.Context, input larkabee.AskInput) (string, []map[string]any, error) {
	input, err := a.input(input)
	if err != nil {
		return "", nil, err
	}
	if len(input.Files) == 0 {
		input.Prompt += "\n\n本轮没有上传附件，只允许使用 read_file 读取已绑定 Skill；不得调用 bash 或 view_media，也不得调用任何业务写工具。"
	}
	reply, snapshot, err := a.asker.AskWithSnapshot(ctx, input)
	if err != nil {
		return "", nil, err
	}
	if err := validateAbeeEvidenceReadToolCalls(snapshot, len(input.Files) > 0); err != nil {
		return "", nil, fmt.Errorf("Abee TODO inference trace rejected: %w", err)
	}
	return reply, snapshot, nil
}

func (a *abeeTodoJobAgent) UploadFiles(ctx context.Context, input larkabee.AskInput, files []larkabee.UploadFile) ([]map[string]any, error) {
	input, err := a.input(input)
	if err != nil {
		return nil, err
	}
	uploader, ok := a.asker.(abeeTodoAgentUploader)
	if !ok {
		return nil, fmt.Errorf("Abee TODO job expert does not support resource upload")
	}
	return uploader.UploadFiles(ctx, input, files)
}
