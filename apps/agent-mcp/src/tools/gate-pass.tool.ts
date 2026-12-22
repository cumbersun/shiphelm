import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromValidationError, toToolResult } from './result';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { stableId, trimmedText, withConfirmToken } from './input-schema';

const gatePassInput = {
    requirement_id: stableId.describe('Requirement owning the gate node.'),
    node_id: stableId.describe('Acceptance/review gate node to pass.'),
    decision: z.literal('pass').describe('Only "pass" is supported by this tool.'),
    note: trimmedText().optional(),
};

const gatePassSchema = z.object(gatePassInput).strict();

@Injectable()
export class GatePassTool implements McpTool {
    readonly name = 'codrive.gate.pass';
    readonly description = '通过指定验收或评审闸口；存在未关闭 Blocker/Critical Bug 或节点前置条件未满足时拒绝通过。'
        + '本工具只支持通过，没有驳回/退回/不通过的能力——遇到这类诉求时如实告知不支持，不得改用终止需求等其他写操作代替。';
    // T29：对外多声明一个 confirm_token（工具体看不到它，调用入口就摘走了）。
    readonly inputSchema = withConfirmToken(gatePassInput);

    constructor(private readonly executor: AgentWriteExecutor) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = gatePassSchema.parse(args);
            return this.executor.execute({
                tool: this.name,
                target: { type: 'node', id: input.node_id },
                arguments: input,
                method: 'POST',
                path: `/api/agent/requirements/${encodeURIComponent(input.requirement_id)}/gates/${encodeURIComponent(input.node_id)}:pass`,
            });
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, gatePassSchema));
            throw error;
        }
    }
}
