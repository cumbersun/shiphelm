import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { artifactRef } from './input-schema';
import { entityRefMatches } from './entity-ref';
import { artifactGetResult, toBackendReadToolResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';

const artifactGetInput = {
    target: z.object({type:z.enum(['bug','project']),id:z.string()}).optional().describe('仅原生Bug document_id或项目material_id需要；必须沿用读取/上传回执的归属UUID。MIS/WI的ART无需此项。'),
    artifact_id: artifactRef.describe(
        '要读的文档：ART支持稳定ID/ART-123编号；原生Bug文档document_id或项目material_id必须同时填写target。'
        + '**不要传需求、工作项、任务、节点的 ID 或编号，也不要传文件名、未绑定归属的存储对象 ID**——'
        + '种类不符会被直接拒绝并告诉你期望的是哪一种。'
        + '稳定 ID 通常出现在 */artifacts/{artifact_id}/* 这样的路径里。',
    ),
    content_mode: z.enum(['auto', 'inline', 'download', 'metadata']).default('auto').describe(
        'Controls how FILE content is returned. auto (default): inline UTF-8 text up to 256 KiB '
        + 'and also return a temporary download URL; for larger text or binary files, return only the URL. '
        + 'inline: require UTF-8 text no larger than 256 KiB, otherwise return CONTENT_UNSUPPORTED or '
        + 'RESPONSE_TOO_LARGE. download: do not read file content and return only a temporary download URL. '
        + 'LINK artifacts return source_url without fetching the external resource, regardless of this setting.',
    ),
};

@Injectable()
export class ArtifactGetTool implements McpTool {
    readonly name = 'codrive.artifact.get';
    readonly description = 'Retrieve an existing Codrive artifact by its stable artifact ID. 原生Bug document_id/项目material_id必须同时传target，返回真实document_kind；metadata只读元数据，inline最大256KiB。'
        + 'Use this tool when another Codrive API or tool has already returned an artifact_id and you need '
        + 'the artifact metadata, readable text, or a temporary download URL. '
        + 'Do not use it to search for artifacts or upload files. FILE artifacts may return inline UTF-8 text '
        + 'and/or a signed download URL; LINK artifacts return source_url without fetching the external resource.';
    readonly inputSchema = artifactGetInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = z.object(artifactGetInput).strict().parse(args);
            const result = await this.agentApi.request(
                'GET',
                input.target ? `/api/agent/${input.target.type==='bug'?'bugs':'projects'}/${encodeURIComponent(input.target.id)}/${input.target.type==='bug'?'documents':'materials'}/${encodeURIComponent(input.artifact_id)}?content_mode=${input.content_mode}` : `/api/agent/artifacts/${encodeURIComponent(input.artifact_id)}?content_mode=${input.content_mode}`,
            );
            return toBackendReadToolResult(
                artifactGetResult,
                result,
                this.name,
                // 请求可能给的是 ART-123，返回的是 uuid：两条写法任一对上即命中（REQ-3774 A）。
                (value) => {const result=value as Record<string,unknown>;return input.target ? entityRefMatches(input.artifact_id,result.document_id??result.material_id,undefined) && (result.target as Record<string,unknown>)?.id===input.target.id : entityRefMatches(input.artifact_id,result.artifact_id,result.artifact_no);},
            );
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
