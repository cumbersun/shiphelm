package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/tool"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

// maxProjectMaterialBytes 单次上传体积上限：50MB。
// 项目物料统一 50MB（REQ-4156 Bug 附件放宽），上限独立于任务产物上传。
const maxProjectMaterialBytes = 50 << 20

func ProjectMaterialMaxUploadBytes() int64 {
	return maxProjectMaterialBytes
}

type projectMaterialStorageDeleter interface {
	Delete(ctx context.Context, key string) error
}

var (
	// ErrProjectMaterialProjectRequired 路径缺 :id
	ErrProjectMaterialProjectRequired = errors.New("project id is required")
	// ErrProjectMaterialFileRequired multipart form 缺 file 字段
	ErrProjectMaterialFileRequired = errors.New("Please select a file to upload")
	// ErrProjectMaterialFileTooLarge 文件超过 50MB
	ErrProjectMaterialFileTooLarge = errors.New("File exceeds the 50 MiB upload limit. Please compress the file and try again")
	// ErrProjectMaterialImageBedTooLarge 文件超过 ImageBed 的 50 MiB 限制
	ErrProjectMaterialImageBedTooLarge = errors.New("File exceeds the 50 MiB upload limit. Please compress the file and try again")
	// ErrProjectMaterialNotFound 项目不存在
	ErrProjectMaterialNotFound = errors.New("project not found")
	// ErrProjectMaterialAccessDenied 调用者对项目所在空间无访问权
	ErrProjectMaterialAccessDenied = errors.New("no access to this project")
	// ErrProjectMaterialStorageNotConfigured 对象存储未启用
	ErrProjectMaterialStorageNotConfigured = errors.New("object storage not configured")
	// ErrProjectMaterialPublicURLNotConfigured BaseURL 缺配置，无法拼出可访问 URL
	ErrProjectMaterialPublicURLNotConfigured = errors.New("object storage public base url not configured")
	// ErrProjectMaterialMimeNotAllowed 文件类型不在允许列表内（直接展示给用户）
	ErrProjectMaterialMimeNotAllowed = errors.New("附件仅支持图片、PDF、Word（.doc/.docx）、Excel（.xls/.xlsx）、PowerPoint（.ppt/.pptx）、纯文本（.txt/.md/.csv）、压缩包（.zip/.rar/.7z）和常见视频，当前文件类型暂不支持")
)

// UploadProjectMaterial 富文本物料上传。
//
// 上传 multipart/form-data：字段 file 必填；category 选填，默认 "rich-text"。
// 对象 key 模板：artifact/{env}/{projectID}/{fileName}_{timestamp}，由 storage.ProjectMaterialObjectKey 构造。
// 公网 URL 由 ObjectStorage.BaseURL + ObjectInfo.Key 拼出；env 段由 ObjectStorage.UploadEnv 显式控制，
// 未配置时按 RestConf.Mode 归一化为 dev/prod/pre/test。
//
// 鉴权：要求项目存在（ProjectRepo.Get）；调用者空间 scope 必须包含该项目所在 space
// （复用 requireProjectSpaceAccess；与 PATCH /api/projects/:id 一致）。
//
// 元数据落 storage_objects（V018），projectId 与 category 写入 extra JSONB。
// 不引入新表，避免给本已分散的元数据再添表。
func (l *LifecycleAPILogic) UploadProjectMaterial(
	projectID, category string,
	header *multipart.FileHeader,
) (*types.UploadProjectMaterialResponse, error) {
	if l == nil || l.svcCtx == nil {
		return nil, fmt.Errorf("service context not configured")
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, ErrProjectMaterialProjectRequired
	}
	if header == nil {
		return nil, ErrProjectMaterialFileRequired
	}
	if l.svcCtx.StorageClient == nil {
		return nil, ErrProjectMaterialStorageNotConfigured
	}
	if l.svcCtx.StorageObjectsModel == nil {
		return nil, ErrProjectMaterialStorageNotConfigured
	}
	if l.svcCtx.ProjectRepo == nil {
		return nil, ErrProjectMaterialProjectRequired
	}

	// 1) 项目存在 + 空间 scope 鉴权
	if err := l.requireProjectSpaceAccess(l.ctx, projectID); err != nil {
		// requireProjectSpaceAccess 共用于 KB 业务线接口；它会把"项目不存在"映射到
		// ErrKBNotFound、"空间无权限"映射到 ErrKBPermissionAccessDenied。
		// 这里统一翻译为物料维度的错误码，避免响应里出现 "knowledge base" 字样。
		switch {
		case errors.Is(err, ErrKBNotFound):
			return nil, ErrProjectMaterialNotFound
		case errors.Is(err, ErrKBPermissionAccessDenied):
			return nil, ErrProjectMaterialAccessDenied
		default:
			return nil, err
		}
	}

	// 2) 体积检查
	if header.Size > maxProjectMaterialBytes {
		return nil, ErrProjectMaterialFileTooLarge
	}

	// 3) 读 body（限读 max+1 字节，再做一次兜底校验，防止 multipart 头与实际不一致）
	file, err := header.Open()
	if err != nil {
		return nil, fmt.Errorf("open uploaded file: %w", err)
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, maxProjectMaterialBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read uploaded file: %w", err)
	}
	if int64(len(body)) > maxProjectMaterialBytes {
		return nil, ErrProjectMaterialFileTooLarge
	}

	// 4) 文件名清洗（防 ../ 与空名）
	fileName := path.Base(strings.TrimSpace(header.Filename))
	if fileName == "." || fileName == "/" || fileName == "" {
		fileName = "material.bin"
	}
	contentType := resolveMaterialContentType(header.Header.Get("Content-Type"), fileName)
	useImageBed := l.svcCtx.ImageBed != nil
	if useImageBed && !l.svcCtx.ImageBed.MimeAllowed(contentType) {
		return nil, ErrProjectMaterialMimeNotAllowed
	}
	if err := validateMaterialMimeConsistency(contentType, body); err != nil {
		return nil, err
	}
	// CSV 公式注入中和（2026-09 安全扫描，低危）。放在 MIME 一致性校验**之后**：
	// 校验要看用户上传的原始字节，中和要改字节，顺序反了就会拿改过的内容去判 MIME。
	// 只做 requirement-attachment——它是会被别人当评审材料下载打开的那类，风险面明确；
	// 其余类别改内容的代价大于收益。详见 csv_formula_neutralize.go 的沿革注释。
	formulaNeutralized := false
	if isRequirementAttachmentMaterialCategory(category) && isCSVMaterialContentType(contentType) {
		body, formulaNeutralized = neutralizeCSVFormulaInjection(body)
	}
	uniqueFileName := buildUniqueMaterialFileName(fileName)

	// 5) 构造 S3 object key（env 由 ObjectStorage.UploadEnv 或 Mode 归一化）
	envSegment := config.NormalizeUploadEnvSegment(l.svcCtx.Conf().Mode)
	if l.svcCtx.Conf().ObjectStorage.UploadEnv != "" {
		envSegment = strings.ToLower(strings.TrimSpace(l.svcCtx.Conf().ObjectStorage.UploadEnv))
	}
	objectKey := storage.ProjectMaterialObjectKey(envSegment, projectID, uniqueFileName)

	// 6) 项目物料仍走图床。动态预上传单独走 ObjectStorage，见 uploadProjectMaterialStandaloneWithStatus。
	var objectInfo storage.ObjectInfo
	if useImageBed {
		objectInfo, err = l.svcCtx.ImageBed.PutObject(l.ctx, storage.PutObjectInput{
			Key:                objectKey,
			ContentType:        contentType,
			ContentDisposition: materialContentDisposition(category, contentType, fileName),
			Body:               body,
		})
	} else {
		objectInfo, err = l.svcCtx.StorageClient.Put(l.ctx, storage.PutObjectInput{
			Key:                objectKey,
			ContentType:        contentType,
			ContentDisposition: materialContentDisposition(category, contentType, fileName),
			Body:               body,
		})
	}
	if err != nil {
		return nil, fmt.Errorf("put object: %w", err)
	}

	// 7) 写 storage_objects 元数据
	actor := strings.TrimSpace(l.resolveActorUserID(""))
	storageObjectID := uuid.NewString()
	now := time.Now().UTC()
	extra := map[string]any{
		"projectId": projectID,
		"category":  firstNonEmpty(strings.TrimSpace(category), "rich-text"),
		"env":       envSegment,
	}
	if actor != "" {
		extra["uploaderUserId"] = actor
	}
	extraJSON, _ := json.Marshal(extra)
	if err := l.svcCtx.StorageObjectsModel.Insert(l.ctx, &model.StorageObject{
		Id:          storageObjectID,
		Provider:    firstNonEmpty(objectInfo.Provider, "s3"),
		Bucket:      objectInfo.Bucket,
		ObjectKey:   objectInfo.Key,
		ContentType: sql.NullString{String: objectInfo.ContentType, Valid: objectInfo.ContentType != ""},
		SizeBytes:   sql.NullInt64{Int64: objectInfo.SizeBytes, Valid: objectInfo.SizeBytes > 0},
		Checksum:    sql.NullString{String: objectInfo.Checksum, Valid: objectInfo.Checksum != ""},
		Status:      "ACTIVE",
		CreatedAt:   now,
		UpdatedAt:   now,
		CreatedBy:   sql.NullString{String: actor, Valid: actor != ""},
		UpdatedBy:   sql.NullString{String: actor, Valid: actor != ""},
		Extra:       string(extraJSON),
	}); err != nil {
		// 上传已成功，DB 落库失败：log 后继续返回 URL（前端可见，运维可按日志重放）。
		// 与 TaskArtifactLogic.Upload 行为一致（DB 失败不让上传前功尽弃）。
		logx.WithContext(l.ctx).Errorf(
			"[project_material_upload] insert storage_object failed: object_id=%s key=%s err=%v",
			storageObjectID, objectInfo.Key, err,
		)
	}

	publicURL, err := l.buildProjectMaterialPublicURLForUploader(useImageBed, objectInfo.Key)
	if err != nil {
		return nil, err
	}

	resp := &types.UploadProjectMaterialResponse{
		URL:                publicURL,
		ObjectKey:          objectInfo.Key,
		Bucket:             objectInfo.Bucket,
		FileName:           uniqueFileName,
		ContentType:        objectInfo.ContentType,
		SizeBytes:          objectInfo.SizeBytes,
		Checksum:           objectInfo.Checksum,
		StorageObjectID:    storageObjectID,
		FormulaNeutralized: formulaNeutralized,
		ProjectID:          projectID,
	}
	publishProjectMaterialWebhookEventAsync(l.ctx, l.svcCtx, *resp, firstNonEmpty(strings.TrimSpace(category), "rich-text"), actor)
	return resp, nil
}

// UploadProjectMaterialStandalone 通用物料上传，可选携带 projectId 归属。
//
// 与 UploadProjectMaterial 的区别：
//  1. 默认不要求项目存在；传入 projectId 时会校验项目空间 scope。
//  2. object key 走 storage.ProjectMaterialStandaloneObjectKey 模板：artifact/{env}/shared/{filename}。
//  3. 响应 ProjectID 字段在传入并校验通过时回填 projectId。
//
// 2026-06-09 改造：富文本编辑器物料上传从项目绑定改为通用桶，简化前端调用、避免后端
// 误把"未关联项目"的文件归档到错误项目的物料统计中。
func (l *LifecycleAPILogic) UploadProjectMaterialStandalone(
	category string,
	header *multipart.FileHeader,
	hints ...string,
) (*types.UploadProjectMaterialResponse, error) {
	// Project documents must be readable by the authenticated document analysis pipeline.
	useObjectStorage := strings.TrimSpace(category) == stakeholderDocumentEntityType
	return l.uploadProjectMaterialStandaloneWithStatus("ACTIVE", useObjectStorage, false, category, header, hints...)
}

// UploadProjectMaterialStandaloneDraft uploads an object for a two-phase
// consumer such as activity attachments. The object remains draft until the
// activity transaction binds it and promotes it to ACTIVE.
func (l *LifecycleAPILogic) UploadProjectMaterialStandaloneDraft(
	category string,
	header *multipart.FileHeader,
	hints ...string,
) (*types.UploadProjectMaterialResponse, error) {
	return l.uploadProjectMaterialStandaloneWithStatus("DRAFT", true, false, category, header, hints...)
}

func (l *LifecycleAPILogic) uploadProjectMaterialStandaloneWithStatus(
	status string,
	useObjectStorage bool,
	keepPublicURL bool,
	category string,
	header *multipart.FileHeader,
	hints ...string,
) (*types.UploadProjectMaterialResponse, error) {
	if l == nil || l.svcCtx == nil {
		return nil, fmt.Errorf("service context not configured")
	}
	if header == nil {
		return nil, ErrProjectMaterialFileRequired
	}
	if l.svcCtx.StorageClient == nil {
		return nil, ErrProjectMaterialStorageNotConfigured
	}
	if l.svcCtx.StorageObjectsModel == nil {
		return nil, ErrProjectMaterialStorageNotConfigured
	}
	projectID := ""
	if len(hints) > 0 {
		projectID = strings.TrimSpace(hints[0])
	}
	entityType := ""
	if len(hints) > 1 {
		entityType = strings.TrimSpace(hints[1])
	}
	entityID := ""
	if len(hints) > 2 {
		entityID = strings.TrimSpace(hints[2])
	}
	if projectID != "" {
		if err := l.requireProjectSpaceAccess(l.ctx, projectID); err != nil {
			switch {
			case errors.Is(err, ErrKBNotFound):
				return nil, ErrProjectMaterialNotFound
			case errors.Is(err, ErrKBPermissionAccessDenied):
				return nil, ErrProjectMaterialAccessDenied
			default:
				return nil, err
			}
		}
	}

	// 1) 体积检查（与项目版同限 50MB）
	if header.Size > maxProjectMaterialBytes {
		return nil, ErrProjectMaterialFileTooLarge
	}

	// 2) 读 body
	file, err := header.Open()
	if err != nil {
		return nil, fmt.Errorf("open uploaded file: %w", err)
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, maxProjectMaterialBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read uploaded file: %w", err)
	}
	if int64(len(body)) > maxProjectMaterialBytes {
		return nil, ErrProjectMaterialFileTooLarge
	}

	// 3) 文件名清洗
	fileName := path.Base(strings.TrimSpace(header.Filename))
	if fileName == "." || fileName == "/" || fileName == "" {
		fileName = "material.bin"
	}
	contentType := resolveMaterialContentType(header.Header.Get("Content-Type"), fileName)
	useImageBed := !useObjectStorage && l.svcCtx.ImageBed != nil
	enforceImageBedMimePolicy := useImageBed || strings.TrimSpace(category) == stakeholderDocumentEntityType
	if enforceImageBedMimePolicy && l.svcCtx.ImageBed != nil && !l.svcCtx.ImageBed.MimeAllowed(contentType) {
		return nil, ErrProjectMaterialMimeNotAllowed
	}
	if err := validateMaterialMimeConsistency(contentType, body); err != nil {
		return nil, err
	}
	// CSV 公式注入中和（2026-09 安全扫描，低危）。放在 MIME 一致性校验**之后**：
	// 校验要看用户上传的原始字节，中和要改字节，顺序反了就会拿改过的内容去判 MIME。
	// 只做 requirement-attachment——它是会被别人当评审材料下载打开的那类，风险面明确；
	// 其余类别改内容的代价大于收益。详见 csv_formula_neutralize.go 的沿革注释。
	formulaNeutralized := false
	if isRequirementAttachmentMaterialCategory(category) && isCSVMaterialContentType(contentType) {
		body, formulaNeutralized = neutralizeCSVFormulaInjection(body)
	}
	uniqueFileName := buildUniqueMaterialFileName(fileName)

	// 4) 构造 object key（无 projectId，走 shared 段）
	envSegment := config.NormalizeUploadEnvSegment(l.svcCtx.Conf().Mode)
	if l.svcCtx.Conf().ObjectStorage.UploadEnv != "" {
		envSegment = strings.ToLower(strings.TrimSpace(l.svcCtx.Conf().ObjectStorage.UploadEnv))
	}
	objectKey := storage.ProjectMaterialStandaloneObjectKey(envSegment, uniqueFileName)

	objectInfo, err := l.putStandaloneProjectMaterial(useImageBed, storage.PutObjectInput{
		Key:                objectKey,
		ContentType:        contentType,
		ContentDisposition: materialContentDisposition(category, contentType, fileName),
		Body:               body,
	})
	if err != nil {
		if errors.Is(err, storage.ErrImageBedTooLarge) {
			return nil, ErrProjectMaterialImageBedTooLarge
		}
		return nil, fmt.Errorf("put object: %w", err)
	}

	// 6) 写 storage_objects 元数据（category 仍写 "rich-text" 兜底）
	actor := strings.TrimSpace(l.resolveActorUserID(""))
	storageObjectID := uuid.NewString()
	now := time.Now().UTC()
	extra := map[string]any{
		"category":   firstNonEmpty(strings.TrimSpace(category), "rich-text"),
		"env":        envSegment,
		"standalone": true, // 标识这是通用上传入口产生的物料，便于后续审计/清理。
		"fileName":   fileName,
	}
	if projectID != "" {
		extra["projectId"] = projectID
	}
	if entityType != "" {
		extra["entityType"] = entityType
	}
	if entityID != "" {
		extra["entityId"] = entityID
	}
	if actor != "" {
		extra["uploaderUserId"] = actor
	}
	var publicURL string
	if useObjectStorage {
		publicURL, err = l.buildObjectStoragePublicURLForUploader(objectInfo.Key)
	} else {
		publicURL, err = l.buildProjectMaterialPublicURLForUploader(useImageBed, objectInfo.Key)
	}
	if keepPublicURL && err == nil {
		extra["publicUrl"] = publicURL
	}
	extraJSON, _ := json.Marshal(extra)
	storageObject := &model.StorageObject{
		Id:          storageObjectID,
		Provider:    firstNonEmpty(objectInfo.Provider, "s3"),
		Bucket:      objectInfo.Bucket,
		ObjectKey:   objectInfo.Key,
		ContentType: sql.NullString{String: objectInfo.ContentType, Valid: objectInfo.ContentType != ""},
		SizeBytes:   sql.NullInt64{Int64: objectInfo.SizeBytes, Valid: objectInfo.SizeBytes > 0},
		Checksum:    sql.NullString{String: objectInfo.Checksum, Valid: objectInfo.Checksum != ""},
		Status:      status,
		CreatedAt:   now,
		UpdatedAt:   now,
		CreatedBy:   sql.NullString{String: actor, Valid: actor != ""},
		UpdatedBy:   sql.NullString{String: actor, Valid: actor != ""},
		Extra:       string(extraJSON),
	}
	if err := l.svcCtx.StorageObjectsModel.Insert(l.ctx, storageObject); err != nil {
		if deleter, ok := l.svcCtx.StorageClient.(projectMaterialStorageDeleter); ok {
			if deleteErr := deleter.Delete(l.ctx, objectInfo.Key); deleteErr != nil {
				logx.WithContext(l.ctx).Errorf("[project_material_upload_standalone] delete untracked object failed: key=%s err=%v", objectInfo.Key, deleteErr)
			}
		}
		return nil, fmt.Errorf("persist storage object: %w", err)
	}

	if err != nil {
		return nil, err
	}

	resp := &types.UploadProjectMaterialResponse{
		URL:                publicURL,
		ObjectKey:          objectInfo.Key,
		Bucket:             objectInfo.Bucket,
		FileName:           fileName,
		ContentType:        objectInfo.ContentType,
		SizeBytes:          objectInfo.SizeBytes,
		Checksum:           objectInfo.Checksum,
		StorageObjectID:    storageObjectID,
		FormulaNeutralized: formulaNeutralized,
		ProjectID:          projectID,
		EntityType:         entityType,
		EntityID:           entityID,
	}

	publishProjectMaterialWebhookEventAsync(l.ctx, l.svcCtx, *resp, firstNonEmpty(strings.TrimSpace(category), "rich-text"), actor)
	return resp, nil
}

func (l *LifecycleAPILogic) putStandaloneProjectMaterial(useImageBed bool, input storage.PutObjectInput) (storage.ObjectInfo, error) {
	if useImageBed {
		return l.svcCtx.ImageBed.PutObject(l.ctx, input)
	}
	if l.svcCtx.StorageClient == nil {
		return storage.ObjectInfo{}, ErrProjectMaterialStorageNotConfigured
	}
	return l.svcCtx.StorageClient.Put(l.ctx, input)
}

// extMimeMap maps common file extensions to their canonical MIME types.
// Used as fallback when the client sends application/octet-stream or an
// empty Content-Type (browsers and OS file pickers sometimes do this for
// Office documents and ZIP-based formats).
var extMimeMap = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".gif":  "image/gif",
	".webp": "image/webp",
	".bmp":  "image/bmp",
	".tiff": "image/tiff",
	".tif":  "image/tiff",
	".svg":  "image/svg+xml",
	".pdf":  "application/pdf",
	".txt":  "text/plain",
	".md":   "text/markdown",
	".csv":  "text/csv",
	".doc":  "application/msword",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xls":  "application/vnd.ms-excel",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".ppt":  "application/vnd.ms-powerpoint",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".mp4":  "video/mp4",
	".webm": "video/webm",
	".mov":  "video/quicktime",
	".avi":  "video/x-msvideo",
	".mkv":  "video/x-matroska",
	".zip":  "application/zip",
	".rar":  "application/vnd.rar",
	".7z":   "application/x-7z-compressed",
}

// archiveMimeAliases 把浏览器对压缩包上报的各种变体归一到 extMimeMap 里的规范值，
// 这样 ImageBed 白名单只需配置规范值（Chrome 对 .rar 上报 application/x-rar，
// Firefox / Windows 常见 application/x-rar-compressed、application/x-zip-compressed）。
var archiveMimeAliases = map[string]string{
	"application/x-rar":            "application/vnd.rar",
	"application/x-rar-compressed": "application/vnd.rar",
	"application/x-zip-compressed": "application/zip",
	"application/x-7z":             "application/x-7z-compressed",
}

// resolveMaterialContentType returns the best-effort MIME type for an upload.
// If the declared type is absent or the generic "application/octet-stream",
// it falls back to the extension-based lookup so Office documents are not
// wrongly rejected by the image-bed MIME policy.
func resolveMaterialContentType(declared, fileName string) string {
	ct := strings.ToLower(strings.TrimSpace(declared))
	if idx := strings.Index(ct, ";"); idx > 0 {
		ct = strings.TrimSpace(ct[:idx])
	}
	if canonical, ok := archiveMimeAliases[ct]; ok {
		return canonical
	}
	if ct != "" && ct != "application/octet-stream" {
		return ct
	}
	ext := strings.ToLower(path.Ext(strings.TrimSpace(fileName)))
	if mapped, ok := extMimeMap[ext]; ok {
		return mapped
	}
	return "application/octet-stream"
}

// magicMimeCategory returns a coarse category string derived purely from the
// file's magic bytes via http.DetectContentType. Used to cross-check a
// client-declared MIME type and reject files whose actual bytes do not match
// the declared category (e.g. a PHP script uploaded as "image/jpeg").
//
// Categories: "image", "text", "pdf", "zip", "video", "audio", "binary".
// Office documents (.docx/.xlsx/.pptx) are ZIP-based, so they always map to
// "zip" here — callers must allow "zip" when the declared MIME is an Office
// type.
func magicMimeCategory(body []byte) string {
	detected := http.DetectContentType(body)
	switch {
	case strings.HasPrefix(detected, "image/"):
		return "image"
	case strings.HasPrefix(detected, "text/"):
		return "text"
	case strings.HasPrefix(detected, "video/"):
		return "video"
	case strings.HasPrefix(detected, "audio/"):
		return "audio"
	case detected == "application/pdf":
		return "pdf"
	case detected == "application/zip" ||
		detected == "application/x-zip-compressed":
		return "zip"
	default:
		return "binary"
	}
}

// declaredMimeCategory maps a resolved MIME type to the same coarse category
// strings used by magicMimeCategory so the two can be compared.
func declaredMimeCategory(mime string) string {
	switch {
	case mime == "image/svg+xml":
		return "svg"
	case strings.HasPrefix(mime, "image/"):
		return "image"
	case strings.HasPrefix(mime, "video/"):
		return "video"
	case mime == "application/pdf":
		return "pdf"
	case mime == "text/plain", mime == "text/markdown", mime == "text/csv":
		return "text"
	// Plain ZIP archives and Office formats (ZIP internally).
	case mime == "application/zip",
		mime == "application/x-zip-compressed",
		mime == "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		mime == "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		mime == "application/vnd.openxmlformats-officedocument.presentationml.presentation":
		return "zip"
	// Legacy binary Office formats have their own magic bytes (OLE2);
	// RAR/7z are not recognised by http.DetectContentType so they are "binary" on both sides.
	case mime == "application/msword",
		mime == "application/vnd.ms-excel",
		mime == "application/vnd.ms-powerpoint":
		return "binary"
	default:
		return "binary"
	}
}

func looksLikeSVG(body []byte) bool {
	text := strings.TrimSpace(strings.TrimPrefix(string(body), "\ufeff"))
	if strings.HasPrefix(text, "<?xml") {
		end := strings.Index(text, "?>")
		if end < 0 {
			return false
		}
		text = strings.TrimSpace(text[end+2:])
	}
	if len(text) >= len("<!DOCTYPE") && strings.EqualFold(text[:len("<!DOCTYPE")], "<!DOCTYPE") {
		end := strings.Index(text, ">")
		if end < 0 {
			return false
		}
		text = strings.TrimSpace(text[end+1:])
	}
	return strings.HasPrefix(text, "<svg")
}

// validateMaterialMimeConsistency checks that the file's actual bytes are
// consistent with the declared MIME type. It prevents MIME-spoofing attacks
// where a client sends Content-Type: image/jpeg but uploads a script.
//
// The check is intentionally coarse (category-level, not exact-MIME-level)
// because http.DetectContentType has limited coverage and old Office formats
// are detected as "binary" / "application/octet-stream".
func validateMaterialMimeConsistency(declared string, body []byte) error {
	dc := declaredMimeCategory(declared)
	mc := magicMimeCategory(body)
	// Categories must match. Exception: legacy Office binary formats are
	// reported as "binary" by both sides, so they always pass.
	if dc == mc {
		return nil
	}
	// Binary declared + binary detected = old Office format, allow.
	if dc == "binary" && mc == "binary" {
		return nil
	}
	// text/* files may be detected as "text" or "binary" (http.DetectContentType
	// is conservative); allow both.
	if dc == "text" && (mc == "text" || mc == "binary") {
		return nil
	}
	// video/* files may be detected as "video" or "binary"/"application/octet-stream"
	// (http.DetectContentType only inspects the first 512 bytes, which may not
	// contain enough magic bytes for mp4/mkv); allow both.
	if dc == "video" && (mc == "video" || mc == "binary") {
		return nil
	}
	// SVG is XML text, so net/http reports it as text/plain. Allow it only
	// when the declared MIME is SVG and the body starts with an SVG root.
	if dc == "svg" && mc == "text" && looksLikeSVG(body) {
		return nil
	}
	return ErrProjectMaterialMimeNotAllowed
}

// buildUniqueMaterialFileName 形如 originalName_20260608_153045_microsec
// 时间戳用 UTC，保证多实例一致；微秒段防止同秒重复。
func buildUniqueMaterialFileName(original string) string {
	now := time.Now().UTC()
	ext := path.Ext(original)
	base := strings.TrimSuffix(original, ext)
	return fmt.Sprintf("%s_%s_%06d%s",
		sanitizeMaterialBaseName(base),
		now.Format("20060102_150405"),
		now.Nanosecond()/1000,
		ext,
	)
}

// sanitizeMaterialBaseName 把非字母数字 / 中划线 / 下划线 / 点 替换为下划线，
// 并把开头 / 结尾的下划线与点收掉；空串兜底为 "material"。
func sanitizeMaterialBaseName(base string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		return "material"
	}
	mapping := func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z',
			r >= 'A' && r <= 'Z',
			r >= '0' && r <= '9',
			r == '-', r == '_', r == '.':
			return r
		}
		return '_'
	}
	out := strings.Map(mapping, base)
	out = strings.Trim(out, "_.")
	if out == "" {
		return "material"
	}
	return out
}

func (l *LifecycleAPILogic) buildProjectMaterialPublicURLForUploader(useImageBed bool, objectKey string) (string, error) {
	if l == nil || l.svcCtx == nil {
		return "", ErrProjectMaterialPublicURLNotConfigured
	}
	if useImageBed {
		return buildProjectMaterialPublicURL(
			l.svcCtx.ConfPtr().ImageBedPublicURLTemplate(),
			l.svcCtx.ConfPtr().ImageBedBucket(),
			l.svcCtx.ConfPtr().ImageBedRegion(),
			objectKey,
		)
	}
	return buildProjectMaterialPublicURL(
		firstNonEmpty(l.svcCtx.Conf().ObjectStorage.S3BaseUrl, l.svcCtx.Conf().ObjectStorage.BaseURL),
		l.svcCtx.Conf().ObjectStorage.Bucket,
		l.svcCtx.Conf().ObjectStorage.Region,
		objectKey,
	)
}

func (l *LifecycleAPILogic) buildObjectStoragePublicURLForUploader(objectKey string) (string, error) {
	if l == nil || l.svcCtx == nil {
		return "", ErrProjectMaterialPublicURLNotConfigured
	}
	return buildObjectStoragePublicURL(l.svcCtx.Conf().ObjectStorage, objectKey)
}

func buildObjectStoragePublicURL(cfg config.ObjectStorageConf, objectKey string) (string, error) {
	baseURL := firstNonEmpty(cfg.S3BaseUrl, cfg.BaseURL)
	if strings.EqualFold(strings.TrimSpace(cfg.Provider), "cos") && !strings.Contains(baseURL, "://") {
		return buildCOSPublicURL(cfg.Endpoint, cfg.Bucket, cfg.Region, objectKey)
	}
	return buildProjectMaterialPublicURL(baseURL, cfg.Bucket, cfg.Region, objectKey)
}

func buildCOSPublicURL(endpoint, bucket, region, objectKey string) (string, error) {
	key := strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	bucket = strings.TrimSpace(bucket)
	if key == "" || bucket == "" {
		return "", ErrProjectMaterialPublicURLNotConfigured
	}
	if parsed, err := url.Parse(strings.TrimSpace(endpoint)); err == nil && parsed.Scheme != "" && parsed.Host != "" {
		return parsed.Scheme + "://" + bucket + "." + parsed.Host + "/" + key, nil
	}
	if region = strings.TrimSpace(region); region == "" {
		return "", ErrProjectMaterialPublicURLNotConfigured
	}
	return "https://" + bucket + ".cos." + region + ".myqcloud.com/" + key, nil
}

// buildProjectMaterialPublicURL 用 BaseURL 拼出可直接在浏览器打开的公网 URL。
//
// 解析顺序（与命名一致：baseURL 显式 > 自动拼 > 报错）：
//  1. baseURL 非空：直接 `baseURL + "/" + key`（运维显式设的，CDN / 自定义域名都走这里）
//  2. baseURL 为空 + bucket + region 非空：自动 `https://<bucket>.s3.<region>.amazonaws.com/<key>`
//     兼容 S3BaseUrl 漏配 / 配错成 bucket 名的环境（用户原上报「url 是
//     gate-codrive/gate-codrive/...」就是 baseURL 被误填成 bucket 名的情况）
//  3. 都不满足：返回 ErrProjectMaterialPublicURLNotConfigured
//
// 尾斜杠会被收掉再拼 key。
func buildProjectMaterialPublicURL(baseURL, bucket, region, objectKey string) (string, error) {
	key := strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if key == "" {
		return "", fmt.Errorf("object key is required")
	}
	base := strings.TrimSpace(baseURL)
	if base != "" {
		base = strings.TrimRight(base, "/")
		// 如果运维配的 baseURL 已经包含协议头（含 "://"），直接拼；
		// 否则视为 bucket 名误填，强制升级为虚拟托管风格 URL。
		if strings.Contains(base, "://") {
			// Template form: baseURL contains "{key}" placeholder (e.g. CDN
			// templates like "https://cdn.example.com/{key}"). Replace in-place
			// and return; do NOT append key again.
			if strings.Contains(base, "{key}") {
				return strings.ReplaceAll(base, "{key}", key), nil
			}
			return base + "/" + key, nil
		}
		base = strings.TrimRight(base, "/")
		if bucket == "" {
			// 没有 bucket 兜底时保留原 baseURL（避免破坏既有配 bucket 名的脚本）。
			return base + "/" + key, nil
		}
		logx.Errorf(
			"[project_material_url] baseURL %q looks like a bare bucket name; auto-rewriting as virtual-hosted URL",
			base,
		)
	}

	// 自动拼：https://<bucket>.s3.<region>.amazonaws.com/<key>
	if bucket == "" {
		return "", ErrProjectMaterialPublicURLNotConfigured
	}
	if region == "" {
		region = "us-east-1"
	}
	return fmt.Sprintf("https://%s.s3.%s.amazonaws.com/%s", bucket, region, key), nil
}

// Project documents download directly and use the authenticated endpoint for preview.
// Requirement text attachments also force download.
func materialContentDisposition(category, contentType, fileName string) string {
	if strings.TrimSpace(category) == stakeholderDocumentEntityType {
		return tool.BuildAttachmentContentDisposition(fileName, "attachment")
	}
	if !isRequirementAttachmentMaterialCategory(category) {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0])) {
	case "text/csv", "text/plain", "text/markdown":
		return tool.BuildAttachmentContentDisposition(fileName, "attachment")
	}
	return ""
}
