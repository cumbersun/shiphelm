package repo

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/rolecatalog"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrResourcePoolPeopleConflict = errors.New("resource pool people version conflict")
var ErrResourcePoolModuleNotFound = errors.New("resource pool module not found")
var ErrResourcePoolModuleBusinessMismatch = errors.New("resource pool module is not assigned to a bound business")
var ErrResourcePoolRoleNotFound = errors.New("resource pool role not found")
var ErrResourcePoolOwnerBusinessMismatch = errors.New("owner business line is not in the first two levels of the person's assigned business paths")
var ErrResourcePoolOwnerSelectionAmbiguous = errors.New("provide ownerBusinessIds or isOwner, not both")

type ResourcePoolPeopleEditorPatch struct {
	RoleSet             bool
	RoleKey             *string
	IsOwner             *bool
	OwnerBusinessIDsSet bool
	OwnerBusinessIDs    []uuid.UUID // independent first- and second-level business line IDs
	ModulesSet          bool
	ModuleIDs           []uuid.UUID
	// ModuleSet and ModuleID keep source compatibility for older callers.
	ModuleSet      bool
	ModuleID       *uuid.UUID
	BusinessIDsSet bool
	BusinessIDs    []uuid.UUID
	UpdatedBy      *uuid.UUID
}

type ResourcePoolPeopleEditorRepository interface {
	UpdatePerson(ctx context.Context, userID uuid.UUID, expectedVersion int64, patch ResourcePoolPeopleEditorPatch) (ResourcePoolProfile, error)
}

type resourcePoolPeopleEditorRepository struct{ db *gorm.DB }

type resourcePoolModuleBusinessRow struct {
	ID         uuid.UUID `gorm:"column:id"`
	BusinessID uuid.UUID `gorm:"column:business_id"`
}

type resourcePoolBusinessIDRow struct {
	BusinessID uuid.UUID `gorm:"column:business_id"`
}

type resourcePoolBusinessOwnerIDRow struct {
	BusinessID uuid.UUID `gorm:"column:business_id"`
}

type resourcePoolBusinessAncestorRow struct {
	SourceBusinessID   uuid.UUID  `gorm:"column:source_business_id"`
	AncestorBusinessID uuid.UUID  `gorm:"column:ancestor_business_id"`
	ParentID           *uuid.UUID `gorm:"column:parent_id"`
}

type resourcePoolModuleIDRow struct {
	ModuleID uuid.UUID `gorm:"column:module_id"`
}

func resourcePoolBusinessOwnerStates(
	eligibleBusinessRoots map[uuid.UUID]uuid.UUID,
	existingOwnerBusinessIDs []uuid.UUID,
	ownerBusinessIDs []uuid.UUID,
	ownerBusinessIDsSet bool,
	legacyIsOwner *bool,
	assignedBusinessIDs []uuid.UUID,
) (map[uuid.UUID]bool, error) {
	if ownerBusinessIDsSet && legacyIsOwner != nil {
		return nil, ErrResourcePoolOwnerSelectionAmbiguous
	}
	// The map contains only eligible first/second-level ancestors of bound lines.
	// Keep historical root owners without spreading their state to children.
	states := make(map[uuid.UUID]bool, len(eligibleBusinessRoots))
	existingOwners := make(map[uuid.UUID]bool, len(existingOwnerBusinessIDs))
	for _, id := range existingOwnerBusinessIDs {
		existingOwners[id] = true
	}
	for id := range eligibleBusinessRoots {
		states[id] = existingOwners[id]
		if legacyIsOwner != nil {
			// A boolean covers every business line the person belongs to.
			// Ancestors they are not assigned to stay unset.
			states[id] = false
		}
		if ownerBusinessIDsSet {
			states[id] = false
		}
	}
	if legacyIsOwner != nil && *legacyIsOwner {
		for _, id := range uniqueUUIDs(assignedBusinessIDs) {
			if _, ok := states[id]; ok {
				states[id] = true
			}
		}
	}
	if ownerBusinessIDsSet {
		for _, id := range uniqueUUIDs(ownerBusinessIDs) {
			if _, ok := states[id]; !ok {
				return nil, ErrResourcePoolOwnerBusinessMismatch
			}
			states[id] = true
		}
	}
	return states, nil
}

// resourcePoolOwnerFlagForBusinessReplacement applies the yes/no rule when only
// the assigned business lines change. A full owner set follows the new lines.
// An empty owner set stays empty. A partial historical set is left for the
// caller to preserve until the next explicit yes/no save.
func resourcePoolOwnerFlagForBusinessReplacement(existing []resourcePoolBusinessIDRow, existingOwnerIDs []uuid.UUID) *bool {
	if len(existing) == 0 {
		no := false
		return &no
	}
	owners := make(map[uuid.UUID]struct{}, len(existingOwnerIDs))
	for _, id := range existingOwnerIDs {
		owners[id] = struct{}{}
	}
	owned := 0
	for _, row := range existing {
		if _, ok := owners[row.BusinessID]; ok {
			owned++
		}
	}
	if owned == len(existing) {
		yes := true
		return &yes
	}
	if owned == 0 {
		no := false
		return &no
	}
	return nil
}

func resourcePoolOwnerBusinessCandidates(tx *gorm.DB, businessIDs []uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	ids := uniqueUUIDs(businessIDs)
	if len(ids) == 0 {
		return map[uuid.UUID]uuid.UUID{}, nil
	}
	var rows []resourcePoolBusinessAncestorRow
	if err := tx.Raw(`WITH RECURSIVE business_ancestors AS (
			SELECT b.id AS source_business_id, b.id AS ancestor_business_id, b.parent_id,
				ARRAY[b.id]::UUID[] AS path
			FROM business b
			WHERE b.id IN ? AND b.deleted_at IS NULL
			UNION ALL
			SELECT ancestors.source_business_id, parent.id, parent.parent_id,
				ancestors.path || parent.id
			FROM business_ancestors ancestors
			JOIN business parent ON parent.id = ancestors.parent_id AND parent.deleted_at IS NULL
			WHERE NOT parent.id = ANY(ancestors.path)
		)
		SELECT source_business_id, ancestor_business_id, parent_id
		FROM business_ancestors`, ids).Scan(&rows).Error; err != nil {
		return nil, err
	}
	parentsBySource := make(map[uuid.UUID]map[uuid.UUID]*uuid.UUID, len(ids))
	for _, row := range rows {
		if parentsBySource[row.SourceBusinessID] == nil {
			parentsBySource[row.SourceBusinessID] = make(map[uuid.UUID]*uuid.UUID)
		}
		parentsBySource[row.SourceBusinessID][row.AncestorBusinessID] = row.ParentID
	}
	roots := resourcePoolResolveBusinessRoots(ids, parentsBySource)
	candidates := make(map[uuid.UUID]uuid.UUID)
	for sourceID, parents := range parentsBySource {
		root := roots[sourceID]
		candidates[root] = root
		for id, parentID := range parents {
			if parentID != nil && *parentID == root {
				candidates[id] = root
			}
		}
	}
	return candidates, nil
}

func resourcePoolResolveBusinessRoots(
	businessIDs []uuid.UUID,
	parentsBySource map[uuid.UUID]map[uuid.UUID]*uuid.UUID,
) map[uuid.UUID]uuid.UUID {
	roots := make(map[uuid.UUID]uuid.UUID, len(businessIDs))
	for _, businessID := range businessIDs {
		parents := parentsBySource[businessID]
		current := businessID
		visited := map[uuid.UUID]struct{}{current: {}}
		for {
			parentID, exists := parents[current]
			if !exists || parentID == nil {
				break
			}
			if _, exists := parents[*parentID]; !exists {
				break
			}
			if _, cycle := visited[*parentID]; cycle {
				current = businessID
				break
			}
			current = *parentID
			visited[current] = struct{}{}
		}
		roots[businessID] = current
	}
	return roots
}

func NewResourcePoolPeopleEditorRepository(db *gorm.DB) ResourcePoolPeopleEditorRepository {
	if db == nil {
		return nil
	}
	return &resourcePoolPeopleEditorRepository{db: db}
}

func replaceResourcePoolRole(tx *gorm.DB, userID uuid.UUID, roleID *uuid.UUID) error {
	if err := tx.Exec(`UPDATE user_roles SET deleted_at = NOW(), updated_at = NOW() WHERE user_id = ? AND deleted_at IS NULL`, userID).Error; err != nil {
		return err
	}
	if roleID == nil {
		return nil
	}

	var existingRole struct {
		ID uuid.UUID `gorm:"column:id"`
	}
	if err := tx.Raw(`SELECT id FROM user_roles WHERE user_id = ? AND role_id = ? ORDER BY created_at DESC, id DESC LIMIT 1 FOR UPDATE`, userID, *roleID).Scan(&existingRole).Error; err != nil {
		return err
	}
	if existingRole.ID != uuid.Nil {
		return tx.Exec(`UPDATE user_roles SET deleted_at = NULL, updated_at = NOW() WHERE id = ?`, existingRole.ID).Error
	}
	return tx.Exec(`INSERT INTO user_roles (id, user_id, role_id) VALUES (?, ?, ?)`, uuid.New(), userID, *roleID).Error
}

func (r *resourcePoolPeopleEditorRepository) UpdatePerson(ctx context.Context, userID uuid.UUID, expectedVersion int64, patch ResourcePoolPeopleEditorPatch) (ResourcePoolProfile, error) {
	if r == nil || r.db == nil {
		return ResourcePoolProfile{}, ErrResourcePoolRepositoryNotConfigured
	}
	if patch.RoleSet && patch.RoleKey != nil && strings.TrimSpace(*patch.RoleKey) != "" {
		canonicalRoleKey, ok := rolecatalog.CanonicalKey(*patch.RoleKey)
		if !ok {
			return ResourcePoolProfile{}, ErrResourcePoolRoleNotFound
		}
		patch.RoleKey = &canonicalRoleKey
	}
	var out ResourcePoolProfile
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current ResourcePoolProfile
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, "user_id = ?", userID).Error; err != nil {
			return err
		}
		if current.Version != expectedVersion {
			return ErrResourcePoolPeopleConflict
		}
		updates := map[string]any{}
		if patch.RoleSet {
			var lockedUser struct {
				ID uuid.UUID `gorm:"column:id"`
			}
			if err := tx.Raw(`SELECT id FROM users WHERE id = ? FOR UPDATE`, userID).Scan(&lockedUser).Error; err != nil {
				return err
			}
			if lockedUser.ID == uuid.Nil {
				return gorm.ErrRecordNotFound
			}
			var roleID *uuid.UUID
			if patch.RoleKey != nil && strings.TrimSpace(*patch.RoleKey) != "" {
				var roleRow struct {
					ID uuid.UUID `gorm:"column:id"`
				}
				// Legacy roles rows can differ from the canonical key only by case
				// (DESIGN vs Design); prefer an exact row when both exist.
				lookupKey := strings.TrimSpace(*patch.RoleKey)
				if err := tx.Raw(`SELECT id FROM roles
					WHERE UPPER(TRIM(role_key)) = UPPER(TRIM(?)) AND deleted_at IS NULL AND status = 'ACTIVE'
					ORDER BY CASE WHEN TRIM(role_key) = ? THEN 0 ELSE 1 END, sort_order ASC, created_at DESC, id ASC
					LIMIT 1`, lookupKey, lookupKey).Scan(&roleRow).Error; err != nil {
					return err
				}
				if roleRow.ID == uuid.Nil {
					return ErrResourcePoolRoleNotFound
				}
				roleID = &roleRow.ID
			}
			if err := replaceResourcePoolRole(tx, userID, roleID); err != nil {
				return err
			}
		}
		if patch.UpdatedBy != nil {
			updates["updated_by"] = patch.UpdatedBy
		}

		moduleSelectionSet := patch.ModulesSet || patch.ModuleSet
		shouldSyncModules := moduleSelectionSet || patch.BusinessIDsSet
		ownerSelectionSet := patch.OwnerBusinessIDsSet || patch.IsOwner != nil
		if patch.OwnerBusinessIDsSet && patch.IsOwner != nil {
			return ErrResourcePoolOwnerSelectionAmbiguous
		}
		var existingBusinessRows []resourcePoolBusinessIDRow
		var existingOwnerBusinessIDs []uuid.UUID
		businessRowsLoaded := patch.BusinessIDsSet || ownerSelectionSet
		if businessRowsLoaded {
			if err := tx.Raw(`SELECT business_id FROM resource_pool_businesses WHERE user_id = ? ORDER BY created_at ASC, business_id ASC`, userID).Scan(&existingBusinessRows).Error; err != nil {
				return err
			}
			if err := tx.Raw(`SELECT business_id FROM resource_pool_business_owners WHERE user_id = ? ORDER BY business_id ASC`, userID).Scan(&existingOwnerBusinessIDs).Error; err != nil {
				return err
			}
		}
		var desiredBusinessIDs []uuid.UUID
		if patch.BusinessIDsSet {
			desiredBusinessIDs = uniqueUUIDs(patch.BusinessIDs)
		} else if businessRowsLoaded {
			desiredBusinessIDs = make([]uuid.UUID, 0, len(existingBusinessRows))
			for _, row := range existingBusinessRows {
				desiredBusinessIDs = append(desiredBusinessIDs, row.BusinessID)
			}
		} else if moduleSelectionSet {
			var rows []resourcePoolBusinessIDRow
			if err := tx.Raw(`SELECT business_id FROM resource_pool_businesses WHERE user_id = ? ORDER BY created_at ASC, business_id ASC`, userID).Scan(&rows).Error; err != nil {
				return err
			}
			desiredBusinessIDs = make([]uuid.UUID, 0, len(rows))
			for _, row := range rows {
				desiredBusinessIDs = append(desiredBusinessIDs, row.BusinessID)
			}
		}

		ownerStates := map[uuid.UUID]bool{}
		if patch.BusinessIDsSet || ownerSelectionSet {
			eligibleBusinessRoots, err := resourcePoolOwnerBusinessCandidates(tx, desiredBusinessIDs)
			if err != nil {
				return err
			}
			ownerFlag := patch.IsOwner
			if patch.BusinessIDsSet && !patch.OwnerBusinessIDsSet && ownerFlag == nil {
				ownerFlag = resourcePoolOwnerFlagForBusinessReplacement(existingBusinessRows, existingOwnerBusinessIDs)
			}
			ownerStates, err = resourcePoolBusinessOwnerStates(eligibleBusinessRoots, existingOwnerBusinessIDs, patch.OwnerBusinessIDs, patch.OwnerBusinessIDsSet, ownerFlag, desiredBusinessIDs)
			if err != nil {
				return err
			}
			anyOwner := false
			for _, isOwner := range ownerStates {
				anyOwner = anyOwner || isOwner
			}
			updates["is_owner"] = anyOwner
		}

		if patch.BusinessIDsSet {
			if err := tx.Where("user_id = ?", userID).Delete(&ResourcePoolBusiness{}).Error; err != nil {
				return err
			}
			for _, businessID := range desiredBusinessIDs {
				spaceID, err := resourcePoolBusinessSpaceID(tx, businessID)
				if err != nil {
					return err
				}
				now := time.Now().UTC()
				row := ResourcePoolBusiness{UserID: userID, SpaceID: spaceID, BusinessID: businessID, UpdatedBy: patch.UpdatedBy, CreatedAt: now, UpdatedAt: now}
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
			}
		} else if moduleSelectionSet {
			// Business bindings were loaded above for module validation.
		}

		if patch.BusinessIDsSet || ownerSelectionSet {
			if err := tx.Where("user_id = ?", userID).Delete(&ResourcePoolBusinessOwner{}).Error; err != nil {
				return err
			}
			ownerBusinessIDs := make([]uuid.UUID, 0, len(ownerStates))
			for businessID, isOwner := range ownerStates {
				if isOwner {
					ownerBusinessIDs = append(ownerBusinessIDs, businessID)
				}
			}
			sort.Slice(ownerBusinessIDs, func(i, j int) bool { return ownerBusinessIDs[i].String() < ownerBusinessIDs[j].String() })
			now := time.Now().UTC()
			for _, businessID := range ownerBusinessIDs {
				row := ResourcePoolBusinessOwner{UserID: userID, BusinessID: businessID, CreatedAt: now, UpdatedAt: now, UpdatedBy: patch.UpdatedBy}
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
			}
		}

		var desiredModuleIDs []uuid.UUID
		if shouldSyncModules {
			if moduleSelectionSet {
				desiredModuleIDs = patch.ModuleIDs
				if !patch.ModulesSet && patch.ModuleSet {
					desiredModuleIDs = nil
					if patch.ModuleID != nil {
						desiredModuleIDs = append(desiredModuleIDs, *patch.ModuleID)
					}
				}
			} else if !patch.BusinessIDsSet {
				var rows []resourcePoolModuleIDRow
				if err := tx.Raw(`SELECT module_id FROM resource_pool_profile_modules WHERE user_id = ? ORDER BY position ASC, module_id ASC`, userID).Scan(&rows).Error; err != nil {
					return err
				}
				desiredModuleIDs = make([]uuid.UUID, 0, len(rows))
				for _, row := range rows {
					desiredModuleIDs = append(desiredModuleIDs, row.ModuleID)
				}
			}
			desiredModuleIDs = uniqueUUIDs(desiredModuleIDs)

			moduleBusinessIDs := make(map[uuid.UUID]uuid.UUID, len(desiredModuleIDs))
			if len(desiredModuleIDs) > 0 {
				var moduleRows []resourcePoolModuleBusinessRow
				if err := tx.Table("business_modules").Select("id, business_id").Where("id IN ? AND deleted_at IS NULL", desiredModuleIDs).Find(&moduleRows).Error; err != nil {
					return err
				}
				for _, row := range moduleRows {
					moduleBusinessIDs[row.ID] = row.BusinessID
				}
			}

			boundBusinessIDs := make(map[uuid.UUID]struct{}, len(desiredBusinessIDs))
			for _, businessID := range desiredBusinessIDs {
				boundBusinessIDs[businessID] = struct{}{}
			}
			validModuleIDs := make([]uuid.UUID, 0, len(desiredModuleIDs))
			for _, moduleID := range desiredModuleIDs {
				businessID, exists := moduleBusinessIDs[moduleID]
				if !exists {
					if moduleSelectionSet {
						return ErrResourcePoolModuleNotFound
					}
					continue
				}
				if _, bound := boundBusinessIDs[businessID]; !bound {
					if moduleSelectionSet {
						return ErrResourcePoolModuleBusinessMismatch
					}
					continue
				}
				validModuleIDs = append(validModuleIDs, moduleID)
			}
			desiredModuleIDs = validModuleIDs

			if err := tx.Exec(`DELETE FROM resource_pool_profile_modules WHERE user_id = ?`, userID).Error; err != nil {
				return err
			}
			now := time.Now().UTC()
			for position, moduleID := range desiredModuleIDs {
				if err := tx.Exec(`INSERT INTO resource_pool_profile_modules (user_id, module_id, position, created_at, updated_at, updated_by) VALUES (?, ?, ?, ?, ?, ?)`, userID, moduleID, position, now, now, patch.UpdatedBy).Error; err != nil {
					return err
				}
			}
			var legacyModuleID *uuid.UUID
			if len(desiredModuleIDs) > 0 {
				legacyModuleID = &desiredModuleIDs[0]
			}
			updates["module_id"] = legacyModuleID
		}

		if len(updates) == 0 && !patch.BusinessIDsSet && !patch.RoleSet {
			out = current
		} else {
			updates["version"] = gorm.Expr("version + 1")
			updates["updated_at"] = time.Now().UTC()
			q := tx.Model(&ResourcePoolProfile{}).Where("user_id = ? AND version = ?", userID, expectedVersion).Updates(updates)
			if q.Error != nil {
				return q.Error
			}
			if q.RowsAffected != 1 {
				return ErrResourcePoolPeopleConflict
			}
			if err := tx.First(&out, "user_id = ?", userID).Error; err != nil {
				return err
			}
		}
		if shouldSyncModules {
			out.ModuleIDs = desiredModuleIDs
		} else {
			var rows []resourcePoolModuleIDRow
			if err := tx.Raw(`SELECT module_id FROM resource_pool_profile_modules WHERE user_id = ? ORDER BY position ASC, module_id ASC`, userID).Scan(&rows).Error; err != nil {
				return err
			}
			out.ModuleIDs = make([]uuid.UUID, 0, len(rows))
			for _, row := range rows {
				out.ModuleIDs = append(out.ModuleIDs, row.ModuleID)
			}
		}
		return nil
	})
	return out, err
}

func resourcePoolBusinessSpaceID(tx *gorm.DB, businessID uuid.UUID) (uuid.UUID, error) {
	var row struct {
		SpaceID uuid.UUID `gorm:"column:space_id"`
	}
	err := tx.Table("space_business").Select("space_id").Where("business_id = ? AND deleted_at IS NULL", businessID).Order("created_at ASC").First(&row).Error
	return row.SpaceID, err
}

func uniqueUUIDs(ids []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]struct{}, len(ids))
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if id == uuid.Nil {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}
