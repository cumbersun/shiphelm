import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { enumListResult, toBackendReadToolResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';

const enumListInput = {
    entity_type: z.string().describe(
        'Entity whose configurable enums to list, for example bug. feedback exposes the native required attribute dictionaries: attributes.site, attributes.clientTypes, attributes.tagIds; choose item_key values without inventing defaults. Other entities may return no fields if none are configured yet.',
    ),
    keys: z.array(z.string()).optional().describe(
        'Field keys to look up. Keys are camelCase and must match exactly. '
            + '**When creating a bug, pass exactly the keys you still need** — normally '
            + '["bugType","clientType","discoveryMethod","discoveryPhase"]. Omitting keys returns every '
            + 'configured field for the entity (including status/resolveResult/autoSource, which are '
            + 'irrelevant to creation) and roughly doubles the payload you have to read. '
            + 'Only omit keys when you genuinely need to discover what fields exist. '
            + 'An unknown key returns an empty items list rather than an error. '
            + 'REQ-3774：keys 里加 "tags" 可以顺带取回该空间的标签清单——标签不在枚举表里，'
            + '它按空间维护，因此传 tags 时必须同时给 space_id，结果单独放在返回体的 tags 里。',
    ),
    space_id: z.string().optional().describe(
        '只在 keys 含 "tags" 时用到：标签按空间维护，取自会话上下文信封里的 space.id。',
    ),
};

const enumListSchema = z.object(enumListInput).strict();

@Injectable()
export class EnumListTool implements McpTool {
    readonly name = 'codrive.enum.list';
    readonly description = '查询指定实体（如 bug）创建或更新时可用的当前启用枚举，返回字段、item_key 及中英文名称；省略 keys 返回该实体全部启用字段。'
        + 'keys 里加 "tags" 并同时给 space_id，还能取回该空间的标签清单（code / name / kind）——'
        + '标签不在枚举表里、按空间维护，所以单独放在返回体的 tags 里，不混进 fields。';
    readonly inputSchema = enumListInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = enumListSchema.parse(args);
            const result = await this.agentApi.request('POST', '/api/agent/enums:search', input);
            return toBackendReadToolResult(enumListResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
