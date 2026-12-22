// @description Activity and legacy notification sources with live object visibility.
package handler

import (
	"context"
	"database/sql"
	"errors"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
	"gorm.io/gorm"
	"sort"
	"strings"
	"time"
)

type notificationLegacyRow struct {
	ID, RootID, RequirementID, Author, AuthorID, AvatarURL, Preview string
	At                                                              time.Time
	Read                                                            bool
	Matches                                                         bool
}

// Historical compatibility uses the same retention window as Mongo messages.
func notificationLegacyRows(ctx context.Context, s *svc.ServiceContext, user, q string) ([]notificationLegacyRow, error) {
	return notificationLegacyRowsForTargets(ctx, s, user, q, false, nil)
}
func notificationLegacyRowsForTargets(ctx context.Context, s *svc.ServiceContext, user, q string, summary bool, scopes []notifications.Group) ([]notificationLegacyRow, error) {
	rows := []notificationLegacyRow{}
	where := ""
	args := []any{}
	if scopes != nil {
		branches := []string{}
		for _, g := range scopes {
			if g.Category == "abee" && g.ObjectType == "requirement" {
				branches = append(branches, "c.entity_id::text=?")
				args = append(args, g.ObjectID)
			}
			if g.Category == "collaboration" && g.ObjectType == "requirement" {
				branches = append(branches, "(c.entity_id::text=? AND COALESCE(c.parent_id,c.id)::text=?)")
				args = append(args, g.ObjectID, g.RootID)
			}
		}
		if len(branches) == 0 {
			return rows, nil
		}
		where = " AND (" + strings.Join(branches, " OR ") + ")"
	}
	display := "COALESCE(u.username,'') AS author, COALESCE(u.avatar_url,'') AS avatar_url, LEFT(c.content,240) AS preview,"
	join := " LEFT JOIN users u ON u.id=c.created_by"
	if summary {
		display = ""
		join = ""
	}
	matches := "false AS matches"
	params := []any{}
	if q != "" {
		matches = `EXISTS(SELECT 1 FROM requirement_comments x WHERE x.entity_id=c.entity_id AND x.deleted_at IS NULL
 AND x.created_at >= ? AND (x.id=COALESCE(c.parent_id,c.id) OR x.parent_id=COALESCE(c.parent_id,c.id)) AND POSITION(LOWER(?) IN LOWER(x.content))>0) AS matches`
		params = append(params, notifications.WindowStart(ctx), q)
	}
	params = append(params, user, user, notifications.WindowStart(ctx))
	params = append(params, args...)
	err := s.DefaultDB.WithContext(ctx).Raw(`SELECT c.id::text AS id, COALESCE(c.parent_id,c.id)::text AS root_id,
 c.entity_id::text AS requirement_id, c.created_by::text AS author_id, `+display+`
 c.created_at AS at, (r.comment_id IS NOT NULL) AS read, `+matches+`
 FROM requirement_comments c`+join+`
 LEFT JOIN workbench_message_reads r ON r.comment_id=c.id AND r.user_id::text=?
 WHERE c.deleted_at IS NULL AND c.entity_type='requirement'
 AND c.mentioned_user_ids @> ARRAY[?::uuid] AND c.created_at >= ?`+where+` ORDER BY c.created_at DESC,c.id DESC`, params...).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}
func notificationLegacyReadIDs(legacy []notificationLegacyRow) []string {
	reads := []string{}
	for _, row := range legacy {
		if row.Read {
			reads = append(reads, row.ID)
		}
	}
	return reads
}

func notificationMergeLegacyGroups(ctx context.Context, s *svc.ServiceContext, groups []notifications.Group, legacy []notificationLegacyRow) ([]notifications.Group, map[string]bool, error) {
	if len(legacy) == 0 {
		return groups, map[string]bool{}, nil
	}
	ids := make([]string, 0, len(legacy))
	for _, row := range legacy {
		ids = append(ids, row.ID)
	}
	existing := map[string]bool{}
	if len(ids) > 0 {
		cur, err := s.MongoDB.Collection("activity_comments").Find(ctx, bson.M{"id": bson.M{"$in": ids}}, options.Find().SetProjection(bson.M{"id": 1}))
		if err != nil {
			return nil, nil, err
		}
		defer cur.Close(ctx)
		for cur.Next(ctx) {
			var doc struct {
				ID string `bson:"id"`
			}
			if err = cur.Decode(&doc); err != nil {
				return nil, nil, err
			}
			existing[doc.ID] = true
		}
		if err = cur.Err(); err != nil {
			return nil, nil, err
		}
	}
	index := map[string]int{}
	for i, g := range groups {
		index[g.ID] = i
	}
	search := map[string]bool{}
	for _, row := range legacy {
		id := notifications.Key("collaboration", "requirement", row.RequirementID, row.RootID)
		if row.Matches {
			search[id] = true
		}
		if existing[row.ID] {
			continue
		}
		g := notifications.Group{ID: id, Category: "collaboration", ObjectType: "requirement", ObjectID: row.RequirementID, RootID: row.RootID, RootType: "comment", LatestID: row.ID, LatestType: "comment", Author: row.Author, AuthorID: row.AuthorID, AvatarURL: row.AvatarURL, Preview: row.Preview, At: row.At.UnixMilli(), Version: notifications.Version(row.At, 0, row.ID), Count: 1, Legacy: true}
		if row.RootID != row.ID {
			g.LatestType = "reply"
		}
		if !row.Read {
			g.UnreadVersion = g.Version
		}
		if i, ok := index[id]; ok {
			old := groups[i]
			unread := max(old.UnreadVersion, g.UnreadVersion)
			count := old.Count + 1
			if g.Version > old.Version {
				groups[i] = g
			}
			groups[i].UnreadVersion = unread
			groups[i].Count = count
		} else {
			index[id] = len(groups)
			groups = append(groups, g)
		}
	}
	return groups, search, nil
}

func notificationLoad(ctx context.Context, s *svc.ServiceContext, user, q string) ([]notifications.Group, map[string]bool, error) {
	return notificationLoadMode(ctx, s, user, q, false)
}

func notificationLoadMode(ctx context.Context, s *svc.ServiceContext, user, q string, summary bool) ([]notifications.Group, map[string]bool, error) {
	groups, matches, _, err := notificationLoadTargets(ctx, s, user, q, summary, nil)
	return groups, matches, err
}
func notificationLoadTargets(ctx context.Context, s *svc.ServiceContext, user, q string, summary bool, targets []notifications.Target) ([]notifications.Group, map[string]bool, map[string]notifications.State, error) {
	return notificationLoadTargetScopes(ctx, s, user, q, summary, targets, nil)
}

// trustedScopes comes from server-verified source locators or an owned, unexpired
// snapshot. It narrows reads, never grants eligibility or permission; both are
// checked live.
func notificationLoadActivityScopes(ctx context.Context, s *svc.ServiceContext, user, q string, summary bool, targets []notifications.Target, trustedScopes []notifications.Group) ([]notifications.Group, map[string]bool, map[string]notifications.State, error) {
	if s.MongoDB == nil || s.DefaultDB == nil {
		return nil, nil, nil, logic.ErrActivityStoreNotConfigured
	}
	activity := logic.NewActivityLogic(ctx, s)
	scopes := trustedScopes
	activityTargets := targets
	if targets != nil {
		activityTargets = []notifications.Target{}
		for _, target := range targets {
			if !strings.HasPrefix(target.ID, taskUrgeNotificationPrefix) {
				activityTargets = append(activityTargets, target)
			}
		}
	}
	if scopes != nil {
		scopes = []notifications.Group{}
		for _, g := range trustedScopes {
			if g.Kind != "task_urge" {
				scopes = append(scopes, g)
			}
		}
	}
	if targets != nil && len(activityTargets) == 0 {
		scopes = []notifications.Group{}
	}
	if scopes == nil && len(targets) > 0 {
		resolved, ok, err := activity.ResolveNotificationTargets(activityTargets)
		if err != nil {
			return nil, nil, nil, err
		}
		if !ok {
			known := map[string]bool{}
			for _, g := range resolved {
				known[g.ID] = true
			}
			missing := []string{}
			for _, t := range activityTargets {
				if !known[t.ID] {
					missing = append(missing, t.ID)
				}
			}
			fromSnapshot, lookupErr := (notifications.Store{DB: s.MongoDB}).SnapshotScopes(ctx, user, missing)
			if lookupErr != nil {
				return nil, nil, nil, lookupErr
			}
			for _, g := range fromSnapshot {
				if !known[g.ID] {
					known[g.ID] = true
					resolved = append(resolved, g)
				}
			}
			ok = true
			for _, t := range activityTargets {
				if !known[t.ID] {
					ok = false
				}
			}
			if !ok && len(resolved) > 0 {
				// Keep resolved targets on their narrow path. Only unresolved IDs
				// enter legacy discovery; merge before responding, never drop them.
				fastTargets, fallbackTargets := []notifications.Target{}, []notifications.Target{}
				for _, t := range targets {
					if known[t.ID] {
						fastTargets = append(fastTargets, t)
					} else {
						fallbackTargets = append(fallbackTargets, t)
					}
				}
				fast, matches, states, err := notificationLoadActivityScopes(ctx, s, user, q, summary, fastTargets, resolved)
				if err != nil {
					return nil, nil, nil, err
				}
				fallback, moreMatches, moreStates, err := notificationLoadActivityScopes(ctx, s, user, q, summary, fallbackTargets, nil)
				if err != nil {
					return nil, nil, nil, err
				}
				for k, v := range moreMatches {
					matches[k] = v
				}
				for k, v := range moreStates {
					states[k] = v
				}
				fast = append(fast, fallback...)
				sort.Slice(fast, func(i, j int) bool { return fast[i].Version > fast[j].Version })
				return fast, matches, states, nil
			}
		}
		if ok {
			scopes = resolved
		}
	}
	legacy, err := notificationLegacyRowsForTargets(ctx, s, user, q, summary, scopes)
	if err != nil {
		return nil, nil, nil, err
	}
	reads := notificationLegacyReadIDs(legacy)
	var groups []notifications.Group
	if scopes != nil && len(scopes) == 0 {
		groups = []notifications.Group{}
	} else if scopes != nil {
		groups, err = activity.NotificationTargetGroups(user, reads, scopes)
	} else if summary {
		groups, err = activity.NotificationSummaryGroups(user, reads)
	} else {
		groups, err = activity.NotificationGroups(user, reads)
	}
	if err != nil {
		return nil, nil, nil, err
	}
	groups, search, err := notificationMergeLegacyGroups(ctx, s, groups, legacy)
	if err != nil {
		return nil, nil, nil, err
	}
	if targets != nil {
		wanted := map[string]bool{}
		for _, t := range targets {
			wanted[t.ID] = true
		}
		selected := make([]notifications.Group, 0, len(targets))
		for _, g := range groups {
			if wanted[g.ID] {
				selected = append(selected, g)
			}
		}
		groups = selected
	}
	if summary {
		groups, err = notificationVisibleForSummary(ctx, s, groups)
	} else {
		groups, err = notificationVisible(ctx, s, groups)
	}
	if err != nil {
		return nil, nil, nil, err
	}
	urges, err := notificationTaskUrges(ctx, s, user, targets)
	if err != nil {
		return nil, nil, nil, err
	}
	groups = append(groups, urges...)
	states, err := (notifications.Store{DB: s.MongoDB}).States(ctx, user, groups)
	if err != nil {
		return nil, nil, nil, err
	}
	for i, g := range groups {
		if state := states[g.ID]; g.Kind == "task_urge" && g.LegacyRead && state.Revision == 0 {
			states[g.ID] = notificationStateWithLegacyRead(g, state)
		}
		groups[i] = g.WithState(states[g.ID])
	}
	if q != "" && !summary {
		// Already matched display text or legacy history cannot change membership.
		// Leave all groups intact for counts, options, unread totals and pagination.
		pending := make([]notifications.Group, 0, len(groups))
		for _, g := range groups {
			if g.Kind != "task_urge" && !search[g.ID] && !g.MatchesSearchText(q) {
				pending = append(pending, g)
			}
		}
		matches, err := activity.SearchNotificationGroups(pending, q)
		if err != nil {
			return nil, nil, nil, err
		}
		for id := range matches {
			search[id] = true
		}
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Version > groups[j].Version })
	return groups, search, states, nil
}
func notificationVisible(ctx context.Context, s *svc.ServiceContext, groups []notifications.Group) ([]notifications.Group, error) {
	return notificationVisibleMode(ctx, s, groups, false)
}
func notificationVisibleForSummary(ctx context.Context, s *svc.ServiceContext, groups []notifications.Group) ([]notifications.Group, error) {
	return notificationVisibleMode(ctx, s, groups, true)
}
func notificationVisibleMode(ctx context.Context, s *svc.ServiceContext, groups []notifications.Group, summary bool) ([]notifications.Group, error) {
	items := make([]logic.ActivityMentionInboxItem, 0, len(groups))
	for _, g := range groups {
		items = append(items, logic.ActivityMentionInboxItem{ID: g.LatestID, ObjectType: g.ObjectType, ObjectID: g.ObjectID})
	}
	reader := &workbenchObjectReader{service: s, permissionOnly: summary, displayOnly: !summary}
	if summary {
		if err := reader.prefetchSummary(ctx, groups); err != nil {
			return nil, err
		}
	}
	visible, err := visibleWorkbenchActivityObjectsWithReader(ctx, s, items, reader)
	if err != nil {
		return nil, err
	}
	// Summary uses exactly the same live object permissions. Display hydration is
	// only needed there when it also applies the configured excluded-space rule.
	needHydration := !summary || len(s.ConfPtr().WorkbenchExcludedSpaceIDs()) > 0
	var hydration map[string]activityMentionHydration
	if needHydration {
		hydration, err = loadActivityMentionHydrationWithReader(ctx, s, items, visible, reader)
		if err != nil {
			return nil, err
		}
	}
	if !summary {
		if _, ok := s.WorkItemsModel.(notificationTaskModel); ok {
			for key, h := range hydration {
				if h.ObjectType == "task" {
					h.ObjectNo = reader.taskNumbers[h.ObjectID]
					hydration[key] = h
				}
			}
		} else if err := hydrateNotificationTaskNumbers(ctx, s.DefaultDB, hydration); err != nil {
			return nil, err
		}
	}
	out := make([]notifications.Group, 0, len(groups))
	missionCache := map[string]*types.MissionData{}
	for _, g := range groups {
		if g.ObjectType == "mission" {
			mission, ok := missionCache[g.ObjectID]
			if !ok {
				mission, err = logic.NewMissionService(ctx, s).Get(g.ObjectID)
				if err != nil {
					if errors.Is(err, model.ErrMissionNotFound) || errors.Is(err, logic.ErrMissionPermissionDenied) || errors.Is(err, logic.ErrActivityForbidden) || strings.Contains(strings.ToLower(err.Error()), "forbidden") {
						missionCache[g.ObjectID] = nil
						continue
					}
					return nil, err
				}
				missionCache[g.ObjectID] = mission
			}
			if mission == nil {
				continue
			}
			if !summary {
				g.ObjectTitle = mission.Title
				g.ObjectNo = mission.MissionNo
				g.SpaceID = mission.SpaceID
			}
		} else {
			key := activityMentionObjectKey(g.ObjectType, g.ObjectID)
			h, ok := hydration[key]
			if !visible[key] || (needHydration && !ok) {
				continue
			}
			if !summary {
				g = hydrateNotificationGroup(g, h)
			}
		}
		out = append(out, g)
	}
	return out, nil
}

func hydrateNotificationGroup(g notifications.Group, h activityMentionHydration) notifications.Group {
	g.ObjectTitle = h.ObjectTitle
	g.ObjectNo = h.ObjectNo
	g.ContextLabel = h.ContextLabel
	g.ProjectName = h.ContextLabel
	g.RequirementID = h.RequirementID
	g.RequirementTitle = h.RequirementTitle
	g.RequirementNo = h.RequirementNo
	g.SpaceID = h.SpaceID
	g.ProjectID = h.ProjectID
	return g
}

// WorkItems' shared model omits its generated display number. Load it once for
// visible, hydrated tasks without changing model inserts or querying per row.
func hydrateNotificationTaskNumbers(ctx context.Context, db *gorm.DB, hydration map[string]activityMentionHydration) error {
	if db == nil {
		return nil
	}
	ids := make([]string, 0)
	for _, h := range hydration {
		if h.ObjectType == "task" {
			ids = append(ids, h.ObjectID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	sort.Strings(ids)
	var rows []struct {
		ID         string
		WorkItemNo sql.NullString
	}
	if err := db.WithContext(ctx).Table("work_items").Select("id, work_item_no").Where("id IN ? AND deleted_at IS NULL", ids).Scan(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		key := activityMentionObjectKey("task", row.ID)
		h := hydration[key]
		h.ObjectNo = strings.TrimSpace(row.WorkItemNo.String)
		hydration[key] = h
	}
	return nil
}
