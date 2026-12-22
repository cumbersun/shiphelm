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

// Topic 模块统一错误。
var (
	ErrTopicNotFound  = errors.New("topic resource not found")
	ErrTopicForbidden = errors.New("topic access forbidden")
)

func now() time.Time { return time.Now().UTC() }

// ───────────────────────── Room ─────────────────────────

// TopicRoomRepository 频道(room)仓储。
type TopicRoomRepository interface {
	ListByUser(ctx context.Context, userID string) ([]mtopic.Room, error)
	Get(ctx context.Context, roomID string) (mtopic.Room, error)
	// FindByOriginRequirement 按所属需求 id 查其工作站频道；无则 ErrTopicNotFound。
	FindByOriginRequirement(ctx context.Context, requirementID string) (mtopic.Room, error)
	Create(ctx context.Context, r mtopic.Room) (mtopic.Room, error)
	Update(ctx context.Context, roomID string, set bson.M) (mtopic.Room, error)
	Delete(ctx context.Context, roomID string) error
	IncTopicCount(ctx context.Context, roomID string, delta int) error
	TouchActivity(ctx context.Context, roomID string) error
	SetPinned(ctx context.Context, roomID, userID string, pinned bool) error
	AddMember(ctx context.Context, roomID string, m mtopic.RoomMember) (mtopic.Room, error)
	UpdateMember(ctx context.Context, roomID, agentID string, set bson.M) (mtopic.Room, error)
	RemoveMember(ctx context.Context, roomID, agentID string) (mtopic.Room, error)
	AddCollaborator(ctx context.Context, roomID string, c mtopic.Collaborator) (mtopic.Room, error)
	RemoveCollaborator(ctx context.Context, roomID, userID string) (mtopic.Room, error)
}

type mongoRoomRepo struct{ coll *mongo.Collection }

// NewMongoTopicRoomRepository 构造频道仓储。
func NewMongoTopicRoomRepository(db *mongo.Database) TopicRoomRepository {
	return &mongoRoomRepo{coll: db.Collection(mtopic.CollRooms)}
}

func (r *mongoRoomRepo) ListByUser(ctx context.Context, userID string) ([]mtopic.Room, error) {
	filter := bson.M{"$or": bson.A{
		bson.M{"ownerId": userID},
		bson.M{"collaborators.userId": userID},
	}}
	opts := options.Find().SetSort(bson.D{{Key: "lastActivityAt", Value: -1}, {Key: "createdAt", Value: -1}})
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]mtopic.Room, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *mongoRoomRepo) Get(ctx context.Context, roomID string) (mtopic.Room, error) {
	var room mtopic.Room
	err := r.coll.FindOne(ctx, bson.M{"roomId": roomID}).Decode(&room)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return room, ErrTopicNotFound
	}
	return room, err
}

func (r *mongoRoomRepo) FindByOriginRequirement(ctx context.Context, requirementID string) (mtopic.Room, error) {
	var room mtopic.Room
	err := r.coll.FindOne(ctx, bson.M{"originRequirementId": requirementID}).Decode(&room)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return room, ErrTopicNotFound
	}
	return room, err
}

func (r *mongoRoomRepo) Create(ctx context.Context, room mtopic.Room) (mtopic.Room, error) {
	ts := now()
	room.CreatedAt, room.UpdatedAt = ts, ts
	if room.LastActivityAt == nil {
		room.LastActivityAt = &ts
	}
	if room.Members == nil {
		room.Members = []mtopic.RoomMember{}
	}
	if room.Collaborators == nil {
		room.Collaborators = []mtopic.Collaborator{}
	}
	if room.Tags == nil {
		room.Tags = []string{}
	}
	if room.PinnedBy == nil {
		room.PinnedBy = []string{}
	}
	if _, err := r.coll.InsertOne(ctx, room); err != nil {
		return mtopic.Room{}, err
	}
	return room, nil
}

func (r *mongoRoomRepo) Update(ctx context.Context, roomID string, set bson.M) (mtopic.Room, error) {
	if set == nil {
		set = bson.M{}
	}
	set["updatedAt"] = now()
	return r.findOneAndUpdate(ctx, roomID, bson.M{"$set": set})
}

func (r *mongoRoomRepo) findOneAndUpdate(ctx context.Context, roomID string, update bson.M) (mtopic.Room, error) {
	var room mtopic.Room
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	err := r.coll.FindOneAndUpdate(ctx, bson.M{"roomId": roomID}, update, opts).Decode(&room)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return room, ErrTopicNotFound
	}
	return room, err
}

func (r *mongoRoomRepo) Delete(ctx context.Context, roomID string) error {
	_, err := r.coll.DeleteOne(ctx, bson.M{"roomId": roomID})
	return err
}

func (r *mongoRoomRepo) IncTopicCount(ctx context.Context, roomID string, delta int) error {
	_, err := r.coll.UpdateOne(ctx, bson.M{"roomId": roomID},
		bson.M{"$inc": bson.M{"topicCount": delta}, "$set": bson.M{"updatedAt": now()}})
	return err
}

func (r *mongoRoomRepo) TouchActivity(ctx context.Context, roomID string) error {
	ts := now()
	_, err := r.coll.UpdateOne(ctx, bson.M{"roomId": roomID},
		bson.M{"$set": bson.M{"lastActivityAt": ts, "updatedAt": ts}})
	return err
}

func (r *mongoRoomRepo) SetPinned(ctx context.Context, roomID, userID string, pinned bool) error {
	var update bson.M
	if pinned {
		update = bson.M{"$addToSet": bson.M{"pinnedBy": userID}, "$set": bson.M{"updatedAt": now()}}
	} else {
		update = bson.M{"$pull": bson.M{"pinnedBy": userID}, "$set": bson.M{"updatedAt": now()}}
	}
	_, err := r.coll.UpdateOne(ctx, bson.M{"roomId": roomID}, update)
	return err
}

func (r *mongoRoomRepo) AddMember(ctx context.Context, roomID string, m mtopic.RoomMember) (mtopic.Room, error) {
	if m.JoinedAt.IsZero() {
		m.JoinedAt = now()
	}
	return r.findOneAndUpdate(ctx, roomID, bson.M{
		"$push": bson.M{"members": m},
		"$set":  bson.M{"updatedAt": now()},
	})
}

func (r *mongoRoomRepo) UpdateMember(ctx context.Context, roomID, agentID string, set bson.M) (mtopic.Room, error) {
	patched := bson.M{"updatedAt": now()}
	for k, v := range set {
		patched["members.$[m]."+k] = v
	}
	opts := options.FindOneAndUpdate().
		SetReturnDocument(options.After).
		SetArrayFilters(options.ArrayFilters{Filters: bson.A{bson.M{"m.agentId": agentID}}})
	var room mtopic.Room
	err := r.coll.FindOneAndUpdate(ctx, bson.M{"roomId": roomID}, bson.M{"$set": patched}, opts).Decode(&room)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return room, ErrTopicNotFound
	}
	return room, err
}

func (r *mongoRoomRepo) RemoveMember(ctx context.Context, roomID, agentID string) (mtopic.Room, error) {
	return r.findOneAndUpdate(ctx, roomID, bson.M{
		"$pull": bson.M{"members": bson.M{"agentId": agentID}},
		"$set":  bson.M{"updatedAt": now()},
	})
}

func (r *mongoRoomRepo) AddCollaborator(ctx context.Context, roomID string, c mtopic.Collaborator) (mtopic.Room, error) {
	if c.JoinedAt.IsZero() {
		c.JoinedAt = now()
	}
	// 先移除同 userId，避免重复
	_, _ = r.coll.UpdateOne(ctx, bson.M{"roomId": roomID},
		bson.M{"$pull": bson.M{"collaborators": bson.M{"userId": c.UserID}}})
	return r.findOneAndUpdate(ctx, roomID, bson.M{
		"$push": bson.M{"collaborators": c},
		"$set":  bson.M{"updatedAt": now()},
	})
}

func (r *mongoRoomRepo) RemoveCollaborator(ctx context.Context, roomID, userID string) (mtopic.Room, error) {
	return r.findOneAndUpdate(ctx, roomID, bson.M{
		"$pull": bson.M{"collaborators": bson.M{"userId": userID}},
		"$set":  bson.M{"updatedAt": now()},
	})
}

// ───────────────────────── Thread ─────────────────────────

// TopicThreadRepository 话题(thread)仓储。
type TopicThreadRepository interface {
	ListByRoom(ctx context.Context, roomID string) ([]mtopic.Thread, error)
	Get(ctx context.Context, topicID string) (mtopic.Thread, error)
	// FindByOriginNode 按来源卡片(node) id 查最近一个需求任务会话；无则 ErrTopicNotFound。
	FindByOriginNode(ctx context.Context, nodeID string) (mtopic.Thread, error)
	Create(ctx context.Context, t mtopic.Thread) (mtopic.Thread, error)
	Update(ctx context.Context, topicID string, set bson.M) (mtopic.Thread, error)
	Delete(ctx context.Context, topicID string) error
	DeleteByRoom(ctx context.Context, roomID string) error
	IncrementStats(ctx context.Context, topicID string, msgDelta int, costUSD float64, tokens int) error
}

type mongoThreadRepo struct{ coll *mongo.Collection }

// NewMongoTopicThreadRepository 构造话题仓储。
func NewMongoTopicThreadRepository(db *mongo.Database) TopicThreadRepository {
	return &mongoThreadRepo{coll: db.Collection(mtopic.CollThreads)}
}

func (r *mongoThreadRepo) ListByRoom(ctx context.Context, roomID string) ([]mtopic.Thread, error) {
	opts := options.Find().SetSort(bson.D{{Key: "lastMessageAt", Value: -1}, {Key: "createdAt", Value: -1}})
	cur, err := r.coll.Find(ctx, bson.M{"roomId": roomID}, opts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]mtopic.Thread, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *mongoThreadRepo) Get(ctx context.Context, topicID string) (mtopic.Thread, error) {
	var t mtopic.Thread
	err := r.coll.FindOne(ctx, bson.M{"topicId": topicID}).Decode(&t)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return t, ErrTopicNotFound
	}
	return t, err
}

func (r *mongoThreadRepo) FindByOriginNode(ctx context.Context, nodeID string) (mtopic.Thread, error) {
	var t mtopic.Thread
	opts := options.FindOne().SetSort(bson.D{{Key: "createdAt", Value: -1}})
	err := r.coll.FindOne(ctx, bson.M{"origin.type": "requirement", "origin.nodeId": nodeID}, opts).Decode(&t)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return t, ErrTopicNotFound
	}
	return t, err
}

func (r *mongoThreadRepo) Create(ctx context.Context, t mtopic.Thread) (mtopic.Thread, error) {
	ts := now()
	t.CreatedAt, t.UpdatedAt = ts, ts
	if t.Status == "" {
		t.Status = "active"
	}
	if _, err := r.coll.InsertOne(ctx, t); err != nil {
		return mtopic.Thread{}, err
	}
	return t, nil
}

func (r *mongoThreadRepo) Update(ctx context.Context, topicID string, set bson.M) (mtopic.Thread, error) {
	if set == nil {
		set = bson.M{}
	}
	set["updatedAt"] = now()
	var t mtopic.Thread
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	err := r.coll.FindOneAndUpdate(ctx, bson.M{"topicId": topicID}, bson.M{"$set": set}, opts).Decode(&t)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return t, ErrTopicNotFound
	}
	return t, err
}

func (r *mongoThreadRepo) Delete(ctx context.Context, topicID string) error {
	_, err := r.coll.DeleteOne(ctx, bson.M{"topicId": topicID})
	return err
}

func (r *mongoThreadRepo) DeleteByRoom(ctx context.Context, roomID string) error {
	_, err := r.coll.DeleteMany(ctx, bson.M{"roomId": roomID})
	return err
}

func (r *mongoThreadRepo) IncrementStats(ctx context.Context, topicID string, msgDelta int, costUSD float64, tokens int) error {
	ts := now()
	_, err := r.coll.UpdateOne(ctx, bson.M{"topicId": topicID}, bson.M{
		"$inc": bson.M{"messageCount": msgDelta, "totalCostUSD": costUSD, "totalTokens": tokens},
		"$set": bson.M{"lastMessageAt": ts, "updatedAt": ts},
	})
	return err
}
