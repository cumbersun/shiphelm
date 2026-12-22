package handler

import (
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	vibeImportTestSpace = "00000000-0000-0000-0000-000000000101"
	vibeImportTestActor = "00000000-0000-0000-0000-000000000001"
	vibeImportTestUser  = "00000000-0000-0000-0000-000000000002"
)

type vibeImportEnvelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

type vibeImportTopicRow struct {
	ID            string
	Version       int64
	CreatedBy     string
	UpdatedBy     string
	Title         string
	IsVisible     bool
	IsDelivered   bool
	NeedsFollowUp bool
	LegacyPayload []byte
}

func TestVibeShareImportIntegration(t *testing.T) {
	if strings.TrimSpace(os.Getenv("VIBE_SHARE_IMPORT_TEST_DSN")) == "" {
		t.Skip("VIBE_SHARE_IMPORT_TEST_DSN not set (dedicated PostgreSQL URL)")
	}

	t.Run("insert and identical upsert are idempotent", func(t *testing.T) {
		db, svcCtx := newVibeImportTestContext(t)
		item := validVibeImportItem("source-idempotent", "Original title")
		first := postVibeImport(t, svcCtx, adminVibeImportContext(), types.VibeShareImportRequest{SpaceID: vibeImportTestSpace, Mode: "insert", Items: []types.VibeShareLegacyTopic{item}})
		if first.Code != http.StatusOK || first.Response.Created != 1 || first.Response.Failed != 0 {
			t.Fatalf("insert status=%d response=%+v message=%q", first.Code, first.Response, first.Envelope.Message)
		}
		if len(first.Response.Items) != 1 || first.Response.Items[0].Action != "created" {
			t.Fatalf("insert item=%+v", first.Response.Items)
		}
		before := readVibeImportTopic(t, db, first.Response.Items[0].TopicID)

		second := postVibeImport(t, svcCtx, adminVibeImportContext(), types.VibeShareImportRequest{SpaceID: vibeImportTestSpace, Items: []types.VibeShareLegacyTopic{item}})
		if second.Code != http.StatusOK || second.Response.Skipped != 1 || second.Response.Created != 0 || second.Response.Updated != 0 {
			t.Fatalf("identical upsert status=%d response=%+v message=%q", second.Code, second.Response, second.Envelope.Message)
		}
		if got := second.Response.Items[0].TopicID; got != before.ID {
			t.Fatalf("identical upsert topic id=%q, want %q", got, before.ID)
		}
		after := readVibeImportTopic(t, db, before.ID)
		if after.Version != before.Version || after.ID != before.ID {
			t.Fatalf("identical upsert changed identity/version: before=%+v after=%+v", before, after)
		}
		assertVibeImportTopicCount(t, db, 1)
	})

	t.Run("changed upsert preserves creator and unschedules hidden topic", func(t *testing.T) {
		db, svcCtx := newVibeImportTestContext(t)
		firstItem := validVibeImportItem("source-change", "Before change")
		first := postVibeImport(t, svcCtx, adminVibeImportContext(), types.VibeShareImportRequest{SpaceID: vibeImportTestSpace, Mode: "insert", Items: []types.VibeShareLegacyTopic{firstItem}})
		if first.Code != http.StatusOK || first.Response.Created != 1 {
			t.Fatalf("initial insert status=%d response=%+v", first.Code, first.Response)
		}
		before := readVibeImportTopic(t, db, first.Response.Items[0].TopicID)
		if count := countVibeImportRows(t, db, "vibe_share_session_items", "topic_id = ?", before.ID); count != 1 {
			t.Fatalf("initial topic session item count=%d, want 1", count)
		}

		changed := firstItem
		changed.Title = "After change"
		changed.Status = "hidden"
		changed.IsImplemented = true
		changed.NeedsFollowUp = true
		second := postVibeImport(t, svcCtx, adminVibeImportContext(), types.VibeShareImportRequest{SpaceID: vibeImportTestSpace, Items: []types.VibeShareLegacyTopic{changed}})
		if second.Code != http.StatusOK || second.Response.Updated != 1 || second.Response.Failed != 0 {
			t.Fatalf("changed upsert status=%d response=%+v", second.Code, second.Response)
		}
		after := readVibeImportTopic(t, db, before.ID)
		if after.ID != before.ID || after.Version != before.Version+1 || after.CreatedBy != before.CreatedBy || after.UpdatedBy != vibeImportTestActor {
			t.Fatalf("changed upsert identity/audit/version: before=%+v after=%+v", before, after)
		}
		if after.Title != changed.Title || after.IsVisible || !after.IsDelivered || !after.NeedsFollowUp {
			t.Fatalf("changed upsert fields=%+v", after)
		}
		if count := countVibeImportRows(t, db, "vibe_share_session_items", "topic_id = ?", before.ID); count != 0 {
			t.Fatalf("hidden topic remains scheduled: %d session items", count)
		}
	})

	t.Run("unknown speaker warning retains payload and does not invent user", func(t *testing.T) {
		db, svcCtx := newVibeImportTestContext(t)
		item := validVibeImportItem("source-speaker", "Unknown speaker")
		item.SpeakerIDs = []string{"@missing-speaker"}
		item.Speaker = "Missing Speaker"
		item.Attachments = []types.VibeShareLegacyAttachment{{ID: "attachment-1", Name: "deck.pdf", Size: 42, ContentType: "application/pdf", DownloadURL: "https://example.test/deck.pdf"}}
		out := postVibeImport(t, svcCtx, adminVibeImportContext(), types.VibeShareImportRequest{SpaceID: vibeImportTestSpace, Mode: "insert", Items: []types.VibeShareLegacyTopic{item}})
		if out.Code != http.StatusOK || out.Response.Created != 1 || out.Response.Failed != 0 {
			t.Fatalf("speaker import status=%d response=%+v", out.Code, out.Response)
		}
		if !containsVibeImportString(out.Response.Items[0].Warnings, "SPEAKER_UNRESOLVED") {
			t.Fatalf("warnings=%v, want unresolved-speaker warning", out.Response.Items[0].Warnings)
		}
		row := readVibeImportTopic(t, db, out.Response.Items[0].TopicID)
		var payload map[string]any
		if err := json.Unmarshal(row.LegacyPayload, &payload); err != nil {
			t.Fatalf("legacy payload is not JSON: %v", err)
		}
		if payload["id"] != item.ID || countVibeImportRows(t, db, "vibe_share_topic_users", "topic_id = ?", row.ID) != 0 {
			t.Fatalf("payload or speaker rows lost: payload=%v speakerRows=%d", payload, countVibeImportRows(t, db, "vibe_share_topic_users", "topic_id = ?", row.ID))
		}
		topic, err := logic.NewVibeShareLogic(adminVibeImportContext(), svcCtx).GetTopic(row.ID)
		if err != nil || len(topic.SpeakerIDs) != 0 || len(topic.Speakers) != 1 || topic.Speakers[0].ID != "" || topic.Speakers[0].Name != item.Speaker {
			t.Fatalf("unresolved speaker display=%+v err=%v", topic, err)
		}
		listed, err := logic.NewVibeShareLogic(adminVibeImportContext(), svcCtx).ListTopics(types.VibeShareTopicQuery{SpaceID: vibeImportTestSpace, Keyword: item.Speaker})
		if err != nil || len(listed.Items) != 1 || listed.Items[0].ID != row.ID {
			t.Fatalf("search by historical speaker=%+v err=%v", listed, err)
		}
	})

	t.Run("mixed speakers retain source order and unresolved labels", func(t *testing.T) {
		_, svcCtx := newVibeImportTestContext(t)
		item := validVibeImportItem("source-mixed-speakers", "Mixed speakers")
		item.SpeakerIDs = []string{"@missing-first", "@known-speaker", "manual-last"}
		item.Speaker = "Missing First、Known Speaker、Missing Last"
		out := postVibeImport(t, svcCtx, adminVibeImportContext(), types.VibeShareImportRequest{SpaceID: vibeImportTestSpace, Mode: "insert", Items: []types.VibeShareLegacyTopic{item}})
		if out.Code != http.StatusOK || out.Response.Created != 1 || out.Response.Failed != 0 {
			t.Fatalf("mixed speaker import status=%d response=%+v", out.Code, out.Response)
		}
		topic, err := logic.NewVibeShareLogic(adminVibeImportContext(), svcCtx).GetTopic(out.Response.Items[0].TopicID)
		if err != nil || len(topic.SpeakerIDs) != 1 || topic.SpeakerIDs[0] != vibeImportTestUser || len(topic.Speakers) != 3 {
			t.Fatalf("mixed speakers=%+v err=%v", topic, err)
		}
		if topic.Speakers[0].ID != "" || topic.Speakers[0].Name != "Missing First" || topic.Speakers[1].ID != vibeImportTestUser || topic.Speakers[1].Name != "Known Speaker" || topic.Speakers[2].ID != "" || topic.Speakers[2].Name != "Missing Last" {
			t.Fatalf("mixed speaker order=%+v", topic.Speakers)
		}
	})

	t.Run("mismatched external IDs keep the historical display name", func(t *testing.T) {
		_, svcCtx := newVibeImportTestContext(t)
		item := validVibeImportItem("source-mismatched-speakers", "Mismatched speakers")
		item.SpeakerIDs = []string{"external-1", "external-2", "external-3"}
		item.Speaker = "Legacy Host"
		out := postVibeImport(t, svcCtx, adminVibeImportContext(), types.VibeShareImportRequest{SpaceID: vibeImportTestSpace, Mode: "insert", Items: []types.VibeShareLegacyTopic{item}})
		if out.Code != http.StatusOK || out.Response.Created != 1 || out.Response.Failed != 0 {
			t.Fatalf("mismatched speaker import status=%d response=%+v", out.Code, out.Response)
		}
		topic, err := logic.NewVibeShareLogic(adminVibeImportContext(), svcCtx).GetTopic(out.Response.Items[0].TopicID)
		if err != nil || len(topic.SpeakerIDs) != 0 || len(topic.Speakers) != 1 || topic.Speakers[0].ID != "" || topic.Speakers[0].Name != item.Speaker {
			t.Fatalf("mismatched speaker display=%+v err=%v", topic, err)
		}
	})

	t.Run("dry run reads existing identity and writes nothing", func(t *testing.T) {
		db, svcCtx := newVibeImportTestContext(t)
		item := validVibeImportItem("source-dry-run", "Existing topic")
		created := postVibeImport(t, svcCtx, adminVibeImportContext(), types.VibeShareImportRequest{SpaceID: vibeImportTestSpace, Mode: "insert", Items: []types.VibeShareLegacyTopic{item}})
		if created.Code != http.StatusOK || created.Response.Created != 1 {
			t.Fatalf("seed insert status=%d response=%+v", created.Code, created.Response)
		}
		before := readVibeImportTopic(t, db, created.Response.Items[0].TopicID)
		beforeSessions := countVibeImportRows(t, db, "vibe_share_session_items", "topic_id = ?", before.ID)
		dry := postVibeImport(t, svcCtx, adminVibeImportContext(), types.VibeShareImportRequest{SpaceID: vibeImportTestSpace, Mode: "dry_run", Items: []types.VibeShareLegacyTopic{item}})
		if dry.Code != http.StatusOK || dry.Response.Valid != 1 || dry.Response.Failed != 0 || len(dry.Response.Items) != 1 {
			t.Fatalf("dry run status=%d response=%+v", dry.Code, dry.Response)
		}
		if dry.Response.Items[0].TopicID != before.ID {
			t.Fatalf("dry run topic id=%q, want existing %q", dry.Response.Items[0].TopicID, before.ID)
		}
		if dry.Response.Items[0].Normalized == nil || dry.Response.Items[0].Normalized.Title != item.Title || dry.Response.Items[0].Normalized.FunctionKey != "FE" {
			t.Fatalf("dry run normalized=%+v", dry.Response.Items[0].Normalized)
		}
		after := readVibeImportTopic(t, db, before.ID)
		if after.Version != before.Version || after.Title != before.Title || countVibeImportRows(t, db, "vibe_share_topics", "space_id = ?", vibeImportTestSpace) != 1 || countVibeImportRows(t, db, "vibe_share_session_items", "topic_id = ?", before.ID) != beforeSessions {
			t.Fatalf("dry run changed database: before=%+v after=%+v sessions before=%d after=%d", before, after, beforeSessions, countVibeImportRows(t, db, "vibe_share_session_items", "topic_id = ?", before.ID))
		}
	})

	t.Run("known speaker resolves after legacy marker", func(t *testing.T) {
		db, svcCtx := newVibeImportTestContext(t)
		item := validVibeImportItem("source-known-speaker", "Known speaker")
		item.SpeakerIDs = []string{"@known-speaker"}
		out := postVibeImport(t, svcCtx, adminVibeImportContext(), types.VibeShareImportRequest{SpaceID: vibeImportTestSpace, Mode: "insert", Items: []types.VibeShareLegacyTopic{item}})
		if out.Code != http.StatusOK || out.Response.Created != 1 || out.Response.Failed != 0 {
			t.Fatalf("known speaker import status=%d response=%+v", out.Code, out.Response)
		}
		if got := countVibeImportRows(t, db, "vibe_share_topic_users", "topic_id = ? AND user_id = ?", out.Response.Items[0].TopicID, vibeImportTestUser); got != 1 {
			t.Fatalf("known speaker rows=%d, want 1", got)
		}
		if containsVibeImportString(out.Response.Items[0].Warnings, "SPEAKER_UNRESOLVED") {
			t.Fatalf("resolved speaker unexpectedly warned: %v", out.Response.Items[0].Warnings)
		}
	})

	t.Run("single failed row rolls back topic, speaker, material, and session", func(t *testing.T) {
		db, svcCtx := newVibeImportTestContext(t)
		item := validVibeImportItem("source-rollback", "Rollback row")
		item.SpeakerIDs = []string{"known-speaker", "known-speaker"}
		out := postVibeImport(t, svcCtx, adminVibeImportContext(), types.VibeShareImportRequest{SpaceID: vibeImportTestSpace, Mode: "insert", Items: []types.VibeShareLegacyTopic{item}})
		if out.Code != http.StatusOK || out.Response.Failed != 1 || len(out.Response.Items) != 1 || out.Response.Items[0].Action != "failed" {
			t.Fatalf("rollback row status=%d response=%+v", out.Code, out.Response)
		}
		if countVibeImportRows(t, db, "vibe_share_topics", "legacy_source_id = ?", item.ID) != 0 || countVibeImportRows(t, db, "vibe_share_topic_users", "topic_id NOT IN (SELECT id FROM vibe_share_topics)") != 0 || countVibeImportRows(t, db, "vibe_share_materials", "topic_id NOT IN (SELECT id FROM vibe_share_topics)") != 0 || countVibeImportRows(t, db, "vibe_share_session_items", "topic_id NOT IN (SELECT id FROM vibe_share_topics)") != 0 {
			t.Fatal("failed row left related rows after rollback")
		}
	})
	t.Run("duplicate batch rows are deterministic and failed row has no writes", func(t *testing.T) {
		db, svcCtx := newVibeImportTestContext(t)
		first := validVibeImportItem("source-duplicate", "First duplicate")
		second := validVibeImportItem("source-duplicate", "Second duplicate")
		invalid := validVibeImportItem("source-invalid", "Invalid row")
		invalid.ShareDate = "not-a-date"
		out := postVibeImport(t, svcCtx, adminVibeImportContext(), types.VibeShareImportRequest{SpaceID: vibeImportTestSpace, Mode: "insert", Items: []types.VibeShareLegacyTopic{first, second, invalid}})
		if out.Code != http.StatusOK || out.Response.Created != 1 || out.Response.Failed != 2 {
			t.Fatalf("duplicate batch status=%d response=%+v", out.Code, out.Response)
		}
		if len(out.Response.Items) != 3 || out.Response.Items[0].Action != "created" || out.Response.Items[1].Action != "failed" || out.Response.Items[2].Action != "failed" {
			t.Fatalf("duplicate batch item order/actions=%+v", out.Response.Items)
		}
		assertVibeImportTopicCount(t, db, 1)
		if countVibeImportRows(t, db, "vibe_share_topics", "legacy_source_id = ?", invalid.ID) != 0 || countVibeImportRows(t, db, "vibe_share_materials", "topic_id NOT IN (SELECT id FROM vibe_share_topics)") != 0 {
			t.Fatal("failed row left imported topic/material rows")
		}
	})

	t.Run("concurrent upsert creates one source row", func(t *testing.T) {
		db, svcCtx := newVibeImportTestContext(t)
		item := validVibeImportItem("source-concurrent", "Concurrent topic")
		const calls = 8
		responses := make(chan vibeImportCallResult, calls)
		var wg sync.WaitGroup
		for i := 0; i < calls; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				responses <- postVibeImport(t, svcCtx, adminVibeImportContext(), types.VibeShareImportRequest{SpaceID: vibeImportTestSpace, Items: []types.VibeShareLegacyTopic{item}})
			}()
		}
		wg.Wait()
		close(responses)
		ids := map[string]bool{}
		for result := range responses {
			if result.Code != http.StatusOK || result.Response.Failed != 0 || len(result.Response.Items) != 1 {
				t.Fatalf("concurrent response status=%d response=%+v message=%q", result.Code, result.Response, result.Envelope.Message)
			}
			ids[result.Response.Items[0].TopicID] = true
		}
		if len(ids) != 1 || ids[""] {
			t.Fatalf("concurrent upserts returned ids=%v", ids)
		}
		assertVibeImportTopicCount(t, db, 1)
	})

	t.Run("authentication and mode validation errors", func(t *testing.T) {
		_, svcCtx := newVibeImportTestContext(t)
		item := validVibeImportItem("source-errors", "Error topic")
		unauthenticated := postVibeImport(t, svcCtx, context.Background(), types.VibeShareImportRequest{SpaceID: vibeImportTestSpace, Items: []types.VibeShareLegacyTopic{item}})
		if unauthenticated.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated status=%d body=%s", unauthenticated.Code, unauthenticated.RawBody)
		}
		invalidMode := postVibeImport(t, svcCtx, adminVibeImportContext(), types.VibeShareImportRequest{SpaceID: vibeImportTestSpace, Mode: "unsupported", Items: []types.VibeShareLegacyTopic{item}})
		if invalidMode.Code != http.StatusBadRequest {
			t.Fatalf("invalid mode status=%d body=%s", invalidMode.Code, invalidMode.RawBody)
		}
	})
}

func TestVibeShareImportWildcardCreatesSingleGlobalTopic(t *testing.T) {
	if strings.TrimSpace(os.Getenv("VIBE_SHARE_IMPORT_TEST_DSN")) == "" {
		t.Skip("VIBE_SHARE_IMPORT_TEST_DSN not set (dedicated PostgreSQL URL)")
	}
	db, svcCtx := newVibeImportTestContext(t)
	for _, table := range []string{"vibe_share_topics", "vibe_share_sessions"} {
		mustVibeImportExec(t, db, "ALTER TABLE "+table+" ALTER COLUMN space_id SET NOT NULL")
	}
	migration, err := os.ReadFile("../../sql/migrations/migrate_vibe_share_global_space.sql")
	if err != nil {
		t.Fatal(err)
	}
	mustVibeImportExec(t, db, strings.ReplaceAll(string(migration), "public.", ""))
	item := validVibeImportItem("wildcard-single-copy", "Wildcard global topic")
	req := types.VibeShareImportRequest{SpaceID: "*", Mode: "upsert", Items: []types.VibeShareLegacyTopic{item}}

	first := postVibeImport(t, svcCtx, adminVibeImportContext(), req)
	if first.Code != http.StatusOK || first.Response.Created != 1 || first.Response.Failed != 0 {
		t.Fatalf("first wildcard import status=%d response=%+v", first.Code, first.Response)
	}
	if got := countVibeImportRows(t, db, "vibe_share_topics", "legacy_source_id = ? AND space_id IS NULL", item.ID); got != 1 {
		t.Fatalf("global topic rows after first import=%d, want 1", got)
	}
	if got := countVibeImportRows(t, db, "vibe_share_topics", "legacy_source_id = ? AND space_id IS NOT NULL", item.ID); got != 0 {
		t.Fatalf("space-scoped copies after wildcard import=%d, want 0", got)
	}

	second := postVibeImport(t, svcCtx, adminVibeImportContext(), req)
	if second.Code != http.StatusOK || second.Response.Skipped != 1 || second.Response.Failed != 0 {
		t.Fatalf("repeated wildcard import status=%d response=%+v", second.Code, second.Response)
	}
	if got := countVibeImportRows(t, db, "vibe_share_topics", "legacy_source_id = ?", item.ID); got != 1 {
		t.Fatalf("topic rows after repeated import=%d, want 1", got)
	}
}

func TestVibeShareImportPeriodAssetsIntegration(t *testing.T) {
	if strings.TrimSpace(os.Getenv("VIBE_SHARE_IMPORT_TEST_DSN")) == "" {
		t.Skip("VIBE_SHARE_IMPORT_TEST_DSN not set")
	}
	db, svcCtx := newVibeImportTestContext(t)
	item := validVibeImportItem("source-period-assets", "Period assets")
	asset := types.VibeShareLegacyPeriodAsset{MeetingTaskTitle: "本期会议纪要", MeetingTaskURL: "https://example.test/notes", VideoTitle: "本期会议视频", VideoURL: "https://example.test/video", MeetingTodos: []types.VibeShareLegacyMeetingTodo{{ID: "todo-1", Text: "跟进", Owner: "@all"}}}
	out := postVibeImport(t, svcCtx, adminVibeImportContext(), types.VibeShareImportRequest{SpaceID: vibeImportTestSpace, Mode: "insert", Items: []types.VibeShareLegacyTopic{item}, PeriodAssets: map[string]types.VibeShareLegacyPeriodAsset{"2026-09-01": asset}})
	if out.Code != http.StatusOK || out.Response.Created != 1 {
		t.Fatalf("period assets import status=%d response=%+v", out.Code, out.Response)
	}
	var sessionID string
	if err := db.Table("vibe_share_sessions").Select("id").Where("space_id IS NULL AND share_date=?", "2026-09-01").Scan(&sessionID).Error; err != nil || sessionID == "" {
		t.Fatalf("session lookup failed: %v id=%q", err, sessionID)
	}
	if got := countVibeImportRows(t, db, "vibe_share_sessions", "share_date=? AND space_id IS NOT NULL", "2026-09-01"); got != 0 {
		t.Fatalf("space-bound sessions after import=%d, want 0", got)
	}
	var videoURL string
	if err := db.Table("vibe_share_session_docs").Select("doc_url").Where("session_id=? AND doc_type='meeting_video'", sessionID).Scan(&videoURL).Error; err != nil || videoURL != asset.VideoURL {
		t.Fatalf("video asset=%q err=%v", videoURL, err)
	}
	var generated string
	if err := db.Table("vibe_share_copywriting").Select("generated_text").Where("session_id=? AND copy_type='post_todo'", sessionID).Scan(&generated).Error; err != nil || !strings.Contains(generated, asset.MeetingTaskURL) {
		t.Fatalf("meeting asset=%q err=%v", generated, err)
	}
}

type vibeImportCallResult struct {
	Code     int
	Envelope vibeImportEnvelope
	Response types.VibeShareImportResponse
	RawBody  string
}

func postVibeImport(t *testing.T, svcCtx *svc.ServiceContext, ctx context.Context, req types.VibeShareImportRequest) vibeImportCallResult {
	t.Helper()
	payload := struct {
		Topics       []types.VibeShareLegacyTopic                `json:"topics"`
		PeriodAssets map[string]types.VibeShareLegacyPeriodAsset `json:"periodAssets,omitempty"`
	}{Topics: req.Items, PeriodAssets: req.PeriodAssets}

	var body strings.Builder
	writer := multipart.NewWriter(&body)
	file, err := writer.CreateFormFile("file", "vibecoding.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewEncoder(file).Encode(payload); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{
		"spaceId": req.SpaceID,
		"source":  req.Source,
		"mode":    req.Mode,
	} {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	handler := ImportVibeShareTopicsFileHandler(svcCtx)
	httpReq := httptest.NewRequest(http.MethodPost, "/api/vibe-share/topics:import-file", strings.NewReader(body.String())).WithContext(ctx)
	httpReq.Header.Set("Content-Type", writer.FormDataContentType())
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httpReq)
	result := vibeImportCallResult{Code: recorder.Code, RawBody: recorder.Body.String()}
	if err := json.Unmarshal(recorder.Body.Bytes(), &result.Envelope); err != nil {
		t.Fatalf("decode response status=%d body=%s: %v", recorder.Code, recorder.Body.String(), err)
	}
	if len(result.Envelope.Data) != 0 && string(result.Envelope.Data) != "null" {
		if err := json.Unmarshal(result.Envelope.Data, &result.Response); err != nil {
			t.Fatalf("decode import response status=%d body=%s: %v", recorder.Code, recorder.Body.String(), err)
		}
	}
	return result
}

func adminVibeImportContext() context.Context {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, vibeImportTestActor)
	return context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"is_system_admin": true})
}

func validVibeImportItem(id, title string) types.VibeShareLegacyTopic {
	return types.VibeShareLegacyTopic{
		ID: id, Title: title, Platform: "FE", ShareDate: "2026-09-01", ShareDuration: 20,
		ShareCategory: "AI产品", Status: "published", MaterialURL: "https://example.test/material",
	}
}

func containsVibeImportString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func newVibeImportTestContext(t *testing.T) (*gorm.DB, *svc.ServiceContext) {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("VIBE_SHARE_IMPORT_TEST_DSN"))
	root, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	rootSQL, err := root.DB()
	if err != nil {
		t.Fatal(err)
	}
	schema := "vibe_share_import_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := root.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	// The real migration expects these extensions. They are created only in the
	// database's extension namespace; all test tables remain in the temp schema.
	if err := root.Exec(`CREATE EXTENSION IF NOT EXISTS pgcrypto`).Error; err != nil {
		t.Fatal(err)
	}
	if err := root.Exec(`CREATE EXTENSION IF NOT EXISTS pg_trgm`).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = rootSQL.Close()
	})
	t.Cleanup(func() {
		_ = root.Exec("DROP SCHEMA " + schema + " CASCADE").Error
	})

	testDSN := dsn
	u, err := url.Parse(dsn)
	if err != nil || u.Scheme == "" {
		t.Fatalf("VIBE_SHARE_IMPORT_TEST_DSN must be a PostgreSQL URL: %v", err)
	}
	query := u.Query()
	query.Set("search_path", schema+",public")
	u.RawQuery = query.Encode()
	testDSN = u.String()
	// Match the production connection's simple protocol when testing JSONB writes.
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: testDSN, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	dbSQL, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dbSQL.Close() })

	mustVibeImportExec(t, db, `CREATE TABLE spaces (id UUID PRIMARY KEY, name TEXT NOT NULL DEFAULT 'test space')`)
	mustVibeImportExec(t, db, `CREATE TABLE users (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(), user_key VARCHAR(64) NOT NULL,
		username VARCHAR(64) NOT NULL, avatar_url TEXT, department VARCHAR(128), status VARCHAR(16) NOT NULL,
		last_login_at TIMESTAMPTZ, created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), created_by UUID REFERENCES users(id),
		updated_by UUID REFERENCES users(id), deleted_at TIMESTAMPTZ, extra JSONB NOT NULL DEFAULT '{}'::jsonb,
		CONSTRAINT uk_vibe_import_user_key UNIQUE (user_key))`)
	mustVibeImportExec(t, db, `CREATE UNIQUE INDEX uk_vibe_import_username_nonempty ON users(username) WHERE username <> ''`)
	mustVibeImportExec(t, db, `INSERT INTO spaces(id) VALUES (?)`, vibeImportTestSpace)
	mustVibeImportExec(t, db, `INSERT INTO users(id,user_key,username,status) VALUES (?,?,?,?), (?,?,?,?)`, vibeImportTestActor, "system", "System", "ACTIVE", vibeImportTestUser, "known-speaker", "Known Speaker", "ACTIVE")

	for _, migrationPath := range []string{"../../sql/migrations/add_vibe_share.sql", "../../sql/migrations/add_vibe_share_import.sql"} {
		migration, err := os.ReadFile(migrationPath)
		if err != nil {
			t.Fatal(err)
		}
		migrationSQL := strings.ReplaceAll(string(migration), "public.", "")
		mustVibeImportExec(t, db, migrationSQL)
	}
	return db, &svc.ServiceContext{DefaultDB: db, ModelStores: svc.ModelStores{UsersModel: model.NewUsersModel(sqlx.NewSqlConnFromDB(dbSQL))}}
}

func mustVibeImportExec(t *testing.T, db *gorm.DB, query string, args ...any) {
	t.Helper()
	if err := db.Exec(query, args...).Error; err != nil {
		t.Fatalf("test SQL failed: %v\n%s", err, query)
	}
}

func readVibeImportTopic(t *testing.T, db *gorm.DB, id string) vibeImportTopicRow {
	t.Helper()
	var row vibeImportTopicRow
	if err := db.Table("vibe_share_topics").Select("id,version,created_by,updated_by,title,is_visible,is_delivered,needs_follow_up,legacy_payload").Where("id = ?", id).Scan(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.ID == "" {
		t.Fatalf("topic %q not found", id)
	}
	return row
}

func countVibeImportRows(t *testing.T, db *gorm.DB, table, where string, args ...any) int {
	t.Helper()
	var count int64
	if err := db.Table(table).Where(where, args...).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return int(count)
}

func assertVibeImportTopicCount(t *testing.T, db *gorm.DB, want int) {
	t.Helper()
	if got := countVibeImportRows(t, db, "vibe_share_topics", "space_id = ?", vibeImportTestSpace); got != want {
		t.Fatalf("topic count=%d, want %d", got, want)
	}
}
