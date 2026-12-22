// Command abee-todo-repair explicitly hands one exact, zero-intent test failure
// back to the normal resource worker after a verified fix. It never sends a
// message, creates a Task, resets a counter, or changes a frozen review.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	runID := flag.String("run", "", "original terminal run UUID")
	retryID := flag.String("retry", "", "existing exact resource retry UUID")
	chat := flag.String("chat", "", "exact test chat")
	campaign := flag.String("campaign", "", "exact active debug campaign")
	start := flag.String("start", "", "actual campaign start RFC3339")
	end := flag.String("stop", "", "actual campaign dispatch stop RFC3339")
	sourceFile := flag.String("sources", "", "private JSON array of exact original source IDs")
	fix := flag.String("fix", "", "verified deployed full fix commit")
	proof := flag.String("runtime-proof", "", "local verified runtime evidence path")
	auditPath := flag.String("evidence", "", "new exclusive audit path for apply")
	partialRun := flag.String("continue-partial", "", "register once to continue the exact unreviewed final claim; never grant a new cycle")
	partialDigest := flag.String("partial-evidence", "", "exact original partial run evidence digest")
	recheckEvidence := flag.String("recheck-evidence", "", "original canonical frozen evidence for one fixed-source test cycle")
	pendingItems := flag.String("pending-items", "", "optional private JSON array of exact original unsent item UUIDs; never permits a remote or unknown intent")
	apply := flag.Bool("apply", false, "grant once; no reset or Task writes")
	flag.Parse()
	if os.Getenv("ABEE_TODO_REPAIR_ENV") != "test" {
		return fmt.Errorf("requires ABEE_TODO_REPAIR_ENV=test")
	}
	begin, e1 := time.Parse(time.RFC3339, *start)
	stop, e2 := time.Parse(time.RFC3339, *end)
	if e1 != nil || e2 != nil || *proof == "" {
		return fmt.Errorf("complete actual campaign and runtime proof required")
	}
	raw, err := os.ReadFile(*sourceFile)
	if err != nil {
		return fmt.Errorf("source manifest unavailable")
	}
	var ids []string
	if err = json.Unmarshal(raw, &ids); err != nil {
		return fmt.Errorf("invalid exact source array")
	}
	var pendingIDs []string
	if *pendingItems != "" {
		b, e := os.ReadFile(*pendingItems)
		if e != nil || json.Unmarshal(b, &pendingIDs) != nil || len(pendingIDs) == 0 || *recheckEvidence == "" {
			return fmt.Errorf("pending items require original frozen recheck evidence and exact nonempty UUID array")
		}
	}
	runtime, err := os.ReadFile(*proof)
	if err != nil || len(runtime) == 0 {
		return fmt.Errorf("runtime proof unavailable")
	}
	hash := sha256.Sum256(runtime)
	dsn, app := os.Getenv("ABEE_TODO_REPAIR_DSN"), os.Getenv("ABEE_TODO_REPAIR_APP_ID")
	if dsn == "" || app == "" {
		return fmt.Errorf("private connection and exact app required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return fmt.Errorf("database unavailable")
	}
	sql, err := db.DB()
	if err != nil {
		return err
	}
	defer sql.Close()
	sql.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if !*apply {
		if err = db.WithContext(ctx).Exec("SET default_transaction_read_only=on").Error; err != nil {
			return err
		}
	}
	var snapshot []map[string]any
	if err = db.WithContext(ctx).Raw(`SELECT q.*,u.inference_attempt_count,u.review_disposition,u.submitted_at,
 (SELECT count(*) FROM lark_abee_group_todos i WHERE i.environment=q.environment AND i.app_id=q.app_id AND i.chat_id=q.chat_id AND jsonb_exists(q.failed_sources,i.source_message_id)) AS existing_intents
 FROM lark_abee_group_todo_resource_retries q JOIN lark_abee_group_todo_runs u ON u.id=?::uuid
 WHERE q.id=?::uuid AND q.environment='test' AND q.app_id=? AND q.chat_id=? AND q.debug_run_id=?`, *runID, *retryID, app, *chat, *campaign).Scan(&snapshot).Error; err != nil || len(snapshot) != 1 {
		return fmt.Errorf("exact original test failure unavailable")
	}
	in := repo.AbeeTodoDebugRepair{Environment: "test", AppID: app, ChatID: *chat, Campaign: *campaign, RetryID: *retryID, RunID: *runID, Fix: *fix, Start: begin, End: stop, SourceIDs: ids}
	if !*apply {
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"preview": snapshot, "scope": in, "pending_item_ids": pendingIDs, "runtime_sha256": hex.EncodeToString(hash[:]), "applied": false, "no_counter_reset": true})
	}
	if *auditPath == "" {
		return fmt.Errorf("apply requires new exclusive audit path")
	}
	f, err := os.OpenFile(*auditPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("exclusive audit unavailable; no state changed")
	}
	defer f.Close()
	e := json.NewEncoder(f)
	if err = e.Encode(map[string]any{"event": "before_grant", "at": time.Now(), "scope": in, "pending_item_ids": pendingIDs, "partial_run": *partialRun, "partial_evidence": *partialDigest, "preview": snapshot, "runtime_sha256": hex.EncodeToString(hash[:])}); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	var ok bool
	if *recheckEvidence != "" {
		if *partialRun != "" {
			return fmt.Errorf("recheck and continuation are mutually exclusive")
		}
		var verified struct {
			Image string `json:"image"`
		}
		if json.Unmarshal(runtime, &verified) != nil || len(*fix) != 40 || verified.Image != "test-"+(*fix)[:9] {
			return fmt.Errorf("recheck requires independently verified deployed image for exact fix")
		}
		frozen, readErr := os.ReadFile(*recheckEvidence)
		if readErr != nil {
			return fmt.Errorf("original frozen evidence unavailable")
		}
		ok, err = repo.NewAbeeTodoThreadRepository(db).GrantDebugRecheck(ctx, repo.AbeeTodoDebugRecheck{
			Environment: in.Environment, AppID: in.AppID, ChatID: in.ChatID, Campaign: in.Campaign,
			RetryID: in.RetryID, RunID: in.RunID, Fix: in.Fix, Start: in.Start, End: in.End,
			SourceIDs: in.SourceIDs, EvidenceJSON: frozen,
			PendingItemIDs: pendingIDs,
		})
	} else if *partialRun != "" {
		var verified struct {
			Image string `json:"image"`
		}
		if json.Unmarshal(runtime, &verified) != nil || len(*fix) != 40 || verified.Image != "test-"+(*fix)[:9] {
			return fmt.Errorf("continuation requires independently verified deployed image for the exact fix")
		}
		var registered *repo.AbeeTodoResourceRetry
		registered, err = repo.NewAbeeTodoThreadRepository(db).RegisterDebugContinuation(ctx, repo.AbeeTodoDebugContinuation{AbeeTodoDebugRepair: in, PartialRunID: *partialRun, PartialEvidenceDigest: *partialDigest})
		ok = registered != nil
	} else {
		ok, err = repo.NewAbeeTodoThreadRepository(db).GrantDebugRepair(ctx, in)
	}
	if err != nil {
		return fmt.Errorf("grant not confirmed; inspect original IDs before retrying")
	}
	if err = e.Encode(map[string]any{"event": "grant_result", "at": time.Now(), "granted": ok, "no_reset": true, "no_task_write": true}); err != nil {
		return fmt.Errorf("inspect original IDs; audit result failed")
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("grant refused: scope changed, already granted, active claim, nonterminal source, or intent exists")
	}
	fmt.Printf("registered=true continuation=%t normal_resource_worker_pending=true original_run_unchanged=true no_task_write=true\n", *partialRun != "")
	return nil
}
