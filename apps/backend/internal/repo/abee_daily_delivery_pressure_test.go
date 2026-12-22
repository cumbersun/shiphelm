package repo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Real repositories and HTTP client, disposable PG and simulated Lark only.
// Unknown outcomes stay unknown; this test never invents a successful receipt.
func TestDailyDeliveryPressureFaultMatrix(t *testing.T) {
	for _, concurrency := range []int{10, 20, 30} {
		t.Run(fmt.Sprint(concurrency), func(t *testing.T) {
			db, r, base, draft := dailyTwoPhaseFixture(t)
			r.chatID = ""
			ctx := context.Background()
			modes := map[string]int{}
			jobIDs := map[int]string{}
			for i := 0; i < 30; i++ {
				for w := 0; w < 2; w++ {
					j := base
					if i != 0 || w != 0 {
						j.ID = uuid.NewString()
						j.ChatID = fmt.Sprintf("oc_pressure_%d", i)
						if i == 0 {
							j.ChatID = base.ChatID
						}
						j.LocalDate = base.LocalDate.AddDate(0, 0, w)
						j.WindowStart = base.WindowStart.AddDate(0, 0, w)
						j.WindowEnd = base.WindowEnd.AddDate(0, 0, w)
						if w == 0 {
							if e := db.Exec(`INSERT INTO lark_chat_bindings(chat_id) VALUES (?)`, j.ChatID).Error; e != nil {
								t.Fatal(e)
							}
						}
						if e := db.Exec(`INSERT INTO lark_abee_daily_summary_jobs(id,environment,app_id,chat_id,local_date,run_kind,window_start,window_end,status,attempt_count,locked_until) VALUES (?::uuid,?,?,?,?,?,?,?,'CLAIMED',1,now()+interval '1 hour')`, j.ID, j.Environment, j.AppID, j.ChatID, j.LocalDate.Format(time.DateOnly), j.RunKind, j.WindowStart, j.WindowEnd).Error; e != nil {
							t.Fatal(e)
						}
					}
					modes[j.ID] = -1
					if w == 0 {
						modes[j.ID] = i
						jobIDs[i] = j.ID
					}
					if e := r.StageDraft(ctx, j, draft, time.Now().Add(-time.Minute)); e != nil {
						t.Fatal(e)
					}
				}
			}
			var mu sync.Mutex
			requests := map[string]int{}
			remote := map[string]string{}
			crashed := map[string]bool{}
			var active, peak atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				if strings.Contains(q.URL.Path, "tenant_access_token") {
					fmt.Fprint(w, `{"code":0,"tenant_access_token":"simulated","expire":7200}`)
					return
				}
				var b map[string]string
				if json.NewDecoder(q.Body).Decode(&b) != nil {
					w.WriteHeader(400)
					return
				}
				id := b["uuid"]
				n := active.Add(1)
				defer active.Add(-1)
				for old := peak.Load(); n > old; old = peak.Load() {
					if peak.CompareAndSwap(old, n) {
						break
					}
				}
				time.Sleep(10 * time.Millisecond)
				mu.Lock()
				requests[id]++
				attempt := requests[id]
				mode := modes[id]
				mu.Unlock()
				if attempt == 1 {
					switch mode {
					case 0, 1:
						w.Header().Set("Retry-After", "60")
						if mode == 0 {
							w.WriteHeader(429)
						} else {
							w.WriteHeader(400)
						}
						fmt.Fprint(w, `{"code":99991400}`)
						return
					case 3:
						w.WriteHeader(500)
						return
					case 5:
						<-q.Context().Done()
						return
					}
				}
				mid := "om_simulated_" + id
				mu.Lock()
				remote[id] = mid
				mu.Unlock()
				if attempt == 1 && mode == 2 {
					w.WriteHeader(503)
					return
				}
				if attempt == 1 && mode == 4 {
					conn, _, e := w.(http.Hijacker).Hijack()
					if e == nil {
						conn.Close()
					}
					return
				}
				json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]string{"message_id": mid}})
			}))
			defer srv.Close()
			client := larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: srv.URL, AppID: "simulated", AppSecret: "simulated"})
			round := func() {
				var wg sync.WaitGroup
				for k := 0; k < concurrency; k++ {
					wg.Add(1)
					go func() {
						defer wg.Done()
						for {
							c, e := r.ClaimDraft(ctx)
							if e != nil {
								t.Error(e)
								return
							}
							if c == nil {
								return
							}
							mu.Lock()
							crash := modes[c.Job.ID] == 7 && !crashed[c.Job.ID]
							if crash {
								crashed[c.Job.ID] = true
							}
							mu.Unlock()
							if crash {
								continue
							}
							content := fmt.Sprintf(`{"job":"%s"}`, c.Job.ID)
							frozen, e := r.FreezeDraft(ctx, *c, content, []byte(`[]`), time.Now(), "")
							if e != nil {
								t.Error(e)
								return
							}
							call, stop := context.WithTimeout(ctx, 100*time.Millisecond)
							mid, e := client.SendMessageWithUUID(call, frozen.ChatID, "chat_id", "interactive", frozen.Content, frozen.IntentID)
							stop()
							if e != nil {
								var limit *larkopenapi.MessageRateLimitError
								if errors.As(e, &limit) {
									if e = r.RetryRejectedSend(ctx, *frozen, time.Now().Add(time.Duration(limit.RetryAfterSeconds)*time.Second)); e != nil {
										t.Error(e)
									}
								}
								continue
							}
							if modes[c.Job.ID] == 6 {
								continue
							} // Simulate accepted response followed by process loss before DB confirmation.
							if e = r.MarkSent(ctx, frozen.JobID, mid); e != nil {
								t.Error(e)
							}
						}
					}()
				}
				wg.Wait()
			}
			round()
			// Advance only this disposable test's retry clocks and expired crash lease.
			if e := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET available_at=now()-interval '1 second',locked_until=CASE WHEN locked_until IS NOT NULL THEN now()-interval '1 second' ELSE NULL END WHERE status='READY_TO_SEND'`).Error; e != nil {
				t.Fatal(e)
			}
			r = NewAbeeDailyQueuedDeliveryRepository(db, base.Environment, base.AppID, "", 0).(*abeeDailyQueuedDeliveryRepository)
			round()
			var sent, unknown int64
			db.Table("lark_abee_daily_summary_jobs").Where("status = ?", "SENT").Count(&sent)
			db.Table("lark_abee_daily_summary_jobs").Where("status = ?", "SEND_UNKNOWN").Count(&unknown)
			if sent != 55 || unknown != 5 {
				t.Fatalf("expected 55 confirmed and 5 uncertain, got sent=%d unknown=%d", sent, unknown)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(remote) != 58 {
				t.Fatalf("remote accepted=%d want 58", len(remote))
			}
			for id, n := range requests {
				want := 1
				if modes[id] == 0 || modes[id] == 1 {
					want = 2
				}
				if n != want {
					t.Fatalf("blind retry mode=%d requests=%d", modes[id], n)
				}
			}
			for _, i := range []int{2, 3, 4, 5, 6} {
				if requests[jobIDs[i]] != 1 {
					t.Fatal("unknown resent")
				}
			}
			t.Logf("concurrency=%d jobs=60 confirmed=55 uncertain=5 remote_accepted=58 duplicates=0 HTTP_peak=%d; explicit refusals recovered after restart; all 30 following windows completed", concurrency, peak.Load())
		})
	}
}
