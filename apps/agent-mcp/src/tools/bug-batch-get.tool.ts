import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { bugBatchGetResult, toBackendReadToolResult } from './read-result';

const bugBatchGetInput = {
    import_batch_id: z.string().describe(
        'The import batch UUID of a historical bulk import, or the shortened prefix shown in the '
            + 'confirmation card/toast the user saw at creation time (T64 removed the old "导入批次" text from '
            + 'the Bug description — it is never there). A hex prefix of at least 8 characters is accepted — '
            + 'pass what the user actually has instead of asking them to find the full UUID. If the prefix '
            + 'matches more than one batch the backend returns the candidates so you can ask which one.',
    ),
};

@Injectable()
export class BugBatchGetTool implements McpTool {
    readonly name = 'codrive.bug.batch_get';
    readonly description = '按批次号召回整批 Bug（批量导入后用这个核对/汇报，不要用 codrive.bug.search 按批次号搜——'
        + 'bug 关键词搜索只匹配 id/标题/编号，从不搜描述，搜不到批次号）。返回创建时快照 + 每条 Bug 当前的实时状态'
        + '（状态/经办人等）合并视图；快照里有但现在查不到的（比如已被删除）会单独列在 missing_items。'
        + '批次号支持完整 UUID，也支持界面上被截断显示的 ≥8 位前缀，用户给的是哪种就传哪种。'
        + '**批次成员只能来自本工具的返回**：查不到就如实说查不到、或按返回的候选批次号追问用户，'
        + '绝不允许改用标题相似度、创建时间相近等方式自行拼凑一批 Bug 冒充该批次——那样凑出来的名单是错的。';
    readonly inputSchema = bugBatchGetInput;

    constructor(private readonly agentApi: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = z.object(bugBatchGetInput).strict().parse(args);
            const result = await this.agentApi.request(
                'GET',
                `/api/agent/bugs/batches/${encodeURIComponent(input.import_batch_id)}`,
            );
            return toBackendReadToolResult(
                bugBatchGetResult,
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
