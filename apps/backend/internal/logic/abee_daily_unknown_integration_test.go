package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDailyUnknownWorkerAcceptedDropDurableAcceptance(t *testing.T) {
	runDailyAcceptedUnknownDurableAcceptance(t, false)
}

func TestDailyUnknownWorkerAcceptedSenderPanicDurableAcceptance(t *testing.T) {
	runDailyAcceptedUnknownDurableAcceptance(t, true)
}

type dailyAcceptedPanicSender struct{ client *larkopenapi.Client }

func (s dailyAcceptedPanicSender) SendMessageWithUUID(ctx context.Context, chat, idType, typ, content, id string) (string, error) {
	_, _ = s.client.SendMessageWithUUID(ctx, chat, idType, typ, content, id)
	panic("simulated post-acceptance client fault")
}

func runDailyAcceptedUnknownDurableAcceptance(t *testing.T, panicAfterSend bool) {
	db := tasklistPipelineDB(t)
	for _, n := range []string{"daily_summary_jobs", "daily_summary_send_intents", "daily_summary_state_snapshot", "daily_summary_no_publish_reason", "daily_summary_queued_delivery", "daily_ordinary_job_scope", "daily_summary_todo_status", "daily_two_phase_drafts", "daily_object_status", "group_memberships", "daily_ordinary_thread_coverage", "daily_ordinary_debug_delivery"} {
		b, e := os.ReadFile("../../sql/migrations/add_lark_abee_" + n + ".sql")
		if e != nil {
			t.Fatal(e)
		}
		if e = db.Exec(string(b)).Error; e != nil {
			t.Fatal(n, e)
		}
	}
	for _, sql := range []string{`CREATE TABLE lark_chat_bindings(chat_id text,created_at timestamptz,object_type text,bind_source text,deleted_at timestamptz)`, `CREATE TABLE lark_abee_daily_thread_coverage(environment text,app_id text,chat_id text,covered_from timestamptz,covered_until timestamptz)`} {
		if e := db.Exec(sql).Error; e != nil {
			t.Fatal(e)
		}
	}
	if e := db.Exec(`INSERT INTO lark_chat_bindings VALUES('oc_durable',now()-interval '1 year','requirement','auto',NULL); INSERT INTO lark_abee_daily_thread_coverage VALUES('test','isolated','oc_durable',now()-interval '2 years',now()+interval '1 year')`).Error; e != nil {
		t.Fatal(e)
	}

	ctx := context.Background()
	zone := time.FixedZone("UTC+8", 8*3600)
	now := time.Now().In(zone)
	day := time.Date(now.Year(), now.Month(), now.Day()-1, 0, 0, 0, 0, zone)
	j := repo.AbeeDailySummaryJob{ID: uuid.NewString(), Environment: "test", AppID: "app", ChatID: "oc_durable", RunKind: "debug", DebugRunID: "qc-worker-daily-" + day.Format("20060102-1504"), LocalDate: day, WindowStart: day, WindowEnd: day.Add(24 * time.Hour), AttemptCount: 1}
	if e := db.Exec(`INSERT INTO lark_abee_daily_summary_jobs(id,environment,app_id,chat_id,local_date,run_kind,debug_run_id,window_start,window_end,status,attempt_count,locked_until) VALUES(?::uuid,?,?,?,?,?,?,?,?,'CLAIMED',1,now()+interval '1 hour')`, j.ID, j.Environment, j.AppID, j.ChatID, day.Format(time.DateOnly), j.RunKind, j.DebugRunID, j.WindowStart, j.WindowEnd).Error; e != nil {
		t.Fatal(e)
	}
	content := `{"config":{"wide_screen_mode":true},"header":{"title":{"tag":"plain_text","content":"隔离对账窗口"},"template":"blue"},"elements":[{"tag":"div","text":{"tag":"lark_md","content":"**排期**：周五验收。 [来源](https://example.test/original)"}}]}`
	r := repo.NewAbeeDailyQueuedDebugDeliveryRepository(db, "app", j.DebugRunID)
	if e := r.Stage(ctx, j, content, []byte(`[]`), time.Now().Add(-time.Second)); e != nil {
		t.Fatal(e)
	}
	var sends, reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if strings.Contains(q.URL.Path, "tenant_access_token") {
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"simulated","expire":7200}`)
			return
		}
		if q.Method == http.MethodPost {
			sends.Add(1)
			w.WriteHeader(503)
			return
		}
		reads.Add(1)
		m := larkopenapi.ChatMessage{MessageID: "om_accepted_without_response", ChatID: j.ChatID, MsgType: "interactive", CreateTime: strconv.FormatInt(time.Now().Add(-2*time.Minute).UnixMilli(), 10)}
		m.Sender.ID = "app"
		m.Sender.SenderType = "app"
		m.Body.Content = `{"title":"隔离对账窗口","elements":[[{"tag":"text","text":"排期：周五验收。 "},{"tag":"a","href":"https://example.test/original","text":"来源"}]]}`
		json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"items": []larkopenapi.ChatMessage{m}, "has_more": false}})
	}))
	defer srv.Close()
	client := larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: srv.URL, AppID: "app", AppSecret: "simulated"})
	p := &abeeDailySummaryProcessor{deliveries: r, sender: client}
	if panicAfterSend {
		p.sender = dailyAcceptedPanicSender{client: client}
	}
	if _, e := p.deliverNext(ctx); e == nil {
		t.Fatal("expected uncertain send")
	}
	// Advance only the disposable settlement clock, without resetting intent/status.
	if e := db.Exec(`UPDATE lark_abee_daily_summary_send_intents SET updated_at=now()-interval '3 minutes' WHERE job_id=?::uuid`, j.ID).Error; e != nil {
		t.Fatal(e)
	}
	var before string
	db.Raw(`SELECT j.status||':'||i.status FROM lark_abee_daily_summary_jobs j JOIN lark_abee_daily_summary_send_intents i ON i.job_id=j.id WHERE j.id=?::uuid`, j.ID).Scan(&before)
	if before != "SEND_UNKNOWN:SEND_UNKNOWN" {
		t.Fatalf("uncertain result not preserved: %s", before)
	}
	if claimed, e := p.deliverNext(ctx); e != nil || claimed || sends.Load() != 1 {
		t.Fatalf("uncertain send reclaimed: claimed=%t sends=%d err=%v", claimed, sends.Load(), e)
	}
	// Fresh store and fresh HTTP client, as after a process restart. Read-only
	// history proves the exact unique message; no second POST is permitted.
	client = larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: srv.URL, AppID: "app", AppSecret: "simulated"})
	scope := repo.AbeeDailyUnknownScanScope{Environment: "test", AppID: "app", Campaign: "qc-worker-daily", Start: j.WindowStart, End: j.WindowEnd}
	batch, e := runDailyUnknownBatch(ctx, repo.NewAbeeDailyUnknownReceiptRepository(db), client, scope, "", 100, 30, time.Second)
	if e != nil || batch.Confirmed != 1 || batch.Unresolved != 0 {
		t.Fatalf("automatic durable recovery: %+v %v", batch, e)
	}
	again, e := runDailyUnknownBatch(ctx, repo.NewAbeeDailyUnknownReceiptRepository(db), client, scope, "", 100, 30, time.Second)
	if e != nil || again.Scanned != 0 {
		t.Fatalf("confirmed receipt rescanned %+v %v", again, e)
	}
	var state string
	db.Raw(`SELECT j.status||':'||i.status FROM lark_abee_daily_summary_jobs j JOIN lark_abee_daily_summary_send_intents i ON i.job_id=j.id WHERE j.id=?::uuid`, j.ID).Scan(&state)
	if state != "SENT:SENT" || sends.Load() != 1 || reads.Load() != 1 {
		t.Fatalf("state=%s sends=%d reads=%d", state, sends.Load(), reads.Load())
	}
	t.Logf("real PG + HTTP: accepted503/panic=%t -> durable UNKNOWN -> reconstructed store/client -> unique exact history -> SENT; POST=1, GET=1; no live Lark send", panicAfterSend)
}
