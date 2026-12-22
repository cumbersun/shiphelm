package handler

import (
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
)

func TestVibeShareSessionOrderAllowsTopicsFromAnotherSpace(t *testing.T) {
	if strings.TrimSpace(os.Getenv("VIBE_SHARE_IMPORT_TEST_DSN")) == "" {
		t.Skip("VIBE_SHARE_IMPORT_TEST_DSN not set (dedicated PostgreSQL URL)")
	}
	db, svcCtx := newVibeImportTestContext(t)
	otherSpaceID := uuid.NewString()
	mustVibeImportExec(t, db, "INSERT INTO spaces(id) VALUES (?)", otherSpaceID)

	items := []types.VibeShareLegacyTopic{
		validVibeImportItem("order-cross-space-1", "Cross space topic 1"),
		validVibeImportItem("order-cross-space-2", "Cross space topic 2"),
	}
	firstImport := postVibeImport(t, svcCtx, adminVibeImportContext(), types.VibeShareImportRequest{
		SpaceID: vibeImportTestSpace, Mode: "insert", Items: items[:1],
	})
	secondImport := postVibeImport(t, svcCtx, adminVibeImportContext(), types.VibeShareImportRequest{
		SpaceID: otherSpaceID, Mode: "insert", Items: items[1:],
	})
	if firstImport.Code != 200 || firstImport.Response.Created != 1 || secondImport.Code != 200 || secondImport.Response.Created != 1 {
		t.Fatalf("topic import responses: first=%+v second=%+v", firstImport.Response, secondImport.Response)
	}
	var previousSessionID string
	if err := db.Table("vibe_share_session_items").Select("session_id").Where("topic_id=?", firstImport.Response.Items[0].TopicID).Scan(&previousSessionID).Error; err != nil || previousSessionID == "" {
		t.Fatalf("previous session lookup failed: %v id=%q", err, previousSessionID)
	}
	secondSessionID := ""
	if err := db.Table("vibe_share_session_items").Select("session_id").Where("topic_id=?", secondImport.Response.Items[0].TopicID).Scan(&secondSessionID).Error; err != nil || secondSessionID != previousSessionID {
		t.Fatalf("topics in separate spaces linked to sessions %q and %q; want one global session", previousSessionID, secondSessionID)
	}
	var sessionSpaceID *string
	if err := db.Table("vibe_share_sessions").Select("space_id").Where("id=?", previousSessionID).Scan(&sessionSpaceID).Error; err != nil {
		t.Fatal(err)
	}
	if sessionSpaceID != nil {
		t.Fatalf("created session space_id=%q, want NULL (API wildcard)", *sessionSpaceID)
	}

	sessionID := previousSessionID
	want := []string{secondImport.Response.Items[0].TopicID, firstImport.Response.Items[0].TopicID}
	if err := logic.NewVibeShareLogic(adminVibeImportContext(), svcCtx).ReplaceSessionOrder(sessionID, want); err != nil {
		t.Fatalf("ReplaceSessionOrder() rejected topics from another space: %v", err)
	}
	session, err := logic.NewVibeShareLogic(adminVibeImportContext(), svcCtx).GetSession(sessionID)
	if err != nil || session.SpaceID != "*" {
		t.Fatalf("GetSession() spaceId=%q err=%v, want wildcard", session.SpaceID, err)
	}
	sessions, err := logic.NewVibeShareLogic(adminVibeImportContext(), svcCtx).ListSessions(vibeImportTestSpace)
	if err != nil {
		t.Fatalf("ListSessions() error: %v", err)
	}
	foundGlobalSession := false
	for _, listed := range sessions {
		if listed.ID == sessionID && listed.SpaceID == "*" {
			foundGlobalSession = true
			break
		}
	}
	if !foundGlobalSession {
		t.Fatalf("ListSessions() did not return global session %q with spaceId=*", sessionID)
	}

	var got []struct {
		TopicID   string `gorm:"column:topic_id"`
		SortOrder int    `gorm:"column:sort_order"`
	}
	if err := db.Table("vibe_share_session_items").Select("topic_id,sort_order").Where("session_id=?", sessionID).Order("sort_order").Find(&got).Error; err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("session item count=%d, want %d", len(got), len(want))
	}
	for i, topicID := range want {
		if got[i].TopicID != topicID || got[i].SortOrder != i+1 {
			t.Fatalf("session item[%d]=%+v, want topic=%q sort_order=%d", i, got[i], topicID, i+1)
		}
	}
}
