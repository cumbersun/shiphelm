package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"github.com/zeromicro/go-zero/core/logx"
)

func (p *abeeDailySummaryProcessor) twoPhaseDaily(job repo.AbeeDailySummaryJob) bool {
	return p.todoStatus != nil && p.deliveryClock != "" &&
		(job.RunKind == "daily" || job.RunKind == "debug" && p.queuedDebug)
}

func (p *abeeDailySummaryProcessor) stageDailyDraft(ctx context.Context, job repo.AbeeDailySummaryJob, prepared AbeeDailyPreparedPublication, reason string) error {
	store, ok := p.deliveries.(repo.AbeeDailyTwoPhaseDeliveryRepository)
	if !ok {
		return fmt.Errorf("two-phase daily draft repository is unavailable")
	}
	due, queued, err := abeeDailyQueuedDeliveryTime(job, p.deliveryClock, p.queuedDebug)
	if job.RunKind == "debug" && p.queuedDebug && p.debugInterval > 0 {
		buffer := p.debugBuffer
		if buffer == 0 {
			buffer = 5 * time.Minute
		}
		due, queued, err = job.WindowEnd.Add(buffer), true, nil
		if !p.debugStopAt.IsZero() && (!time.Now().Before(p.debugStopAt) || !due.Before(p.debugStopAt)) {
			return fmt.Errorf("recurring publication campaign has expired")
		}
	}
	if err != nil || !queued {
		return fmt.Errorf("two-phase daily requires scheduled publication")
	}
	card := prepared.CardContent
	if len(card) > 0 {
		card, err = labelAbeeDailyWindowCard(card, job.WindowStart, job.WindowEnd)
		if err != nil {
			return err
		}
		reason = ""
	}
	campaign := ""
	refs := prepared.ObjectReferences
	if p.objectStatus != nil {
		if job.RunKind == "debug" {
			campaign = p.objectStatus.campaign
		}
		refs, err = p.objectStatus.references(ctx, job, refs)
		if err != nil {
			return err
		}
	} else {
		refs = nil
	}
	var prior repo.AbeeDailyDeliveryDraft
	if len(job.DeliveryDraft) > 0 && json.Unmarshal(job.DeliveryDraft, &prior) != nil {
		return fmt.Errorf("invalid prior generation draft")
	}
	evidence := prepared.GenerationEvidence
	if prior.RegenerationCount > 0 {
		evidence = prior.GenerationEvidence
	}
	err = store.StageDraft(ctx, job, repo.AbeeDailyDeliveryDraft{GenerationEvidence: evidence, RegenerationCount: prior.RegenerationCount, RegenerationHistory: prior.RegenerationHistory, MentionNames: prepared.MentionNames, FactsLayout: len(prepared.DisplayFacts) > 0 || len(card) == 0, DisplayFacts: prepared.DisplayFacts, BodySources: prepared.BodySources, BodySourcesComplete: prepared.BodySourcesComplete, PreviousStateSnapshot: prepared.PreviousStateSnapshot, ObjectCampaignID: campaign, ObjectReferences: refs, Version: 2, BaseCard: card, StateSnapshot: prepared.StateSnapshot, NoPublishReason: reason}, due)
	if err == nil {
		logx.Infof("[abee-daily-summary] draft ready: job_id=%s chat_id=%s publish_at=%s", job.ID, job.ChatID, due.Format(time.RFC3339))
	}
	return err
}

// Only metadata and task GETs remain at the publication clock. There is no
// LLM call or regeneration here, including after a preparation retry.
func (p *abeeDailySummaryProcessor) deliverDailyDraft(ctx context.Context) (bool, error) {
	store, ok := p.deliveries.(repo.AbeeDailyTwoPhaseDeliveryRepository)
	if !ok {
		return false, fmt.Errorf("two-phase daily delivery repository is unavailable")
	}
	if p.sourceGate != nil {
		select {
		case p.sourceGate <- struct{}{}:
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
	releaseGate := sync.OnceFunc(func() {
		if p.sourceGate != nil {
			<-p.sourceGate
		}
	})
	defer releaseGate()
	if err := p.sourcePacer.waitResume(ctx); err != nil {
		return false, err
	}
	c, err := store.ClaimDraft(ctx)
	if err != nil || c == nil {
		return false, err
	}
	// Preserve the existing 14s non-source allowance; maximum preparation is
	// 44s, safely within the durable 90s claim lease. Caller deadlines still win.
	prepareBudget := 14*time.Second + dailyBodySourceCheckBudget(len(c.Draft.BodySources), p.bodySourceCheckCap)
	prepareCtx, cancel := context.WithTimeout(ctx, prepareBudget)
	defer cancel()
	var content, reason string
	var snapshot []byte
	var checked time.Time
	err = isolateAbeeDailyAttempt(func() error {
		var prepareErr error
		content, snapshot, checked, reason, prepareErr = p.prepareDailyDraft(prepareCtx, c)
		return prepareErr
	})
	cancel()
	releaseGate()
	if errors.Is(err, errDailySourceRegeneration) {
		regeneration, ok := p.deliveries.(repo.AbeeDailyRegenerationRepository)
		if !ok {
			return true, fmt.Errorf("daily source regeneration repository unavailable")
		}
		releaseCtx, release := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer release()
		if e := regeneration.RegenerateDraft(releaseCtx, *c); e != nil {
			_ = store.RetryDraft(releaseCtx, *c, repo.AbeeDailyRegenerationDeferred)
			return true, e
		}
		return true, nil
	}
	if err != nil {
		releaseCtx, release := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer release()
		code := "DELIVERY_PRECHECK_FAILED"
		if errors.Is(err, errDailySourceUnread) {
			code = "SOURCE_CHECK_DEFERRED"
		}
		if retryErr := store.RetryDraft(releaseCtx, *c, code); retryErr != nil {
			return true, fmt.Errorf("daily prepare failed (%v), retry release: %w", err, retryErr)
		}
		return true, fmt.Errorf("daily draft preparation deferred: job_id=%s: %w", c.Job.ID, err)
	}
	frozen, err := store.FreezeDraft(ctx, *c, content, snapshot, checked, reason)
	if err != nil {
		// Freeze may have committed before its response was lost. RetryDraft
		// only touches a still-owned draft with no intent; never reset UNKNOWN.
		releaseCtx, release := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer release()
		_ = store.RetryDraft(releaseCtx, *c, "DELIVERY_FREEZE_FAILED")
		return true, err
	}
	if frozen == nil {
		return true, nil
	}
	logx.Infof("[abee-daily-summary] final facts frozen: job_id=%s checked_at=%s", c.Job.ID, checked.Format(time.RFC3339Nano))
	sendCtx, stopSend := context.WithTimeout(ctx, 20*time.Second)
	defer stopSend()
	messageID, err := p.sender.SendMessageWithUUID(sendCtx, frozen.ChatID, "chat_id", "interactive", frozen.Content, frozen.IntentID)
	if err != nil {
		var refusal *larkopenapi.MessageRateLimitError
		if errors.As(err, &refusal) {
			if retry, ok := p.deliveries.(repo.AbeeDailyRejectedSendRepository); ok {
				delay := time.Duration(refusal.RetryAfterSeconds) * time.Second
				if delay < time.Minute {
					delay = time.Minute
				}
				releaseCtx, release := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
				defer release()
				if e := retry.RetryRejectedSend(releaseCtx, *frozen, time.Now().Add(delay)); e != nil {
					return true, fmt.Errorf("record daily rate-limit refusal: %w", e)
				}
				return true, fmt.Errorf("daily rate limited; durable retry scheduled")
			}
		}
		return true, fmt.Errorf("frozen daily send is uncertain for job %s: %w", frozen.JobID, err)
	}
	// The remote receipt is already confirmed. Preserve it even if shutdown
	// cancelled the caller while the send completed; do not start another send.
	receiptCtx, stopReceipt := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer stopReceipt()
	if err = p.deliveries.MarkSent(receiptCtx, frozen.JobID, messageID); err != nil {
		return true, err
	}
	return true, nil
}

func (p *abeeDailySummaryProcessor) dailyPublicationGroup(ctx context.Context, job repo.AbeeDailySummaryJob) (string, error) {
	if p.history == nil || p.jobs == nil || job.Environment != p.environment || job.AppID != p.appID ||
		(p.formalTestChatID != "" && job.ChatID != p.formalTestChatID) {
		return "", fmt.Errorf("daily publication scope mismatch")
	}
	joined, err := dailyCurrentChatMembership(ctx, p.history, job.ChatID)
	if err != nil {
		return "", fmt.Errorf("daily publication membership unavailable: %w", err)
	}
	if !joined {
		return "", fmt.Errorf("daily publication bot no longer joined")
	}
	if job.GroupScope == "unbound" {
		if p.ordinary == nil || job.MembershipGeneration < 1 || job.MembershipJoinedAt == nil {
			return "", fmt.Errorf("ordinary publication qualifier unavailable")
		}
		ok, err := p.ordinary.OrdinaryDailyPublicationQualified(ctx, job, p.ordinaryMaxAge)
		if err != nil || !ok {
			return "", fmt.Errorf("ordinary publication scope changed: %v", err)
		}
		return fmt.Sprintf("ordinary/%d/%s", job.MembershipGeneration, job.MembershipJoinedAt.UTC().Format(time.RFC3339Nano)), nil
	}
	id, key, err := p.jobs.CreatorForChat(ctx, job.ChatID)
	if err != nil || id == "" || key == "" {
		return "", fmt.Errorf("daily publication binding unavailable")
	}
	return id + "/" + key, nil
}

func dailyCurrentChatMembership(ctx context.Context, history AbeeDailyHistoryReader, chatID string) (bool, error) {
	if reader, ok := history.(interface {
		IsInChat(context.Context, string) (bool, error)
	}); ok {
		return reader.IsInChat(ctx, chatID)
	}
	err := ensureAbeeCurrentMember(ctx, history, chatID)
	if errors.Is(err, ErrAbeeNotInChat) {
		return false, nil
	}
	return err == nil, err
}

func (p *abeeDailySummaryProcessor) prepareDailyDraft(ctx context.Context, c *repo.AbeeDailyDraftClaim) (string, []byte, time.Time, string, error) {
	fail := func(err error) (string, []byte, time.Time, string, error) { return "", nil, time.Time{}, "", err }
	before, err := p.dailyPublicationGroup(ctx, c.Job)
	if err != nil {
		return fail(err)
	}
	change, err := p.todoStatus.prepareForSources(ctx, c.Job, c.Draft.BodySources)
	if err != nil {
		return fail(fmt.Errorf("daily task status check: %w", err))
	}
	content := []byte(c.Draft.BaseCard)
	displayFacts, cardNote := c.Draft.DisplayFacts, ""
	if string(content) == "null" {
		content = nil
	}
	if len(content) > 0 {
		if c.Draft.Version != 2 {
			return fail(fmt.Errorf("legacy discussion draft has no source provenance; regenerate before publication"))
		}
		check := p.checkDailyBodySources(ctx, c.Draft)
		c.BodySourceCheck = &check
		logx.Infof("[abee-daily-summary] body source check: job_id=%s outcome=%s expected=%d checked=%d", c.Job.ID, check.Outcome, check.Expected, check.Checked)
		if check.Outcome == "changed" && c.CanRegenerate() {
			return fail(errDailySourceRegeneration)
		}
		if check.Outcome == "unverified" && len(check.UnreadMessageIDs) > 0 && c.Attempt > 0 && c.Attempt < abeeDailySourceCheckAttempts {
			return fail(errDailySourceUnread)
		}
		if check.Outcome != "verified" {
			displayFacts, cardNote = annotateDailySources(displayFacts, check)
		}
		if check.Outcome == "changed" {
			// Only structured conclusions can be separated from a changed source.
			c.DiscardDiscussionState = true
			content = nil
			if len(displayFacts) > 0 {
				content, err = newAbeeDailyFactsCard(c.Job)
				if err != nil {
					return fail(err)
				}
			}
		}
	}
	factsLayout := c.Draft.FactsLayout || len(c.Draft.DisplayFacts) > 0
	var liveObjects []repo.AbeeDailyObjectFact
	if len(change.changed) > 0 && !factsLayout {
		content, err = appendAbeeDailyTodoStatusCard(content, c.Job.LocalDate, c.Job.ChatID, change.changed)
		if err != nil {
			return fail(err)
		}
		content, err = labelAbeeDailyWindowCard(content, c.Job.WindowStart, c.Job.WindowEnd)
		if err != nil {
			return fail(err)
		}
	}
	if p.objectStatus != nil {
		var changed []repo.AbeeDailyObjectFact
		c.ObjectSnapshot, changed, err = p.objectStatus.prepare(ctx, c.Job, c.Draft.ObjectReferences)
		if err != nil {
			return fail(err)
		}
		liveObjects, err = dailyObjectPublicationFacts(c.ObjectSnapshot, changed, len(content) > 0)
		if err != nil {
			return fail(err)
		}
		// Keep legacy cards' explicit fresh-status block: they have no
		// structured associations with which to replace historical prose.
		// Structured cards below decide inline support vs business transition.
		changed = liveObjects
		if len(changed) > 0 && !factsLayout {
			content, err = appendAbeeDailyObjectStatusCard(content, c.Job, changed)
			if err == nil {
				content, err = labelAbeeDailyWindowCard(content, c.Job.WindowStart, c.Job.WindowEnd)
			}
			if err != nil {
				return fail(err)
			}
		}
	}

	if factsLayout && (len(content) > 0 || len(change.changed) > 0 || len(liveObjects) > 0) {
		if len(content) == 0 {
			content, err = newAbeeDailyFactsCard(c.Job)
			if err != nil {
				return fail(err)
			}
		}

		content, err = composeAbeeDailyFactsCard(content, displayFacts, change.current, change.changed, liveObjects, c.Draft.MentionNames)
		if err != nil {
			return fail(err)
		}
	}
	// Composition rewrites the footer, so the note goes on last. It describes
	// the discussion and is absent when only live states remain.
	if cardNote != "" && len(content) > 0 && (!c.DiscardDiscussionState || len(displayFacts) > 0) {
		content, err = appendDailyCardNote(content, cardNote)
		if err != nil {
			return fail(err)
		}
	}

	after, err := p.dailyPublicationGroup(ctx, c.Job)
	if err != nil {
		return fail(err)
	}
	if before != after {
		return fail(fmt.Errorf("daily group changed during task checks"))
	}
	if err = ctx.Err(); err != nil {
		return fail(err)
	}
	reason := ""
	if len(content) == 0 {
		reason = c.Draft.NoPublishReason
		if c.DiscardDiscussionState {
			reason = repo.AbeeDailyNoVisibleChange
		}
	}
	return string(content), change.snapshot, time.Now().UTC(), reason, nil
}
