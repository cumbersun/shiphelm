import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { fromValidationError, toToolResult } from './result';
import { withConfirmToken } from './input-schema';

const input = {
    mission_id: z.string().describe('任务管理 Mission 稳定 UUID，取自任务链接或 mission.get。'),
    action: z.string().describe('save_result / start / complete / reopen / cancel / restore / assign_reviewer。后端校验当前权限和状态；仅用于验收 Mission。'),
    expected_result_version: z.number().int().nonnegative().max(Number.MAX_SAFE_INTEGER).describe('mission.get 返回的非负安全整数结果版本，原样传回。'),
    result: z.string().optional().describe('仅 save_result：passed / conditional_passed / failed / not_required；保存结果会完成任务。'),
    explanation: z.string().optional().describe('仅 save_result：选择 not_required 时必填的不需要复验说明。'),
    reason: z.string().optional().describe('reopen / cancel / restore / assign_reviewer 必填原因。'),
    new_reviewer_id: z.string().optional().describe('仅 assign_reviewer：实际复核人的用户 UUID；禁止自验，PMO 占位须转派。'),
    confirm_missing_result: z.boolean().optional().describe('仅 complete：结果未选时，用户明确同意直接完成才传 true。'),
};
const schema = z.object(input).strict();
const labels: Record<string, string> = { save_result: '保存验收结果', start: '开始验收任务', complete: '完成验收任务', reopen: '重新打开验收任务', cancel: '取消验收任务', restore: '恢复已取消任务', assign_reviewer: '转派实际复核人' };
const resultLabels: Record<string, string> = { passed: '通过', conditional_passed: '条件通过', failed: '不通过', not_required: '不需要复验' };

@Injectable()
export class MissionActTool implements McpTool {
    readonly name = 'codrive.mission.act';
    readonly description = '操作产品验收复核 Mission。先用 mission.get 读取当前版本及能力；保存结果会同时完成任务；完成后的结果仍可更正。未选结果不能完成任务。转派与重开保留原排期。所有动作经过共享写确认机制；响应是操作回执，完成后用 mission.get 重读当前状态及能力。';
    readonly inputSchema = withConfirmToken(input);
    constructor(private readonly executor: AgentWriteExecutor) {}
    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const value = schema.parse(args);
            const fields = [
                { label: '验收任务', value: value.mission_id },
                { label: '操作', value: labels[value.action] ?? value.action },
                { label: '结果版本', value: String(value.expected_result_version) },
            ];
            if (value.result !== undefined) fields.push({ label: '验收结果', value: resultLabels[value.result] ?? value.result });
            if (value.explanation !== undefined) fields.push({ label: '不需要复验说明', value: value.explanation });
            if (value.reason !== undefined) fields.push({ label: '原因', value: value.reason });
            if (value.new_reviewer_id !== undefined) fields.push({ label: '实际复核人', value: value.new_reviewer_id });
            if (value.confirm_missing_result !== undefined) fields.push({ label: '未选结果直接完成', value: value.confirm_missing_result ? '是' : '否' });
            return this.executor.execute({
                tool: this.name, target: {type: 'mission', id: value.mission_id}, arguments: value,
                method: 'POST', path: `/api/agent/missions/${encodeURIComponent(value.mission_id)}/acceptance/${value.action === 'save_result' ? 'result' : 'actions'}`,
                confirmSummary: {action: labels[value.action] ?? value.action, fields}, requireResult: true,
            });
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, schema));
            throw error;
        }
    }
}
