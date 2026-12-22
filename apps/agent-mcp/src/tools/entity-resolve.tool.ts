import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { entityResolveResult, entityResolveResultMatchesTypes, toBackendReadToolResult } from './read-result';

const optionalScopeID = z.string().optional();

const entityResolveInput = {
    query: z.string()
        // 原文写的是 "Requirements use title or stable internal ID only"，与后端事实不符：
        // requirements_model.buildWhere 一直支持 requirement_no 匹配并参与排序打分。
        // 那句话把已有能力描述废了，模型看到后不会拿 REQ-XXXX 来查。
        .describe('Stable ID, name, title, number, key, or case-insensitive substring to resolve. '
            + 'Requirements also resolve by their REQ-XXXX number, bugs by their BUG-XXXX number, and work items by their WI-XXXX number (a bare number such as 38838 also works for all three).'),
    entity_types: z.array(z.enum([
        'space', 'project', 'requirement', 'business', 'bug', 'template', 'node', 'user', 'work_item',
    ])),
    requirement_id: optionalScopeID,
    project_id: optionalScopeID,
    space_id: optionalScopeID,
    limit: z.number().int().describe('Candidate limit; backend validates accepted bounds.').optional(),
};

@Injectable()
export class EntityResolveTool implements McpTool {
    readonly name = 'codrive.entity.resolve';
    readonly description = '在当前用户可见范围内解析空间、项目、需求、业务线、Bug、模板、节点、用户或工作项，并返回稳定 ID 或显式多候选。'
        + '名称、编号等展示文本必须先经本工具（或对应 search/list 工具）换成稳定 ID，不能直接写进 *_id 字段。'
        + 'result.resolution 有三种取值，各自的处理方式不同：resolved 表示唯一命中，直接用 result.entity.id；'
        + 'ambiguous 表示多个候选，必须列出 candidates 的名称与关键区分信息让用户选择，不得默认取第一个；'
        + 'not_found 表示未找到，如实告知并请用户核对名称或编号，不得改用当前页面对象或历史对象顶替用户明确指定的目标。';
    readonly inputSchema = entityResolveInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = z.object(entityResolveInput).strict().parse(args);
            const result = await this.agentApi.request(
                'POST',
                '/api/agent/entities:resolve',
                input,
            );
            return toBackendReadToolResult(
                entityResolveResult,
                result,
                this.name,
                (resolved) => entityResolveResultMatchesTypes(resolved, input.entity_types),
            );
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
