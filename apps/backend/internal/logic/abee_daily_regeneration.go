package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

// Refresh only the durable original evidence set. A later edit can cancel an
// otherwise unchanged fact, so all original evidence returns to independent
// generation/review; selecting just the edited fact's citations is unsafe.
// This runs in generation, never in the final metadata-only send phase.
func refreshDailyRegenerationEvidence(ctx context.Context, reader dailyBodySourceReader, job repo.AbeeDailySummaryJob, raw json.RawMessage, asOf time.Time) (AbeeDailyCollection, error) {
	var collection AbeeDailyCollection
	fail := func() (AbeeDailyCollection, error) {
		return AbeeDailyCollection{}, fmt.Errorf("daily regeneration evidence unavailable or outside original scope")
	}
	if reader == nil || json.Unmarshal(raw, &collection) != nil || len(collection.Messages) == 0 || !job.WindowStart.Before(job.WindowEnd) || asOf.Before(job.WindowEnd) {
		return fail()
	}
	count := len(collection.Messages) + len(collection.ContextMessages) + len(collection.RecentContextMessages)
	if count > 1000 {
		return fail()
	}
	containers := map[string]bool{}
	for _, m := range append(append([]larkopenapi.ChatMessage(nil), collection.Messages...), collection.ContextMessages...) {
		if m.ChatID == job.ChatID && m.MsgType == "merge_forward" && m.UpperMessageID == "" {
			containers[m.MessageID] = true
		}
	}
	for _, m := range collection.Messages {
		created, e := parseAbeeMessageTime(m.CreateTime)
		if e != nil {
			return fail()
		}
		stamp := created
		if m.UpdateTime != "" && m.UpdateTime != "0" {
			stamp, e = parseAbeeMessageTime(m.UpdateTime)
			if e != nil || stamp.Before(created) {
				return fail()
			}
		}
		if m.ChatID != job.ChatID || stamp.Before(job.WindowStart) || !stamp.Before(job.WindowEnd) {
			return fail()
		}
	}
	cache := map[string][]larkopenapi.ChatMessage{}
	changed := map[string]bool{}
	refresh := func(rows []larkopenapi.ChatMessage) error {
		for i, old := range rows {
			if old.MessageID == "" || old.ChatID != job.ChatID && (old.UpperMessageID == "" || !containers[old.UpperMessageID]) {
				return fmt.Errorf("source scope mismatch")
			}
			lookup := old.MessageID
			if old.UpperMessageID != "" {
				lookup = old.UpperMessageID
			}
			current, ok := cache[lookup]
			if !ok {
				readCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
				var err error
				current, err = reader.GetMessageContents(readCtx, lookup)
				cancel()
				if err != nil {
					return err
				}
				cache[lookup] = current
			}
			var found *larkopenapi.ChatMessage
			for n := range current {
				if current[n].MessageID == old.MessageID && current[n].UpperMessageID == old.UpperMessageID {
					if found != nil {
						return fmt.Errorf("duplicate current source")
					}
					found = &current[n]
				}
			}
			if found == nil || found.ChatID != old.ChatID || found.CreateTime != old.CreateTime || found.Sender != old.Sender || found.RootID != old.RootID || found.ParentID != old.ParentID || found.ThreadID != old.ThreadID {
				return fmt.Errorf("current source identity changed")
			}
			created, err := parseAbeeMessageTime(found.CreateTime)
			if err != nil || created.After(asOf) {
				return fmt.Errorf("invalid source creation time")
			}
			if found.UpdateTime != "" && found.UpdateTime != "0" {
				updated, err := parseAbeeMessageTime(found.UpdateTime)
				if err != nil || updated.Before(created) || updated.After(asOf) {
					return fmt.Errorf("invalid source update time")
				}
			}
			if old.Deleted && !found.Deleted {
				return fmt.Errorf("recalled source cannot resurrect")
			}
			oldVersion, e1 := abeeTodoMessageVersion(old)
			newVersion, e2 := abeeTodoMessageVersion(*found)
			if e1 != nil || e2 != nil {
				return fmt.Errorf("invalid source version")
			}
			changed[old.UpperMessageID+"\x00"+old.MessageID] = oldVersion != newVersion
			rows[i] = *found
		}
		return nil
	}
	for _, rows := range [][]larkopenapi.ChatMessage{collection.Messages, collection.ContextMessages, collection.RecentContextMessages} {
		if err := refresh(rows); err != nil {
			return fail()
		}
	}
	collection.Corrections = nil
	filter := func(rows []larkopenapi.ChatMessage) []larkopenapi.ChatMessage {
		kept := make([]larkopenapi.ChatMessage, 0, len(rows))
		for _, m := range rows {
			if changed[m.UpperMessageID+"\x00"+m.MessageID] || m.UpperMessageID != "" && changed["\x00"+m.UpperMessageID] {
				collection.Corrections = append(collection.Corrections, m)
			} else {
				kept = append(kept, m)
			}
		}
		return kept
	}
	collection.Messages = filter(collection.Messages)
	collection.ContextMessages = filter(collection.ContextMessages)
	collection.RecentContextMessages = filter(collection.RecentContextMessages)
	return collection, nil
}

var errDailySourceRegeneration = errors.New("daily source revision needs independent regeneration")
var errDailySourceUnread = errors.New("daily sources could not be read again yet")

func (p *abeeDailySummaryProcessor) regenerationCollection(ctx context.Context, job repo.AbeeDailySummaryJob, collect func() (AbeeDailyCollection, error)) (AbeeDailyCollection, error) {
	if len(job.DeliveryDraft) == 0 {
		return collect()
	}
	var draft repo.AbeeDailyDeliveryDraft
	if json.Unmarshal(job.DeliveryDraft, &draft) != nil {
		return AbeeDailyCollection{}, fmt.Errorf("invalid regeneration draft")
	}
	if draft.RegenerationCount == 0 {
		return collect()
	}
	reader, ok := p.history.(dailyBodySourceReader)
	if !ok {
		return AbeeDailyCollection{}, fmt.Errorf("regeneration reader unavailable")
	}
	return refreshDailyRegenerationEvidence(ctx, reader, job, draft.GenerationEvidence, time.Now())
}

const dailyCorrectionInstruction = "\nsource_corrections是本窗口原来源在成稿后发生的真实更正或撤回，只用来否定过期结论、识别对其他事项的取消或依赖影响；不作为本窗口新增事实或可发布来源，不推断更正以前的旧内容。只保留messages中仍有完整证据且未受更正影响的独立事项；不能因为另一事项更正而遗漏它。新版本的新增安排由所属后续窗口处理。\n"

func dailyCorrectionPrompt(input AbeeDailySummaryInput) string {
	if len(input.correctionMessages) == 0 {
		return ""
	}
	return dailyCorrectionInstruction
}
