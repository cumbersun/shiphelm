package logic

import (
	"context"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/types"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"golang.org/x/sync/errgroup"
	"regexp"
	"sort"
	"strings"
	"time"
)

func notificationIsAbee(doc activityCommentDocument) bool {
	return doc.Author.Type == "system" && doc.Author.ID == "abee" && doc.Origin != nil &&
		(doc.Origin.Type == "task_progress_comment" || doc.Origin.Type == "task_progress_daily" || doc.Origin.Type == "bug_progress")
}
func notificationGroupFromDocument(doc activityCommentDocument) notifications.Group {
	root, kind := doc.ID, doc.ItemType
	if doc.ItemType == "reply" {
		root, kind = doc.ParentItemID, doc.ParentItemType
	}
	category := "collaboration"
	groupRoot := root
	if notificationIsAbee(doc) {
		category = "abee"
		groupRoot = ""
	}
	preview := []rune(activityMentionInboxContent(doc))
	if len(preview) > 240 {
		preview = preview[:240]
	}
	return notifications.Group{ID: notifications.Key(category, doc.ObjectType, doc.ObjectID, groupRoot), Category: category, ObjectType: doc.ObjectType, ObjectID: doc.ObjectID, RootID: root, RootType: kind, LatestID: doc.ID, LatestType: doc.ItemType, Author: doc.Author.Name, AuthorID: doc.Author.ID, AvatarURL: doc.Author.AvatarURL, Preview: string(preview), At: doc.OccurredAt.UnixMilli(), Version: notificationDocumentVersion(doc.OccurredAt, doc.Sequence, doc.ID)}
}
func notificationSourceFilter(user string, roots []string, tasks, bugs []string) bson.M {
	// Explicit mentions are always eligible, including self mentions. Only implicit
	// reply notifications suppress the current user's own activity.
	branches := bson.A{bson.M{"mentions.user_id": user}, bson.M{"item_type": "reply", "reply_to_author.id": user, "author.id": bson.M{"$ne": user}}}
	if len(roots) > 0 {
		branches = append(branches, bson.M{"item_type": "reply", "parent_item_id": bson.M{"$in": roots}, "reply_to_item_id": bson.M{"$in": bson.A{nil, ""}}, "author.id": bson.M{"$ne": user}})
	}
	if len(tasks) > 0 {
		branches = append(branches, bson.M{"object_type": "task", "object_id": bson.M{"$in": tasks}, "author.type": "system", "author.id": "abee", "origin.type": bson.M{"$in": bson.A{"task_progress_comment", "task_progress_daily"}}})
	}
	if len(bugs) > 0 {
		branches = append(branches, bson.M{"object_type": "bug", "object_id": bson.M{"$in": bugs}, "author.type": "system", "author.id": "abee", "origin.type": "bug_progress"})
	}
	return bson.M{"$and": bson.A{bson.M{"$or": bson.A{bson.M{"reply_request_hash": bson.M{"$exists": false}}, bson.M{"reply_ready": true}}}}, "object_type": bson.M{"$in": bson.A{"requirement", "task", "project", "bug", "mission", "feedback"}}, "item_type": bson.M{"$in": bson.A{"comment", "topic", "reply"}}, "deleted_at": bson.M{"$exists": false}, "publish_ready": bson.M{"$ne": false}, "$or": branches}
}

// Aggregate at the source: transfer one header per conversation, not every historical comment.
// No notification/body dual-write or background replication is necessary for this read model.
func (l *ActivityLogic) NotificationGroups(user string, legacyReadIDs []string) ([]notifications.Group, error) {
	return l.notificationGroups(user, legacyReadIDs, false)
}

// NotificationSummaryGroups retains event versions and read holes, without loading
// comment bodies, attachment metadata or display fields for the sidebar counter.
func (l *ActivityLogic) NotificationSummaryGroups(user string, legacyReadIDs []string) ([]notifications.Group, error) {
	return l.notificationGroups(user, legacyReadIDs, true)
}

func (l *ActivityLogic) notificationGroups(user string, legacyReadIDs []string, summary bool) ([]notifications.Group, error) {
	roots, tasks, bugs, err := l.notificationMembership(user)
	if err != nil {
		return nil, err
	}
	return l.aggregateNotificationGroups(notificationAggregationPipeline(user, legacyReadIDs, roots, tasks, bugs, summary, notifications.WindowStart(l.ctx)))
}

func (l *ActivityLogic) notificationMembership(user string) (roots, tasks, bugs []string, err error) {
	if l.svcCtx == nil || l.svcCtx.MongoDB == nil {
		return nil, nil, nil, ErrActivityStoreNotConfigured
	}
	loadRoots := func(ctx context.Context) error {
		raw, err := l.svcCtx.MongoDB.Collection(activityCommentsCollection).Distinct(ctx, "id", bson.M{"author.id": user, "item_type": bson.M{"$in": bson.A{"comment", "topic"}}, "deleted_at": bson.M{"$exists": false}, "publish_ready": bson.M{"$ne": false}})
		if err != nil {
			return err
		}
		for _, id := range raw {
			if id, ok := id.(string); ok {
				roots = append(roots, id)
			}
		}
		return nil
	}
	// Independent source membership reads share one bounded request context.
	// Keep writes to the three result slices disjoint; aggregate only after Wait.
	jobs, ctx := errgroup.WithContext(l.ctx)
	jobs.SetLimit(3)
	reader := NewActivityLogic(ctx, l.svcCtx)
	jobs.Go(func() error { return loadRoots(ctx) })
	jobs.Go(func() error { var err error; tasks, err = reader.workbenchInboxAssignedTaskIDs(user); return err })
	jobs.Go(func() error { var err error; bugs, err = reader.workbenchInboxAssignedBugIDs(user); return err })
	if err := jobs.Wait(); err != nil {
		return nil, nil, nil, err
	}
	return roots, tasks, bugs, nil
}

func notificationSourcePipeline(user string, roots, tasks, bugs []string, start time.Time) mongo.Pipeline {
	// Separate Abee task/Bug queries so Mongo can use each object's selective
	// index, rather than scan every Abee document for one arm of a mixed OR.
	personal := notificationSourceFilter(user, roots, nil, nil)
	personal["occurred_at"] = bson.M{"$gte": start}
	all := notificationSourceFilter(user, roots, tasks, bugs)["$or"].(bson.A)
	personalCount := len(personal["$or"].(bson.A))
	assigned := all[personalCount:]
	if len(assigned) > 0 {
		// A report may also @mention/reply to its recipient. Partition at the source
		// so it contributes once to count, latest and unread, exactly like the old OR.
		personal["$nor"] = assigned
	}
	pipeline := mongo.Pipeline{{{Key: "$match", Value: personal}}}
	for _, branch := range assigned {
		filter := notificationSourceFilter(user, nil, nil, nil)
		filter["$or"] = bson.A{branch}
		filter["occurred_at"] = bson.M{"$gte": start}
		pipeline = append(pipeline, bson.D{{Key: "$unionWith", Value: bson.M{"coll": activityCommentsCollection, "pipeline": mongo.Pipeline{{{Key: "$match", Value: filter}}}}}})
	}
	return pipeline
}

func notificationGrouping(user string, legacyReadIDs []string) (abee, root, read bson.M) {
	if legacyReadIDs == nil {
		legacyReadIDs = []string{}
	}
	abee = bson.M{"$and": bson.A{bson.M{"$eq": bson.A{"$author.type", "system"}}, bson.M{"$eq": bson.A{"$author.id", "abee"}}, bson.M{"$in": bson.A{"$origin.type", bson.A{"task_progress_comment", "task_progress_daily", "bug_progress"}}}}}
	root = bson.M{"$cond": bson.A{bson.M{"$eq": bson.A{"$item_type", "reply"}}, "$parent_item_id", "$id"}}
	read = bson.M{"$or": bson.A{bson.M{"$in": bson.A{user, bson.M{"$ifNull": bson.A{"$workbench_read_by", bson.A{}}}}}, bson.M{"$in": bson.A{"$id", legacyReadIDs}}}}
	return abee, root, read
}

func notificationAggregationPipeline(user string, legacyReadIDs, roots, tasks, bugs []string, summary bool, starts ...time.Time) mongo.Pipeline {
	start := notifications.WindowStart(context.Background())
	if len(starts) > 0 {
		start = starts[0]
	}
	pipeline := notificationSourcePipeline(user, roots, tasks, bugs, start)
	if summary {
		pipeline = append(pipeline, bson.D{{Key: "$project", Value: bson.M{"id": 1, "object_type": 1, "object_id": 1, "item_type": 1, "parent_item_id": 1, "parent_item_type": 1, "occurred_at": 1, "sequence": 1, "author.id": 1, "author.type": 1, "origin.type": 1, "workbench_read_by": 1, "mentions.user_id": 1, "reply_to_author.id": 1, "reply_to_item_id": 1}}})
	} else {
		// Sorting/grouping needs no rich document, attachments or AI metadata.
		pipeline = append(pipeline, bson.D{{Key: "$project", Value: bson.M{"id": 1, "object_type": 1, "object_id": 1, "item_type": 1, "parent_item_id": 1, "parent_item_type": 1, "occurred_at": 1, "sequence": 1, "author": 1, "origin.type": 1, "workbench_read_by": 1, "mentions.user_id": 1, "reply_to_author.id": 1, "reply_to_item_id": 1, "content.raw": 1, "title": 1}}})
	}
	abee, root, read := notificationGrouping(user, legacyReadIDs)
	// Presentation only: classify the latest eligible event using the same
	// recipient facts as the source filter. Never use this value for eligibility,
	// grouping, state versions or counts. Explicit @ takes precedence over reply.
	if roots == nil {
		roots = []string{}
	}
	mention := bson.M{"$in": bson.A{user, bson.M{"$ifNull": bson.A{"$mentions.user_id", bson.A{}}}}}
	reply := bson.M{"$and": bson.A{
		bson.M{"$eq": bson.A{"$item_type", "reply"}}, bson.M{"$ne": bson.A{"$author.id", user}},
		bson.M{"$or": bson.A{
			bson.M{"$eq": bson.A{"$reply_to_author.id", user}},
			bson.M{"$and": bson.A{bson.M{"$in": bson.A{"$parent_item_id", roots}}, bson.M{"$eq": bson.A{bson.M{"$ifNull": bson.A{"$reply_to_item_id", ""}}, ""}}}},
		}},
	}}
	reason := bson.M{"$switch": bson.M{"branches": bson.A{
		bson.M{"case": abee, "then": "report"}, bson.M{"case": mention, "then": "mention"}, bson.M{"case": reply, "then": "reply"},
	}, "default": "discussion"}}
	// The first unread document is selected separately to preserve holes in legacy read history.
	pipeline = append(pipeline, mongo.Pipeline{
		{{Key: "$set", Value: bson.M{"notification_category": bson.M{"$cond": bson.A{abee, "abee", "collaboration"}}, "notification_root": bson.M{"$cond": bson.A{abee, "", root}}, "notification_read": read}}},
		{{Key: "$sort", Value: bson.D{{Key: "occurred_at", Value: -1}, {Key: "sequence", Value: -1}, {Key: "id", Value: -1}}}},
		{{Key: "$group", Value: bson.M{"_id": bson.M{"category": "$notification_category", "objectType": "$object_type", "objectId": "$object_id", "root": "$notification_root"}, "latest": bson.M{"$first": "$$ROOT"}, "reason": bson.M{"$first": reason}, "count": bson.M{"$sum": 1}, "unread": bson.M{"$max": bson.M{"$cond": bson.A{"$notification_read", nil, bson.D{{Key: "at", Value: "$occurred_at"}, {Key: "sequence", Value: "$sequence"}, {Key: "id", Value: "$id"}}}}}}}},
	}...)
	// Trim exactly Go's Unicode White Space set, then truncate by code point.
	// Do this after grouping, and do not trim again after truncation: a space at
	// character 240 is part of the existing preview. Full text stays at the source.
	projection := bson.M{"_id": 0, "latest.id": 1, "latest.object_type": 1, "latest.object_id": 1, "latest.item_type": 1, "latest.parent_item_id": 1, "latest.parent_item_type": 1, "latest.occurred_at": 1, "latest.sequence": 1, "latest.author": 1, "latest.origin": 1, "count": 1, "reason": 1, "unread": 1}
	if !summary {
		trim := func(field string) bson.M {
			return bson.M{"$trim": bson.M{"input": bson.M{"$ifNull": bson.A{field, ""}}, "chars": "\t\n\v\f\r \u0085\u00a0\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000"}}
		}
		projection["preview"] = bson.M{"$let": bson.M{"vars": bson.M{"body": trim("$latest.content.raw")}, "in": bson.M{"$substrCP": bson.A{bson.M{"$cond": bson.A{bson.M{"$ne": bson.A{"$$body", ""}}, "$$body", trim("$latest.title")}}, 0, 240}}}}
	}
	pipeline = append(pipeline, bson.D{{Key: "$project", Value: projection}})
	return pipeline
}

func (l *ActivityLogic) aggregateNotificationGroups(pipeline mongo.Pipeline) ([]notifications.Group, error) {
	cur, err := l.svcCtx.MongoDB.Collection(activityCommentsCollection).Aggregate(l.ctx, pipeline, options.Aggregate().SetAllowDiskUse(true))
	if err != nil {
		return nil, err
	}
	defer cur.Close(l.ctx)
	out := make([]notifications.Group, 0)
	for cur.Next(l.ctx) {
		var row struct {
			Latest  activityCommentDocument `bson:"latest"`
			Count   int                     `bson:"count"`
			Reason  string                  `bson:"reason"`
			Preview *string                 `bson:"preview"`
			Unread  *struct {
				At       interface{}   `bson:"-"`
				Date     bson.RawValue `bson:"at"`
				Sequence int64         `bson:"sequence"`
				ID       string        `bson:"id"`
			} `bson:"unread"`
		}
		if err = cur.Decode(&row); err != nil {
			return nil, err
		}
		g := notificationGroupFromDocument(row.Latest)
		g.Count = row.Count
		g.Reason = row.Reason
		if row.Preview != nil {
			g.Preview = *row.Preview
		}
		if row.Unread != nil {
			g.UnreadVersion = notificationDocumentVersion(row.Unread.Date.Time(), row.Unread.Sequence, row.Unread.ID)
		}
		out = append(out, g)
	}
	return out, cur.Err()
}

// Search entire conversations, including ordinary replies that did not notify this user.
// Each union branch has an indexed object/thread scope before applying the literal
// substring match. Deduplicate in Mongo so long histories return conversation keys,
// not every matching document. Eligibility and permissions are checked by the caller.
func (l *ActivityLogic) SearchNotificationGroups(groups []notifications.Group, q string) (map[string]bool, error) {
	found := map[string]bool{}
	if len(groups) == 0 {
		return found, nil
	}
	roots := map[string]string{}
	abee := map[string]string{}
	abeeObjects := map[string][]string{}
	rootObjects := map[string][]string{}
	rootIDsByType := map[string][]string{}
	rootIDs := []string{}
	for _, g := range groups {
		if g.Category == "abee" {
			abee[g.ObjectType+":"+g.ObjectID] = g.ID
			abeeObjects[g.ObjectType] = append(abeeObjects[g.ObjectType], g.ObjectID)
		} else {
			roots[g.RootID] = g.ID
			rootIDs = append(rootIDs, g.RootID)
			rootObjects[g.ObjectType] = append(rootObjects[g.ObjectType], g.ObjectID)
			rootIDsByType[g.ObjectType] = append(rootIDsByType[g.ObjectType], g.RootID)
		}
	}
	regex := bson.M{"$regex": regexp.QuoteMeta(q), "$options": "i"}
	text := bson.M{"$or": bson.A{bson.M{"content.raw": regex}, bson.M{"title": regex}, bson.M{"task_progress.reasonText": regex}, bson.M{"task_progress.actionText": regex}}}
	var pipeline mongo.Pipeline
	appendBranch := func(scope bson.M, kind, key string) {
		scope["deleted_at"] = bson.M{"$exists": false}
		scope["publish_ready"] = bson.M{"$ne": false}
		scope["occurred_at"] = bson.M{"$gte": notifications.WindowStart(l.ctx)}
		scope["$and"] = bson.A{text}
		branch := mongo.Pipeline{
			{{Key: "$match", Value: scope}},
			{{Key: "$group", Value: bson.M{"_id": bson.M{"kind": kind, "id": key}}}},
		}
		if len(pipeline) == 0 {
			pipeline = branch
		} else {
			pipeline = append(pipeline, bson.D{{Key: "$unionWith", Value: bson.M{"coll": activityCommentsCollection, "pipeline": branch}}})
		}
	}
	// Stable order makes query diagnostics and regression comparisons reproducible.
	sortedTypes := func(objects map[string][]string) []string {
		types := make([]string, 0, len(objects))
		for typ := range objects {
			types = append(types, typ)
		}
		sort.Strings(types)
		return types
	}
	for _, typ := range sortedTypes(abeeObjects) {
		appendBranch(bson.M{"object_type": typ, "object_id": bson.M{"$in": abeeObjects[typ]}, "author.type": "system", "author.id": "abee", "origin.type": bson.M{"$in": bson.A{"task_progress_comment", "task_progress_daily", "bug_progress"}}}, "abee:"+typ, "$object_id")
	}
	for _, typ := range sortedTypes(rootObjects) {
		// id has no standalone index in existing deployments. Bound the root lookup
		// by its already authorized object to use the shared object timeline index.
		appendBranch(bson.M{"object_type": typ, "object_id": bson.M{"$in": rootObjects[typ]}, "id": bson.M{"$in": rootIDsByType[typ]}}, "root", "$id")
	}
	if len(rootIDs) > 0 {
		appendBranch(bson.M{"parent_item_id": bson.M{"$in": rootIDs}}, "root", "$parent_item_id")
	}
	pipeline = append(pipeline, bson.D{{Key: "$group", Value: bson.M{"_id": "$_id"}}})
	cur, err := l.svcCtx.MongoDB.Collection(activityCommentsCollection).Aggregate(l.ctx, pipeline)
	if err != nil {
		return nil, err
	}
	defer cur.Close(l.ctx)
	for cur.Next(l.ctx) {
		var row struct {
			Key struct {
				Kind string `bson:"kind"`
				ID   string `bson:"id"`
			} `bson:"_id"`
		}
		if err := cur.Decode(&row); err != nil {
			return nil, err
		}
		id := roots[row.Key.ID]
		if row.Key.Kind != "root" {
			id = abee[strings.TrimPrefix(row.Key.Kind, "abee:")+":"+row.Key.ID]
		}
		if id != "" {
			found[id] = true
		}
	}
	if err := cur.Err(); err != nil {
		return nil, err
	}
	return found, nil
}

type NotificationDetail struct {
	Group           notifications.Group          `json:"group"`
	Items           []types.ActivityTimelineItem `json:"items"`
	Replies         []types.ActivityReply        `json:"replies"`
	NextCursor      string                       `json:"nextCursor,omitempty"`
	HasMore         bool                         `json:"hasMore"`
	CanReply        bool                         `json:"canReply"`
	ReplyTargetID   string                       `json:"replyTargetId"`
	ReplyTargetType string                       `json:"replyTargetType"`
}

func (l *ActivityLogic) NotificationDetail(g notifications.Group, cursor string) (*NotificationDetail, error) {
	root, err := l.store.GetComment(l.ctx, g.RootType, g.RootID)
	if errors.Is(err, ErrActivityNotFound) && g.Legacy {
		return l.legacyNotificationDetail(g)
	}
	if err != nil {
		return nil, err
	}
	if root.ObjectType != g.ObjectType || root.ObjectID != g.ObjectID {
		return nil, ErrActivityForbidden
	}
	readOnly, err := l.feedbackActivityReadOnly(g.ObjectType, g.ObjectID)
	if err != nil {
		return nil, err
	}
	detail := &NotificationDetail{Group: g, Items: []types.ActivityTimelineItem{}, Replies: []types.ActivityReply{}, CanReply: !readOnly, ReplyTargetID: g.RootID, ReplyTargetType: g.RootType}
	if err = l.hydrateActivityAttachmentDocuments([]*activityCommentDocument{&root}); err != nil {
		return nil, err
	}
	if !root.OccurredAt.Before(notifications.WindowStart(l.ctx)) {
		detail.Items = append(detail.Items, commentDocumentToTimelineItem(root, l.currentUserID()))
	}
	// Include the notifying reply immediately so successful rendering acknowledges actual content.
	if g.LatestType == "reply" {
		target, err := l.store.GetComment(l.ctx, "reply", g.LatestID)
		if err != nil {
			return nil, err
		}
		if err = l.hydrateActivityAttachmentDocuments([]*activityCommentDocument{&target}); err != nil {
			return nil, err
		}
		detail.Replies = append(detail.Replies, commentDocumentToReply(target, l.currentUserID()))
		detail.ReplyTargetID = g.LatestID
		detail.ReplyTargetType = "reply"
	}
	replies, next, more, err := l.listRepliesPage(g.RootType, g.RootID, 50, cursor, notifications.WindowStart(l.ctx))
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, r := range detail.Replies {
		seen[r.ID] = true
	}
	for _, r := range replies {
		if !seen[r.ID] {
			detail.Replies = append(detail.Replies, r)
		}
	}
	detail.NextCursor = next
	detail.HasMore = more
	if readOnly {
		for i := range detail.Items {
			detail.Items[i].Permissions = types.ActivityItemPermissions{}
		}
		for i := range detail.Replies {
			detail.Replies[i].Permissions = types.ActivityItemPermissions{}
		}
	}
	return detail, nil
}

// Guard the reply target against cross-object/thread IDs before reusing Moments creation.
func (l *ActivityLogic) ReplyToNotification(g notifications.Group, kind, id string, req *types.CreateActivityReplyRequest) (*types.ActivityReply, error) {
	if g.Legacy {
		_, err := MigrateActivityComments(l.ctx, l.svcCtx, &types.ActivityCommentMigrationRequest{ObjectType: g.ObjectType, ObjectID: g.ObjectID})
		if err != nil {
			return nil, err
		}
	}
	thread, err := l.resolveReplyThread(kind, id)
	if err != nil {
		return nil, err
	}
	if thread.objectType != g.ObjectType || thread.objectID != g.ObjectID || (g.Category != "abee" && thread.rootID != g.RootID) {
		return nil, ErrActivityForbidden
	}
	if g.Category == "abee" {
		root, err := l.store.GetComment(l.ctx, thread.rootType, thread.rootID)
		if err != nil {
			return nil, err
		}
		if !notificationIsAbee(root) {
			return nil, ErrActivityForbidden
		}
	}
	if req.UserType != "" {
		return nil, ErrActivityForbidden
	}
	return l.CreateReply(kind, strings.TrimSpace(id), req)
}

func (l *ActivityLogic) NotificationAttachment(g notifications.Group, id string) (string, error) {
	if l.svcCtx.ActivityAttachmentsModel == nil {
		return "", ErrActivityStoreNotConfigured
	}
	attachment, err := l.svcCtx.ActivityAttachmentsModel.FindByID(l.ctx, id)
	if err != nil {
		return "", ErrActivityNotFound
	}
	doc, err := l.store.GetComment(l.ctx, attachment.ItemType, attachment.ItemID)
	if err != nil {
		return "", err
	}
	if doc.ObjectType != g.ObjectType || doc.ObjectID != g.ObjectID {
		return "", ErrActivityForbidden
	}
	if g.Category != "abee" && doc.ID != g.RootID && doc.ParentItemID != g.RootID {
		return "", ErrActivityForbidden
	}
	if g.Category == "abee" && !notificationIsAbee(doc) && doc.ParentItemID != g.RootID {
		return "", ErrActivityForbidden
	}
	return l.GetAttachmentDownload(id)
}

// Old comments stay readable before the historical migration has run. A reply
// migrates the owning object through the existing idempotent migration service.
func (l *ActivityLogic) legacyNotificationDetail(g notifications.Group) (*NotificationDetail, error) {
	var rows []activityCommentMigrationRow
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_comments").Where("entity_type = ? AND entity_id::text = ? AND deleted_at IS NULL AND (id::text = ? OR parent_id::text = ?) AND created_at >= ?", g.ObjectType, g.ObjectID, g.RootID, g.RootID, notifications.WindowStart(l.ctx)).Order("created_at ASC,id ASC").Limit(1001).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) > 1000 {
		return nil, fmt.Errorf("此历史讨论较长，请前往原事项查看")
	}
	users, err := newActivityCommentMigration(l.ctx, l.svcCtx).loadUsers(rows)
	if err != nil {
		return nil, err
	}
	detail := &NotificationDetail{Group: g, Items: []types.ActivityTimelineItem{}, Replies: []types.ActivityReply{}, CanReply: true, ReplyTargetID: g.LatestID, ReplyTargetType: g.LatestType}
	for _, row := range rows {
		doc := buildActivityCommentMigrationDocument(row, users)
		if doc.ID == g.RootID {
			detail.Items = append(detail.Items, commentDocumentToTimelineItem(doc, l.currentUserID()))
		} else {
			detail.Replies = append(detail.Replies, commentDocumentToReply(doc, l.currentUserID()))
		}
	}
	if len(detail.Items) == 0 && len(detail.Replies) == 0 {
		return nil, ErrActivityNotFound
	}
	return detail, nil
}

func notificationDocumentVersion(at time.Time, sequence int64, id string) string {
	if sequence == at.UnixMilli() {
		sequence = 0
	}
	return notifications.Version(at, sequence, id)
}

type NotificationReports struct {
	Items      []types.ActivityTimelineItem `json:"items"`
	NextCursor string                       `json:"nextCursor,omitempty"`
	HasMore    bool                         `json:"hasMore"`
}

func (l *ActivityLogic) NotificationReports(g notifications.Group, cursorText string) (*NotificationReports, error) {
	if g.Category != "abee" {
		return nil, ErrActivityInvalidRequest
	}
	cursor, err := decodeActivityCursor(cursorText)
	if err != nil {
		return nil, err
	}
	filter := bson.M{"object_type": g.ObjectType, "object_id": g.ObjectID, "item_type": "comment", "author.id": "abee", "author.type": "system", "origin.type": bson.M{"$in": bson.A{"task_progress_comment", "task_progress_daily", "bug_progress"}}, "deleted_at": bson.M{"$exists": false}, "id": bson.M{"$ne": g.RootID}, "occurred_at": bson.M{"$gte": notifications.WindowStart(l.ctx), "$lte": time.UnixMilli(g.At)}}
	if cursor != nil {
		at := time.UnixMilli(cursor.OccurredAt)
		filter["$or"] = bson.A{bson.M{"occurred_at": bson.M{"$lt": at}}, bson.M{"occurred_at": at, "sequence": bson.M{"$lt": cursor.Sequence}}, bson.M{"occurred_at": at, "sequence": cursor.Sequence, "id": bson.M{"$lt": cursor.ID}}}
	}
	cur, err := l.svcCtx.MongoDB.Collection(activityCommentsCollection).Find(l.ctx, filter, options.Find().SetSort(bson.D{{Key: "occurred_at", Value: -1}, {Key: "sequence", Value: -1}, {Key: "id", Value: -1}}).SetLimit(21))
	if err != nil {
		return nil, err
	}
	defer cur.Close(l.ctx)
	var docs []activityCommentDocument
	if err = cur.All(l.ctx, &docs); err != nil {
		return nil, err
	}
	result := &NotificationReports{Items: []types.ActivityTimelineItem{}, HasMore: len(docs) > 20}
	if result.HasMore {
		docs = docs[:20]
		last := docs[len(docs)-1]
		result.NextCursor = encodeActivityCursor(activityCursor{OccurredAt: last.OccurredAt.UnixMilli(), Sequence: last.Sequence, ID: last.ID})
	}
	refs := make([]*activityCommentDocument, 0, len(docs))
	for i := range docs {
		refs = append(refs, &docs[i])
	}
	if err = l.hydrateActivityAttachmentDocuments(refs); err != nil {
		return nil, err
	}
	for _, doc := range docs {
		result.Items = append(result.Items, commentDocumentToTimelineItem(doc, l.currentUserID()))
	}
	return result, nil
}
