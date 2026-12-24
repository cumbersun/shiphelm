package logic

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/localconversation"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

type lifecycleAssetExtra struct {
	CardID    string `json:"cardId,omitempty"`
	Body      string `json:"body,omitempty"`
	Content   string `json:"content,omitempty"`
	Lifecycle struct {
		CardID string `json:"cardId,omitempty"`
	} `json:"lifecycle,omitempty"`
}

func (l *LifecycleAPILogic) GetRequirementDocuments(requirementID string) (types.LifecycleRequirementDocuments, error) {
	if _, _, err := l.loadRequirementRow(requirementID); err != nil {
		return nil, err
	}

	// 权限校验：管理员、需求相关方、业务线成员可查看文档
	if !IsAdminFromCtx(l.ctx) {
		userID, err := GetUserIDFromCtx(l.ctx)
		if err != nil {
			return nil, err
		}
		isRelated, err := IsRequirementRelatedParty(l.ctx, l.svcCtx, requirementID, userID)
		if err != nil {
			return nil, err
		}
		if !isRelated {
			hasBizAccess, err := HasRequirementBusinessAccess(l.ctx, l.svcCtx, requirementID)
			if err != nil || !hasBizAccess {
				return nil, ErrPermDocumentView
			}
		}
	}

	if l.svcCtx.RequirementPhasesModel == nil || l.svcCtx.RequirementNodesModel == nil || l.svcCtx.RequirementAssetsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	nodeByID, err := l.loadRequirementNodeMap(requirementID)
	if err != nil {
		return nil, err
	}
	count, err := l.svcCtx.RequirementAssetsModel.Count(l.ctx, model.RequirementAssetsFilter{RequirementID: requirementID})
	if err != nil {
		return nil, err
	}
	if count == 0 {
		cardFiles, err := l.buildRequirementArtifactCardFiles(nodeByID)
		if err != nil {
			return nil, err
		}
		return l.buildRequirementDocumentPhases(requirementID, cardFiles)
	}
	assets, err := l.svcCtx.RequirementAssetsModel.FindList(l.ctx, model.RequirementAssetsFilter{RequirementID: requirementID}, 0, int(count))
	if err != nil {
		return nil, err
	}
	documentCache := map[string]*model.Documents{}
	cardFiles, err := buildRequirementDocumentCardFiles(assets, nodeByID, func(documentID string) (*model.Documents, error) {
		if strings.TrimSpace(documentID) == "" || l.svcCtx.DocumentsModel == nil {
			return nil, nil
		}
		if doc, ok := documentCache[documentID]; ok {
			return doc, nil
		}
		doc, err := l.svcCtx.DocumentsModel.FindOne(l.ctx, documentID)
		if err == model.ErrNotFound {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if doc.DeletedAt.Valid {
			return nil, nil
		}
		documentCache[documentID] = doc
		return doc, nil
	})
	if err != nil {
		return nil, err
	}
	if err := l.appendRequirementArtifactCardFiles(cardFiles, nodeByID); err != nil {
		return nil, err
	}
	cardAssets := groupRequirementAssetsByCardID(assets, nodeByID)
	nodeByCardID := groupRequirementNodesByCardID(nodeByID)
	for cardID, files := range cardFiles {
		if err := l.fillRequirementDocumentOwnership(cardAssets[cardID], nodeByCardID[cardID], files); err != nil {
			return nil, err
		}
		cardFiles[cardID] = files
	}
	return l.buildRequirementDocumentPhases(requirementID, cardFiles)
}

func (l *LifecycleAPILogic) buildRequirementArtifactCardFiles(nodeByID map[string]*model.RequirementNodes) (map[string][]types.LifecycleDocumentOutput, error) {
	cardFiles := make(map[string][]types.LifecycleDocumentOutput)
	if err := l.appendRequirementArtifactCardFiles(cardFiles, nodeByID); err != nil {
		return nil, err
	}
	return cardFiles, nil
}

func (l *LifecycleAPILogic) appendRequirementArtifactCardFiles(
	cardFiles map[string][]types.LifecycleDocumentOutput,
	nodeByID map[string]*model.RequirementNodes,
) error {
	if l.svcCtx.TaskArtifactRepo == nil {
		return nil
	}
	for _, node := range nodeByID {
		if node == nil || strings.TrimSpace(node.NodeCode) == "" {
			continue
		}
		records, err := l.svcCtx.TaskArtifactRepo.ListByNode(l.ctx, node.Id)
		if err != nil {
			return err
		}
		docs, err := l.artifactRecordsToLifecycleDocuments(records, node)
		if err != nil {
			return err
		}
		cardFiles[node.NodeCode] = append(cardFiles[node.NodeCode], docs...)
	}
	return nil
}

func (l *LifecycleAPILogic) artifactRecordsToLifecycleDocuments(records []repo.ArtifactRecord, node *model.RequirementNodes) ([]types.LifecycleDocumentOutput, error) {
	out := artifactRecordsToLifecycleDocuments(records)
	for index := range out {
		producerID := l.artifactProducerUserID(records[index], node)
		out[index].CanCurrentUserEditTitle = strings.EqualFold(strings.TrimSpace(records[index].ArtifactKind), types.ArtifactKindLink) && canEditRequirementDocumentTitle(l.resolveActorUserID(""), nullableStringOrEmpty(node.AssigneeUserId), producerID)
		if producerID == "" {
			continue
		}
		producer, err := l.loadUserSummary(producerID)
		if err != nil {
			return nil, err
		}
		out[index].Producer = producer
	}
	return out, nil
}

func (l *LifecycleAPILogic) artifactProducerUserID(record repo.ArtifactRecord, node *model.RequirementNodes) string {
	if userID := strings.TrimSpace(record.CreatedBy); userID != "" {
		return userID
	}
	if l.svcCtx.RequirementTasksModel != nil && strings.TrimSpace(record.TaskID) != "" {
		if taskRow, err := l.svcCtx.RequirementTasksModel.FindOne(l.ctx, record.TaskID); err == nil && taskRow != nil {
			if userID := taskArtifactProducerUserID(taskRow.Extra, taskRow.CreatedBy); userID != "" {
				return userID
			}
		}
	}
	if node != nil && node.AssigneeUserId.Valid {
		return strings.TrimSpace(node.AssigneeUserId.String)
	}
	return ""
}

func artifactRecordsToLifecycleDocuments(records []repo.ArtifactRecord) []types.LifecycleDocumentOutput {
	out := make([]types.LifecycleDocumentOutput, 0, len(records))
	for _, record := range records {
		name := strings.TrimSpace(record.Title)
		if name == "" {
			name = strings.TrimSpace(record.FileName)
		}
		if name == "" {
			name = record.ID
		}
		out = append(out, types.LifecycleDocumentOutput{
			ID:                      record.ID,
			ArtifactID:              record.ID,
			TaskID:                  record.TaskID,
			Name:                    name,
			Body:                    "",
			FileName:                record.FileName,
			Format:                  record.Format,
			MimeType:                record.MimeType,
			SizeBytes:               record.SizeBytes,
			PreviewSource:           "task-result",
			WorkItemID:              record.WorkItemID,
			ArtifactType:            record.ArtifactType,
			ArtifactKind:            record.ArtifactKind,
			SourceURL:               record.SourceURL,
			CanCurrentUserEditTitle: false,
			CreatedAt:               record.CreatedAt,
			UpdatedAt:               record.CreatedAt,
		})
	}
	return out
}

// CreateRequirementArtifactLink creates a link carrier. Feishu/Lark links are
// resolved through the configured Lark Open API so the persisted title is the
// document title rather than user-entered placeholder text.
func (l *LifecycleAPILogic) CreateRequirementArtifactLink(requirementID string, req types.CreateRequirementArtifactLinkRequest) (*types.LifecycleDocumentOutput, error) {
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil, fmt.Errorf("requirement id is required")
	}
	row, _, err := l.loadRequirementRow(requirementID)
	if err != nil {
		return nil, err
	}
	if err := errIfRequirementNotMutable(row.Status); err != nil {
		return nil, err
	}
	if l.svcCtx.TaskArtifactRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	workItemID := strings.TrimSpace(req.WorkItemID)
	nodeID := strings.TrimSpace(req.NodeID)
	requirementScoped := workItemID == "" && nodeID == ""
	if requirementScoped {
		if err := l.checkRequirementDocumentWriteAccess(requirementID); err != nil {
			return nil, err
		}
	} else {
		if workItemID == "" {
			return nil, fmt.Errorf("work_item_id is required")
		}
		if l.svcCtx.WorkItemsModel == nil {
			return nil, fmt.Errorf("database not configured")
		}
		workItem, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, workItemID)
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("work item not found")
		}
		if err != nil {
			return nil, err
		}
		if workItem == nil || strings.TrimSpace(workItem.RequirementId) != requirementID {
			return nil, fmt.Errorf("work item not found")
		}

		if nodeID == "" {
			nodeID = strings.TrimSpace(workItem.RequirementNodeId)
		} else if nodeID != strings.TrimSpace(workItem.RequirementNodeId) {
			return nil, fmt.Errorf("node_id does not match work item")
		}
		if nodeID == "" {
			return nil, fmt.Errorf("node_id is required")
		}

	}

	artifactType := strings.ToUpper(normalizeRequirementArtifactTypeQuery(req.ArtifactType))
	if artifactType != types.ArtifactTypeWorkItemInput && artifactType != types.ArtifactTypeFinal {
		return nil, fmt.Errorf("unsupported artifact_type: %q", artifactType)
	}

	if requirementScoped && artifactType != types.ArtifactTypeFinal {
		return nil, fmt.Errorf("requirement document must be FINAL")
	}

	sourceURL, parsedURL, err := normalizeRequirementArtifactLinkURL(req.URL)
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(req.Title)
	if len(title) > 512 {
		return nil, fmt.Errorf("title exceeds 512 characters")
	}
	if title == "" && isLarkDocumentURL(parsedURL) {
		resolvedTitle, resolveErr := l.resolveLarkDocumentTitle(parsedURL)
		if resolveErr != nil {
			return nil, resolveErr
		}
		if strings.TrimSpace(resolvedTitle) == "" {
			return nil, fmt.Errorf("lark document title is empty")
		}
		title = resolvedTitle
	}
	if title == "" {
		title = parsedURL.Hostname()
	}

	taskID := ""
	if !requirementScoped {
		taskID, err = l.resolveTaskIDForNode(nodeID)
		if err != nil {
			return nil, err
		}
	}

	creator, ok := l.svcCtx.TaskArtifactRepo.(repo.TaskArtifactLinkCreator)
	if !ok {
		return nil, fmt.Errorf("artifact link creation unavailable")
	}
	record, err := creator.CreateLink(l.ctx, repo.CreateLinkArtifactInput{
		RequirementID:     requirementID,
		TaskID:            taskID,
		RequirementNodeID: nodeID,
		WorkItemID:        workItemID,
		ArtifactType:      artifactType,
		Title:             title,
		SourceURL:         sourceURL,
		CreatedBy:         strings.TrimSpace(l.resolveActorUserID("")),
	})
	if err != nil {
		return nil, err
	}
	documents := artifactRecordsToLifecycleDocuments([]repo.ArtifactRecord{record})
	if len(documents) == 0 {
		return nil, fmt.Errorf("artifact link creation failed")
	}
	if err := enqueueRequirementArtifactFinalizedIfFinal(l.ctx, l.svcCtx, requirementID, record.ID, firstNonEmpty(documents[0].Name, documents[0].FileName, title), artifactType); err != nil {
		return nil, err
	}
	return &documents[0], nil
}

// ResolveLarkDocumentTitle resolves a Feishu document URL without creating an artifact.
func (l *LifecycleAPILogic) ResolveLarkDocumentTitle(rawURL string) (string, error) {
	_, parsedURL, err := normalizeRequirementArtifactLinkURL(rawURL)
	if err != nil {
		return "", err
	}
	if !isLarkDocumentURL(parsedURL) {
		return "", fmt.Errorf("url is not a lark document link")
	}
	return l.resolveLarkDocumentTitle(parsedURL)
}

func isLarkDocumentURL(u *url.URL) bool {
	if u == nil {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	return strings.HasSuffix(host, ".feishu.cn") || strings.HasSuffix(host, ".feishu.com") ||
		strings.HasSuffix(host, ".larksuite.com") || host == "feishu.cn" || host == "feishu.com" || host == "larksuite.com"
}

func (l *LifecycleAPILogic) resolveLarkDocumentTitle(u *url.URL) (string, error) {
	client := l.svcCtx.LarkDocumentOpenAPIClient
	if client == nil || !client.Ready() {
		return "", fmt.Errorf("lark document recognition is not configured")
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	for i, part := range parts {
		if i+1 >= len(parts) {
			continue
		}
		token := strings.TrimSpace(parts[i+1])
		switch strings.ToLower(part) {
		case "docx", "docs", "document":
			return client.GetDocumentTitle(l.ctx, token)
		case "wiki":
			node, err := client.GetWikiNode(l.ctx, larkopenapi.GetWikiNodeParams{Token: token})
			if err != nil {
				return "", err
			}
			if title := strings.TrimSpace(node.Node.Title); title != "" {
				return title, nil
			}
			if strings.EqualFold(node.Node.ObjType, "docx") && strings.TrimSpace(node.Node.ObjToken) != "" {
				return client.GetDocumentTitle(l.ctx, node.Node.ObjToken)
			}
			return strings.TrimSpace(node.Node.Title), nil
		}
	}
	return "", fmt.Errorf("unsupported lark document link")
}

func normalizeRequirementArtifactLinkURL(raw string) (string, *url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil, fmt.Errorf("url is required")
	}
	if len(raw) > 2048 {
		return "", nil, fmt.Errorf("url exceeds 2048 characters")
	}
	// Document links may contain fragments; request URIs treat # as path data.
	parsed, err := url.Parse(raw)
	if err != nil || parsed == nil || parsed.Host == "" {
		return "", nil, fmt.Errorf("invalid url")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", nil, fmt.Errorf("url scheme must be http or https")
	}
	return parsed.String(), parsed, nil
}

func (l *LifecycleAPILogic) loadRequirementNodeMap(requirementID string) (map[string]*model.RequirementNodes, error) {
	if l.svcCtx.RequirementPhasesModel == nil || l.svcCtx.RequirementNodesModel == nil {
		return map[string]*model.RequirementNodes{}, nil
	}
	phases, err := l.svcCtx.RequirementPhasesModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return nil, err
	}
	nodeByID := make(map[string]*model.RequirementNodes)
	for _, phase := range phases {
		nodes, err := l.svcCtx.RequirementNodesModel.FindByPhase(l.ctx, phase.Id)
		if err != nil {
			return nil, err
		}
		for _, node := range nodes {
			nodeByID[node.Id] = node
		}
	}
	return nodeByID, nil
}

func buildRequirementDocumentCardFiles(
	assets []*model.RequirementAssets,
	nodeByID map[string]*model.RequirementNodes,
	loadDocument func(documentID string) (*model.Documents, error),
) (map[string][]types.LifecycleDocumentOutput, error) {
	result := make(map[string][]types.LifecycleDocumentOutput)
	for _, asset := range assets {
		if asset == nil {
			continue
		}
		cardID := requirementAssetCardID(asset, nodeByID)
		if cardID == "" {
			continue
		}
		var document *model.Documents
		var err error
		if asset.DocumentId.Valid && loadDocument != nil {
			document, err = loadDocument(asset.DocumentId.String)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(asset.DocumentId.String) != "" && document == nil {
				continue
			}
		}
		name := strings.TrimSpace(asset.Title)
		if name == "" && document != nil {
			name = strings.TrimSpace(document.Title)
		}
		if name == "" {
			name = fmt.Sprintf("%s-output", strings.ToLower(cardID))
		}
		documentID := ""
		if document != nil {
			documentID = document.Id
		} else if asset.DocumentId.Valid {
			documentID = asset.DocumentId.String
		}
		result[cardID] = append(result[cardID], types.LifecycleDocumentOutput{
			ID:         firstNonEmpty(documentID, asset.Id),
			DocumentID: documentID,
			TaskID:     nullableStringOrEmpty(asset.RequirementTaskId),
			Name:       name,
			Body:       requirementAssetBody(asset, document),
			CreatedAt:  asset.CreatedAt.UTC().Unix(),
			UpdatedAt:  asset.UpdatedAt.UTC().Unix(),
		})
	}
	return result, nil
}

func sortedLifecycleDocumentOutputs(files []types.LifecycleDocumentOutput) []types.LifecycleDocumentOutput {
	out := cloneLifecycleDocumentOutputs(files)
	sort.SliceStable(out, func(i, j int) bool {
		// 按最近更新时间倒序：覆盖更新的文档应排在旧创建时间之前。
		left := lifecycleDocumentSortAt(out[i])
		right := lifecycleDocumentSortAt(out[j])
		if left != right {
			return left > right
		}
		return out[i].Name > out[j].Name
	})
	return out
}

func lifecycleDocumentSortAt(file types.LifecycleDocumentOutput) int64 {
	if file.UpdatedAt != 0 {
		return file.UpdatedAt
	}
	return file.CreatedAt
}

// prefixDocumentVersionLabels 为排序后的文件列表添加版本编号前缀。
// 格式：v{n} · {name}
func prefixDocumentVersionLabels(files []types.LifecycleDocumentOutput) {
	n := len(files)
	for i := range files {
		// 倒序编号：最新 = vN，最早 = v1
		version := fmt.Sprintf("v%d", n-i)
		files[i].Name = fmt.Sprintf("%s · %s", version, files[i].Name)
	}
}

func groupRequirementAssetsByCardID(assets []*model.RequirementAssets, nodeByID map[string]*model.RequirementNodes) map[string][]*model.RequirementAssets {
	result := make(map[string][]*model.RequirementAssets)
	for _, asset := range assets {
		if asset == nil {
			continue
		}
		cardID := requirementAssetCardID(asset, nodeByID)
		if cardID == "" {
			continue
		}
		result[cardID] = append(result[cardID], asset)
	}
	return result
}

func groupRequirementNodesByCardID(nodeByID map[string]*model.RequirementNodes) map[string]*model.RequirementNodes {
	result := make(map[string]*model.RequirementNodes, len(nodeByID))
	for _, node := range nodeByID {
		if node == nil || strings.TrimSpace(node.NodeCode) == "" {
			continue
		}
		result[node.NodeCode] = node
	}
	return result
}

func (l *LifecycleAPILogic) buildRequirementDocumentPhases(
	requirementID string,
	cardFiles map[string][]types.LifecycleDocumentOutput,
) (types.LifecycleRequirementDocuments, error) {
	phases, err := l.svcCtx.RequirementPhasesModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return nil, err
	}
	resp := make(types.LifecycleRequirementDocuments, 0, len(phases))
	for _, phase := range phases {
		nodes, err := l.svcCtx.RequirementNodesModel.FindByPhase(l.ctx, phase.Id)
		if err != nil {
			return nil, err
		}
		cards := make([]types.LifecycleRequirementDocumentCard, 0, len(nodes))
		for _, node := range nodes {
			state, err := requirementNodeToLifecycleCard(node, phase, nil, nil)
			if err != nil {
				return nil, err
			}
			assigneeUserID := ""
			if node.AssigneeUserId.Valid {
				assigneeUserID = strings.TrimSpace(node.AssigneeUserId.String)
			}
			sortedFiles := sortedLifecycleDocumentOutputs(cardFiles[node.NodeCode])
			prefixDocumentVersionLabels(sortedFiles)
			cards = append(cards, types.LifecycleRequirementDocumentCard{
				CardID:         node.NodeCode,
				Title:          state.Title,
				Series:         state.Series,
				AssigneeUserID: assigneeUserID,
				Status:         string(state.Status),
				StatusText:     state.StatusText,
				Files:          sortedFiles,
			})
		}
		resp = append(resp, types.LifecycleRequirementDocumentPhase{
			PhaseName:  phase.PhaseName,
			PhaseOrder: int(phase.PhaseOrder),
			Cards:      cards,
		})
	}
	return resp, nil
}

func (l *LifecycleAPILogic) DeleteRequirementDocument(requirementID, documentID string) (*types.DeleteResponse, error) {
	var out *types.DeleteResponse
	var changedAssetID string
	if err := l.withAtomicModelTransaction(func(tx *LifecycleAPILogic) error {
		var err error
		out, changedAssetID, err = tx.deleteRequirementDocumentInTx(requirementID, documentID)
		return err
	}); err != nil {
		return nil, err
	}
	dispatchContextFileChange(l.ctx, l.svcCtx, "requirement_asset", changedAssetID)
	return out, nil
}

func (l *LifecycleAPILogic) deleteRequirementDocumentInTx(requirementID, documentID string) (*types.DeleteResponse, string, error) {
	requirementID = strings.TrimSpace(requirementID)
	documentID = strings.TrimSpace(documentID)
	if requirementID == "" {
		return nil, "", fmt.Errorf("requirement id is required")
	}
	if documentID == "" {
		return nil, "", fmt.Errorf("document id is required")
	}
	row, _, err := l.loadRequirementRow(requirementID)
	if err != nil {
		return nil, "", err
	}
	if err := errIfRequirementNotMutable(row.Status); err != nil {
		return nil, "", err
	}
	if l.svcCtx.RequirementAssetsModel == nil || l.svcCtx.RequirementNodesModel == nil || l.svcCtx.DocumentsModel == nil {
		return nil, "", fmt.Errorf("database not configured")
	}

	asset, node, err := l.findRequirementDocumentAsset(requirementID, documentID)
	if err != nil {
		return nil, "", err
	}
	doc, err := l.svcCtx.DocumentsModel.FindOne(l.ctx, documentID)
	if err != nil && err != model.ErrNotFound {
		return nil, "", err
	}
	actorUserID := strings.TrimSpace(l.resolveActorUserID(""))

	// 管理员可删除任意文档
	if !IsAdminFromCtx(l.ctx) {
		isNodeAssignee := scheduleContainsAssignee(schedulesFromNode(node), node, actorUserID)
		assetCreatorUserID := ""
		if asset.CreatedBy.Valid {
			assetCreatorUserID = strings.TrimSpace(asset.CreatedBy.String)
		}
		documentCreatorUserID := ""
		if doc != nil {
			if doc.CreatedBy.Valid {
				documentCreatorUserID = strings.TrimSpace(doc.CreatedBy.String)
			}
			if documentCreatorUserID == "" && doc.AuthorUserId.Valid {
				documentCreatorUserID = strings.TrimSpace(doc.AuthorUserId.String)
			}
		}
		if actorUserID == "" ||
			(!isNodeAssignee &&
				actorUserID != assetCreatorUserID &&
				actorUserID != documentCreatorUserID) {
			return nil, "", ErrPermDocumentDelete
		}
	}

	now := time.Now()
	asset.DeletedAt = sql.NullTime{Time: now, Valid: true}
	asset.UpdatedAt = now
	asset.UpdatedBy = sql.NullString{String: actorUserID, Valid: true}
	if err := l.svcCtx.RequirementAssetsModel.Update(l.ctx, asset); err != nil {
		return nil, "", err
	}

	if doc != nil && !doc.DeletedAt.Valid {
		doc.DeletedAt = sql.NullTime{Time: now, Valid: true}
		doc.UpdatedAt = now
		doc.UpdatedBy = sql.NullString{String: actorUserID, Valid: true}
		if err := l.svcCtx.DocumentsModel.Update(l.ctx, doc); err != nil {
			return nil, "", err
		}
	}
	l.publishRequirementMaterialLinkWebhookEventAfterCommitAsync(row, node, asset, doc, "deleted")
	l.publishRequirementDocumentArtifactWebhookEventAfterCommitAsync(row, node, asset, doc, "artifact.deleted")

	return &types.DeleteResponse{ID: documentID, Message: "deleted successfully"}, asset.Id, nil
}

func (l *LifecycleAPILogic) GetRequirementArtifactContent(requirementID, artifactID string) (repo.ArtifactRecord, []byte, error) {
	requirementID = strings.TrimSpace(requirementID)
	artifactID = strings.TrimSpace(artifactID)
	if requirementID == "" {
		return repo.ArtifactRecord{}, nil, fmt.Errorf("requirement id is required")
	}
	if artifactID == "" {
		return repo.ArtifactRecord{}, nil, fmt.Errorf("artifact id is required")
	}
	if _, _, err := l.loadRequirementRow(requirementID); err != nil {
		return repo.ArtifactRecord{}, nil, err
	}
	if l.svcCtx.TaskArtifactRepo == nil || l.svcCtx.StorageClient == nil {
		return repo.ArtifactRecord{}, nil, fmt.Errorf("database not configured")
	}
	record, err := l.svcCtx.TaskArtifactRepo.Find(l.ctx, artifactID)
	if err == repo.ErrTaskNotFound {
		return repo.ArtifactRecord{}, nil, fmt.Errorf("artifact not found")
	}
	if err != nil {
		return repo.ArtifactRecord{}, nil, err
	}
	if strings.TrimSpace(record.RequirementNodeID) == "" {
		if strings.TrimSpace(record.RequirementID) != requirementID || strings.TrimSpace(record.WorkItemID) != "" || strings.TrimSpace(record.TaskID) != "" {
			return repo.ArtifactRecord{}, nil, fmt.Errorf("artifact not found")
		}
		if err := l.checkRequirementDocumentViewPermission(requirementID); err != nil {
			return repo.ArtifactRecord{}, nil, err
		}
		body, err := l.svcCtx.StorageClient.Get(l.ctx, record.ObjectKey)
		return record, body, err
	}
	if l.svcCtx.RequirementNodesModel == nil {
		return repo.ArtifactRecord{}, nil, fmt.Errorf("database not configured")
	}
	node, err := l.svcCtx.RequirementNodesModel.FindOne(l.ctx, record.RequirementNodeID)
	if err == model.ErrNotFound {
		return repo.ArtifactRecord{}, nil, fmt.Errorf("artifact not found")
	}
	if err != nil {
		return repo.ArtifactRecord{}, nil, err
	}
	if node == nil || strings.TrimSpace(node.RequirementId) != requirementID {
		return repo.ArtifactRecord{}, nil, fmt.Errorf("artifact not found")
	}
	body, err := l.svcCtx.StorageClient.Get(l.ctx, record.ObjectKey)
	return record, body, err
}

func (l *LifecycleAPILogic) GetRequirementArtifactContentByFileName(requirementID, taskID, fileName string) (repo.ArtifactRecord, []byte, error) {
	requirementID = strings.TrimSpace(requirementID)
	taskID = strings.TrimSpace(taskID)
	fileName = strings.TrimSpace(fileName)
	if requirementID == "" {
		return repo.ArtifactRecord{}, nil, fmt.Errorf("requirement id is required")
	}
	if taskID == "" {
		return repo.ArtifactRecord{}, nil, fmt.Errorf("task_id is required")
	}
	if fileName == "" {
		return repo.ArtifactRecord{}, nil, fmt.Errorf("file_name is required")
	}
	if _, _, err := l.loadRequirementRow(requirementID); err != nil {
		return repo.ArtifactRecord{}, nil, err
	}
	taskArtifactLogic := NewTaskArtifactLogic(l.ctx, l.svcCtx)
	record, err := taskArtifactLogic.findTaskArtifactByFileName(taskID, fileName)
	if err == repo.ErrTaskNotFound {
		return repo.ArtifactRecord{}, nil, fmt.Errorf("artifact not found")
	}
	if err != nil {
		return repo.ArtifactRecord{}, nil, err
	}
	if l.svcCtx.RequirementNodesModel == nil {
		return repo.ArtifactRecord{}, nil, fmt.Errorf("database not configured")
	}
	node, err := l.svcCtx.RequirementNodesModel.FindOne(l.ctx, record.RequirementNodeID)
	if err == model.ErrNotFound {
		return repo.ArtifactRecord{}, nil, fmt.Errorf("artifact not found")
	}
	if err != nil {
		return repo.ArtifactRecord{}, nil, err
	}
	if node == nil || strings.TrimSpace(node.RequirementId) != requirementID {
		return repo.ArtifactRecord{}, nil, fmt.Errorf("artifact not found")
	}
	body, err := l.svcCtx.StorageClient.Get(l.ctx, record.ObjectKey)
	if err != nil {
		return repo.ArtifactRecord{}, nil, err
	}
	return record, body, nil
}

var (
	errRequirementDocumentNotFound     = errors.New("document not found")
	errRequirementDocumentNodeNotFound = errors.New("document node not found")
)

func (l *LifecycleAPILogic) findRequirementDocumentAsset(requirementID, documentID string) (*model.RequirementAssets, *model.RequirementNodes, error) {
	count, err := l.svcCtx.RequirementAssetsModel.Count(l.ctx, model.RequirementAssetsFilter{RequirementID: requirementID})
	if err != nil {
		return nil, nil, err
	}
	if count == 0 {
		return nil, nil, errRequirementDocumentNotFound
	}
	assets, err := l.svcCtx.RequirementAssetsModel.FindList(l.ctx, model.RequirementAssetsFilter{RequirementID: requirementID}, 0, int(count))
	if err != nil {
		return nil, nil, err
	}
	for _, asset := range assets {
		if asset == nil || !asset.DocumentId.Valid || strings.TrimSpace(asset.DocumentId.String) != documentID {
			continue
		}
		if !asset.RequirementNodeId.Valid || strings.TrimSpace(asset.RequirementNodeId.String) == "" {
			return nil, nil, errRequirementDocumentNodeNotFound
		}
		node, err := l.svcCtx.RequirementNodesModel.FindOne(l.ctx, asset.RequirementNodeId.String)
		if err == model.ErrNotFound {
			return nil, nil, errRequirementDocumentNodeNotFound
		}
		if err != nil {
			return nil, nil, err
		}
		if node == nil || node.RequirementId != requirementID {
			return nil, nil, errRequirementDocumentNodeNotFound
		}
		return asset, node, nil
	}
	return nil, nil, errRequirementDocumentNotFound
}

func cloneLifecycleDocumentOutputs(in []types.LifecycleDocumentOutput) []types.LifecycleDocumentOutput {
	if len(in) == 0 {
		return []types.LifecycleDocumentOutput{}
	}
	out := make([]types.LifecycleDocumentOutput, len(in))
	copy(out, in)
	return out
}

func requirementAssetCardID(asset *model.RequirementAssets, nodeByID map[string]*model.RequirementNodes) string {
	if asset.RequirementNodeId.Valid {
		if node, ok := nodeByID[asset.RequirementNodeId.String]; ok && node != nil {
			return strings.TrimSpace(node.NodeCode)
		}
	}
	extra := parseRequirementAssetExtra(asset.Extra)
	if extra.Lifecycle.CardID != "" {
		return extra.Lifecycle.CardID
	}
	return extra.CardID
}

func requirementAssetBody(asset *model.RequirementAssets, document *model.Documents) string {
	return requirementAssetBodyWithResolver(asset, document, nil)
}

func requirementAssetBodyWithResolver(asset *model.RequirementAssets, document *model.Documents, resolveObjectBody func(*model.Documents) (string, bool)) string {
	if document != nil && resolveObjectBody != nil {
		if body, ok := resolveObjectBody(document); ok && strings.TrimSpace(body) != "" {
			return body
		}
	}
	if document != nil && strings.TrimSpace(document.Content) != "" {
		return normalizeDocumentBody(document.Content)
	}
	extra := parseRequirementAssetExtra(asset.Extra)
	if extra.Body != "" {
		return extra.Body
	}
	if extra.Content != "" {
		return extra.Content
	}
	if asset.Description.Valid {
		return asset.Description.String
	}
	return ""
}

func normalizeDocumentBody(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var plain string
	if err := json.Unmarshal([]byte(raw), &plain); err == nil {
		return plain
	}
	return raw
}

func parseRequirementAssetExtra(raw string) lifecycleAssetExtra {
	extra := lifecycleAssetExtra{}
	if strings.TrimSpace(raw) == "" {
		return extra
	}
	_ = json.Unmarshal([]byte(raw), &extra)
	return extra
}

func (l *LifecycleAPILogic) checkRequirementDocumentWriteAccess(requirementID string) error {
	if !IsAdminFromCtx(l.ctx) {
		userID, err := GetUserIDFromCtx(l.ctx)
		if err != nil {
			return ErrPermDocumentUpload
		}
		isRelated, err := IsRequirementRelatedParty(l.ctx, l.svcCtx, requirementID, userID)
		if err != nil {
			return err
		}
		if !isRelated {
			return ErrPermDocumentUpload
		}
	}
	return nil
}

// UploadRequirementArtifact uploads a work-item artifact or a node-free requirement document.
// Work-item uploads still require an explicit work_item_id.
// artifact_type 默认 FINAL；WORK_ITEM_INPUT 用于当前 work-item 的输入物料；FINAL 允许多个并存。
func (l *LifecycleAPILogic) UploadRequirementArtifact(requirementID string, req types.UploadArtifactRequest, header *multipart.FileHeader) (*types.UploadTaskArtifactResponse, error) {
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil, fmt.Errorf("requirement id is required")
	}
	requirementRow, requirementExtra, err := l.loadRequirementRow(requirementID)
	if err != nil {
		return nil, err
	}
	if err := errIfRequirementNotMutable(requirementRow.Status); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.WorkItemID) == "" && strings.TrimSpace(req.NodeID) == "" {
		if err := l.checkRequirementDocumentWriteAccess(requirementID); err != nil {
			return nil, err
		}
		if strings.TrimSpace(req.ArtifactID) != "" || strings.TrimSpace(req.WorkDir) != "" || strings.TrimSpace(req.InputMaterials) != "" {
			return nil, fmt.Errorf("requirement document does not support artifact overwrite or workdir")
		}
		if header == nil || !isRequirementDocumentFileName(header.Filename) {
			return nil, fmt.Errorf("unsupported requirement document format")
		}
		if header.Size > maxArtifactBytes {
			return nil, fmt.Errorf("file size exceeds %s", maxArtifactBytesMessage)
		}
		if _, err := normalizeWritableArtifactType(req.ArtifactType); err != nil {
			return nil, err
		}
		if strings.TrimSpace(req.ArtifactType) != "" && !strings.EqualFold(strings.TrimSpace(req.ArtifactType), types.ArtifactTypeFinal) {
			return nil, fmt.Errorf("requirement document must be FINAL")
		}
		req.RequirementID = requirementID
		req.ArtifactType = types.ArtifactTypeFinal
		req.CreatedBy = strings.TrimSpace(l.resolveActorUserID(""))
		return NewTaskArtifactLogic(l.ctx, l.svcCtx).UploadWithRefs(req, header)
	}
	if l.svcCtx.WorkItemsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	workItemID := strings.TrimSpace(req.WorkItemID)
	if workItemID == "" {
		return nil, fmt.Errorf("work_item_id is required")
	}
	workItem, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, workItemID)
	if err == model.ErrNotFound {
		return nil, fmt.Errorf("work item not found")
	}
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(workItem.RequirementId) != requirementID {
		return nil, fmt.Errorf("work item not found")
	}

	nodeID := strings.TrimSpace(req.NodeID)
	if nodeID == "" {
		nodeID = strings.TrimSpace(workItem.RequirementNodeId)
	} else if nodeID != strings.TrimSpace(workItem.RequirementNodeId) {
		return nil, fmt.Errorf("node_id does not match work item")
	}
	if nodeID == "" {
		return nil, fmt.Errorf("node_id is required")
	}

	artifactType, err := normalizeWritableArtifactType(normalizeRequirementArtifactTypeQuery(req.ArtifactType))
	if err != nil {
		return nil, err
	}

	actorUserID := strings.TrimSpace(l.resolveActorUserID(""))

	if l.svcCtx.TaskArtifactsModel == nil || l.svcCtx.TaskArtifactRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if req.LocalArtifactID != "" {
		if artifactType != types.ArtifactTypeFinal {
			return nil, fmt.Errorf("local artifacts require a FINAL document")
		}
		association, err := localconversation.NewArtifactRegistry(l.svcCtx.DefaultDB).GetForPublish(l.ctx, actorUserID, workItemID, requirementID, req.LocalArtifactID)
		if err != nil {
			return nil, err
		}
		last := ""
		if association.LastPublishedArtifactID != nil {
			last = *association.LastPublishedArtifactID
		}
		if err := validateLocalArtifactUpdate(req.ArtifactID, last); err != nil {
			return nil, err
		}
		if header == nil || path.Base(association.FilePath) != path.Base(header.Filename) {
			return nil, fmt.Errorf("local artifact filename mismatch")
		}
	}

	taskID, err := l.resolveTaskIDForNode(nodeID)
	if err != nil {
		return nil, err
	}
	req.NodeID = nodeID
	req.TaskID = taskID
	req.WorkItemID = workItemID
	req.ArtifactType = artifactType
	req.CreatedBy = actorUserID

	// 物料先入对象存储(S3)+DB（WORK_ITEM_INPUT/FINAL 一致；TaskID 为空时直接挂到 node）。
	resp, err := NewTaskArtifactLogic(l.ctx, l.svcCtx).UploadWithRefs(req, header)
	if err != nil {
		return nil, err
	}
	if artifactType == types.ArtifactTypeFinal {
		// 覆盖上传时 Create 路径不会写入 artifact_type，需单独更新。
		if strings.TrimSpace(req.ArtifactID) != "" && !strings.EqualFold(strings.TrimSpace(resp.ArtifactType), "FINAL") {
			if _, err := l.svcCtx.TaskArtifactRepo.UpdateArtifactType(l.ctx, resp.ArtifactID, "FINAL", actorUserID, artifactWebhookContextForRecord(l.ctx, l.svcCtx, repo.ArtifactRecord{
				ID:        resp.ArtifactID,
				ObjectKey: resp.ObjectKey,
			}, repo.ArtifactWebhookContext{
				ProjectID:         requirementProjectID(requirementRow, requirementExtra),
				RequirementID:     requirementID,
				TaskID:            taskID,
				RequirementNodeID: nodeID,
			})); err != nil {
				return nil, err
			}
			resp.ArtifactType = "FINAL"
		}
		if err := enqueueRequirementArtifactFinalizedEvent(l.ctx, l.svcCtx, requirementID, resp.ArtifactID, firstNonEmpty(req.Title, resp.FileName)); err != nil {
			return nil, err
		}
	}
	return resp, nil
}

func isRequirementDocumentFileName(name string) bool {
	switch strings.ToLower(path.Ext(strings.TrimSpace(name))) {
	case ".md", ".markdown", ".html", ".htm", ".xmind":
		return true
	default:
		return false
	}
}

type requirementArtifactNexusUploadInput struct {
	RequirementRow   *model.Requirements
	RequirementExtra lifecycleRequirementExtra
	WorkItem         *model.WorkItems
	NodeID           string
	TaskID           string
	ArtifactID       string
	ArtifactType     string
	Title            string
	FileName         string
	ContentType      string
	Body             []byte
}

func (l *LifecycleAPILogic) uploadRequirementArtifactBytesToNexus(input requirementArtifactNexusUploadInput) (*nexus.UploadMaterialsResponse, error) {
	if len(input.Body) == 0 {
		return nil, fmt.Errorf("file is required")
	}
	if len(input.Body) > maxArtifactBytes {
		return nil, fmt.Errorf("file size exceeds %s", maxArtifactBytesMessage)
	}
	if l.svcCtx.KnowledgeMappingRepo == nil {
		return nil, ErrNexusMappingRepoMissing
	}
	if l.svcCtx.NexusClient == nil {
		return nil, ErrNexusClientMissing
	}
	projectID := requirementProjectID(input.RequirementRow, input.RequirementExtra)
	if projectID == "" {
		return nil, fmt.Errorf("requirement project nexus mapping is required")
	}
	mapping, err := l.resolveRequirementProjectNexusMapping(projectID)
	if err != nil {
		return nil, err
	}
	wikiID := strings.TrimSpace(mapping.WikiID)
	fileName := path.Base(strings.TrimSpace(input.FileName))
	if fileName == "" || fileName == "." || fileName == "/" {
		fileName = "material"
	}
	title := firstNonEmpty(input.Title, fileName)
	sum := sha256.Sum256(input.Body)
	checksum := hex.EncodeToString(sum[:])
	artifactType := normalizeRequirementArtifactTypeQuery(input.ArtifactType)
	if artifactType == "" {
		artifactType = types.ArtifactTypeFinal
	}
	spaceID := l.requirementDraftCodriveSpaceID(input.RequirementRow)
	links := requirementDraftNexusLinks(projectID, input.RequirementRow, input.WorkItem)
	context := nexus.MaterialImportContext{Intent: "attach", Role: "reference", SlotKey: "draft", Reason: "AICP requirement draft upload"}
	tags := []string{"aicp", "requirement-draft"}
	idempotencyKey := requirementDraftMaterialSlug(input.RequirementRow, input.WorkItem, input.NodeID, fileName, checksum)
	if artifactType == "FINAL" {
		targetExternalID := requirementFinalNexusTargetExternalID(input)
		if targetExternalID == "" {
			return nil, fmt.Errorf("node_id or requirement_id is required")
		}
		links = []nexus.MaterialImportLink{requirementNexusTicketLink(targetExternalID)}
		context = nexus.MaterialImportContext{Intent: "adopt", Role: "attachment", SlotKey: requirementFinalNexusSlotKey(input.ArtifactID), ReplaceExisting: true, Reason: "AICP artifact marked as FINAL"}
		tags = []string{"aicp", "requirement-final"}
		idempotencyKey = requirementFinalMaterialSlug(input.RequirementRow, input.WorkItem, input.NodeID, input.ArtifactID, fileName, checksum)
	}
	return l.svcCtx.NexusClient.ImportMaterialFiles(l.ctx, nexus.CreateMaterialImportJobRequest{
		SpaceID:        spaceID,
		Title:          title,
		SourceType:     "file",
		Tags:           tags,
		Links:          links,
		Context:        context,
		IdempotencyKey: idempotencyKey,
		ContentHash:    checksum,
		Provenance: map[string]any{
			"source":        "aicp",
			"artifactType":  artifactType,
			"artifactId":    strings.TrimSpace(input.ArtifactID),
			"taskId":        strings.TrimSpace(input.TaskID),
			"requirementId": requirementID(input.RequirementRow),
			"workItemId":    workItemID(input.WorkItem),
			"nodeId":        strings.TrimSpace(input.NodeID),
			"wikiId":        wikiID,
		},
		Confirmation:  map[string]any{"confirmed": true, "source": "aicp"},
		ScanStatus:    "clean",
		CorrelationID: idempotencyKey,
	}, []nexus.FilePart{{
		FileName:    fileName,
		ContentType: input.ContentType,
		Reader:      bytes.NewReader(input.Body),
	}})
}

func (l *LifecycleAPILogic) requirementDraftCodriveSpaceID(requirement *model.Requirements) string {
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementsModel == nil || requirement == nil {
		return ""
	}
	spaceID, err := l.svcCtx.RequirementsModel.GetSpaceIDByRequirementID(l.ctx, strings.TrimSpace(requirement.Id))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(spaceID)
}

func requirementFinalNexusTargetExternalID(input requirementArtifactNexusUploadInput) string {
	for _, value := range []string{
		input.NodeID,
		requirementID(input.RequirementRow),
		workItemID(input.WorkItem),
		input.TaskID,
	} {
		if id := strings.TrimSpace(value); id != "" {
			return id
		}
	}
	return ""
}

func requirementFinalNexusSlotKey(artifactID string) string {
	artifactID = strings.TrimSpace(artifactID)
	if artifactID == "" {
		return "final"
	}
	return "final:" + artifactID
}

func requirementDraftNexusLinks(projectID string, requirement *model.Requirements, workItem *model.WorkItems) []nexus.MaterialImportLink {
	links := make([]nexus.MaterialImportLink, 0, 3)
	if id := strings.TrimSpace(workItemID(workItem)); id != "" {
		links = append(links, requirementNexusTicketLink(id))
	}
	if id := strings.TrimSpace(requirementID(requirement)); id != "" {
		links = append(links, requirementNexusTicketLink(id))
	}
	if id := strings.TrimSpace(projectID); id != "" {
		links = append(links, nexus.MaterialImportLink{ObjectType: "Project", ObjectID: id, Relation: "evidence"})
	}
	return links
}

func requirementNexusTicketLink(externalID string) nexus.MaterialImportLink {
	return nexus.MaterialImportLink{
		ObjectType: "Ticket",
		Provider:   "Codrive",
		ExternalID: strings.TrimSpace(externalID),
		Relation:   "evidence",
	}
}

func workItemID(workItem *model.WorkItems) string {
	if workItem == nil {
		return ""
	}
	return strings.TrimSpace(workItem.Id)
}

func (l *LifecycleAPILogic) resolveRequirementProjectNexusMapping(projectID string) (repo.KnowledgeMappingRecord, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return repo.KnowledgeMappingRecord{}, fmt.Errorf("requirement project nexus mapping is required")
	}
	mapping, err := l.svcCtx.KnowledgeMappingRepo.GetProjectDefault(l.ctx, projectID)
	if err == nil && mapping.Enabled && strings.TrimSpace(mapping.WikiID) != "" {
		return mapping, nil
	}
	if err != nil && !errors.Is(err, repo.ErrKnowledgeMappingNotFound) {
		return repo.KnowledgeMappingRecord{}, err
	}

	ensured, ensureErr := l.EnsureProjectNexusWiki(projectID)
	if ensureErr != nil {
		return repo.KnowledgeMappingRecord{}, fmt.Errorf("ensure requirement project nexus mapping: %w", ensureErr)
	}
	mapping, err = l.svcCtx.KnowledgeMappingRepo.GetProjectDefault(l.ctx, projectID)
	if err == nil && mapping.Enabled && strings.TrimSpace(mapping.WikiID) != "" {
		return mapping, nil
	}
	if ensured != nil && strings.TrimSpace(ensured.WikiID) != "" {
		return repo.KnowledgeMappingRecord{
			ProjectID: projectID,
			WikiID:    strings.TrimSpace(ensured.WikiID),
			WikiName:  strings.TrimSpace(ensured.WikiName),
			Enabled:   true,
		}, nil
	}
	return repo.KnowledgeMappingRecord{}, fmt.Errorf("requirement project nexus mapping is required")
}

func requirementProjectID(row *model.Requirements, extra lifecycleRequirementExtra) string {
	if row != nil && row.ProjectId.Valid {
		if projectID := strings.TrimSpace(row.ProjectId.String); projectID != "" {
			return projectID
		}
	}
	return strings.TrimSpace(extra.ProjectID)
}

func requirementDraftMaterialSlug(requirementRow *model.Requirements, workItem *model.WorkItems, nodeID, fileName string, contentHash ...string) string {
	parts := []string{"aicp-draft"}
	if requirementRow != nil && strings.TrimSpace(requirementRow.Id) != "" {
		parts = append(parts, safeNexusSlugSegment(requirementRow.Id))
	}
	if workItem != nil && strings.TrimSpace(workItem.Id) != "" {
		parts = append(parts, safeNexusSlugSegment(workItem.Id))
	}
	if strings.TrimSpace(nodeID) != "" {
		parts = append(parts, safeNexusSlugSegment(nodeID))
	}
	if strings.TrimSpace(fileName) != "" {
		parts = append(parts, safeNexusSlugSegment(fileName))
	}
	for _, hash := range contentHash {
		if strings.TrimSpace(hash) != "" {
			parts = append(parts, strings.TrimSpace(hash))
		}
	}
	seed := strings.Join(parts, "|")
	sum := sha256.Sum256([]byte(seed))
	return "aicp-draft-" + hex.EncodeToString(sum[:])[:32]
}

func requirementFinalMaterialSlug(requirementRow *model.Requirements, workItem *model.WorkItems, nodeID, artifactID, fileName string, contentHash ...string) string {
	parts := []string{"aicp-final"}
	if requirementRow != nil && strings.TrimSpace(requirementRow.Id) != "" {
		parts = append(parts, safeNexusSlugSegment(requirementRow.Id))
	}
	if workItem != nil && strings.TrimSpace(workItem.Id) != "" {
		parts = append(parts, safeNexusSlugSegment(workItem.Id))
	}
	if strings.TrimSpace(nodeID) != "" {
		parts = append(parts, safeNexusSlugSegment(nodeID))
	}
	if strings.TrimSpace(artifactID) != "" {
		parts = append(parts, safeNexusSlugSegment(artifactID))
	}
	if strings.TrimSpace(fileName) != "" {
		parts = append(parts, safeNexusSlugSegment(fileName))
	}
	for _, hash := range contentHash {
		if strings.TrimSpace(hash) != "" {
			parts = append(parts, strings.TrimSpace(hash))
		}
	}
	seed := strings.Join(parts, "|")
	sum := sha256.Sum256([]byte(seed))
	return "aicp-final-" + hex.EncodeToString(sum[:])[:32]
}

func safeNexusSlugSegment(value string) string {
	value = strings.TrimSpace(value)
	value = strings.ReplaceAll(value, "\\", "/")
	value = strings.Trim(value, "/")
	value = strings.ReplaceAll(value, "/", "-")
	if value == "" || value == "." || value == ".." {
		return "material"
	}
	return value
}

func (l *LifecycleAPILogic) resolveTaskIDForNode(nodeID string) (string, error) {
	if l.svcCtx.RequirementTasksModel == nil {
		return "", fmt.Errorf("database not configured")
	}
	rows, err := l.svcCtx.RequirementTasksModel.FindList(l.ctx, model.RequirementTasksFilter{
		RequirementNodeID: nodeID,
		Status:            "running",
	}, 0, 1)
	if err != nil {
		return "", err
	}
	if len(rows) > 0 && rows[0] != nil {
		return strings.TrimSpace(rows[0].Id), nil
	}
	// fall back to any latest task for this node
	all, err := l.svcCtx.RequirementTasksModel.FindList(l.ctx, model.RequirementTasksFilter{
		RequirementNodeID: nodeID,
	}, 0, 1)
	if err != nil {
		return "", err
	}
	if len(all) > 0 && all[0] != nil {
		return strings.TrimSpace(all[0].Id), nil
	}
	// No task exists for this node; caller will attach artifact directly to the node.
	return "", nil
}

// ListRequirementArtifacts 按 work-item 查询产物。
// 指定 work_item_id 时直接查 task_artifacts；未指定时先查 requirement 下全部 work_item_ids 再查。
func (l *LifecycleAPILogic) ListRequirementArtifacts(requirementID string, query types.ListRequirementArtifactsQuery) (*types.RequirementArtifactsListResponse, error) {
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil, fmt.Errorf("requirement id is required")
	}
	row, _, err := l.loadRequirementRow(requirementID)
	if err != nil {
		return nil, err
	}
	empty := &types.RequirementArtifactsListResponse{Artifacts: []types.LifecycleDocumentOutput{}}
	if query.Scope == "requirement" {
		if err := l.checkRequirementDocumentViewPermission(requirementID); err != nil {
			return nil, err
		}
		finder, ok := l.svcCtx.TaskArtifactsModel.(interface {
			FindActiveRequirementDocuments(context.Context, string) ([]*model.TaskArtifact, error)
		})
		if !ok {
			return nil, fmt.Errorf("database not configured")
		}
		artifacts, err := finder.FindActiveRequirementDocuments(l.ctx, requirementID)
		if err != nil {
			return nil, err
		}
		out, err := l.taskArtifactsToLifecycleDocuments(artifacts)
		if err != nil {
			return nil, err
		}
		return &types.RequirementArtifactsListResponse{Artifacts: out, CanUpload: errIfRequirementNotMutable(row.Status) == nil && l.checkRequirementDocumentWriteAccess(requirementID) == nil}, nil
	}
	if l.svcCtx.TaskArtifactsModel == nil || l.svcCtx.WorkItemsModel == nil {
		return empty, nil
	}

	workItemID := strings.TrimSpace(query.WorkItemID)
	artifactType := normalizeRequirementArtifactTypeQuery(query.ArtifactType)

	var artifacts []*model.TaskArtifact
	if workItemID != "" {
		workItem, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, workItemID)
		if err != nil {
			if err == model.ErrNotFound {
				return empty, nil
			}
			return nil, err
		}
		if workItem == nil || strings.TrimSpace(workItem.RequirementId) != requirementID {
			return empty, nil
		}
		artifacts, err = l.svcCtx.TaskArtifactsModel.FindActiveByWorkItemID(l.ctx, workItemID, artifactType)
	} else {
		workItemIDs, err := l.svcCtx.WorkItemsModel.FindIDsByRequirementID(l.ctx, requirementID)
		if err != nil {
			return nil, err
		}
		if len(workItemIDs) == 0 {
			return empty, nil
		}
		artifacts, err = l.svcCtx.TaskArtifactsModel.FindActiveByWorkItemIDs(l.ctx, workItemIDs, artifactType)
	}
	if err != nil {
		return nil, err
	}
	out, err := l.taskArtifactsToLifecycleDocuments(artifacts)
	if err != nil {
		return nil, err
	}
	return &types.RequirementArtifactsListResponse{Artifacts: out}, nil
}

func (l *LifecycleAPILogic) checkRequirementDocumentViewPermission(requirementID string) error {
	if IsAdminFromCtx(l.ctx) {
		return nil
	}
	userID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return ErrPermDocumentView
	}
	isRelated, err := IsRequirementRelatedParty(l.ctx, l.svcCtx, requirementID, userID)
	if err != nil {
		return err
	}
	if isRelated {
		return nil
	}
	canAccess, err := HasRequirementBusinessAccess(l.ctx, l.svcCtx, requirementID)
	if err != nil || !canAccess {
		return ErrPermDocumentView
	}
	return nil
}

func normalizeRequirementArtifactTypeQuery(raw string) string {
	raw = strings.TrimSpace(raw)
	return strings.Trim(raw, `'"`)
}

func isSupportedRequirementArtifactType(artifactType string) bool {
	switch strings.ToUpper(strings.TrimSpace(artifactType)) {
	case types.ArtifactTypeWorkItemInput, types.ArtifactTypeDraft, types.ArtifactTypeFinal:
		return true
	default:
		return false
	}
}

func normalizeWritableArtifactType(raw string) (string, error) {
	artifactType := strings.ToUpper(strings.TrimSpace(raw))
	if artifactType == "" {
		return types.ArtifactTypeFinal, nil
	}
	if artifactType == types.ArtifactTypeWorkItemInput || artifactType == types.ArtifactTypeFinal {
		return artifactType, nil
	}
	return "", fmt.Errorf("unsupported artifact_type: %q", artifactType)
}

func taskArtifactsToLifecycleDocumentsOutput(rows []*model.TaskArtifact) []types.LifecycleDocumentOutput {
	out := make([]types.LifecycleDocumentOutput, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		name := strings.TrimSpace(row.Title.String)
		if name == "" {
			name = strings.TrimSpace(row.FileName.String)
		}
		if name == "" {
			name = row.Id
		}
		out = append(out, types.LifecycleDocumentOutput{
			ID:            row.Id,
			ArtifactID:    row.Id,
			TaskID:        row.TaskId.String,
			WorkItemID:    row.WorkItemId.String,
			Name:          name,
			FileName:      row.FileName.String,
			Format:        row.Format,
			MimeType:      row.MimeType,
			SizeBytes:     row.SizeBytes.Int64,
			PreviewSource: "task-result",
			ArtifactType:  strings.TrimSpace(row.ArtifactType),
			ArtifactKind:  strings.TrimSpace(row.ArtifactKind),
			SourceURL:     strings.TrimSpace(row.SourceUrl.String),
			CreatedAt:     row.CreatedAt.Unix(),
			UpdatedAt:     row.UpdatedAt.Unix(),
		})
	}
	return out
}

func (l *LifecycleAPILogic) taskArtifactsToLifecycleDocuments(rows []*model.TaskArtifact) ([]types.LifecycleDocumentOutput, error) {
	out := taskArtifactsToLifecycleDocumentsOutput(rows)
	nodeCache := make(map[string]*model.RequirementNodes)
	outIndex := 0
	for _, row := range rows {
		if row == nil {
			continue
		}
		nodeID := strings.TrimSpace(row.RequirementNodeId)
		var node *model.RequirementNodes
		if nodeID != "" {
			if cached, ok := nodeCache[nodeID]; ok {
				node = cached
			} else if l.svcCtx.RequirementNodesModel != nil {
				if loaded, err := l.svcCtx.RequirementNodesModel.FindOne(l.ctx, nodeID); err == nil {
					node = loaded
				}
				nodeCache[nodeID] = node
			}
		}
		producerID := l.taskArtifactProducerUserID(row, node)
		if producerID != "" {
			producer, err := l.loadUserSummary(producerID)
			if err != nil {
				return nil, err
			}
			out[outIndex].Producer = producer
		}
		outIndex++
	}
	return out, nil
}

func (l *LifecycleAPILogic) taskArtifactProducerUserID(row *model.TaskArtifact, node *model.RequirementNodes) string {
	if row == nil {
		return ""
	}
	if userID := strings.TrimSpace(row.CreatedBy.String); userID != "" {
		return userID
	}
	if l.svcCtx.RequirementTasksModel != nil && row.TaskId.Valid && strings.TrimSpace(row.TaskId.String) != "" {
		if taskRow, err := l.svcCtx.RequirementTasksModel.FindOne(l.ctx, row.TaskId.String); err == nil && taskRow != nil {
			if userID := taskArtifactProducerUserID(taskRow.Extra, taskRow.CreatedBy); userID != "" {
				return userID
			}
		}
	}
	if node != nil && node.AssigneeUserId.Valid {
		return strings.TrimSpace(node.AssigneeUserId.String)
	}
	return ""
}

func (l *LifecycleAPILogic) PatchRequirementArtifact(requirementID, artifactID string, req types.PatchArtifactRequest) (*types.PatchArtifactResponse, error) {
	requirementID = strings.TrimSpace(requirementID)
	artifactID = strings.TrimSpace(artifactID)
	if requirementID == "" {
		return nil, fmt.Errorf("requirement id is required")
	}
	if artifactID == "" {
		return nil, fmt.Errorf("artifact id is required")
	}
	row, _, err := l.loadRequirementRow(requirementID)
	if err != nil {
		return nil, err
	}
	if err := errIfRequirementNotMutable(row.Status); err != nil {
		return nil, err
	}
	if l.svcCtx.TaskArtifactRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	// verify artifact belongs to this requirement
	record, err := l.svcCtx.TaskArtifactRepo.Find(l.ctx, artifactID)
	if err == repo.ErrTaskNotFound {
		return nil, fmt.Errorf("artifact not found")
	}
	if err != nil {
		return nil, err
	}
	// 需求级文档（直接上传到需求、不挂节点/任务/工作项）：归属与读取、删除接口同规则，仅上传人或系统管理员可编辑正文。
	if strings.TrimSpace(record.RequirementNodeID) == "" {
		if strings.TrimSpace(record.RequirementID) != requirementID || strings.TrimSpace(record.WorkItemID) != "" || strings.TrimSpace(record.TaskID) != "" {
			return nil, fmt.Errorf("artifact not found")
		}
		actorUserID := taskArtifactActorUserID(l.ctx)
		if actorUserID == "" || (actorUserID != strings.TrimSpace(record.CreatedBy) && !IsAdminFromCtx(l.ctx)) {
			return nil, ErrPermRequirementDocumentEdit
		}
		if strings.EqualFold(strings.TrimSpace(record.ArtifactKind), types.ArtifactKindLink) {
			return nil, fmt.Errorf("link artifact content is immutable")
		}
		return NewTaskArtifactLogic(l.ctx, l.svcCtx).PatchContent("", artifactID, req)
	}
	if l.svcCtx.RequirementNodesModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	node, err := l.svcCtx.RequirementNodesModel.FindOne(l.ctx, record.RequirementNodeID)
	if err == model.ErrNotFound || node == nil || strings.TrimSpace(node.RequirementId) != requirementID {
		return nil, fmt.Errorf("artifact not found")
	}
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(strings.TrimSpace(record.ArtifactKind), types.ArtifactKindLink) {
		if strings.TrimSpace(req.Title) == "" {
			return nil, fmt.Errorf("artifact title is required")
		}
		updater, ok := l.svcCtx.TaskArtifactRepo.(repo.ArtifactTitleUpdater)
		if !ok {
			return nil, fmt.Errorf("link artifact title update unavailable")
		}
		updated, err := updater.UpdateTitle(l.ctx, artifactID, req.Title, l.resolveActorUserID(""))
		if err != nil {
			return nil, err
		}
		return &types.PatchArtifactResponse{
			ArtifactID:     updated.ID,
			FileName:       updated.FileName,
			Format:         updated.Format,
			MimeType:       updated.MimeType,
			SizeBytes:      updated.SizeBytes,
			ChecksumSHA256: updated.ChecksumSHA256,
			UpdatedAt:      updated.UpdatedAt,
		}, nil
	}
	return NewTaskArtifactLogic(l.ctx, l.svcCtx).PatchContent(record.TaskID, artifactID, req)
}

// FinalizeRequirementArtifact 将 artifact 设为 work-item 终稿。
//
// 业务规则：
//   - 每个 artifact 必须绑定 work_item_id；
//   - 同一 requirement work-item 允许多个 FINAL 并存；
//   - 设终稿时只把当前 artifact 升为 FINAL，其他 FINAL 保持不变。
//
// 对应接口：POST /api/requirements/:id/artifacts/:artifactId/finalization
func (l *LifecycleAPILogic) FinalizeRequirementArtifact(requirementID, artifactID string) (*types.RequirementArtifactFinalizationResponse, error) {
	requirementID = strings.TrimSpace(requirementID)
	artifactID = strings.TrimSpace(artifactID)
	if requirementID == "" {
		return nil, fmt.Errorf("requirement id is required")
	}
	if artifactID == "" {
		return nil, fmt.Errorf("artifact id is required")
	}
	requirementRow, requirementExtra, err := l.loadRequirementRow(requirementID)
	if err != nil {
		return nil, err
	}
	if err := errIfRequirementNotMutable(requirementRow.Status); err != nil {
		return nil, err
	}
	if l.svcCtx.TaskArtifactsModel == nil || l.svcCtx.TaskArtifactRepo == nil || l.svcCtx.RequirementNodesModel == nil || l.svcCtx.WorkItemsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	record, err := l.svcCtx.TaskArtifactsModel.FindOne(l.ctx, artifactID)
	if err == model.ErrNotFound {
		return nil, fmt.Errorf("artifact not found")
	}
	if err != nil {
		return nil, err
	}
	node, err := l.svcCtx.RequirementNodesModel.FindOne(l.ctx, record.RequirementNodeId)
	if err == model.ErrNotFound || node == nil || strings.TrimSpace(node.RequirementId) != requirementID {
		return nil, fmt.Errorf("artifact not found")
	}
	if err != nil {
		return nil, err
	}

	// 终稿必须挂在 work-item 上；未绑定 work-item 的 artifact 不允许设终稿。
	workItemID := strings.TrimSpace(record.WorkItemId.String)
	if !record.WorkItemId.Valid || workItemID == "" {
		return nil, fmt.Errorf("artifact is not bound to a work item")
	}
	workItem, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, workItemID)
	if err == model.ErrNotFound {
		return nil, fmt.Errorf("work item not found")
	}
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(workItem.RequirementId) != requirementID {
		return nil, fmt.Errorf("artifact not found")
	}

	actorUserID := strings.TrimSpace(l.resolveActorUserID(""))
	// 当前 artifact → FINAL；同 work-item 的其他 FINAL 保持不变。
	if _, err := l.svcCtx.TaskArtifactRepo.UpdateArtifactType(l.ctx, artifactID, "FINAL", actorUserID, artifactWebhookContextForRecord(l.ctx, l.svcCtx, repo.ArtifactRecord{
		ID:        artifactID,
		ObjectKey: record.StorageObjectKey,
	}, repo.ArtifactWebhookContext{
		ProjectID:         requirementProjectID(requirementRow, requirementExtra),
		RequirementID:     requirementID,
		TaskID:            strings.TrimSpace(record.TaskId.String),
		RequirementNodeID: strings.TrimSpace(record.RequirementNodeId),
	})); err != nil {
		return nil, err
	}

	if l.svcCtx.ConfPtr().NexusMaterialUploadEnabled() && !NewTaskArtifactLogic(l.ctx, l.svcCtx).nexusArtifactWebhookDeliveryEnabled() {
		if l.svcCtx.StorageClient == nil || l.svcCtx.StorageObjectsModel == nil {
			return nil, fmt.Errorf("database not configured")
		}
		storageObjectID := strings.TrimSpace(record.StorageObjectId)
		if storageObjectID == "" {
			return nil, fmt.Errorf("artifact storage object not found")
		}
		storageObject, err := l.svcCtx.StorageObjectsModel.FindOne(l.ctx, storageObjectID)
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("artifact storage object not found")
		}
		if err != nil {
			return nil, err
		}
		objectKey := strings.TrimSpace(storageObject.ObjectKey)
		if objectKey == "" {
			return nil, fmt.Errorf("artifact storage object not found")
		}
		body, err := l.svcCtx.StorageClient.Get(l.ctx, objectKey)
		if err != nil {
			return nil, err
		}
		if _, err := l.uploadRequirementArtifactBytesToNexus(requirementArtifactNexusUploadInput{
			RequirementRow:   requirementRow,
			RequirementExtra: requirementExtra,
			WorkItem:         workItem,
			NodeID:           strings.TrimSpace(record.RequirementNodeId),
			TaskID:           strings.TrimSpace(record.TaskId.String),
			ArtifactID:       artifactID,
			ArtifactType:     "FINAL",
			Title:            firstNonEmpty(record.Title.String, record.FileName.String),
			FileName:         record.FileName.String,
			ContentType:      firstNonEmpty(record.MimeType, storageObject.ContentType.String),
			Body:             body,
		}); err != nil {
			return nil, err
		}
	}

	if err := enqueueRequirementArtifactFinalizedEvent(l.ctx, l.svcCtx, requirementID, record.Id, firstNonEmpty(record.Title.String, record.FileName.String)); err != nil {
		return nil, err
	}
	return &types.RequirementArtifactFinalizationResponse{
		ArtifactID:   record.Id,
		FileName:     record.FileName.String,
		Format:       record.Format,
		MimeType:     record.MimeType,
		SizeBytes:    record.SizeBytes.Int64,
		ArtifactType: "FINAL",
		UpdatedAt:    time.Now().Unix(),
	}, nil
}

func validateLocalArtifactUpdate(target, published string) error {
	if target != "" && target != published {
		return fmt.Errorf("upload target does not match the published local artifact")
	}
	return nil
}
