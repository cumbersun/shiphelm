import { Injectable, Optional } from '@nestjs/common';
import { z, ZodError } from 'zod';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { withConfirmToken } from './input-schema';
import { buildConfirmSummary, type SummaryLabels } from './confirmation/confirm-summary';
import { fromValidationError, toToolResult } from './result';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { AgentApiClient } from '../backend/agent-api-client.service';
import { confirmationDisplayFields } from './confirmation/display-names';

const SUMMARY_LABELS: SummaryLabels = [
    ['object_type', '对象类型'],
    ['object', '对象'],
    ['action', '操作'],
    ['chat', '目标群'],
    ['name', '群名'],
];

const saveLarkChatInput = {
    object_type: z.enum(['requirement', 'project']).describe('要给需求还是项目操作协作群。'),
    object: z.string().describe(
        '对象引用：需求给稳定 ID 或 REQ-XXXX 编号，项目给稳定 ID 或 PRJ-XXXX 编号（都接受只给数字）。',
    ),
    action: z.enum(['create', 'bind', 'rebind', 'unbind']).describe(
        'create=新建一个飞书群并绑定（**会真的建群并把该对象的参与人拉进去**）；'
            + 'bind=把一个已存在的群绑上来；rebind=换绑到另一个群（旧群不解散、不踢人）；'
            + 'unbind=解除绑定（**不可逆**，群本身不动，但这条需求/项目与它的关联会消失）。'
            + '动手前先用 codrive.lark_chat.get 读现状：已经绑好了还调 create，会多出一个群。',
    ),
    chat: z.string().optional().describe(
        '只在 bind / rebind 时给。**可以直接写群名**，不必去抄 oc_ 开头的群 ID——'
            + '服务端按名字精确匹配解析；同名有多个时会把候选列出来让用户挑，不会替他选。'
            + 'create 与 unbind 不接受这个参数，传了会被拒绝（那说明动作选错了）。',
    ),
    name: z.string().optional().describe(
        '只在 create 时给：新群的群名。留空按平台默认规则生成（对象编号 + 标题）。',
    ),
};

/**
 * 逐动作的参数搭配用**判别联合**表达，不用 refine。
 *
 * 两个理由：
 * 1. 工具层禁止写 `.refine/.superRefine`（authorization-boundary 守卫）——业务校验归后端，
 *    这条边界是刻意的。而"哪个动作配哪些参数"是**形状**不是业务策略，判别联合正是它的写法
 *    （save-requirement 的 legacyPatchSchema 同一招）。
 * 2. 这层校验必须在**确认门禁之前**。2026-09-22 test e2e 实测：只放后端时，
 *    `action=bind` 没给 chat 也会先发出一张确认卡，用户点了确认才发现参数错——白确认一次。
 *
 * 对外 inputSchema 仍是扁平形状（MCP 客户端看到的不变）；这个联合只用在 handle 的解析里。
 * 后端那份同样的校验保留作第二道防线——别的调用方不走工具层。
 */
const objectShape = {
    object_type: saveLarkChatInput.object_type,
    object: saveLarkChatInput.object,
};

const saveLarkChatSchema = z.discriminatedUnion('action', [
    z.object({ ...objectShape, action: z.literal('create'), name: saveLarkChatInput.name }).strict(),
    // chat 用 z.string().trim().nonempty()，与 input-schema 里 requiredStableId 同一写法。
    // 不用长度区间那类校验——那是 authorization-boundary 守卫明令禁止的本地业务校验。
    z.object({ ...objectShape, action: z.literal('bind'), chat: z.string().trim().nonempty() }).strict(),
    z.object({ ...objectShape, action: z.literal('rebind'), chat: z.string().trim().nonempty() }).strict(),
    z.object({ ...objectShape, action: z.literal('unbind') }).strict(),
]);

@Injectable()
export class SaveLarkChatTool implements McpTool {
    readonly name = 'codrive.lark_chat.save';
    readonly description = '维护需求 / 项目的飞书协作群：建群、绑定现有群、换绑、解绑。'
        + '**这些动作有真实的外部后果**——create 会在飞书建出一个群并拉人进去，'
        + 'unbind 不可逆。所以未显式预授权时，默认确认门禁启用则返回确认票，本次不写入；'
        + '把卡片原样给用户看、等他明确同意后带 confirm_token 原样重发。'
        + '成员同步、Abee 入群、群标签页这些都沿用平台自身的规则，与页面上点按钮完全一致。'
        + '调用前先用 codrive.lark_chat.get 读现状。';
    readonly inputSchema = withConfirmToken(saveLarkChatInput);

    constructor(private readonly executor: AgentWriteExecutor, @Optional() private readonly agentApi?: AgentApiClient) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = saveLarkChatSchema.parse(args);
            const { object, ...rest } = input;
            const resolved = await confirmationDisplayFields({ [`${input.object_type}_id`]: object }, this.agentApi);
            const display = { ...input, object: resolved[`${input.object_type}_id`] };
            return this.executor.execute({
                tool: this.name,
                target: { type: input.object_type, id: object },
                // wire 层的字段名是 object_id；工具对外叫 object，与 codrive.project.get
                // 的参数名一致，别让同一个东西在两个工具里叫两个名字。
                arguments: { ...rest, object_id: object },
                method: 'POST',
                path: '/api/agent/lark-chats',
                confirmSummary: buildConfirmSummary(larkChatActionTitle(input.action), display, SUMMARY_LABELS),
            });
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, saveLarkChatSchema));
            throw error;
        }
    }
}

/** 确认卡标题直接写清这次要干什么——"维护协作群"这种说法用户看不出后果。 */
function larkChatActionTitle(action: string): string {
    switch (action) {
        case 'create': return '新建协作群并拉人';
        case 'bind': return '绑定现有协作群';
        case 'rebind': return '换绑协作群';
        default: return '解除协作群绑定（不可逆）';
    }
}
