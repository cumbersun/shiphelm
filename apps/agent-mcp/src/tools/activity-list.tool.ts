import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { activityListResult, toBackendReadToolResult } from './read-result';
import { stableId } from './input-schema';

const activityListInput = {
    object_type: z.enum(['requirement', 'task', 'mission', 'feedback', 'project', 'bug'])
        .describe('动态区挂在哪类对象上。task 指 codrive 的工作项（work item）。'),
    object_id: z.string()
        .describe('对象的稳定 ID；需求可直接给 REQ-XXXX、Bug 可直接给 BUG-XXXX 编号。'),
    parent_item_id: stableId.optional()
        .describe('省略则返回该对象的动态时间线；传某条评论/话题的 ID 则返回它下面的回复列表。'),
    parent_item_type: z.enum(['comment', 'topic']).optional()
        .describe('配合 parent_item_id 使用，默认 comment。'),
    item_types: z.array(z.enum(['comment', 'topic', 'reply', 'system_event'])).optional()
        .describe('只看某几类条目；省略则全都返回。'),
    include_system_events: z.boolean().optional()
        .describe('是否包含系统事件贴（谁改了状态、谁定稿了产物这类流水），默认包含。'),
    cursor: z.string().optional().describe('翻页游标，原样回传上一页的 next_cursor。'),
    page_size: z.number().int().optional().describe('每页条数；上下限由后端裁定。'),
};

const activityListSchema = z.object(activityListInput).strict();

@Injectable()
export class ActivityListTool implements McpTool {
    readonly name = 'codrive.activity.list';
    readonly description =
        '读取需求/任务/项目/Bug 的动态区（产品里也叫评论区）：人工发的评论、话题、回复，'
        + '以及系统事件贴（状态变更、产物定稿、成员调整等已脱敏的一句话流水）。'
        + '不传 parent_item_id 返回该对象的时间线；传某条评论或话题的 ID 则返回它下面的回复。'
        + '要回答"这条需求/Bug 下面大家讨论了什么、最近发生了什么"一律用本工具。'
        // REQ-3732 8.5：同事问"需求的上下文附件怎么拿"时在这里卡住过——
        // 平台上"附件"其实分散在四处，哪个 describe 都没说全，模型只能挑一条撞。
        + '需求相关的文件分四处：**产物**（方案稿/PRD/测试报告等正式文档）用 codrive.requirement.artifacts 列清单、'
        + 'codrive.artifact.get 读正文；**动态区附件**（评论里随手传的图和文件）用 codrive.activity.list 找到那条动态、'
        + '再用 codrive.activity.attachment.get 换下载地址；**节点输入文档**用 codrive.requirement.context 传 node 并在 '
        + 'include_sections 里点名 node_documents；**需求描述正文里的图片**就在 codrive.requirement.context 的 description 里。'
        + '用户只说「附件」没说是哪一种时，先看产物、再看动态区附件，别只查一处就回答"没有"。';
    readonly inputSchema = activityListInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = activityListSchema.parse(args);
            const result = await this.agentApi.request('POST', '/api/agent/activity:list', input);
            return toBackendReadToolResult(activityListResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, activityListSchema));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
