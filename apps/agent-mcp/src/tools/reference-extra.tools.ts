import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { workItemRef } from './input-schema';
import { iterationListResult, requirementArtifactsResult, toBackendReadToolResult } from './read-result';

const calendarWindow = z.object({
    from: z.string().date(), to: z.string().date(), keyword: z.string().optional(),
    source: z.enum(['manual', 'auto']).optional(),
}).strict();
const iterationListInput = {
    calendar: z.object({ week: calendarWindow, biweek: calendarWindow }).strict().optional()
        .describe('复现迭代管理页的单周和双周两栏，各有日期窗口、关键词和来源。'),
 id:z.string().optional().describe("按已知迭代UUID精确读取，不依赖年份；返回可用于.save的version。"),
    year: z.number().int().optional().describe('只看某一年的迭代，例如 2026；省略按当前年；已知ID可直接传id。'),
    // 取值来自 internal/iteration.NormalizeType，不是猜的：平台只认 week / biweek。
    iteration_type: z.enum(['week', 'biweek']).optional()
        .describe('迭代周期类型：week 单周迭代、biweek 双周迭代；省略则两类都返回。'),
    // REQ-3774 G-2：迭代本身只有整体起止，"研发到哪天、测试到哪天"落在迭代日历上。
    include_phases: z.boolean().optional()
        .describe('额外带出每个迭代的阶段起止（研发/测试/上线各到哪天）。'
            + '回答"这个迭代还剩几天开发时间"这类排期问题时需要它；默认不带，因为多数场景用不到。'),
};
const iterationListSchema = z.object(iterationListInput).strict();

@Injectable()
export class IterationListTool implements McpTool {
    readonly name = 'codrive.iteration.list';
    readonly description =
        '查询迭代（版本周期）清单，返回迭代 ID、名称、类型与起止日期。'
        + '需求和 Bug 上的 iteration_id 都要靠本工具翻译成人能看懂的迭代名；'
        + '要按迭代过滤需求/Bug，或在建单时指定迭代，也先用本工具换取迭代 ID，不要猜。'
        + '传 include_phases=true 还会带出每个迭代内部各阶段的起止日期。';
    readonly inputSchema = iterationListInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = iterationListSchema.parse(args);
            const result = await this.agentApi.request('POST', '/api/agent/iterations:search', input);
            return toBackendReadToolResult(iterationListResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, iterationListSchema));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}

const requirementArtifactsInput = {
    requirement_id: z.string()
        .describe('需求的稳定 ID，或直接给 REQ-XXXX 编号（也接受只给数字）。'),
    work_item_id: workItemRef.optional().describe('只看某个工作项下的产物：'
        + '稳定 ID 或 WI-123 编号（也接受只给数字）。'),
    artifact_type: z.string().optional().describe('按产物类型过滤；取值由后端裁定。'),
};
const requirementArtifactsSchema = z.object(requirementArtifactsInput).strict();

@Injectable()
export class RequirementArtifactsTool implements McpTool {
    readonly name = 'codrive.requirement.artifacts';
    readonly description =
        '列出需求下的产物文档（方案稿、PRD、测试报告、定稿文件等）：名称、类型、格式、大小、产出人。'
        + '**只返回清单不返回正文**——要读某份产物的内容，用返回的 id 调 codrive.artifact.get，'
        + '或用 codrive.context.search 检索。问"这个需求有哪些文档/产物"一律先用本工具，'
        + '不要拿 context.search 撞运气，撞不到会让你误以为没有。'
        // REQ-3732 8.5：同事问"需求的上下文附件怎么拿"时在这里卡住过——
        // 平台上"附件"其实分散在四处，哪个 describe 都没说全，模型只能挑一条撞。
        + '需求相关的文件分四处：**产物**（方案稿/PRD/测试报告等正式文档）用 codrive.requirement.artifacts 列清单、'
        + 'codrive.artifact.get 读正文；**动态区附件**（评论里随手传的图和文件）用 codrive.activity.list 找到那条动态、'
        + '再用 codrive.activity.attachment.get 换下载地址；**节点输入文档**用 codrive.requirement.context 传 node 并在 '
        + 'include_sections 里点名 node_documents；**需求描述正文里的图片**就在 codrive.requirement.context 的 description 里。'
        + '用户只说「附件」没说是哪一种时，先看产物、再看动态区附件，别只查一处就回答"没有"。';
    readonly inputSchema = requirementArtifactsInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = requirementArtifactsSchema.parse(args);
            const result = await this.agentApi.request('POST', '/api/agent/requirement-artifacts:search', input);
            return toBackendReadToolResult(requirementArtifactsResult, result, this.name);
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, requirementArtifactsSchema));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
