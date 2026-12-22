import { artifactTarget, artifactTargetCollection } from './artifact-target';
import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { trimmedText, workItemRef } from './input-schema';
import { artifactUploadPrepareResult, toBackendReadToolResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';

// 字段命名刻意避开 description：limen 自家十几个工具的 description 参数都在强调
// "一句话过渡文案、必须首参"，同名字段会被模型按那个语义填（2026-09-08 已因此把四个
// save 工具的描述正文改名为 *_info）。这里的入参一律用具体名词。
const artifactUploadPrepareInput = {
    target: artifactTarget.optional().describe(
        'Choose the object that owns the file. For the paperclip under a Bug description, use type=bug '
        + 'and its BUG number or stable ID with a local .jpg, .jpeg or .png file. '
        + 'A Bug document such as .md or .html also uses type=bug. The response identifies the destination. '
        + 'Pass the returned canonical target unchanged to complete.',
    ),
    work_item_id: workItemRef.optional().describe(
        '这次上传的产物挂在哪个需求工作项下：稳定 ID 或 WI-123 编号（也接受只给数字）。'
        + '必须是需求工作项，本期不支持 Bug 工作项；不要传 REQ-/BUG-/ART- 编号。',
    ),
    file_name: trimmedText().describe(
        'Original file name including its extension, for example "screenshot.jpg" or "notes.md". '
        + 'Any directory part is stripped by the server; only the base name is kept.',
    ),
    // 这里刻意不加体积范围校验：100 MiB 上限与"必须大于 0"是业务规则，由后端唯一裁决
    // （authorization-boundary.spec.ts 守着这条边界）。两处各写一份迟早会发散——
    // 上限调整时 MCP 层的 schema 会悄悄拦下后端本可接受的请求。
    size_bytes: z.number().int().describe(
        'Exact byte size of the local file. Bug description attachments use the platform attachment limit '
        + '(up to 50 MiB). Other artifacts allow up to 100 MiB. The PUT must match the declared size.',
    ),
    content_type: trimmedText().optional().describe(
        'MIME type of the file, for example "image/jpeg" or "image/png". '
        + 'The PUT must send the Content-Type returned in upload_request.headers.',
    ),
    artifact_type: z.enum(['WORK_ITEM_INPUT', 'FINAL']).optional().describe(
        'FINAL (default) registers a deliverable of the work item; WORK_ITEM_INPUT registers input material.',
    ),
    title: trimmedText().optional().describe('Display title of the artifact; defaults to the file name.'),
    checksum_sha256: z.string().regex(/^[0-9a-f]{64}$/).optional().describe(
        'Optional lowercase hex SHA-256 of the file, used for an extra integrity check on complete.',
    ),
};

// Legacy WI and typed owner are mutually exclusive wire shapes.
const artifactUploadPrepareSchema=z.union([
 z.object({...artifactUploadPrepareInput,work_item_id:workItemRef,target:z.undefined()}).strict(),
 z.object({...artifactUploadPrepareInput,target:artifactTarget,work_item_id:z.undefined()}).strict(),
]);

@Injectable()
export class ArtifactUploadPrepareTool implements McpTool {
    readonly name = 'codrive.artifact.upload.prepare';
    readonly description = 'Prepare a local file upload. For a local Bug screenshot, use the original file at any supported size. '
        + 'Set target.type=bug, use the stable Bug ID (result.id from codrive.bug.save for a newly created Bug), '
        + 'and pass the original .jpg, .jpeg or .png filename. destination=bug_attachment uploads through Codrive and '
        + 'appears under the Bug description beside the paperclip “上传附件”. Markdown and HTML files in Bug Documents '
        + 'use destination=bug_document. A work item or mission gets an artifact and a project gets a material.\n'
        + '1. Pass the local filename, exact file size in bytes, and MIME type. Prepare one file at a time.\n'
        + '2. Use the terminal to PUT the original file bytes to upload_request.url. For curl use --upload-file '
        + 'with the local path, --url with the full returned URL, and --header for each returned header. '
        + 'Send all and only the headers returned by prepare. Keep any URL query string intact. '
        + 'Use the file directly, with no multipart, base64, JSON, or redirects. Do not forward Codrive Authorization '
        + 'or cookies to the upload URL.\n'
        + '3. After HTTP 2xx, call codrive.artifact.upload.complete with the returned upload_id and canonical target. '
        + 'Follow its confirmation and check the registration receipt. A screenshot is attached when the receipt '
        + 'contains attachment_id.\n'
        + 'Prepare a fresh request if the transfer window expires after 300 seconds. For SignatureDoesNotMatch '
        + 'on a document upload, check the original URL, header values, and byte count. On error report the HTTP '
        + 'status and response code. Keep the upload URL and header values private.';
    readonly inputSchema = artifactUploadPrepareInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = artifactUploadPrepareSchema.parse(args);
            const { work_item_id: workItemId, target, ...body } = input;
            const owner = target ?? { type: 'work_item' as const, id: workItemId! };
            // prepare 只建 DRAFT、不产生用户可见 Artifact，所以不走 AgentWriteExecutor
            // （不发确认卡、不生成 action_id、不写业务动作审计），但仍属于 write scope。
            const result = await this.agentApi.request(
                'POST',
                `/api/agent/${artifactTargetCollection(owner.type)}/${encodeURIComponent(owner.id)}/artifact-uploads:prepare`,
                body,
            );
            return toBackendReadToolResult(artifactUploadPrepareResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, artifactUploadPrepareSchema));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
