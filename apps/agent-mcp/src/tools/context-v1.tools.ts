import { Injectable } from '@nestjs/common';
import { ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import {
    contextV1BrowseInput,
    contextV1BrowseInputShape,
    contextV1BrowseResult,
    contextV1ReadInput,
    contextV1ReadInputShape,
    contextV1ReadResult,
    contextV1ToolOutputSchema,
    toContextV1ToolResult,
} from './context-v1.contract';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';

@Injectable()
export class ContextV1BrowseTool implements McpTool {
    readonly name = 'codrive.context.browse';
    readonly description = '在当前登录用户有权访问的业务范围中浏览文档、附件、任务产物和评论目录；只返回元数据，不读取正文。';
    readonly inputSchema = contextV1BrowseInputShape;
    readonly outputSchema = contextV1ToolOutputSchema(contextV1BrowseResult);

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = contextV1BrowseInput.parse(args);
            const result = await this.agentApi.request(
                'POST',
                '/api/agent/context/v1/browse',
                input,
                { serviceCredential: 'omit' },
            );
            return toContextV1ToolResult(
                contextV1BrowseResult,
                result,
                this.name,
                (value) => Array.isArray(value) || (
                    isRecord(value)
                    && isRecord(value.scope)
                    && value.scope.object_type === input.scope.object_type
                    && value.scope.object_id === input.scope.object_id
                ),
            );
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}

/**
 * @deprecated 旧的对象直读 Tool 已退出公开目录。
 *
 * 统一 Context Tool 只保留 browse/search/read，其中 read 使用 evidence_handle。
 * 这段实现按迁移约定保留，便于核对旧 rcur1 契约或紧急回退，但不得重新注册到 MCP Tool Catalog。
 */
@Injectable()
export class ContextV1ReadTool implements McpTool {
    readonly name = 'codrive.context.v1.read';
    readonly description = '读取一个已授权对象的规范文本；首页传 target，续页只传上一页返回的 read cursor。';
    readonly inputSchema = contextV1ReadInputShape;
    readonly outputSchema = contextV1ToolOutputSchema(contextV1ReadResult);

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = contextV1ReadInput.parse(args);
            const result = await this.agentApi.request(
                'POST',
                '/api/agent/context/v1/read',
                input,
                { serviceCredential: 'omit' },
            );
            return toContextV1ToolResult(
                contextV1ReadResult,
                result,
                this.name,
                (value) => !input.target || Array.isArray(value) || (
                    isRecord(value)
                    && isRecord(value.target)
                    && value.target.object_type === input.target.object_type
                    && value.target.object_id === input.target.object_id
                ),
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
