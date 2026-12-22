package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type ResumeRunInput struct {
	RunID, Owner   string
	FencingToken   int64
	Now            func() time.Time
	RequirementURL func(FrozenFacts) (string, error)
}
type RunProgress struct {
	State           string
	Created, Failed int
}

// EstablishPreparedRun is the scheduler's creation boundary. Batch identity,
// candidate reservations and the resolved personnel mapping become durable in
// one commit, before random decisions or public task creation. An existing row
// is returned unchanged; recovery acquires its own lease separately.
func (s *Store) EstablishPreparedRun(ctx context.Context, input EstablishRunInput, owner string, ttl time.Duration, beforeCommit func() error) (Run, bool, error) {
	var run Run
	created := false
	err := s.Transaction(ctx, func(tx *Store) error {
		var err error
		run, created, err = tx.EstablishRun(ctx, input)
		if err != nil || !created {
			return err
		}
		run, err = tx.AcquireRunLease(ctx, run.ID, owner, ttl)
		if err != nil {
			return err
		}
		if _, err = tx.FreezeRun(ctx, run.ID, owner, run.FencingToken); err != nil {
			return err
		}
		if _, err = tx.SnapshotRunRoster(ctx, run.ID, owner, run.FencingToken); err != nil {
			return err
		}
		run, err = tx.RequireRunFence(ctx, run.ID, owner, run.FencingToken)
		if err == nil && beforeCommit != nil {
			err = beforeCommit()
		}
		return err
	})
	if err != nil {
		return Run{}, false, err
	}
	return run, created, nil
}

// ResumeRun advances only an already established, leased batch. It deliberately
// has no live-config or Enabled input: disabling scheduling cannot strand an
// existing batch. Callbacks only build links or enqueue into the supplied DB
// transaction; notification delivery is a separate worker.
func (s *Store) ResumeRun(ctx context.Context, input ResumeRunInput, enqueue EventWriter) (RunProgress, error) {
	out := RunProgress{}
	if input.Now == nil || input.RequirementURL == nil || enqueue == nil {
		return out, ErrInvalidInput
	}
	var run Run
	if err := s.Transaction(ctx, func(tx *Store) error {
		var err error
		run, err = tx.RequireRunFence(ctx, input.RunID, input.Owner, input.FencingToken)
		return err
	}); err != nil {
		return out, err
	}
	out.State = run.State
	if run.State == "completed" {
		return out, nil
	}
	if run.State == "snapshotting" {
		if _, err := s.FreezeRun(ctx, input.RunID, input.Owner, input.FencingToken); err != nil {
			return out, err
		}
		if _, err := s.SnapshotRunRoster(ctx, input.RunID, input.Owner, input.FencingToken); err != nil {
			return out, err
		}
		if err := s.SampleRun(ctx, input.RunID, input.Owner, input.FencingToken); err != nil {
			return out, err
		}
	}
	if err := s.runState(ctx, input, "generating"); err != nil {
		return out, err
	}
	out.State = "generating"
	var selections []SelectionRecord
	if err := s.db.WithContext(ctx).Where("run_id=? AND mode<>'not_selected' AND mission_id IS NULL", input.RunID).Order("requirement_id, CASE WHEN role='owner' THEN 0 ELSE 1 END").Find(&selections).Error; err != nil {
		return out, err
	}
	var failures []error
	for _, selection := range selections {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		assignment, err := s.AssignSelection(ctx, selection.ID, ReviewerRoster{}, input.Owner, input.FencingToken, input.Now().UTC())
		if err == nil && assignment.Skipped {
			continue
		}
		if err == nil {
			var facts FrozenFacts
			err = json.Unmarshal(selection.FrozenFacts, &facts)
			if err == nil {
				var link string
				link, err = input.RequirementURL(facts)
				if err == nil {
					_, err = s.CreateReview(ctx, CreateReviewInput{SelectionID: selection.ID, RunOwner: input.Owner, FencingToken: input.FencingToken, RequirementURL: link, CreatedAt: input.Now().UTC()}, enqueue)
				}
			}
		}
		if err != nil {
			if errors.Is(err, ErrLeaseLost) {
				return out, err
			}
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			diagnostic, _ := json.Marshal(map[string]string{"stage": "generation", "message": err.Error()})
			if saveErr := s.Transaction(ctx, func(tx *Store) error {
				if _, e := tx.RequireRunFence(ctx, input.RunID, input.Owner, input.FencingToken); e != nil {
					return e
				}
				return tx.db.WithContext(ctx).Exec(`UPDATE product_acceptance_selections SET state='error',diagnostic=?::jsonb,updated_at=clock_timestamp() WHERE id=? AND mission_id IS NULL`, string(diagnostic), selection.ID).Error
			}); saveErr != nil {
				return out, errors.Join(err, saveErr)
			}
			failures = append(failures, fmt.Errorf("selection %s: %w", selection.ID, err))
			out.Failed++
			continue
		}
		out.Created++
	}
	out.State = "completed"
	if out.Failed > 0 {
		out.State = "completed_with_errors"
	}
	if err := s.runState(ctx, input, out.State); err != nil {
		return out, errors.Join(errors.Join(failures...), err)
	}
	return out, errors.Join(failures...)
}
func (s *Store) runState(ctx context.Context, input ResumeRunInput, state string) error {
	return s.Transaction(ctx, func(tx *Store) error {
		run, err := tx.RequireRunFence(ctx, input.RunID, input.Owner, input.FencingToken)
		if err != nil {
			return err
		}
		if run.State == "snapshotting" || run.State == "completed" {
			return ErrInvalidState
		}
		return tx.db.WithContext(ctx).Exec(`UPDATE product_acceptance_runs SET state=?,updated_at=clock_timestamp() WHERE id=?`, state, input.RunID).Error
	})
}
