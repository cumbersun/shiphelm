package repo

import (
	"context"
	"errors"

	mtopic "gateai_aicp/apps/backend/internal/model/topic"
	"gateai_aicp/packages/context-search"

	"github.com/zeromicro/go-zero/core/logx"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// ───────────────────────── RoleDef ─────────────────────────

// TopicRoleDefRepository AI 角色定义仓储。
type TopicRoleDefRepository interface {
	ListVisible(ctx context.Context, ownerID string) ([]mtopic.RoleDef, error)
	Get(ctx context.Context, roleDefID string) (mtopic.RoleDef, error)
	Create(ctx context.Context, r mtopic.RoleDef) (mtopic.RoleDef, error)
	Update(ctx context.Context, roleDefID string, set bson.M) (mtopic.RoleDef, error)
	Delete(ctx context.Context, roleDefID string) error
	Upsert(ctx context.Context, r mtopic.RoleDef) error
}

type mongoRoleDefRepo struct{ coll *mongo.Collection }

// NewMongoTopicRoleDefRepository 构造角色定义仓储。
func NewMongoTopicRoleDefRepository(db *mongo.Database) TopicRoleDefRepository {
	return &mongoRoleDefRepo{coll: db.Collection(mtopic.CollRoleDefs)}
}

func (r *mongoRoleDefRepo) ListVisible(ctx context.Context, ownerID string) ([]mtopic.RoleDef, error) {
	filter := bson.M{"$or": bson.A{bson.M{"source": "builtin"}, bson.M{"ownerId": ownerID}}}
	cur, err := r.coll.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "category", Value: 1}, {Key: "name", Value: 1}}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]mtopic.RoleDef, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *mongoRoleDefRepo) Get(ctx context.Context, roleDefID string) (mtopic.RoleDef, error) {
	var rd mtopic.RoleDef
	err := r.coll.FindOne(ctx, bson.M{"roleDefId": roleDefID}).Decode(&rd)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return rd, ErrTopicNotFound
	}
	return rd, err
}

func (r *mongoRoleDefRepo) Create(ctx context.Context, rd mtopic.RoleDef) (mtopic.RoleDef, error) {
	ts := now()
	rd.CreatedAt, rd.UpdatedAt = ts, ts
	if rd.Version == "" {
		rd.Version = "v1"
	}
	if rd.Category == "" {
		rd.Category = "general"
	}
	if _, err := r.coll.InsertOne(ctx, rd); err != nil {
		return mtopic.RoleDef{}, err
	}
	return rd, nil
}

func (r *mongoRoleDefRepo) Update(ctx context.Context, roleDefID string, set bson.M) (mtopic.RoleDef, error) {
	if set == nil {
		set = bson.M{}
	}
	set["updatedAt"] = now()
	var rd mtopic.RoleDef
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	err := r.coll.FindOneAndUpdate(ctx, bson.M{"roleDefId": roleDefID}, bson.M{"$set": set}, opts).Decode(&rd)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return rd, ErrTopicNotFound
	}
	return rd, err
}

func (r *mongoRoleDefRepo) Delete(ctx context.Context, roleDefID string) error {
	_, err := r.coll.DeleteOne(ctx, bson.M{"roleDefId": roleDefID})
	return err
}

func (r *mongoRoleDefRepo) Upsert(ctx context.Context, rd mtopic.RoleDef) error {
	ts := now()
	rd.UpdatedAt = ts
	_, err := r.coll.UpdateOne(ctx, bson.M{"roleDefId": rd.RoleDefID}, bson.M{
		"$set": bson.M{
			"name": rd.Name, "description": rd.Description, "avatar": rd.Avatar,
			"systemPrompt": rd.SystemPrompt, "defaultToolPolicy": rd.DefaultToolPolicy,
			"source": rd.Source, "version": rd.Version, "category": rd.Category, "updatedAt": ts,
		},
		"$setOnInsert": bson.M{"roleDefId": rd.RoleDefID, "createdAt": ts},
	}, options.Update().SetUpsert(true))
	return err
}

// ───────────────────────── Document ─────────────────────────

// TopicDocumentRepository 文档仓储。
type TopicDocumentRepository interface {
	ListByTopic(ctx context.Context, topicID string) ([]mtopic.Doc, error)
	ListByRoom(ctx context.Context, roomID string) ([]mtopic.Doc, error)
	Get(ctx context.Context, docID string) (mtopic.Doc, error)
	Create(ctx context.Context, d mtopic.Doc) (mtopic.Doc, error)
	Update(ctx context.Context, docID string, set bson.M) (mtopic.Doc, error)
	Delete(ctx context.Context, docID string) error
	DeleteByRoom(ctx context.Context, roomID string) error
}

type mongoDocRepo struct{ coll *mongo.Collection }

// NewMongoTopicDocumentRepository 构造文档仓储。
func NewMongoTopicDocumentRepository(db *mongo.Database) TopicDocumentRepository {
	return &mongoDocRepo{coll: db.Collection(mtopic.CollDocuments)}
}

func (r *mongoDocRepo) listBy(ctx context.Context, filter bson.M) ([]mtopic.Doc, error) {
	cur, err := r.coll.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "updatedAt", Value: -1}}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]mtopic.Doc, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *mongoDocRepo) ListByTopic(ctx context.Context, topicID string) ([]mtopic.Doc, error) {
	return r.listBy(ctx, bson.M{"topicId": topicID})
}

func (r *mongoDocRepo) ListByRoom(ctx context.Context, roomID string) ([]mtopic.Doc, error) {
	return r.listBy(ctx, bson.M{"roomId": roomID})
}

func (r *mongoDocRepo) Get(ctx context.Context, docID string) (mtopic.Doc, error) {
	var d mtopic.Doc
	err := r.coll.FindOne(ctx, bson.M{"docId": docID}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return d, ErrTopicNotFound
	}
	return d, err
}

func (r *mongoDocRepo) Create(ctx context.Context, d mtopic.Doc) (mtopic.Doc, error) {
	ts := now()
	d.CreatedAt, d.UpdatedAt = ts, ts
	if d.Visibility == "" {
		d.Visibility = "shared"
	}
	if d.Version == 0 {
		d.Version = 1
	}
	d.ContextSearch = topicDocumentContextSearch(d)
	if _, err := r.coll.InsertOne(ctx, d); err != nil {
		return mtopic.Doc{}, err
	}
	return d, nil
}

func (r *mongoDocRepo) Update(ctx context.Context, docID string, set bson.M) (mtopic.Doc, error) {
	if set == nil {
		set = bson.M{}
	}
	updatedAt := now()
	set["updatedAt"] = updatedAt
	var d mtopic.Doc
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	err := r.coll.FindOneAndUpdate(ctx, bson.M{"docId": docID}, bson.M{"$set": set}, opts).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return d, ErrTopicNotFound
	}
	if err != nil {
		return d, err
	}
	d.ContextSearch = topicDocumentContextSearch(d)
	if err := persistTopicContextSearch(ctx, r.coll, bson.M{"docId": docID, "updatedAt": updatedAt}, d.ContextSearch); err != nil {
		// Context search is disposable derivative state. The source document was
		// already updated successfully, so a derivative write must not turn that
		// committed business update into an apparent failure. Backfill repairs it.
		logx.WithContext(ctx).Errorf("[topic_context_search] document derivative update failed error_type=%T", err)
	}
	return d, nil
}

func (r *mongoDocRepo) Delete(ctx context.Context, docID string) error {
	_, err := r.coll.DeleteOne(ctx, bson.M{"docId": docID})
	return err
}

func (r *mongoDocRepo) DeleteByRoom(ctx context.Context, roomID string) error {
	_, err := r.coll.DeleteMany(ctx, bson.M{"roomId": roomID})
	return err
}

// ───────────────────────── Artifact ─────────────────────────

// TopicArtifactRepository HTML 产物仓储。
type TopicArtifactRepository interface {
	ListByTopic(ctx context.Context, topicID string) ([]mtopic.Artifact, error)
	ListByRoom(ctx context.Context, roomID string) ([]mtopic.Artifact, error)
	ListVersions(ctx context.Context, versionGroupID string) ([]mtopic.Artifact, error)
	Get(ctx context.Context, artifactID string) (mtopic.Artifact, error)
	Create(ctx context.Context, a mtopic.Artifact) (mtopic.Artifact, error)
	Update(ctx context.Context, artifactID string, set bson.M) (mtopic.Artifact, error)
	Delete(ctx context.Context, artifactID string) error
	DeleteByRoom(ctx context.Context, roomID string) error
}

type mongoArtifactRepo struct{ coll *mongo.Collection }

// NewMongoTopicArtifactRepository 构造产物仓储。
func NewMongoTopicArtifactRepository(db *mongo.Database) TopicArtifactRepository {
	return &mongoArtifactRepo{coll: db.Collection(mtopic.CollArtifacts)}
}

func (r *mongoArtifactRepo) listBy(ctx context.Context, filter bson.M, sort bson.D) ([]mtopic.Artifact, error) {
	cur, err := r.coll.Find(ctx, filter, options.Find().SetSort(sort))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]mtopic.Artifact, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *mongoArtifactRepo) ListByTopic(ctx context.Context, topicID string) ([]mtopic.Artifact, error) {
	return r.listBy(ctx, bson.M{"topicId": topicID}, bson.D{{Key: "createdAt", Value: -1}})
}

func (r *mongoArtifactRepo) ListByRoom(ctx context.Context, roomID string) ([]mtopic.Artifact, error) {
	return r.listBy(ctx, bson.M{"roomId": roomID}, bson.D{{Key: "createdAt", Value: -1}})
}

func (r *mongoArtifactRepo) ListVersions(ctx context.Context, versionGroupID string) ([]mtopic.Artifact, error) {
	return r.listBy(ctx, bson.M{"versionGroupId": versionGroupID}, bson.D{{Key: "versionNumber", Value: 1}})
}

func (r *mongoArtifactRepo) Get(ctx context.Context, artifactID string) (mtopic.Artifact, error) {
	var a mtopic.Artifact
	err := r.coll.FindOne(ctx, bson.M{"artifactId": artifactID}).Decode(&a)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return a, ErrTopicNotFound
	}
	return a, err
}

func (r *mongoArtifactRepo) Create(ctx context.Context, a mtopic.Artifact) (mtopic.Artifact, error) {
	ts := now()
	a.CreatedAt, a.UpdatedAt = ts, ts
	if a.Kind == "" {
		a.Kind = "html"
	}
	if a.EntryFile == "" {
		a.EntryFile = "index.html"
	}
	if a.Status == "" {
		a.Status = "streaming"
	}
	if a.Visibility == "" {
		a.Visibility = "shared"
	}
	if a.VersionNumber == 0 {
		a.VersionNumber = 1
	}
	if a.VersionGroupID == "" {
		a.VersionGroupID = a.ArtifactID
	}
	a.ContextSearch = topicArtifactContextSearch(a)
	if _, err := r.coll.InsertOne(ctx, a); err != nil {
		return mtopic.Artifact{}, err
	}
	return a, nil
}

func (r *mongoArtifactRepo) Update(ctx context.Context, artifactID string, set bson.M) (mtopic.Artifact, error) {
	if set == nil {
		set = bson.M{}
	}
	updatedAt := now()
	set["updatedAt"] = updatedAt
	var a mtopic.Artifact
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	err := r.coll.FindOneAndUpdate(ctx, bson.M{"artifactId": artifactID}, bson.M{"$set": set}, opts).Decode(&a)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return a, ErrTopicNotFound
	}
	if err != nil {
		return a, err
	}
	a.ContextSearch = topicArtifactContextSearch(a)
	if err := persistTopicContextSearch(ctx, r.coll, bson.M{"artifactId": artifactID, "updatedAt": updatedAt}, a.ContextSearch); err != nil {
		logx.WithContext(ctx).Errorf("[topic_context_search] artifact derivative update failed error_type=%T", err)
	}
	return a, nil
}

func (r *mongoArtifactRepo) Delete(ctx context.Context, artifactID string) error {
	_, err := r.coll.DeleteOne(ctx, bson.M{"artifactId": artifactID})
	return err
}

func (r *mongoArtifactRepo) DeleteByRoom(ctx context.Context, roomID string) error {
	_, err := r.coll.DeleteMany(ctx, bson.M{"roomId": roomID})
	return err
}

func topicDocumentContextSearch(d mtopic.Doc) *mtopic.ContextSearch {
	if d.Visibility != "shared" {
		return nil
	}
	terms := contextsearch.Tokenizer{}.Terms(d.Title, d.Content)
	if terms == "" {
		return nil
	}
	return &mtopic.ContextSearch{
		Terms: terms, ExactTerms: contextsearch.ExactTerms(d.Title, d.Content),
		Version: contextsearch.TokenizerVersion, ExactVersion: contextsearch.ExactExtractorVersion, SourceUpdatedAt: d.UpdatedAt,
	}
}

func topicArtifactContextSearch(a mtopic.Artifact) *mtopic.ContextSearch {
	if a.Visibility != "shared" || a.Status != "ready" {
		return nil
	}
	terms := contextsearch.Tokenizer{}.Terms(a.Title, contextsearch.HTMLText(a.Content))
	if terms == "" {
		return nil
	}
	return &mtopic.ContextSearch{
		Terms: terms, ExactTerms: contextsearch.ExactTerms(a.Title, contextsearch.HTMLText(a.Content)),
		Version: contextsearch.TokenizerVersion, ExactVersion: contextsearch.ExactExtractorVersion, SourceUpdatedAt: a.UpdatedAt,
	}
}

// persistTopicContextSearch uses the business updatedAt as a compare-and-set
// guard. A concurrent newer title/content update wins and cannot be overwritten
// by terms computed from an older source document. This derivative update does
// not advance the business updatedAt again.
func persistTopicContextSearch(ctx context.Context, coll *mongo.Collection, filter bson.M, value *mtopic.ContextSearch) error {
	update := bson.M{"$unset": bson.M{"contextSearch": ""}}
	if value != nil {
		update = bson.M{"$set": bson.M{"contextSearch": value}}
	}
	_, err := coll.UpdateOne(ctx, filter, update)
	return err
}
