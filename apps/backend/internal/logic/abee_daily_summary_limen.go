package logic

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
)

// NewAbeeDailySummaryLimenClient uses a dedicated Limen expert mode. That
// expert must bind abee-daily-summary and expose no Codrive write tools.
func NewAbeeDailySummaryLimenClient(conf config.Config) (*larkabee.ServerClient, error) {
	expertKey := strings.TrimSpace(conf.Limen.DailySummaryExpertKey)
	if expertKey == "" {
		return nil, fmt.Errorf("Limen.DailySummaryExpertKey is required for isolated Abee summary runs")
	}
	return larkabee.NewServerClient(larkabee.ServerClientConfig{
		CancelOnDisconnect: true,
		RunBudget:          abeeInferenceBudget(conf),
		SandboxBaseURL:     conf.Limen.SandboxBaseURL,
		BaseURL:            conf.Limen.BaseURL,
		AssistantID:        conf.Limen.AssistantID,
		ModelName:          conf.Limen.ModelName,
		ExpertKey:          expertKey,
		LimenToken:         conf.Limen.Token,
		RequireUserSession: true,
	}, nil)
}

// NewAbeeDailyOrdinarySummaryLimenClient carries no Codrive identity. Its
// dedicated online expert must expose only local file reading; Backend accepts
// its structured answer only after checking the run snapshot for forbidden
// tool calls. Per-author Codrive verification uses its separate delegated run.
type abeeDailyOrdinarySummaryLimenClient struct {
	server     *larkabee.ServerClient
	textServer *larkabee.ServerClient
	owner      string
}

func (c *abeeDailyOrdinarySummaryLimenClient) UploadFiles(ctx context.Context, input larkabee.AskInput, files []larkabee.UploadFile) ([]map[string]any, error) {
	if c == nil || c.server == nil || c.owner == "" || strings.TrimSpace(input.UserID) != "" || strings.TrimSpace(input.SessionToken) != "" {
		return nil, fmt.Errorf("ordinary summary upload requires scoped non-human owner and no Codrive identity")
	}
	input.UserID = c.owner
	return c.server.UploadFiles(ctx, input, files)
}

func (c *abeeDailyOrdinarySummaryLimenClient) AskWithSnapshot(ctx context.Context, input larkabee.AskInput) (string, []map[string]any, error) {
	if strings.TrimSpace(input.UserID) != "" || strings.TrimSpace(input.SessionToken) != "" {
		return "", nil, fmt.Errorf("ordinary Abee summary cannot use a Codrive user identity")
	}
	if c.owner == "" {
		return "", nil, fmt.Errorf("ordinary Abee summary requires a scoped non-human job owner")
	}
	input.UserID = c.owner
	server := c.server
	if len(input.Files) == 0 && c.textServer != nil {
		server = c.textServer
	}
	return server.AskWithSnapshot(ctx, input)
}

// ForJob assigns only a Limen namespace, never a Codrive account/session.
func (c *abeeDailyOrdinarySummaryLimenClient) ForJob(job repo.AbeeDailySummaryJob) (abeeDailySummaryAsker, error) {
	if c == nil || c.server == nil || job.ID == "" || job.Environment == "" || job.AppID == "" || job.ChatID == "" || job.GroupScope != "unbound" || job.MembershipGeneration < 1 || job.MembershipJoinedAt == nil || job.MembershipJoinedAt.IsZero() || (job.RunKind != "daily" && !(job.Environment == "test" && job.RunKind == "debug" && job.DebugRunID != "")) {
		return nil, fmt.Errorf("ordinary summary requires exact frozen job scope")
	}
	raw, err := json.Marshal([]any{job.Environment, job.AppID, job.ChatID, job.ID, job.MembershipGeneration, job.MembershipJoinedAt.UTC()})
	if err != nil {
		return nil, err
	}
	return &abeeDailyOrdinarySummaryLimenClient{server: c.server, textServer: c.textServer, owner: fmt.Sprintf("codrive-abee-ordinary-daily-%x", sha256.Sum256(raw))}, nil
}

func NewAbeeDailyOrdinarySummaryLimenClient(conf config.Config) (*abeeDailyOrdinarySummaryLimenClient, error) {
	expertKey := strings.TrimSpace(conf.Limen.DailySummaryOrdinaryExpertKey)
	if expertKey == "" || strings.TrimSpace(conf.Limen.Token) == "" {
		return nil, fmt.Errorf("ordinary Abee summary requires dedicated expert key and Limen platform token")
	}
	server, err := larkabee.NewServerClient(larkabee.ServerClientConfig{
		CancelOnDisconnect: true,
		RunBudget:          abeeInferenceBudget(conf),
		SandboxBaseURL:     conf.Limen.SandboxBaseURL,
		BaseURL:            conf.Limen.BaseURL, AssistantID: conf.Limen.AssistantID,
		ModelName: conf.Limen.ModelName, ExpertKey: expertKey, LimenToken: conf.Limen.Token,
	}, nil)
	if err != nil {
		return nil, err
	}
	var textServer *larkabee.ServerClient
	if textKey := strings.TrimSpace(conf.Limen.DailySummaryOrdinaryTextExpertKey); textKey != "" {
		textServer, err = larkabee.NewServerClient(larkabee.ServerClientConfig{
			CancelOnDisconnect: true,
			RunBudget:          abeeInferenceBudget(conf),
			SandboxBaseURL:     conf.Limen.SandboxBaseURL,
			BaseURL:            conf.Limen.BaseURL, AssistantID: conf.Limen.AssistantID,
			ModelName: conf.Limen.ModelName, ExpertKey: textKey, LimenToken: conf.Limen.Token,
		}, nil)
		if err != nil {
			return nil, err
		}
	}
	return &abeeDailyOrdinarySummaryLimenClient{server: server, textServer: textServer}, nil
}

// NewAbeeDailyVerifyLimenClient creates an isolated, read-only expert client.
// Every request must supply the source author's delegated session; the shared
// Limen credential only authenticates Backend to Limen and cannot query Codrive.
func NewAbeeDailyVerifyLimenClient(conf config.Config) (*larkabee.ServerClient, error) {
	expertKey := strings.TrimSpace(conf.Limen.DailyVerifyExpertKey)
	if expertKey == "" {
		return nil, fmt.Errorf("Limen.DailyVerifyExpertKey is required for per-author verification")
	}
	return larkabee.NewServerClient(larkabee.ServerClientConfig{
		CancelOnDisconnect: true,
		RunBudget:          abeeInferenceBudget(conf),
		SandboxBaseURL:     conf.Limen.SandboxBaseURL,
		BaseURL:            conf.Limen.BaseURL,
		AssistantID:        conf.Limen.AssistantID,
		ModelName:          conf.Limen.ModelName,
		ExpertKey:          expertKey,
		LimenToken:         conf.Limen.Token,
		RequireUserSession: true,
	}, nil)
}

// The editor has no delegated user session and no Codrive tools.
func NewAbeeDailyEditorLimenClient(conf config.Config) (*larkabee.ServerClient, error) {
	key := strings.TrimSpace(conf.Limen.DailySummaryEditorExpertKey)
	if key == "" {
		return nil, fmt.Errorf("Limen.DailySummaryEditorExpertKey is required")
	}
	return larkabee.NewServerClient(larkabee.ServerClientConfig{CancelOnDisconnect: true, RunBudget: abeeInferenceBudget(conf), SandboxBaseURL: conf.Limen.SandboxBaseURL, BaseURL: conf.Limen.BaseURL, AssistantID: conf.Limen.AssistantID, ModelName: conf.Limen.ModelName, ExpertKey: key, LimenToken: conf.Limen.Token}, nil)
}
