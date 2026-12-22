package logic

import (
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/types"
	"strings"
	"unicode/utf8"
)

func (l *AgentMCPLogic) GetNativeAgentDocument(target types.AgentArtifactTarget, id, mode string) (map[string]any, error) {
	if !agentMissionUUID(id) || !agentMissionUUID(target.ID) || (target.Type != "bug" && target.Type != "project") {
		return nil, ErrAgentValidation
	}
	mode = strings.TrimSpace(mode)
	if mode == "" {
		mode = "auto"
	}
	if !agentWorkbenchContains([]string{"auto", "inline", "metadata", "download"}, mode) {
		return nil, ErrAgentValidation
	}
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil || l.svcCtx.StorageObjectsModel == nil {
		return nil, ErrAgentArtifactStorageUnavailable
	}
	binding, e := l.resolveTypedArtifactTarget(target)
	if e != nil {
		return nil, e
	}
	var key, title, name, format, mime, source string
	var size int64
	kind := "bug_document"
	if target.Type == "bug" {
		row, e := resolveBugDocumentStore(nil, l.svcCtx).Find(l.ctx, id)
		if e != nil || row.BugID != binding.TargetID {
			return nil, ErrAgentArtifactNotFound
		}
		key, title, name, format, mime, source, size = row.ObjectKey, row.Title, row.FileName, row.Format, row.MimeType, row.SourceURL, row.SizeBytes
	} else {
		object, e := l.svcCtx.StorageObjectsModel.FindOne(l.ctx, id)
		if e != nil || object.DeletedAt.Valid || object.Status != "ACTIVE" {
			return nil, ErrAgentArtifactNotFound
		}
		var extra map[string]any
		if json.Unmarshal([]byte(object.Extra), &extra) != nil || extra["projectId"] != binding.TargetID {
			return nil, ErrAgentArtifactNotFound
		}
		kind = "project_material"
		key = object.ObjectKey
		title, _ = extra["title"].(string)
		name, _ = extra["fileName"].(string)
		mime = object.ContentType.String
		size = object.SizeBytes.Int64
	}
	out := map[string]any{"document_kind": kind, "target": types.AgentArtifactTarget{Type: target.Type, ID: binding.TargetID}, "title": title, "file_name": name, "format": format, "content_type": mime, "size_bytes": size, "supported_operations": agentArtifactTargetOperations(target.Type)}
	if kind == "bug_document" {
		out["document_id"] = id
	} else {
		out["material_id"] = id
	}
	if source != "" {
		out["source_url"] = source
		return out, nil
	}
	if mode == "metadata" {
		return out, nil
	}
	if key == "" {
		return nil, ErrAgentArtifactNotFound
	}
	text := isAgentArtifactText(format, mime)
	if mode == "inline" && (!text || size > agentArtifactInlineMaxBytes) {
		if !text {
			return nil, ErrAgentArtifactContentUnsupported
		}
		return nil, ErrAgentResponseTooLarge
	}
	if text && mode != "download" && size <= agentArtifactInlineMaxBytes {
		if l.svcCtx.StorageClient == nil {
			return nil, ErrAgentArtifactStorageUnavailable
		}
		body, e := l.svcCtx.StorageClient.Get(l.ctx, key)
		if e != nil {
			return nil, fmt.Errorf("%w: %v", ErrAgentArtifactStorageUnavailable, e)
		}
		if len(body) <= int(agentArtifactInlineMaxBytes) && utf8.Valid(body) {
			out["content"] = &types.AgentArtifactContent{Encoding: "utf-8", Text: string(body)}
		} else if mode == "inline" {
			if len(body) > int(agentArtifactInlineMaxBytes) {
				return nil, ErrAgentResponseTooLarge
			}
			return nil, ErrAgentArtifactContentUnsupported
		}
	}
	download, e := l.agentDocumentDownload(key, name, mime)
	if e != nil {
		return nil, e
	}
	out["download"] = download
	return out, nil
}
