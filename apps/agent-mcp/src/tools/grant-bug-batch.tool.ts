import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import { getToolCallContext } from '../mcp/tool-call-context';
import { WriteConfirmationService } from './confirmation/write-confirmation.service';
import { withConfirmToken } from './input-schema';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { fromValidationError, succeeded, toToolResult } from './result';
import { BUG_CREATE_WIRE_TOOL } from './save-bug.tool';
import { REQUIREMENT_CREATE_WIRE_TOOL } from './save-requirement.tool';

/**
 * 批量建单的**一次性授权**（F25 起）。本工具自己一个字节都不写库。
 *
 * 覆盖 Bug 与需求两种对象：两边的痛点、结构、门禁行为完全同构，
 * 没有理由做成两个工具——多一个工具就多一份"模型选错"的风险，
 * 也多一处将来会漂移的重复逻辑。用 object_type 区分即可。
 *
 * 背景：批量建单原先靠模型一次生成 N 条完整记录的大 JSON，实测单次 491,370 tokens，
 * 撞过网关限流、中途失败整批重来。改造后由 subagent 逐条调 codrive.bug.save 执行，
 * 但 subagent 的工具池里没有 ask_user_input，**它没法自己向用户要确认**；
 * 而沿用单条票的话，用户建 20 条就要点 20 次确认。
 *
 * 所以把"确认"和"执行"拆开：**确认在主 agent 侧走本工具，一次性完成**——
 * 本工具照常过写前确认门禁（用户看到的还是那张熟悉的确认卡，且只看到这一张），
 * 确认通过后铸出一张**限次批次票**，主 agent 把它转给各 subagent 当 confirm_token 用。
 *
 * 门禁没有被放松：批次票只能由"已经真的通过一次确认"换来，且仍绑定工具、绑定用户、
 * 限定次数（= 本批条数）、沿用同一个 30 分钟有效期。多建一条就会被 CONFIRM_BATCH_EXHAUSTED 拦下。
 */

/** 与既有批量工具的 20 条上限保持一致——同一件事不能有两个上限。 */
const MAX_BATCH_ROWS = 20;

/**
 * 确认卡里标题的截断长度。**这是治「确认票指纹漂移」的关键**。
 *
 * 2026-09-01 回归实测（用例 C12）：表里有一条 506 字的超长标题，模型第一次调本工具拿票、
 * 第二次带票复调时要把这 506 字**一字不差再抄一遍**——抄错一个字符，指纹就对不上，
 * 票直接作废。实测后果不是「慢」，而是**反复重申授权 4 次、最终 run 中断、9 条一条没建成**。
 *
 * 所以这里对 title 做**服务端自动截断**（不是校验拒绝）：
 * - 指纹基于截断后的短标题算 → 模型第二次哪怕把后面抄错了，截断后仍是同一个值，**指纹照样对得上**；
 * - 校验拒绝的话，模型会陷入「传全长 → 被拒 → 再传 → 再被拒」，等于把问题换了个地方发作。
 *
 * 100 字的依据：需求手动创建表单本来就限制「标题最多 100 字」，有产品先例；
 * 确认卡一行放得下；模型复述 100 字出错的概率远低于 500 字。
 *
 * **注意：这里截断的只是「给用户看的确认卡 + 算指纹」用的标题。**
 * 真正落库的标题由 subagent 从任务清单文件里读原文，不受本截断影响。
 *
 * 残余风险（已知、可接受）：若模型连前 100 字都抄错，仍会漂移。要彻底根治需改成
 * 「grant 返回清单 ID，第二次只传 {list_id, confirm_token}」，本次按 Jory 拍板先用截断方案。
 */
const GRANT_TITLE_MAX = 100;

/**
 * 把一行的标题收敛成**确认卡上能看的短标题**。
 *
 * 定位：这是**兜底**，不是主路径。正常情况下模型自己就该给一个总结好的短标题
 * （见 rows 的 describe）；这里只负责"它没做到时，界面不至于被几百字撑爆、
 * 确认票不至于因为复述不一致而作废"。
 *
 * 收敛顺序（从"有意义"到"兜底"）：
 * 1. 折叠空白/换行——多行文本在确认卡里本来就是一行，先压平；
 * 2. 若首句（到第一个句末标点为止）已经够短，直接用首句——**这是最接近人写标题的形态**；
 * 3. 否则按长度切，尾部加省略号。
 *
 * 为什么是 transform 而不是校验拒绝：拒绝只会让模型反复重传，把问题挪个地方发作。
 */
function summarizeTitle(raw: string): string {
    const flat = raw.replace(/\s+/g, ' ').trim();
    if (flat.length <= GRANT_TITLE_MAX) return flat;
    const firstSentence = flat.split(/(?<=[。！？!?;；])/)[0]?.trim() ?? '';
    if (firstSentence && firstSentence.length <= GRANT_TITLE_MAX) return firstSentence;
    return `${flat.slice(0, GRANT_TITLE_MAX)}…`;
}

/** 对象类型 → 建单分支真正进入写执行器的 wire 名。票必须绑这个，不是 MCP 注册名。 */
const GRANT_TARGETS = {
    bug: { wireTool: BUG_CREATE_WIRE_TOOL, label: 'Bug', saveTool: 'codrive.bug.save' },
    requirement: { wireTool: REQUIREMENT_CREATE_WIRE_TOOL, label: '需求', saveTool: 'codrive.requirement.save' },
} as const;

/**
 * 一行的入参。**故意接受两种形态**：`{title}` 与裸字符串。
 *
 * 2026-09-01 实测：给 title 加了长 describe 之后，模型第一次直接传成了 `rows: ["标题1","标题2"]`，
 * 参数校验失败、白跑一轮。与其在提示词里再补一句"必须传对象"，不如让代码把两种形态都收下——
 * **能用代码消化的形状分歧，就不要拿去占模型的注意力。**
 */
const rowInput = z.union([
    z.object({ title: z.string() }).strict(),
    z.string().transform(title => ({ title })),
]).transform(row => ({ title: summarizeTitle(row.title) }));

const grantInput = {
    object_type: z.enum(['bug', 'requirement']).describe('本批建的是 bug 还是 requirement。'),
    rows: z.array(rowInput).describe(
        `本批清单（1-${MAX_BATCH_ROWS} 条），每条只给一个**你自己总结的简短标题**（不是正文原文照抄）。`
        + '完整标题、正文和其他字段在后续逐条创建时传入，不进这里。',
    ),
};

@Injectable()
export class GrantBugBatchTool implements McpTool {
    readonly name = 'codrive.bug.batch_grant';
    readonly description = '批量建单前的一次性授权（Bug 与需求通用，用 object_type 区分）：'
        + '把整批清单一次性给用户确认，换回一张批次票（batch_token）。'
        + '默认用法（用户明确预授权则使用公共预授权参数）：先不带 confirm_token 调一次，把返回的确认卡原样给用户看；用户同意后用**完全相同的参数**'
        + '再调一次并带上 confirm_token，这次会返回 batch_token。'
        + '获得 batch_token 后，逐条调用 codrive.bug.save（Bug）或 codrive.requirement.save（需求），'
        + '每条的 confirm_token 填同一个 batch_token，并按对应工具的参数要求传入完整建单内容。'
        + '汇总每条成功或失败的结果，不要重复创建已成功的条目。'
        + '若返回 batch_token 为 null，按回执说明直接逐条创建，不传 confirm_token。'
        + '本工具不写库、不建任何东西，只发授权；批次票限次（= rows 条数）、限本人、30 分钟内有效。';
    // 与所有写工具同款：confirm_token 由调用入口剥离，工具体看不到它。
    readonly inputSchema = withConfirmToken(grantInput);

    constructor(private readonly confirmation: WriteConfirmationService) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        const requestSchema = z.object(grantInput).strict();
        try {
            const { object_type: objectType, rows } = requestSchema.parse(args);
            const target = GRANT_TARGETS[objectType];

            // 门禁判定必须在铸票之前：没确认过就只会拿到确认卡，拿不到批次票。
            // 注意 args 要带上 object_type —— 它参与参数指纹，换个类型必须重新确认。
            const blocked = this.confirmation.inspect({
                tool: this.name,
                args: { object_type: objectType, rows },
                token: getToolCallContext()?.confirmToken,
                summary: {
                    action: `批量创建 ${rows.length} 条${target.label}`,
                    fields: rows.map((row, index) => ({
                        label: `第 ${index + 1} 条`,
                        value: row.title,
                    })),
                },
            });
            if (blocked) return toToolResult(blocked);

            // 绑的是**建单分支的 wire 名**（如 codrive.bug.create / codrive.requirement.create），
            // 不是 MCP 注册名 —— 门禁比对的是前者。绑错了票永远核销不掉，
            // 且门禁只会安静拒绝，从外面看像是 subagent 卡住（F25 实测在 Bug 侧栽过一次）。
            // 顺带这也让边界更紧：这张票只能新建，改不了既有对象（*.update 仍被拒）。
            const grant = this.confirmation.grantBatch({ grantTool: target.wireTool, size: rows.length });
            if (!grant) {
                // 门禁整体未启用（未配 MCP_WRITE_CONFIRM_SECRET）。此时 codrive.bug.save 本来就不查票，
                // 没必要也没办法发票；照常放行，让编排流程走下去，行为与门禁关闭时的其他工具一致。
                return toToolResult(succeeded({
                    batch_token: null,
                    granted_rows: rows.length,
                    expires_at: null,
                    note: `当前环境未启用写前确认门禁，无需批次票；调用 ${target.saveTool} 时不要填 confirm_token。`,
                }));
            }

            return toToolResult(succeeded({
                batch_token: grant.token,
                granted_rows: grant.size,
                expires_at: grant.expiresAt,
                note: `已授权本批 ${grant.size} 条${target.label}。逐条调用 ${target.saveTool}，`
                    + '每条的 confirm_token 填同一个 batch_token，并传入完整建单内容。'
                    + '这张票只够建这么多条，用尽后多出来的调用会被拒绝——不要再申请新票去补建，'
                    + '直接汇报本批结果即可。',
            }));
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, requestSchema));
            throw error;
        }
    }
}
