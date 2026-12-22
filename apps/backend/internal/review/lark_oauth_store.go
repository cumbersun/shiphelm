package review

import (
	"context"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const (
	larkOAuthGrantCollection = "quality_lark_oauth_grants"
	larkOAuthStateCollection = "quality_lark_oauth_states"
)

// LarkOAuthGrantStore persists Feishu user write grants for quality review.
type LarkOAuthGrantStore struct {
	grants *mongo.Collection
	states *mongo.Collection
}

type LarkOAuthGrant struct {
	UserID       string    `bson:"userId"`
	ObjectID     string    `bson:"objectId"`
	ObjType      string    `bson:"objType"`
	AccessToken  string    `bson:"accessToken"`
	RefreshToken string    `bson:"refreshToken,omitempty"`
	Scope        string    `bson:"scope,omitempty"`
	OpenID       string    `bson:"openId,omitempty"`
	ExpiresAt    time.Time `bson:"expiresAt"`
	UpdatedAt    time.Time `bson:"updatedAt"`
}

type LarkOAuthState struct {
	State        string    `bson:"state"`
	UserID       string    `bson:"userId"`
	WorkItemID   string    `bson:"workItemId"`
	ObjectID     string    `bson:"objectId"`
	ObjType      string    `bson:"objType"`
	ReturnPath   string    `bson:"returnPath,omitempty"`
	ExpiresAt    time.Time `bson:"expiresAt"`
	CreatedAt    time.Time `bson:"createdAt"`
}

func NewLarkOAuthGrantStore(db *mongo.Database) *LarkOAuthGrantStore {
	if db == nil {
		return nil
	}
	return &LarkOAuthGrantStore{
		grants: db.Collection(larkOAuthGrantCollection),
		states: db.Collection(larkOAuthStateCollection),
	}
}

func (s *LarkOAuthGrantStore) SaveState(ctx context.Context, state LarkOAuthState) error {
	if s == nil || s.states == nil {
		return NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	_, err := s.states.ReplaceOne(ctx, bson.M{"state": state.State}, state, options.Replace().SetUpsert(true))
	return err
}

func (s *LarkOAuthGrantStore) ConsumeState(ctx context.Context, stateID string) (*LarkOAuthState, error) {
	if s == nil || s.states == nil {
		return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	stateID = strings.TrimSpace(stateID)
	var state LarkOAuthState
	err := s.states.FindOneAndDelete(ctx, bson.M{
		"state": stateID,
		"expiresAt": bson.M{"$gt": time.Now().UTC()},
	}).Decode(&state)
	if err == mongo.ErrNoDocuments {
		return nil, NewError(400, "QUALITY_LARK_OAUTH_STATE_INVALID", "飞书授权状态无效或已过期，请重新发起授权", true)
	}
	if err != nil {
		return nil, err
	}
	return &state, nil
}

func (s *LarkOAuthGrantStore) UpsertGrant(ctx context.Context, grant LarkOAuthGrant) error {
	if s == nil || s.grants == nil {
		return NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	grant.UpdatedAt = time.Now().UTC()
	_, err := s.grants.ReplaceOne(ctx, bson.M{
		"userId": grant.UserID, "objectId": grant.ObjectID,
	}, grant, options.Replace().SetUpsert(true))
	return err
}

func (s *LarkOAuthGrantStore) GetGrant(ctx context.Context, userID, objectID string) (*LarkOAuthGrant, error) {
	if s == nil || s.grants == nil {
		return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	var grant LarkOAuthGrant
	err := s.grants.FindOne(ctx, bson.M{
		"userId": strings.TrimSpace(userID),
		"objectId": strings.TrimSpace(objectID),
	}).Decode(&grant)
	if err == mongo.ErrNoDocuments {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &grant, nil
}
