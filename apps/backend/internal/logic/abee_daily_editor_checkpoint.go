package logic

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
	"github.com/zeromicro/go-zero/core/logx"
	"time"
)

type abeeDailyEditorCheckpointBinding struct {
	Store repo.AbeeDailyEditorCheckpointRepository
	Job   repo.AbeeDailySummaryJob
}

// The checkpoint is an editing proposal, not audit approval. Its entire request
// is hashed; the receipt always goes through today's complete machine validator.
type abeeDailyCheckpointReviewer struct {
	delegate       abeeDailySummaryAsker
	binding        *abeeDailyEditorCheckpointBinding
	key, lastReply string
	lastTrace      []map[string]any
	cached         *repo.AbeeDailyEditorCheckpoint
	ignoreCache    bool
	materialDigest string
}

func (r *abeeDailyCheckpointReviewer) AskWithSnapshot(ctx context.Context, ask larkabee.AskInput) (string, []map[string]any, error) {
	if r.key == "" {
		j := r.binding.Job
		b, _ := json.Marshal(struct {
			Version         string
			Job             repo.AbeeDailySummaryJob
			Prompt, Example string
			MaterialDigest  string
		}{"validated-editor-v2", repo.AbeeDailySummaryJob{ID: j.ID, Environment: j.Environment, AppID: j.AppID, ChatID: j.ChatID, GroupScope: j.GroupScope, LocalDate: j.LocalDate, MembershipGeneration: j.MembershipGeneration, MembershipJoinedAt: j.MembershipJoinedAt, RunKind: j.RunKind, DebugRunID: j.DebugRunID, WindowStart: j.WindowStart, WindowEnd: j.WindowEnd}, ask.Prompt, ask.OutputExample, r.materialDigest})
		r.key = fmt.Sprintf("%x", sha256.Sum256(b))
		if !r.ignoreCache {
			c, err := r.binding.Store.LoadEditorCheckpoint(ctx, j, r.key)
			if err != nil {
				logx.Errorf("[abee-daily-summary] editor checkpoint load unavailable: job_id=%s error_type=%T", j.ID, err)
			} else if c != nil {
				r.cached = c
				r.lastReply = c.Receipt
				var trace []map[string]any
				if json.Unmarshal([]byte(c.Trace), &trace) != nil {
					return "", nil, fmt.Errorf("invalid cached editor trace")
				}
				return c.Receipt, trace, nil
			}
		}
	}
	reply, snapshot, err := r.delegate.AskWithSnapshot(ctx, ask)
	if err == nil {
		r.lastReply = reply
		r.lastTrace = snapshot
	}
	return reply, snapshot, err
}

func (r *abeeDailyCheckpointReviewer) UploadFiles(ctx context.Context, ask larkabee.AskInput, files []larkabee.UploadFile) ([]map[string]any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	uploader, ok := r.delegate.(abeeDailySummaryFileUploader)
	if !ok {
		return nil, fmt.Errorf("daily editor attachment uploader unavailable")
	}
	return uploader.UploadFiles(ctx, ask, files)
}
func (r *abeeDailyCheckpointReviewer) save(ctx context.Context, report *AbeeDailyReviewReport) bool {
	if r == nil || report == nil || report.Status == "unavailable" || r.lastReply == "" {
		return false
	}
	if r.cached != nil {
		return true
	}
	trace, traceErr := abeeDailyEditorCheckpointTrace(r.lastTrace)
	if traceErr != nil {
		return false
	}
	receipt := repo.AbeeDailyEditorCheckpoint{Trace: trace, Receipt: abeeAgentJSONPayload(r.lastReply), Attempts: report.Attempts, ElapsedMS: report.ElapsedMS}
	ok, err := r.binding.Store.SaveEditorCheckpoint(ctx, r.binding.Job, r.key, receipt)
	if err != nil {
		logx.Errorf("[abee-daily-summary] editor checkpoint save unavailable: job_id=%s error_type=%T", r.binding.Job.ID, err)
	}
	if ok {
		logx.Infof("[abee-daily-summary] validated editor checkpoint saved: job_id=%s input_hash=%s", r.binding.Job.ID, r.key)
	}
	return ok && err == nil
}
func newAbeeDailyCheckpointReviewer(input AbeeDailySummaryInput, delegate abeeDailySummaryAsker) *abeeDailyCheckpointReviewer {
	b := input.editorCheckpoint
	if b == nil || b.Store == nil || b.Job.Environment != input.Environment || b.Job.ChatID != input.ChatID || !b.Job.WindowStart.Equal(input.WindowStart) || !b.Job.WindowEnd.Equal(input.WindowEnd) {
		return nil
	}
	// Uploaded file IDs can change between retries; bind the original typed
	// material bytes and source metadata instead of those transport IDs.
	material, _ := json.Marshal(input.Attachments)
	return &abeeDailyCheckpointReviewer{delegate: delegate, binding: b, materialDigest: fmt.Sprintf("%x", sha256.Sum256(material))}
}

type abeeDailyStageKey struct{}
type abeeDailyStageParent struct {
	parent context.Context
	budget time.Duration
}

func abeeDailyFinalAuditContext(ctx context.Context, checkpointReady bool) (context.Context, func(), bool) {
	s, ok := ctx.Value(abeeDailyStageKey{}).(abeeDailyStageParent)
	if !ok || !checkpointReady || s.budget <= 0 || s.parent.Err() != nil {
		return ctx, func() {}, false
	}
	end := time.Now().Add(s.budget)
	if upper, ok := s.parent.Deadline(); ok && upper.Before(end) {
		end = upper
	}
	next, cancel := context.WithDeadline(context.WithoutCancel(ctx), end)
	stop := context.AfterFunc(s.parent, cancel)
	return next, func() { stop(); cancel() }, true
}
func abeeDailyPublicationContext(ctx context.Context, result AbeeDailySummaryResult) context.Context {
	if result.checkpointAuditComplete {
		if s, ok := ctx.Value(abeeDailyStageKey{}).(abeeDailyStageParent); ok {
			return s.parent
		}
	}
	return ctx
}
func (p *abeeDailySummaryProcessor) bindEditorCheckpoint(input *AbeeDailySummaryInput, job repo.AbeeDailySummaryJob) {
	if store := abeeDailyEditorCheckpointStore(p.jobs); store != nil && p.reviewer != nil {
		input.editorCheckpoint = &abeeDailyEditorCheckpointBinding{Store: store, Job: job}
	}
}

func abeeDailyEditorCheckpointStore(jobs repo.AbeeDailySummaryJobRepository) repo.AbeeDailyEditorCheckpointRepository {
	if store, ok := jobs.(repo.AbeeDailyEditorCheckpointRepository); ok {
		return store
	}
	if scoped, ok := jobs.(interface {
		dailyEditorCheckpoints() repo.AbeeDailyEditorCheckpointRepository
	}); ok {
		return scoped.dailyEditorCheckpoints()
	}
	return nil
}

// Retain only the original trace fields checked by the read-only gate. No
// messages, reasoning, tool arguments, tool output, tokens or credentials.
func abeeDailyEditorCheckpointTrace(snapshot []map[string]any) (string, error) {
	if err := validateAbeeEvidenceReadToolCalls(snapshot, true); err != nil {
		return "", err
	}
	out := []map[string]any{}
	for _, m := range snapshot {
		if m["type"] == "ai" || m["type"] == "assistant" {
			v := map[string]any{"type": m["type"]}
			calls := []any{}
			for _, raw := range anyToolCalls(m) {
				c := raw.(map[string]any)
				calls = append(calls, map[string]any{"id": c["id"], "name": c["name"]})
			}
			if len(calls) > 0 {
				v["tool_calls"] = calls
			}
			out = append(out, v)
		} else if m["type"] == "tool" {
			out = append(out, map[string]any{"type": "tool", "tool_call_id": m["tool_call_id"]})
		}
	}
	b, err := json.Marshal(out)
	return string(b), err
}
