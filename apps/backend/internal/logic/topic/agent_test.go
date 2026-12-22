package topic

import (
	"context"
	mtopic "gateai_aicp/apps/backend/internal/model/topic"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"go.mongodb.org/mongo-driver/bson"
	"strings"
	"testing"
)

type agentRoomFake struct {
	repo.TopicRoomRepository
	room mtopic.Room
}

func (f agentRoomFake) Get(context.Context, string) (mtopic.Room, error) { return f.room, nil }
func (f agentRoomFake) TouchActivity(context.Context, string) error      { return nil }
func (f agentRoomFake) IncTopicCount(context.Context, string, int) error { return nil }

type agentThreadFake struct {
	repo.TopicThreadRepository
	thread mtopic.Thread
}

func (f agentThreadFake) Get(context.Context, string) (mtopic.Thread, error) { return f.thread, nil }

func (f agentThreadFake) IncrementStats(context.Context, string, int, float64, int) error { return nil }

type agentStoreFake struct {
	repo.AgentTopicRepository
	row      bson.M
	inserted bson.M
	patched  bson.M
}

func (f *agentStoreFake) Get(context.Context, string, string) (bson.M, error) { return f.row, nil }
func (f *agentStoreFake) Insert(_ context.Context, _, id string, row bson.M, op string) (bson.M, error) {
	f.inserted = row
	row["messageId"] = id
	row["_agentOperation"] = op
	return row, nil
}
func (f *agentStoreFake) Patch(_ context.Context, _, _ string, _, set bson.M, _ string) (bson.M, error) {
	f.patched = set
	return set, nil
}
func TestAgentTopicSafeHumanWriteAndPrivateDocument(t *testing.T) {
	store := &agentStoreFake{row: bson.M{"docId": "doc_1", "topicId": "top_1", "visibility": "private", "createdByUserId": "other", "version": 2, "content": "secret"}}
	s := New(&svc.ServiceContext{AgentTopicRepo: store, RoomRepo: agentRoomFake{room: mtopic.Room{RoomID: "rm_1", OwnerID: "actor"}}, ThreadRepo: agentThreadFake{thread: mtopic.Thread{TopicID: "top_1", RoomID: "rm_1"}}})
	if _, e := s.AgentGet(context.Background(), "actor", "documents", "doc_1"); e != ErrForbidden {
		t.Fatal("private leaked", e)
	}
	a := AgentMutation{Kind: "message", TopicID: "top_1", Fields: map[string]string{"content": "@产品经理 请看这条记录"}}
	r, e := s.AgentSave(context.Background(), "actor", a, "op-1")
	if e != nil {
		t.Fatal(e)
	}
	if store.inserted["role"] != "user" || store.inserted["authorUserId"] != "actor" || store.inserted["roundId"] != nil || r["orchestration_started"] != false {
		t.Fatal(store.inserted, r)
	}
	a.Fields["role"] = "system"
	if e = s.AgentValidate(context.Background(), "actor", a); e == nil {
		t.Fatal("role override accepted")
	}
	a = AgentMutation{Kind: "document", ID: "doc_1", TopicID: "top_1", ExpectedVersion: "2", Fields: map[string]string{"content": "overwrite"}}
	if e = s.AgentValidate(context.Background(), "actor", a); e != ErrForbidden {
		t.Fatal("private write", e)
	}
}

func TestAgentDocumentVersionDetectsNativeEditWithoutVersionIncrement(t *testing.T) {
	a := bson.M{"docId": "doc_a", "version": 1, "content": "before", "updatedAt": int64(123)}
	b := bson.M{"docId": "doc_a", "version": 1, "content": "native UI after", "updatedAt": int64(123)}
	if AgentVersion(a) == AgentVersion(b) {
		t.Fatal("native UI edit with unchanged numeric version is invisible")
	}
}

func TestAgentTopicDocumentRangeKeepsSnapshotVersion(t *testing.T) {
	store := &agentStoreFake{row: bson.M{"docId": "doc_1", "topicId": "top_1", "visibility": "shared", "version": 1, "content": strings.Repeat("字", 5000)}}
	s := New(&svc.ServiceContext{AgentTopicRepo: store, RoomRepo: agentRoomFake{room: mtopic.Room{RoomID: "rm_1", OwnerID: "actor"}}, ThreadRepo: agentThreadFake{thread: mtopic.Thread{TopicID: "top_1", RoomID: "rm_1"}}})
	first, e := s.AgentGetRange(context.Background(), "actor", "documents", "doc_1", 0, 4000, "")
	if e != nil {
		t.Fatal(e)
	}
	version := first["version"].(string)
	next, e := s.AgentGetRange(context.Background(), "actor", "documents", "doc_1", 4000, 1000, version)
	if e != nil || len([]rune(next["content"].(string))) != 1000 {
		t.Fatal(next, e)
	}
	store.row["content"] = "native edit"
	if _, e = s.AgentGetRange(context.Background(), "actor", "documents", "doc_1", 0, 4000, version); e != repo.ErrAgentTopicConflict {
		t.Fatal("mixed document snapshot", e)
	}
}

type agentPageFake struct {
	*agentStoreFake
	calls  int
	filter bson.M
}

func (f *agentPageFake) Page(_ context.Context, _ string, filter bson.M, _ string, _ int) ([]bson.M, error) {
	f.calls++
	f.filter = filter
	return []bson.M{{"topicId": "top_a", "roomId": "rm_a"}, {"topicId": "top_b", "roomId": "rm_a"}}, nil
}
func TestAgentTopicCursorBindsActorScopeAndKind(t *testing.T) {
	store := &agentPageFake{agentStoreFake: &agentStoreFake{}}
	s := New(&svc.ServiceContext{AgentTopicRepo: store, RoomRepo: agentRoomFake{room: mtopic.Room{RoomID: "rm_a", OwnerID: "actor", Collaborators: []mtopic.Collaborator{{UserID: "other"}}}}, ThreadRepo: agentThreadFake{}})
	page, e := s.AgentPage(context.Background(), "actor", "topics", "rm_a", "", "", 1)
	if e != nil {
		t.Fatal(e)
	}
	cursor := page["next_cursor"].(string)
	if cursor == "" || store.filter["roomId"] != "rm_a" {
		t.Fatal(page, store.filter)
	}
	if _, e = s.AgentPage(context.Background(), "other", "topics", "rm_a", "", cursor, 1); e != ErrAgentValidation {
		t.Fatal("cross actor cursor", e)
	}
	if store.calls != 1 {
		t.Fatal("mismatched cursor queried database")
	}
}
