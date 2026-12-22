import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { withConfirmToken, workItemRef } from './input-schema';
import { fromValidationError, toToolResult } from './result';
import { AgentWriteExecutor } from './write-tool-executor.service';

const deleteWorkItemInput = {
    work_item_id: workItemRef.describe('要删除的工作项：稳定 ID 或 WI-123 编号（也接受只给数字）。'
        + '只能删普通工作项，不能删需求节点；不要传 REQ-/BUG-/ART- 编号。'),
};
const deleteWorkItemSchema = z.object(deleteWorkItemInput).strict();

@Injectable()
export class DeleteWorkItemTool implements McpTool {
    readonly name = 'codrive.work_item.delete';
    readonly description = '删除单个任务、工作项或子任务；删除权限和已有产物等保护规则完全沿用平台普通工作项删除接口。'
        + '**此操作不可逆**：删除后无法恢复，调用前必须已有用户对具体删除目标（标题/编号）的明确授权，默认仍需二次确认，明确预授权则使用公共参数，'
        + '不要在用户意图含糊时替他选择要删的对象。';
    // T29：对外多声明一个 confirm_token（工具体看不到它，调用入口就摘走了）。
    readonly inputSchema = withConfirmToken(deleteWorkItemInput);

    constructor(private readonly executor: AgentWriteExecutor) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = deleteWorkItemSchema.parse(args);
            return this.executor.execute({
                tool: this.name,
                target: { type: 'work_item', id: input.work_item_id },
                arguments: input,
                method: 'DELETE',
                path: `/api/agent/work-items/${encodeURIComponent(input.work_item_id)}`,
            });
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, deleteWorkItemSchema));
            throw error;
        }
    }
}
