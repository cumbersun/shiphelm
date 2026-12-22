package taskengine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

type CommentTarget struct {
	CommentID       string `json:"commentId"`
	CommentRevision int64  `json:"commentRevision"`
}

type AIConfidence string

const (
	AIConfidenceHigh   AIConfidence = "HIGH"
	AIConfidenceMedium AIConfidence = "MEDIUM"
	AIConfidenceLow    AIConfidence = "LOW"
)

type AIEvidence struct {
	SourceType  string `json:"sourceType"`
	ReferenceID string `json:"referenceId"`
	Quote       string `json:"quote"`
}

type AISignal struct {
	Type          SignalType   `json:"type"`
	State         SignalState  `json:"state"`
	Subject       string       `json:"subject"`
	RelatedPerson string       `json:"relatedPerson"`
	ExpectedDate  *string      `json:"expectedDate"`
	Confidence    AIConfidence `json:"confidence"`
	Evidence      []AIEvidence `json:"evidence"`
}

type AIProgress struct {
	State         string `json:"state"`
	RemainingWork string `json:"remainingWork"`
}

type AIScheduleRequest struct {
	RequestedStartAt *string      `json:"requestedStartAt"`
	RequestedEndAt   *string      `json:"requestedEndAt"`
	Reason           string       `json:"reason"`
	Confidence       AIConfidence `json:"confidence"`
	Evidence         []AIEvidence `json:"evidence"`
}

type AIContext struct {
	SchemaVersion       string             `json:"schemaVersion"`
	AnalysisReason      string             `json:"analysisReason,omitempty"`
	TargetComment       CommentTarget      `json:"targetComment"`
	AffectedWorkItemIDs []string           `json:"affectedWorkItemIds"`
	Signals             []AISignal         `json:"signals"`
	Progress            *AIProgress        `json:"progress"`
	ScheduleRequest     *AIScheduleRequest `json:"scheduleRequest"`
}

func ValidateAffectedWorkItems(ids []string, whitelist map[string]struct{}) error {
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			return errors.New("affected work item ID is required")
		}
		if _, duplicate := seen[id]; duplicate {
			return fmt.Errorf("affected work item %q is duplicated", id)
		}
		if _, allowed := whitelist[id]; !allowed {
			return fmt.Errorf("affected work item %q is not present in latest context", id)
		}
		seen[id] = struct{}{}
	}
	return nil
}

// DecodeAIResponse 校验新模型响应的判定理由；历史指标由 DecodeAIContext 兼容读取。
func DecodeAIResponse(raw []byte, target CommentTarget, evidenceWhitelist map[string]struct{}) (AIContext, error) {
	result, err := DecodeAIContext(raw, target, evidenceWhitelist)
	if err != nil {
		return AIContext{}, err
	}
	if strings.TrimSpace(result.AnalysisReason) == "" {
		return AIContext{}, errors.New("AI context analysisReason is required")
	}
	return result, nil
}

// DecodeAIContext 校验 AI 指标，兼容不含 analysisReason 的历史结果。
// 即使网关支持 JSON Schema，也必须核对目标评论、枚举和证据 ID；格式正确不等于业务有效。
func DecodeAIContext(raw []byte, target CommentTarget, evidenceWhitelist map[string]struct{}) (AIContext, error) {
	var result AIContext
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return AIContext{}, fmt.Errorf("decode AI context: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return AIContext{}, errors.New("AI context contains trailing JSON")
	}
	if result.SchemaVersion != "ai-context.v1" || result.TargetComment != target {
		return AIContext{}, errors.New("AI context target does not match requested comment")
	}
	for _, signal := range result.Signals {
		if !validAISignal(signal) {
			return AIContext{}, fmt.Errorf("invalid AI signal %q", signal.Type)
		}
		if err := validateEvidence(signal.Evidence, evidenceWhitelist); err != nil {
			return AIContext{}, err
		}
	}
	if result.ScheduleRequest != nil {
		if !validConfidence(result.ScheduleRequest.Confidence) {
			return AIContext{}, errors.New("invalid schedule request confidence")
		}
		if err := validateEvidence(result.ScheduleRequest.Evidence, evidenceWhitelist); err != nil {
			return AIContext{}, err
		}
	}
	return result, nil
}

// RuleSignals 将 AI 协议转换成规则引擎输入，不在这里生成最终行动建议。
// 独立的 scheduleRequest 会补成排期调整信号，已有同类型信号时不重复添加。
func (result AIContext) RuleSignals() []Signal {
	signals := make([]Signal, 0, len(result.Signals)+1)
	for _, item := range result.Signals {
		evidenceIDs := make([]string, 0, len(item.Evidence))
		for _, evidence := range item.Evidence {
			evidenceIDs = append(evidenceIDs, evidence.ReferenceID)
		}
		expectedDate := ""
		if item.ExpectedDate != nil {
			expectedDate = *item.ExpectedDate
		}
		signals = append(signals, Signal{
			Type: item.Type, State: item.State, Subject: item.Subject, RelatedPerson: item.RelatedPerson,
			ExpectedDate: expectedDate, Confidence: confidenceScore(item.Confidence), EvidenceIDs: evidenceIDs,
		})
	}
	if result.ScheduleRequest != nil && !hasSignalType(signals, SignalScheduleChangeRequest) {
		evidenceIDs := make([]string, 0, len(result.ScheduleRequest.Evidence))
		for _, evidence := range result.ScheduleRequest.Evidence {
			evidenceIDs = append(evidenceIDs, evidence.ReferenceID)
		}
		expectedDate := ""
		if result.ScheduleRequest.RequestedEndAt != nil {
			expectedDate = *result.ScheduleRequest.RequestedEndAt
		} else if result.ScheduleRequest.RequestedStartAt != nil {
			expectedDate = *result.ScheduleRequest.RequestedStartAt
		}
		signals = append(signals, Signal{
			Type: SignalScheduleChangeRequest, State: SignalActive, Subject: result.ScheduleRequest.Reason,
			ExpectedDate: expectedDate, Confidence: confidenceScore(result.ScheduleRequest.Confidence), EvidenceIDs: evidenceIDs,
		})
	}
	return signals
}

func hasSignalType(signals []Signal, signalType SignalType) bool {
	for _, signal := range signals {
		if signal.Type == signalType {
			return true
		}
	}
	return false
}

func validAISignal(signal AISignal) bool {
	switch signal.Type {
	case SignalExplicitBlocker, SignalPossibleBlocker, SignalBlockerResolved, SignalClaimedComplete, SignalScheduleChangeRequest,
		SignalType("PROGRESS_UPDATE"), SignalType("REQUIREMENT_IMPACT"):
	default:
		return false
	}
	return (signal.State == SignalActive || signal.State == SignalResolved) && validConfidence(signal.Confidence)
}

func validConfidence(value AIConfidence) bool {
	return value == AIConfidenceHigh || value == AIConfidenceMedium || value == AIConfidenceLow
}

func validateEvidence(items []AIEvidence, whitelist map[string]struct{}) error {
	for _, item := range items {
		switch item.SourceType {
		case "WORK_ITEM_COMMENT", "REQUIREMENT_COMMENT", "ABEE_REPLY":
		default:
			return fmt.Errorf("invalid AI evidence source %q", item.SourceType)
		}
		if strings.TrimSpace(item.ReferenceID) == "" {
			return errors.New("AI evidence reference ID is required")
		}
		if _, exists := whitelist[item.ReferenceID]; !exists {
			return fmt.Errorf("AI evidence %q is not present in latest context", item.ReferenceID)
		}
	}
	return nil
}

func confidenceScore(value AIConfidence) float64 {
	switch value {
	case AIConfidenceHigh:
		return 0.9
	case AIConfidenceMedium:
		return 0.7
	default:
		return 0.5
	}
}
