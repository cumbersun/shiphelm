package types

// Agent 图片上传（REQ-5209 / 2.5）。
//
// 解决的是"MCP 建 Bug 时图片进不了描述正文"——此前三条路径没有一条走得通：
//   - 前端物料上传是 multipart + 浏览器会话，MCP 客户端复用不了；
//   - codrive.artifact.upload.* 明确拒绝 Bug 工作项，且中间那步 PUT 要模型自己发 HTTP
//     （Abee 沙箱没有外网出口做不到），产出的也是 Artifact 附件而不是可内嵌的图床 URL；
//   - Lark 附件只下载到内存直传 limen 沙箱，全程不落我方存储、不产生任何 URL。
//
// 本请求给出第四条：内容直接内联 base64，服务端落图床，返回长期公网 URL 供
// <img src> 使用。与 activity.save 的内联附件是同一套解码/落盘代码，区别只在
// 目标桶——动态区附件走私有 ObjectStorage（DRAFT，签名下载），这里要的是能长期
// 内嵌进富文本的公网地址，所以走图床（ACTIVE）。

// AgentImageUploadRequest 是 POST /api/agent/images:upload 的请求体。
//
// **扁平结构，不套 {arguments, mcp_context}**——与同属"写 scope 但不产生用户可见对象"的
// artifact-uploads:prepare 保持一致（见 AgentArtifactUploadPrepareRequest 与其 handler 注释）。
// 那一类工具在 agent-mcp 侧走的是 agentApi.request 直发，而不是 AgentWriteExecutor 的
// mcp_context 写封装；套了反而会被 decodeAgentMCPJSON 的 DisallowUnknownFields 拒掉。
//
// 2026-09-24 实测教训：首版按写工具的习惯套了 {arguments, mcp_context}，后端与 agent-mcp
// 两侧各自独立定义、各自单测全绿，直到 test 上端到端真调一次才报
// `invalid json body: json: unknown field "file_name"`。跨服务的形状只有真调才能验。
//
// **没有 source_url**：让服务端去拉任意 URL 等于开一个 SSRF 面，要挡住它需要一整套
// 出站域名白名单，而 base64 已经覆盖了两类调用方——通用 MCP 客户端读本地文件天然
// 拿得到字节；Abee 侧的 Lark 附件在 downloadAttachments 之后本来就在我方内存里。
// 需要 source_url 时单独评估，不在本次顺带塞进来。
type AgentImageUploadRequest struct {
	// FileName 带扩展名，例如 screenshot.png。用于推断 MIME 与生成对象名。
	FileName string `json:"file_name"`
	// ContentBase64 是图片内容的 base64（编码前不超过 AgentImageUploadMaxBytes）。
	ContentBase64 string `json:"content_base64"`
	// ContentType 可选；省略时按文件名推断。
	ContentType string `json:"content_type,omitempty"`
}

// AgentImageUploadResult 提供正文嵌图 URL 与登记 Bug 附件所需的上传 ID。
type AgentImageUploadResult struct {
	URL         string `json:"url"`
	FileName    string `json:"file_name"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
	UploadID    string `json:"upload_id,omitempty"`
}
