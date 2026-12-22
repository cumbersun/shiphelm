import { Injectable } from '@nestjs/common';
import { z, ZodError, type ZodRawShape, type ZodTypeAny } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import {
    businessListResult,
    spaceListResult,
    templateListResult,
    toBackendReadToolResult,
} from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';

const optionalID = z.string().optional();
const optionalKeyword = z.string().optional();
const optionalStatus = z.string().optional();

const templateListInput = {
    keyword: optionalKeyword.describe('Case-insensitive template name or template-key substring filter.'),
    template_id: optionalID,
    space_id: optionalID.describe('Visible space ID whose globally shared templates should be listed.'),
};
const spaceListInput = {
    keyword: optionalKeyword.describe('Case-insensitive space-name substring filter.'),
    space_id: optionalID,
    status: optionalStatus,
};
const businessListInput = {
    keyword: optionalKeyword.describe('Case-insensitive business-name substring filter.'),
    business_id: optionalID,
    // F1：space_id 此前没有 describe，模型不知道可以按空间收窄，于是每次全量拉回
    // 平台上全部业务线（实测 309 条 ≈ 2.8 万 token），既拖慢响应又逼模型把选择题
    // 甩回给用户（"当前空间下可选业务线较多"）。这里补上并写成硬要求。
    space_id: optionalID.describe(
        'Optional target space filter. For space-scoped creation, pass a verified space ID from '
            + 'authenticated request context or codrive.space.list. No page context is required. '
            + 'If omitted, results cover the current user’s authorized scope; do not assume they belong '
            + 'to one space. Never use a chat ID as a space ID.'
    ),
    parent_business_id: optionalID,
    status: optionalStatus,
};

abstract class ReferenceListTool implements McpTool {
    abstract readonly name: string;
    abstract readonly description: string;
    abstract readonly inputSchema: ZodRawShape;
    protected abstract readonly path: string;
    protected abstract readonly resultSchema: ZodTypeAny;

    protected constructor(protected readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = z.object(this.inputSchema).strict().parse(args);
            const result = await this.agentApi.request('POST', this.path, input);
            return toBackendReadToolResult(this.resultSchema, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}

@Injectable()
export class TemplateListTool extends ReferenceListTool {
    readonly name = 'codrive.template.list';
    readonly description = '无分页查询可用于创建需求的已发布模板基础摘要，支持空间、关键词和模板 ID 过滤。';
    readonly inputSchema = templateListInput;
    protected readonly path = '/api/agent/templates:search';
    protected readonly resultSchema = templateListResult;

    constructor(agentApi: AgentApiClient) { super(agentApi); }
}

@Injectable()
export class SpaceListTool extends ReferenceListTool {
    readonly name = 'codrive.space.list';
    readonly description = '无分页查询当前用户可见的空间基础摘要，支持关键词、空间 ID 和状态过滤。';
    readonly inputSchema = spaceListInput;
    protected readonly path = '/api/agent/spaces:search';
    protected readonly resultSchema = spaceListResult;

    constructor(agentApi: AgentApiClient) { super(agentApi); }
}

@Injectable()
export class BusinessListTool extends ReferenceListTool {
    readonly name = 'codrive.business.list';
    readonly description = '无分页查询当前用户可见的业务线基础摘要，支持空间、父业务线、关键词、业务线 ID 和状态过滤。'
        + '用于确定批量建 Bug/需求的业务线归属时，先按目标空间过滤；用户明确指定的业务线须唯一解析，歧义时列候选请用户选择，'
        + '不得默认取第一个；未指定业务线时遵循保存工具的可选与默认规则，不强迫补全。查询返回不代表已选择或写入。';
    readonly inputSchema = businessListInput;
    protected readonly path = '/api/agent/businesses:search';
    protected readonly resultSchema = businessListResult;

    constructor(agentApi: AgentApiClient) { super(agentApi); }
}
