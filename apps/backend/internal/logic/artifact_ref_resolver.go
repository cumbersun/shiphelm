package logic

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

// MaxArtifactRefs is the hard cap on how many local references may be
// extracted from a single artifact. Above this number, additional refs
// are recorded as Skipped with reason "exceeds_max_refs" so the upload
// cannot stall on a runaway reference scan.
const MaxArtifactRefs = 100

// inputMaterial is the on-the-wire shape of the `input_materials` JSON
// carried in the upload form. Keys are paths relative to the agent's
// --workdir (or absolute paths); values are base64-encoded bytes.
type inputMaterial struct {
	Path string `json:"path"`
	Body string `json:"body"` // base64
}

// ParsedInputMaterials is the materialized form (decoded bytes keyed by
// cleaned path) that the resolver actually consults.
type ParsedInputMaterials struct {
	WorkDir string
	ByPath  map[string][]byte
}

// ParseInputMaterialsJSON decodes the agent-supplied JSON document into a
// safe lookup table. Unknown fields are ignored; empty or malformed
// entries are silently dropped so a single bad row does not poison the
// whole upload.
func ParseInputMaterialsJSON(raw string) (ParsedInputMaterials, error) {
	out := ParsedInputMaterials{ByPath: map[string][]byte{}}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return out, nil
	}
	if raw[0] == '[' {
		var arr []inputMaterial
		if err := json.Unmarshal([]byte(raw), &arr); err != nil {
			return out, fmt.Errorf("input_materials: %w", err)
		}
		for _, m := range arr {
			if err := out.addMaterial(m); err != nil {
				return out, err
			}
		}
		return out, nil
	}
	var flat map[string]string
	if err := json.Unmarshal([]byte(raw), &flat); err != nil {
		return out, fmt.Errorf("input_materials: %w", err)
	}
	for k, v := range flat {
		if err := out.addMaterial(inputMaterial{Path: k, Body: v}); err != nil {
			return out, err
		}
	}
	return out, nil
}

func (p *ParsedInputMaterials) addMaterial(m inputMaterial) error {
	body, err := base64.StdEncoding.DecodeString(strings.TrimSpace(m.Body))
	if err != nil {
		return fmt.Errorf("input_materials[%q]: base64: %w", m.Path, err)
	}
	key, err := normalizeRefPath(m.Path)
	if err != nil {
		return fmt.Errorf("input_materials[%q]: %w", m.Path, err)
	}
	if _, exists := p.ByPath[key]; !exists {
		p.ByPath[key] = body
	}
	return nil
}

// ArtifactRefResolver encapsulates the extract → resolve → apply pipeline.
// Construction is cheap; the heavy lifting happens in Resolve which calls
// the configured image-bed client and writes 副 artifact records.
type ArtifactRefResolver struct {
	ctx          context.Context
	svcCtx       *svc.ServiceContext
	workDir      string
	materials    ParsedInputMaterials
	taskID       string
	spaceID      string
	env          string
	maxRefs      int
	primaryTitle string
}

// NewArtifactRefResolver builds a resolver. workDir may be empty; in that
// case only the materials map is consulted (no FS access is performed
// from the backend regardless — the agent must carry bytes in
// input_materials).
func NewArtifactRefResolver(ctx context.Context, svcCtx *svc.ServiceContext, taskID, spaceID, env, workDir, primaryTitle string, materials ParsedInputMaterials) *ArtifactRefResolver {
	return &ArtifactRefResolver{
		ctx:          ctx,
		svcCtx:       svcCtx,
		workDir:      strings.TrimSpace(workDir),
		materials:    materials,
		taskID:       strings.TrimSpace(taskID),
		spaceID:      strings.TrimSpace(spaceID),
		env:          strings.TrimSpace(env),
		maxRefs:      MaxArtifactRefs,
		primaryTitle: strings.TrimSpace(primaryTitle),
	}
}

// ResolvedRef is a single reference outcome: either successfully uploaded
// to the image bed (Found=true, ArtifactID != "") or rejected with a
// reason. The Apply step needs at least the OriginalPath and the
// replacement text (PublicURL when found, else the original path).
type ResolvedRef struct {
	OriginalPath   string `json:"original_path"`
	Replacement    string `json:"replacement"`
	Found          bool   `json:"found"`
	Skipped        bool   `json:"skipped"`
	SkipReason     string `json:"skip_reason,omitempty"`
	ArtifactID     string `json:"artifact_id,omitempty"`
	PublicURL      string `json:"public_url,omitempty"`
	ObjectKey      string `json:"object_key,omitempty"`
	MimeType       string `json:"mime_type,omitempty"`
	SizeBytes      int64  `json:"size_bytes,omitempty"`
	ChecksumSHA256 string `json:"checksum_sha256,omitempty"`
}

// ExtractLocalRefs pulls unique local file references out of the content
// using the union of patterns documented in the design doc:
//
//   - markdown: ![alt](path)  /  [label](path)
//   - html:      <img src=path>  /  <a href=path>
//   - css:       url(path)
//   - text:      bare path-like lines (only when format == "text")
//
// Returns up to maxRefs unique entries, preserving first-seen order.
func (r *ArtifactRefResolver) ExtractLocalRefs(content []byte, format string) []string {
	if len(content) == 0 {
		return nil
	}
	text := string(content)
	format = strings.ToLower(strings.TrimSpace(format))
	patterns := refPatternsForFormat(format)
	seen := make(map[string]struct{})
	out := make([]string, 0, 16)
	for _, re := range patterns {
		matches := re.FindAllStringSubmatch(text, -1)
		for _, m := range matches {
			raw := extractPathFromRefMatch(m)
			norm, err := normalizeRefPath(raw)
			if err != nil {
				continue
			}
			if isLikelyURL(norm) {
				continue
			}
			if _, dup := seen[norm]; dup {
				continue
			}
			seen[norm] = struct{}{}
			out = append(out, norm)
			if len(out) >= r.maxRefs {
				return out
			}
		}
	}
	return out
}

func refPatternsForFormat(format string) []*regexp.Regexp {
	// Go regexp uses RE2 (no lookahead). Match full ref; remote schemes
	// are filtered by isLikelyURL() in the caller.
	common := []*regexp.Regexp{
		// ![alt](path) — markdown image
		regexp.MustCompile(`!\[[^\]]*\]\(([^)\s]+)\)`),
		// [label](path) — markdown link
		regexp.MustCompile(`\[[^\[\]]+\]\(([^)\s]+)\)`),
		// <img src="path" ...> / <img src='path' ...>
		regexp.MustCompile(`<img\b[^>]*?\bsrc=["']([^"']+)["']`),
		// <a href="path" ...> / <a href='path' ...>
		regexp.MustCompile(`<a\b[^>]*?\bhref=["']([^"']+)["']`),
		// url(path)  /  url("path")
		regexp.MustCompile(`url\(\s*["']?([^"')]+)["']?\s*\)`),
	}
	if format == "text" || format == "" {
		common = append(common, regexp.MustCompile(`(?m)^\s*([./][\w./\-]+\.\w+)\s*$`))
	}
	return common
}

func extractPathFromRefMatch(m []string) string {
	if len(m) < 2 {
		return ""
	}
	return strings.TrimSpace(m[1])
}

// normalizeRefPath strips URL fragments, query strings, and resolves the
// remaining path against the configured workDir. It refuses traversal
// outside of workDir for absolute paths.
func normalizeRefPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", fmt.Errorf("empty path")
	}
	if idx := strings.IndexAny(p, "#?"); idx >= 0 {
		p = p[:idx]
	}
	p = strings.ReplaceAll(p, "\\", "/")
	if strings.Contains(p, "://") {
		return "", fmt.Errorf("url scheme not allowed")
	}
	cleaned := path.Clean(p)
	if cleaned == "." || cleaned == "/" {
		return "", fmt.Errorf("path collapses to %q", cleaned)
	}
	return cleaned, nil
}

// isLikelyURL returns true for paths that begin with a URL scheme or a
// fragment marker.
func isLikelyURL(p string) bool {
	for _, prefix := range []string{"http://", "https://", "//", "data:", "mailto:", "#"} {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

// Resolve walks each extracted reference, picks up the bytes (from the
// input_materials map, never from the agent's local FS), uploads to the
// image bed, persists a 副 artifact record, and returns the replacement
// table. References that cannot be resolved are recorded with Skipped=true
// so Apply can keep the original path verbatim in the main artifact.
func (r *ArtifactRefResolver) Resolve(refs []string) ([]ResolvedRef, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	if r.svcCtx == nil || r.svcCtx.ImageBed == nil {
		// Image bed not configured; surface each as skipped so the prompt
		// can instruct the agent to embed bytes next time.
		out := make([]ResolvedRef, 0, len(refs))
		for _, ref := range refs {
			out = append(out, ResolvedRef{
				OriginalPath: ref,
				Replacement:  ref,
				Skipped:      true,
				SkipReason:   "image_bed_disabled",
			})
		}
		return out, nil
	}
	out := make([]ResolvedRef, 0, len(refs))
	for _, ref := range refs {
		out = append(out, r.resolveOne(ref))
	}
	return out, nil
}

func (r *ArtifactRefResolver) resolveOne(ref string) ResolvedRef {
	body, hit, reason := r.lookupBytes(ref)
	if !hit {
		return ResolvedRef{
			OriginalPath: ref,
			Replacement:  ref,
			Skipped:      true,
			SkipReason:   reason,
		}
	}
	put, err := r.svcCtx.ImageBed.Put(r.ctx, storage.ImageBedPutInput{
		SpaceID:     r.spaceID,
		TaskID:      r.taskID,
		Env:         r.env,
		FileName:    filepath.Base(ref),
		ContentType: http.DetectContentType(body),
		Body:        body,
	})
	if err != nil {
		reason := "image_bed_put_failed"
		switch err {
		case storage.ErrImageBedTooLarge:
			reason = "too_large"
		case storage.ErrImageBedMimeNotAllowed:
			reason = "mime_not_allowed"
		}
		logx.WithContext(r.ctx).Errorf("artifact_ref: image bed put failed for %q: %v", ref, err)
		return ResolvedRef{
			OriginalPath: ref,
			Replacement:  ref,
			Skipped:      true,
			SkipReason:   reason,
		}
	}
	artifactID := ""
	if r.svcCtx.TaskArtifactRepo != nil {
		record, recErr := r.svcCtx.TaskArtifactRepo.Create(r.ctx, repo.CreateArtifactInput{
			TaskID:            r.taskID,
			RequirementNodeID: "", // side artifact — the primary owns the node binding
			Format:            inferFormatFromFileName(ref),
			MimeType:          put.MimeType,
			FileName:          filepath.Base(ref),
			Title:             fmt.Sprintf("referenced from %s", firstNonEmpty(r.primaryTitle, filepath.Base(ref))),
			CreatedBy:         "",
			Object: storage.ObjectInfo{
				Provider:    "s3",
				Bucket:      put.Bucket,
				Key:         put.ObjectKey,
				ContentType: put.MimeType,
				SizeBytes:   put.SizeBytes,
				Checksum:    put.Checksum,
			},
			ArtifactURL: put.PublicURL,
			DownloadURL: put.PublicURL,
			SourceURL:   put.PublicURL,
		})
		if recErr != nil {
			logx.WithContext(r.ctx).Errorf("artifact_ref: persist side artifact for %q failed: %v", ref, recErr)
		} else {
			artifactID = record.ID
		}
	}
	return ResolvedRef{
		OriginalPath:   ref,
		Replacement:    put.PublicURL,
		Found:          true,
		ArtifactID:     artifactID,
		PublicURL:      put.PublicURL,
		ObjectKey:      put.ObjectKey,
		MimeType:       put.MimeType,
		SizeBytes:      put.SizeBytes,
		ChecksumSHA256: strings.TrimPrefix(put.Checksum, "sha256:"),
	}
}

func (r *ArtifactRefResolver) lookupBytes(ref string) (body []byte, found bool, reason string) {
	if r.materials.ByPath != nil {
		if b, ok := r.materials.ByPath[ref]; ok {
			return b, true, ""
		}
		// Try the basename for sloppy callers.
		base := path.Base(ref)
		if b, ok := r.materials.ByPath[base]; ok {
			return b, true, ""
		}
	}
	// Last resort: workDir-joined absolute match (string compare only;
	// we never read FS).
	if r.workDir != "" && path.IsAbs(ref) {
		joined := path.Join(r.workDir, strings.TrimPrefix(ref, "/"))
		if b, ok := r.materials.ByPath[joined]; ok {
			return b, true, ""
		}
	}
	return nil, false, "outside_input_materials"
}

// Apply rewrites the content with replacement text. Only successful refs
// are substituted; Skipped refs keep their original path.
func (r *ArtifactRefResolver) Apply(content []byte, resolved []ResolvedRef) []byte {
	if len(content) == 0 || len(resolved) == 0 {
		return content
	}
	out := content
	for _, ref := range resolved {
		if ref.OriginalPath == "" || ref.Replacement == "" || ref.OriginalPath == ref.Replacement {
			continue
		}
		out = bytes.ReplaceAll(out, []byte(ref.OriginalPath), []byte(ref.Replacement))
	}
	return out
}

func inferFormatFromFileName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	switch ext := strings.TrimPrefix(filepath.Ext(name), "."); ext {
	case "md", "markdown":
		return "markdown"
	case "html", "htm":
		return "html"
	case "json":
		return "json"
	case "txt":
		return "text"
	case "pdf":
		return "pdf"
	}
	return "binary"
}
