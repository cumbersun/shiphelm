package repo

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Run against a disposable PostgreSQL database after applying
// sql/migrations/add_lark_abee_group_todos.sql and
// add_lark_abee_group_todo_runs.sql and
// add_lark_abee_group_todo_run_links.sql and
// add_lark_abee_group_todo_precheck_block.sql and
// add_lark_abee_group_todo_prechecking.sql and
// add_lark_abee_group_todo_deleting.sql and
// add_lark_abee_group_todo_source_url.sql. Never point this at a shared DB.
func TestAbeeTodoRepositoryPostgresLifecycle(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal("open disposable PostgreSQL:", err)
	}
	ctx := context.Background()
	appID := "req6493-" + uuid.NewString()
	t.Cleanup(func() {
		if err := db.Exec(`DELETE FROM lark_abee_group_todos WHERE environment = 'test' AND app_id = ?`, appID).Error; err != nil {
			t.Error("remove own integration rows:", err)
		}
		if err := db.Exec(`DELETE FROM lark_abee_group_todo_sources WHERE environment = 'test' AND app_id = ?`, appID).Error; err != nil {
			t.Error("remove own source rows:", err)
		}
		if err := db.Exec(`DELETE FROM lark_abee_group_todo_runs WHERE environment = 'test' AND app_id = ?`, appID).Error; err != nil {
			t.Error("remove own review rows:", err)
		}
	})
	store := NewAbeeTodoRepository(db)
	now := time.Now().UTC()
	var reviewed struct {
		ID string `gorm:"column:id"`
	}
	if err := db.Raw(`INSERT INTO lark_abee_group_todo_runs (
    environment, app_id, chat_id, membership_generation, run_kind, debug_run_id,
    window_start, window_end, evidence_digest, contract_digest,
    review_digest, review_disposition, reviewed_at, submitted_at
) VALUES ('test', ?, 'oc_integration', 1, 'debug', 'req6493-db',
    ?, ?, repeat('a', 64), repeat('b', 64), repeat('c', 64), 'ready', ?, ?)
RETURNING id`, appID, now.Add(-3*time.Hour), now.Add(-2*time.Hour), now.Add(-2*time.Hour), now.Add(-2*time.Hour)).Scan(&reviewed).Error; err != nil || reviewed.ID == "" {
		t.Fatalf("seed reviewed run: id=%q err=%v", reviewed.ID, err)
	}
	attachReviewed := func(messageID string) {
		t.Helper()
		result := db.Exec(`UPDATE lark_abee_group_todos SET run_id = ?::uuid
WHERE environment = 'test' AND app_id = ? AND source_message_id = ? AND run_id IS NULL`, reviewed.ID, appID, messageID)
		if result.Error != nil || result.RowsAffected != 1 {
			t.Fatalf("attach reviewed run to %s: affected=%d err=%v", messageID, result.RowsAffected, result.Error)
		}
	}
	item := AbeeTodoItem{
		Environment: "test", AppID: appID, ChatID: "oc_integration",
		SourceMessageID: "om_1", SourceItemKey: "item-a", SourceVersion: "v1",
		MembershipGeneration: 1,
		RunKind:              "debug", DebugRunID: "req6493-db",
		Summary: "核对接口", AssigneeOpenID: "ou_owner",
		DueDate:      now.AddDate(0, 0, 1).Format(time.DateOnly),
		RecognizedAt: now.Add(-2 * time.Hour), CreateAfter: now.Add(-time.Hour),
	}
	deadline, _ := time.Parse(time.DateOnly, item.DueDate)
	deadline = deadline.Add(4 * time.Hour) // noon UTC+8
	item.DueAt = &deadline
	for i, want := range []bool{true, false} {
		created, err := store.Enqueue(ctx, item)
		if err != nil || created != want {
			t.Fatalf("enqueue %d created=%v want=%v err=%v", i, created, want, err)
		}
	}
	if unreviewed, err := store.ClaimDue(ctx, "test", appID, 2, 120, "req6493-db"); err != nil || len(unreviewed) != 0 {
		t.Fatalf("unreviewed item claimed=%+v err=%v", unreviewed, err)
	}
	attachReviewed(item.SourceMessageID)
	claimed, err := store.ClaimDue(ctx, "test", appID, 2, 120, "req6493-db")
	if err != nil || len(claimed) != 1 || claimed[0].RunID != reviewed.ID || claimed[0].Status != "PRECHECKING" || claimed[0].CreateToken == "" || claimed[0].Revision != 1 || claimed[0].MembershipGeneration != 1 || claimed[0].DueAt == nil || !claimed[0].DueAt.Equal(deadline) {
		t.Fatalf("claim=%+v err=%v", claimed, err)
	}
	if err := db.Exec("UPDATE lark_abee_group_todos SET due_at = ? WHERE id = ?::uuid", deadline.AddDate(0, 0, 1), claimed[0].ID).Error; err == nil || !strings.Contains(err.Error(), "lark_abee_group_todos_due_at_day_check") {
		t.Fatalf("database accepted clock on another local day: %v", err)
	}
	if _, ok, err := store.PromotePrecheckedClaim(ctx, claimed[0], 120, "javascript:alert(1)"); err == nil || ok {
		t.Fatalf("invalid source URL crossed create boundary: ok=%v err=%v", ok, err)
	}
	promoted, ok, err := store.PromotePrecheckedClaim(ctx, claimed[0], 120, "https://applink.feishu.cn/client/chat/open?openChatId=oc_integration&message_position=1")
	if err != nil || !ok || promoted.Status != "CREATING" || promoted.Revision != 2 || promoted.SourceURL == "" {
		t.Fatalf("promote prechecked claim=%+v ok=%v err=%v", promoted, ok, err)
	}
	claimed[0] = promoted
	if repeat, err := store.ClaimDue(ctx, "test", appID, 2, 120, "req6493-db"); err != nil || len(repeat) != 0 {
		t.Fatalf("reclaimed inflight create=%+v err=%v", repeat, err)
	}
	id := claimed[0].ID
	if ok, err := store.UpdateLifecycle(ctx, id, "test", appID, promoted.Revision, AbeeTodoLifecycleUpdate{Status: "CANCEL_PENDING", RequestCancel: true}); err != nil || !ok {
		t.Fatalf("cancel inflight=%v err=%v", ok, err)
	}
	if ok, err := store.UpdateLifecycle(ctx, id, "test", appID, promoted.Revision, AbeeTodoLifecycleUpdate{Status: "CREATED", TaskGUID: "guid-late"}); err != nil || ok {
		t.Fatalf("stale create overwrote cancel: updated=%v err=%v", ok, err)
	}
	current, found, err := store.Load(ctx, id, "test", appID)
	if err != nil || !found || current.Status != "CANCEL_PENDING" || current.CancelledAt == nil || current.SourceURL != promoted.SourceURL {
		t.Fatalf("cancel state=%+v found=%v err=%v", current, found, err)
	}
	if ok, err := store.UpdateLifecycle(ctx, id, "test", appID, current.Revision, AbeeTodoLifecycleUpdate{Status: "CANCEL_PENDING", TaskGUID: "guid-late", RequestCancel: true}); err != nil || !ok {
		t.Fatalf("late GUID=%v err=%v", ok, err)
	}
	current, _, err = store.Load(ctx, id, "test", appID)
	if err != nil || current.TaskGUID != "guid-late" {
		t.Fatalf("late GUID state=%+v err=%v", current, err)
	}
	deletes, err := store.ClaimPendingDeletes(ctx, "test", appID, 2, 120)
	if err != nil || len(deletes) != 1 || deletes[0].ID != id || deletes[0].Status != "DELETING" {
		t.Fatalf("delete claim=%+v err=%v", deletes, err)
	}
	if repeated, err := store.ClaimPendingDeletes(ctx, "test", appID, 2, 120); err != nil || len(repeated) != 0 {
		t.Fatalf("duplicate delete claim=%+v err=%v", repeated, err)
	}
	if ok, err := store.FinishClaimedDelete(ctx, deletes[0], true); err != nil || !ok {
		t.Fatalf("delete confirmation=%v err=%v", ok, err)
	}
	current, _, err = store.Load(ctx, id, "test", appID)
	if err != nil || current.Status != "CANCELLED" || current.DeletedAt == nil {
		t.Fatalf("deleted state=%+v err=%v", current, err)
	}
	if ok, err := store.FinishClaimedDelete(ctx, deletes[0], false); err != nil || ok {
		t.Fatalf("stale delete changed confirmed result: ok=%v err=%v", ok, err)
	}

	item.SourceMessageID = "om_2"
	if _, err := store.Enqueue(ctx, item); err != nil {
		t.Fatal(err)
	}
	var deferred struct {
		ID string `gorm:"column:id"`
	}
	if err := db.Raw(`INSERT INTO lark_abee_group_todo_runs (
    environment, app_id, chat_id, membership_generation, run_kind, debug_run_id,
    window_start, window_end, evidence_digest, contract_digest,
    review_digest, review_disposition, reviewed_at
) VALUES ('test', ?, 'oc_integration', 1, 'debug', 'req6493-db',
    ?, ?, repeat('d', 64), repeat('b', 64), repeat('e', 64), 'deferred', ?)
RETURNING id`, appID, now.Add(-3*time.Hour), now.Add(-2*time.Hour), now.Add(-2*time.Hour)).Scan(&deferred).Error; err != nil || deferred.ID == "" {
		t.Fatalf("seed deferred run: id=%q err=%v", deferred.ID, err)
	}
	if err := db.Exec(`UPDATE lark_abee_group_todos SET run_id = ?::uuid
WHERE environment = 'test' AND app_id = ? AND source_message_id = 'om_2'`, deferred.ID, appID).Error; err != nil {
		t.Fatal(err)
	}
	if unreviewed, err := store.ClaimDue(ctx, "test", appID, 2, 120, "req6493-db"); err != nil || len(unreviewed) != 0 {
		t.Fatalf("deferred review claimed=%+v err=%v", unreviewed, err)
	}
	if err := db.Exec(`UPDATE lark_abee_group_todos SET run_id = ?::uuid
WHERE environment = 'test' AND app_id = ? AND source_message_id = 'om_2'`, reviewed.ID, appID).Error; err != nil {
		t.Fatal(err)
	}
	second, err := store.ClaimDue(ctx, "test", appID, 2, 120, "req6493-db")
	if err != nil || len(second) != 1 {
		t.Fatalf("second claim=%+v err=%v", second, err)
	}
	second[0], _, err = store.PromotePrecheckedClaim(ctx, second[0], 120, "https://applink.feishu.cn/client/chat/open?openChatId=oc_integration&message_position=2")
	if err != nil || second[0].Status != "CREATING" {
		t.Fatalf("second promotion=%+v err=%v", second, err)
	}
	if err := db.Exec(`UPDATE lark_abee_group_todos SET locked_until = now() - interval '1 second' WHERE id = ?::uuid`, second[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	count, err := store.MarkExpiredCreatesUnknown(ctx, "test", appID)
	if err != nil || count != 1 {
		t.Fatalf("expire count=%d err=%v", count, err)
	}
	if repeat, err := store.ClaimDue(ctx, "test", appID, 2, 120, "req6493-db"); err != nil || len(repeat) != 0 {
		t.Fatalf("unknown create was retried=%+v err=%v", repeat, err)
	}
	item.SourceMessageID = "om_precheck"
	if _, err := store.Enqueue(ctx, item); err != nil {
		t.Fatal(err)
	}
	attachReviewed(item.SourceMessageID)
	precheck, err := store.ClaimDue(ctx, "test", appID, 1, 120, "req6493-db")
	if err != nil || len(precheck) != 1 || precheck[0].Status != "PRECHECKING" {
		t.Fatalf("precheck claim=%+v err=%v", precheck, err)
	}
	if ok, err := store.BlockUnsentClaim(ctx, precheck[0], "EVIDENCE_CHANGED"); err != nil || !ok {
		t.Fatalf("block unsent claim=%v err=%v", ok, err)
	}
	blocked, found, err := store.Load(ctx, precheck[0].ID, "test", appID)
	if err != nil || !found || blocked.Status != "PRECHECK_BLOCKED" || blocked.LockedUntil != nil ||
		blocked.LastErrorCode != "EVIDENCE_CHANGED" {
		t.Fatalf("blocked state=%+v found=%v err=%v", blocked, found, err)
	}
	if again, err := store.BlockUnsentClaim(ctx, precheck[0], "EVIDENCE_CHANGED"); err != nil || again {
		t.Fatalf("stale block=%v err=%v", again, err)
	}
	if repeat, err := store.ClaimDue(ctx, "test", appID, 2, 120, "req6493-db"); err != nil || len(repeat) != 0 {
		t.Fatalf("blocked precheck retried=%+v err=%v", repeat, err)
	}
	cancelled, err := store.CancelSource(ctx, "test", appID, item.ChatID, item.SourceMessageID)
	if err != nil || len(cancelled) != 1 || cancelled[0].Status != "CANCELLED" {
		t.Fatalf("recall blocked source=%+v err=%v", cancelled, err)
	}
	item.SourceMessageID = "om_precheck_crash"
	if _, err := store.Enqueue(ctx, item); err != nil {
		t.Fatal(err)
	}
	attachReviewed(item.SourceMessageID)
	crashed, err := store.ClaimDue(ctx, "test", appID, 1, 120, "req6493-db")
	if err != nil || len(crashed) != 1 || crashed[0].Status != "PRECHECKING" {
		t.Fatalf("crashed precheck claim=%+v err=%v", crashed, err)
	}
	if err := db.Exec(`UPDATE lark_abee_group_todos SET locked_until = now() - interval '1 second' WHERE id = ?::uuid`, crashed[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	if count, err := store.MarkExpiredCreatesUnknown(ctx, "test", appID); err != nil || count != 0 {
		t.Fatalf("unsent precheck became unknown: count=%d err=%v", count, err)
	}
	if count, err := store.ReleaseExpiredPrechecks(ctx, "test", appID); err != nil || count != 1 {
		t.Fatalf("expired precheck was not released: count=%d err=%v", count, err)
	}
	reclaimed, err := store.ClaimDue(ctx, "test", appID, 1, 120, "req6493-db")
	if err != nil || len(reclaimed) != 1 || reclaimed[0].ID != crashed[0].ID || reclaimed[0].CreateToken != crashed[0].CreateToken {
		t.Fatalf("safe precheck retry=%+v err=%v", reclaimed, err)
	}
	if _, err := store.CancelSource(ctx, "test", appID, item.ChatID, item.SourceMessageID); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := store.PromotePrecheckedClaim(ctx, reclaimed[0], 120, "https://applink.feishu.cn/client/chat/open?openChatId=oc_integration&message_position=3"); err != nil || ok {
		t.Fatalf("recall race promoted a remote call: ok=%v err=%v", ok, err)
	}

	item.SourceMessageID = "om_3"
	if _, err := store.Enqueue(ctx, item); err != nil {
		t.Fatal(err)
	}
	attachReviewed(item.SourceMessageID)
	var wait sync.WaitGroup
	results := make(chan []AbeeTodoItem, 2)
	errors := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			claimed, claimErr := store.ClaimDue(ctx, "test", appID, 1, 120, "req6493-db")
			results <- claimed
			errors <- claimErr
		}()
	}
	wait.Wait()
	close(results)
	close(errors)
	for claimErr := range errors {
		if claimErr != nil {
			t.Fatal("concurrent claim:", claimErr)
		}
	}
	var third []AbeeTodoItem
	for claimed := range results {
		third = append(third, claimed...)
	}
	if len(third) != 1 || third[0].SourceMessageID != "om_3" {
		t.Fatalf("two workers must claim one source once: %+v", third)
	}
	third[0], _, err = store.PromotePrecheckedClaim(ctx, third[0], 120, "https://applink.feishu.cn/client/chat/open?openChatId=oc_integration&message_position=4")
	if err != nil || third[0].Status != "CREATING" {
		t.Fatalf("third promotion=%+v err=%v", third, err)
	}
	if ok, err := store.UpdateLifecycle(ctx, third[0].ID, "test", appID, third[0].Revision,
		AbeeTodoLifecycleUpdate{Status: "CREATED", TaskGUID: "guid-completed"}); err != nil || !ok {
		t.Fatalf("create result=%v err=%v", ok, err)
	}
	current, _, err = store.Load(ctx, third[0].ID, "test", appID)
	if err != nil {
		t.Fatal(err)
	}
	completedAt := now.Add(-time.Minute)
	if ok, err := store.UpdateLifecycle(ctx, third[0].ID, "test", appID, current.Revision,
		AbeeTodoLifecycleUpdate{Status: "COMPLETED", TaskGUID: current.TaskGUID, CompletedAt: &completedAt}); err != nil || !ok {
		t.Fatalf("completion=%v err=%v", ok, err)
	}
	current, _, err = store.Load(ctx, third[0].ID, "test", appID)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := store.UpdateLifecycle(ctx, third[0].ID, "test", appID, current.Revision,
		AbeeTodoLifecycleUpdate{Status: "CANCEL_PENDING", TaskGUID: current.TaskGUID, RequestCancel: true}); err != nil || !ok {
		t.Fatalf("cancel after completion=%v err=%v", ok, err)
	}
	current, _, err = store.Load(ctx, third[0].ID, "test", appID)
	if err != nil || current.Status != "CANCEL_PENDING" || current.CompletedAt == nil || !current.CompletedAt.Equal(completedAt) {
		t.Fatalf("cancel erased completion history: %+v err=%v", current, err)
	}
	deletes, err = store.ClaimPendingDeletes(ctx, "test", appID, 1, 120)
	if err != nil || len(deletes) != 1 || deletes[0].ID != third[0].ID {
		t.Fatalf("completed-then-recalled delete claim=%+v err=%v", deletes, err)
	}
	if ok, err := store.FinishClaimedDelete(ctx, deletes[0], false); err != nil || !ok {
		t.Fatalf("uncertain delete result=%v err=%v", ok, err)
	}
	current, _, err = store.Load(ctx, third[0].ID, "test", appID)
	if err != nil || current.Status != "DELETE_UNKNOWN" || current.DeletedAt != nil || current.CompletedAt == nil {
		t.Fatalf("unknown delete lost history or claimed success: %+v err=%v", current, err)
	}
	if repeated, err := store.ClaimPendingDeletes(ctx, "test", appID, 1, 120); err != nil || len(repeated) != 0 {
		t.Fatalf("unknown delete retried=%+v err=%v", repeated, err)
	}
	if recalled, err := store.CancelSource(ctx, "test", appID, item.ChatID, "om_3"); err != nil || len(recalled) != 0 {
		t.Fatalf("repeat recall reset unknown delete: items=%+v err=%v", recalled, err)
	}
	item.SourceMessageID = "om_delete_crash"
	if _, err := store.Enqueue(ctx, item); err != nil {
		t.Fatal(err)
	}
	attachReviewed(item.SourceMessageID)
	deleteCrash, err := store.ClaimDue(ctx, "test", appID, 1, 120, "req6493-db")
	if err != nil || len(deleteCrash) != 1 {
		t.Fatalf("delete crash setup claim=%+v err=%v", deleteCrash, err)
	}
	deleteCrash[0], _, err = store.PromotePrecheckedClaim(ctx, deleteCrash[0], 120, "https://applink.feishu.cn/client/chat/open?openChatId=oc_integration&message_position=5")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := store.UpdateLifecycle(ctx, deleteCrash[0].ID, "test", appID, deleteCrash[0].Revision,
		AbeeTodoLifecycleUpdate{Status: "CREATED", TaskGUID: "guid-delete-crash"}); err != nil || !ok {
		t.Fatalf("delete crash setup created=%v err=%v", ok, err)
	}
	if recalled, err := store.CancelSource(ctx, "test", appID, item.ChatID, item.SourceMessageID); err != nil || len(recalled) != 1 {
		t.Fatalf("delete crash setup recall=%+v err=%v", recalled, err)
	}
	deletes, err = store.ClaimPendingDeletes(ctx, "test", appID, 1, 120)
	if err != nil || len(deletes) != 1 || deletes[0].ID != deleteCrash[0].ID {
		t.Fatalf("delete crash claim=%+v err=%v", deletes, err)
	}
	if err := db.Exec(`UPDATE lark_abee_group_todos SET locked_until = now() - interval '1 second' WHERE id = ?::uuid`, deletes[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	if count, err := store.MarkExpiredDeletesUnknown(ctx, "test", appID); err != nil || count != 1 {
		t.Fatalf("expired delete result count=%d err=%v", count, err)
	}
	if ok, err := store.FinishClaimedDelete(ctx, deletes[0], true); err != nil || ok {
		t.Fatalf("late delete confirmation overwrote unknown: ok=%v err=%v", ok, err)
	}
	if after, found, err := store.Load(ctx, deletes[0].ID, "test", appID); err != nil || !found || after.Status != "DELETE_UNKNOWN" || after.DeletedAt != nil {
		t.Fatalf("expired delete falsely confirmed: item=%+v found=%v err=%v", after, found, err)
	}

	item.SourceMessageID = "om_recalled_first"
	if affected, err := store.CancelSource(ctx, "test", appID, item.ChatID, item.SourceMessageID); err != nil || len(affected) != 0 {
		t.Fatalf("recall before recognition=%+v err=%v", affected, err)
	}
	if created, err := store.Enqueue(ctx, item); err != nil || created {
		t.Fatalf("late recognition queued recalled source=%v err=%v", created, err)
	}
	item.SourceMessageID = "om_recalled_queued"
	if created, err := store.Enqueue(ctx, item); err != nil || !created {
		t.Fatalf("enqueue before recall=%v err=%v", created, err)
	}
	attachReviewed(item.SourceMessageID)
	affected, err := store.CancelSource(ctx, "test", appID, item.ChatID, item.SourceMessageID)
	if err != nil || len(affected) != 1 || affected[0].Status != "CANCELLED" {
		t.Fatalf("recall queued result=%+v err=%v", affected, err)
	}
	if claimed, err := store.ClaimDue(ctx, "test", appID, 10, 120, "req6493-db"); err != nil || len(claimed) != 0 {
		t.Fatalf("recalled source claimed=%+v err=%v", claimed, err)
	}

	item.SourceMessageID = "om_recall_race"
	start := make(chan struct{})
	raceErrors := make(chan error, 2)
	wait.Add(2)
	go func() {
		defer wait.Done()
		<-start
		_, enqueueErr := store.Enqueue(ctx, item)
		raceErrors <- enqueueErr
	}()
	go func() {
		defer wait.Done()
		<-start
		_, cancelErr := store.CancelSource(ctx, "test", appID, item.ChatID, item.SourceMessageID)
		raceErrors <- cancelErr
	}()
	close(start)
	wait.Wait()
	for i := 0; i < 2; i++ {
		if operationErr := <-raceErrors; operationErr != nil {
			t.Fatal("concurrent recall/recognition:", operationErr)
		}
	}
	if created, err := store.Enqueue(ctx, item); err != nil || created {
		t.Fatalf("recalled race source accepted later recognition=%v err=%v", created, err)
	}
	if claimed, err := store.ClaimDue(ctx, "test", appID, 10, 120, "req6493-db"); err != nil || len(claimed) != 0 {
		t.Fatalf("race left a claimable TODO=%+v err=%v", claimed, err)
	}
	// Reproduce a row visible only after the recall statement's SQL snapshot.
	if err := db.Exec(`UPDATE lark_abee_group_todos SET status = 'PENDING', cancelled_at = NULL WHERE id = ?::uuid`, affected[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	if claimed, err := store.ClaimDue(ctx, "test", appID, 10, 120, "req6493-db"); err != nil || len(claimed) != 0 {
		t.Fatalf("recalled source bypassed claim fence=%+v err=%v", claimed, err)
	}
	recovered, err := store.ReconcileRecalledSources(ctx, "test", appID)
	if err != nil || len(recovered) == 0 {
		t.Fatalf("recalled source not recovered=%+v err=%v", recovered, err)
	}
	current, _, err = store.Load(ctx, affected[0].ID, "test", appID)
	if err != nil || current.Status != "CANCELLED" || current.CancelledAt == nil {
		t.Fatalf("recovered cancellation=%+v err=%v", current, err)
	}
}

func TestAbeeTodoRepositoryPostgresDefinitiveScopeDenial(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	appID := "req6493-denial-" + uuid.NewString()
	t.Cleanup(func() { db.Exec("DELETE FROM lark_abee_group_todos WHERE app_id = ?", appID) })
	for _, state := range []string{"CREATING", "CANCEL_PENDING"} {
		id, token := uuid.NewString(), uuid.NewString()
		err := db.Exec(`INSERT INTO lark_abee_group_todos (id,environment,app_id,chat_id,source_message_id,source_item_key,source_version,membership_generation,run_kind,debug_run_id,summary,assignee_open_id,due_date,recognized_at,create_after,create_token,status,revision,attempt_count,locked_until)
VALUES (?::uuid,'test',?,'oc_one',?,'one','v1',1,'debug','req6493-denial','核对','ou_one',current_date,now(),now(),?::uuid,?, ?,1,CASE WHEN ? = 'CREATING' THEN now()+interval '2 minutes' ELSE NULL END)`, id, appID, "om_"+id, token, state, map[string]int{"CREATING": 2, "CANCEL_PENDING": 3}[state], state).Error
		if err != nil {
			t.Fatal(err)
		}
		item := AbeeTodoItem{ID: id, Environment: "test", AppID: appID, CreateToken: token, Status: "CREATING", Revision: 2, AttemptCount: 1}
		store := NewAbeeTodoRepository(db)
		wrong := item
		wrong.CreateToken = uuid.NewString()
		if ok, err := store.RejectDeniedCreate(context.Background(), wrong); err != nil || ok {
			t.Fatalf("wrong attempt accepted %v %v", ok, err)
		}
		if ok, err := store.RejectDeniedCreate(context.Background(), item); err != nil || !ok {
			t.Fatalf("rejection not persisted %s %v %v", state, ok, err)
		}
		got, found, err := store.Load(context.Background(), id, "test", appID)
		want := map[string]string{"CREATING": "PRECHECK_BLOCKED", "CANCEL_PENDING": "CANCELLED"}[state]
		if err != nil || !found || got.Status != want || got.TaskGUID != "" || got.LastErrorCode != "LARK_TASK_PERMISSION_DENIED" || state == "CANCEL_PENDING" && got.CancelledAt == nil {
			t.Fatalf("rejection state %+v err=%v", got, err)
		}
		if ok, err := store.RejectDeniedCreate(context.Background(), item); err != nil || ok {
			t.Fatalf("stale rejection replay accepted %v %v", ok, err)
		}
	}
}
