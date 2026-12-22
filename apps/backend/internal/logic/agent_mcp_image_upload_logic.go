package logic

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/types"
)

// AgentImageUploadMaxBytes is the decoded limit for the base64 MCP tool.
// Keep 512 KiB within the MCP transport body limit after base64 expansion.
// 2026-09-28: local HTTP reproduction proved the former empty 202 was a
// Fastify body-parser 413 misclassified as a notification. Larger online 502s
// still need deployment verification; they do not establish an exact gateway limit.
// Abee uploads raw bytes through the server bridge and uses material limits.
const AgentImageUploadMaxBytes = 512 << 10

// agentImageUploadCategory 让这批对象在 storage_objects.extra.category 里可区分，
// 事后审计/清理时能把"Agent 传的内嵌图"与富文本物料、动态区附件分开。
const agentImageUploadCategory = "agent-inline-image"

// UploadImage 把内联 base64 图片落到图床，返回可直接写进 <img src> 的公网地址。
//
// 与 activity.save 的内联附件共用 agentMultipartFileHeader 完成 base64 → FileHeader，
// 但落库入口不同：那边走 UploadProjectMaterialStandaloneDraft（DRAFT + 私有
// ObjectStorage + 签名下载），这里走 UploadProjectMaterialStandalone（ACTIVE + 图床），
// 因为富文本里的 <img src> 需要长期有效的公网地址，签名地址会过期成裂图。
//
// 刻意不走 AgentWriteExecutor：本操作不产生任何用户可见对象，只是把字节换成一个 URL，
// 真正的写入发生在随后的 bug.save / requirement.save（那一步才出确认卡）。
// 每传一张图弹一次确认卡，会把"贴张截图说明问题"变成一场问答。与
// artifact.upload.prepare 的取舍一致——它同样只建 DRAFT、同样不发卡。
func (l *AgentMCPLogic) UploadImage(req *types.AgentImageUploadRequest) (*types.AgentImageUploadResult, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	arguments := *req

	fileName := strings.TrimSpace(arguments.FileName)
	if fileName == "" {
		return nil, fmt.Errorf("%w: file_name is required", ErrAgentValidation)
	}
	encoded := strings.TrimSpace(arguments.ContentBase64)
	if encoded == "" {
		return nil, fmt.Errorf("%w: content_base64 is required", ErrAgentValidation)
	}
	content, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("%w: content_base64 is not valid base64", ErrAgentValidation)
	}
	if len(content) == 0 {
		return nil, fmt.Errorf("%w: content_base64 decodes to an empty file", ErrAgentValidation)
	}
	if len(content) > AgentImageUploadMaxBytes {
		return nil, fmt.Errorf(
			"%w: 图片解码后 %d 字节，超过内联上传上限 %d 字节（约 512 KB）。"+
				"再大的图请让用户从网页端上传；Abee 附件由服务端直接上传，不要通过模型搬运 base64",
			ErrAgentValidation, len(content), AgentImageUploadMaxBytes)
	}

	// 只收图片。这个工具的产物会被直接写进富文本的 <img src>，放行非图片既没有意义，
	// 也等于开了一条绕过其他入口类型限制的通用文件上传。判定用真实字节的魔数，
	// 不信调用方给的 content_type——那是模型填的，编一个 image/png 太容易。
	contentType := resolveMaterialContentType(strings.TrimSpace(arguments.ContentType), fileName)
	if !strings.HasPrefix(strings.ToLower(contentType), "image/") {
		return nil, fmt.Errorf("%w: only image/* is accepted, got %q", ErrAgentValidation, contentType)
	}
	if err := validateMaterialMimeConsistency(contentType, content); err != nil {
		// 不直接透传 ErrProjectMaterialMimeNotAllowed：它那句文案是给网页端物料上传写的，
		// 会告诉调用方"还支持 PDF/Word/Excel/压缩包"——对一个只收图片的工具是误导，
		// 模型照着换个 PDF 再传一次，又是一轮失败。这里换成本工具口径的说法。
		return nil, fmt.Errorf(
			"%w: content_base64 的真实字节不是 %s；类型按魔数判定，不看 content_type，本工具只接受真正的图片",
			ErrAgentValidation, contentType)
	}

	header, err := agentMultipartFileHeader(fileName, contentType, content)
	if err != nil {
		return nil, err
	}
	bugScreenshot := isAgentBugScreenshotMime(fileName, contentType) && http.DetectContentType(content) == contentType
	uploaded, err := l.lifecycle.uploadProjectMaterialStandaloneWithStatus("ACTIVE", false, bugScreenshot, agentImageUploadCategory, header)
	if err != nil {
		return nil, err
	}
	result := &types.AgentImageUploadResult{
		URL:         uploaded.URL,
		FileName:    uploaded.FileName,
		ContentType: uploaded.ContentType,
		SizeBytes:   uploaded.SizeBytes,
	}
	if bugScreenshot {
		result.UploadID = uploaded.StorageObjectID
	}
	return result, nil
}
