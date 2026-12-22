import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { requirementBatchGetResult, toBackendReadToolResult } from './read-result';

/**
 * T28：需求侧的批次召回，补齐 T22 留下的缺口——批量建需求一直没有对应的 batch_get，
 * 导入完就再也没有程序化找回整批的手段（Bug 侧从 T21 起就有）。
 * 需求表没有 auto_source 列，批次号不写入描述正文（T99 已删除那行噪音标记），
 * 召回只能走创建时的审计快照。
 */
const requirementBatchGetInput = {
    import_batch_id: z.string().describe(
        'The import batch UUID of a historical bulk import, or the shortened prefix shown in the '
            + 'confirmation card/toast the user saw at creation time. A hex prefix of at least 8 characters is '
            + 'accepted — pass what the user actually has instead of asking them to find the full UUID. If the '
            + 'prefix matches more than one batch the backend returns the candidates so you can ask which one.',
    ),
};

@Injectable()
export class RequirementBatchGetTool implements McpTool {
    readonly name = 'codrive.requirement.batch_get';
    readonly description = '按批次号召回整批需求（批量导入后用这个核对/汇报）。返回创建时快照 + 每条需求当前的'
        + '实时状态（状态/优先级/所处阶段）合并视图；快照里有但现在查不到的（比如已被删除）单独列在 missing_items。'
        + '批次号支持完整 UUID，也支持界面上被截断显示的 ≥8 位前缀，用户给的是哪种就传哪种。'
        + '**批次成员只能来自本工具的返回**：查不到就如实说查不到、或按返回的候选批次号追问用户，'
        + '绝不允许改用标题相似度、创建时间相近等方式自行拼凑一批需求冒充该批次——那样凑出来的名单是错的。'
        + '注意 codrive.requirement.list 的关键词过滤不搜描述正文，用它按批次号找必然是 0 结果。';
    readonly inputSchema = requirementBatchGetInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = z.object(requirementBatchGetInput).strict().parse(args);
            const result = await this.agentApi.request(
                'GET',
                `/api/agent/requirements/batches/${encodeURIComponent(input.import_batch_id)}`,
            );
            return toBackendReadToolResult(
                requirementBatchGetResult,
                result,
                this.name,
                // 后端按前缀命中时回的是完整 UUID，这里按前缀比对，否则前缀召回会被自己的回声校验拦掉。
                (value) => value.import_batch_id.toLowerCase().startsWith(input.import_batch_id.trim().toLowerCase()),
            );
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
