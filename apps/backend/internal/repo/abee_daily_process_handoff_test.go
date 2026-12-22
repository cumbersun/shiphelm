package repo

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// This child is an actual queue claimant. SIGKILL cannot run its release path.
func TestDailyProcessLeaseHelper(t *testing.T) {
	schema := os.Getenv("ABEE_HANDOFF_CHILD_SCHEMA")
	if schema == "" {
		t.Skip("subprocess helper")
	}
	if !strings.HasPrefix(schema, "abee_two_phase_") || strings.Trim(schema, "abcdefghijklmnopqrstuvwxyz0123456789_") != "" {
		t.Fatal("invalid isolated schema")
	}
	u, err := url.Parse(os.Getenv("ABEE_TODO_TEST_DATABASE_URL"))
	if err != nil || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") {
		t.Fatal("child requires disposable localhost PostgreSQL")
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal("child PostgreSQL unavailable")
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	store := &abeeDailySummaryJobRepository{db: db}
	lease := 2
	if os.Getenv("ABEE_HANDOFF_CHILD_MODE") == "graceful" {
		lease = 300
	}
	jobs, err := store.ClaimDebug(context.Background(), "process-handoff", 1, lease)
	if err != nil || len(jobs) != 1 {
		t.Fatal("child did not claim exactly one job")
	}
	raw, _ := json.Marshal(jobs[0])
	fmt.Println("CLAIM:" + string(raw))
	// The parent controls the normal stop; the hard-kill branch never reaches it.
	if !bufio.NewScanner(os.Stdin).Scan() {
		t.Fatal("missing normal-stop instruction")
	}
	if ok, err := store.ReleaseInterruptedClaim(context.Background(), jobs[0]); err != nil || !ok {
		t.Fatal("graceful release failed")
	}
}

func TestDailyActualProcessHardKillAndGracefulHandoff(t *testing.T) {
	for _, mode := range []string{"hard-kill", "graceful"} {
		t.Run(mode, func(t *testing.T) {
			db, _, job, _ := dailyTwoPhaseFixture(t)
			if err := db.Exec(`CREATE TABLE lark_abee_daily_thread_coverage(environment text,app_id text,chat_id text,covered_from timestamptz,covered_until timestamptz)`).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET status='PENDING',attempt_count=0,locked_until=NULL,run_kind='debug',debug_run_id='process-handoff',available_at=now() WHERE id=?::uuid`, job.ID).Error; err != nil {
				t.Fatal(err)
			}
			var schema string
			if err := db.Raw(`SELECT current_schema()`).Scan(&schema).Error; err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDailyProcessLeaseHelper$", "-test.v")
			cmd.Env = append(os.Environ(), "ABEE_HANDOFF_CHILD_SCHEMA="+schema, "ABEE_HANDOFF_CHILD_MODE="+mode)
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
			scanner := bufio.NewScanner(stdout)
			var first AbeeDailySummaryJob
			for scanner.Scan() {
				if line := scanner.Text(); strings.HasPrefix(line, "CLAIM:") {
					if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "CLAIM:")), &first); err != nil {
						t.Fatal(err)
					}
					break
				}
			}
			if first.ID != job.ID || first.AttemptCount != 1 {
				t.Fatal("child claim receipt missing")
			}
			store := &abeeDailySummaryJobRepository{db: db}
			started := time.Now()
			if mode == "hard-kill" {
				if err := cmd.Process.Kill(); err != nil {
					t.Fatal(err)
				}
				if err := cmd.Wait(); err == nil {
					t.Fatal("killed process exited normally")
				}
				var state struct{ Status, Error string }
				db.Raw(`SELECT status,last_error_code AS error FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, job.ID).Scan(&state)
				if state.Status != "CLAIMED" || state.Error == "WORKER_INTERRUPTED" {
					t.Fatal("hard kill incorrectly ran graceful cleanup")
				}
				if jobs, err := store.ClaimDebug(context.Background(), "process-handoff", 1, 300); err != nil || len(jobs) != 0 {
					t.Fatal("live lease stolen immediately after kill")
				}
			} else {
				fmt.Fprintln(stdin, "stop")
				_ = stdin.Close()
				if err := cmd.Wait(); err != nil {
					t.Fatal("graceful child failed")
				}
				var state string
				db.Raw(`SELECT status FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, job.ID).Scan(&state)
				if state != "RETRYABLE" {
					t.Fatal("normal stop did not release claim")
				}
			}
			var next []AbeeDailySummaryJob
			deadline := time.Now().Add(4 * time.Second)
			for time.Now().Before(deadline) {
				next, err = store.ClaimDebug(context.Background(), "process-handoff", 1, 300)
				if err != nil {
					t.Fatal(err)
				}
				if len(next) > 0 {
					break
				}
				time.Sleep(25 * time.Millisecond)
			}
			if len(next) != 1 || next[0].ID != first.ID || next[0].AttemptCount != 2 {
				t.Fatal("successor did not acquire next claim generation")
			}
			if mode == "graceful" && time.Since(started) > 2*time.Second {
				t.Fatal("graceful stop unnecessarily waited for 300s lease")
			}
			if ok, err := store.ReleaseInterruptedClaim(context.Background(), first); err != nil || ok {
				t.Fatal("old claimant released successor")
			}
			if ok, err := store.SetPhase(context.Background(), first, "GENERATING"); err != nil || ok {
				t.Fatal("old claimant changed successor phase")
			}
			if ok, err := store.ExtendLease(context.Background(), first, 300); err != nil || ok {
				t.Fatal("old claimant extended successor lease")
			}
			var intents int64
			db.Table("lark_abee_daily_summary_send_intents").Count(&intents)
			if intents != 0 {
				t.Fatal("handoff invented a send intent")
			}
			t.Logf("mode=%s actual_child_pid=%d old_attempt=1 next_attempt=2 handoff_ms=%d no_intents=true", mode, cmd.Process.Pid, time.Since(started).Milliseconds())
		})
	}
}
