package notifications

import (
	"context"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"time"
)

// Limit writes per action, not the size of a user's inbox.
const MaxGroups = 5000

var ErrInvalidPage = errors.New("分页位置无效")

const StatesCollection = "notification_states"
const SnapshotsCollection = "notification_snapshots"
const SnapshotManifestsCollection = "notification_snapshot_manifests"
const SnapshotChunksCollection = "notification_snapshot_chunks"
const snapshotChunkSize = 50

type Snapshot struct {
	ID        string    `json:"snapshotToken" bson:"_id"`
	UserID    string    `json:"-" bson:"userId"`
	ExpiresAt time.Time `json:"expiresAt" bson:"expiresAt"`
	Items     []Group   `json:"items" bson:"items"`
	Chunked   bool      `json:"-" bson:"chunked,omitempty"`
	Total     int       `json:"-" bson:"total,omitempty"`
}
type snapshotChunk struct {
	ID         string         `bson:"_id"`
	SnapshotID string         `bson:"snapshotId"`
	UserID     string         `bson:"userId"`
	Offset     int            `bson:"offset"`
	ExpiresAt  time.Time      `bson:"expiresAt"`
	Items      []snapshotItem `bson:"items"`
}

// Frozen membership and concurrency tokens only. Display data is always read
// live after access checks, so duplicating previews/avatars/titles wastes I/O.
type snapshotItem struct {
	ID            string `bson:"id"`
	Kind          string `bson:"kind,omitempty"`
	Category      string `bson:"category"`
	ObjectType    string `bson:"objectType"`
	ObjectID      string `bson:"objectId"`
	RootID        string `bson:"rootId"`
	RootType      string `bson:"rootType"`
	Version       string `bson:"version"`
	UnreadVersion string `bson:"unreadVersion,omitempty"`
	Revision      int64  `bson:"revision"`
	Legacy        bool   `bson:"legacy,omitempty"`
}

func snapshotItems(groups []Group) []snapshotItem {
	items := make([]snapshotItem, len(groups))
	for i, g := range groups {
		items[i] = snapshotItem{ID: g.ID, Kind: g.Kind, Category: g.Category, ObjectType: g.ObjectType, ObjectID: g.ObjectID, RootID: g.RootID, RootType: g.RootType, Version: g.Version, UnreadVersion: g.UnreadVersion, Revision: g.Revision, Legacy: g.Legacy}
	}
	return items
}

type Store struct{ DB *mongo.Database }

func (s Store) States(ctx context.Context, user string, groups []Group) (map[string]State, error) {
	return s.states(ctx, user, groups)
}

func (s Store) IndicatorStates(ctx context.Context, user string, groups []Group) (map[string]State, error) {
	return s.states(ctx, user, groups, options.Find().SetProjection(bson.M{
		"_id": 0, "groupId": 1, "readThrough": 1, "manualUnread": 1, "archiveThrough": 1, "revision": 1,
	}))
}

func (s Store) states(ctx context.Context, user string, groups []Group, opts ...*options.FindOptions) (map[string]State, error) {
	out := map[string]State{}
	if len(groups) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(groups))
	for _, g := range groups {
		ids = append(ids, Key(user, g.ID))
	}
	cur, err := s.DB.Collection(StatesCollection).Find(ctx, bson.M{"_id": bson.M{"$in": ids}, "userId": user}, opts...)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var state State
		if err = cur.Decode(&state); err != nil {
			return nil, err
		}
		out[state.GroupID] = state
	}
	return out, cur.Err()
}
func (s Store) Save(ctx context.Context, user, group string, previous, next State) error {
	if previous.Revision == next.Revision {
		return nil
	}
	next.ID = Key(user, group)
	next.UserID = user
	next.GroupID = group
	if previous.Revision == 0 {
		_, err := s.DB.Collection(StatesCollection).InsertOne(ctx, next)
		if mongo.IsDuplicateKeyError(err) {
			return ErrConflict
		}
		return err
	}
	result, err := s.DB.Collection(StatesCollection).ReplaceOne(ctx, bson.M{"_id": next.ID, "userId": user, "revision": previous.Revision}, next)
	if err != nil {
		return err
	}
	if result.MatchedCount != 1 {
		return ErrConflict
	}
	return nil
}
func (s Store) Snapshot(ctx context.Context, user string, groups []Group) (Snapshot, error) {
	snap := Snapshot{ID: uuid.NewString(), UserID: user, ExpiresAt: time.Now().Add(30 * time.Minute), Items: groups}
	// Publish the header only after every chunk succeeds. Partial writes are
	// unreachable and expire via TTL. Existing non-chunked snapshots remain readable.
	header := snap
	header.Items = nil
	header.Chunked, header.Total = true, len(groups)
	chunks := make([]any, 0, (len(groups)+snapshotChunkSize-1)/snapshotChunkSize)
	for start := 0; start < len(groups); start += snapshotChunkSize {
		chunk := snapshotChunk{ID: fmt.Sprintf("%s:%d", snap.ID, start), SnapshotID: snap.ID, UserID: user, Offset: start, ExpiresAt: snap.ExpiresAt, Items: snapshotItems(groups[start:min(start+snapshotChunkSize, len(groups))])}
		chunks = append(chunks, chunk)
	}
	if len(chunks) > 0 {
		if _, err := s.DB.Collection(SnapshotChunksCollection).InsertMany(ctx, chunks); err != nil {
			return Snapshot{}, err
		}
	}
	// Separate headers keep old instances from interpreting a chunked snapshot as
	// an empty legacy inbox during a rolling release. They return expired instead.
	_, err := s.DB.Collection(SnapshotManifestsCollection).InsertOne(ctx, header)
	return snap, err
}
func (s Store) LoadSnapshot(ctx context.Context, user, id string) (Snapshot, error) {
	return s.loadSnapshot(ctx, user, id, 0, -1)
}

// SnapshotScopes recovers locators only from this user's published, unexpired
// snapshots. These locators narrow a query; callers must recheck live eligibility
// and permissions. Neither an orphan chunk nor another user's snapshot qualifies.
func (s Store) SnapshotScopes(ctx context.Context, user string, ids []string) ([]Group, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	now := time.Now()
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"userId": user, "expiresAt": bson.M{"$gt": now}, "items.id": bson.M{"$in": ids}}}},
		{{Key: "$lookup", Value: bson.M{"from": SnapshotManifestsCollection, "localField": "snapshotId", "foreignField": "_id", "as": "header"}}},
		{{Key: "$match", Value: bson.M{"header": bson.M{"$elemMatch": bson.M{"userId": user, "expiresAt": bson.M{"$gt": now}}}}}},
		{{Key: "$unwind", Value: "$items"}},
		{{Key: "$match", Value: bson.M{"items.id": bson.M{"$in": ids}}}},
		{{Key: "$group", Value: bson.M{"_id": "$items.id", "scope": bson.M{"$first": "$items"}}}},
	}
	cur, err := s.DB.Collection(SnapshotChunksCollection).Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := []Group{}
	for cur.Next(ctx) {
		var row struct {
			Scope Group `bson:"scope"`
		}
		if err = cur.Decode(&row); err != nil {
			return nil, err
		}
		g := row.Scope
		root := g.RootID
		if g.Category == "abee" {
			root = ""
		}
		if g.ObjectType != "" && g.ObjectID != "" && g.RootID != "" && g.ID == Key(g.Category, g.ObjectType, g.ObjectID, root) {
			out = append(out, g)
		}
	}
	return out, cur.Err()
}

// Page loads fetch only their frozen slots, preserving offsets and live checks.
func (s Store) LoadSnapshotRange(ctx context.Context, user, id string, offset, size int) (Snapshot, error) {
	if offset < 0 || size < 0 {
		return Snapshot{}, ErrInvalidPage
	}
	return s.loadSnapshot(ctx, user, id, offset, size)
}
func (s Store) loadSnapshot(ctx context.Context, user, id string, offset, size int) (Snapshot, error) {
	var snap Snapshot
	filter := bson.M{"_id": id, "userId": user, "expiresAt": bson.M{"$gt": time.Now()}}
	err := s.DB.Collection(SnapshotManifestsCollection).FindOne(ctx, filter).Decode(&snap)
	if errors.Is(err, mongo.ErrNoDocuments) {
		err = s.DB.Collection(SnapshotsCollection).FindOne(ctx, filter).Decode(&snap)
	}
	if errors.Is(err, mongo.ErrNoDocuments) {
		return snap, ErrExpired
	}
	if err != nil {
		return snap, err
	}
	if !snap.Chunked {
		snap.Total = len(snap.Items)
		if size >= 0 {
			if offset > snap.Total {
				return Snapshot{}, ErrInvalidPage
			}
			snap.Items = snap.Items[offset:min(offset+size, snap.Total)]
		}
		return snap, nil
	}
	if offset > snap.Total {
		return Snapshot{}, ErrInvalidPage
	}
	end := snap.Total
	if size >= 0 {
		end = min(offset+size, snap.Total)
	}
	snap.Items = []Group{}
	if end == offset {
		return snap, nil
	}
	start := offset / snapshotChunkSize * snapshotChunkSize
	cur, err := s.DB.Collection(SnapshotChunksCollection).Find(ctx, bson.M{"snapshotId": id, "userId": user, "offset": bson.M{"$gte": start, "$lt": end}}, options.Find().SetSort(bson.D{{Key: "offset", Value: 1}}))
	if err != nil {
		return Snapshot{}, err
	}
	defer cur.Close(ctx)
	next := start
	for cur.Next(ctx) {
		var chunk snapshotChunk
		if err = cur.Decode(&chunk); err != nil {
			return Snapshot{}, err
		}
		if chunk.Offset != next || len(chunk.Items) != min(snapshotChunkSize, snap.Total-next) {
			return Snapshot{}, ErrExpired
		}
		for _, g := range chunk.Items[max(offset-next, 0):min(end-next, len(chunk.Items))] {
			snap.Items = append(snap.Items, Group{ID: g.ID, Kind: g.Kind, Category: g.Category, ObjectType: g.ObjectType, ObjectID: g.ObjectID, RootID: g.RootID, RootType: g.RootType, Version: g.Version, UnreadVersion: g.UnreadVersion, Revision: g.Revision, Legacy: g.Legacy})
		}
		next += len(chunk.Items)
	}
	if err = cur.Err(); err != nil {
		return Snapshot{}, err
	}
	if len(snap.Items) != end-offset {
		return Snapshot{}, ErrExpired
	}
	return snap, nil
}
func EnsureIndexes(ctx context.Context, db *mongo.Database) error {
	_, err := db.Collection(SnapshotsCollection).Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "expiresAt", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(0).SetName("notification_snapshot_expiry")})
	if err != nil {
		return err
	}
	_, err = db.Collection(SnapshotManifestsCollection).Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "expiresAt", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(0).SetName("notification_snapshot_manifest_expiry")})
	if err != nil {
		return err
	}
	_, err = db.Collection(SnapshotChunksCollection).Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "expiresAt", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(0).SetName("notification_snapshot_chunk_expiry")},
		{Keys: bson.D{{Key: "snapshotId", Value: 1}, {Key: "userId", Value: 1}, {Key: "offset", Value: 1}}, Options: options.Index().SetUnique(true).SetName("notification_snapshot_chunk_page")},
		{Keys: bson.D{{Key: "userId", Value: 1}, {Key: "items.id", Value: 1}, {Key: "expiresAt", Value: -1}}, Options: options.Index().SetName("notification_snapshot_target_locator")},
	})
	return err
}
