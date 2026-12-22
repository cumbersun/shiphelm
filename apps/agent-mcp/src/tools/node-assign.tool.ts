import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { AgentApiError } from '../backend/agent-api-error';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import type { McpEnvelope } from './result';
import { fromAgentApiError, fromValidationError, toToolResult } from './result';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { stableId, uniqueIdArray, withConfirmToken } from './input-schema';
import { confirmationDisplayFields } from './confirmation/display-names';

const nodeAssignInput = {
    requirement: stableId.describe(
        'Requirement owning the nodes. Accepts the stable ID, REQ-1234 or the bare number.',
    ),
    assignments: z.array(z.object({
        node: stableId.describe(
            'Node to reassign, given as its node_code (design_2, P3, start_1 …) or its stable ID. '
            + 'Read the codes from codrive.requirement.context; there is no global node number.',
        ),
        member_user_ids: uniqueIdArray().describe(
            'The complete member list this node should end up with. '
            + 'Existing members that are not in this array are removed — see the tool description.',
        ),
    })).describe('One entry per node. A single call can reassign several nodes of the same requirement.'),
};

const nodeAssignSchema = z.object(nodeAssignInput).strict();

/** 节点稳定 ID 的形状。用来判断入参给的是 ID 还是 node_code，不做业务校验。 */
const STABLE_ID_SHAPE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

interface RequirementContextNode {
    id?: unknown;
    code?: unknown;
    title?: unknown;
}

@Injectable()
export class NodeAssignTool implements McpTool {
    readonly name = 'codrive.node.assign';
    readonly description = '指派或改派需求节点的负责人（节点成员）。'
        // 这一句是本工具最关键的语义，PRD 明确要求写进 describe：不说清楚，
        // 模型极可能把它理解成"加一个人"，一次调用就把节点上原有的人全顶掉。
        + '**本工具整体替换该节点的成员列表，不是追加。**'
        + '调用前先用 codrive.requirement.context 读出该节点的现有成员，'
        + '把要保留的人和要新增的人一起放进 member_user_ids；只想加一个人时同样要把原有成员一并传入，'
        + '否则他们会被移除。传空数组表示清空该节点成员。'
        + '返回体里每个节点都带 before_member_user_ids，是改派前的成员，用它向用户复述这次到底顶掉了谁。'
        + '节点用 node_code（如 design_2、P3）指定即可，不需要节点的稳定 ID；'
        + 'member_user_ids 用 codrive.user.search 查到的现有用户 ID，不要凭姓名编造。'
        + '一次调用可以改派同一需求下的多个节点，不要为每个节点各调一次。';
    // T29：对外多声明一个 confirm_token（工具体看不到它，调用入口就摘走了）。
    readonly inputSchema = withConfirmToken(nodeAssignInput);

    constructor(
        private readonly executor: AgentWriteExecutor,
        private readonly agentApi: AgentApiClient,
    ) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = nodeAssignSchema.parse(args);
            const requirementRef = input.requirement.trim();

            const resolved = await this.resolveNodeIds(requirementRef, input.assignments.map((item) => item.node));
            if ('error' in resolved) return toToolResult(resolved.error);

            const assignments = input.assignments.map((item, index) => ({
                node_id: resolved.nodeIds[index],
                member_user_ids: item.member_user_ids,
            }));
            const requirementDisplay = await confirmationDisplayFields({ requirement_id: requirementRef }, this.agentApi);
            const assignmentDisplay = await Promise.all(assignments.map((item) =>
                confirmationDisplayFields(item, this.agentApi)));

            return this.executor.execute({
                tool: this.name,
                target: { type: 'requirement', id: requirementRef },
                arguments: { requirement_id: requirementRef, assignments },
                method: 'POST',
                path: `/api/agent/requirements/${encodeURIComponent(requirementRef)}/nodes:assign`,
                confirmSummary: {
                    action: `改派 ${assignments.length} 个节点的负责人（整体替换，不是追加）`,
                    fields: [
                        { label: '需求', value: String(requirementDisplay.requirement_id) },
                        ...input.assignments.map((item, index) => ({
                            label: `节点 ${String(assignmentDisplay[index].node_id)}`,
                            value: item.member_user_ids.length > 0
                                ? `成员整体替换为：${(assignmentDisplay[index].member_user_ids as string[]).join('、')}`
                                : '清空全部成员',
                        })),
                    ],
                },
            });
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, nodeAssignSchema));
            if (error instanceof AgentApiError) return toToolResult(fromAgentApiError(error));
            throw error;
        }
    }

    /**
     * 把入参里的节点引用统一成节点稳定 ID。
     *
     * 后端按稳定 ID 锁行，只认 ID；而模型手上自然拿到的是 node_code——节点没有全局编号，
     * 人和模型引用它的方式一直都是"需求 + node_code"。翻译放在工具层，等于把
     * "先读后写"这一步做实：读一次需求上下文，既拿到 ID，也让写错的 code 在写入之前就被挡住。
     *
     * 入参全是稳定 ID 时不发这次读请求——那条路本来就不需要翻译。
     */
    private async resolveNodeIds(
        requirementRef: string,
        nodeRefs: readonly string[],
    ): Promise<{ nodeIds: string[] } | { error: McpEnvelope }> {
        const refs = nodeRefs.map((ref) => ref.trim());
        if (refs.every((ref) => STABLE_ID_SHAPE.test(ref))) return { nodeIds: [...refs] };

        const context = await this.agentApi.request<{ nodes?: RequirementContextNode[] }>(
            'GET',
            `/api/agent/requirements/${encodeURIComponent(requirementRef)}/context`,
        );
        const nodes = Array.isArray(context?.nodes) ? context.nodes : [];
        const byCode = new Map<string, string>();
        const knownCodes: string[] = [];
        for (const node of nodes) {
            if (typeof node?.id !== 'string' || typeof node?.code !== 'string') continue;
            const code = node.code.trim();
            if (code === '') continue;
            byCode.set(code.toLowerCase(), node.id);
            knownCodes.push(code);
        }

        const nodeIds: string[] = [];
        const unknown: string[] = [];
        for (const ref of refs) {
            if (STABLE_ID_SHAPE.test(ref)) {
                nodeIds.push(ref);
                continue;
            }
            const matched = byCode.get(ref.toLowerCase());
            if (matched === undefined) {
                unknown.push(ref);
                continue;
            }
            nodeIds.push(matched);
        }
        if (unknown.length > 0) {
            // 报错要带上这个需求真实可用的 code 清单：只说"找不到"，模型只能再猜一次。
            return {
                error: {
                    ok: false,
                    status: 'failed',
                    result: null,
                    error: {
                        code: 'VALIDATION_FAILED',
                        message: `assignments.node 有 ${unknown.length} 个在该需求下找不到：${unknown.join('、')}`,
                        details: {
                            requirement: requirementRef,
                            unknown_nodes: unknown,
                            available_node_codes: knownCodes,
                        },
                    },
                },
            };
        }
        return { nodeIds };
    }
}
