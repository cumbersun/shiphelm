package logic

import (
	"context"
	"fmt"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
)

const abeeTodoRollingCreateDelay = 5 * time.Minute

// A test-only rolling campaign has an explicit expiry within three days.
const abeeTodoRollingMaxDuration = 120 * time.Hour

type abeeTodoRollingCampaign struct {
	id                               string
	chats                            []string
	start, end, dispatchEnd          time.Time
	cadenceStart                     time.Time
	interval, buffer                 time.Duration
	previousInterval, previousBuffer time.Duration
}

// A campaign changes test scheduling only. Each closed batch still goes through
// the production evidence, independent review, source checks and durable intents.
func buildAbeeTodoRollingCampaign(env string, conf config.LarkAbeeConf, joined []string) (abeeTodoRollingCampaign, error) {
	var c abeeTodoRollingCampaign
	if _, err := abeeTodoGroupConcurrency(conf); err != nil {
		return c, err
	}
	if env != "test" || !conf.TodoDebugEnabled || !conf.TodoDebugRollingEnabled || conf.TodoEnabled || conf.TodoDebugCreateAfter != "" {
		return c, fmt.Errorf("rolling TODO requires isolated test mode without a fixed creation override")
	}
	start, e1 := time.Parse(time.RFC3339, conf.TodoDebugWindowStart)
	end, e2 := time.Parse(time.RFC3339, conf.TodoDebugWindowEnd)
	dispatchEnd, e3 := time.Parse(time.RFC3339, conf.TodoTaskDebugDispatchEnd)
	if e1 != nil || e2 != nil || e3 != nil || !end.After(start) || end.Sub(start)%abeeTodoFormalWindowSize != 0 ||
		!dispatchEnd.After(end.Add(abeeTodoRollingCreateDelay)) || dispatchEnd.Sub(start) > abeeTodoRollingMaxDuration {
		return c, fmt.Errorf("rolling TODO requires complete five-minute slots and a dispatch deadline within 120 hours")
	}
	interval, buffer := time.Duration(conf.TodoDebugIntervalMinutes)*time.Minute, time.Duration(conf.TodoDebugBufferMinutes)*time.Minute
	if interval == 0 {
		interval = abeeTodoFormalWindowSize
	}
	if buffer == 0 {
		buffer = abeeTodoRollingCreateDelay
	}
	if !validAbeeQCWindow(interval) || !validAbeeQCDuration(buffer) {
		return c, fmt.Errorf("QC window must be five, ten or twenty minutes; buffer must be five or ten minutes")
	}
	previousInterval, previousBuffer := abeeQCPreviousDurations(conf)
	if !validAbeeQCDuration(previousInterval) || !validAbeeQCDuration(previousBuffer) {
		return c, fmt.Errorf("invalid previous QC cadence")
	}
	cadenceStart := start
	if conf.TodoDebugCadenceStart != "" {
		var err error
		cadenceStart, err = time.Parse(time.RFC3339, conf.TodoDebugCadenceStart)
		if err != nil || cadenceStart.Before(start) || !cadenceStart.Before(end) || cadenceStart.Sub(start)%previousInterval != 0 || end.Sub(cadenceStart)%interval != 0 {
			return c, fmt.Errorf("QC cadence transition must preserve complete old and new slots")
		}
	}
	if cadenceStart.Unix()%int64(interval/time.Second) != 0 || end.Sub(cadenceStart)%interval != 0 || !dispatchEnd.After(end.Add(buffer)) {
		return c, fmt.Errorf("QC cadence or buffer extends beyond the bounded dispatch campaign")
	}
	// Reuse the exact joined-chat allowlist and campaign ID validation.
	bounded := conf
	bounded.TodoDebugWindowEnd = start.Add(abeeTodoFormalWindowSize).Format(time.RFC3339)
	bounded.TodoDebugCreateAfter = start.Add(abeeTodoFormalWindowSize + abeeTodoRollingCreateDelay).Format(time.RFC3339)
	chats := make([]larkopenapi.ChatSummary, 0, len(joined))
	for _, id := range joined {
		chats = append(chats, larkopenapi.ChatSummary{ChatID: id})
	}
	run, err := BuildAbeeTodoDebugRun(env, bounded, chats)
	if err != nil {
		return c, err
	}
	return abeeTodoRollingCampaign{id: run.RunID, chats: run.ChatIDs, start: start, end: end, dispatchEnd: dispatchEnd, cadenceStart: cadenceStart, interval: interval, buffer: buffer, previousInterval: previousInterval, previousBuffer: previousBuffer}, nil
}

func validAbeeQCWindow(d time.Duration) bool { return repo.ValidAbeeQCCollectionWindow(d) }
func abeeQCPreviousDurations(c config.LarkAbeeConf) (time.Duration, time.Duration) {
	i, b := time.Duration(c.TodoDebugPreviousIntervalMinutes)*time.Minute, time.Duration(c.TodoDebugPreviousBufferMinutes)*time.Minute
	if i == 0 {
		i = 5 * time.Minute
	}
	if b == 0 {
		b = 5 * time.Minute
	}
	return i, b
}
func validAbeeQCDuration(d time.Duration) bool { return d == 5*time.Minute || d == 10*time.Minute }
func (c abeeTodoRollingCampaign) slotSize(at time.Time) time.Duration {
	if at.Before(c.cadenceStart) && c.previousInterval != 0 {
		return c.previousInterval
	}
	if c.interval == 0 || at.Before(c.cadenceStart) {
		return abeeTodoFormalWindowSize
	}
	return c.interval
}
func (c abeeTodoRollingCampaign) createDelay() time.Duration {
	if c.buffer == 0 {
		return abeeTodoRollingCreateDelay
	}
	return c.buffer
}

func (c abeeTodoRollingCampaign) next(cursor, now time.Time) (AbeeTodoDebugRun, bool, error) {
	if cursor.Before(c.start) || cursor.After(c.end) || cursor.Sub(c.start)%abeeTodoFormalWindowSize != 0 || (!cursor.Before(c.cadenceStart) && cursor.Sub(c.cadenceStart)%c.slotSize(cursor) != 0) {
		return AbeeTodoDebugRun{}, false, fmt.Errorf("rolling TODO cursor is outside the campaign grid")
	}
	end := cursor.Add(c.slotSize(cursor))
	if end.After(c.end) || now.Before(end) || !now.Before(c.dispatchEnd) {
		return AbeeTodoDebugRun{}, false, nil
	}
	// Fixed-window validation still bounds the evidence; the plan uses the actual
	// successful review time plus the test delay, so slow inference misses no slot.
	return AbeeTodoDebugRun{RunID: c.id, ChatIDs: c.chats, WindowStart: cursor, WindowEnd: end, CreateAfter: end.Add(time.Hour)}, true, nil
}

// Prioritize a newly closed slot, then catch up one oldest unfinished slot.
// Completed receipts survive a restart; failed slots retain a bounded retry
// cooldown so a single unavailable source cannot monopolize scheduling.
type abeeTodoRollingQueue struct {
	completed map[time.Time]bool
	retryAt   map[time.Time]time.Time
	recent    bool
	baseline  time.Time
}

func newAbeeTodoRollingQueue(completed []time.Time, baseline ...time.Time) *abeeTodoRollingQueue {
	q := &abeeTodoRollingQueue{completed: map[time.Time]bool{}, retryAt: map[time.Time]time.Time{}, recent: true}
	if len(baseline) > 0 {
		q.baseline = baseline[0]
	}
	for _, start := range completed {
		q.completed[start.UTC()] = true
	}
	return q
}
func (q *abeeTodoRollingQueue) next(c abeeTodoRollingCampaign, now time.Time) (AbeeTodoDebugRun, bool, error) {
	if !now.Before(c.dispatchEnd) {
		return AbeeTodoDebugRun{}, false, nil
	}
	slots := []time.Time{}
	for at := c.start; at.Before(c.end); at = at.Add(c.slotSize(at)) {
		if at.Add(c.slotSize(at)).After(c.end) || now.Before(at.Add(c.slotSize(at))) {
			break
		}
		if !at.Add(c.slotSize(at)).After(q.baseline) {
			continue
		}
		slots = append(slots, at)
	}
	for n := 0; n < len(slots); n++ {
		i := n
		if q.recent {
			i = len(slots) - 1 - n
		}
		start := slots[i]
		if !q.completed[start.UTC()] && !now.Before(q.retryAt[start.UTC()]) {
			return c.next(start, now)
		}
	}
	return AbeeTodoDebugRun{}, false, nil
}
func (q *abeeTodoRollingQueue) finish(start time.Time, completed bool, now time.Time) {
	q.recent = !q.recent
	if completed {
		q.completed[start.UTC()] = true
		delete(q.retryAt, start.UTC())
	} else {
		q.retryAt[start.UTC()] = now.Add(time.Minute)
	}
}

func startAbeeTodoRollingWorker(ctx context.Context, s *svc.ServiceContext,
	membership interface {
		abeeTodoMembershipReader
		abeeTodoJoinedSnapshotReader
	}, binding abeeTodoBindingReader,
	index abeeTodoThreadIndex, runs abeeTodoRunStore, items abeeTodoReviewedSubmissionStore,
	reader abeeTodoHistorySourceReader, extractor, reviewer abeeTodoAgentAsker,
	resources larkabee.LarkResourceLookup, maxAge time.Duration) {
	conf := s.Config.LarkAbee
	env, app := webhookEnvironment(s), conf.AppID
	lease := larkAbeeDBLeaseStore{db: s.DefaultDB, name: abeeTodoFormalLeaseName(env, app)}
	go runLarkAbeeWithLease(ctx, lease, newLarkAbeeHolderID(), func(runCtx context.Context) error {
		var queues sync.Map
		receipts := repo.NewAbeeTodoRunRepository(s.DefaultDB, s.Config.LarkAbee.TodoInferenceMaxAttempts)
		for runCtx.Err() == nil {
			progressed := false
			ids, fresh, err := membership.JoinedChats(runCtx, env, app, time.Now(), maxAge)
			if err == nil && !fresh {
				err = fmt.Errorf("rolling TODO joined-chat snapshot is stale")
			}
			var campaign abeeTodoRollingCampaign
			if err == nil {
				campaign, err = buildAbeeTodoRollingCampaign(env, conf, ids)
			}
			if err != nil {
				logx.Errorf("[abee-todo] rolling campaign unavailable: %v", err)
			} else {
				if !time.Now().Before(campaign.dispatchEnd) {
					return nil
				}
				concurrency, _ := abeeTodoGroupConcurrency(conf)
				groupTimeout, _ := abeeTodoGroupTimeout(conf)
				batch, batchErr := runAbeeTodoGroupBatch(runCtx, campaign.chats, concurrency, func(runCtx context.Context, chat string) (bool, error) {
					status, statusErr := membership.Status(runCtx, env, app, chat, time.Now(), maxAge)
					if statusErr != nil {
						return false, statusErr
					}
					baseline, baselineErr := AbeeTodoFormalBaseline(status, time.Now())
					if baselineErr != nil {
						return false, baselineErr
					}
					queueKey := fmt.Sprintf("%s/%d", chat, status.Generation)
					cached, exists := queues.Load(queueKey)
					var queue *abeeTodoRollingQueue
					if exists {
						queue = cached.(*abeeTodoRollingQueue)
					} else {
						completed, loadErr := receipts.CompletedRollingWindows(runCtx, env, app, chat, status.Generation, campaign.id, conf.TodoContractDigest, campaign.start, campaign.end, repo.AbeeTodoRollingCadence{Start: campaign.cadenceStart, Interval: campaign.interval, MembershipBaseline: baseline, PreviousInterval: campaign.previousInterval})
						if loadErr != nil {
							return false, loadErr
						}
						queue = newAbeeTodoRollingQueue(completed, baseline)
						queues.Store(queueKey, queue)
					}
					run, ready, nextErr := queue.next(campaign, time.Now())
					if nextErr != nil {
						return false, nextErr
					}
					if !ready {
						return false, nil
					}
					input := AbeeTodoAgentRunInput{ExpertCallsPerRun: conf.TodoExpertCallsPerRun, ReviewMaxSources: conf.TodoReviewMaxSources, ReviewConcurrency: conf.TodoReviewConcurrency, Environment: env, AppID: app, RunKind: "debug", DebugRunID: campaign.id, DebugCreateAfter: run.CreateAfter, DebugCreateDelay: campaign.createDelay(), ContractDigest: conf.TodoContractDigest, MembershipMaxAge: maxAge, ResourceLookup: resources, ObjectVerifier: newAbeeTodoObjectVerifier(s)}
					startedAt := time.Now()
					result, groupErr := RunAbeeTodoDebugGroup(runCtx, chat, run, membership, binding, reader, index, runs, items, extractor, reviewer, input, time.Now)
					// Deferred sources retain the existing durable resource-retry path.
					// Transient failures cool down without blocking other windows.
					queue.finish(run.WindowStart, groupErr == nil || result.Disposition == "deferred", time.Now())
					if groupErr == nil || result.Disposition == "deferred" {
						logx.Infof("[abee-todo] rolling batch reviewed: chat=%s campaign=%s window=%s/%s run=%s disposition=%s items=%d duration_ms=%d lag_seconds=%d concurrency=%d", chat, campaign.id, run.WindowStart.Format(time.RFC3339), run.WindowEnd.Format(time.RFC3339), result.RunID, result.Disposition, len(result.Items), time.Since(startedAt).Milliseconds(), int64(time.Since(run.WindowEnd).Seconds()), concurrency)
						return true, nil
					}
					return false, groupErr
				}, groupTimeout)
				progressed = batch.ProcessedGroups > 0
				if batchErr != nil {
					logx.Errorf("[abee-todo] rolling batch failed: %v", batchErr)
				}
			}
			if progressed {
				continue
			}
			if !sleepOrDone(runCtx, abeeTodoFormalTickInterval) {
				return nil
			}
		}
		return nil
	}, func(format string, args ...any) { logx.Infof(format, args...) })
}
