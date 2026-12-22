package storage

import (
	"path"
	"strings"
)

func SkillVersionObjectKey(spaceID, skillID string, versionNo int64, objectID, filename string) string {
	return path.Join(
		"space", cleanSegment(spaceID),
		"skills", cleanSegment(skillID),
		"versions", versionSegment(versionNo, objectID),
		cleanFilename(filename),
	)
}

func SkillVersionKeyObjectKey(spaceID, skillKey string, versionNo int64, filename string) string {
	return path.Join(
		"space", cleanSegment(spaceID),
		"skills", cleanSegment(skillKey),
		"versions", "v"+formatInt(normalizeVersionNo(versionNo)),
		cleanFilename(filename),
	)
}

func SkillUploadRawObjectKey(spaceID, uploadID, filename string) string {
	return path.Join(
		"space", cleanSegment(spaceID),
		"skills", "uploads", cleanSegment(uploadID),
		"raw", cleanFilename(filename),
	)
}

func SkillUploadDirectoryObjectKey(spaceID, rootDir, relativePath string) string {
	rootDir = cleanSegment(rootDir)
	relativePath = trimRepeatedRootDir(rootDir, relativePath)
	return path.Join(
		"space", cleanSegment(spaceID),
		"skills", rootDir,
		cleanRelativePath(relativePath),
	)
}

func SkillPackageObjectKey(spaceID, skillKey string) string {
	return path.Join(
		"space", cleanSegment(spaceID),
		"skills", cleanSegment(skillKey)+".zip",
	)
}

func trimRepeatedRootDir(rootDir, relativePath string) string {
	rootDir = strings.TrimSpace(rootDir)
	relativePath = strings.Trim(strings.ReplaceAll(strings.TrimSpace(relativePath), "\\", "/"), "/")
	if rootDir == "" || relativePath == "" {
		return relativePath
	}
	parts := strings.Split(relativePath, "/")
	if len(parts) > 1 && cleanSegment(parts[0]) == rootDir {
		return strings.Join(parts[1:], "/")
	}
	return relativePath
}

func DocumentVersionObjectKey(spaceID, requirementID, documentID string, versionNo int64, objectID, filename string) string {
	return path.Join(
		"space", cleanSegment(spaceID),
		"requirements", cleanSegment(requirementID),
		"documents", cleanSegment(documentID),
		"versions", versionSegment(versionNo, objectID),
		cleanFilename(filename),
	)
}

// CaseSetMarkdownObjectKey md 真源集合的版本正文镜像（技术方案 §21.2，照需求文档版本目录）：
// space/{space}/case-sets/{set}/markdown/v{n}-{objectID}/{filename}
func CaseSetMarkdownObjectKey(spaceID, setID string, versionNo int64, objectID, filename string) string {
	return path.Join(
		"space", cleanSegment(spaceID),
		"case-sets", cleanSegment(setID),
		"markdown", versionSegment(versionNo, objectID),
		cleanFilename(filename),
	)
}

func TaskArtifactObjectKey(spaceID, requirementID, nodeID, taskID, filename string) string {
	return path.Join(
		"artifacts",
		cleanSegment(spaceID),
		cleanSegment(requirementID),
		cleanSegment(nodeID),
		cleanSegment(taskID),
		cleanFilename(filename),
	)
}

func MissionArtifactObjectKey(spaceID, missionID, filename string) string {
	// 人工 mission 文档对象路径，与 Agent/task 路径隔离。
	return path.Join(
		"artifacts",
		cleanSegment(spaceID),
		"missions",
		cleanSegment(missionID),
		cleanFilename(filename),
	)
}

// AgentArtifactUploadObjectKey 是 Agent 直传的对象 Key 模板：
// artifacts/{space}/{requirement}/{node}/uploads/{upload_id}/{filename}
//
// 必须含 upload_id：storage_objects 有 (bucket, object_key) 唯一约束且 Insert 走
// on conflict do update，Key 不带 upload_id 时同路径同名文件重传会顶掉别人那条 DRAFT。
// 与 TaskArtifactObjectKey 分开而不是复用，是因为后者按 taskID 分段，直传阶段还没有 task。
func AgentArtifactUploadObjectKey(spaceID, requirementID, nodeID, uploadID, filename string) string {
	return path.Join(
		"artifacts",
		cleanSegment(spaceID),
		cleanSegment(requirementID),
		cleanSegment(nodeID),
		"uploads",
		cleanSegment(uploadID),
		cleanFilename(filename),
	)
}

// ProjectMaterialObjectKey 富文本编辑器物料上传 key 模板：artifact/{env}/{projectID}/{filename}。
// env、projectID 走 cleanSegment 防注入；filename 走 cleanFilename 防止路径穿越。
func ProjectMaterialObjectKey(env, projectID, filename string) string {
	return path.Join(
		"artifact",
		cleanSegment(env),
		cleanSegment(projectID),
		cleanFilename(filename),
	)
}

// ProjectMaterialStandaloneObjectKey 通用物料上传 key 模板（无 projectId 归属）：
// artifact/{env}/shared/{filename}。shared 是固定段，标识"未挂在具体项目下"。
// 2026-06-09 改造：富文本物料上传不再强绑 projectId。
func ProjectMaterialStandaloneObjectKey(env, filename string) string {
	return path.Join(
		"artifact",
		cleanSegment(env),
		"shared",
		cleanFilename(filename),
	)
}

func versionSegment(versionNo int64, objectID string) string {
	return strings.Join([]string{"v" + formatInt(normalizeVersionNo(versionNo)), cleanSegment(objectID)}, "-")
}

func normalizeVersionNo(versionNo int64) int64 {
	if versionNo < 1 {
		return 1
	}
	return versionNo
}

func cleanSegment(value string) string {
	value = strings.TrimSpace(value)
	value = strings.ReplaceAll(value, "\\", "/")
	value = path.Clean("/" + value)
	value = strings.TrimPrefix(value, "/")
	value = strings.Trim(value, "/")
	if value == "." || value == "" {
		return "unknown"
	}
	return strings.ReplaceAll(value, "/", "_")
}

func cleanFilename(value string) string {
	value = strings.TrimSpace(value)
	value = strings.ReplaceAll(value, "\\", "/")
	base := path.Base(value)
	if base == "." || base == "/" || base == "" {
		return "file"
	}
	return base
}

func cleanRelativePath(value string) string {
	value = strings.TrimSpace(value)
	value = strings.ReplaceAll(value, "\\", "/")
	value = strings.Trim(path.Clean("/"+value), "/")
	if value == "." || value == "" {
		return "file"
	}
	parts := strings.Split(value, "/")
	for i, part := range parts {
		parts[i] = cleanSegment(part)
	}
	return path.Join(parts...)
}

func formatInt(value int64) string {
	if value == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for value > 0 {
		i--
		digits[i] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[i:])
}
