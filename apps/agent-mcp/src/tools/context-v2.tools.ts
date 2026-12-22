import { Injectable } from '@nestjs/common';
import { ZodError } from 'zod';
import { AgentApiError } from '../backend/agent-api-error';
import { AgentApiClient } from '../backend/agent-api-client.service';
import {
    contextV2ReadInput,
    contextV2ReadInputShape,
    contextV2ReadResult,
    contextV2SearchInput,
    contextV2SearchInputShape,
    contextV2SearchResult,
    contextV2ToolOutputSchema,
    toContextV2ToolResult,
} from './context-v2.contract';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';

@Injectable()
export class ContextV2SearchTool implements McpTool {
    readonly name = 'codrive.context.search';
    readonly description = '按正文语义检索当前用户有权访问的 Codrive 上下文。自然语言放入 query/query_variants，状态、负责人、时间和对象类型必须放入 filters；sources 只使用 Search 契约的稳定业务 ID，不得改写或推断 browse 返回的 object_id；只返回短摘要和 evidence_handle，读取正文必须继续调用 codrive.context.read。'
        + '命中行还带 object_no（ART-123 / WI-123 / REQ-123 / BUG-123 形式的可读编号，取不到时不出现）：'
        + '要整份读取该对象时，用 object_no 调 codrive.artifact.get / codrive.work_item.get 更省也更稳；'
        + 'evidence_handle 只在需要精确读某几行时用。';
    readonly inputSchema = contextV2SearchInputShape;
    readonly outputSchema = contextV2ToolOutputSchema(contextV2SearchResult);

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = contextV2SearchInput.parse(args);
            const result = await this.agentApi.request(
                'POST',
                '/api/agent/context/v2/search',
                input,
                { serviceCredential: 'omit' },
            );
            return toContextV2ToolResult(contextV2SearchResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}

@Injectable()
export class ContextV2ReadTool implements McpTool {
    readonly name = 'codrive.context.read';
    readonly description = '读取 codrive.context.search 返回的 evidence_handle 所授权的行范围；不接受对象 ID 或存储位置。遇到 STALE_EVIDENCE 时重新 search，单次最多读取 100 行。';
    readonly inputSchema = contextV2ReadInputShape;
    readonly outputSchema = contextV2ToolOutputSchema(contextV2ReadResult);

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = contextV2ReadInput.parse(args);
            const result = await this.agentApi.request(
                'POST',
                '/api/agent/context/v2/read',
                input,
                { serviceCredential: 'omit' },
            );
            return toContextV2ToolResult(
                contextV2ReadResult,
                result,
                this.name,
                (value) => isRecord(value) && value.evidence_handle === input.evidence_handle,
            );
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}

function isRecord(value: unknown): value is Record<string, unknown> {
    return !!value && typeof value === 'object' && !Array.isArray(value);
}
