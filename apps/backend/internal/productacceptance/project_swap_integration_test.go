package productacceptance

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Keep the destination unchanged while replacing its project provenance after
// the batch-wide dependency read. The replacement must itself be protected.
func testProjectSwapDuringSampling(t *testing.T, db *gorm.DB, store *Store, run Run, fence int64, req string, observed time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var space string
	if err := db.Raw(`SELECT p.space_id FROM projects p JOIN requirements r ON r.project_id=p.id WHERE r.id=?`, req).Scan(&space).Error; err != nil {
		t.Fatal(err)
	}
	project := uuid.NewString()
	if err := db.Exec(`INSERT INTO projects(id,space_id) VALUES (?,?)`, project, space).Error; err != nil {
		t.Fatal(err)
	}
	writer := db.WithContext(ctx).Begin()
	defer writer.Rollback()
	if writer.Error != nil {
		t.Fatal(writer.Error)
	}
	if err := writer.Exec(`UPDATE requirements SET project_id=? WHERE id=?`, project, req).Error; err != nil {
		t.Fatal(err)
	}
	// Legacy fixture refreshes in the writer transaction. The workspace,
	// PD, grade and evidence are unchanged, so this is not a new eligible week.
	if _, err := NewStore(writer).RefreshRequirement(ctx, req, observed, SourceOptions{Schedule: "17:00"}); err != nil {
		t.Fatal(err)
	}
	var writerPID int
	if err := writer.Raw(`SELECT pg_backend_pid()`).Scan(&writerPID).Error; err != nil {
		t.Fatal(err)
	}
	gate := db.Begin()
	defer gate.Rollback()
	key := "project-swap/" + uuid.NewString()
	var gatePID int
	if err := gate.Raw(`SELECT pg_backend_pid()`).Scan(&gatePID).Error; err != nil {
		t.Fatal(err)
	}
	if err := gate.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?,0))`, key).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(fmt.Sprintf(`CREATE OR REPLACE FUNCTION acceptance_test_project_swap_pause() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.run_id='%s'::uuid THEN PERFORM pg_advisory_xact_lock(hashtextextended('%s',0)); END IF; RETURN NEW; END $$`, run.ID, key)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TRIGGER acceptance_test_project_swap_pause BEFORE INSERT ON product_acceptance_selections FOR EACH ROW EXECUTE FUNCTION acceptance_test_project_swap_pause()`).Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DROP TRIGGER IF EXISTS acceptance_test_project_swap_pause ON product_acceptance_selections`)
	sampled := make(chan error, 1)
	go func() { sampled <- store.SampleRun(ctx, run.ID, "boundary-worker", fence); close(sampled) }()
	defer func() { writer.Rollback(); gate.Rollback(); cancel(); <-sampled }()
	poll := time.NewTicker(5 * time.Millisecond)
	defer poll.Stop()
	var sampler int
	for sampler == 0 {
		if err := db.Raw(`SELECT pid FROM pg_stat_activity WHERE ?=ANY(pg_blocking_pids(pid)) LIMIT 1`, writerPID).Scan(&sampler).Error; err != nil {
			t.Fatal(err)
		}
		if sampler == 0 {
			select {
			case <-ctx.Done():
				t.Fatal("sampler did not wait for project writer")
			case <-poll.C:
			}
		}
	}
	if err := writer.Commit().Error; err != nil {
		t.Fatal(err)
	}
	for {
		var atGate bool
		if err := db.Raw(`SELECT ?=ANY(pg_blocking_pids(?))`, gatePID, sampler).Scan(&atGate).Error; err != nil {
			t.Fatal(err)
		}
		if atGate {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("sampler did not reach formal-write gate")
		case <-poll.C:
		}
	}
	type result struct {
		err       error
		committed bool
	}
	deleted := make(chan result, 1)
	deleterPID := make(chan int, 1)
	go func() {
		tx := db.WithContext(ctx).Begin()
		defer tx.Rollback()
		if tx.Error != nil {
			deleted <- result{err: tx.Error}
			close(deleted)
			return
		}
		var pid int
		if err := tx.Raw(`SELECT pg_backend_pid()`).Scan(&pid).Error; err != nil {
			deleted <- result{err: err}
			close(deleted)
			return
		}
		deleterPID <- pid
		err := tx.Exec(`UPDATE projects SET deleted_at=clock_timestamp() WHERE id=?`, project).Error
		var count int64
		if err == nil {
			err = tx.Table("product_acceptance_claims").Where("requirement_id=? AND state='committed'", req).Count(&count).Error
		}
		if err == nil {
			err = tx.Commit().Error
		}
		deleted <- result{err: err, committed: count == 1}
		close(deleted)
	}()
	defer func() { gate.Rollback(); cancel(); <-deleted }()
	var deleter int
	select {
	case deleter = <-deleterPID:
	case out := <-deleted:
		t.Fatal("project deletion did not start", out.err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	for {
		select {
		case out := <-deleted:
			if out.err != nil {
				t.Fatal(out.err)
			}
			gate.Rollback()
			if err := <-sampled; !errors.Is(err, ErrStaleCandidate) {
				t.Fatal("replacement project was unprotected during formal commit", err)
			}
			return
		default:
		}
		var blocked bool
		if err := db.Raw(`SELECT ?=ANY(pg_blocking_pids(?))`, sampler, deleter).Scan(&blocked).Error; err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("replacement-project writer never waited")
		case <-poll.C:
		}
	}
	gate.Rollback()
	if err := <-sampled; err != nil {
		t.Fatal(err)
	}
	out := <-deleted
	if out.err != nil || !out.committed {
		t.Fatal("replacement project changed before original sample committed", out.err, out.committed)
	}
}
