package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

func TestAbeeDailyFormalTestScopeRequiresOneChat(t *testing.T) {
	conf := config.LarkAbeeConf{DailySummaryEnabled: true, DailySummaryCollectEnabled: true}
	if _, err := abeeDailyFormalTestChatID("test", conf); err == nil {
		t.Fatal("test formal worker must not fan out without one configured chat")
	}
	conf.DailySummaryTestAllAutoChatsEnabled = true
	if got, err := abeeDailyFormalTestChatID("test", conf); err != nil || got != "" {
		t.Fatalf("explicit all-auto scope = %q, err=%v", got, err)
	}
	conf.DailySummaryTestChatID = " oc_target "
	if _, err := abeeDailyFormalTestChatID("test", conf); err == nil {
		t.Fatal("all-auto and one-chat scopes must be exclusive")
	}
	conf.DailySummaryTestAllAutoChatsEnabled = false
	if got, err := abeeDailyFormalTestChatID("test", conf); err != nil || got != "oc_target" {
		t.Fatalf("test chat scope = %q, err=%v", got, err)
	}
	if got, err := abeeDailyFormalTestChatID("prod", conf); err != nil || got != "" {
		t.Fatalf("production scope changed: %q, %v", got, err)
	}
}

func TestAbeeDailyFormalPreScopeRequiresOneChat(t *testing.T) {
	conf := config.LarkAbeeConf{DailySummaryEnabled: true, DailySummaryCollectEnabled: true}
	if _, err := abeeDailyFormalTestChatID("staging", conf); err == nil {
		t.Fatal("pre formal worker must not fan out over the shared database")
	}
	conf.DailySummaryTestAllAutoChatsEnabled = true
	if _, err := abeeDailyFormalTestChatID("staging", conf); err == nil {
		t.Fatal("pre must not enable all auto-bound chats")
	}
	conf.DailySummaryTestAllAutoChatsEnabled = false
	conf.DailySummaryTestChatID = " oc_pre_target "
	if got, err := abeeDailyFormalTestChatID("staging", conf); err != nil || got != "oc_pre_target" {
		t.Fatalf("pre chat scope = %q, err=%v", got, err)
	}
	if got, err := abeeDailyFormalTestChatID("prod", conf); err != nil || got != "" {
		t.Fatalf("production scope changed: %q, %v", got, err)
	}
}

func TestAbeeDailyPreDebugScopeRequiresSingleChat(t *testing.T) {
	conf := config.LarkAbeeConf{DailySummaryDebugEnabled: true, DailySummaryDebugIntervalMinutes: 5, DailySummaryDebugChatName: "pre test group"}
	if _, err := abeeDailyPreDebugChatID("staging", conf); err == nil {
		t.Fatal("pre debug without one chat must be disabled")
	}
	conf.DailySummaryTestChatID = "oc_pre"
	if got, err := abeeDailyPreDebugChatID("staging", conf); err != nil || got != "oc_pre" {
		t.Fatalf("pre debug scope=%q err=%v", got, err)
	}
	conf.DailySummaryDebugAllAutoChatsEnabled = true
	if _, err := abeeDailyPreDebugChatID("staging", conf); err == nil {
		t.Fatal("pre debug all-auto mode must be disabled")
	}
	conf.DailySummaryDebugAllAutoChatsEnabled = false
	conf.DailySummaryDebugChatName = "@abee-test"
	if _, err := abeeDailyPreDebugChatID("staging", conf); err == nil {
		t.Fatal("pre debug must target an auto-bound requirement group")
	}
	conf.DailySummaryDebugChatName = "pre test group"
	conf.DailySummaryEnabled = true
	if _, err := abeeDailyPreDebugChatID("staging", conf); err == nil {
		t.Fatal("pre debug and formal scheduling must not run together")
	}
	if got, err := abeeDailyPreDebugChatID("prod", conf); err != nil || got != "" {
		t.Fatalf("production debug scope changed: %q %v", got, err)
	}
}

func TestAbeeDailyFormalBatchProcessesOneJobAtATime(t *testing.T) {
	jobs := []repo.AbeeDailySummaryJob{{ID: "first"}, {ID: "second"}}
	started := make(chan string, len(jobs))
	releaseFirst := make(chan struct{})
	done := make(chan struct{})
	go func() {
		runAbeeDailyFormalBatch(context.Background(), jobs, func(_ context.Context, job repo.AbeeDailySummaryJob) {
			started <- job.ID
			if job.ID == "first" {
				<-releaseFirst
			}
		})
		close(done)
	}()
	if id := <-started; id != "first" {
		t.Fatalf("first started job = %s", id)
	}
	select {
	case id := <-started:
		t.Fatalf("job %s started while first was blocked", id)
	case <-time.After(30 * time.Millisecond):
	}
	close(releaseFirst)
	select {
	case id := <-started:
		if id != "second" {
			t.Fatalf("second started job = %s", id)
		}
	case <-time.After(time.Second):
		t.Fatal("second job did not start after first finished")
	}
	<-done
}

func TestAbeeDailyFormalTickClaimsOnlyOneJob(t *testing.T) {
	jobs := &dailyProcessorJobsFake{}
	processor := &abeeDailySummaryProcessor{
		environment: "test", appID: "app-test", jobs: jobs, threads: &dailyProcessorThreadsFake{},
		history: &abeeDailyHistoryFake{},
	}
	processor.tick(context.Background(), time.Date(2026, 10, 12, 5, 0, 0, 0, abeeDailyZone))
	if len(jobs.claimLimits) != 1 || jobs.claimLimits[0] != 1 {
		t.Fatalf("formal claim limits = %v", jobs.claimLimits)
	}
}

type dailyFormalQueueFake struct {
	repo.AbeeDailySummaryJobRepository
	mu          sync.Mutex
	jobs        []repo.AbeeDailySummaryJob
	claimLimits []int
	claiming    bool
	concurrent  bool
}

func (f *dailyFormalQueueFake) Claim(_ context.Context, limit, _ int) ([]repo.AbeeDailySummaryJob, error) {
	f.mu.Lock()
	if f.claiming {
		f.concurrent = true
	}
	f.claiming = true
	f.claimLimits = append(f.claimLimits, limit)
	f.mu.Unlock()
	time.Sleep(time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.claiming = false
	if len(f.jobs) == 0 {
		return nil, nil
	}
	job := f.jobs[0]
	f.jobs = f.jobs[1:]
	return []repo.AbeeDailySummaryJob{job}, nil
}

func TestAbeeDailyFormalConcurrencyValidation(t *testing.T) {
	for _, tc := range []struct {
		configured, want int
		valid            bool
	}{
		{0, 1, true}, {1, 1, true}, {4, 4, true}, {8, 8, true}, {-1, 0, false}, {20, 20, true}, {30, 30, true}, {32, 32, true}, {33, 0, false},
	} {
		got, err := abeeDailyFormalConcurrency(tc.configured)
		if (err == nil) != tc.valid || got != tc.want {
			t.Fatalf("concurrency %d = %d, %v; want %d, valid=%t", tc.configured, got, err, tc.want, tc.valid)
		}
	}
}

func TestAbeeDailyFormalQueueLimitsProcessingAndClaimsOneAtATime(t *testing.T) {
	jobs := &dailyFormalQueueFake{}
	for i := 0; i < 5; i++ {
		jobs.jobs = append(jobs.jobs, repo.AbeeDailySummaryJob{ID: strconv.Itoa(i), ChatID: "chat-" + strconv.Itoa(i)})
	}
	started := make(chan string, 5)
	release := make(chan struct{})
	done := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		defer close(done)
		runAbeeDailyFormalQueue(ctx, jobs, 4, func(_ context.Context, job repo.AbeeDailySummaryJob) {
			started <- job.ID
			<-release
		})
	}()
	for i := 0; i < 4; i++ {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("four different groups did not start together")
		}
	}
	select {
	case id := <-started:
		t.Fatalf("fifth job %s exceeded configured concurrency", id)
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("fifth group was not claimed after a worker became free")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("formal queue did not drain")
	}
	jobs.mu.Lock()
	defer jobs.mu.Unlock()
	if jobs.concurrent {
		t.Fatal("claims overlapped and could select two jobs from one chat")
	}
	for _, limit := range jobs.claimLimits {
		if limit != 1 {
			t.Fatalf("claimed %d jobs ahead of processing", limit)
		}
	}
}

func TestAbeeDailyClaimedBatchRunsChatsConcurrentlyAndOrdersEachChat(t *testing.T) {
	base := time.Date(2026, 10, 12, 16, 0, 0, 0, abeeDailyZone)
	jobs := []repo.AbeeDailySummaryJob{
		{ID: "a-later", ChatID: "chat-a", WindowStart: base.Add(5 * time.Minute)},
		{ID: "a-earlier", ChatID: "chat-a", WindowStart: base},
		{ID: "b", ChatID: "chat-b", WindowStart: base},
	}
	started := make(chan string, len(jobs))
	releaseEarlier := make(chan struct{})
	done := make(chan struct{})
	go func() {
		runAbeeDailyClaimedBatch(context.Background(), jobs, func(_ context.Context, job repo.AbeeDailySummaryJob) {
			started <- job.ID
			if job.ID == "a-earlier" {
				<-releaseEarlier
			}
		})
		close(done)
	}()
	seen := map[string]bool{}
	for len(seen) < 2 {
		select {
		case id := <-started:
			if id == "a-later" {
				t.Fatal("later window started before earlier window completed")
			}
			seen[id] = true
		case <-time.After(2 * time.Second):
			t.Fatalf("different chats did not start concurrently: %v", seen)
		}
	}
	if !seen["a-earlier"] || !seen["b"] {
		t.Fatalf("wrong chats started: %v", seen)
	}
	close(releaseEarlier)
	select {
	case id := <-started:
		if id != "a-later" {
			t.Fatalf("unexpected final job: %s", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("later window did not run after earlier window")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("batch did not finish")
	}
}

func TestAbeeDailyClaimedBatchRespectsConfiguredConcurrency(t *testing.T) {
	var jobs []repo.AbeeDailySummaryJob
	for i := range 5 {
		jobs = append(jobs, repo.AbeeDailySummaryJob{ID: fmt.Sprintf("job-%d", i), ChatID: fmt.Sprintf("chat-%d", i)})
	}
	started := make(chan string, len(jobs))
	release := make(chan struct{})
	done := make(chan struct{})
	go func() {
		runAbeeDailyClaimedBatchLimited(context.Background(), jobs, 4, func(_ context.Context, job repo.AbeeDailySummaryJob) {
			started <- job.ID
			<-release
		})
		close(done)
	}()
	for range 4 {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("four groups did not start together")
		}
	}
	select {
	case id := <-started:
		t.Fatalf("fifth group %s exceeded configured concurrency", id)
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("fifth group did not start after a slot was released")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("batch did not finish")
	}
}

func TestAbeeDailyManualWorkerClaimsWithoutScheduling(t *testing.T) {
	jobs := &dailyProcessorJobsFake{}
	processor := &abeeDailySummaryProcessor{
		environment: "test", appID: "app-test", jobs: jobs, threads: &dailyProcessorThreadsFake{},
		history:         &abeeDailyHistoryFake{},
		debugRun:        &AbeeDailyDebugRun{Environment: "test", ChatName: "target", RunID: "scheduled-prefix"},
		manualRunPrefix: "qc-manual-prefix", debugInterval: 5 * time.Minute, debugWindow: 5 * time.Minute,
	}
	processor.tick(context.Background(), time.Date(2026, 10, 12, 12, 34, 25, 0, abeeDailyZone))
	if len(jobs.enqueued) != 0 || len(jobs.claimedPref) != 1 || jobs.claimedPref[0] != "qc-manual-prefix" {
		t.Fatalf("manual worker enqueued automatic run or claimed wrong prefix: enqueued=%d claimed=%v", len(jobs.enqueued), jobs.claimedPref)
	}
}

func TestAbeeDailyAllAutoWorkerEnqueuesJoinedBoundChats(t *testing.T) {
	jobs := &dailyProcessorJobsFake{}
	processor := &abeeDailySummaryProcessor{
		environment: "test", appID: "app-test", jobs: jobs, threads: &dailyProcessorThreadsFake{eligible: []string{"oc_bound"}},
		history:      &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_bound"}, {ChatID: "oc_manual"}}},
		debugRun:     &AbeeDailyDebugRun{Environment: "test", ChatName: "auto_requirement_chats", RunID: "all-auto"},
		debugAllAuto: true, debugInterval: 5 * time.Minute, debugWindow: 5 * time.Minute,
	}
	processor.tick(context.Background(), time.Date(2026, 10, 12, 12, 34, 25, 0, abeeDailyZone))
	if len(jobs.enqueued) != 1 || jobs.enqueued[0].ChatID != "oc_bound" || len(jobs.claimedPref) != 1 || jobs.claimedPref[0] != "all-auto" {
		t.Fatalf("all-auto worker enqueued=%+v claimed=%v", jobs.enqueued, jobs.claimedPref)
	}
}

func TestAbeeDailyOneShotDebugWaitsForWindowEnd(t *testing.T) {
	start := time.Date(2026, 10, 19, 14, 0, 0, 0, abeeDailyZone)
	jobs := &dailyProcessorJobsFake{}
	p := &abeeDailySummaryProcessor{
		environment: "test", appID: "app-test", jobs: jobs,
		threads:      &dailyProcessorThreadsFake{eligible: []string{"oc_bound"}},
		history:      &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_bound"}}},
		debugRun:     &AbeeDailyDebugRun{Environment: "test", ChatName: "auto_requirement_chats", RunID: "req5237-once", WindowStart: start, WindowEnd: start.Add(10 * time.Minute)},
		debugAllAuto: true, debugChatIDs: []string{"oc_bound"}, queuedDebug: true, formalConcurrency: 4,
	}
	p.tick(context.Background(), start.Add(5*time.Minute))
	if len(jobs.enqueued) != 0 || len(jobs.claimedDebug) != 0 {
		t.Fatalf("one-shot debug must wait for the entire window: jobs=%+v claims=%v", jobs.enqueued, jobs.claimedDebug)
	}
	p.tick(context.Background(), start.Add(10*time.Minute))
	if len(jobs.enqueued) != 1 || len(jobs.claimedDebug) != 1 || jobs.enqueued[0].DebugRunID != "req5237-once" {
		t.Fatalf("completed one-shot window must enqueue and claim: jobs=%+v claims=%v", jobs.enqueued, jobs.claimedDebug)
	}
}

type dailyProcessorJobsFake struct {
	enqueued       []repo.AbeeDailySummaryJob
	claimedDebug   []string
	claimedPref    []string
	claimLimits    []int
	phases         []string
	previous       []byte
	noChange       []byte
	noChangeReason string
	sentSnapshot   []byte
	messageID      string
	finishStatus   string
	finishCode     string
	creatorChat    string
	debugUserKey   string
	debugNoChange  bool
}

func (f *dailyProcessorJobsFake) CreatorForChat(_ context.Context, chatID string) (string, string, error) {
	f.creatorChat = chatID
	return "creator-id", "jory-ai", nil
}
func (f *dailyProcessorJobsFake) UserForKey(_ context.Context, userKey string) (string, string, error) {
	f.debugUserKey = userKey
	return "creator-id", userKey, nil
}

func (f *dailyProcessorJobsFake) Enqueue(_ context.Context, job repo.AbeeDailySummaryJob) (bool, error) {
	f.enqueued = append(f.enqueued, job)
	return true, nil
}
func (f *dailyProcessorJobsFake) EnqueueEligibleDailyChats(context.Context, string, string, time.Time, time.Time, time.Time) (int64, error) {
	return 0, nil
}
func (f *dailyProcessorJobsFake) CancelPendingDailyJobsForChat(context.Context, string, string, string) error {
	return nil
}
func (f *dailyProcessorJobsFake) CancelExpiredDailyJobs(context.Context, string, string) error {
	return nil
}
func (f *dailyProcessorJobsFake) Claim(_ context.Context, limit, _ int) ([]repo.AbeeDailySummaryJob, error) {
	f.claimLimits = append(f.claimLimits, limit)
	return nil, nil
}
func (f *dailyProcessorJobsFake) ClaimDebug(_ context.Context, runID string, _, _ int) ([]repo.AbeeDailySummaryJob, error) {
	f.claimedDebug = append(f.claimedDebug, runID)
	return nil, nil
}
func (f *dailyProcessorJobsFake) ClaimDebugPrefix(_ context.Context, prefix string, _, _ int) ([]repo.AbeeDailySummaryJob, error) {
	f.claimedPref = append(f.claimedPref, prefix)
	return nil, nil
}
func (f *dailyProcessorJobsFake) SetPhase(_ context.Context, _ repo.AbeeDailySummaryJob, phase string) (bool, error) {
	f.phases = append(f.phases, phase)
	return true, nil
}
func (f *dailyProcessorJobsFake) ExtendLease(context.Context, repo.AbeeDailySummaryJob, int) (bool, error) {
	return true, nil
}
func (f *dailyProcessorJobsFake) Finish(_ context.Context, _ repo.AbeeDailySummaryJob, status string, _ time.Time, code string) (bool, error) {
	f.finishStatus, f.finishCode = status, code
	return true, nil
}
func (f *dailyProcessorJobsFake) FinishNoChangeWithSnapshot(_ context.Context, _ repo.AbeeDailySummaryJob, snapshot []byte, reason string) (bool, error) {
	f.noChange = append([]byte(nil), snapshot...)
	f.noChangeReason = reason
	return true, nil
}
func (f *dailyProcessorJobsFake) FinishDebugNoChange(context.Context, repo.AbeeDailySummaryJob) (bool, error) {
	f.debugNoChange = true
	return true, nil
}
func (f *dailyProcessorJobsFake) FinishDebugNoChangeWithSnapshot(_ context.Context, _ repo.AbeeDailySummaryJob, snapshot []byte, reason string) (bool, error) {
	f.debugNoChange = true
	f.noChange = append([]byte(nil), snapshot...)
	f.noChangeReason = reason
	return true, nil
}
func (f *dailyProcessorJobsFake) MarkSentWithSnapshot(_ context.Context, _ repo.AbeeDailySummaryJob, messageID string, snapshot []byte) error {
	f.messageID, f.sentSnapshot = messageID, append([]byte(nil), snapshot...)
	return nil
}
func (f *dailyProcessorJobsFake) MarkDebugSentWithSnapshot(_ context.Context, _ repo.AbeeDailySummaryJob, messageID string, snapshot []byte) error {
	f.messageID, f.sentSnapshot = messageID, append([]byte(nil), snapshot...)
	return nil
}
func (f *dailyProcessorJobsFake) LatestPublishedItems(context.Context, repo.AbeeDailySummaryJob) ([]byte, error) {
	if f.previous == nil {
		return []byte("[]"), nil
	}
	return f.previous, nil
}

type dailyProcessorThreadsFake struct {
	abeeDailyThreadIndexFake
	eligible []string
}

func (f *dailyProcessorThreadsFake) EligibleAutoChats(context.Context) ([]string, error) {
	return f.eligible, nil
}

type dailyProcessorIntentFake struct {
	status  string
	content string
}

type dailyQueuedDeliveryFake struct {
	content   string
	snapshot  []byte
	dueAt     time.Time
	card      *repo.AbeeDailyQueuedDelivery
	messageID string
}

func (f *dailyQueuedDeliveryFake) Stage(_ context.Context, _ repo.AbeeDailySummaryJob, content string, snapshot []byte, dueAt time.Time) error {
	f.content, f.snapshot, f.dueAt = content, append([]byte(nil), snapshot...), dueAt
	return nil
}
func (f *dailyQueuedDeliveryFake) Claim(context.Context) (*repo.AbeeDailyQueuedDelivery, error) {
	card := f.card
	f.card = nil
	return card, nil
}
func (f *dailyQueuedDeliveryFake) MarkSent(_ context.Context, _, messageID string) error {
	f.messageID = messageID
	return nil
}

func (f *dailyProcessorIntentFake) Prepare(_ context.Context, intent repo.AbeeDailySendIntent) (repo.AbeeDailySendIntent, error) {
	f.content = intent.Content
	if f.status == "" {
		f.status = "PREPARED"
	}
	intent.Status = f.status
	return intent, nil
}
func (f *dailyProcessorIntentFake) MarkUnknown(context.Context, string) error {
	f.status = "SEND_UNKNOWN"
	return nil
}
func (f *dailyProcessorIntentFake) MarkSent(context.Context, string, string) error {
	f.status = "SENT"
	return nil
}
func (f *dailyProcessorIntentFake) PublishedCard(context.Context, string, string, string, time.Time) (string, bool, error) {
	return "", false, nil
}

type dailyProcessorSenderFake struct {
	messageID string
	err       error
	calls     int
}

func TestAbeeDailyProcessorDoesNotSendInvalidDecision(t *testing.T) {
	start := time.Date(2026, 10, 11, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_greeting", ChatID: "oc_test", CreateTime: strconv.FormatInt(start.Add(time.Minute).UnixMilli(), 10)}
	message.Sender.ID, message.Sender.SenderType = "ou_1", "user"
	message.Body.Content = `{"text":"Thanks! 收到，辛苦了😄"}`
	jobs := &dailyProcessorJobsFake{}
	sender := &dailyProcessorSenderFake{messageID: "unexpected"}
	intents := &dailyProcessorIntentFake{}
	processor := &abeeDailySummaryProcessor{
		threads:     &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}},
		environment: "test", appID: "app-test", jobs: jobs,
		history: &abeeDailyHistoryFake{chatItems: []larkopenapi.ChatMessage{message}},
		summary: &dailySummaryAskerFake{reply: "只是致谢，不值得发布。NO_SUMMARY"},
		sender:  sender, intents: intents, debugCreatorUserKey: "jory-ai",
		issuer: larkabee.SessionIssuerFunc(func(context.Context, larkabee.UserIdentity) (string, error) { return "session", nil }),
	}
	job := repo.AbeeDailySummaryJob{ID: "job-greeting", Environment: "test", AppID: "app-test", ChatID: "oc_test", LocalDate: start, RunKind: "debug", WindowStart: start, WindowEnd: start.Add(5 * time.Minute), AttemptCount: 1}
	if err := processor.processOne(context.Background(), job); err == nil || sender.calls != 0 || intents.content != "" || containsString(jobs.phases, "SENDING") || jobs.debugNoChange {
		t.Fatalf("invalid decision must fail before send, not become no-change: sends=%d intent=%q phases=%v no_change=%t", sender.calls, intents.content, jobs.phases, jobs.debugNoChange)
	}
}

func (f *dailyProcessorSenderFake) SendMessageWithUUID(context.Context, string, string, string, string, string) (string, error) {
	f.calls++
	return f.messageID, f.err
}

func TestAbeeDailyProcessorCommitsStateOnlyAfterConfirmedSend(t *testing.T) {
	start := time.Date(2026, 9, 29, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_1", ChatID: "oc_1", CreateTime: strconv.FormatInt(start.Add(8*time.Hour).UnixMilli(), 10)}
	message.Sender.ID, message.Sender.SenderType, message.Body.Content = "ou_1", "user", `{"text":"发布候选版本"}`
	history := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_1"}}, chatItems: []larkopenapi.ChatMessage{message}}
	threads := &dailyProcessorThreadsFake{}
	threads.ready = true
	jobs := &dailyProcessorJobsFake{}
	summary := &dailySummaryAskerFake{reply: dailyProcessorSummaryReply("om_1", start.Add(8*time.Hour).Format(time.RFC3339))}
	intents := &dailyProcessorIntentFake{}
	sender := &dailyProcessorSenderFake{messageID: "om_card"}
	processor := &abeeDailySummaryProcessor{
		environment: "test", appID: "app-1", jobs: jobs, threads: threads, intents: intents,
		history: history, summary: summary, sender: sender,
		issuer: larkabee.SessionIssuerFunc(func(_ context.Context, identity larkabee.UserIdentity) (string, error) {
			if identity.UserKey != "jory-ai" {
				t.Fatalf("wrong creator: %+v", identity)
			}
			return "delegated-creator", nil
		}),
	}
	job := repo.AbeeDailySummaryJob{ID: "intent-1", Environment: "test", AppID: "app-1", ChatID: "oc_1", LocalDate: start, RunKind: "daily", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), AttemptCount: 1}
	if err := processor.processOne(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if sender.calls != 1 || jobs.messageID != "om_card" || len(jobs.sentSnapshot) == 0 || intents.status != "SEND_UNKNOWN" {
		t.Fatalf("send/state not committed correctly: sender=%+v jobs=%+v intent=%+v", sender, jobs, intents)
	}
	if !strings.Contains(intents.content, "讨论总结 · 09-29 00:00–09-30 00:00") {
		t.Fatalf("formal card must show its exact window: %s", intents.content)
	}
	if summary.discoveryCalls != 1 || summary.calls != 2 {
		t.Fatalf("expected one discovery and one summary call: calls=%d discovery=%d", summary.calls, summary.discoveryCalls)
	}
	if !containsString(jobs.phases, "SENDING") || !containsString(jobs.phases, "GENERATING") {
		t.Fatalf("missing phase transitions: %v", jobs.phases)
	}
	if jobs.creatorChat != "oc_1" || summary.input.UserID != "creator-id" || summary.input.SessionToken != "delegated-creator" {
		t.Fatalf("summary did not use bound chat creator: jobs=%+v input=%+v", jobs, summary.input)
	}
	if summary.turn.TurnID == "" || summary.turn.ChatID != "oc_1" || summary.turn.MessageID != "" {
		t.Fatalf("summary request is missing its group-level trace context: %+v", summary.turn)
	}
}

func TestAbeeDailyFormalCardWaitsUntilConfiguredDeliveryTime(t *testing.T) {
	start := time.Date(2026, 10, 19, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_one", ChatID: "oc_one", CreateTime: strconv.FormatInt(start.Add(8*time.Hour).UnixMilli(), 10)}
	message.Sender.ID, message.Sender.SenderType, message.Body.Content = "ou_1", "user", `{"text":"发布候选版本"}`
	jobs := &dailyProcessorJobsFake{}
	delivery := &dailyQueuedDeliveryFake{}
	sender := &dailyProcessorSenderFake{messageID: "om_card"}
	p := &abeeDailySummaryProcessor{
		environment: "test", appID: "app-1", jobs: jobs,
		threads:    &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}},
		history:    &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_one"}}, chatItems: []larkopenapi.ChatMessage{message}},
		summary:    &dailySummaryAskerFake{reply: dailyProcessorSummaryReply("om_one", start.Add(8*time.Hour).Format(time.RFC3339))},
		deliveries: delivery, sender: sender, deliveryClock: "08:30",
		issuer: larkabee.SessionIssuerFunc(func(context.Context, larkabee.UserIdentity) (string, error) { return "session", nil }),
	}
	job := repo.AbeeDailySummaryJob{ID: "job-one", Environment: "test", AppID: "app-1", ChatID: "oc_one", LocalDate: start, RunKind: "daily", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), AttemptCount: 1}
	if err := p.processOne(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if sender.calls != 0 || jobs.messageID != "" || len(delivery.snapshot) == 0 || delivery.content == "" ||
		!delivery.dueAt.Equal(time.Date(2026, 10, 20, 8, 30, 0, 0, abeeDailyZone)) {
		t.Fatalf("formal card must be stored but not sent before 08:30: sends=%d delivery=%+v", sender.calls, delivery)
	}
}

func TestAbeeDailyOneShotDebugCardWaitsUntilConfiguredDeliveryTime(t *testing.T) {
	start := time.Date(2026, 10, 19, 10, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_debug", ChatID: "oc_one", CreateTime: strconv.FormatInt(start.Add(2*time.Minute).UnixMilli(), 10)}
	message.Sender.ID, message.Sender.SenderType, message.Body.Content = "ou_1", "user", `{"text":"联调已完成，下午交给 QA 验证"}`
	jobs := &dailyProcessorJobsFake{}
	delivery := &dailyQueuedDeliveryFake{}
	sender := &dailyProcessorSenderFake{messageID: "om_card"}
	p := &abeeDailySummaryProcessor{
		environment: "test", appID: "app-1", jobs: jobs,
		threads:    &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}},
		history:    &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_one"}}, chatWindowItems: dailyProcessorWindowMessages(message)},
		summary:    &dailySummaryAskerFake{reply: dailyProcessorSummaryReply("om_debug", start.Add(2*time.Minute).Format(time.RFC3339))},
		deliveries: delivery, sender: sender, deliveryClock: "10:25", queuedDebug: true,
		issuer: larkabee.SessionIssuerFunc(func(context.Context, larkabee.UserIdentity) (string, error) { return "session", nil }),
	}
	job := repo.AbeeDailySummaryJob{ID: "job-debug", Environment: "test", AppID: "app-1", ChatID: "oc_one", LocalDate: start.Truncate(24 * time.Hour), RunKind: "debug", DebugRunID: "req5237-delay-20261019", WindowStart: start, WindowEnd: start.Add(10 * time.Minute), AttemptCount: 1}
	if err := p.processOne(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if sender.calls != 0 || jobs.messageID != "" || len(delivery.snapshot) == 0 || delivery.content == "" ||
		!delivery.dueAt.Equal(time.Date(2026, 10, 19, 10, 25, 0, 0, abeeDailyZone)) {
		t.Fatalf("debug card must be stored but not sent before 10:25: sends=%d delivery=%+v", sender.calls, delivery)
	}
}

func TestAbeeDailyQueuedCardSendsOnceAfterClaim(t *testing.T) {
	delivery := &dailyQueuedDeliveryFake{card: &repo.AbeeDailyQueuedDelivery{JobID: "job-one", ChatID: "oc_one", IntentID: "job-one", Content: "card"}}
	sender := &dailyProcessorSenderFake{messageID: "om_card"}
	p := &abeeDailySummaryProcessor{deliveries: delivery, sender: sender}
	didSend, err := p.deliverNext(context.Background())
	if err != nil || !didSend || sender.calls != 1 || delivery.messageID != "om_card" {
		t.Fatalf("delivery=%t err=%v sender=%+v state=%+v", didSend, err, sender, delivery)
	}
	didSend, err = p.deliverNext(context.Background())
	if err != nil || didSend || sender.calls != 1 {
		t.Fatalf("empty queue must not resend: delivery=%t err=%v calls=%d", didSend, err, sender.calls)
	}
	delivery.card = &repo.AbeeDailyQueuedDelivery{JobID: "job-two", ChatID: "oc_one", IntentID: "job-two", Content: "card"}
	sender.err = errors.New("connection lost")
	didSend, err = p.deliverNext(context.Background())
	if !didSend || err == nil || delivery.messageID != "om_card" {
		t.Fatalf("uncertain send must not be marked sent: delivery=%t err=%v state=%+v", didSend, err, delivery)
	}
}

func TestAbeeDailyDebugSkipPreservesPriorWindowState(t *testing.T) {
	start := time.Date(2026, 10, 8, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_update", ChatID: "oc_test", CreateTime: strconv.FormatInt(start.Add(9*time.Hour).UnixMilli(), 10)}
	message.Body.Content = `{"text":"阻塞事项已解除"}`
	history := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_test"}}, chatWindowItems: dailyProcessorWindowMessages(message)}
	previous, err := json.Marshal([]AbeeDailySummaryItem{{Key: "blocker", Title: "测试阻塞事项", Change: "new", Kind: "blocker", Summary: "等待修复", SourceMessageIDs: []string{"om_old"}, SourceTimes: []string{start.Add(8 * time.Hour).Format(time.RFC3339)}, CodriveVerification: "not_applicable"}})
	if err != nil {
		t.Fatal(err)
	}
	jobs := &dailyProcessorJobsFake{previous: previous}
	summary := &dailySummaryAskerFake{reply: dailySkipReply}
	summary.selectionReply = `{"schema_version":"1","related_keys":["blocker"]}`
	sender := &dailyProcessorSenderFake{messageID: "om_card"}
	intents := &dailyProcessorIntentFake{}
	processor := &abeeDailySummaryProcessor{
		threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}}, environment: "test", appID: "app-test", jobs: jobs, history: history, summary: summary, sender: sender, intents: intents,
		debugCreatorUserKey: "jory-ai",
		issuer:              larkabee.SessionIssuerFunc(func(context.Context, larkabee.UserIdentity) (string, error) { return "delegated-test-creator", nil }),
	}
	job := repo.AbeeDailySummaryJob{ID: "job-debug-update", Environment: "test", AppID: "app-test", ChatID: "oc_test", LocalDate: start, RunKind: "debug", DebugRunID: "req5237-e2e-20261008-0900", WindowStart: start.Add(9 * time.Hour), WindowEnd: start.Add(9*time.Hour + 5*time.Minute), AttemptCount: 1}
	if err := processor.processOne(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if sender.calls != 0 || !jobs.debugNoChange || len(jobs.noChange) == 0 || jobs.noChangeReason != "AGENT_SKIPPED" {
		t.Fatalf("skip must preserve prior state without sending a card: sends=%d noChange=%t", sender.calls, jobs.debugNoChange)
	}
	var snapshot []AbeeDailySummaryItem
	if err := json.Unmarshal(jobs.noChange, &snapshot); err != nil || len(snapshot) != 1 || snapshot[0].Key != "blocker" || snapshot[0].Change != "new" {
		t.Fatalf("skip must not change published context: snapshot=%+v err=%v", snapshot, err)
	}
}

func TestAbeeDailyDebugRecurringTickEnqueuesEachCompletedBucketOnce(t *testing.T) {
	base := time.Date(2026, 9, 30, 17, 53, 10, 0, abeeDailyZone)
	history := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_test", Name: "@abee-test"}}}
	jobs := &dailyProcessorJobsFake{}
	threads := &dailyProcessorThreadsFake{}
	processor := &abeeDailySummaryProcessor{
		environment: "test", appID: "app-test", jobs: jobs, threads: threads, history: history,
		debugRun:      &AbeeDailyDebugRun{Environment: "test", ChatName: "@abee-test", RunID: "req5237-e2e"},
		debugInterval: 5 * time.Minute, debugWindow: 5 * time.Minute,
	}
	processor.tick(context.Background(), base)
	processor.tick(context.Background(), base.Add(30*time.Second))
	if len(jobs.enqueued) != 1 || len(jobs.claimedPref) != 2 {
		t.Fatalf("same bucket should enqueue once but keep retry claims active: jobs=%+v claims=%v", jobs.enqueued, jobs.claimedPref)
	}
	first := jobs.enqueued[0]
	if first.DebugRunID != "req5237-e2e-20260930-1745" || !first.WindowStart.Equal(time.Date(2026, 9, 30, 17, 45, 0, 0, abeeDailyZone)) || !first.WindowEnd.Equal(time.Date(2026, 9, 30, 17, 50, 0, 0, abeeDailyZone)) {
		t.Fatalf("unexpected first completed bucket: %+v", first)
	}
	processor.tick(context.Background(), time.Date(2026, 9, 30, 17, 55, 1, 0, abeeDailyZone))
	if len(jobs.enqueued) != 2 || jobs.enqueued[1].DebugRunID != "req5237-e2e-20260930-1750" || len(jobs.claimedPref) != 3 {
		t.Fatalf("next bucket should enqueue once and claim prefix retries: jobs=%+v claims=%v", jobs.enqueued, jobs.claimedPref)
	}
}

func TestAbeeDailyDebugUsesConfirmedTestGroupCreator(t *testing.T) {
	start := time.Date(2026, 9, 30, 19, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_1", ChatID: "oc_test", CreateTime: strconv.FormatInt(start.Add(time.Minute).UnixMilli(), 10)}
	message.Body.Content = `{"text":"日报调试"}`
	history := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_test"}}, chatItems: []larkopenapi.ChatMessage{message}}
	history.chatWindowItems = func(from, to time.Time) []larkopenapi.ChatMessage {
		created := start.Add(time.Minute)
		if created.Before(from) || !created.Before(to) {
			return nil
		}
		return []larkopenapi.ChatMessage{message}
	}

	jobs := &dailyProcessorJobsFake{}
	summary := &dailySummaryAskerFake{reply: dailySkipReply}
	processor := &abeeDailySummaryProcessor{
		threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}}, environment: "test", appID: "app-test", jobs: jobs, history: history,
		summary: summary, debugCreatorUserKey: "jory-ai",
		issuer: larkabee.SessionIssuerFunc(func(_ context.Context, identity larkabee.UserIdentity) (string, error) {
			if identity.UserKey != "jory-ai" {
				t.Fatalf("wrong debug creator: %+v", identity)
			}
			return "delegated-test-creator", nil
		}),
	}
	job := repo.AbeeDailySummaryJob{ID: "job-test", Environment: "test", AppID: "app-test", ChatID: "oc_test", LocalDate: start, RunKind: "debug", WindowStart: start, WindowEnd: start.Add(5 * time.Minute), AttemptCount: 1}
	if err := processor.processOne(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if jobs.debugUserKey != "jory-ai" || jobs.creatorChat != "" || summary.input.SessionToken != "delegated-test-creator" || !jobs.debugNoChange {
		t.Fatalf("debug summary did not use its confirmed creator: jobs=%+v", jobs)
	}
}

func TestAbeeDailyDebugAutoBoundGroupUsesItsOwnCreator(t *testing.T) {
	start := time.Date(2026, 10, 10, 1, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_1", ChatID: "oc_bound", CreateTime: strconv.FormatInt(start.Add(time.Minute).UnixMilli(), 10)}
	message.Body.Content = `{"text":"需求群日报测试"}`
	history := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_bound", Name: "【日报E2E-可删】需求群"}}, chatItems: []larkopenapi.ChatMessage{message}}
	history.chatWindowItems = func(from, to time.Time) []larkopenapi.ChatMessage {
		created := start.Add(time.Minute)
		if created.Before(from) || !created.Before(to) {
			return nil
		}
		return []larkopenapi.ChatMessage{message}
	}

	jobs := &dailyProcessorJobsFake{}
	summary := &dailySummaryAskerFake{reply: dailySkipReply}
	processor := &abeeDailySummaryProcessor{
		threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}}, environment: "test", appID: "app-test", jobs: jobs, history: history,
		summary: summary, debugRun: &AbeeDailyDebugRun{Environment: "test", ChatName: "【日报E2E-可删】需求群"},
		issuer: larkabee.SessionIssuerFunc(func(_ context.Context, identity larkabee.UserIdentity) (string, error) {
			if identity.UserID != "creator-id" || identity.UserKey != "jory-ai" {
				t.Fatalf("wrong bound group creator: %+v", identity)
			}
			return "delegated-bound-creator", nil
		}),
	}
	job := repo.AbeeDailySummaryJob{ID: "job-bound", Environment: "test", AppID: "app-test", ChatID: "oc_bound", LocalDate: start, RunKind: "debug", WindowStart: start, WindowEnd: start.Add(5 * time.Minute), AttemptCount: 1}
	if err := processor.processOne(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if jobs.creatorChat != "oc_bound" || jobs.debugUserKey != "" || summary.input.SessionToken != "delegated-bound-creator" {
		t.Fatalf("debug summary did not use auto-bound group creator: jobs=%+v", jobs)
	}
}

func TestAbeeDailyDebugRejectsJobFromPreviousConfiguredGroup(t *testing.T) {
	jobs := &dailyProcessorJobsFake{}
	processor := &abeeDailySummaryProcessor{
		threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}},
		jobs:    jobs, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_current", Name: "【日报E2E-可删】需求群"}}},
		debugRun: &AbeeDailyDebugRun{Environment: "test", ChatName: "【日报E2E-可删】需求群"},
	}
	err := processor.processOne(context.Background(), repo.AbeeDailySummaryJob{RunKind: "debug", ChatID: "oc_previous"})
	if err == nil || len(jobs.phases) != 0 {
		t.Fatalf("previous group's debug job was processed: err=%v phases=%v", err, jobs.phases)
	}
}

func TestAbeeDailyDebugIgnoresItsOwnSummaryCard(t *testing.T) {
	start := time.Date(2026, 9, 30, 22, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_self", ChatID: "oc_test", MsgType: "interactive", CreateTime: strconv.FormatInt(start.Add(time.Minute).UnixMilli(), 10)}
	message.Sender.ID, message.Sender.SenderType = "app-test", "app"
	message.Body.Content = `{"title":"讨论总结 · 09-30 22:00–09-30 22:05","elements":[]}`
	history := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_test"}}, chatWindowItems: dailyProcessorWindowMessages(message)}
	jobs := &dailyProcessorJobsFake{}
	summary := &dailySummaryAskerFake{reply: "invalid JSON must not be requested"}
	sender := &dailyProcessorSenderFake{messageID: "unexpected"}
	processor := &abeeDailySummaryProcessor{
		threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}}, environment: "test", appID: "app-test", jobs: jobs, history: history, summary: summary, sender: sender}
	job := repo.AbeeDailySummaryJob{ID: "job-self-card", Environment: "test", AppID: "app-test", ChatID: "oc_test", LocalDate: start, RunKind: "debug", WindowStart: start, WindowEnd: start.Add(5 * time.Minute), AttemptCount: 1}
	if err := processor.processOne(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if summary.calls != 0 || sender.calls != 0 || !jobs.debugNoChange || jobs.noChangeReason != "NO_MESSAGES" {
		t.Fatalf("Abee's own card should complete as no-change without Limen or Lark send: calls=%d sends=%d jobs=%+v", summary.calls, sender.calls, jobs)
	}
}

func TestAbeeDailyDebugLetsAgentJudgeBotReplyAlone(t *testing.T) {
	start := time.Date(2026, 9, 30, 22, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_reply", ChatID: "oc_test", MsgType: "interactive", CreateTime: strconv.FormatInt(start.Add(time.Minute).UnixMilli(), 10)}
	message.Sender.ID, message.Sender.SenderType = "app-test", "app"
	message.Body.Content = `{"elements":[{"tag":"div","text":{"content":"需求正文写入失败"}}]}`
	history := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_test"}}, chatWindowItems: dailyProcessorWindowMessages(message)}
	jobs := &dailyProcessorJobsFake{}
	summary := &dailySummaryAskerFake{reply: dailySkipReply}
	sender := &dailyProcessorSenderFake{messageID: "unexpected"}
	processor := &abeeDailySummaryProcessor{
		threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}}, environment: "test", appID: "app-test", jobs: jobs, history: history, summary: summary, sender: sender,
		debugCreatorUserKey: "jory-ai", issuer: larkabee.SessionIssuerFunc(func(context.Context, larkabee.UserIdentity) (string, error) { return "session", nil }),
	}
	job := repo.AbeeDailySummaryJob{ID: "job-bot-reply", Environment: "test", AppID: "app-test", ChatID: "oc_test", LocalDate: start, RunKind: "debug", WindowStart: start, WindowEnd: start.Add(5 * time.Minute), AttemptCount: 1}
	if err := processor.processOne(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if summary.calls == 0 || !strings.Contains(summary.input.Prompt, "om_reply") || sender.calls != 0 || !jobs.debugNoChange || jobs.noChangeReason != "AGENT_SKIPPED" {
		t.Fatalf("Abee reply must reach the agent, which may skip an unimportant result: calls=%d sends=%d jobs=%+v", summary.calls, sender.calls, jobs)
	}
}

func TestAbeeDailyDebugKeepsBotOutcomeWithHumanRequest(t *testing.T) {
	start := time.Date(2026, 10, 11, 13, 10, 0, 0, abeeDailyZone)
	request := larkopenapi.ChatMessage{MessageID: "om_request", ChatID: "oc_test", MsgType: "text", CreateTime: strconv.FormatInt(start.Add(time.Minute).UnixMilli(), 10)}
	request.Sender.ID, request.Sender.SenderType = "ou_user", "user"
	request.Body.Content = `{"text":"@Abee-dev 请更新需求进度"}`
	reply := larkopenapi.ChatMessage{MessageID: "om_reply", ChatID: "oc_test", MsgType: "interactive", CreateTime: strconv.FormatInt(start.Add(2*time.Minute).UnixMilli(), 10)}
	reply.Sender.ID, reply.Sender.SenderType = "app-test", "app"
	reply.Body.Content = `{"elements":[{"tag":"div","text":{"content":"需求更新失败：确认卡名称无法确认"}}]}`
	daily := larkopenapi.ChatMessage{MessageID: "om_daily", ChatID: "oc_test", MsgType: "interactive", CreateTime: strconv.FormatInt(start.Add(3*time.Minute).UnixMilli(), 10)}
	daily.Sender.ID, daily.Sender.SenderType = "app-test", "app"
	daily.Body.Content = `{"title":"讨论总结 · 10-11 13:10–10-11 13:15","elements":[]}`
	jobs := &dailyProcessorJobsFake{}
	summary := &dailySummaryAskerFake{reply: dailySkipReply}
	processor := &abeeDailySummaryProcessor{
		threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}}, environment: "test", appID: "app-test", jobs: jobs,
		history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_test"}}, chatWindowItems: dailyProcessorWindowMessages(request, reply, daily)}, summary: summary,
		debugCreatorUserKey: "jory-ai", issuer: larkabee.SessionIssuerFunc(func(context.Context, larkabee.UserIdentity) (string, error) { return "session", nil }),
	}
	job := repo.AbeeDailySummaryJob{ID: "job-human-and-reply", Environment: "test", AppID: "app-test", ChatID: "oc_test", LocalDate: start, RunKind: "debug", WindowStart: start, WindowEnd: start.Add(5 * time.Minute), AttemptCount: 1}
	if err := processor.processOne(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(summary.input.Prompt, "om_request") || !strings.Contains(summary.input.Prompt, "om_reply") || strings.Contains(summary.input.Prompt, "om_daily") {
		t.Fatalf("human request and Abee outcome must reach the agent, but prior daily card must not: %s", summary.input.Prompt)
	}
	if !jobs.debugNoChange || jobs.noChangeReason != "AGENT_SKIPPED" {
		t.Fatalf("unresolved operation dialog should be skipped by the agent: %+v", jobs)
	}
}

func TestAbeeDailyProcessorNeverRetriesAmbiguousSendInline(t *testing.T) {
	start := time.Date(2026, 9, 29, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_1", ChatID: "oc_1", CreateTime: strconv.FormatInt(start.Add(8*time.Hour).UnixMilli(), 10)}
	message.Body.Content = `{"text":"发布候选版本"}`
	history := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_1"}}, chatItems: []larkopenapi.ChatMessage{message}}
	jobs := &dailyProcessorJobsFake{}
	threads := &dailyProcessorThreadsFake{}
	threads.ready = true
	summary := &dailySummaryAskerFake{reply: dailyProcessorSummaryReply("om_1", start.Add(8*time.Hour).Format(time.RFC3339))}
	intents := &dailyProcessorIntentFake{}
	sender := &dailyProcessorSenderFake{err: errors.New("connection lost after request")}
	processor := &abeeDailySummaryProcessor{environment: "test", appID: "app-1", jobs: jobs, threads: threads, intents: intents, history: history, summary: summary, sender: sender,
		issuer: larkabee.SessionIssuerFunc(func(context.Context, larkabee.UserIdentity) (string, error) { return "delegated-creator", nil })}
	job := repo.AbeeDailySummaryJob{ID: "intent-2", Environment: "test", AppID: "app-1", ChatID: "oc_1", LocalDate: start, RunKind: "daily", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), AttemptCount: 1}
	if err := processor.processOne(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if sender.calls != 1 || jobs.finishStatus != "SEND_UNKNOWN" || jobs.sentSnapshot != nil {
		t.Fatalf("ambiguous send was retried or advanced state: sender=%+v job=%+v", sender, jobs)
	}
}

func dailyProcessorSummaryReply(messageID, sourceTime string) string {
	return dailyPublishReply(fmt.Sprintf("**发布候选版本**：群内提出发布候选版本。%s %s", messageID, sourceTime))
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestAbeeDailyQueuedDeliveryTimeForOneShotDebug(t *testing.T) {
	zone := time.FixedZone("UTC+8", 8*3600)
	end := time.Date(2026, 10, 19, 14, 0, 0, 0, zone)
	job := repo.AbeeDailySummaryJob{RunKind: "debug", WindowEnd: end}
	if _, queued, err := abeeDailyQueuedDeliveryTime(job, "14:20", false); err != nil || queued {
		t.Fatalf("ordinary debug must remain immediate: queued=%t err=%v", queued, err)
	}
	if due, queued, err := abeeDailyQueuedDeliveryTime(job, "14:20", true); err != nil || !queued || !due.Equal(end.Add(20*time.Minute)) {
		t.Fatalf("one-shot debug queue: due=%s queued=%t err=%v", due, queued, err)
	}
	if _, _, err := abeeDailyQueuedDeliveryTime(job, "13:50", true); err == nil {
		t.Fatal("debug card must not be due before its source window ends")
	}
	job.RunKind = "daily"
	if due, queued, err := abeeDailyQueuedDeliveryTime(job, "14:20", false); err != nil || !queued || !due.Equal(end.Add(20*time.Minute)) {
		t.Fatalf("formal queue changed: due=%s queued=%t err=%v", due, queued, err)
	}
}

func TestAbeeDailyUnsupportedOnlyWindowSkipsLLMAndPersists(t *testing.T) {
	start := time.Date(2026, 10, 12, 0, 0, 0, 0, abeeDailyZone)
	for _, msgType := range []string{"audio", "file"} {
		t.Run(msgType, func(t *testing.T) {
			m := larkopenapi.ChatMessage{MessageID: "unsupported", ChatID: "oc_test", MsgType: msgType, CreateTime: strconv.FormatInt(start.Add(time.Minute).UnixMilli(), 10)}
			m.Body.Content = `{"file_name":"notes.pdf","file_key":"file","text":"已完成"}`
			jobs := &dailyProcessorJobsFake{}
			model := &dailySummaryAskerFake{}
			sender := &dailyProcessorSenderFake{}
			p := &abeeDailySummaryProcessor{
				jobs: jobs, summary: model, sender: sender,
				threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}},
				history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_test"}}, chatWindowItems: dailyProcessorWindowMessages(m)},
			}
			job := repo.AbeeDailySummaryJob{ID: "unsupported-only", Environment: "test", AppID: "app-test", ChatID: "oc_test", LocalDate: start, RunKind: "debug", WindowStart: start, WindowEnd: start.Add(5 * time.Minute), AttemptCount: 1}
			if err := p.processOne(context.Background(), job); err != nil {
				t.Fatal(err)
			}
			if model.calls != 0 || sender.calls != 0 || !jobs.debugNoChange {
				t.Fatalf("unsupported-only input must persist quietly without LLM/send: model=%d send=%d saved=%t", model.calls, sender.calls, jobs.debugNoChange)
			}
		})
	}
}

// The history API honors each requested half-open interval, including recent
// background reads. Current-window fixtures must not leak into the prior read.
func dailyProcessorWindowMessages(items ...larkopenapi.ChatMessage) func(time.Time, time.Time) []larkopenapi.ChatMessage {
	return func(start, end time.Time) []larkopenapi.ChatMessage {
		var out []larkopenapi.ChatMessage
		for _, item := range items {
			created, err := parseAbeeMessageTime(item.CreateTime)
			if err == nil && !created.Before(start) && created.Before(end) {
				out = append(out, item)
			}
		}
		return out
	}
}
