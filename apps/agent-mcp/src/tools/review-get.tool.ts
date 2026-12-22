import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { reviewGetResult, toBackendReadToolResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { workItemRef } from './input-schema';
import { entityRefMatches } from './entity-ref';

const reviewGetInput = {
    work_item: workItemRef.describe('审查工作项：稳定 ID 或 WI-123 编号（也接受只给数字）。'
        + '**不要传 REQ-/BUG-/ART- 编号**——种类不符会被直接拒绝。'),
};

const reviewGetSchema = z.object(reviewGetInput).strict();

@Injectable()
export class ReviewGetTool implements McpTool {
    readonly name = 'codrive.review.get';
    readonly description = '读需求审查的当前轮次与问题项。'
        + '平台有三种审查类工作项：需求信息审查（检查字段填没填全）、需求质量审查（对 PRD 正文评分并列出问题），'
        + '以及角色协同确认。**三种都覆盖**，你不需要分辨是哪一种：给工作项 ID 即可，'
        + '服务端按类型返回，kind 字段告诉你拿到的是哪一种。'
        + 'kind=quality 返回 findings（每条带 finding_id、严重级别、位置、建议、write_mode）；'
        + 'kind=info 返回逐字段的 items（passed + message）；'
        + 'kind=collaboration 返回 collaboration：ai_prediction 是 AI 给的六项角色结论，'
        + 'needs_decision 列出 AI 没定、确认时必须由你显式给值的字段，'
        + 'confirm_handle 是拿去 codrive.review.act 确认时**原样回传**的句柄。'
        + '**finding_id 只在当前轮次内有效，重新审查一轮就全变了——不要缓存，'
        + '每次处理问题项之前都先调本工具拿最新的一份。**';
    readonly inputSchema = reviewGetInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = reviewGetSchema.parse(args);
            const result = await this.agentApi.request(
                'GET',
                `/api/agent/reviews/${encodeURIComponent(input.work_item.trim())}`,
            );
            return toBackendReadToolResult(
                reviewGetResult,
                result,
                this.name,
                // 请求可能给的是 WI-123，返回的是 uuid——两条写法任一对上即命中。
                // 2026-09-11 test 实测：这里原本直接比字符串，传 WI- 编号 100% 被判成
                // "结果对不上号"报 INTERNAL_ERROR，只有传原始 uuid 才通（与 work_item.get 同一个坑，REQ-3774 A）。
                (value) => entityRefMatches(input.work_item, value.work_item_id, value.work_item_no),
            );
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, reviewGetSchema));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
