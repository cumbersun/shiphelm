package logic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

type ResourcePoolSyncService interface {
	Trigger(context.Context, repo.ResourcePoolSyncTrigger) (uuid.UUID, error)
	GetRun(context.Context, uuid.UUID) (repo.ResourcePoolSyncRun, error)
}

type LarkDirectory interface {
	FindUsersByDepartment(context.Context, string) ([]LarkSnapshotUser, error)
}

type LarkRecursiveDirectory interface {
	LarkDirectory
	ListSubDepartments(context.Context, string) ([]string, error)
}

type larkDirectoryAdapter struct{ client *larkopenapi.Client }

func NewLarkDirectoryAdapter(client *larkopenapi.Client) LarkDirectory {
	if client == nil {
		return nil
	}
	return larkDirectoryAdapter{client: client}
}

func (a larkDirectoryAdapter) FindUsersByDepartment(ctx context.Context, departmentID string) ([]LarkSnapshotUser, error) {
	items, err := a.client.FindUsersByDepartment(ctx, departmentID)
	if err != nil {
		return nil, err
	}
	out := make([]LarkSnapshotUser, 0, len(items))
	for _, item := range items {
		out = append(out, LarkSnapshotUser{Name: item.Name, EnName: item.EnName, UserID: item.UserID, OpenID: item.OpenID, TenantID: item.TenantID, Role: item.Role, EmploymentStatus: item.EmploymentStatus})
	}
	return out, nil
}

func (a larkDirectoryAdapter) ListSubDepartments(ctx context.Context, departmentID string) ([]string, error) {
	return a.client.ListSubDepartments(ctx, departmentID)
}

type LarkSnapshotUser struct {
	Name             string
	EnName           string
	UserID           string
	OpenID           string
	TenantID         string
	Role             string
	EmploymentStatus string
}

type ResourcePoolSnapshotEntry = repo.ResourcePoolSnapshotEntry

// ResourcePoolSnapshotStore must commit the complete snapshot atomically. On
// validation or fetch failure it must leave visible profiles unchanged.
type ResourcePoolSnapshotStore interface {
	ApplySnapshot(ctx context.Context, syncID uuid.UUID, entries []repo.ResourcePoolSnapshotEntry, excludedBusinessBindingSpaceIDs ...string) (added, removed int, err error)
}

type ResourcePoolSyncServiceConfig struct {
	RootDepartmentIDs               []string
	ExcludedBusinessBindingSpaceIDs []string
	ResolveRoleCodes                func(context.Context, uuid.UUID) ([]string, error)
	Now                             func() time.Time
	Timeout                         time.Duration
}

type resourcePoolSyncService struct {
	runs                            repo.ResourcePoolSyncRunRepository
	profiles                        ResourcePoolSnapshotStore
	directory                       LarkDirectory
	resolve                         func(context.Context, LarkSnapshotUser) (uuid.UUID, error)
	resolveRoleCodes                func(context.Context, uuid.UUID) ([]string, error)
	roots                           []string
	excludedBusinessBindingSpaceIDs []string
	now                             func() time.Time
	timeout                         time.Duration
}

func NewResourcePoolSyncService(runs repo.ResourcePoolSyncRunRepository, profiles ResourcePoolSnapshotStore, directory LarkDirectory, resolve func(context.Context, LarkSnapshotUser) (uuid.UUID, error), cfg ResourcePoolSyncServiceConfig) ResourcePoolSyncService {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &resourcePoolSyncService{
		runs:                            runs,
		profiles:                        profiles,
		directory:                       directory,
		resolve:                         resolve,
		resolveRoleCodes:                cfg.ResolveRoleCodes,
		roots:                           append([]string(nil), cfg.RootDepartmentIDs...),
		excludedBusinessBindingSpaceIDs: append([]string(nil), cfg.ExcludedBusinessBindingSpaceIDs...),
		now:                             now,
		timeout:                         cfg.Timeout,
	}
}

func (s *resourcePoolSyncService) GetRun(ctx context.Context, id uuid.UUID) (repo.ResourcePoolSyncRun, error) {
	if s == nil || s.runs == nil {
		return repo.ResourcePoolSyncRun{}, errors.New("resource pool sync service is not configured")
	}
	return s.runs.Get(ctx, id)
}

func (s *resourcePoolSyncService) Trigger(ctx context.Context, trigger repo.ResourcePoolSyncTrigger) (uuid.UUID, error) {
	if trigger != repo.ResourcePoolSyncTriggerManual && trigger != repo.ResourcePoolSyncTriggerScheduled {
		return uuid.Nil, fmt.Errorf("invalid sync trigger %q", trigger)
	}
	if s == nil || s.runs == nil || s.profiles == nil || s.directory == nil || s.resolve == nil {
		return uuid.Nil, errors.New("resource pool sync service is not configured")
	}
	now := s.now().UTC()
	run := &repo.ResourcePoolSyncRun{ID: uuid.New(), Trigger: string(trigger), Status: string(repo.ResourcePoolSyncStatusQueued), CreatedAt: now}
	if err := s.runs.Create(ctx, run); err != nil {
		return uuid.Nil, err
	}
	started := now
	run.Status = string(repo.ResourcePoolSyncStatusRunning)
	run.StartedAt = &started
	if err := s.runs.Update(ctx, run); err != nil {
		return run.ID, err
	}
	go s.execute(context.WithoutCancel(ctx), run)
	return run.ID, nil
}

func (s *resourcePoolSyncService) execute(ctx context.Context, run *repo.ResourcePoolSyncRun) {
	logx.WithContext(ctx).Infof("resource pool sync started run=%s trigger=%s root_departments=%v", run.ID, run.Trigger, s.roots)
	workCtx := ctx
	cancel := func() {}
	if s.timeout > 0 {
		workCtx, cancel = context.WithTimeout(ctx, s.timeout)
	}
	defer cancel()
	entries, hash, err := s.collectForRun(workCtx, run.ID)
	if err == nil {
		var added, removed int
		added, removed, err = s.profiles.ApplySnapshot(workCtx, run.ID, entries, s.excludedBusinessBindingSpaceIDs...)
		run.AddedCount, run.RemovedCount = added, removed
	}
	completed := s.now().UTC()
	if err != nil {
		run.Status = string(repo.ResourcePoolSyncStatusFailed)
		code := "snapshot_failed"
		run.ErrorCode, run.ErrorMessage = &code, resourcePoolStringPtr(err.Error())
	} else {
		run.Status = string(repo.ResourcePoolSyncStatusSucceeded)
		run.SnapshotHash = &hash
	}
	run.CompletedAt = &completed
	cleanupCtx, cleanupCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cleanupCancel()
	if updateErr := s.runs.Update(cleanupCtx, run); updateErr != nil {
		logx.WithContext(ctx).Errorf("resource pool sync final status update failed run=%s: %v", run.ID, updateErr)
	}
	logx.WithContext(ctx).Infof("resource pool sync finished run=%s status=%s entries=%d added=%d removed=%d error=%v", run.ID, run.Status, len(entries), run.AddedCount, run.RemovedCount, err)
}

func (s *resourcePoolSyncService) collect(ctx context.Context) ([]ResourcePoolSnapshotEntry, string, error) {
	return s.collectForRun(ctx, uuid.Nil)
}

func (s *resourcePoolSyncService) collectForRun(ctx context.Context, runID uuid.UUID) ([]ResourcePoolSnapshotEntry, string, error) {
	if len(s.roots) == 0 {
		return nil, "", errors.New("resource pool sync has no root departments")
	}
	seenDept := map[string]bool{}
	seenUser := map[string]bool{}
	var entries []ResourcePoolSnapshotEntry
	var sawActiveUser bool
	var sawInactiveUser bool
	var departmentRows, duplicateUsers, activeUsers, inactiveUsers, unmappedUsers int
	defer func() {
		logx.WithContext(ctx).Infof("resource pool sync collected run=%s departments=%d lark_rows=%d unique_users=%d active=%d inactive=%d duplicate_users=%d unmapped=%d entries=%d", runID, len(seenDept), departmentRows, len(seenUser), activeUsers, inactiveUsers, duplicateUsers, unmappedUsers, len(entries))
	}()
	recursive, supportsDepartmentTraversal := s.directory.(LarkRecursiveDirectory)
	logx.WithContext(ctx).Infof("resource pool sync department traversal run=%s recursive=%t", runID, supportsDepartmentTraversal)
	var walk func(string, string) error
	walk = func(dept, parent string) error {
		dept = strings.TrimSpace(dept)
		if dept == "" || seenDept[dept] {
			return nil
		}
		seenDept[dept] = true
		if parent == "" {
			parent = "<root>"
		}
		logx.WithContext(ctx).Infof("resource pool sync visiting department run=%s department_id=%s parent_department_id=%s", runID, dept, parent)
		items, err := s.directory.FindUsersByDepartment(ctx, dept)
		if err != nil {
			return fmt.Errorf("department %s: %w", dept, err)
		}
		departmentRows += len(items)
		logx.WithContext(ctx).Infof("resource pool sync department loaded run=%s department_id=%s users=%d", runID, dept, len(items))
		for _, item := range items {
			identity := strings.TrimSpace(item.UserID)
			if identity == "" {
				identity = strings.TrimSpace(item.OpenID)
			}
			if identity == "" {
				return fmt.Errorf("department %s returned user without stable identity", dept)
			}
			key := strings.TrimSpace(item.TenantID) + ":" + identity
			if seenUser[key] {
				duplicateUsers++
				continue
			}
			seenUser[key] = true
			employmentStatus := normalizeEmployment(item.EmploymentStatus)
			if employmentStatus != "ACTIVE" {
				sawInactiveUser = true
				inactiveUsers++
				continue
			}
			sawActiveUser = true
			activeUsers++
			uid, err := s.resolve(ctx, item)
			if err != nil {
				return fmt.Errorf("map lark user %s: %w", identity, err)
			}
			if uid == uuid.Nil {
				unmappedUsers++
				// 本地 users 尚未建立该 Lark 身份映射；跳过该用户，不能阻断整批快照。
				continue
			}
			var roleCodes []string
			if s.resolveRoleCodes != nil {
				roleCodes, err = s.resolveRoleCodes(ctx, uid)
				if err != nil {
					return fmt.Errorf("resolve local roles for user %s: %w", uid, err)
				}
			}
			entries = append(entries, ResourcePoolSnapshotEntry{
				UserID:           uid,
				LarkUserID:       identity,
				LarkOpenID:       strings.TrimSpace(item.OpenID),
				LarkTenantID:     strings.TrimSpace(item.TenantID),
				LarkName:         firstNonEmpty(item.Name, item.EnName),
				EmploymentStatus: employmentStatus,
				IsOwner:          repo.HasLegacyOwnerRole(roleCodes),
			})
		}
		if supportsDepartmentTraversal {
			children, err := recursive.ListSubDepartments(ctx, dept)
			if err != nil {
				return fmt.Errorf("children of department %s: %w", dept, err)
			}
			logx.WithContext(ctx).Infof("resource pool sync department children run=%s department_id=%s children=%d child_ids=%v", runID, dept, len(children), children)
			for _, child := range children {
				if err := walk(child, dept); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for _, root := range s.roots {
		if err := walk(root, ""); err != nil {
			return nil, "", err
		}
	}
	if len(entries) == 0 && (sawActiveUser || !sawInactiveUser) {
		return nil, "", errors.New("resource pool sync returned empty snapshot")
	}
	payload, _ := json.Marshal(entries)
	digest := sha256.Sum256(payload)
	return entries, hex.EncodeToString(digest[:]), nil
}

func normalizeEmployment(value string) string {
	if strings.EqualFold(strings.TrimSpace(value), "inactive") || strings.EqualFold(strings.TrimSpace(value), "terminated") {
		return "INACTIVE"
	}
	return "ACTIVE"
}

func resourcePoolStringPtr(v string) *string { return &v }
