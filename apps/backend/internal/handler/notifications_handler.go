// @description Notification HTTP queries, snapshot pagination and personal state actions.
package handler

import (
	"context"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
	"net/http"
	"strconv"
	"strings"
)

func notificationError(r *http.Request, w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, notifications.ErrInvalidPage):
		writeLifecycleError(r, w, 400, err.Error())
	case errors.Is(err, notifications.ErrConflict), errors.Is(err, notifications.ErrExpired):
		writeLifecycleCause(r, w, 409, err)
	case errors.Is(err, logic.ErrActivityNotFound):
		writeLifecycleError(r, w, 404, "消息已删除或无权访问")
	case errors.Is(err, logic.ErrActivityForbidden):
		writeLifecycleError(r, w, 403, "暂无权限处理此消息")
	case errors.Is(err, logic.ErrActivityStoreNotConfigured):
		writeLifecycleError(r, w, 503, "消息服务暂不可用，请稍后重试")
	default:
		writeLifecycleInternalError(r, w, err)
	}
}
func notificationContext(r *http.Request, s *svc.ServiceContext) (context.Context, string, error) {
	user, err := resolveWorkbenchUserID(r, s)
	return notifications.WithWindow(workbenchRequestContext(r, user)), user, err
}
func notificationRevision(groups []notifications.Group) string {
	parts := []string{}
	for _, g := range groups {
		parts = append(parts, fmt.Sprintf("%s:%s:%d", g.ID, g.Version, g.ContentRevision))
	}
	return notifications.Key(parts...)
}
func ListNotificationsHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, user, err := notificationContext(r, s)
		if err != nil {
			notificationError(r, w, err)
			return
		}
		values := r.URL.Query()
		ctx = context.WithValue(ctx, includeAnnouncementsKey{}, values.Get("includeAnnouncements") == "true")
		filters, err := notifications.ParseFilters(values)
		if err != nil {
			writeLifecycleError(r, w, 400, err.Error())
			return
		}
		summary := strings.HasSuffix(r.URL.Path, "/summary")
		if !summary && values.Get("pageOnly") == "true" {
			notificationSnapshotPage(r, w, ctx, s, user)
			return
		}
		groups, matches, err := notificationLoadMode(ctx, s, user, filters.Query, summary)
		if err != nil {
			notificationError(r, w, err)
			return
		}
		unread := 0
		hasRecentUnread := false
		cutoff := notifications.Version(notifications.IndicatorWindowStart(ctx), 0, "")
		for _, g := range groups {
			if g.Unread && !g.Archived {
				unread++
				hasRecentUnread = hasRecentUnread || g.HasUnreadSince(cutoff)
			}
		}
		revision := notificationRevision(groups)
		if summary {
			writeLifecycleSuccess(r, w, 200, map[string]any{"unreadCount": unread, "revision": revision, "hasRecentUnread": hasRecentUnread})
			return
		}
		filtered, counts := filters.Apply(groups, matches)
		// Tab badges count unread conversations across categories, before pagination.
		// Retain the existing list counts, membership and snapshot semantics.
		unreadFilters := filters
		unreadFilters.Unread = true
		_, unreadCounts := unreadFilters.Apply(groups, matches)
		store := notifications.Store{DB: s.MongoDB}
		var snap notifications.Snapshot
		if token := values.Get("snapshotToken"); token != "" {
			snap, err = store.LoadSnapshot(ctx, user, token)
			if err != nil {
				notificationError(r, w, err)
				return
			}

		} else {
			snap, err = store.Snapshot(ctx, user, filtered)
			if err != nil {
				notificationError(r, w, err)
				return
			}
		}
		offset := 0
		if raw := values.Get("cursor"); raw != "" {
			offset, err = strconv.Atoi(raw)
			if err != nil {
				writeLifecycleError(r, w, 400, "分页位置无效")
				return
			}
		}
		page, total, nextOffset, err := notifications.SnapshotPage(snap.Items, groups, offset, 50)
		if err != nil {
			writeLifecycleError(r, w, 400, err.Error())
			return
		}
		next := ""
		if nextOffset > 0 {
			next = strconv.Itoa(nextOffset)
		}

		projects := map[string]string{}
		authors := map[string]string{}
		for _, g := range groups {
			if g.AuthorID != "" {
				authors[g.AuthorID] = g.Author
			}
			if g.ProjectID != "" {
				projects[g.ProjectID] = g.ContextLabel
			}
		}
		writeLifecycleSuccess(r, w, 200, map[string]any{"items": notificationPublicGroups(page), "total": total, "counts": counts, "unreadCounts": unreadCounts, "unreadCount": unread, "hasRecentUnread": hasRecentUnread, "snapshotToken": snap.ID, "revision": revision, "nextCursor": next, "projects": projects, "authors": authors})
	}
}

// Load-more consumes only items and the next cursor. Full list requests still
// compute live counts/options/revision exactly as before; do not reuse snapshot
// permission results or frozen counters to fake those global statistics.
func notificationSnapshotPage(r *http.Request, w http.ResponseWriter, ctx context.Context, s *svc.ServiceContext, user string) {
	values := r.URL.Query()
	token := values.Get("snapshotToken")
	offset := 0
	var err error
	if raw := values.Get("cursor"); raw != "" {
		offset, err = strconv.Atoi(raw)
	}
	if token == "" || err != nil || offset < 0 {
		writeLifecycleError(r, w, 400, "分页位置无效")
		return
	}
	if s.MongoDB == nil {
		notificationError(r, w, logic.ErrActivityStoreNotConfigured)
		return
	}
	snap, err := (notifications.Store{DB: s.MongoDB}).LoadSnapshotRange(ctx, user, token, offset, 50)
	if err != nil {
		notificationError(r, w, err)
		return
	}
	if offset > snap.Total {
		writeLifecycleError(r, w, 400, "分页位置无效")
		return
	}
	end := min(offset+50, snap.Total)
	saved := snap.Items
	live := []notifications.Group{}
	if len(saved) > 0 {
		targets := make([]notifications.Target, 0, len(saved))
		for _, g := range saved {
			targets = append(targets, notifications.Target{ID: g.ID, Version: g.Version})
		}
		// Search and filters selected the snapshot membership already. As with the
		// original SnapshotPage, do not re-filter/refill slots after edits or actions.
		live, _, _, err = notificationLoadTargetScopes(ctx, s, user, "", false, targets, saved)
		if err != nil {
			notificationError(r, w, err)
			return
		}
	}
	page, _, _, err := notifications.SnapshotPage(saved, live, 0, 50)
	if err != nil {
		notificationError(r, w, err)
		return
	}
	next := ""
	if end < snap.Total {
		next = strconv.Itoa(end)
	}
	writeLifecycleSuccess(r, w, 200, map[string]any{"items": notificationPublicGroups(page), "nextCursor": next})
}

func notificationFind(ctx context.Context, s *svc.ServiceContext, user, id string, versions ...string) (notifications.Group, error) {
	version := ""
	if len(versions) > 0 {
		version = versions[0]
	}
	groups, _, _, err := notificationLoadTargets(ctx, s, user, "", false, []notifications.Target{{ID: id, Version: version}})
	if err != nil {
		return notifications.Group{}, err
	}
	for _, g := range groups {
		if g.ID == id {
			return g, nil
		}
	}
	return notifications.Group{}, logic.ErrActivityNotFound
}
func GetNotificationHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, user, err := notificationContext(r, s)
		if err != nil {
			notificationError(r, w, err)
			return
		}
		var path struct {
			ID string `path:"id"`
		}
		if err = httpx.ParsePath(r, &path); err != nil {
			writeLifecycleError(r, w, 400, "消息标识无效")
			return
		}
		id, err := notificationInternalID(path.ID, r.URL.Query().Get("kind"))
		if err != nil {
			writeLifecycleError(r, w, 400, err.Error())
			return
		}
		g, err := notificationFind(ctx, s, user, id, r.URL.Query().Get("sourceVersion"))
		if err != nil {
			notificationError(r, w, err)
			return
		}
		if g.Kind == "task_urge" {
			writeLifecycleSuccess(r, w, 200, logic.NotificationDetail{Group: notificationPublicGroup(g), Items: []types.ActivityTimelineItem{}, Replies: []types.ActivityReply{}})
			return
		}
		if g.Kind == "announcement" {
			announcementNotificationDetail(w, r, ctx, s, user, g)
			return
		}
		detail, err := logic.NewActivityLogic(ctx, s).NotificationDetail(g, r.URL.Query().Get("cursor"))
		if err != nil {
			notificationError(r, w, err)
			return
		}
		detail.Group = notificationPublicGroup(detail.Group)
		writeLifecycleSuccess(r, w, 200, detail)
	}
}

type notificationActionRequest struct {
	Action          string                 `json:"action"`
	OperationID     string                 `json:"operationId"`
	SnapshotToken   string                 `json:"snapshotToken"`
	Targets         []notifications.Target `json:"targets"`
	UndoOperationID string                 `json:"undoOperationId"`
}

func NotificationActionsHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, user, err := notificationContext(r, s)
		if err != nil {
			notificationError(r, w, err)
			return
		}
		var req notificationActionRequest
		if err = decodeJSONBody(r, &req); err != nil || len(req.OperationID) < 8 || len(req.OperationID) > 100 || len(req.Targets) > notifications.MaxGroups {
			writeLifecycleError(r, w, 400, "消息操作参数无效")
			return
		}
		if req.Action != "read" && req.Action != "unread" && req.Action != "archive" && req.Action != "restore" && req.Action != "undo" {
			writeLifecycleError(r, w, 400, "消息操作无效")
			return
		}
		if s.MongoDB == nil || s.DefaultDB == nil {
			notificationError(r, w, logic.ErrActivityStoreNotConfigured)
			return
		}
		store := notifications.Store{DB: s.MongoDB}
		if req.SnapshotToken != "" {
			if req.Action != "read" || len(req.Targets) != 0 {
				writeLifecycleError(r, w, 400, "列表快照仅用于全部已读")
				return
			}
			snap, err := store.LoadSnapshot(ctx, user, req.SnapshotToken)
			if err != nil {
				notificationError(r, w, err)
				return
			}
			for _, g := range snap.Items {
				req.Targets = append(req.Targets, g.Target())
			}
		}
		for i := range req.Targets {
			id, err := notificationInternalID(req.Targets[i].ID, req.Targets[i].Kind)
			if err != nil {
				writeLifecycleError(r, w, 400, err.Error())
				return
			}
			req.Targets[i].ID = id
		}
		targets := req.Targets
		if targets == nil {
			targets = []notifications.Target{}
		}
		groups, _, states, err := notificationLoadTargets(ctx, s, user, "", false, targets)
		if err != nil {
			notificationError(r, w, err)
			return
		}
		results, err := applyNotificationActions(ctx, user, req, groups, states, store.Save)
		if err != nil {
			notificationError(r, w, err)
			return
		}
		for i := range results {
			results[i].ID, results[i].Kind = notificationPublicID(results[i].ID)
			if results[i].Group != nil {
				g := notificationPublicGroup(*results[i].Group)
				results[i].Group = &g
			}
		}
		writeLifecycleSuccess(r, w, 200, map[string]any{"operationId": req.OperationID, "results": results})
	}
}
func ReplyNotificationHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, user, err := notificationContext(r, s)
		if err != nil {
			notificationError(r, w, err)
			return
		}
		var path struct {
			ID string `path:"id"`
		}
		if err = httpx.ParsePath(r, &path); err != nil {
			writeLifecycleError(r, w, 400, "消息标识无效")
			return
		}
		var req struct {
			types.CreateActivityReplyRequest
			TargetID   string `json:"targetId"`
			TargetType string `json:"targetType"`
		}
		if err = decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, 400, "回复参数无效")
			return
		}
		id, err := notificationInternalID(path.ID, r.URL.Query().Get("kind"))
		if err != nil {
			writeLifecycleError(r, w, 400, err.Error())
			return
		}
		g, err := notificationFind(ctx, s, user, id, r.URL.Query().Get("sourceVersion"))
		if err != nil {
			notificationError(r, w, err)
			return
		}
		if g.Kind == "task_urge" {
			writeLifecycleError(r, w, 400, "催办消息不支持此操作，请前往任务处理")
			return
		}
		if g.Kind == "announcement" {
			writeLifecycleError(r, w, 404, "公告不支持此操作")
			return
		}
		reply, err := logic.NewActivityLogic(ctx, s).ReplyToNotification(g, req.TargetType, req.TargetID, &req.CreateActivityReplyRequest)
		if err != nil {
			writeActivityError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, 201, map[string]any{"reply": reply})
	}
}

func NotificationAttachmentHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, user, err := notificationContext(r, s)
		if err != nil {
			notificationError(r, w, err)
			return
		}
		var path struct {
			ID           string `path:"id"`
			AttachmentID string `path:"attachmentId"`
		}
		if err = httpx.ParsePath(r, &path); err != nil {
			writeLifecycleError(r, w, 400, "附件标识无效")
			return
		}
		id, err := notificationInternalID(path.ID, r.URL.Query().Get("kind"))
		if err != nil {
			writeLifecycleError(r, w, 400, err.Error())
			return
		}
		g, err := notificationFind(ctx, s, user, id, r.URL.Query().Get("sourceVersion"))
		if err != nil {
			notificationError(r, w, err)
			return
		}
		if g.Kind == "task_urge" {
			writeLifecycleError(r, w, 400, "催办消息不支持此操作，请前往任务处理")
			return
		}
		if g.Kind == "announcement" {
			writeLifecycleError(r, w, 404, "公告不支持此操作")
			return
		}
		url, err := logic.NewActivityLogic(ctx, s).NotificationAttachment(g, path.AttachmentID)
		if err != nil {
			notificationError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, 200, types.ActivityAttachmentURLResponse{URL: url})
	}
}

func NotificationReportsHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, user, err := notificationContext(r, s)
		if err != nil {
			notificationError(r, w, err)
			return
		}
		var path struct {
			ID string `path:"id"`
		}
		if err = httpx.ParsePath(r, &path); err != nil {
			writeLifecycleError(r, w, 400, "消息标识无效")
			return
		}
		id, err := notificationInternalID(path.ID, r.URL.Query().Get("kind"))
		if err != nil {
			writeLifecycleError(r, w, 400, err.Error())
			return
		}
		g, err := notificationFind(ctx, s, user, id, r.URL.Query().Get("sourceVersion"))
		if err != nil {
			notificationError(r, w, err)
			return
		}
		if g.Kind == "task_urge" {
			writeLifecycleError(r, w, 400, "催办消息不支持此操作，请前往任务处理")
			return
		}
		if g.Kind == "announcement" {
			writeLifecycleError(r, w, 404, "公告不支持此操作")
			return
		}
		reports, err := logic.NewActivityLogic(ctx, s).NotificationReports(g, r.URL.Query().Get("cursor"))
		if err != nil {
			writeActivityError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, 200, reports)
	}
}
