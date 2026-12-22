package logic

import (
	"errors"
	"fmt"
	"mime"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/tool"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

const agentArtifactInlineMaxBytes int64 = 256 * 1024

var (
	ErrAgentArtifactNotFound                     = errors.New("artifact not found")
	ErrAgentArtifactContentUnsupported           = errors.New("artifact content is not supported for inline reading")
	ErrAgentArtifactDownloadTransportUnsupported = errors.New("artifact storage cannot provide an externally accessible download URL")
	ErrAgentArtifactStorageUnavailable           = errors.New("artifact storage is unavailable")
)

func (l *AgentMCPLogic) GetArtifact(artifactID, contentMode string) (*types.AgentArtifactGetResponse, error) {
	// REQ-3774 A：双接受 uuid 与 ART-123；传成别的种类的编号会当场说清期望的是哪一种。
	artifactID, err := l.resolveAgentArtifactRef(artifactID)
	if err != nil {
		return nil, err
	}
	if artifactID == "" {
		return nil, fmt.Errorf("%w: artifact_id is required", ErrAgentValidation)
	}
	contentMode = strings.ToLower(strings.TrimSpace(contentMode))
	if contentMode == "" {
		contentMode = "auto"
	}
	if contentMode != "auto" && contentMode != "inline" && contentMode != "download" && contentMode != "metadata" {
		return nil, fmt.Errorf("%w: content_mode must be auto, inline, download or metadata", ErrAgentValidation)
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.TaskArtifactRepo == nil {
		return nil, fmt.Errorf("artifact repository is not configured")
	}

	record, err := l.svcCtx.TaskArtifactRepo.Find(l.ctx, artifactID)
	if err != nil {
		if errors.Is(err, repo.ErrTaskNotFound) || errors.Is(err, model.ErrNotFound) {
			return nil, ErrAgentArtifactNotFound
		}
		return nil, err
	}
	if strings.TrimSpace(record.ID) == "" {
		return nil, ErrAgentArtifactNotFound
	}
	if err := l.ensureAgentArtifactReadable(record); err != nil {
		return nil, err
	}

	result := agentArtifactResponse(record)
	// REQ-3774 A：uuid 与编号一起给。编号为空（回填前的兜底状态）就只给 uuid，不报错。
	result.ArtifactNo = l.agentArtifactNo(result.ArtifactID)
	result.WorkItemNo = l.agentWorkItemNo(result.WorkItemID)
	if strings.EqualFold(strings.TrimSpace(record.ArtifactKind), "LINK") {
		if strings.TrimSpace(record.SourceURL) == "" {
			return nil, ErrAgentArtifactNotFound
		}
		result.SourceURL = strings.TrimSpace(record.SourceURL)
		return result, nil
	}

	if contentMode == "metadata" {
		return result, nil
	}
	isText := isAgentArtifactText(record.Format, record.MimeType)
	if contentMode == "inline" {
		if !isText {
			return nil, ErrAgentArtifactContentUnsupported
		}
		if record.SizeBytes > agentArtifactInlineMaxBytes {
			return nil, fmt.Errorf("%w: artifact exceeds the %d byte inline limit", ErrAgentResponseTooLarge, agentArtifactInlineMaxBytes)
		}
	}
	if l.svcCtx.StorageClient == nil {
		return nil, fmt.Errorf("%w: storage client is not configured", ErrAgentArtifactStorageUnavailable)
	}

	shouldInline := isText && contentMode != "download" && record.SizeBytes <= agentArtifactInlineMaxBytes
	if shouldInline {
		body, getErr := l.svcCtx.StorageClient.Get(l.ctx, record.ObjectKey)
		if getErr != nil {
			return nil, fmt.Errorf("%w: read artifact object: %v", ErrAgentArtifactStorageUnavailable, getErr)
		}
		if int64(len(body)) > agentArtifactInlineMaxBytes {
			if contentMode == "inline" {
				return nil, fmt.Errorf("%w: artifact exceeds the %d byte inline limit", ErrAgentResponseTooLarge, agentArtifactInlineMaxBytes)
			}
		} else if !utf8.Valid(body) {
			if contentMode == "inline" {
				return nil, ErrAgentArtifactContentUnsupported
			}
		} else {
			result.Content = &types.AgentArtifactContent{Encoding: "utf-8", Text: string(body)}
		}
	}

	ttl := l.svcCtx.Conf().ObjectStorage.SignURLTTLSeconds
	if ttl <= 0 {
		ttl = 300
	}
	disposition := tool.BuildAttachmentContentDisposition(record.FileName, "artifact")
	signedURL, signErr := l.svcCtx.StorageClient.SignDownloadURL(
		l.ctx,
		record.ObjectKey,
		ttl,
		disposition,
		record.MimeType,
	)
	if signErr != nil {
		return nil, fmt.Errorf("%w: sign artifact download: %v", ErrAgentArtifactStorageUnavailable, signErr)
	}
	parsedURL, parseErr := url.Parse(strings.TrimSpace(signedURL))
	if parseErr != nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") || strings.TrimSpace(parsedURL.Host) == "" {
		return nil, ErrAgentArtifactDownloadTransportUnsupported
	}
	now := time.Now
	if l.now != nil {
		now = l.now
	}
	result.Download = &types.AgentArtifactDownload{
		URL:       strings.TrimSpace(signedURL),
		ExpiresAt: now().UTC().Add(time.Duration(ttl) * time.Second).Format(time.RFC3339),
	}
	return result, nil
}

func (l *AgentMCPLogic) ensureAgentArtifactReadable(record repo.ArtifactRecord) error {
	// 判据抽到 logic.EnsureArtifactRecordReadable 与人工路径共用（REQ-3732 8.1a）。
	// 这里只保留 Agent 侧特有的那一层：把"看不到"藏成 not_found，
	// 免得通过"是 403 还是 404"反推出某个 id 真实存在。
	return l.hideAgentArtifactVisibilityError(
		EnsureArtifactRecordReadable(l.ctx, l.svcCtx, l.lifecycle, record))
}

func (l *AgentMCPLogic) hideAgentArtifactVisibilityError(err error) error {
	if err == nil {
		return nil
	}
	if IsArtifactVisibilityRejection(err) ||
		errors.Is(err, ErrAgentRequirementPermissionDenied) || errors.Is(err, ErrAgentBugPermissionDenied) ||
		errors.Is(err, ErrMissionPermissionDenied) ||
		errors.Is(err, model.ErrNotFound) || strings.Contains(strings.ToLower(err.Error()), "not found") {
		return ErrAgentArtifactNotFound
	}
	return err
}

func agentArtifactResponse(record repo.ArtifactRecord) *types.AgentArtifactGetResponse {
	kind := "FILE"
	if strings.EqualFold(strings.TrimSpace(record.ArtifactKind), "LINK") {
		kind = "LINK"
	}
	return &types.AgentArtifactGetResponse{
		Version:        agentArtifactVersion(record),
		ArtifactID:     strings.TrimSpace(record.ID),
		ArtifactKind:   kind,
		ArtifactType:   strings.TrimSpace(record.ArtifactType),
		WorkItemID:     strings.TrimSpace(record.WorkItemID),
		Title:          strings.TrimSpace(record.Title),
		FileName:       strings.TrimSpace(record.FileName),
		Format:         strings.TrimSpace(record.Format),
		ContentType:    strings.TrimSpace(record.MimeType),
		SizeBytes:      record.SizeBytes,
		ChecksumSHA256: strings.TrimSpace(record.ChecksumSHA256),
		CreatedBy:      strings.TrimSpace(record.CreatedBy),
		CreatedAt:      time.Unix(record.CreatedAt, 0).UTC().Format(time.RFC3339),
	}
}

func isAgentArtifactText(format, contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(contentType))
	if err != nil {
		mediaType = strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	}
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	if strings.HasPrefix(mediaType, "text/") {
		return true
	}
	switch mediaType {
	case "application/json", "application/ld+json", "application/xml", "application/javascript", "application/yaml", "application/x-yaml":
		return true
	}
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "markdown", "md", "html", "json", "text", "txt", "csv", "xml", "yaml", "yml":
		return true
	default:
		return false
	}
}
