package logic

import (
	"context"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/repo"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"github.com/zeromicro/go-zero/core/logx"
)

// AbeeDailyVerifyDiagnostics contains counts and failure stages only. Never
// include message text, author identities, tool responses or session tokens.
type AbeeDailyVerifyDiagnostics struct {
	InvalidCoordinates                                                               int
	Authors, References, Verified, Linked, Denied, NotFound, Ambiguous               int
	Unavailable, IdentityErrors, SessionErrors, LimenErrors, ParseErrors, ToolErrors int
}

// GenerateAbeeDailyDraft joins complete, already collected group evidence with
// per-author read-only verification. It never sends to Lark or stores tokens.
// A single author whose identity/tool is unavailable remains unverified;
// another author's token is never used as fallback.
func GenerateAbeeDailyDraft(ctx context.Context, verifier abeeDailyVerifyAsker, summary abeeDailySummaryAsker, resolver larkabee.UserIdentityResolver, issuer larkabee.SessionIssuer, input AbeeDailySummaryInput) (AbeeDailySummaryResult, error) {
	return generateAbeeDailyDraft(ctx, verifier, summary, resolver, issuer, input, nil)
}

func generateAbeeDailyDraft(ctx context.Context, verifier abeeDailyVerifyAsker, summary abeeDailySummaryAsker, resolver larkabee.UserIdentityResolver, issuer larkabee.SessionIssuer, input AbeeDailySummaryInput, setPhase func(string) error, diagnostics ...func(AbeeDailyVerifyDiagnostics)) (AbeeDailySummaryResult, error) {
	input.VerifiedReferences = nil // only this function's reconciled author runs may set these
	if _, err := BuildAbeeDailySummaryPrompt(input); err != nil {
		return AbeeDailySummaryResult{}, err
	}
	if len(input.Messages) == 0 && len(input.RecalledMessageIDs) == 0 {
		if len(input.InputWarnings) > 0 {
			return AbeeDailySummaryResult{SchemaVersion: "2", Outcome: "incomplete", Items: []AbeeDailySummaryItem{}, InputWarnings: input.InputWarnings}, nil
		}
		return AbeeDailySummaryResult{SchemaVersion: "2", Outcome: "no_change", Items: []AbeeDailySummaryItem{}, InputWarnings: []string{}}, nil
	}

	groups, err := ExtractAbeeDailyAuthorRefs(input.Messages)
	if err != nil {
		return AbeeDailySummaryResult{}, fmt.Errorf("extract Abee daily author references: %w", err)
	}
	groups, err = MergeAbeeDailyDiscoveredReferences(input.Messages, groups, input.DiscoveredReferences)
	if err != nil {
		return AbeeDailySummaryResult{}, fmt.Errorf("merge Abee daily discovered references: %w", err)
	}
	var objects []repo.AbeeDailyObjectReference
	metrics := AbeeDailyVerifyDiagnostics{Authors: len(groups)}
	for _, group := range groups {
		metrics.References += len(group.References)
	}
	defer func() {
		if len(diagnostics) > 0 && diagnostics[0] != nil {
			diagnostics[0](metrics)
		}
	}()
	if len(groups) > 0 && (verifier == nil || resolver == nil || issuer == nil) {
		metrics.Unavailable = len(groups)
		for _, group := range groups {
			input.CodriveChecks = appendAbeeDailyUnverifiedChecks(input.CodriveChecks, group)
		}
	}
	// Codrive checks are an enrichment. If identity/session/tool setup is
	// unavailable, keep the original references unverified and continue the
	// group summary; never fail over to another author's credentials.
	if verifier != nil && resolver != nil && issuer != nil {
		verificationCtx, stopVerification, budgetErr := dailyEnrichmentContext(ctx, input.enrichmentMaxSeconds)
		if budgetErr != nil {
			return AbeeDailySummaryResult{}, budgetErr
		}
		defer stopVerification()
		verificationStarted := time.Now()
		if len(groups) > 0 && setPhase != nil {
			if err := setPhase("VERIFYING"); err != nil {
				return AbeeDailySummaryResult{}, err
			}
		}
		for index, group := range groups {
			if ctx.Err() != nil {
				return AbeeDailySummaryResult{}, ctx.Err()
			}
			if verificationCtx.Err() != nil {
				metrics.Unavailable++
				input.CodriveChecks = appendAbeeDailyUnverifiedChecks(input.CodriveChecks, group)
				continue
			}
			authorCtx, stopAuthor := dailyAuthorEnrichmentContext(verificationCtx, len(groups)-index)
			verifyTurn := larkabee.NewTurnContext(group.References[0].SourceMessageID, input.ChatID)
			verifyCtx := larkabee.WithTurnContext(authorCtx, verifyTurn)
			var result AbeeDailyVerifyResult
			err := isolateAbeeDailyAttempt(func() error {
				var callErr error
				result, callErr = VerifyAbeeDailyAuthorRefs(verifyCtx, verifier, resolver, issuer, group)
				return callErr
			})
			if err != nil {
				stopAuthor()
				var stageErr *abeeDailyVerifyStageError
				if errors.As(err, &stageErr) {
					switch stageErr.stage {
					case "identity":
						metrics.IdentityErrors++
					case "session":
						metrics.SessionErrors++
					case "limen":
						metrics.LimenErrors++
					case "parse":
						metrics.ParseErrors++
					}
				}
				if ctx.Err() != nil {
					return AbeeDailySummaryResult{}, ctx.Err()
				}
				input.CodriveChecks = appendAbeeDailyUnverifiedChecks(input.CodriveChecks, group)
				continue // unresolved author's references remain unverified
			}
			for _, row := range result.Results {
				check := AbeeDailyCodriveCheck{SourceMessageID: row.SourceMessageID, Reference: row.Reference, ObjectType: row.ObjectType, ObjectID: row.ObjectID, ObjectTitle: row.ObjectTitle, ObjectNo: row.ObjectNo, Status: row.Status, BugStatus: row.BugStatus, ObjectStatus: row.ObjectStatus, Schedule: row.Schedule}
				if row.Status == "verified" {
					if row.ObjectType == "requirement" || row.ObjectType == "work_item" {
						object, ok := dailyVerifiedSourceObject(group, row)
						if !ok {
							// The author lookup succeeded, but its coordinates cannot
							// identify a trackable source. Exclude all derived claims.
							if metrics.InvalidCoordinates == 0 {
								input.InputWarnings = append(input.InputWarnings, "部分 Codrive 对象未能核实，相关状态未纳入日报。")
							}
							metrics.InvalidCoordinates++
							input.CodriveChecks = append(input.CodriveChecks, AbeeDailyCodriveCheck{SourceMessageID: row.SourceMessageID, Reference: row.Reference, Status: "unverified"})
							continue
						}
						objects = append(objects, object)
					}
					metrics.Verified++
					ref := AbeeDailyReference{SourceMessageID: row.SourceMessageID, Reference: row.Reference}
					if input.verifiedObjectURL != nil {
						ref.URL = input.verifiedObjectURL(verifyCtx, row)
					}
					if ref.URL != "" {
						metrics.Linked++
						check.LinkAvailable = true
					}
					input.VerifiedReferences = append(input.VerifiedReferences, ref)
				} else if row.Status == "tool_error" {
					metrics.ToolErrors++
					check.Status = "unverified"
				} else if row.Status == "permission_denied" {
					metrics.Denied++
				} else if row.Status == "not_found" {
					metrics.NotFound++
				} else if row.Status == "ambiguous" {
					metrics.Ambiguous++
				}
				input.CodriveChecks = append(input.CodriveChecks, check)
			}
			stopAuthor()
		}
		stopVerification()
		if input.jobID != "" {
			logx.Infof("[abee-daily-summary] enrichment finished: job_id=%s stage=author-verification elapsed_ms=%d unavailable=%d invalid_coordinates=%d", input.jobID, time.Since(verificationStarted).Milliseconds(), metrics.Unavailable, metrics.InvalidCoordinates)
		}
	}
	if setPhase != nil {
		if err := setPhase("GENERATING"); err != nil {
			return AbeeDailySummaryResult{}, err
		}
	}
	result, err := generateAbeeDailyCandidate(ctx, summary, input)
	if (input.lastProcessingAttempt || abeeDailyEvidenceRejected(err)) && errors.Is(err, errOrdinaryEvidenceUpload) && ctx.Err() == nil {
		// Retry the full evidence on earlier claims unless the upstream rejected
		// the files themselves; that answer cannot change on retry. Otherwise use
		// the same disclosed source set for generation, editing and factual audit.
		logx.Errorf("[abee-daily-summary] using message evidence after upload failure: job_id=%s err=%v", input.jobID, err)
		input = input.withoutUnreadAttachments()
		result, err = generateAbeeDailyCandidate(ctx, summary, input)
	}
	if err == nil && input.reviewer != nil {
		result, err = ReviewAbeeDailySummary(ctx, input.reviewer, input, result)
		if result.Review != nil {
			logx.Infof("[abee-daily-summary] independent editor: chat_id=%s status=%s editor_status=%s audit_status=%s failure_stage=%s attempts=%d elapsed_ms=%d editor_ms=%d audit_ms=%d issue_count=%d audited_units=%d audited_claims=%d", input.ChatID, result.Review.Status, result.Review.EditorStatus, result.Review.AuditStatus, result.Review.FailureStage, result.Review.Attempts, result.Review.ElapsedMS, result.Review.EditorElapsedMS, result.Review.AuditElapsedMS, len(result.Review.Issues), result.Review.AuditedUnits, result.Review.AuditedClaims)
		}
	}
	// 审稿/核对没完成不拖垮整份日报：有可发原稿就照发；纯文本群的原稿只是空种子，
	// 改由撰稿专家直接生成一次。两种情况都带审稿未完成告警，卡片统一注明信息范围。
	// 仍没有可发内容时才报错，让本窗口按原节奏重试。
	if err == nil && result.Review != nil && result.Review.Status == "unavailable" && !abeeDailyPublishable(result) {
		review := result.Review
		direct := input
		direct.reviewer = nil
		var draft AbeeDailySummaryResult
		draft, err = generateAbeeDailyCandidate(ctx, summary, direct)
		if err == nil && abeeDailyPublishable(draft) {
			draft.Review = review
			if !containsAbeeDailyWarning(draft.InputWarnings, abeeDailyUnreviewedWarning) {
				draft.InputWarnings = append(draft.InputWarnings, abeeDailyUnreviewedWarning)
			}
			result = draft
		} else if err == nil {
			err = fmt.Errorf("daily editorial review incomplete: %s", review.FailureStage)
		}
	}
	if err == nil && result.Review != nil && result.Review.Status == "unavailable" {
		logx.Infof("[abee-daily-summary] publishing without independent review: job_id=%s chat_id=%s failure_stage=%s", input.jobID, input.ChatID, result.Review.FailureStage)
	}
	result.objectReferences = objects
	return result, err
}

func abeeDailyPublishable(result AbeeDailySummaryResult) bool {
	return result.Outcome == "changes" && strings.TrimSpace(result.CardBody) != ""
}

func containsAbeeDailyWarning(warnings []string, text string) bool {
	for _, w := range warnings {
		if w == text {
			return true
		}
	}
	return false
}

func (input AbeeDailySummaryInput) withoutUnreadAttachments() AbeeDailySummaryInput {
	input.Attachments = nil
	input.InputWarnings = append(append([]string{}, input.InputWarnings...), "本轮附件未能读取，日报仅依据可核实的群消息。")
	return input
}

func abeeDailyEditingSeed(input AbeeDailySummaryInput) AbeeDailySummaryResult {
	return AbeeDailySummaryResult{SchemaVersion: "2", Outcome: "no_change", Items: []AbeeDailySummaryItem{}, InputWarnings: append([]string{}, input.InputWarnings...)}
}

func generateAbeeDailyCandidate(ctx context.Context, summary abeeDailySummaryAsker, input AbeeDailySummaryInput) (AbeeDailySummaryResult, error) {
	if input.reviewer != nil && len(input.Attachments) == 0 {
		// The source-first editor selects and writes from the complete original
		// evidence, never from initial draft prose. For text-only windows, avoid
		// generating a discarded draft (and making its availability a dependency).
		// This empty editing seed is not publishable: the same independent final
		// factual audit must succeed below, or the window remains incomplete.
		// Attachments retain the initial generation's resource-coverage contract.
		return abeeDailyEditingSeed(input), nil
	}
	if input.GroupScope == "unbound" {
		return GenerateAbeeDailyOrdinarySummary(ctx, summary, input)
	}
	return GenerateAbeeDailySummary(ctx, summary, input)
}

func dailyVerifiedSourceObject(group AbeeDailyVerifyInput, row AbeeDailyVerification) (repo.AbeeDailyObjectReference, bool) {
	for _, source := range group.Messages {
		if source.MessageID != row.SourceMessageID {
			continue
		}
		version, err := abeeTodoMessageVersion(source)
		if err != nil {
			break
		}
		ref := repo.AbeeDailyObjectReference{
			SourceMessageID: source.MessageID, AuthorOpenID: group.AuthorLarkID, SourceVersion: version,
			Reference: row.Reference, ObjectType: row.ObjectType, ObjectID: row.ObjectID,
			ObjectTitle: row.ObjectTitle, SeenAt: time.Now().UTC(),
		}
		return ref, repo.ValidateDailyObjectReferences([]repo.AbeeDailyObjectReference{ref}) == nil
	}
	return repo.AbeeDailyObjectReference{}, false
}

func appendAbeeDailyUnverifiedChecks(checks []AbeeDailyCodriveCheck, group AbeeDailyVerifyInput) []AbeeDailyCodriveCheck {
	for _, ref := range group.References {
		checks = append(checks, AbeeDailyCodriveCheck{
			SourceMessageID: ref.SourceMessageID,
			Reference:       ref.Reference,
			Status:          "unverified",
		})
	}
	return checks
}

// abeeDailyEvidenceRejected reports an upload the runtime refused because of
// the files' format, encoding or size. Unlike transport, auth or capacity
// failures, retrying the same files returns the same answer.
func abeeDailyEvidenceRejected(err error) bool {
	var httpErr *larkabee.LimenHTTPError
	if !errors.As(err, &httpErr) {
		return false
	}
	switch httpErr.Status {
	case http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity:
		return true
	}
	return false
}
