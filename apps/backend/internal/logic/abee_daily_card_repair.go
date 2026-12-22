package logic

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
)

const (
	dailyCardRepairUpdate   = "update"
	dailyCardRepairReplace  = "replace"
	dailyCardRepairMax      = 500
	dailyCardRepairInterval = 1500 * time.Millisecond
)

type dailyCardRepairMessenger interface {
	dailyBodySourceReader
	UpdateCard(ctx context.Context, messageID, content string) error
	RecallMessage(ctx context.Context, messageID string) error
	SendMessageWithUUID(ctx context.Context, receiveID, receiveIDType, msgType, content, intentID string) (string, error)
}

type dailyCardRepairResult struct{ Found, Repaired, Skipped, Failed int }

// dailyCardRepairDate is empty unless one exact past date and mode are configured.
func dailyCardRepairDate(c config.LarkAbeeConf) (time.Time, error) {
	if c.DailySummaryCardRepairDate == "" {
		return time.Time{}, nil
	}
	if c.DailySummaryCardRepairMode != dailyCardRepairUpdate && c.DailySummaryCardRepairMode != dailyCardRepairReplace {
		return time.Time{}, fmt.Errorf("daily card repair mode must be update or replace")
	}
	return time.ParseInLocation(time.DateOnly, c.DailySummaryCardRepairDate, abeeDailyZone)
}

// StartAbeeDailyCardRepairWorker makes one pass over the cards that replaced a
// finished summary with a notice. It never generates content and stays off
// until an exact date is configured.
func StartAbeeDailyCardRepairWorker(ctx context.Context, s *svc.ServiceContext) {
	if s == nil || s.Config.LarkAbee.DailySummaryCardRepairDate == "" {
		return
	}
	c, env := s.Config.LarkAbee, webhookEnvironment(s)
	date, err := dailyCardRepairDate(c)
	if err != nil || s.DefaultDB == nil || s.LarkAbeeOpenAPIClient == nil || !s.LarkAbeeOpenAPIClient.Ready() {
		logx.Errorf("[abee-daily-repair] disabled: invalid configuration, database or client")
		return
	}
	store := repo.NewAbeeDailyCardRepairRepository(s.DefaultDB, env, strings.TrimSpace(c.AppID))
	p := &abeeDailySummaryProcessor{history: s.LarkAbeeOpenAPIClient, sourcePacer: abeeDailySharedSourcePacer, bodySourceCheckCap: c.DailySummarySourceCheckMaxSeconds, bodySourceLimit: dailyBodySourceLimit(c.DailySummarySourceMaxMessages)}
	lease := larkAbeeDBLeaseStore{db: s.DefaultDB, name: "repair-" + abeeDailyLeaseNameForApp(env, c.AppID)}
	done := false
	go runLarkAbeeWithLease(ctx, lease, newLarkAbeeHolderID(), func(owned context.Context) error {
		if !done {
			r, err := p.repairDailyCards(owned, store, s.LarkAbeeOpenAPIClient, date, c.DailySummaryCardRepairMode, c.DailySummaryCardRepairChatIDs, dailyCardRepairInterval)
			logx.Infof("[abee-daily-repair] date=%s mode=%s found=%d repaired=%d skipped=%d failed=%d err=%v", c.DailySummaryCardRepairDate, c.DailySummaryCardRepairMode, r.Found, r.Repaired, r.Skipped, r.Failed, err)
			done = err == nil
		}
		<-owned.Done()
		return owned.Err()
	}, func(format string, args ...any) { logx.Infof(format, args...) })
}

func (p *abeeDailySummaryProcessor) repairDailyCards(ctx context.Context, store repo.AbeeDailyCardRepairRepository, messenger dailyCardRepairMessenger, date time.Time, mode string, chatIDs []string, interval time.Duration) (dailyCardRepairResult, error) {
	var result dailyCardRepairResult
	cards, err := store.ListWithheldCards(ctx, date, chatIDs, dailyCardRepairMax)
	if err != nil {
		return result, err
	}
	result.Found = len(cards)
	for _, card := range cards {
		repaired, err := p.repairDailyCard(ctx, store, messenger, card, mode)
		switch {
		case err != nil:
			result.Failed++
			logx.Errorf("[abee-daily-repair] job_id=%s failed: %v", card.Job.ID, err)
		case repaired:
			result.Repaired++
		default:
			result.Skipped++
		}
		if !sleepOrDone(ctx, interval) {
			return result, ctx.Err()
		}
	}
	return result, nil
}

// A conclusion whose message was edited or recalled since stays out.
func (p *abeeDailySummaryProcessor) repairDailyCard(ctx context.Context, store repo.AbeeDailyCardRepairRepository, messenger dailyCardRepairMessenger, card repo.AbeeDailyWithheldCard, mode string) (bool, error) {
	if err := p.sourcePacer.waitResume(ctx); err != nil {
		return false, err
	}
	check := p.checkDailyBodySources(ctx, card.Draft)
	facts, note := annotateDailySources(card.Draft.DisplayFacts, check)
	if check.Outcome == "verified" {
		note = ""
	}
	if len(facts) == 0 {
		return false, nil
	}
	base := []byte(card.Draft.BaseCard)
	if check.Outcome == "changed" {
		var err error
		if base, err = newAbeeDailyFactsCard(card.Job); err != nil {
			return false, err
		}
	}
	content, err := composeAbeeDailyFactsCard(base, facts, nil, nil, nil, card.Draft.MentionNames)
	if err != nil || len(content) == 0 {
		return false, err
	}
	if note != "" {
		if content, err = appendDailyCardNote(content, note); err != nil {
			return false, err
		}
	}
	messageID := card.MessageID
	callCtx, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	if mode == dailyCardRepairUpdate {
		if err := messenger.UpdateCard(callCtx, card.MessageID, string(content)); err != nil {
			return false, err
		}
	} else {
		// Send first: a failed recall leaves an extra notice, never an empty group.
		if messageID, err = messenger.SendMessageWithUUID(callCtx, card.Job.ChatID, "chat_id", "interactive", string(content), card.Job.ID+"-repair"); err != nil {
			return false, err
		}
	}
	recordCtx, stopRecord := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stopRecord()
	if err := store.RecordRepairedCard(recordCtx, card, string(content), messageID); err != nil {
		return false, err
	}
	if mode == dailyCardRepairReplace {
		if err := messenger.RecallMessage(callCtx, card.MessageID); err != nil {
			return true, fmt.Errorf("new card sent, old notice not recalled: %w", err)
		}
	}
	return true, nil
}
