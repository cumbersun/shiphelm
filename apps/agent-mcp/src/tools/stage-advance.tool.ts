import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromValidationError, toToolResult } from './result';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { stableId, trimmedText, withConfirmToken } from './input-schema';

const stageAdvanceInput = {
    requirement_id: stableId.describe('Requirement to advance.'),
    phase_code: stableId.describe('Current phase code, read from requirement context.'),
    node_id: stableId.describe('Last incomplete node in the current phase whose completion triggers the advance.'),
    completion_note: trimmedText().optional(),
};

const stageAdvanceSchema = z.object(stageAdvanceInput).strict();

@Injectable()
export class StageAdvanceTool implements McpTool {
    readonly name = 'codrive.stage.advance';
    readonly description = '完成当前阶段最后一个未完成节点并推进到下一阶段；其他节点未完成时返回 blockers。';
    // T29：对外多声明一个 confirm_token（工具体看不到它，调用入口就摘走了）。
    readonly inputSchema = withConfirmToken(stageAdvanceInput);

    constructor(private readonly executor: AgentWriteExecutor) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = stageAdvanceSchema.parse(args);
            return this.executor.execute({
                tool: this.name,
                target: { type: 'requirement', id: input.requirement_id },
                arguments: input,
                method: 'POST',
                path: `/api/agent/requirements/${encodeURIComponent(input.requirement_id)}/stages:advance`,
            });
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, stageAdvanceSchema));
            throw error;
        }
    }
}
