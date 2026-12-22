import { Injectable } from '@nestjs/common';
import { getUserContext } from '../auth/user-context';
import { getToolCallContext } from '../mcp/tool-call-context';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import { ActionIdFactory } from './action-id';
import { fingerprintArguments } from './confirmation/pending-confirmation.store';
import type { ConfirmationSummary } from './confirmation/write-confirmation.service';
import { WriteConfirmationService } from './confirmation/write-confirmation.service';
import { buildConfirmSummary } from './confirmation/confirm-summary';
import { confirmationDisplayFields } from './confirmation/display-names';
import type { McpToolResult } from './mcp-tool.interface';
import { deliveryStatusUnknown, fromAgentApiError, toBackendWriteToolResult, toToolResult } from './result';

export interface AgentWriteRequest {
    tool: string;
    target: { type: string; id: string };
    arguments: Record<string, unknown>;
    method: 'POST' | 'PATCH' | 'DELETE';
    path: string;
    /** T29：用户确认票。模型第一次调用时没有，拿到待确认卡后再带上来。 */
    confirmToken?: string;
    /** T29：待确认卡上要展示给用户的字段摘要，由各写工具按自己的语义提供。 */
    confirmSummary?: ConfirmationSummary;
    /** Versioned commands require an operation receipt; HTTP success alone is insufficient. */
    requireResult?: boolean;
}

const AUTO_CONFIRM_ACTIONS: Record<string, string> = {
    'codrive.node.transition': '完成需求节点',
    'codrive.stage.advance': '推进需求阶段',
    'codrive.gate.pass': '通过验收节点',
    'codrive.bug.remind': '催办 Bug',
    'codrive.work_item.delete': '删除工作项',
    'codrive.project.requirements.link': '移动需求到项目',
};
const AUTO_CONFIRM_LABELS = [
    ['requirement_id', '需求'], ['requirement_ids', '需求'], ['project_id', '项目'],
    ['bug_id', 'Bug'], ['node_id', '节点'], ['work_item_id', '工作项'],
    ['transition', '操作'], ['decision', '决定'], ['phase_code', '阶段'],
    ['completion_note', '完成说明'], ['note', '备注'],
] as const;

@Injectable()
export class AgentWriteExecutor {
    constructor(
        private readonly api: AgentApiClient,
        private readonly ids: ActionIdFactory,
        private readonly confirmation: WriteConfirmationService,
    ) {}

    async execute<T>(request: AgentWriteRequest): Promise<McpToolResult> {
        let summary = request.confirmSummary;
        if (!summary && AUTO_CONFIRM_ACTIONS[request.tool]) {
            const { requirement_versions: _versions, ...visible } = request.arguments;
            summary = buildConfirmSummary(AUTO_CONFIRM_ACTIONS[request.tool],
                await confirmationDisplayFields(visible, this.api), AUTO_CONFIRM_LABELS);
        }
        // T29 写前确认门禁。收口在这里而不是各工具里：这是所有写工具唯一的出口，
        // 放在这一层就不依赖 13 个工具各自记得调用，将来新增写工具也自动被管住。
        // 必须在生成 action_id、发起后端请求之前——拦截意味着这次调用一个字节都没写出去。
        const gate = this.confirmation.inspectWithBatch({
            tool: request.tool,
            args: request.arguments,
            // 工具可以显式传（便于单测），正常运行时来自调用入口剥离出来的那份。
            token: request.confirmToken ?? getToolCallContext()?.confirmToken,
            summary,
            // 预授权的授权范围按写入目标界定。
            target: request.target,
        });
        if (gate.blocked) return toToolResult(gate.blocked);

        const actionId = this.ids.create();
        const context = getUserContext();
        const traceContext = {
            source_app: 'agent-mcp',
            ...(context?.clientId ? { mcp_client_id: context.clientId } : {}),
            ...(context?.runId ? { run_id: context.runId } : {}),
            // 本轮锚点：Lark worker 靠它回捞这一轮写了什么（REQ-5209 / 2.4）。
            ...(context?.turnId ? { turn_id: context.turnId } : {}),
            request_id: context?.requestId ?? 'unknown',
        };
        // T57（P0-2）：单条写工具在 backend 层完全没有 action_id 级幂等检查——同一份内容走两遍
        // 独立的确认流程（比如上一轮结果不明、新会话不记得 action_id）就会各自建出一条记录，
        // 已经用 mcp-stress.integration.spec.ts 实测复现过。这里对 {tool, arguments} 算一个内容
        // 指纹（复用 confirm_token 同一套 fingerprintArguments，不重新发明），backend 单条写逻辑
        // 命中同一 actor 之前的成功记录就原样重放。命中条件由 backend 按动作语义分族
        // （agentIdempotencyReplayPolicy）：创建类不限时间；改状态/转换/通知类只在配置的窗口内、
        // 且原记录之后该对象没被动过才重放——指派 A → 清空 → 再指派 A 这种同内容新意图必须真执行。
        // 批量工具已有 import_batch_id，这个字段对它们是无害的多余透传（backend 批量逻辑不读这个字段）。
        const idempotencyKey = fingerprintArguments({ tool: request.tool, arguments: request.arguments });

        try {
            const result = await this.api.request<T>(
                request.method,
                request.path,
                {
                    arguments: request.arguments,
                    mcp_context: {
                        action_id: actionId,
                        ...traceContext,
                        mcp_tool: request.tool,
                        idempotency_key: idempotencyKey,
                        ...(getToolCallContext()?.confirmationMode === 'preauthorized' ? {
                            confirmation_mode: 'preauthorized', authorization_note: getToolCallContext()?.authorizationNote,
                        } : {}),
                        // F28：本次写入属于哪一批、是不是整批最后一条。
                        // 用批次票当批次号——subagent 逐条建单时本来就带着它当 confirm_token，
                        // 不需要模型多传一个字段，也就不存在"模型忘了传"这种失败模式。
                        // backend 据此把逐条飞书通知压成整批一条汇总（F25 改成 subagent
                        // 逐条建单后，后端一次只看得到一条，逐条发就炸群）。
                        // 非批次调用这两个字段整体不出现，行为与改动前完全一致。
                        ...(gate.batch ? { batch_token: gate.batch.token, batch_final: gate.batch.final } : {}),
                    },
                },
                { actionId, deliveryMayHaveOccurred: true },
            );

            if ((result === null || result === undefined) && !request.requireResult) {
                return toToolResult({
                    ok: true,
                    status: 'succeeded',
                    action_id: actionId,
                    result: null,
                    result_ref: `/api/agent/actions/${actionId}/result`,
                    error: null,
                    change_records: [],
                });
            }

            return toBackendWriteToolResult(
                result,
                actionId,
                request.tool,
                deliveryStatusUnknown,
                { target: request.target, arguments: request.arguments },
            );
        } catch (error) {
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }
}
