import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { abeeDailySummariesResult, toBackendReadToolResult } from './read-result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';

const fields = {
    limit: z.number().int().optional().describe('每页最多条数，默认10，上限20；字节预算可能使实际返回更少。'),
    cursor: z.string().trim().optional().describe('上一页next_cursor原样传回，其他范围参数保持一致；不要自行构造。'),
    record_type: z.enum(['published', 'processing']).optional().describe('查已发卡用published，查为何没发用processing；省略则包含两类。'),
    start_date: z.string().regex(/^\d{4}-\d{2}-\d{2}$/).describe('东八区起始自然日，含当天，例如 2026-10-05。'),
    end_date: z.string().regex(/^\d{4}-\d{2}-\d{2}$/).describe('东八区结束自然日，含当天，例如 2026-10-11。'),
    start_time: z.string().datetime({ offset: true }).optional().describe('可选：精确起始时刻，须与 end_time 同时提供，例如 2026-10-11T10:40:00+08:00。'),
    end_time: z.string().datetime({ offset: true }).optional().describe('可选：精确结束时刻，须与 start_time 同时提供；仅返回完整落在时段内的窗口。'),
};

@Injectable()
export class AbeeDailySummariesTool implements McpTool {
    readonly name = 'codrive.abee.daily_summaries';
    readonly description = '前置条件：需要服务端可验证的 Lark 消息或该工具支持的受限任务上下文；普通 MCP 客户端仅有平台登录态不代表满足。缺失时停止并说明上下文不足，不伪造消息、群或身份。'
        + '按东八区日期范围读取当前 Lark 群已发送的 Abee 总结，支持群内对话与后台定时总结任务。'
        + '适用于“昨天/上周的群总结”和“为什么没有发总结”等问题。record_type=published 是已发卡；processing 是未发的处理状态，不是日报正文。'
        + 'processing 中 NO_CHANGE+NO_MESSAGES 表示窗口内没有可处理消息，AGENT_SKIPPED 表示 Agent 决定跳过，NO_VISIBLE_CHANGE 表示没有形成可发布变化；READY_TO_SEND 表示卡片已生成、等待定时投递，并非已发；空 reason 为历史原因未知。FAILED_FINAL、SEND_UNKNOWN 或仍处理中均不能解释成主动跳过。'
        + '用户问具体时段时传 start_time/end_time（带时区）。此时 processing 逐窗口返回；仅按日期查询时 processing 是同类结果的日聚合，window_start/window_end 只是最早与最晚边界，期间可能有间断。count 始终是处理窗口数，不是群消息数。'
        + 'test 环境也返回已发送的短窗口总结；每条含实际起止时间与 run_kind，回答时区分短窗口和整日，勿把多个短窗口当作一份正式日报。'
        + '结果为完整JSON分页，绝不能把截断片段当JSON。has_more=true时用同一范围和next_cursor继续；total是筛选后的记录总数，不是本页条数。用户要最近N条已发卡时用record_type=published，按实际发送时间倒序取够N条，不把processing混入；不要因为只读到一页就声称全部。text_omitted=true表示单条正文超页预算未传输，preview仅为标题，不是卡片全文；需概括时说明范围和省略情况，不编造未读正文。'
        + '群范围由 Backend 根据当前消息或有效任务上下文验证，不能指定别的群；定时任务只返回当前窗口之前的记录；'
        + '若用户引用了某张卡片，先读 quoted_message 正文。';
    readonly inputSchema = fields;
    constructor(private readonly api: AgentApiClient) {}
    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = z.object(fields).strict().refine(value => Boolean(value.start_time) === Boolean(value.end_time), 'start_time and end_time must be supplied together').parse(args);
            let query = `?start_date=${encodeURIComponent(input.start_date)}&end_date=${encodeURIComponent(input.end_date)}`;
            if (input.start_time && input.end_time) query += `&start_time=${encodeURIComponent(input.start_time)}&end_time=${encodeURIComponent(input.end_time)}`;
            if (input.limit !== undefined) query += `&limit=${input.limit}`;
            if (input.record_type) query += `&record_type=${encodeURIComponent(input.record_type)}`;
            if (input.cursor) query += `&cursor=${encodeURIComponent(input.cursor)}`;
            const data = await this.api.request('GET', `/api/agent/abee-daily-summaries${query}`);
            return toBackendReadToolResult(abeeDailySummariesResult, data, this.name);
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
