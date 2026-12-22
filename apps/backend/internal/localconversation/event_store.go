package localconversation

import (
	"context"
	"errors"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"go.mongodb.org/mongo-driver/mongo/readpref"
	"go.mongodb.org/mongo-driver/mongo/writeconcern"
	"gorm.io/gorm"
)

var ErrEventStoreUnavailable = errors.New("execution event store unavailable")
var ErrEventSequenceGap = errors.New("execution event sequence gap")

// PostgreSQL owns authorization and the committed watermark. The store may
// contain an uncommitted tail after a PG failure; readers must fence by through.
type EventStore interface {
	Append(context.Context, Run, []protocol.RunEvent) error
	Read(context.Context, string, int64, int64, int) ([]StoredEvent, error)
}

type MongoEventStore struct{ collection *mongo.Collection }
type mongoEvent struct {
	RunID           string    `bson:"run_id"`
	ConversationID  string    `bson:"conversation_id"`
	Seq             int64     `bson:"seq"`
	EventType       string    `bson:"event_type"`
	EventName       string    `bson:"event_name"`
	ExecutionBootID string    `bson:"execution_boot_id"`
	Data            []byte    `bson:"data"` // Original JSON bytes: lossless numbers and provider-specific payloads.
	Hash            []byte    `bson:"payload_sha256"`
	EmittedAt       time.Time `bson:"emitted_at"`
}

// A nil/unready instance fails closed. Never silently resume PG event writes.
func NewMongoEventStore(ctx context.Context, db *mongo.Database) (*MongoEventStore, error) {
	s := &MongoEventStore{}
	if db == nil {
		return s, ErrEventStoreUnavailable
	}
	collection := db.Collection("local_conversation_run_events", options.Collection().SetReadPreference(readpref.Primary()).SetWriteConcern(writeconcern.Majority()))
	_, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "run_id", Value: 1}, {Key: "seq", Value: 1}}, Options: options.Index().SetUnique(true).SetName("run_seq_unique")})
	if err != nil {
		return s, err
	}
	s.collection = collection
	return s, nil
}
func (s *MongoEventStore) Append(ctx context.Context, run Run, events []protocol.RunEvent) error {
	if s == nil || s.collection == nil {
		return ErrEventStoreUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	writes := make([]mongo.WriteModel, 0, len(events))
	for _, event := range events {
		hash := EventPayloadSHA256(event)
		doc := mongoEvent{RunID: run.ID, ConversationID: run.ConversationID, Seq: event.Seq, EventType: string(event.EventType), EventName: string(event.Name), ExecutionBootID: event.ExecutionBootID, Data: []byte(event.Data), Hash: hash, EmittedAt: event.EmittedAt.Time.UTC()}
		// Same seq + different hash attempts an insert and hits the unique index.
		writes = append(writes, mongo.NewUpdateOneModel().SetFilter(bson.M{"run_id": run.ID, "seq": event.Seq, "payload_sha256": hash}).SetUpdate(bson.M{"$setOnInsert": doc}).SetUpsert(true))
	}
	if len(writes) == 0 {
		return nil
	}
	_, err := s.collection.BulkWrite(ctx, writes, options.BulkWrite().SetOrdered(true))
	if mongo.IsDuplicateKeyError(err) {
		return ErrEventPayloadConflict
	}
	return err
}
func (s *MongoEventStore) Read(ctx context.Context, runID string, after, through int64, limit int) ([]StoredEvent, error) {
	if s == nil || s.collection == nil {
		return nil, ErrEventStoreUnavailable
	}
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cursor, err := s.collection.Find(ctx, bson.M{"run_id": runID, "seq": bson.M{"$gt": after, "$lte": through}}, options.Find().SetSort(bson.D{{Key: "seq", Value: 1}}).SetLimit(int64(limit)).SetBatchSize(8))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	result := make([]StoredEvent, 0)
	// Bound both item count and response bytes; callers advance by the last seq.
	size := 0
	for cursor.Next(ctx) {
		var row mongoEvent
		if err := cursor.Decode(&row); err != nil {
			return nil, err
		}
		if len(result) > 0 && size+len(row.Data) > 2<<20 {
			break
		}
		size += len(row.Data)
		result = append(result, StoredEvent{RunID: row.RunID, ConversationID: row.ConversationID, Seq: row.Seq, EventType: row.EventType, EventName: row.EventName, ExecutionBootID: row.ExecutionBootID, Data: row.Data, EmittedAt: row.EmittedAt})
	}
	return result, cursor.Err()
}

// Preserve already-written SQL history without dual writes or a migration. Only
// read the legacy prefix after a successful Mongo read, never on Mongo failure.
func readCommittedEvents(ctx context.Context, db *gorm.DB, store EventStore, run Run, after int64, limit int) ([]StoredEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	rows, err := store.Read(ctx, run.ID, after, run.PersistedThroughSeq, limit)
	if err != nil || after >= run.PersistedThroughSeq || (len(rows) > 0 && rows[0].Seq == after+1) {
		return rows, err
	}
	upper := run.PersistedThroughSeq
	if len(rows) > 0 {
		upper = rows[0].Seq - 1
	}
	var legacy []StoredEvent
	if err := db.WithContext(ctx).Where("run_id=? AND seq>? AND seq<=?", run.ID, after, upper).Order("seq ASC").Limit(limit).Find(&legacy).Error; err != nil {
		return nil, err
	}
	result := append(legacy, rows...)
	size := 0
	for i, row := range result {
		if i >= limit || (i > 0 && size+len(row.Data) > 2<<20) {
			return result[:i], nil
		}
		size += len(row.Data)
	}
	return result, nil
}
