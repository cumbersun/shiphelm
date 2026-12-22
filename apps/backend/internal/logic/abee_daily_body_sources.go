package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type dailyBodySourceReader interface {
	GetMessageContents(context.Context, string) ([]larkopenapi.ChatMessage, error)
}

func dailyBodySourceLimit(configured int) int {
	if configured == 0 {
		return 128
	}
	return configured
}

// Capture raw message evidence, including thread/forward context; model-selected
// citations cannot prove that the rest of a generated paragraph is unchanged.
func freezeDailyBodySources(messages []larkopenapi.ChatMessage, configured int) ([]repo.AbeeDailyBodySource, bool) {
	limit := dailyBodySourceLimit(configured)
	seen := map[string]string{}
	containers := map[string]larkopenapi.ChatMessage{}
	for _, m := range messages {
		if m.UpperMessageID == "" && m.MsgType == "merge_forward" {
			containers[m.MessageID] = m
		}
	}
	var sources []repo.AbeeDailyBodySource
	for _, m := range messages {
		v, err := abeeTodoMessageVersion(m)
		if err != nil || !strings.HasPrefix(m.MessageID, "om_") || !strings.HasPrefix(m.ChatID, "oc_") {
			return nil, false
		}
		if m.UpperMessageID != "" {
			if _, ok := containers[m.UpperMessageID]; !ok || m.MessageID == m.UpperMessageID {
				return nil, false
			}
		}
		identity := m.UpperMessageID + "\x00" + m.MessageID
		if old, ok := seen[identity]; ok {
			if old != v {
				return nil, false
			}
			continue
		}
		seen[identity] = v
		if limit < 1 || limit > 1000 || len(sources) >= limit {
			return nil, false
		}
		sources = append(sources, repo.AbeeDailyBodySource{ContainerMessageID: m.UpperMessageID, MessageID: m.MessageID, ChatID: m.ChatID, Version: v, Deleted: m.Deleted})
	}
	return sources, len(sources) > 0
}

// Four concurrent reads retain their individual two-second deadlines. Scale
// the total budget with the number of batches, within the configured cap.
func dailyBodySourceCheckBudget(count, configuredMax int) time.Duration {
	if configuredMax == 0 {
		configuredMax = 30
	}
	if configuredMax < 6 || configuredMax > 30 {
		return 0
	}
	budget := 6 * time.Second
	if count > 0 {
		budget += time.Duration((count-1)/4) * 2 * time.Second
	}
	cap := time.Duration(configuredMax) * time.Second
	if budget > cap {
		return cap
	}
	return budget
}

func (p *abeeDailySummaryProcessor) checkDailyBodySources(ctx context.Context, draft repo.AbeeDailyDeliveryDraft) repo.AbeeDailyBodySourceCheck {
	r := repo.AbeeDailyBodySourceCheck{Outcome: "unverified", Expected: len(draft.BodySources)}
	reader, ok := p.history.(dailyBodySourceReader)
	limit := dailyBodySourceLimit(p.bodySourceLimit)
	if !ok || !draft.BodySourcesComplete || len(draft.BodySources) == 0 || limit < 1 || limit > 1000 || len(draft.BodySources) > limit {
		r.CheckedAt = time.Now().UTC()
		return r
	}
	// Forwarded children are immutable snapshots of their own container.
	// Read that container once, never the current original message in its group.
	groups := map[string][]repo.AbeeDailyBodySource{}
	roots := map[string]bool{}
	for _, source := range draft.BodySources {
		if source.ContainerMessageID == "" {
			roots[source.MessageID] = true
		}
	}
	for _, source := range draft.BodySources {
		lookup := source.MessageID
		if source.ContainerMessageID != "" {
			if !roots[source.ContainerMessageID] || source.ContainerMessageID == source.MessageID {
				r.CheckedAt = time.Now().UTC()
				return r
			}
			lookup = source.ContainerMessageID
		}
		groups[lookup] = append(groups[lookup], source)
	}
	// This budget is separate from Task/Codrive checks and never runs a model.
	budget := dailyBodySourceCheckBudget(len(groups), p.bodySourceCheckCap)
	if budget == 0 {
		r.CheckedAt = time.Now().UTC()
		return r
	}
	checkCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	gate := make(chan struct{}, 4)
	var wg sync.WaitGroup
	var mu sync.Mutex
	unavailable := false
	unread, altered := map[string]bool{}, map[string]bool{}
	for lookup, batch := range groups {
		wg.Add(1)
		go func(lookup string, batch []repo.AbeeDailyBodySource) {
			defer wg.Done()
			rows, err := p.readDailyBodySource(checkCtx, gate, reader, lookup)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				unavailable = true
				for _, s := range batch {
					unread[s.MessageID] = true
				}
				return
			}
			for _, s := range batch {
				var source *larkopenapi.ChatMessage
				matches := 0
				for i := range rows {
					if rows[i].MessageID == s.MessageID && rows[i].UpperMessageID == s.ContainerMessageID {
						matches++
						source = &rows[i]
					}
				}
				if matches > 1 {
					unavailable = true
					unread[s.MessageID] = true
					continue
				}
				if source == nil || source.ChatID != s.ChatID || source.Deleted != s.Deleted {
					altered[s.MessageID] = true
					r.Checked++
					continue
				}
				// A source already recalled before generation contributes only a
				// tombstone. IM list/get may render that tombstone differently;
				// its identity and continued deletion, not hidden content, matter.
				if s.Deleted {
					r.Checked++
					continue
				}
				version, e := abeeTodoMessageVersion(*source)
				if e != nil {
					unavailable = true
					unread[s.MessageID] = true
					continue
				}
				if version != s.Version {
					altered[s.MessageID] = true
				}
				r.Checked++
			}
		}(lookup, batch)
	}
	wg.Wait()
	r.UnreadMessageIDs, r.ChangedMessageIDs = sortedDailySourceIDs(unread), sortedDailySourceIDs(altered)
	if len(altered) > 0 {
		r.Outcome = "changed"
	} else if !unavailable && r.Checked == r.Expected {
		r.Outcome = "verified"
	}
	r.CheckedAt = time.Now().UTC()
	return r
}

func sortedDailySourceIDs(ids map[string]bool) []string {
	return slices.Sorted(maps.Keys(ids))
}

// A refused read waits for Lark's next minute only while this check has time
// left; otherwise the caller retries the whole unsent draft later.
func (p *abeeDailySummaryProcessor) readDailyBodySource(ctx context.Context, gate chan struct{}, reader dailyBodySourceReader, id string) ([]larkopenapi.ChatMessage, error) {
	select {
	case gate <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-gate }()
	for {
		if err := p.sourcePacer.wait(ctx); err != nil {
			return nil, err
		}
		requestCtx, stop := context.WithTimeout(ctx, 2*time.Second)
		var rows []larkopenapi.ChatMessage
		err := isolateAbeeDailyAttempt(func() error {
			var readErr error
			rows, readErr = reader.GetMessageContents(requestCtx, id)
			return readErr
		})
		stop()
		if p.sourcePacer == nil || !larkopenapi.IsRateLimited(err) {
			return rows, err
		}
		p.sourcePacer.pause(time.Now())
	}
}

const (
	dailyUnreadFactNote  = "（发送前未能再次核对原消息）"
	dailyUnreadCardNote  = "*发送前未能再次核对原消息，内容以群内原消息为准。*"
	dailyChangedCardNote = "*部分结论的原消息已修改或撤回，未展示。*"
)

// annotateDailySources keeps every conclusion whose sources are not known to
// have changed. It marks conclusions whose sources could not be read again, or
// asks for one note on the whole card when no conclusion was confirmed.
func annotateDailySources(facts []repo.AbeeDailyDisplayFact, check repo.AbeeDailyBodySourceCheck) (kept []repo.AbeeDailyDisplayFact, cardNote string) {
	unread := map[string]bool{}
	for _, id := range check.UnreadMessageIDs {
		unread[id] = true
	}
	marked := 0
	for _, fact := range facts {
		if slices.ContainsFunc(fact.SourceMessageIDs, func(id string) bool { return slices.Contains(check.ChangedMessageIDs, id) }) {
			continue
		}
		if slices.ContainsFunc(fact.SourceMessageIDs, func(id string) bool { return unread[id] }) {
			fact.Conclusion += dailyUnreadFactNote
			marked++
		}
		kept = append(kept, fact)
	}
	if check.Outcome == "changed" {
		return kept, dailyChangedCardNote
	}
	if marked > 0 && marked < len(kept) {
		return kept, ""
	}
	for i := range kept {
		kept[i].Conclusion = strings.TrimSuffix(kept[i].Conclusion, dailyUnreadFactNote)
	}
	if marked > 0 || len(facts) == 0 || len(check.UnreadMessageIDs) == 0 {
		return kept, dailyUnreadCardNote
	}
	// Context messages outside every conclusion do not qualify the conclusions.
	return kept, ""
}

func appendDailyCardNote(content []byte, note string) ([]byte, error) {
	var card abeeDailyCard
	if err := json.Unmarshal(content, &card); err != nil || len(card.Elements) == 0 {
		return nil, fmt.Errorf("invalid daily card for source note")
	}
	last := &card.Elements[len(card.Elements)-1].Text
	if last.Content != "" {
		last.Content += "\n"
	}
	last.Content += note
	return json.Marshal(card)
}
