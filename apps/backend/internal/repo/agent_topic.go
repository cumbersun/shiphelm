package repo

import (
	"context"
	"errors"
	mtopic "gateai_aicp/apps/backend/internal/model/topic"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"time"
)

var ErrAgentTopicConflict = errors.New("topic version conflict")

// AgentTopicRepository adds bounded, side-effect-free reads and conditional writes.
// Authorization and the allowed mutation fields remain in the topic service.
type AgentTopicRepository interface {
	Page(context.Context, string, bson.M, string, int) ([]bson.M, error)
	Get(context.Context, string, string) (bson.M, error)
	Insert(context.Context, string, string, bson.M, string) (bson.M, error)
	Patch(context.Context, string, string, bson.M, bson.M, string) (bson.M, error)
	FindOperation(context.Context, string, string) (bson.M, error)
}
type agentTopicRepo struct{ db *mongo.Database }

func NewAgentTopicRepository(db *mongo.Database) AgentTopicRepository { return &agentTopicRepo{db: db} }
func agentTopicCollection(kind string) (string, string, bson.M, error) {
	var coll, key string
	fields := []string{}
	switch kind {
	case "rooms":
		coll, key = mtopic.CollRooms, "roomId"
		fields = []string{"roomId", "name", "description", "status", "archived", "topicCount", "createdAt", "updatedAt"}
	case "topics":
		coll, key = mtopic.CollThreads, "topicId"
		fields = []string{"topicId", "roomId", "title", "summary", "status", "messageCount", "createdAt", "updatedAt"}
	case "messages":
		coll, key = mtopic.CollMessages, "messageId"
		fields = []string{"messageId", "topicId", "roomId", "role", "authorUserId", "authorName", "status", "parentMessageId", "replyCount", "createdAt", "updatedAt"}
	case "documents":
		coll, key = mtopic.CollDocuments, "docId"
		fields = []string{"docId", "topicId", "roomId", "title", "visibility", "createdByUserId", "version", "deliverableType", "createdAt", "updatedAt"}
	case "artifacts":
		coll, key = mtopic.CollArtifacts, "artifactId"
		fields = []string{"artifactId", "topicId", "roomId", "title", "kind", "visibility", "ownerUserId", "status", "versionNumber", "size", "createdAt", "updatedAt"}
	default:
		return "", "", nil, errors.New("invalid topic entity")
	}
	p := bson.M{"_id": 0}
	for _, f := range fields {
		p[f] = 1
	}
	for _, k := range []string{"summary", "description"} {
		if p[k] != nil {
			p[k] = bson.M{"$substrCP": bson.A{bson.M{"$ifNull": bson.A{"$" + k, ""}}, 0, 2000}}
		}
	}
	if kind == "messages" {
		p["content"] = bson.M{"$substrCP": bson.A{bson.M{"$ifNull": bson.A{"$content", ""}}, 0, 2000}}
	}
	return coll, key, p, nil
}
func (r *agentTopicRepo) Page(ctx context.Context, kind string, filter bson.M, after string, limit int) ([]bson.M, error) {
	coll, key, p, e := agentTopicCollection(kind)
	if e != nil {
		return nil, e
	}
	if limit < 1 || limit > 101 {
		return nil, errors.New("invalid page limit")
	}
	match := bson.M{}
	for k, v := range filter {
		match[k] = v
	}
	if after != "" {
		match[key] = bson.M{"$gt": after}
	}
	cur, e := r.db.Collection(coll).Aggregate(ctx, mongo.Pipeline{{{Key: "$match", Value: match}}, {{Key: "$sort", Value: bson.D{{Key: key, Value: 1}}}}, {{Key: "$limit", Value: limit}}, {{Key: "$project", Value: p}}})
	if e != nil {
		return nil, e
	}
	defer cur.Close(ctx)
	rows := []bson.M{}
	e = cur.All(ctx, &rows)
	return rows, e
}
func (r *agentTopicRepo) Get(ctx context.Context, kind, id string) (bson.M, error) {
	coll, key, _, e := agentTopicCollection(kind)
	if e != nil {
		return nil, e
	}
	var row bson.M
	e = r.db.Collection(coll).FindOne(ctx, bson.M{key: id}).Decode(&row)
	if errors.Is(e, mongo.ErrNoDocuments) {
		e = ErrTopicNotFound
	}
	return row, e
}
func (r *agentTopicRepo) FindOperation(ctx context.Context, kind, op string) (bson.M, error) {
	coll, _, _, e := agentTopicCollection(kind)
	if e != nil {
		return nil, e
	}
	var row bson.M
	e = r.db.Collection(coll).FindOne(ctx, bson.M{"_agentOperation": op}).Decode(&row)
	if errors.Is(e, mongo.ErrNoDocuments) {
		e = ErrTopicNotFound
	}
	return row, e
}
func (r *agentTopicRepo) Insert(ctx context.Context, kind, id string, row bson.M, op string) (bson.M, error) {
	coll, key, _, e := agentTopicCollection(kind)
	if e != nil {
		return nil, e
	}
	ts := time.Now().UTC().Truncate(time.Millisecond)
	row[key] = id
	row["_id"] = "agent:" + op
	row["_agentOperation"] = op
	row["createdAt"] = ts
	row["updatedAt"] = ts
	if kind == "documents" {
		raw, _ := bson.Marshal(row)
		var d mtopic.Doc
		if e := bson.Unmarshal(raw, &d); e != nil {
			return nil, e
		}
		row["contextSearch"] = topicDocumentContextSearch(d)
	}
	_, e = r.db.Collection(coll).InsertOne(ctx, row)
	return row, e
}
func (r *agentTopicRepo) Patch(ctx context.Context, kind, id string, expected, set bson.M, op string) (bson.M, error) {
	coll, key, _, e := agentTopicCollection(kind)
	if e != nil {
		return nil, e
	}
	filter := bson.M{key: id}
	for k, v := range expected {
		filter[k] = v
	}
	set["updatedAt"] = time.Now().UTC().Truncate(time.Millisecond)
	set["_agentOperation"] = op
	update := bson.M{"$set": set}
	if kind == "documents" {
		update["$inc"] = bson.M{"version": 1}
	}
	var row bson.M
	e = r.db.Collection(coll).FindOneAndUpdate(ctx, filter, update, options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&row)
	if errors.Is(e, mongo.ErrNoDocuments) {
		e = ErrAgentTopicConflict
	}
	if e == nil && kind == "documents" {
		raw, _ := bson.Marshal(row)
		var d mtopic.Doc
		if bson.Unmarshal(raw, &d) == nil {
			_ = persistTopicContextSearch(ctx, r.db.Collection(coll), bson.M{key: id, "updatedAt": row["updatedAt"]}, topicDocumentContextSearch(d))
		}
	}
	return row, e
}
