package logic

import (
	"context"
	"strings"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

// artifactWebhookContextForRecord guarantees that artifact lifecycle events
// carry the same signed object URL that was used for the upload. A relative
// API path is only a UI route; Nexus cannot fetch it from its own process.
func artifactWebhookContextForRecord(ctx context.Context, svcCtx *svc.ServiceContext, record repo.ArtifactRecord, eventContext repo.ArtifactWebhookContext) repo.ArtifactWebhookContext {
	url := firstNonEmpty(strings.TrimSpace(eventContext.SourceURL), strings.TrimSpace(eventContext.DownloadURL), strings.TrimSpace(eventContext.ArtifactURL))
	if strings.TrimSpace(record.ObjectKey) != "" && !isAbsoluteArtifactURL(url) {
		if signed := NewTaskArtifactLogic(ctx, svcCtx).signTaskArtifactURL(record.ObjectKey); signed != "" {
			url = signed
		}
	}
	if url == "" {
		return eventContext
	}
	if isAbsoluteArtifactURL(url) {
		eventContext.ArtifactURL = url
		eventContext.DownloadURL = url
		eventContext.SourceURL = url
		return eventContext
	}
	eventContext.ArtifactURL = firstNonEmpty(strings.TrimSpace(eventContext.ArtifactURL), url)
	eventContext.DownloadURL = firstNonEmpty(strings.TrimSpace(eventContext.DownloadURL), url)
	eventContext.SourceURL = firstNonEmpty(strings.TrimSpace(eventContext.SourceURL), url)
	return eventContext
}

func isAbsoluteArtifactURL(value string) bool {
	normalized := strings.ToLower(strings.TrimSpace(value))
	return strings.HasPrefix(normalized, "http://") || strings.HasPrefix(normalized, "https://")
}
