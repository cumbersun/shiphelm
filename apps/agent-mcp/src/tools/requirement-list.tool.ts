import { STATISTICS_TIME_HINT, statisticsFailure } from './statistics-contract';
import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromValidationError, toToolResult } from './result';
import { requirementListResult, toBackendReadToolResult } from './read-result';
import { isoDate } from './schema';
import { PRIORITY_HINT } from './input-schema';

const optionalID = z.string().optional();
const optionalUserID = z.string().optional();
const optionalFuzzy = z.string().optional();
const requirementStatus = z.enum(['in_progress', 'completed', 'terminated']);

const statisticsFilter = z.object({
    logic: z.enum(['AND', 'OR']).optional(),
    children: z.array(z.record(z.unknown())).max(100).optional(),
    field: z.string().optional(),
    operator: z.string().optional(),
    value: z.unknown().optional(),
}).strict();

const requirementListInput = {
    include_workflow_status: z.boolean().optional().describe('仅明细：默认false；传true返回同原生需求页/统计workflow_status分组口径的当前流程状态。空字符串表示未归属。当前页最多100条，在权限裁剪后批量取值；与current_phase_code是不同维度，不和summary_only同时传。'),
    describe_statistics: z.boolean().optional().describe('单独传 true，先获取平台登记的可筛选/可分组字段 key、名称和操作符；仅返回字段能力，不查需求数据。字段不是全部都可分组，以 filterable/groupable 为准；不支持的字段需说明限制，不能静默换统计口径。'),
    space_ids: z.array(z.string().uuid()).min(1).max(100).optional().describe('仅 summary_only=true：指定多个空间，与 space_id、all_visible_spaces 互斥。'),
    filter: statisticsFilter.optional().describe('仅 summary_only=true：通用字段筛选，字段/操作符以 describe_statistics 返回为准。叶子 {field,operator,value}；组合 {logic:"AND"或"OR",children:[叶子或组合]}，最多6层100节点。例 {field:"created_at",operator:"between",value:["2026-10-23","2026-11-05"]}；不擅自替换时间字段。'),
    entered_stages: z.object({ from: isoDate, to: isoDate, statuses: z.array(z.string().min(1)).min(1).max(30) }).strict().optional().describe('仅 summary_only=true：按历史流转实际发生时间统计进入过指定阶段的需求，日期YYYY-MM-DD含首尾日（UTC+8）。例如 statuses=["预发测试中","发布中","completed"]。不要求现在仍处于该阶段；配合 group_by中的 entered_workflow_status 按历史阶段去重计数。不能用更新时间代替。'),

    all_visible_spaces: z.boolean().optional().describe('用户明确要求全平台/所有空间时传 true，取消当前页面空间的默认收窄，仍严格限制为调用者有权限查看的需求。不能与 space_id、space_ids 同传。'),
    complexities: z.array(z.enum(['L1', 'L2', 'L3', 'L4'])).min(1).optional().describe('仅 summary_only=true：按需求「复杂度」筛选，L2/L3 不是 P2/P3 优先级。'),
    workflow_statuses: z.array(z.string().min(1)).min(1).max(30).optional().describe('仅 summary_only=true：需求管理页的当前流程状态，如预发测试中、发布中、completed（已完成）。与 statuses 的整体生命周期状态不同。'),
    group_by: z.array(z.string().min(1)).min(1).max(3).optional().describe('仅 summary_only=true：1至3个联合分组字段，支持 describe_statistics 标记 groupable 的字段。快捷别名 complexity=复杂度、workflow_status=当前流程状态；entered_workflow_status=历史进入阶段（须配合 entered_stages）。lead_business=主导业务线，initiator_business=发起业务线，两种口径应分别调用而非混成一张交叉表。多值字段按值集合组合归组；total始终是去重需求总数。'),
    lead_business_ids: z.array(z.string().uuid()).min(1).max(100).optional().describe('仅 summary_only=true：限定主导业务线 ID，不传即所有可见业务线。'),
    initiator_business_ids: z.array(z.string().uuid()).min(1).max(100).optional().describe('仅 summary_only=true：限定发起业务线 ID。'),

    user_id: optionalUserID.describe('Filter by the UUID supplied by the caller or returned by codrive.user.search. 不与新增维度统计参数组合；统计中的具体人员字段请通过 describe_statistics 发现并用 filter 指定。'),
    space_id: optionalID.describe('Visible space ID used to narrow requirement results.'),
    statuses: z.array(requirementStatus).optional(),
    priorities: z.array(z.string()).optional().describe(PRIORITY_HINT),
    keyword: optionalFuzzy.describe('需求管理页面搜索词，按标题和需求编号做不区分大小写的子串匹配。'),
    title: optionalFuzzy.describe('Case-insensitive requirement-title substring filter.'),
    project_id: optionalID,
    available_for_project: optionalID.describe('Exclude requirements already belonging to this project.'),
    project_name: optionalFuzzy.describe('Case-insensitive project-name substring filter.'),
    updated_at_from: listDate('需求最近一次被改动的时间下限'),
    updated_at_to: listDate('需求最近一次被改动的时间上限'),
    expected_go_live_from: listDate('**预计**上线日期下限（计划值，不是实际上线时间）'),
    expected_go_live_to: listDate('**预计**上线日期上限（计划值，不是实际上线时间）'),
    completed_at_from: listDate('**实际完成**时间下限。仅用户明确按完成时间统计时使用；季度/月度/近两周只确定日期范围，不能据此选择时间字段'),
    completed_at_to: listDate('**实际完成**时间上限'),
    released_at_from: listDate('**实际上线**时间下限'),
    released_at_to: listDate('**实际上线**时间上限'),
    released_date_from: listDate('需求管理页那一列「**发布时间**」的下限（排期算出来的计划发布日）'),
    released_date_to: listDate('需求管理页那一列「**发布时间**」的上限'),
    limit: z.number().int().describe('单页最多返回几条；不传默认 10，最大 100。要拿全量请配合 cursor 翻页，不要把 limit 调大到超过 100。').optional(),
    cursor: z.string().optional().describe('深度翻页游标：把上一次返回的 next_cursor **原样**传回来。'
        + '不要自己构造或修改它；换了过滤条件就必须丢掉旧游标从头开始。'),
    // REQ-3774 G-2 R8：聚合统计。
    summary_only: z.boolean().optional().describe('只要统计不要行：默认按状态、优先级统计；指定 group_by 时再返回组合计数，其余过滤条件照常生效，requirements 返回空数组。'
        + '回答"各状态多少条""按优先级分布"这类问题用它，不要把几百行拉回来自己数。'),
};

const requirementListSchema = z.object(requirementListInput).strict();

// listDate 统一给日期字段配上格式样例。
// 只写 "backend validates the accepted calendar format" 时，模型会拿
// 2026/07/01、07-01-2026、2026-7-1 之类去试，然后收到一句校验失败就放弃。
// 把格式和一个真样例写进 describe，是最省事的一道防线。
function listDate(meaning: string) {
    return isoDate.optional().describe(
        `${meaning}。格式 YYYY-MM-DD，例如 2026-07-01；区间的上限含当天整天。`
        + '先确认这个时间字段符合用户口径，再填写日期；不能只根据季度/月度等范围选字段。',
    );
}

@Injectable()
export class RequirementListTool implements McpTool {
    readonly name = 'codrive.requirement.list';
    readonly description = '查询用户权限内的需求摘要或分类汇总，先区分统计与明细意图。'
        + '明细 requirements[].summary 是需求管理页的独立「摘要」字段，可用 codrive.requirement.save 的 summary 更新。'
        + STATISTICS_TIME_HINT
        + '【统计】问数量、分布、分类汇总时传 summary_only=true，由数据库聚合，requirements为空；不要翻页拉明细或逐条读正文自己数。'
        + 'describe_statistics=true 单独调用可发现平台登记的字段、操作符和分组能力；用 filter 组合筛选，group_by 选择1至3个可分组字段。'
        + '复杂度L2/L3用complexities（不是P2/P3优先级）；当前流程状态用workflow_statuses。'
        + '一段时间内进入过某阶段用entered_stages，并按entered_workflow_status分组；不要求需求目前仍处于该阶段，同需求重复进入同阶段只计一次。'
        + '主导业务线lead_business与发起业务线initiator_business是不同口径，用户要两种时分别调用、分别出表；支持并发的调用方可并行执行这两个独立口径，但不要为提速自动拆空间，不能跨口径相加。按返回count_basis说明口径；total为跨组去重需求数，历史阶段计数不能直接相加。'
        + '统计不受明细limit影响；最多1000组，超过时明确报错，收窄维度，不以截断数据或明细抽样冒充全量统计。'
        + '【范围】指定单空间用space_id，多空间统计用space_ids；明确全平台/所有空间用all_visible_spaces=true，仍受权限限制。三者互斥。未指定范围时沿用当前页面空间。'
        + '【失败】统计超时即停止本轮自动重试，不拆空间、减维度或拉明细绕过；明确说明统计未完成，已有部分结果不能冒充全范围总数。'
        + '既有五组时间区间对应五个不同的字段，不能互相替代：'
        + 'updated_at_*＝更新时间；'
        + 'released_date_*＝页面上的「**发布时间**」，由「需求发布」节点下全部工作项的计划结束日汇总而来，是排期算出来的计划发布日；'
        + 'expected_go_live_*＝「预计上线时间」，是人工填写的计划值，很多需求根本没填；'
        + 'completed_at_*＝「完成时间」；released_at_*＝「实际发布时间」，发布真正完成后才有值。'
        + '**排发版/测试计划、问"哪些需求某周上线"，用的是 released_date_***——'
        + '那正是需求管理页筛选里的「发布时间」；换成 expected_go_live_* 会少掉一大半，因为那一列大多是空的。'
        + '所有日期都是 YYYY-MM-DD，例如 2026-07-01，上限含当天。'
        + '【明细】用户明确要“哪些需求/列出清单”时才返回行；可按用户、空间、状态、优先级、项目、可关联项目过滤。未传 limit 默认最近更新10条，单页最大100条。'
        + '只有明细清单需要完整列出时才翻页，不要把limit调大：'
        + '返回体里 next_cursor 非空就表示还有下一页，用**完全相同的过滤条件**加上 cursor=next_cursor 再调一次，'
        + '直到 next_cursor 为空；换了过滤条件必须丢掉旧游标重新开始。'
        + '返回体自带 total（匹配总数，不受 limit 与 cursor 影响）；'
        + 'summary_only不能与cursor同传。'
        + '需求相关的文件不在这里：产物用 codrive.requirement.artifacts 列清单、codrive.artifact.get 读正文；'
        + '动态区附件用 codrive.activity.list 找到条目再用 codrive.activity.attachment.get 取下载地址。';
    readonly inputSchema = requirementListInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = requirementListSchema.parse(args);
            const result = await this.agentApi.request(
                'POST',
                '/api/agent/requirements:search',
                // 不在这里硬塞默认 limit：默认值只由后端一处定义（agentRequirementListDefaultLimit），
                // 两边各写一个迟早会漂（REQ-3732 8.4）。
                input,
            );
            return toBackendReadToolResult(requirementListResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) {
                const failure = statisticsFailure(error, args.summary_only === true);
                return toToolResult(failure);
            }
            throw error;
        }
    }
}
