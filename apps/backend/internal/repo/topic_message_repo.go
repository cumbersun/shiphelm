package repo

import (
	"context"
	"errors"
	"time"

	mtopic "gateai_aicp/apps/backend/internal/model/topic"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// TopicMessageRepository 消息仓储。
type TopicMessageRepository interface {
	// ListByTopic 主消息流：仅顶层消息(parentMessageId=null)，游标 before=messageId，倒序取后再反转为时间升序。
	ListByTopic(ctx context.Context, topicID string, limit int, before string) ([]mtopic.Message, error)
	// ListThread 楼中楼回复：按 parentMessageId，createdAt 升序。
	ListThread(ctx context.Context, parentMessageID string) ([]mtopic.Message, error)
	RecentTopLevel(ctx context.Context, topicID string, n int) ([]mtopic.Message, error)
	RecentInThread(ctx context.Context, parentMessageID string, n int) ([]mtopic.Message, error)
	Get(ctx context.Context, messageID string) (mtopic.Message, error)
	Insert(ctx context.Context, m mtopic.Message) (mtopic.Message, error)
	AppendDelta(ctx context.Context, messageID, delta string) error
	SetContent(ctx context.Context, messageID, content string) error
	AddToolCall(ctx context.Context, messageID string, call mtopic.ToolCallRecord) error
	PatchToolResult(ctx context.Context, messageID, toolUseID string, result mtopic.ToolResult) error
	SetClaudeSession(ctx context.Context, messageID, claudeSessionID string) error
	Complete(ctx context.Context, messageID, content string, meta *mtopic.MessageMeta) error
	Abort(ctx context.Context, messageID string) error
	AbortStreamingByTopic(ctx context.Context, topicID string) ([]string, error)
	Fail(ctx context.Context, messageID, warning string) error
	AddChoiceAnswer(ctx context.Context, messageID string, answer mtopic.ChoiceAnswer) error
	ToggleReaction(ctx context.Context, messageID, emoji, userID string) ([]mtopic.Reaction, error)
	BumpReplyMeta(ctx context.Context, parentMessageID string) (int, *time.Time, error)
	DeleteByTopic(ctx context.Context, topicID string) error
	DeleteByRoom(ctx context.Context, roomID string) error
}

type mongoMessageRepo struct{ coll *mongo.Collection }

// NewMongoTopicMessageRepository 构造消息仓储。
func NewMongoTopicMessageRepository(db *mongo.Database) TopicMessageRepository {
	return &mongoMessageRepo{coll: db.Collection(mtopic.CollMessages)}
}

func clampLimit(limit, def, max int) int {
	if limit <= 0 {
		return def
	}
	if limit > max {
		return max
	}
	return limit
}

func (r *mongoMessageRepo) ListByTopic(ctx context.Context, topicID string, limit int, before string) ([]mtopic.Message, error) {
	limit = clampLimit(limit, 50, 200)
	// 顶层消息：parentMessageId 显式为 null（复刻 Mongoose {parentMessageId:null}）。
	filter := bson.M{"topicId": topicID, "parentMessageId": nil}
	if before != "" {
		var cursorMsg mtopic.Message
		err := r.coll.FindOne(ctx, bson.M{"messageId": before},
			options.FindOne().SetProjection(bson.M{"createdAt": 1})).Decode(&cursorMsg)
		if err == nil {
			filter["createdAt"] = bson.M{"$lt": cursorMsg.CreatedAt}
		}
	}
	opts := options.Find().SetSort(bson.D{{Key: "createdAt", Value: -1}}).SetLimit(int64(limit))
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]mtopic.Message, 0, limit)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	// 倒序取回后反转为时间升序，并自愈卡死的 streaming。
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return r.healStaleStreaming(ctx, out), nil
}

func (r *mongoMessageRepo) ListThread(ctx context.Context, parentMessageID string) ([]mtopic.Message, error) {
	opts := options.Find().SetSort(bson.D{{Key: "createdAt", Value: 1}}).SetLimit(200)
	cur, err := r.coll.Find(ctx, bson.M{"parentMessageId": parentMessageID}, opts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]mtopic.Message, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return r.healStaleStreaming(ctx, out), nil
}

func (r *mongoMessageRepo) RecentTopLevel(ctx context.Context, topicID string, n int) ([]mtopic.Message, error) {
	opts := options.Find().SetSort(bson.D{{Key: "createdAt", Value: -1}}).SetLimit(int64(clampLimit(n, 20, 200)))
	cur, err := r.coll.Find(ctx, bson.M{"topicId": topicID, "parentMessageId": nil}, opts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]mtopic.Message, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

func (r *mongoMessageRepo) RecentInThread(ctx context.Context, parentMessageID string, n int) ([]mtopic.Message, error) {
	opts := options.Find().SetSort(bson.D{{Key: "createdAt", Value: 1}}).SetLimit(int64(clampLimit(n, 20, 200)))
	cur, err := r.coll.Find(ctx, bson.M{"parentMessageId": parentMessageID}, opts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]mtopic.Message, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *mongoMessageRepo) Get(ctx context.Context, messageID string) (mtopic.Message, error) {
	var m mtopic.Message
	err := r.coll.FindOne(ctx, bson.M{"messageId": messageID}).Decode(&m)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return m, ErrTopicNotFound
	}
	return m, err
}

func (r *mongoMessageRepo) Insert(ctx context.Context, m mtopic.Message) (mtopic.Message, error) {
	ts := now()
	m.CreatedAt, m.UpdatedAt = ts, ts
	if m.ToolCalls == nil {
		m.ToolCalls = []mtopic.ToolCallRecord{}
	}
	if m.Reactions == nil {
		m.Reactions = []mtopic.Reaction{}
	}
	if m.Status == "" {
		m.Status = mtopic.MsgCompleted
	}
	if _, err := r.coll.InsertOne(ctx, m); err != nil {
		return mtopic.Message{}, err
	}
	return m, nil
}

func (r *mongoMessageRepo) AppendDelta(ctx context.Context, messageID, delta string) error {
	_, err := r.coll.UpdateOne(ctx, bson.M{"messageId": messageID}, bson.A{
		bson.M{"$set": bson.M{
			"content":   bson.M{"$concat": bson.A{bson.M{"$ifNull": bson.A{"$content", ""}}, delta}},
			"status":    mtopic.MsgStreaming,
			"updatedAt": now(),
		}},
	})
	return err
}

func (r *mongoMessageRepo) SetContent(ctx context.Context, messageID, content string) error {
	_, err := r.coll.UpdateOne(ctx, bson.M{"messageId": messageID},
		bson.M{"$set": bson.M{"content": content, "updatedAt": now()}})
	return err
}

func (r *mongoMessageRepo) AddToolCall(ctx context.Context, messageID string, call mtopic.ToolCallRecord) error {
	_, err := r.coll.UpdateOne(ctx, bson.M{"messageId": messageID}, bson.M{
		"$push": bson.M{"toolCalls": call},
		"$set":  bson.M{"updatedAt": now()},
	})
	return err
}

func (r *mongoMessageRepo) PatchToolResult(ctx context.Context, messageID, toolUseID string, result mtopic.ToolResult) error {
	opts := options.Update().SetArrayFilters(options.ArrayFilters{
		Filters: bson.A{bson.M{"t.toolUseId": toolUseID}},
	})
	_, err := r.coll.UpdateOne(ctx, bson.M{"messageId": messageID}, bson.M{
		"$set": bson.M{"toolCalls.$[t].result": result, "updatedAt": now()},
	}, opts)
	return err
}

func (r *mongoMessageRepo) SetClaudeSession(ctx context.Context, messageID, claudeSessionID string) error {
	if claudeSessionID == "" {
		return nil
	}
	_, err := r.coll.UpdateOne(ctx, bson.M{"messageId": messageID}, bson.M{
		"$set": bson.M{"claudeSessionId": claudeSessionID, "updatedAt": now()},
	})
	return err
}

func (r *mongoMessageRepo) Complete(ctx context.Context, messageID, content string, meta *mtopic.MessageMeta) error {
	set := bson.M{"status": mtopic.MsgCompleted, "updatedAt": now()}
	if content != "" {
		set["content"] = content
	}
	if meta != nil {
		set["meta"] = meta
	}
	_, err := r.coll.UpdateOne(ctx, bson.M{"messageId": messageID}, bson.M{"$set": set, "$unset": bson.M{"error": ""}})
	return err
}

func (r *mongoMessageRepo) Abort(ctx context.Context, messageID string) error {
	ts := now()
	_, err := r.coll.UpdateOne(ctx, bson.M{"messageId": messageID},
		bson.M{"$set": bson.M{"status": mtopic.MsgAborted, "meta.abortedAt": ts, "updatedAt": ts}, "$unset": bson.M{"error": ""}})
	return err
}

// AbortStreamingByTopic 把该 topic 所有卡在 streaming/pending 的消息立刻标为 aborted，
// 返回被更新的 messageId 列表（供调用方广播 message.failed SSE）。
func (r *mongoMessageRepo) AbortStreamingByTopic(ctx context.Context, topicID string) ([]string, error) {
	filter := bson.M{"topicId": topicID, "status": bson.M{"$in": []string{mtopic.MsgStreaming, mtopic.MsgPending}}}
	// 先查出受影响的 messageId
	cur, err := r.coll.Find(ctx, filter, options.Find().SetProjection(bson.M{"messageId": 1}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	type idDoc struct {
		MessageID string `bson:"messageId"`
	}
	var docs []idDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, err
	}
	if len(docs) == 0 {
		return nil, nil
	}
	ids := make([]string, 0, len(docs))
	for _, d := range docs {
		ids = append(ids, d.MessageID)
	}
	ts := now()
	_, err = r.coll.UpdateMany(ctx,
		bson.M{"messageId": bson.M{"$in": ids}},
		bson.M{"$set": bson.M{"status": mtopic.MsgAborted, "meta.abortedAt": ts, "updatedAt": ts}})
	return ids, err
}

func (r *mongoMessageRepo) Fail(ctx context.Context, messageID, warning string) error {
	_, err := r.coll.UpdateOne(ctx, bson.M{"messageId": messageID},
		bson.M{"$set": bson.M{"status": mtopic.MsgFailed, "error": warning, "meta.warning": warning, "updatedAt": now()}})
	return err
}

func (r *mongoMessageRepo) AddChoiceAnswer(ctx context.Context, messageID string, answer mtopic.ChoiceAnswer) error {
	_, _ = r.coll.UpdateOne(ctx, bson.M{"messageId": messageID}, bson.M{
		"$pull": bson.M{"choiceAnswers": bson.M{"blockIndex": answer.BlockIndex}},
	})
	_, err := r.coll.UpdateOne(ctx, bson.M{"messageId": messageID}, bson.M{
		"$push": bson.M{"choiceAnswers": answer},
		"$set":  bson.M{"updatedAt": now()},
	})
	return err
}

// ToggleReaction 读改写 + 简单乐观：拉取当前 reactions，在 Go 内切换后整体写回。
func (r *mongoMessageRepo) ToggleReaction(ctx context.Context, messageID, emoji, userID string) ([]mtopic.Reaction, error) {
	m, err := r.Get(ctx, messageID)
	if err != nil {
		return nil, err
	}
	reactions := m.Reactions
	found := false
	for i := range reactions {
		if reactions[i].Emoji != emoji {
			continue
		}
		found = true
		idx := -1
		for j, uid := range reactions[i].UserIDs {
			if uid == userID {
				idx = j
				break
			}
		}
		if idx >= 0 {
			reactions[i].UserIDs = append(reactions[i].UserIDs[:idx], reactions[i].UserIDs[idx+1:]...)
		} else {
			reactions[i].UserIDs = append(reactions[i].UserIDs, userID)
		}
	}
	if !found {
		reactions = append(reactions, mtopic.Reaction{Emoji: emoji, UserIDs: []string{userID}})
	}
	// 清理空 emoji
	cleaned := reactions[:0]
	for _, rc := range reactions {
		if len(rc.UserIDs) > 0 {
			cleaned = append(cleaned, rc)
		}
	}
	if _, err := r.coll.UpdateOne(ctx, bson.M{"messageId": messageID},
		bson.M{"$set": bson.M{"reactions": cleaned, "updatedAt": now()}}); err != nil {
		return nil, err
	}
	return cleaned, nil
}

func (r *mongoMessageRepo) BumpReplyMeta(ctx context.Context, parentMessageID string) (int, *time.Time, error) {
	ts := now()
	var m mtopic.Message
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	err := r.coll.FindOneAndUpdate(ctx, bson.M{"messageId": parentMessageID}, bson.M{
		"$inc": bson.M{"replyCount": 1},
		"$set": bson.M{"lastReplyAt": ts, "updatedAt": ts},
	}, opts).Decode(&m)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return 0, nil, ErrTopicNotFound
	}
	if err != nil {
		return 0, nil, err
	}
	return m.ReplyCount, m.LastReplyAt, nil
}

func (r *mongoMessageRepo) DeleteByTopic(ctx context.Context, topicID string) error {
	_, err := r.coll.DeleteMany(ctx, bson.M{"topicId": topicID})
	return err
}

func (r *mongoMessageRepo) DeleteByRoom(ctx context.Context, roomID string) error {
	_, err := r.coll.DeleteMany(ctx, bson.M{"roomId": roomID})
	return err
}

// healStaleStreaming 把卡死的 streaming 消息(>5min 未更新)标记为 aborted，避免前端永远转圈。
func (r *mongoMessageRepo) healStaleStreaming(ctx context.Context, msgs []mtopic.Message) []mtopic.Message {
	cutoff := now().Add(-5 * time.Minute)
	stale := make([]string, 0)
	for i := range msgs {
		if (msgs[i].Status == mtopic.MsgStreaming || msgs[i].Status == mtopic.MsgPending) && msgs[i].UpdatedAt.Before(cutoff) {
			stale = append(stale, msgs[i].MessageID)
			msgs[i].Status = mtopic.MsgAborted
		}
	}
	if len(stale) > 0 {
		_, _ = r.coll.UpdateMany(ctx, bson.M{"messageId": bson.M{"$in": stale}},
			bson.M{"$set": bson.M{"status": mtopic.MsgAborted, "meta.warning": "stream timed out", "updatedAt": now()}})
	}
	return msgs
}
