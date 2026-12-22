package repo

import (
	"context"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"testing"
)

func TestAgentTopicMongoBoundedProjectionAndCAS(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("page stays bounded and projects safe fields", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, mt.DB.Name()+".topic_documents", mtest.FirstBatch, bson.D{{Key: "docId", Value: "doc_a"}, {Key: "title", Value: "safe"}}))
		store := NewAgentTopicRepository(mt.DB)
		rows, e := store.Page(context.Background(), "documents", bson.M{"topicId": "top_a", "$or": bson.A{bson.M{"visibility": bson.M{"$ne": "private"}}, bson.M{"createdByUserId": "actor"}}}, "doc_0", 11)
		if e != nil || len(rows) != 1 {
			mt.Fatal(rows, e)
		}
		ev := mt.GetStartedEvent()
		pipeline, _ := ev.Command.Lookup("pipeline").Array().Values()
		_ = pipeline
		raw := ev.Command.String()
		for _, needle := range []string{"doc_0", "$gt", "$limit", "11", "createdByUserId", "$project"} {
			if !containsAgent(raw, needle) {
				mt.Fatalf("missing %s: %s", needle, raw)
			}
		}
		if containsAgent(raw, "systemPrompt") {
			mt.Fatal(raw)
		}
	})
	mt.Run("CAS misses cannot silently update", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateSuccessResponse(bson.E{Key: "value", Value: nil}))
		_, e := NewAgentTopicRepository(mt.DB).Patch(context.Background(), "documents", "doc_a", bson.M{"version": 2}, bson.M{"title": "new"}, "op1")
		if e != ErrAgentTopicConflict {
			mt.Fatal(e)
		}
		cmd := mt.GetStartedEvent().Command.String()
		for _, needle := range []string{"version", "2", "_agentOperation", "op1", "$inc"} {
			if !containsAgent(cmd, needle) {
				mt.Fatal(cmd)
			}
		}
	})
}
func containsAgent(s, part string) bool {
	for i := 0; i+len(part) <= len(s); i++ {
		if s[i:i+len(part)] == part {
			return true
		}
	}
	return false
}

func TestAgentMissionArtifactDoesNotPublishOwnerlessLegacyOutbox(t *testing.T) {
	enabled := WebhookPublishEnabled()
	SetWebhookPublishEnabled(true)
	defer SetWebhookPublishEnabled(enabled)
	ctx := WithAgentMissionArtifactOwner(context.Background(), "mission-1")
	// No connection is needed: request_events/event-consumer owns this scoped event.
	if e := insertArtifactWebhookEvent(ctx, nil, ArtifactRecord{ID: "artifact-1"}, ArtifactWebhookContext{}, "artifact.created"); e != nil {
		t.Fatal(e)
	}
}
