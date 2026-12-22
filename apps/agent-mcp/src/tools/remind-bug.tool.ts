import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { requiredStableId, trimmedText, withConfirmToken } from './input-schema';
import { fromValidationError, toToolResult } from './result';
import { AgentWriteExecutor } from './write-tool-executor.service';

const remindBugInput = {
    bug_id: requiredStableId.describe(
        '要催办的那一条 Bug：稳定 ID 或 BUG-XXXX 编号（也接受只给数字）——两者都可，'
        + '不必先调 codrive.entity.resolve，与 codrive.bug.get 同一口径。'
        + '只支持单条，不支持批量催办。',
    ),
    note: trimmedText().optional(),
};

const remindBugSchema = z.object(remindBugInput).strict();

@Injectable()
export class RemindBugTool implements McpTool {
    readonly name = 'codrive.bug.remind';
    readonly description = '催办唯一 Bug，接收人及通知规则完全沿用平台普通 Bug 催办能力。'
        + '未显式预授权时，默认确认门禁启用则返回确认票，本次不写入；用户同意后带 confirm_token 原样重发；门禁关闭时可能直接执行，按返回结果处理，不重复执行。';
    // T29：对外多声明一个 confirm_token（工具体看不到它，调用入口就摘走了）。
    readonly inputSchema = withConfirmToken(remindBugInput);

    constructor(private readonly executor: AgentWriteExecutor) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = remindBugSchema.parse(args);
            return this.executor.execute({
                tool: this.name,
                target: { type: 'bug', id: input.bug_id },
                arguments: input,
                method: 'POST',
                path: `/api/agent/bugs/${encodeURIComponent(input.bug_id)}/remind`,
            });
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, remindBugSchema));
            throw error;
        }
    }
}
