package reconcile

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"gateai_aicp/apps/event-consumer/internal/config"
	"gateai_aicp/apps/event-consumer/internal/contract"
	"gateai_aicp/apps/event-consumer/internal/model"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	permissionReconcileLease = 10 * time.Minute
	permissionReconcilePoll  = 30 * time.Second
)

// RecordProcessor is implemented by consumer.Consumer. Reconcile intentionally
// uses the normal payload pipeline so its events cannot drift from realtime.
type RecordProcessor interface {
	ProcessRecord(ctx context.Context, resourceName string, record map[string]any, operation string, lane string) error
}

type permissionStore interface {
	Claim(ctx context.Context, env, generation, owner string, now time.Time, lease time.Duration) (model.PermissionReconcileJob, bool, error)
	ListGroups(ctx context.Context, cursor string, limit int) ([]map[string]any, error)
	ListUserIDs(ctx context.Context, cursor string, limit int) ([]string, error)
	AdvanceGroups(ctx context.Context, env, generation, owner, cursor string, count int, now time.Time, lease time.Duration) error
	AdvanceUsers(ctx context.Context, env, generation, owner, cursor string, count int, now time.Time, lease time.Duration) error
	Complete(ctx context.Context, env, generation, owner string, now time.Time) error
	Fail(ctx context.Context, env, generation, owner string, cause error, now time.Time) error
}

// PermissionRunner coordinates the generation-keyed full snapshot job.
type PermissionRunner struct {
	store        permissionStore
	processor    RecordProcessor
	env          string
	generation   string
	batchSize    int
	owner        string
	lease        time.Duration
	pollInterval time.Duration
	now          func() time.Time
}

// NewPermissionRunner creates a reconciler using the shared event-consumer DB.
func NewPermissionRunner(db *gorm.DB, processor RecordProcessor, cfg config.Config) *PermissionRunner {
	return &PermissionRunner{
		store:        &gormPermissionStore{db: db},
		processor:    processor,
		env:          cfg.Worker.Env,
		generation:   strings.TrimSpace(cfg.PermissionReconcile.Generation),
		batchSize:    cfg.PermissionReconcile.BatchSize,
		owner:        uuid.NewString(),
		lease:        permissionReconcileLease,
		pollInterval: permissionReconcilePoll,
		now:          time.Now,
	}
}

// Run retries resumable failures while the process is alive. It returns after
// this generation is completed or the process context is cancelled.
func (r *PermissionRunner) Run(ctx context.Context) {
	log.Printf("permission reconcile enabled (env=%s, generation=%s, batchSize=%d)", r.env, r.generation, r.batchSize)
	for {
		done, err := r.runOnce(ctx)
		if err != nil {
			log.Printf("permission reconcile failed (env=%s, generation=%s): %v", r.env, r.generation, err)
		}
		if done {
			log.Printf("permission reconcile completed or already applied (env=%s, generation=%s)", r.env, r.generation)
			return
		}
		timer := time.NewTimer(r.pollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (r *PermissionRunner) runOnce(ctx context.Context) (bool, error) {
	now := r.now()
	job, acquired, err := r.store.Claim(ctx, r.env, r.generation, r.owner, now, r.lease)
	if err != nil {
		return false, fmt.Errorf("claim job: %w", err)
	}
	if !acquired {
		return job.Status == string(contract.PermissionReconcileCompleted), nil
	}
	if err := r.execute(ctx, job); err != nil {
		if failErr := r.store.Fail(ctx, r.env, r.generation, r.owner, err, r.now()); failErr != nil {
			return false, fmt.Errorf("%v; persist failure: %w", err, failErr)
		}
		return false, err
	}
	return true, nil
}

func (r *PermissionRunner) execute(ctx context.Context, job model.PermissionReconcileJob) error {
	groupCursor := job.GroupCursor
	for {
		groups, err := r.store.ListGroups(ctx, groupCursor, r.batchSize)
		if err != nil {
			return fmt.Errorf("list user groups: %w", err)
		}
		if len(groups) == 0 {
			break
		}
		for _, group := range groups {
			groupID := recordID(group["id"])
			if groupID == "" {
				return fmt.Errorf("user group record has empty id")
			}
			if err := r.processor.ProcessRecord(ctx, "userGroupPermission", group, "changed", string(contract.PermissionBackfillLane)); err != nil {
				return fmt.Errorf("reconcile user group %s: %w", groupID, err)
			}
			groupCursor = groupID
		}
		if err := r.store.AdvanceGroups(ctx, r.env, r.generation, r.owner, groupCursor, len(groups), r.now(), r.lease); err != nil {
			return fmt.Errorf("advance user group cursor: %w", err)
		}
	}

	userCursor := job.UserCursor
	for {
		userIDs, err := r.store.ListUserIDs(ctx, userCursor, r.batchSize)
		if err != nil {
			return fmt.Errorf("list users: %w", err)
		}
		if len(userIDs) == 0 {
			break
		}
		items := make([]map[string]string, 0, len(userIDs))
		for _, userID := range userIDs {
			items = append(items, map[string]string{"userId": userID})
		}
		startedAt := r.now()
		if job.StartedAt != nil {
			startedAt = *job.StartedAt
		}
		record := map[string]any{
			"id":         stableUserBatchID(r.env, r.generation, userIDs),
			"items":      items,
			"updated_at": startedAt,
		}
		if err := r.processor.ProcessRecord(ctx, "userRolePermission", record, "changed", string(contract.PermissionBackfillLane)); err != nil {
			return fmt.Errorf("reconcile user roles through %s: %w", userIDs[len(userIDs)-1], err)
		}
		userCursor = userIDs[len(userIDs)-1]
		if err := r.store.AdvanceUsers(ctx, r.env, r.generation, r.owner, userCursor, len(userIDs), r.now(), r.lease); err != nil {
			return fmt.Errorf("advance user cursor: %w", err)
		}
	}

	if err := r.store.Complete(ctx, r.env, r.generation, r.owner, r.now()); err != nil {
		return fmt.Errorf("complete permission reconcile: %w", err)
	}
	return nil
}

func stableUserBatchID(env, generation string, userIDs []string) string {
	parts := make([]string, 0, len(userIDs)+2)
	parts = append(parts, env, generation)
	parts = append(parts, userIDs...)
	key := strings.Join(parts, "\x00")
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(key)).String()
}

func recordID(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case []byte:
		return strings.TrimSpace(string(typed))
	case fmt.Stringer:
		return strings.TrimSpace(typed.String())
	default:
		return ""
	}
}

type gormPermissionStore struct {
	db *gorm.DB
}

func (s *gormPermissionStore) Claim(
	ctx context.Context,
	env, generation, owner string,
	now time.Time,
	lease time.Duration,
) (model.PermissionReconcileJob, bool, error) {
	pending := model.PermissionReconcileJob{
		Env: env, Generation: generation, Status: string(contract.PermissionReconcilePending), UpdatedAt: now,
	}
	if err := s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&pending).Error; err != nil {
		return model.PermissionReconcileJob{}, false, err
	}

	result := s.db.WithContext(ctx).Model(&model.PermissionReconcileJob{}).
		Where("env = ? AND generation = ?", env, generation).
		Where(`status IN ? OR (status = ? AND (lease_until IS NULL OR lease_until < ?))`,
			[]string{string(contract.PermissionReconcilePending), string(contract.PermissionReconcileFailed)},
			string(contract.PermissionReconcileRunning), now).
		Updates(map[string]any{
			"status":       string(contract.PermissionReconcileRunning),
			"lease_owner":  owner,
			"lease_until":  now.Add(lease),
			"last_error":   "",
			"started_at":   gorm.Expr("COALESCE(started_at, ?)", now),
			"completed_at": nil,
			"updated_at":   now,
		})
	if result.Error != nil {
		return model.PermissionReconcileJob{}, false, result.Error
	}

	var job model.PermissionReconcileJob
	if err := s.db.WithContext(ctx).Where("env = ? AND generation = ?", env, generation).Take(&job).Error; err != nil {
		return model.PermissionReconcileJob{}, false, err
	}
	return job, result.RowsAffected == 1 && job.LeaseOwner == owner, nil
}

func (s *gormPermissionStore) ListGroups(ctx context.Context, cursor string, limit int) ([]map[string]any, error) {
	query := s.db.WithContext(ctx).Table("user_groups").Select("*")
	if cursor != "" {
		query = query.Where("id > ?", cursor)
	}
	var records []map[string]any
	err := query.Order("id ASC").Limit(limit).Find(&records).Error
	return records, err
}

func (s *gormPermissionStore) ListUserIDs(ctx context.Context, cursor string, limit int) ([]string, error) {
	query := s.db.WithContext(ctx).Table("users").Where("deleted_at IS NULL")
	if cursor != "" {
		query = query.Where("id > ?", cursor)
	}
	var userIDs []string
	err := query.Order("id ASC").Limit(limit).Pluck("id", &userIDs).Error
	return userIDs, err
}

func (s *gormPermissionStore) AdvanceGroups(
	ctx context.Context,
	env, generation, owner, cursor string,
	count int,
	now time.Time,
	lease time.Duration,
) error {
	return s.advance(ctx, env, generation, owner, map[string]any{
		"group_cursor":     cursor,
		"groups_processed": gorm.Expr("groups_processed + ?", count),
		"lease_until":      now.Add(lease),
		"updated_at":       now,
	})
}

func (s *gormPermissionStore) AdvanceUsers(
	ctx context.Context,
	env, generation, owner, cursor string,
	count int,
	now time.Time,
	lease time.Duration,
) error {
	return s.advance(ctx, env, generation, owner, map[string]any{
		"user_cursor":     cursor,
		"users_processed": gorm.Expr("users_processed + ?", count),
		"lease_until":     now.Add(lease),
		"updated_at":      now,
	})
}

func (s *gormPermissionStore) advance(ctx context.Context, env, generation, owner string, updates map[string]any) error {
	result := s.db.WithContext(ctx).Model(&model.PermissionReconcileJob{}).
		Where("env = ? AND generation = ? AND status = ? AND lease_owner = ?",
			env, generation, string(contract.PermissionReconcileRunning), owner).
		Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("permission reconcile lease lost")
	}
	return nil
}

func (s *gormPermissionStore) Complete(ctx context.Context, env, generation, owner string, now time.Time) error {
	return s.advance(ctx, env, generation, owner, map[string]any{
		"status":       string(contract.PermissionReconcileCompleted),
		"lease_owner":  nil,
		"lease_until":  nil,
		"completed_at": now,
		"updated_at":   now,
	})
}

func (s *gormPermissionStore) Fail(
	ctx context.Context,
	env, generation, owner string,
	cause error,
	now time.Time,
) error {
	messageRunes := []rune(cause.Error())
	if len(messageRunes) > 4000 {
		messageRunes = messageRunes[:4000]
	}
	message := string(messageRunes)
	return s.advance(ctx, env, generation, owner, map[string]any{
		"status":      string(contract.PermissionReconcileFailed),
		"lease_owner": nil,
		"lease_until": nil,
		"last_error":  message,
		"updated_at":  now,
	})
}
