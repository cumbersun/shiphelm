import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { requirementContextResult, toBackendReadToolResult } from './read-result';
import { entityRefMatches } from './entity-ref';

// 后端 resolveAgentRequirementRef 接受 REQ-<数字>；这里同步放开入参说明，
// 否则模型看到 "stable id" 就只会先绕一次 codrive.entity.resolve。
const requirementContextInput = {
    requirement_id: z.string()
        .describe('需求的稳定 ID，或直接给 REQ-XXXX 编号（如 REQ-2847）——两者都可，不必先调 codrive.entity.resolve 换 ID。'),
    // REQ-3774 G-1：节点用 node_code 定位（design_2、P3、start_1），也接受节点稳定 ID。
    // 节点没有全局编号，人和模型引用它的方式一直是「需求 + node_code」。
    node: z.string().optional()
        .describe('要看哪个节点，给 node_code（如 design_2、P3）即可，也接受节点稳定 ID。'
            + '不传就只返回需求级内容，返回体与不带本参数时完全一致。'
            + 'node_code 可以先用 include_sections=["nodes"] 读出来。'),
    include_sections: z.array(z.enum([
        'members',
        'nodes',
        'work_items',
        'blockers',
        'recent_changes',
        // 下面四个是节点分段，必须配着 node 一起传；只点名分段不给 node 会被拒，
        // 不会静默忽略——静默忽略会让调用方以为自己拿到了节点明细。
        'node_input',
        'node_documents',
        'node_tasks',
        'node_progress',
        'node_rollback_preview',
        // REQ-3774 G-2：需求的"档案面"——业务线、迭代、标签、关联需求、父需求、模板、
        // 实际提出人、提出/发布日期、终止原因、是否需翻译。与 node 无关，单独点名。
        'extended',
    ])).optional()
        .describe('要额外取哪些分段。留空只返回需求级默认内容。'
            + 'node_input=该节点的说明与输入上下文；node_documents=该节点下的文档清单，document_id 标识回传文档，artifact_id 标识产物，task_id 标识产生文档的执行任务（不含正文）；'
            + 'node_tasks=该节点下的任务摘要（不含 prompt 与产物正文）；'
            + 'node_progress=该节点的成员与各自完成情况；node_rollback_preview=当前影响、本人完成语义和绑定目标/版本的preview_token。上面四个都要求同时传 node。'
            + 'extended=需求本身的档案面（业务线/协作业务线/所属站点/分站信息/迭代/标签/关联需求/父需求/模板/实际提出人/'
            + '提出与发布日期/终止原因/是否需翻译），与 node 无关，写周报或按迭代、业务线归类时用它。'
            + 'extended 里 lead_business 是主导业务线、business 是发起业务线（顶层 requirement.business 以主导优先）；'
            + 'actual_proposer 是人工填写的自由文本，不是用户引用，不要拿它去 user.search。'),
};

@Injectable()
export class RequirementContextTool implements McpTool {
    readonly name = 'codrive.requirement.context';
    readonly description = '读取当前用户可见的需求上下文，包括需求摘要、正文描述、归属、成员和阶段状态。'
        + 'requirement.summary 是需求管理页的独立「摘要」字段，日报维护可用 codrive.requirement.save 的 summary 更新；description 是正文。'
        // 2026-09-11：线上反馈"MCP 说待办、页面显示进行中"。平台口径是「节点下有任务在进行中，
        // 节点才是进行中」，节点状态是库内真值；页面另有一层把"前驱都完成的下一个节点"也显示成
        // 进行中的展示逻辑（前后端正在按产品口径修正）。模型只拿到一个状态码时会二选一地
        // 断言"正在开发"或"尚未开始"，两种都会被挑错——所以这里点名要求分开讲。
        + '**回答"这条需求到哪一步了、有没有开工"时，把三件事分开说，不要压成一个词**：'
        + '① 流程位置——current_node.title（等同页面流程条高亮的那个节点）；'
        + '② 是否真的开工——current_node.execution 里 tasks_in_progress>0 才是确有任务在做，'
        + '全为 0 且 tasks_pending>0 表示流程已流转到这一节点但还没有人启动任务，'
        + 'current_node.started_at 为空同样表示平台没有记录过这一节点的启动；'
        + '③ 排期——current_node.planned_start / planned_end 是该节点下任务排期的最早开始与最晚结束，'
        + '这两个日期按东八区日历与页面一致，不再做时区换日；可与需求的 expected_go_live 对比判断是否滞后。'
        + 'current_node.tasks 是该节点实际任务的逐项排期和负责人（assignee_name），回答排期时一并列出；'
        + '不要把节点总跨度当成每个任务的排期，空排期或空负责人如实写未排期或未分配，不以需求参与人代替任务经办人。'
        + '查询其他节点或全部任务排期时取 include_sections=["work_items"]，按 node_id 关联节点，使用 planned_start_date/planned_end_date 与 assignee_name；'
        + '原 planned_start_at/planned_end_at 保留时间戳，不把 UTC 日期直接截断作为页面排期。'
        + '节点状态码含义：pending=尚未启动、active=进行中、done=已完成、skipped=已跳过，'
        + '各字段已附 status_label，复述时直接用它，不要自己翻译（把 pending 说成"待办"与页面用词对不上）。'
        + 'requirement_id 既接受稳定 ID，也直接接受 REQ-XXXX 编号，用编号时不需要先调 codrive.entity.resolve。'
        + '传 node 还能顺带取某个节点的明细：节点的说明与输入上下文、文档清单、任务摘要、成员完成情况，'
        + '各自由 include_sections 里的 node_* 分段点名。'
        + '**改派节点负责人（codrive.node.assign）之前先用 node_progress 读现有成员**——'
        + '那个工具是整体替换成员列表，不先读就会把原有的人顶掉。'
        // 打标签是增量语义（tag_changes），最需要的就是"改之前是什么"。没有这句，
        // 模型会拿 codrive.enum.list（那是"空间里有哪些标签"）去回答"这条需求有哪些标签"。
        + '**tags 是这条需求当前挂着的标签**（name/code/kind，kind=SYSTEM 是平台自动打的）。'
        + '回答"这条需求有哪些标签"用它，不要用 codrive.enum.list——那个列的是空间里可选的全部标签。'
        + '用 codrive.requirement.save 的 tag_changes 增删标签之前也先读这里，确认当前状态。';
    readonly inputSchema = requirementContextInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = z.object(requirementContextInput).strict().parse(args);
            const params = new URLSearchParams();
            if (input.include_sections) params.set('include_sections', input.include_sections.join(','));
            if (input.node !== undefined && input.node.trim() !== '') params.set('node', input.node.trim());
            const query = params.toString() === '' ? '' : `?${params.toString()}`;
            const result = await this.agentApi.request(
                'GET',
                `/api/agent/requirements/${encodeURIComponent(input.requirement_id)}/context${query}`,
            );
            return toBackendReadToolResult(
                requirementContextResult,
                result,
                this.name,
                // 入参可能是稳定 ID、REQ-XXXX，也可能只给数字——判据统一收在
                // entityRefMatches 里，避免它和后端支持的写法各走各的（已踩过一次）。
                (value) => entityRefMatches(
                    input.requirement_id, value.requirement.id, value.requirement.requirement_no),
            );
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
