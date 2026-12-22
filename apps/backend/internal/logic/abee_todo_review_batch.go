package logic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

type abeeTodoReviewLimitsKey struct{}
type abeeTodoReviewLimits struct{ Sources, Concurrency int }

func abeeTodoReviewMaxSources(ctx context.Context) int {
	l, _ := ctx.Value(abeeTodoReviewLimitsKey{}).(abeeTodoReviewLimits)
	if l.Sources > 0 {
		return l.Sources
	}
	return 6
}

// A single globally validated extraction precedes all audits. Root/reply,
// forwarded-message and explicit supplementary instruction families stay
// together, even when a family exceeds the soft pack limit. Every audit keeps
// the complete original window as read-only context for semantic cancellation,
// duplication and dependencies; only its own sources may produce verdicts.
func abeeTodoReviewPacks(e AbeeTodoEvidence, x AbeeTodoExtraction, limit int) [][]string {
	parent := map[string]string{}
	var find func(string) string
	find = func(id string) string {
		if parent[id] == "" {
			parent[id] = id
		}
		if parent[id] != id {
			parent[id] = find(parent[id])
		}
		return parent[id]
	}
	join := func(a, b string) {
		if a != "" && b != "" {
			parent[find(b)] = find(a)
		}
	}
	for _, s := range append(append([]AbeeTodoEvidenceSource(nil), e.Sources...), e.ContextSources...) {
		find(s.Handle)
		for _, v := range []string{s.RootID, s.ParentID, s.UpperMessageID, s.ThreadID} {
			join(s.Handle, v)
		}
	}
	for _, c := range x.Candidates {
		for _, s := range c.Supplements {
			join(c.SourceHandle, s.SourceHandle)
		}
	}
	for _, u := range x.TaskUpdates {
		join(u.SourceHandle, u.TargetSourceHandle)
	}
	families := map[string][]string{}
	order := []string{}
	for _, s := range e.Sources {
		k := find(s.Handle)
		if _, ok := families[k]; !ok {
			order = append(order, k)
		}
		families[k] = append(families[k], s.Handle)
	}
	var packs [][]string
	for _, k := range order {
		ids := families[k]
		if len(packs) == 0 || len(packs[len(packs)-1])+len(ids) > limit {
			packs = append(packs, []string{})
		}
		packs[len(packs)-1] = append(packs[len(packs)-1], ids...)
	}
	return packs
}

func abeeTodoReviewPack(e AbeeTodoEvidence, x AbeeTodoExtraction, ids []string, manifest []byte) (AbeeTodoEvidence, AbeeTodoExtraction, []byte, error) {
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	p := e
	p.Sources = nil
	p.ContextSources = append([]AbeeTodoEvidenceSource(nil), e.ContextSources...)
	p.parts = map[string][]string{}
	p.mentions = map[string]map[string]string{}
	p.sourceNavigation = map[string]larkopenapi.ChatMessage{}
	for _, s := range e.Sources {
		if wanted[s.Handle] {
			p.Sources = append(p.Sources, s)
			p.parts[s.Handle] = e.parts[s.Handle]
			p.mentions[s.Handle] = e.mentions[s.Handle]
		} else {
			p.ContextSources = append(p.ContextSources, s)
		}
	}
	for k, v := range e.sourceNavigation {
		p.sourceNavigation[k] = v
	}
	p.RetrySourceHandles = nil
	p.ReadOnlySourceHandles = nil
	xp := x
	xp.Coverage = []AbeeTodoCoverage{}
	xp.Candidates = []AbeeTodoExtractCandidate{}
	xp.TaskUpdates = nil
	for _, c := range x.Coverage {
		if wanted[c.SourceHandle] {
			xp.Coverage = append(xp.Coverage, c)
		}
	}
	for _, c := range x.Candidates {
		if wanted[c.SourceHandle] {
			xp.Candidates = append(xp.Candidates, c)
		}
	}
	for _, u := range x.TaskUpdates {
		if wanted[u.SourceHandle] {
			xp.TaskUpdates = append(xp.TaskUpdates, u)
		}
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(manifest, &m); err != nil {
		return p, xp, nil, err
	}
	m["sources"], _ = json.Marshal(p.Sources)
	m["context_sources"], _ = json.Marshal(p.ContextSources)
	raw, err := json.Marshal(m)
	return p, xp, raw, err
}

func reviewAbeeTodoBatches(ctx context.Context, reviewer abeeTodoAgentAsker, e AbeeTodoEvidence, x AbeeTodoExtraction, manifest []byte) (AbeeTodoReview, error) {
	parent := ctx
	ctx, cancel := newAbeeTodoStageContext(ctx)
	defer cancel()
	packs := abeeTodoReviewPacks(e, x, abeeTodoReviewMaxSources(ctx))
	l, _ := ctx.Value(abeeTodoReviewLimitsKey{}).(abeeTodoReviewLimits)
	n := l.Concurrency
	if n == 0 {
		n = 2
	}
	if n > len(packs) {
		n = len(packs)
	}
	type result struct {
		review AbeeTodoReview
		err    error
	}
	results := make([]result, len(packs))
	jobs := make(chan int, len(packs))
	for i := range packs {
		jobs <- i
	}
	close(jobs)
	var wg sync.WaitGroup
	for worker := 0; worker < n; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				if ctx.Err() != nil {
					results[i].err = ctx.Err()
					continue
				}
				pe, px, pm, err := abeeTodoReviewPack(e, x, packs[i], manifest)
				if err == nil {
					results[i].review, err = reviewAbeeTodoExtraction(ctx, reviewer, pe, px, pm, nil)
				}
				results[i].err = err
			}
		}()
	}
	wg.Wait()
	if parent.Err() != nil {
		return AbeeTodoReview{}, parent.Err()
	}
	out := AbeeTodoReview{SchemaVersion: x.SchemaVersion, PendingSources: map[string]string{}}
	digests := []string{}
	for i, r := range results {
		if r.err != nil {
			for _, id := range packs[i] {
				out.PendingSources[id] = "REVIEW_BATCH_FAILED"
			}
			digests = append(digests, "REVIEW_BATCH_FAILED")
			continue
		}
		out.Accepted = append(out.Accepted, r.review.Accepted...)
		out.ApprovedTaskUpdates = append(out.ApprovedTaskUpdates, r.review.ApprovedTaskUpdates...)
		out.DeferredCandidates = append(out.DeferredCandidates, r.review.DeferredCandidates...)
		out.Coverage = append(out.Coverage, r.review.Coverage...)
		out.Verdicts = append(out.Verdicts, r.review.Verdicts...)
		out.TaskUpdateVerdicts = append(out.TaskUpdateVerdicts, r.review.TaskUpdateVerdicts...)
		for id, code := range r.review.PendingSources {
			out.PendingSources[id] = code
		}
		covered := map[string]bool{}
		for _, row := range r.review.Coverage {
			covered[row.SourceHandle] = true
		}
		for _, id := range packs[i] {
			if !covered[id] && out.PendingSources[id] == "" {
				out.PendingSources[id] = "REVIEW_BATCH_FAILED"
			}
		}
		digests = append(digests, r.review.ResultDigest)
	}
	out.Ready = len(out.PendingSources) == 0 || len(out.Accepted) > 0 || len(out.ApprovedTaskUpdates) > 0
	raw, err := json.Marshal(struct {
		Extraction AbeeTodoExtraction
		Audits     []string
		Pending    map[string]string
	}{x, digests, out.PendingSources})
	if err != nil {
		return AbeeTodoReview{}, fmt.Errorf("marshal isolated audit receipts: %w", err)
	}
	h := sha256.Sum256(raw)
	out.ResultDigest = hex.EncodeToString(h[:])
	return out, nil
}
