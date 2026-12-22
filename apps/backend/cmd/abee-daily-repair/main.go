// Command abee-daily-repair grants a bounded second attempt cycle to an exact
// existing zero-intent test/debug failure. It never sends, creates a job, or
// resets counters. The running shared workers keep all normal scope/source gates.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	job := flag.String("job", "", "exact existing failed job UUID")
	chat := flag.String("chat", "", "exact test chat")
	campaign := flag.String("campaign", "", "exact active test campaign prefix")
	start := flag.String("start", "", "campaign start RFC3339")
	stop := flag.String("stop", "", "actual configured campaign stop RFC3339")
	apply := flag.Bool("apply", false, "grant bounded retry; never send or reset")
	evidence := flag.String("evidence", "", "exclusive local JSONL audit path; required for apply")
	reason := flag.String("reason", "", "verified repair/reference; required for apply")
	flag.Parse()
	if os.Getenv("ABEE_DAILY_REPAIR_ENV") != "test" || *job == "" || *chat == "" {
		return fmt.Errorf("requires exact --job, --chat and ABEE_DAILY_REPAIR_ENV=test")
	}
	begin, e1 := time.Parse(time.RFC3339, *start)
	end, e2 := time.Parse(time.RFC3339, *stop)
	dsn, app := os.Getenv("ABEE_DAILY_REPAIR_DSN"), os.Getenv("ABEE_DAILY_REPAIR_APP_ID")
	if e1 != nil || e2 != nil || dsn == "" || app == "" {
		return fmt.Errorf("requires complete private connection and bounded campaign times")
	}
	if *apply && (*evidence == "" || *reason == "" || len(*reason) > 1000) {
		return fmt.Errorf("apply requires a new --evidence path and concrete --reason")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return fmt.Errorf("database unavailable; no repair granted")
	}
	raw, err := db.DB()
	if err != nil {
		return fmt.Errorf("database unavailable")
	}
	defer raw.Close()
	raw.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if !*apply {
		if err := db.WithContext(ctx).Exec("SET default_transaction_read_only=on").Error; err != nil {
			return fmt.Errorf("read-only preview unavailable")
		}
	}
	s := repo.AbeeDailyDebugRepairScope{Environment: "test", AppID: app, ChatID: *chat, Campaign: *campaign, Start: begin, End: end}
	store := repo.NewAbeeDailyDebugRepairRepository(db)
	preview, err := store.Load(ctx, s, *job)
	if err != nil {
		return fmt.Errorf("no repairable zero-intent failure in exact live test scope; no state changed")
	}
	if !*apply {
		return json.NewEncoder(os.Stdout).Encode(map[string]any{
			"job_id": preview.Job.ID, "status": preview.Job.Status, "error_code": preview.Job.LastErrorCode,
			"attempt_count": preview.Job.AttemptCount, "interruption_count": preview.Job.InterruptionCount,
			"delivery_attempt_count": preview.DeliveryAttempts, "has_draft": preview.HasDraft,
			"window_start": preview.Job.WindowStart, "window_end": preview.Job.WindowEnd,
			"applied": false, "no_send": true, "no_counter_reset": true,
		})
	}
	audit, err := os.OpenFile(*evidence, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("exclusive audit file unavailable; no state changed")
	}
	defer audit.Close()
	encoder := json.NewEncoder(audit)
	if err = encoder.Encode(map[string]any{"event": "before_grant", "at": time.Now(), "reason": *reason, "scope": s, "preview": preview, "no_send": true, "no_counter_reset": true}); err != nil {
		return fmt.Errorf("audit write failed; no state changed")
	}
	if err = audit.Sync(); err != nil {
		return fmt.Errorf("audit sync failed; no state changed")
	}
	applied, err := store.Grant(ctx, s, preview)
	if err != nil {
		return fmt.Errorf("repair grant not confirmed; inspect original job by ID before retrying; audit preserved")
	}
	if err = encoder.Encode(map[string]any{"event": "grant_result", "at": time.Now(), "applied": applied, "job_id": *job, "no_send": true, "no_counter_reset": true}); err != nil {
		return fmt.Errorf("grant audit result write failed; inspect original job before retrying")
	}
	if err = audit.Sync(); err != nil {
		return fmt.Errorf("grant audit sync failed; inspect original job before retrying")
	}
	if !applied {
		return fmt.Errorf("preview changed or intent appeared; no repair granted")
	}
	fmt.Printf("job_id=%s granted=true normal_worker_pending=true no_send=true no_counter_reset=true\n", *job)
	return nil
}
