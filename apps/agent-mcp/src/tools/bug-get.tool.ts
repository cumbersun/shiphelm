import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { bugGetResult, toBackendReadToolResult } from './read-result';
import { entityRefMatches } from './entity-ref';

const bugGetInput = {
    bug: z.string()
        .describe('Bug 的稳定 ID，或直接给 BUG-XXXX 编号（如 BUG-101）——两者都可，不必先调 codrive.entity.resolve 换 ID。'),
};

const bugGetSchema = z.object(bugGetInput).strict();

@Injectable()
export class BugGetTool implements McpTool {
    readonly name = 'codrive.bug.get';
    readonly description =
        '读取单条 Bug 的完整内容，包括描述正文、复现步骤、期望结果、实际结果、发现方式、附件清单、经办人、解决结果（resolution_reason）和缺陷根因（note）。'
        + 'bug 既接受稳定 ID，也直接接受 BUG-XXXX 编号。'
        + '要看某个 Bug「具体写了什么」一律用本工具——codrive.bug.search 只返回标题和状态类字段，'
        + '不含任何正文，拿它的结果回答"这个 Bug 描述了什么"必然是编的。';
    readonly inputSchema = bugGetInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = bugGetSchema.parse(args);
            const result = await this.agentApi.request(
                'GET',
                `/api/agent/bugs/${encodeURIComponent(input.bug.trim())}`,
            );
            return toBackendReadToolResult(
                bugGetResult,
                result,
                this.name,
                // 与 requirement.context 共用同一套判据：稳定 ID / BUG-XXXX / 只给数字都算命中。
                (value) => entityRefMatches(input.bug, value.id, value.bug_no),
            );
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, bugGetSchema));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
