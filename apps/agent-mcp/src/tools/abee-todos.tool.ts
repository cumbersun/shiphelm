import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { abeeTodosResult, toBackendReadToolResult } from './read-result';
import { fromAgentApiError, fromValidationError, succeeded, toToolResult } from './result';

const fieldSemantics = {
    evidence: '当前回包是本次核实结果；历史回答仅为对话记录。按每个字段的含义解释当前事项。',
    create_after: '系统最早允许创建的排队边界，不是来源消息的发送或编辑时间，也不是任务实际创建时间；解释排队时使用。',
    task_created_at: '本次远端Lark回读的实际Task创建时间；缺失表示未核实，不能用识别、排队或本地写入时刻代替。task_created_since只筛这一字段。候选按识别记录由新到旧检查，不承诺按实际创建排序。',
    completed_at: '远端Lark任务本次回读提供的实际完成时间，仅done状态且远端有时间时返回；缺失表示完成时刻未提供，不用核实时刻或本地历史值代替。',
    time_display: '向用户展示时保留日期并按UTC+8表达，使用00–23小时制，例如00:58；按字段自带时区换算一次。全天截止日期保持原日期。',
    checked_at: '本次核实时间，不代表来源消息时间、状态变更时间或实际完成时间。',
    due_at: '当前截止时间；deadline_verified=true时已远端核实。due_date是对应日期；original_due_*是原始承诺。',
    assignee_names: '当前已核实负责人ID对应的Lark姓名；与assignee_open_id/assignee_open_ids对应，original_assignee_open_id是原始负责人。',
    source_url: '该条事项的可点击原消息链接；未提供来源发送或编辑时间时，不从create_after、核实时刻或链接位置推断。',
};

const fields = {
    view: z.enum(['mine', 'current_group']).default('mine').describe('mine：当前群中我的待办，或私聊中本人当前可访问来源群的待办；current_group：仅当前群全部待办，私聊不可用。'),
    limit: z.number().int().default(10).describe('每页最多 20 个候选，远端改派过滤后可能不足此数。'),
    cursor: z.string().optional().describe('原样使用上一页 next_cursor；不能跨消息、用户、范围或群成员版本复用。'),
    task_created_since: z.string().datetime({ offset: true }).optional().describe('仅明确查询某时刻之后实际创建/发送的Lark待办时使用。RFC3339 UTC+8；不是原消息/识别时间。续页保持相同筛选。'),
};

@Injectable()
export class AbeeTodosTool implements McpTool {
    readonly name = 'codrive.abee.todos';
    readonly description = '前置条件：需要服务端可验证的 Lark 消息或该工具支持的受限任务上下文；普通 MCP 客户端仅有平台登录态不代表满足。缺失时停止并说明上下文不足，不伪造消息、群或身份。'
        + '只用于已明确的Lark/飞书Task或Abee从群消息派发的待办；泛称待办/任务且上下文不能确定Lark还是Codrive时，先问用户类型，不调用本工具猜测。明确Codrive工作项/需求/节点走相应工具；明确两类都要分开查询。'
        + '只读查询 Abee 从群消息识别的 TODO、排队/取消/创建状态及 Lark 当前完成状态。'
        + '范围由 Backend 校验本轮真实 Lark 消息、本人身份和当前群成员关系，不能指定群或他人身份。'
        + '当前负责人和截止时间以远端回读为准；original_* 是原始承诺，不能当作当前值。assignees_verified/deadline_verified=false 时说明未核实。'
        + 'assignee_names 是本页已核实负责人ID对应的Lark显示名；有姓名时按该映射显示负责人，缺失时说明姓名未核实，不用提问人或其他任务补齐。'
        + 'completed_at是本次远端已完成任务的实际完成时刻；有值时可回答何时完成，缺失时说明无法核实具体时刻。'
        + '每次成功结果附field_semantics，说明本次回包的字段含义。'
        + 'create_after 仅为系统最早允许创建任务的边界，不是原消息时间、实际创建时间、编辑时间或截止时间；只有解释排队时才需要提及。checked_at 是本次核实时间。'
        + 'source_url 是该条事项的原消息链接，回答相关事项时保留为可点击链接；没有提供时说明来源链接暂不可用，不猜链接或消息时刻。'
        + 'fulfilled 表示负责人通过 Done 声明创建前已完成，未创建 Lark 任务，不能说成 Lark 已核实完成；'
        + 'queued 仅表示待创建；needs_recheck 仅表示阻断待核；create_unknown 不能说成创建成功或失败；cancel_pending 不能说已取消；只有 cancelled 可说本地已取消。'
        + 'task_created_at是远端实际创建时间；task_created_since只按该时间筛已创建任务，未知创建时间保留未核实数量，不从其他时间推断。候选按识别记录由新到旧读取。'
        + 'has_more=true 表示尚未查完，空页也可能有下一页；同轮最多检查3页，达到上限就回复已查范围与未核实情况，不无限翻历史。unverified_count>0 不能据此说“没有任务/全部完成”。'
        + 'test 的 debug 项是测试短窗，不能说成正式全天任务。本工具不创建、修改、重试、取消或完成任务。';
    readonly inputSchema = fields;
    constructor(private readonly api: AgentApiClient) {}
    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = z.object(fields).strict().parse(args);
            let query = `?view=${input.view}&limit=${input.limit}`;
            if (input.cursor) query += `&cursor=${encodeURIComponent(input.cursor)}`;
            if (input.task_created_since) query += `&task_created_since=${encodeURIComponent(input.task_created_since)}`;
            const data = await this.api.request('GET', `/api/agent/abee-todos${query}`);
            const result = toBackendReadToolResult(abeeTodosResult, data, this.name);
            if (result.structuredContent?.ok !== true) return result;
            // 字段语义随每一页结果交付，让续聊和不读取Skill的MCP客户端也能正确解释时间。
            const current = result.structuredContent.result as Record<string, unknown>;
            return toToolResult(succeeded({ ...current, field_semantics: fieldSemantics }));
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
