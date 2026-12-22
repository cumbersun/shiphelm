package logic

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/review"
)

// qualitySelectedArtifact is the FINAL document chosen for one quality-review cycle.
type qualitySelectedArtifact struct {
	Record repo.ArtifactRecord
	Format string
	Lark   *review.LarkObject
}

type qualityLarkCandidate struct {
	Record   repo.ArtifactRecord
	Parsed   *review.LarkObject
	Format   string
	Explicit bool
	Score    int
}

// qualityReviewCandidate is a user-selectable FINAL document for quality review.
type qualityReviewCandidate struct {
	ArtifactID string `json:"artifactId"`
	Title      string `json:"title"`
	FileName   string `json:"fileName"`
	Kind       string `json:"kind"` // md | link
	Format     string `json:"format"`
	Category   string `json:"category"` // PRD (display tag)
}

// listQualityReviewCandidates returns every FINAL Markdown file and eligible
// Lark LINK that a user may pick for quality review. Order: newest first.
func listQualityReviewCandidates(records []repo.ArtifactRecord) []qualityReviewCandidate {
	out := make([]qualityReviewCandidate, 0)
	for _, record := range records {
		if candidate, ok := qualityReviewCandidateFromRecord(record); ok {
			out = append(out, candidate)
		}
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			left := findRecordByID(records, out[i].ArtifactID)
			right := findRecordByID(records, out[j].ArtifactID)
			if left == nil || right == nil {
				continue
			}
			if qualityArtifactNewer(right, left) {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func qualityReviewCandidateFromRecord(record repo.ArtifactRecord) (qualityReviewCandidate, bool) {
	kind := strings.TrimSpace(record.ArtifactKind)
	title := strings.TrimSpace(record.Title)
	fileName := strings.TrimSpace(record.FileName)
	if title == "" {
		title = fileName
	}
	if fileName == "" {
		fileName = title
	}
	if strings.EqualFold(kind, "FILE") {
		format := review.NormalizeQualityFormat(record.Format, record.FileName, record.MimeType)
		if format == "" {
			return qualityReviewCandidate{}, false
		}
		return qualityReviewCandidate{
			ArtifactID: record.ID,
			Title:      title,
			FileName:   fileName,
			Kind:       "md",
			Format:     format,
			Category:   "PRD",
		}, true
	}
	if strings.EqualFold(kind, "LINK") {
		parsed, ok := review.ParseLarkURL(record.SourceURL)
		if !ok {
			return qualityReviewCandidate{}, false
		}
		format := review.QualityFormatForLarkObjType(parsed.ObjType)
		if format == "" {
			return qualityReviewCandidate{}, false
		}
		if title == "" && parsed != nil {
			title = parsed.Token
			fileName = parsed.Token
		}
		return qualityReviewCandidate{
			ArtifactID: record.ID,
			Title:      title,
			FileName:   fileName,
			Kind:       "link",
			Format:     format,
			Category:   "PRD",
		}, true
	}
	return qualityReviewCandidate{}, false
}

func findRecordByID(records []repo.ArtifactRecord, id string) *repo.ArtifactRecord {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	for i := range records {
		if records[i].ID == id {
			return &records[i]
		}
	}
	return nil
}

// selectQualityReviewTargetByID resolves a user-confirmed FINAL artifact.
func selectQualityReviewTargetByID(records []repo.ArtifactRecord, artifactID string) (*qualitySelectedArtifact, error) {
	artifactID = strings.TrimSpace(artifactID)
	if artifactID == "" {
		return nil, review.NewError(400, "QUALITY_ARTIFACT_REQUIRED", "请选择要审查的物料", false)
	}
	record := findRecordByID(records, artifactID)
	if record == nil {
		return nil, review.NewError(409, "QUALITY_ARTIFACT_NOT_FOUND", "所选物料不存在或不是最终产物", true)
	}
	candidate, ok := qualityReviewCandidateFromRecord(*record)
	if !ok {
		return nil, review.NewError(409, "QUALITY_ARTIFACT_NOT_ELIGIBLE", "所选物料不是可审查的 MD 或飞书链接", true)
	}
	if candidate.Kind == "link" {
		parsed, _ := review.ParseLarkURL(record.SourceURL)
		return &qualitySelectedArtifact{Record: *record, Format: candidate.Format, Lark: parsed}, nil
	}
	return &qualitySelectedArtifact{Record: *record, Format: candidate.Format}, nil
}

// selectQualityReviewTarget picks one FINAL Markdown file or Lark LINK per
// PrdQualityReview-Lark coexistence rules. Ambiguous explicit PRD markers return
// QUALITY_LARK_SOURCE_AMBIGUOUS without a selection.
// Used only when no candidate exists for auto-pass / unsupported paths; human
// confirmation is required whenever listQualityReviewCandidates is non-empty.
func selectQualityReviewTarget(records []repo.ArtifactRecord, requirementHint string) (*qualitySelectedArtifact, error) {
	markdown, _ := selectLatestFinalMarkdown(records)
	candidates := collectQualityLarkCandidates(records, requirementHint)

	var explicit []qualityLarkCandidate
	for _, candidate := range candidates {
		if candidate.Explicit {
			explicit = append(explicit, candidate)
		}
	}
	if len(explicit) == 1 {
		return qualitySelectedFromLark(explicit[0]), nil
	}
	if len(explicit) > 1 {
		return nil, review.NewError(409, "QUALITY_LARK_SOURCE_AMBIGUOUS", "存在多个显式 PRD 飞书链接，请只保留一个后再审查", true)
	}
	if markdown != nil {
		format := review.NormalizeQualityFormat(markdown.Format, markdown.FileName, markdown.MimeType)
		return &qualitySelectedArtifact{Record: *markdown, Format: format}, nil
	}
	if len(candidates) == 0 {
		if qualityHasUnresolvedLarkLinks(records) {
			return nil, review.NewError(409, "QUALITY_LARK_LINK_INVALID", "当前飞书链接类型暂不支持审查，请使用 docx/sheet/bitable/妙记直链", true)
		}
		return nil, nil
	}
	best := candidates[0]
	for _, candidate := range candidates[1:] {
		if qualityLarkCandidateBetter(candidate, best) {
			best = candidate
		}
	}
	return qualitySelectedFromLark(best), nil
}

func qualityHasUnresolvedLarkLinks(records []repo.ArtifactRecord) bool {
	for _, record := range records {
		if !strings.EqualFold(strings.TrimSpace(record.ArtifactKind), "LINK") {
			continue
		}
		parsed, ok := review.ParseLarkURL(record.SourceURL)
		if !ok {
			continue
		}
		if review.QualityFormatForLarkObjType(parsed.ObjType) == "" {
			return true
		}
	}
	return false
}

func qualitySelectedFromLark(candidate qualityLarkCandidate) *qualitySelectedArtifact {
	return &qualitySelectedArtifact{
		Record: candidate.Record,
		Format: candidate.Format,
		Lark:   candidate.Parsed,
	}
}

func collectQualityLarkCandidates(records []repo.ArtifactRecord, requirementHint string) []qualityLarkCandidate {
	out := make([]qualityLarkCandidate, 0)
	hint := strings.TrimSpace(requirementHint)
	for _, record := range records {
		if !strings.EqualFold(strings.TrimSpace(record.ArtifactKind), "LINK") {
			continue
		}
		parsed, ok := review.ParseLarkURL(record.SourceURL)
		if !ok {
			continue
		}
		format := review.QualityFormatForLarkObjType(parsed.ObjType)
		if format == "" {
			continue
		}
		titleBlob := strings.TrimSpace(record.Title) + " " + strings.TrimSpace(record.FileName)
		explicit := parsed.ExplicitPrdMark || review.HasExplicitPrdMarker(titleBlob, "")
		out = append(out, qualityLarkCandidate{
			Record:   record,
			Parsed:   parsed,
			Format:   format,
			Explicit: explicit,
			Score:    scoreQualityLarkCandidate(record, parsed, hint),
		})
	}
	return out
}

func scoreQualityLarkCandidate(record repo.ArtifactRecord, parsed *review.LarkObject, requirementHint string) int {
	score := 0
	title := strings.ToLower(strings.TrimSpace(record.Title) + " " + strings.TrimSpace(record.FileName))
	urlLower := strings.ToLower(strings.TrimSpace(record.SourceURL))
	if containsAnyFold(title, "prd", "需求", "产品说明") {
		score += 100
	}
	hint := strings.ToLower(strings.TrimSpace(requirementHint))
	if hint != "" && (strings.Contains(urlLower, hint) || strings.Contains(title, hint)) {
		score += 40
	}
	if requirementHint != "" && titleSimilarityBonus(title, strings.ToLower(requirementHint)) {
		score += 20
	}
	if containsAnyFold(title, "排期", "技术方案", "测试用例") {
		score -= 50
	}
	// Minutes titled as meeting notes stay eligible; do not apply the -50 minutes penalty.
	_ = parsed
	return score
}

func containsAnyFold(haystack string, needles ...string) bool {
	for _, needle := range needles {
		if needle != "" && strings.Contains(haystack, strings.ToLower(needle)) {
			return true
		}
	}
	return false
}

func titleSimilarityBonus(title, hint string) bool {
	title = strings.TrimSpace(title)
	hint = strings.TrimSpace(hint)
	if title == "" || hint == "" {
		return false
	}
	if strings.Contains(title, hint) || strings.Contains(hint, title) {
		return true
	}
	// Cheap rune overlap for CJK titles without pulling a fuzzy library.
	titleRunes := uniqueRunes(title)
	hintRunes := uniqueRunes(hint)
	if len(hintRunes) == 0 {
		return false
	}
	overlap := 0
	for r := range hintRunes {
		if titleRunes[r] {
			overlap++
		}
	}
	return overlap*2 >= len(hintRunes)
}

func uniqueRunes(value string) map[rune]bool {
	out := make(map[rune]bool)
	for _, r := range value {
		if unicode.IsSpace(r) {
			continue
		}
		out[unicode.ToLower(r)] = true
	}
	return out
}

func qualityLarkCandidateBetter(candidate, current qualityLarkCandidate) bool {
	if candidate.Score != current.Score {
		return candidate.Score > current.Score
	}
	return qualityArtifactNewer(&candidate.Record, &current.Record)
}

func qualityArtifactRefFromLarkLink(record repo.ArtifactRecord, format string, parsed *review.LarkObject) *review.QualityArtifactRef {
	sourceURL := strings.TrimSpace(record.SourceURL)
	if parsed != nil && strings.TrimSpace(parsed.URL) != "" {
		sourceURL = parsed.URL
	}
	fileName := strings.TrimSpace(record.FileName)
	if fileName == "" {
		fileName = strings.TrimSpace(record.Title)
	}
	if fileName == "" && parsed != nil {
		fileName = parsed.Token
	}
	return &review.QualityArtifactRef{
		ArtifactID: record.ID,
		Checksum:   qualityLarkChecksum(record.ID, sourceURL),
		Format:     format,
		MimeType:   record.MimeType,
		FileName:   fileName,
		SizeBytes:  record.SizeBytes,
	}
}

func qualityLarkChecksum(artifactID, sourceURL string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(artifactID) + "\n" + strings.TrimSpace(sourceURL)))
	return "lark:" + hex.EncodeToString(sum[:8])
}

func qualityLarkContentHash(sourceURL string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(sourceURL)))
	return "sha256:" + hex.EncodeToString(sum[:])
}
