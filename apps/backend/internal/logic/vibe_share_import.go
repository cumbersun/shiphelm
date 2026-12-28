package logic

import (
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	vibeShareLegacySource = "vibecoding-json"
	vibeShareImportInsert = "insert"
	vibeShareImportUpsert = "upsert"
	vibeShareImportDryRun = "dry_run"
)

type VibeShareImportError struct {
	Status  int
	Message string
}

func (e *VibeShareImportError) Error() string { return e.Message }

type vibeShareImportedSpeaker struct {
	UserID string
	Name   string
	Order  int
}

type normalizedVibeShareLegacyTopic struct {
	SourceID            string
	Title               string
	FunctionKey         string
	ShareCategory       string
	DurationMinutes     int
	ShareDate           string
	SpeakerIDs          []string
	Speakers            []vibeShareImportedSpeaker
	MaterialURL         string
	MaterialDescription string
	IsCodriveIntegrated bool
	IsDelivered         bool
	NeedsFollowUp       bool
	IsVisible           bool
	SubmittedAt         *time.Time
}

func normalizeVibeShareLegacyTopic(item types.VibeShareLegacyTopic) (normalizedVibeShareLegacyTopic, []string, error) {
	id := strings.TrimSpace(item.ID)
	if id == "" || len(id) > 255 {
		return normalizedVibeShareLegacyTopic{}, nil, errors.New("id must contain 1..255 characters")
	}
	title := strings.TrimSpace(item.Title)
	if title == "" || utf8.RuneCountInString(title) > 100 {
		return normalizedVibeShareLegacyTopic{}, nil, errors.New("title must contain 1..100 characters")
	}
	function := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(item.Platform), " ", ""))
	if !containsVibeShareFunction(function) {
		return normalizedVibeShareLegacyTopic{}, nil, errors.New("platform is invalid")
	}
	category := strings.TrimSpace(item.ShareCategory)
	switch category {
	case "组织提效", "内部提效":
		category = "internal_efficiency"
	case "新方向探索", "AI产品":
		category = "ai_product"
	}
	if category != "internal_efficiency" && category != "ai_product" && category != "codrive" {
		return normalizedVibeShareLegacyTopic{}, nil, errors.New("shareCategory is invalid")
	}
	date := strings.TrimSpace(item.ShareDate)
	if parsed, err := time.Parse("2006-01-02", date); err != nil || parsed.Format("2006-01-02") != date {
		return normalizedVibeShareLegacyTopic{}, nil, errors.New("shareDate must use YYYY-MM-DD")
	}
	duration := item.ShareDuration
	if duration == 0 {
		duration = 20
	}
	if duration < 0 {
		return normalizedVibeShareLegacyTopic{}, nil, errors.New("shareDuration must be positive")
	}
	materialURL := strings.TrimSpace(item.MaterialURL)
	if materialURL == "" {
		materialURL = strings.TrimSpace(item.Material)
	}
	if materialURL == "-" || materialURL == "..." {
		materialURL = ""
	}
	if materialURL != "" {
		parsed, err := url.Parse(materialURL)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
			materialURL = ""
		}
	}
	status := strings.ToLower(strings.TrimSpace(item.Status))
	if status != "published" && status != "hidden" {
		return normalizedVibeShareLegacyTopic{}, nil, errors.New("status is invalid")
	}
	var submittedAt *time.Time
	if raw := strings.TrimSpace(item.SubmittedAt); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return normalizedVibeShareLegacyTopic{}, nil, errors.New("submittedAt must use RFC3339")
		}
		submittedAt = &parsed
	}
	speakerIDs := item.SpeakerIDs
	if len(speakerIDs) == 0 && strings.TrimSpace(item.Speaker) != "" {
		speakerIDs = []string{strings.TrimSpace(item.Speaker)}
	}
	warnings := []string{}
	if len(item.Attachments) > 0 {
		warnings = append(warnings, "ATTACHMENTS_METADATA_ONLY")
	}
	return normalizedVibeShareLegacyTopic{
		SourceID: id, Title: title, FunctionKey: function, ShareCategory: category,
		DurationMinutes: duration, ShareDate: date, SpeakerIDs: speakerIDs,
		MaterialURL: materialURL, MaterialDescription: strings.TrimSpace(item.MaterialTitle),
		IsCodriveIntegrated: item.IncludedInCodrive, IsDelivered: item.IsImplemented,
		NeedsFollowUp: item.NeedsFollowUp, IsVisible: status != "hidden", SubmittedAt: submittedAt,
	}, warnings, nil
}

func containsVibeShareFunction(value string) bool {
	for _, function := range types.VibeShareFunctions {
		if string(function) == value {
			return true
		}
	}
	return false
}

func (l *VibeShareLogic) resolveImportSpeakers(db *gorm.DB, topic *normalizedVibeShareLegacyTopic, warnings *[]string) error {
	seen := make(map[string]bool, len(topic.SpeakerIDs))
	for i, source := range topic.SpeakerIDs {
		key := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(source), "@"))
		if key == "" {
			*warnings = append(*warnings, "SPEAKER_UNRESOLVED")
			continue
		}
		lookupKeys := []string{key}
		if strings.HasPrefix(strings.ToLower(key), "manual-") {
			legacyName := key[len("manual-"):]
			if separator := strings.IndexByte(legacyName, '-'); separator >= 0 {
				legacyName = legacyName[:separator]
			}
			lookupKeys = append(lookupKeys, legacyName)
		}
		var candidates []struct{ ID, UserKey, Username string }
		if err := db.Table("users").Select("id,user_key,username").Where("deleted_at IS NULL AND (LOWER(LTRIM(user_key,'@')) IN ? OR LOWER(LTRIM(username,'@')) IN ?)", lowerStrings(lookupKeys), lowerStrings(lookupKeys)).Limit(3).Find(&candidates).Error; err != nil {
			return err
		}
		matches := make([]int, 0, len(candidates))
		for index, candidate := range candidates {
			candidateKey := strings.TrimPrefix(candidate.UserKey, "@")
			candidateName := strings.TrimPrefix(candidate.Username, "@")
			for _, lookupKey := range lookupKeys {
				if strings.EqualFold(candidateKey, lookupKey) {
					matches = append(matches, index)
					break
				}
				if strings.EqualFold(candidateName, lookupKey) {
					matches = append(matches, index)
					break
				}
			}
		}
		if len(matches) != 1 {
			*warnings = append(*warnings, "SPEAKER_UNRESOLVED")
			continue
		}
		user := candidates[matches[0]]
		if seen[user.ID] {
			return errors.New("speakerIds contains duplicate user")
		}
		seen[user.ID] = true
		topic.Speakers = append(topic.Speakers, vibeShareImportedSpeaker{UserID: user.ID, Name: user.Username, Order: i + 1})
	}
	return nil
}

func lowerStrings(values []string) []string {
	lowered := make([]string, len(values))
	for i, value := range values {
		lowered[i] = strings.ToLower(value)
	}
	return lowered
}

func (l *VibeShareLogic) ImportTopics(req *types.VibeShareImportRequest) (*types.VibeShareImportResponse, error) {
	if req == nil {
		return nil, &VibeShareImportError{400, "request is required"}
	}
	if l.userID() == "" {
		return nil, &VibeShareImportError{401, "authentication is required"}
	}
	spaceID := strings.TrimSpace(req.SpaceID)
	if spaceID == "" {
		return nil, &VibeShareImportError{400, "spaceId is required"}
	}
	if !isVibeShareWildcardSpaceID(spaceID) {
		if _, err := uuid.Parse(spaceID); err != nil {
			return nil, &VibeShareImportError{400, "spaceId is invalid"}
		}
	}
	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = vibeShareLegacySource
	}
	if source != vibeShareLegacySource {
		return nil, &VibeShareImportError{400, "source is invalid"}
	}
	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = vibeShareImportUpsert
	}
	if mode != vibeShareImportInsert && mode != vibeShareImportUpsert && mode != vibeShareImportDryRun {
		return nil, &VibeShareImportError{400, "mode is invalid"}
	}
	if len(req.Items) == 0 || len(req.Items) > 500 {
		return nil, &VibeShareImportError{400, "items must contain between 1 and 500 records"}
	}
	admin := IsSystemAdminFromCtx(l.ctx)
	if !admin && (isVibeShareWildcardSpaceID(spaceID) || !IsManagedSpaceFromCtx(l.ctx, spaceID) || len(req.PeriodAssets) > 0) {
		return nil, ErrVibeShareForbidden
	}
	db, err := l.db()
	if err != nil {
		if mode == vibeShareImportDryRun {
			out := &types.VibeShareImportResponse{Mode: mode, Total: len(req.Items), Failed: len(req.Items), Items: make([]types.VibeShareImportItemResult, len(req.Items))}
			for i, item := range req.Items {
				out.Items[i].SourceID = strings.TrimSpace(item.ID)
				out.Items[i].Action = "failed"
				out.Items[i].Errors = []string{"import failed"}
			}
			return out, nil
		}
		return nil, &VibeShareImportError{503, "vibe share service unavailable"}
	}
	if !isVibeShareWildcardSpaceID(spaceID) {
		var space struct{ ID string }
		if err := db.Table("spaces").Select("id").Where("id=?", spaceID).First(&space).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, &VibeShareImportError{404, "space not found"}
			}
			return nil, &VibeShareImportError{503, "vibe share service unavailable"}
		}
	}
	out := &types.VibeShareImportResponse{Mode: mode, Total: len(req.Items), Items: make([]types.VibeShareImportItemResult, len(req.Items))}
	normalized := make([]normalizedVibeShareLegacyTopic, len(req.Items))
	seenSources := make(map[string]bool, len(req.Items))
	indices := make([]int, 0, len(req.Items))
	for i, item := range req.Items {
		result := &out.Items[i]
		result.SourceID = strings.TrimSpace(item.ID)
		value, warnings, err := normalizeVibeShareLegacyTopic(item)
		if err == nil && seenSources[value.SourceID] {
			err = errors.New("duplicate source id in request")
		}
		if err == nil {
			seenSources[value.SourceID] = true
			err = l.resolveImportSpeakers(db, &value, &warnings)
		}
		if err != nil {
			result.Action, result.Errors = "failed", []string{importItemError(err)}
			out.Failed++
			continue
		}
		result.Warnings = warnings
		normalized[i] = value
		indices = append(indices, i)
		if mode == vibeShareImportDryRun {
			result.Action = "valid"
			if len(warnings) > 0 {
				result.Action = "valid_with_warnings"
			}
			resolvedIDs := make([]string, 0, len(value.Speakers))
			for _, speaker := range value.Speakers {
				resolvedIDs = append(resolvedIDs, speaker.UserID)
			}
			result.Normalized = &types.VibeShareTopicWriteRequest{SpaceID: spaceID, Title: value.Title, FunctionKey: value.FunctionKey, ShareCategory: value.ShareCategory,
				DurationMinutes: value.DurationMinutes, ShareDate: value.ShareDate, SpeakerIDs: resolvedIDs,
				MaterialURL: value.MaterialURL, MaterialDescription: value.MaterialDescription,
				IsCodriveIntegrated: value.IsCodriveIntegrated, IsDelivered: value.IsDelivered,
				NeedsFollowUp: value.NeedsFollowUp, IsVisible: &value.IsVisible, Submit: true}
			var existing struct{ ID string }
			lookup := vibeShareWhereSpace(db.Table("vibe_share_topics").Select("id"), "space_id", spaceID).Where("legacy_source=? AND legacy_source_id=? AND deleted_at IS NULL", source, value.SourceID).First(&existing).Error
			if lookup == nil {
				result.TopicID = existing.ID
			} else if !errors.Is(lookup, gorm.ErrRecordNotFound) {
				return nil, &VibeShareImportError{503, "vibe share service unavailable"}
			}
			out.Valid++
		}
	}
	if mode == vibeShareImportDryRun {
		return out, nil
	}
	sort.SliceStable(indices, func(i, j int) bool {
		return normalized[indices[i]].ShareDate < normalized[indices[j]].ShareDate
	})
	for _, index := range indices {
		result := &out.Items[index]
		id, action, err := l.importOneTopic(db, spaceID, source, mode, req.Items[index], normalized[index])
		if err != nil {
			result.Action, result.Errors = "failed", []string{importItemError(err)}
			out.Failed++
			continue
		}
		result.TopicID, result.Action = id, action
		switch action {
		case "created":
			out.Created++
		case "updated":
			out.Updated++
		case "skipped":
			out.Skipped++
		}
	}
	if err := l.importPeriodAssets(db, req.PeriodAssets); err != nil {
		return nil, &VibeShareImportError{503, "vibe share period assets import failed"}
	}
	return out, nil
}

func (l *VibeShareLogic) importPeriodAssets(db *gorm.DB, assets map[string]types.VibeShareLegacyPeriodAsset) error {
	if len(assets) > 0 && !IsSystemAdminFromCtx(l.ctx) {
		return ErrVibeShareForbidden
	}
	for shareDate, asset := range assets {
		if _, err := time.Parse("2006-01-02", shareDate); err != nil {
			return errors.New("period asset date is invalid")
		}
		var session struct{ ID string }
		if err := db.Table("vibe_share_sessions").Select("id").Where("space_id IS NULL AND share_date=? AND archive_status='active'", shareDate).First(&session).Error; err != nil {
			continue
		}
		if strings.TrimSpace(asset.VideoURL) != "" {
			if err := db.Exec("INSERT INTO vibe_share_session_docs (session_id,doc_type,doc_name,doc_url,created_by,updated_by,created_at,updated_at) VALUES (?, 'meeting_video', ?, ?, ?, ?, ?, ?) ON CONFLICT (session_id,doc_type) DO UPDATE SET doc_name=EXCLUDED.doc_name,doc_url=EXCLUDED.doc_url,updated_by=EXCLUDED.updated_by,updated_at=EXCLUDED.updated_at", session.ID, strings.TrimSpace(asset.VideoTitle), strings.TrimSpace(asset.VideoURL), l.userID(), l.userID(), time.Now(), time.Now()).Error; err != nil {
				return err
			}
		}
		if strings.TrimSpace(asset.MeetingTaskURL) != "" || strings.TrimSpace(asset.MeetingNotes) != "" || len(asset.MeetingTodos) > 0 {
			generated, _ := json.Marshal(map[string]any{"meetingTaskTitle": asset.MeetingTaskTitle, "meetingTaskUrl": asset.MeetingTaskURL, "meetingNotes": asset.MeetingNotes, "meetingTodos": asset.MeetingTodos, "meetingNotesUpdatedAt": asset.MeetingNotesUpdatedAt})
			if err := db.Exec("INSERT INTO vibe_share_copywriting (session_id,copy_type,generated_text,updated_by,created_at,updated_at) VALUES (?, 'post_todo', ?, ?, ?, ?) ON CONFLICT (session_id,copy_type) DO UPDATE SET generated_text=EXCLUDED.generated_text,updated_by=EXCLUDED.updated_by,updated_at=EXCLUDED.updated_at", session.ID, string(generated), l.userID(), time.Now(), time.Now()).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func importItemError(err error) string {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "record not found"
	}
	if strings.Contains(err.Error(), "duplicate source") {
		return "duplicate source id"
	}
	if strings.Contains(err.Error(), "duplicate user") {
		return "speakerIds contains duplicate user"
	}
	return "import failed"
}

func (l *VibeShareLogic) importOneTopic(db *gorm.DB, spaceID, source, mode string, raw types.VibeShareLegacyTopic, item normalizedVibeShareLegacyTopic) (string, string, error) {
	tx := db.Begin()
	if tx.Error != nil {
		return "", "", tx.Error
	}
	rollback := func(err error) (string, string, error) { _ = tx.Rollback().Error; return "", "", err }
	// Serialize imports in this space, including first-time source IDs and session-number allocation.
	if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", spaceID).Error; err != nil {
		return rollback(err)
	}
	var existing struct {
		ID            string
		Version       int64
		LegacyPayload []byte
	}
	query := vibeShareWhereSpace(tx.Table("vibe_share_topics").Select("id,version,legacy_payload"), "space_id", spaceID).Where("legacy_source=? AND legacy_source_id=? AND deleted_at IS NULL", source, item.SourceID).First(&existing).Error
	if query != nil && !errors.Is(query, gorm.ErrRecordNotFound) {
		return rollback(query)
	}
	if query == nil {
		if mode == vibeShareImportInsert {
			return rollback(errors.New("duplicate source id"))
		}
		var prior types.VibeShareLegacyTopic
		if err := json.Unmarshal(existing.LegacyPayload, &prior); err != nil {
			return rollback(err)
		}
		if reflect.DeepEqual(prior, raw) {
			if err := tx.Commit().Error; err != nil {
				return "", "", err
			}
			return existing.ID, "skipped", nil
		}
		if err := l.writeImportedTopic(tx, existing.ID, existing.Version+1, spaceID, source, raw, item, false); err != nil {
			return rollback(err)
		}
		if err := tx.Commit().Error; err != nil {
			return "", "", err
		}
		return existing.ID, "updated", nil
	}
	id := uuid.NewString()
	if err := l.writeImportedTopic(tx, id, 1, spaceID, source, raw, item, true); err != nil {
		return rollback(err)
	}
	if err := tx.Commit().Error; err != nil {
		return "", "", err
	}
	return id, "created", nil
}

func (l *VibeShareLogic) writeImportedTopic(tx *gorm.DB, id string, version int64, spaceID, source string, raw types.VibeShareLegacyTopic, item normalizedVibeShareLegacyTopic, create bool) error {
	payload, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	now := time.Now()
	submittedAt := item.SubmittedAt
	if submittedAt == nil {
		submittedAt = &now
	}
	values := map[string]any{
		"space_id": vibeShareSpaceIDValue(spaceID), "title": item.Title, "function_key": item.FunctionKey, "share_category": item.ShareCategory,
		"duration_minutes": item.DurationMinutes, "share_date": item.ShareDate, "status": "submitted",
		"is_codrive_integrated": item.IsCodriveIntegrated, "is_delivered": item.IsDelivered, "needs_follow_up": item.NeedsFollowUp,
		"is_visible": item.IsVisible, "updated_by": l.userID(), "version": version, "submitted_at": submittedAt,
		"legacy_source": source, "legacy_source_id": item.SourceID, "legacy_payload": string(payload), "updated_at": now,
	}
	if create {
		values["id"], values["created_by"], values["created_at"] = id, l.userID(), now
		if err := tx.Table("vibe_share_topics").Create(values).Error; err != nil {
			return err
		}
	} else if err := tx.Table("vibe_share_topics").Where("id=? AND version=?", id, version-1).Updates(values).Error; err != nil {
		return err
	}
	if err := tx.Table("vibe_share_topic_users").Where("topic_id=?", id).Delete(nil).Error; err != nil {
		return err
	}
	for _, speaker := range item.Speakers {
		if err := tx.Table("vibe_share_topic_users").Create(map[string]any{"topic_id": id, "user_id": speaker.UserID, "display_name": speaker.Name, "sort_order": speaker.Order}).Error; err != nil {
			return err
		}
	}
	if err := tx.Table("vibe_share_materials").Where("topic_id=?", id).Delete(nil).Error; err != nil {
		return err
	}
	if item.MaterialURL != "" || item.MaterialDescription != "" {
		if err := tx.Table("vibe_share_materials").Create(map[string]any{"topic_id": id, "material_url": nilIfBlank(item.MaterialURL), "description": nilIfBlank(item.MaterialDescription), "provider": "legacy", "title_status": "pending"}).Error; err != nil {
			return err
		}
	}
	if !item.IsVisible {
		return tx.Table("vibe_share_session_items").Where("topic_id=?", id).Delete(nil).Error
	}
	return l.ensureSessionItem(tx, id, item.ShareDate)
}
