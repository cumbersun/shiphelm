import { STATISTICS_FRESHNESS_HINT, STATISTICS_FAILURE_HINT, statisticsFailure } from './statistics-contract';
import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { toBackendReadToolResult } from './read-result';
import { entityRefMatches } from './entity-ref';
import { fromValidationError, toToolResult } from './result';

const feedbackRef = z.string().trim().describe('反馈单UUID或FB-编号；不接受MIS/WI/REQ代替反馈单。');
const feedbackGetInput = { id: feedbackRef };
const feedbackGetSchema = z.object(feedbackGetInput).strict();
export const feedbackGetResult = z.object({ id: z.string(), feedbackNo: z.string(), version: z.number().int(), allowedActions: z.array(z.object({ code: z.string(), requiredFields: z.array(z.string()), allowedFieldValues: z.record(z.array(z.string())).optional() })), fieldRules: z.record(z.unknown()), blockedReasons: z.array(z.object({ code: z.string(), message: z.string() })) }).passthrough();
const feedbackListInput = {
    space_id: z.string().optional(), space_ids: z.array(z.string()).optional(),
    all_visible_spaces: z.boolean().optional(), keyword: z.string().optional(),
    filter: z.record(z.unknown()).optional().describe('复用反馈正式查询字段，不能借用MIS/WI字段；title、feedback_no、feedback_type、stage、list_state等。'),
    page: z.number().int().optional(), limit: z.number().int().optional(), cursor: z.string().optional(),
};
const feedbackListSchema = z.object(feedbackListInput).strict();
export const feedbackListResult = z.object({ items: z.array(z.record(z.unknown())), total: z.number().int() }).passthrough();
function readError(error: unknown, schema: z.ZodTypeAny, statistics=false): McpToolResult {
    if (error instanceof ZodError) return toToolResult(fromValidationError(error, schema));
    if (error instanceof AgentApiError) return toToolResult(statisticsFailure(error,statistics));
    throw error;
}
@Injectable()
export class FeedbackGetTool implements McpTool {
    readonly name = 'codrive.feedback.get';
    readonly description = '读取反馈单FB详情及当前版本、参与人、关联需求/Bug、附件、当前合法动作allowedActions、fieldRules和blockedReasons。反馈单的阶段/暂停/评估/处理/确认由正式反馈工作流决定，不能用任务状态代替；后续保存或流转必须使用此处版本及动态规则；动作若含allowedFieldValues，结合requiredFields和fieldRules按其声明填写，不自行猜取值。';
    readonly inputSchema = feedbackGetInput;
    constructor(private readonly api: AgentApiClient) {}
    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const { id } = feedbackGetSchema.parse(args);
            return toBackendReadToolResult(feedbackGetResult, await this.api.request('GET', `/api/agent/feedbacks/${encodeURIComponent(id)}`), this.name, result => entityRefMatches(id, result.id, result.feedbackNo));
        } catch (error) { return readError(error, feedbackGetSchema); }
    }
}
@Injectable()
export class FeedbackListTool implements McpTool {
    readonly name = 'codrive.feedback.list';
    readonly description = '查询权限内反馈单摘要，默认当前页面空间最近更新10条，单页最多100条。可按正式反馈字段过滤和分页；只返回摘要，需要正文或合法动作时再feedback.get。不把独立任务MIS、工作项WI当反馈单；不通过翻明细页自己估计统计总数。';
    readonly inputSchema = feedbackListInput;
    constructor(private readonly api: AgentApiClient) {}
    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try { return toBackendReadToolResult(feedbackListResult, await this.api.request('POST', '/api/agent/feedbacks:search', feedbackListSchema.parse(args)), this.name); }
        catch (error) { return readError(error, feedbackListSchema); }
    }
}
const releaseInput = {
    mode: z.enum(['overview', 'day', 'anomalies']).optional().describe('默认overview：看板总览；day：某天分页明细；anomalies：日期缺失等正式异常。'),
    date: z.string().optional(), space_ids: z.array(z.string()).optional(), business_ids: z.array(z.string()).optional(),
    client_type: z.enum(['APP', 'WEB', 'H5', 'BE']).optional(), keyword: z.string().optional(),
    page: z.number().int().optional(), page_size: z.number().int().optional(),
};
const releaseSchema = z.object(releaseInput).strict();
export const releaseQueryResult = z.union([
    z.object({ metrics: z.record(z.unknown()), window: z.record(z.unknown()), calendar: z.array(z.record(z.unknown())) }).passthrough(),
    z.object({ list: z.array(z.record(z.unknown())), pagination: z.record(z.unknown()) }).passthrough(),
]);
@Injectable()
export class ReleaseQueryTool implements McpTool {
    readonly name = 'codrive.release.query';
    readonly description = '读取正式发布看板：当前/下周发布日历、逐日需求、日期缺失异常。权限沿用正式看板；默认当前页面空间，无页面空间时沿用看板授权范围。releasedDate和plannedReleaseAt均来自页面计划发布日期r.released_date，不是实际发布时间；实际发布时间须用requirement.list的released_at字段，多平台分布是关联数不能相加当去重需求数。日期必须在看板返回窗口内，明细每页默认20。任意历史需求统计继续requirement.list，不靠日历预览抽样估数。' + STATISTICS_FRESHNESS_HINT + STATISTICS_FAILURE_HINT;
    readonly inputSchema = releaseInput;
    constructor(private readonly api: AgentApiClient) {}
    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try { return toBackendReadToolResult(releaseQueryResult, await this.api.request('POST', '/api/agent/releases:query', releaseSchema.parse(args)), this.name); }
        catch (error) { return readError(error, releaseSchema,true); }
    }
}
