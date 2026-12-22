import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { trimmedText } from './input-schema';
import { imageUploadResult, toBackendReadToolResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';

// 字段命名刻意避开 description：limen 自家十几个工具的 description 参数都在强调
// "一句话过渡文案、必须首参"，同名字段会被模型按那个语义填。这里一律用具体名词。
// ⚠️ 不要在这里给 content_base64 加 zod 的长度上限校验（2026-09-24 试过又撤回）。
// （连注释里都不能出现那个方法名的字面量——authorization-boundary 守卫是纯文本匹配，
//   不剥注释，写出来就会把自己判红。）
//
// 图片上限以 backend AgentImageUploadMaxBytes 为准，不在工具层复制值域校验。
// 2026-09-28 本地 HTTP 已复现：正文超过 Fastify 上限时产生的 413 曾被异常过滤器
// 误改成空 202；过滤器现保留明确错误。线上更大请求的 502 尚不能归因于同一问题。
const imageUploadInput = {
    file_name: trimmedText().describe(
        'File name including its extension, for example "screenshot.png". '
        + 'Any directory part is stripped by the server; only the base name is kept.',
    ),
    content_base64: trimmedText().describe(
        'The image bytes, base64-encoded. The decoded image must be at most 512 KiB. '
        + 'Base64 inflates the request by a third; oversized requests are rejected. '
        + 'Upload original local Bug screenshots with codrive.artifact.upload.prepare. '
        + 'Reuse the authorized platform_url supplied by the server when available.',
    ),
    content_type: trimmedText().optional().describe(
        'MIME type such as "image/png". Optional — inferred from the file name when omitted. '
        + 'Only image/* is accepted, and the server checks the actual bytes, not this value.',
    ),
};

const imageUploadSchema = z.object(imageUploadInput).strict();

// ⚠️ 与 sanitize-description-html 的闭环依赖（REQ-5209）：
// 本工具返回的是图床域名下的 URL，而 save-bug / save-requirement 在提交前会按
// TRUSTED_MATERIAL_IMAGE_HOSTS 白名单剥掉不可信的 <img>。两者**必须配同一个域名**，
// 否则会出现最荒唐的一种失败：模型老老实实用了我们自己发的 URL，却被我们自己剥掉，
// 表现为"图传成功了但 Bug 里没有图"，且全程不报错。
// 这一项配在 Nimbus 的环境变量里（agent-mcp 只读 env 不读 Nacos），值取本环境
// ImageBed.PublicURLTemplate 对应的 host。漏配时 SaveBugTool 会在首次剥图前告警一次。
@Injectable()
export class ImageUploadTool implements McpTool {
    readonly name = 'codrive.image.upload';
    // 这段 describe 要自己讲清"为什么存在"：模型此前拿不到任何可内嵌的图片地址，
    // 只能要么不放图、要么编一个 URL 出来（编出来的会被 sanitize 剥掉，渲染成裂图）。
    readonly description = 'Upload an inline base64 image, at most 512 KiB after decoding. '
        + 'For local Bug screenshots, use codrive.artifact.upload.prepare to send the original file at any supported size. '
        + 'Choose how to use the inline upload response:\n'
        + '• Bug Attachments list: for an inline JPEG or PNG, pass its returned upload_id in '
        + 'codrive.bug.save attachment_upload_ids. For an existing Bug, also pass its Bug ID. '
        + 'The attachment exists after bug.save succeeds.\n'
        + '• Bug or requirement description: use the returned url in <img src="{url}"> in bug_info or '
        + 'requirement_info near the relevant text. Reuse the platform_url from an <attachments> block '
        + 'when one is available. Use actual platform URLs because untrusted hosts are stripped.\n'
        + 'This tool prepares the image. The subsequent save applies the change and handles confirmation.';
    readonly inputSchema = imageUploadInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = imageUploadSchema.parse(args);
            const result = await this.agentApi.request('POST', '/api/agent/images:upload', input);
            return toBackendReadToolResult(imageUploadResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, imageUploadSchema));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
