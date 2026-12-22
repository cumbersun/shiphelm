package logic

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
)

// projectMaterialEntry 单条物料的导出元数据。Body 仅在路径 1（JSONB 历史）下预加载；
// 路径 2/3（S3 存储）在写入 zip 时才通过 storageClient.Get 拉取。
type projectMaterialEntry struct {
	Source        string // "doc-content" | "doc-storage" | "task-artifact"
	RequirementID string // 用于决定 zip 内的 folder 名
	DocumentID    string // 去重 key（content 路径）
	StorageID     string // 去重 key（S3 路径）
	Title         string
	FileName      string // 推荐文件名（含扩展名）
	Format        string
	MimeType      string
	ObjectKey     string
	Bucket        string
	Body          []byte
}

// projectMaterialDownloader 是 storage.Client 的最小子集，便于在测试时 stub。
type projectMaterialDownloader interface {
	Get(ctx context.Context, key string) ([]byte, error)
}

// ExportProjectMaterials 把指定项目下所有需求（含三路物料来源）打包成 zip 字节流。
// 调用方应确保 caller 已经过 ResourceAccessValidator 的 project 鉴权。
func (l *LifecycleAPILogic) ExportProjectMaterials(projectID string) (string, []byte, error) {
	if l == nil || l.svcCtx == nil {
		return "", nil, errors.New("server not configured")
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return "", nil, errors.New("project id is required")
	}
	if l.svcCtx.ProjectRepo == nil || l.svcCtx.RequirementsModel == nil {
		return "", nil, errors.New("database not configured")
	}

	project, err := l.svcCtx.ProjectRepo.Get(l.ctx, projectID)
	if err != nil {
		return "", nil, fmt.Errorf("project not found: %w", err)
	}

	// 业务线 scope 过滤：与 ListProjectsV2 一致。空 slice=返回空，nil=不限制。
	scope, _ := ctxkey.GetListScope(l.ctx)
	filter := model.RequirementsFilter{ProjectID: projectID}
	if scope.BusinessIDs != nil {
		filter.BusinessIDs = scope.BusinessIDs
	}
	requirements, err := l.svcCtx.RequirementsModel.FindList(l.ctx, filter, 0, 10000)
	if err != nil {
		return "", nil, err
	}

	seen := make(map[string]struct{})
	var entries []projectMaterialEntry
	for _, req := range requirements {
		if req == nil {
			continue
		}
		reqID := strings.TrimSpace(req.Id)
		if reqID == "" {
			continue
		}
		docEntries, err := l.collectRequirementDocuments(reqID)
		if err != nil {
			return "", nil, err
		}
		artifactEntries, err := l.collectRequirementTaskArtifacts(reqID)
		if err != nil {
			return "", nil, err
		}
		for _, e := range append(docEntries, artifactEntries...) {
			key := e.StorageID
			if key == "" {
				key = "doc:" + e.DocumentID
			}
			if key == "" {
				continue
			}
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			entries = append(entries, e)
		}
	}

	filename := sanitizeZipEntryName(project.Name) + "-materials.zip"
	body, err := buildProjectMaterialsZip(project.Name, requirements, entries, l.svcCtx.StorageClient, l.ctx)
	if err != nil {
		return "", nil, err
	}
	return filename, body, nil
}

// rawDocumentRow 是 documents JOIN storage_objects 的行级映射。
// 仅在路径 1+2 使用；DocumentsModel 自带 struct 不含 storage_object_id 字段。
type rawDocumentRow struct {
	Id              string         `gorm:"column:id"`
	BizId           string         `gorm:"column:biz_id"`
	BizType         string         `gorm:"column:biz_type"`
	Title           string         `gorm:"column:title"`
	Format          string         `gorm:"column:format"`
	Content         string         `gorm:"column:content"`
	FileUrl         sql.NullString `gorm:"column:file_url"`
	StorageObjectId sql.NullString `gorm:"column:storage_object_id"`
	ObjectKey       sql.NullString `gorm:"column:object_key"`
	Bucket          sql.NullString `gorm:"column:bucket"`
	ContentType     sql.NullString `gorm:"column:content_type"`
}

func (l *LifecycleAPILogic) collectRequirementDocuments(requirementID string) ([]projectMaterialEntry, error) {
	if l.svcCtx.DefaultDB == nil {
		return nil, nil
	}
	// 文档通过 (biz_type, biz_id) 与需求关联。需求下的"历史物料"通常在执行阶段产生，
	// 所以它们的 biz_type 可能是 REQUIREMENT / PHASE / NODE / REQUIREMENT_TASK 中的任意一种。
	// 这里用 OR 子查询覆盖整个需求树，避免漏导历史 JSONB 文档。
	// 内层先按 created_at 排序，外层再做 DISTINCT，
	// 避免 PostgreSQL "ORDER BY expressions must appear in select list" 错误。
	var rows []rawDocumentRow
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT DISTINCT id, biz_id, biz_type, title, format, content, file_url,
		       storage_object_id, object_key, bucket, content_type
		  FROM (
		    SELECT d.id, d.biz_id, d.biz_type, d.title, d.format, d.content, d.file_url,
		           d.storage_object_id,
		           so.object_key, so.bucket, so.content_type,
		           d.created_at
		      FROM documents d
		      LEFT JOIN storage_objects so ON so.id = d.storage_object_id
		     WHERE d.deleted_at IS NULL
		       AND (
		        (d.biz_type = 'REQUIREMENT'       AND d.biz_id = ?::uuid)
		 OR (d.biz_type = 'PHASE'             AND d.biz_id IN (SELECT id FROM requirement_phases WHERE requirement_id = ?::uuid AND deleted_at IS NULL))
		 OR (d.biz_type = 'NODE'              AND d.biz_id IN (SELECT rn.id FROM requirement_nodes rn JOIN requirement_phases rp ON rn.requirement_phase_id = rp.id WHERE rp.requirement_id = ?::uuid AND rn.deleted_at IS NULL AND rp.deleted_at IS NULL))
		 OR (d.biz_type = 'REQUIREMENT_TASK'  AND d.biz_id IN (SELECT rt.id FROM requirement_tasks rt JOIN requirement_nodes rn ON rt.requirement_node_id = rn.id JOIN requirement_phases rp ON rn.requirement_phase_id = rp.id WHERE rp.requirement_id = ?::uuid AND rt.deleted_at IS NULL AND rn.deleted_at IS NULL AND rp.deleted_at IS NULL))
		       )
		     ORDER BY d.created_at ASC
		  ) sub
	`, requirementID, requirementID, requirementID, requirementID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]projectMaterialEntry, 0, len(rows))
	for _, r := range rows {
		if r.StorageObjectId.Valid && strings.TrimSpace(r.StorageObjectId.String) != "" {
			fileName := fileNameFromObjectKey(r.ObjectKey.String, r.FileUrl.String, r.Title, r.Format)
			out = append(out, projectMaterialEntry{
				Source:        "doc-storage",
				RequirementID: requirementID,
				StorageID:     r.StorageObjectId.String,
				Title:         r.Title,
				FileName:      fileName,
				Format:        r.Format,
				MimeType:      r.ContentType.String,
				ObjectKey:     r.ObjectKey.String,
				Bucket:        r.Bucket.String,
			})
			continue
		}
		if strings.TrimSpace(r.Content) != "" {
			bodyStr := normalizeDocumentBody(r.Content)
			body := []byte(bodyStr)
			if len(body) == 0 {
				body = []byte(r.Content)
			}
			fileName := fileNameFromFormat(r.Title, r.Format)
			out = append(out, projectMaterialEntry{
				Source:        "doc-content",
				RequirementID: requirementID,
				DocumentID:    r.Id,
				Title:         r.Title,
				FileName:      fileName,
				Format:        r.Format,
				MimeType:      "application/json",
				Body:          body,
			})
		}
	}
	return out, nil
}

func (l *LifecycleAPILogic) collectRequirementTaskArtifacts(requirementID string) ([]projectMaterialEntry, error) {
	if l.svcCtx.DefaultDB == nil || l.svcCtx.RequirementNodesModel == nil || l.svcCtx.TaskArtifactsModel == nil {
		return nil, nil
	}
	var phases []*model.RequirementPhases
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Where("requirement_id = ?::uuid AND deleted_at IS NULL", requirementID).
		Find(&phases).Error; err != nil {
		return nil, err
	}
	if len(phases) == 0 {
		return nil, nil
	}
	phaseIDs := make([]string, 0, len(phases))
	for _, p := range phases {
		if p == nil {
			continue
		}
		phaseIDs = append(phaseIDs, strings.TrimSpace(p.Id))
	}
	nodes, err := l.svcCtx.RequirementNodesModel.FindByPhases(l.ctx, phaseIDs)
	if err != nil {
		return nil, err
	}
	out := make([]projectMaterialEntry, 0)
	for _, n := range nodes {
		if n == nil {
			continue
		}
		artifacts, err := l.svcCtx.TaskArtifactsModel.FindActiveByNode(l.ctx, n.Id)
		if err != nil {
			return nil, err
		}
		for _, a := range artifacts {
			if a == nil {
				continue
			}
			fileName := fileNameFromObjectKey(a.StorageObjectKey, a.FileName.String, a.Title.String, a.Format)
			out = append(out, projectMaterialEntry{
				Source:        "task-artifact",
				RequirementID: requirementID,
				StorageID:     a.StorageObjectId,
				Title:         a.Title.String,
				FileName:      fileName,
				Format:        a.Format,
				MimeType:      a.MimeType,
				ObjectKey:     a.StorageObjectKey,
				Bucket:        a.StorageObjectBucket,
			})
		}
	}
	return out, nil
}

func buildProjectMaterialsZip(
	projectName string,
	requirements []*model.Requirements,
	entries []projectMaterialEntry,
	storageClient projectMaterialDownloader,
	ctx context.Context,
) ([]byte, error) {
	folderByReq := make(map[string]string, len(requirements))
	for _, req := range requirements {
		if req == nil {
			continue
		}
		folder := sanitizeZipEntryName(req.Title) + "-" + sanitizeZipEntryName(req.RequirementNo)
		if folder == "-" {
			folder = strings.TrimSpace(req.Id)
		}
		folderByReq[req.Id] = folder
	}
	projectFolder := sanitizeZipEntryName(projectName)
	if projectFolder == "" {
		projectFolder = "project"
	}

	// 同 folder 下同名 file 追加 (n) 后缀
	usedInFolder := make(map[string]map[string]int)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	addFile := func(folder, name string, body []byte) error {
		w, err := zw.Create(path.Join(folder, name))
		if err != nil {
			return err
		}
		if len(body) == 0 {
			return nil
		}
		_, err = w.Write(body)
		return err
	}

	for _, e := range entries {
		folder := folderByReq[e.RequirementID]
		if folder == "" {
			folder = "ungrouped"
		}
		name := strings.TrimSpace(e.FileName)
		if name == "" {
			name = "untitled"
		}
		// 同 folder 去重
		if _, ok := usedInFolder[folder]; !ok {
			usedInFolder[folder] = make(map[string]int)
		}
		used := usedInFolder[folder]
		if used[name] > 0 {
			ext := path.Ext(name)
			base := strings.TrimSuffix(name, ext)
			name = fmt.Sprintf("%s (%d)%s", base, used[name]+1, ext)
		}
		used[name]++

		body := e.Body
		if e.ObjectKey != "" {
			if storageClient == nil {
				_ = zw.Close()
				return nil, fmt.Errorf("object storage not configured; cannot read %s", e.ObjectKey)
			}
			b, err := storageClient.Get(ctx, e.ObjectKey)
			if err != nil {
				_ = zw.Close()
				return nil, fmt.Errorf("read object %s: %w", e.ObjectKey, err)
			}
			body = b
		}

		if err := addFile(path.Join(projectFolder, folder), name, body); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}

	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// sanitizeZipEntryName 去除 zip entry 名中的非法字符：/ \ : * ? " < > | 与控制字符。
// 空字符串返回空，由调用方决定 fallback。
func sanitizeZipEntryName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	replacer := strings.NewReplacer(
		"\\", "_", "/", "_", ":", "_", "*", "_", "?", "_",
		"\"", "_", "<", "_", ">", "_", "|", "_",
	)
	return replacer.Replace(s)
}

// fileNameFromFormat 根据 title + format 推断文件名（含扩展名）。
// 适用于路径 1（JSONB 内容，无真实文件名）。
func fileNameFromFormat(title, format string) string {
	base := strings.TrimSpace(title)
	if base == "" {
		base = "untitled"
	}
	ext := formatToExtension(format)
	if ext == "" {
		ext = "txt"
	}
	return sanitizeZipEntryName(base) + "." + ext
}

// fileNameFromObjectKey 优先使用原始 fileName；否则用 object_key 的 base 名；
// 都没有则回退到 title+format。最后确保带扩展名。
func fileNameFromObjectKey(objectKey, fileName, title, format string) string {
	name := strings.TrimSpace(fileName)
	if name != "" {
		// 已经是带路径的文件名时取 base
		name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	}
	if name == "" || name == "." || name == "/" {
		name = strings.TrimSpace(path.Base(strings.ReplaceAll(objectKey, "\\", "/")))
	}
	if name == "" || name == "." || name == "/" {
		name = strings.TrimSpace(title)
	}
	if name == "" {
		name = "untitled"
	}
	if path.Ext(name) == "" {
		ext := formatToExtension(format)
		if ext != "" {
			name = name + "." + ext
		}
	}
	return sanitizeZipEntryName(name)
}

func formatToExtension(format string) string {
	switch strings.ToUpper(strings.TrimSpace(format)) {
	case "MARKDOWN", "MD":
		return "md"
	case "HTML":
		return "html"
	case "JSON":
		return "json"
	case "TEXT", "TXT":
		return "txt"
	case "PDF":
		return "pdf"
	case "YAML", "YML":
		return "yaml"
	case "PNG":
		return "png"
	case "JPG", "JPEG":
		return "jpg"
	case "SVG":
		return "svg"
	}
	return strings.ToLower(strings.TrimSpace(format))
}
