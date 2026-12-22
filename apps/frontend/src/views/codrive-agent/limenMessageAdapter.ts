import type { Message } from '@langchain/langgraph-sdk';
import type { ThinkingBlock, ThinkingStep } from './sse/agentStreamReducer';
import type { AgentEntityListItem } from '@/api/codriveAgentTypes';
import type { FileInMessage } from '@/hooks/useLimenThreadStream';
import { stripContextBlock } from '@/utils/pageContext';
import { stripMentionsBlock } from '@/utils/limenMentions';
import { stripAttachmentsBlock } from '@/utils/limenAttachments';
import { formatWriteConfirmationForDisplay, isWriteConfirmationPending } from '@/utils/limenInterrupt';

type AiToolCall = { id?: string; name: string; args?: Record<string, unknown> };
type ToolResultMessage = Message & { type: 'tool'; tool_call_id: string; status?: 'success' | 'error' };

export type LimenTimelineItem =
    | { type: 'user'; key: string; text: string; attachments?: FileInMessage[] }
    | {
          type: 'assistant';
          key: string;
          text: string;
          streaming: boolean;
          messageIndex?: number;
          entityList?: AgentEntityListItem[];
          mediaAnalysisFailed?: boolean;
      }
    | { type: 'thinking'; key: string; thinking: ThinkingBlock };

/**
 * limen 内建工具 view_media 失败时的固定文案前缀（2026-08-14 实测抓包核实，
 * 见任务清单 T10 图片理解排查记录）——工具捕获异常后仍以 status:"success"
 * 返回错误文本作为正常结果，不会被现有的 toolStatus==='error' 判定捕捉到，
 * 只能靠内容匹配。真实原因是 limen 侧 vision_model 兜底链路故障，不代表
 * Abee/Codriver 这边有问题，但要给用户一个独立于模型自由措辞之外、统一
 * 可控的友好提示，不能只指望模型每次都把话说清楚。
 */
const MEDIA_ANALYSIS_FAILURE_PATTERN = /^Error:\s*图片分析失败/;

/**
 * limen 看完图之后**以 human 角色回注**的一条说明，形如：
 *
 *     Here are the images you've viewed:
 *     - (加粗的沙箱路径) /mnt/user-data/uploads/iShot_....png (image/png)
 *
 * 注：原文里路径两侧有 markdown 加粗星号，这里不照抄——那串符号会提前闭合本块注释。
 *
 * 图片必须挂在 user 角色上模型才看得见，所以 harness 把它包成 human 消息塞回消息流。
 * 但它不是用户说的话：2026-09-20 pre 实测，这段英文连同沙箱内部路径被原样渲染成
 * **右对齐的用户气泡**（DOM 上落在 `flex w-full justify-end` 里，与真实用户消息同一条路径），
 * 用户看到的是"自己突然说了一句英文、还暴露了沙箱上传目录的路径"。
 *
 * 只按这段固定前缀匹配，不猜别的 human 消息：宁可漏掉一种没见过的变体，也不能把用户
 * 真说过的话吞掉。撇号有直引号和弯引号两种写法，都收。
 */
const VIEW_MEDIA_ECHO_PATTERN = /^Here are the images you['\u2019]ve viewed:/;

/**
 * T64（QC 实测坐实）：这里曾是 8——模型文本里说"展示最近更新的 10 条"、表格也确实列了
 * 10 行，但下方 EntityListBlock 的"展开全部（共 N 条）"却因为这个硬顶只拿到 8，两个数字
 * 对不上。EntityListBlock 自己已经有"默认收起只显示前 3 条、可展开"的折叠交互（防刷屏的
 * 活它已经在干），这里不该再叠一层更严格的静默截断——EntityListBlock 的"共 N 条"就是
 * entityList.length，只要这里不做静默丢弃，两个数字天然一致。放宽成 50 只是防极端场景
 * （模型一次性提及几十上百个编号）内存/渲染失控的兜底，不是常规体验阈值。
 */
const ENTITY_LIST_MAX_ITEMS = 50;

/** 深度遍历 tool 结果 JSON 的最大层级——工具返回都是浅结构，防御性设限即可。 */
const ENTITY_SCAN_MAX_DEPTH = 6;

type ScannedEntity = AgentEntityListItem & { code: string };

/**
 * T9-A1：从单条 tool 结果里收集需求/Bug 实体（{id, requirement_no|bug_no, title} 三元组）。
 * 旧链路的 entityList 由编排层服务端下发；limen 链路没有这个字段，改从 MCP 工具
 * 结果里提取——跳转目标仍然只来自 MCP 稳定 ID，不从模型文本里猜（与旧版原则一致）。
 */
function scanToolResultEntities(raw: string, sink: Map<string, ScannedEntity>): void {
    if (!raw || raw.length > 200_000) return;
    let parsed: unknown;
    try {
        parsed = JSON.parse(raw);
    } catch {
        return;
    }
    const visit = (node: unknown, depth: number): void => {
        if (depth > ENTITY_SCAN_MAX_DEPTH || node === null || typeof node !== 'object') return;
        if (Array.isArray(node)) {
            node.forEach((child) => visit(child, depth + 1));
            return;
        }
        const record = node as Record<string, unknown>;
        const id = typeof record.id === 'string' ? record.id.trim() : '';
        const title = typeof record.title === 'string' ? record.title.trim() : '';
        const requirementNo = typeof record.requirement_no === 'string' ? record.requirement_no.trim() : '';
        const bugNo = typeof record.bug_no === 'string' ? record.bug_no.trim() : '';
        // T119：节点/任务等子对象也带 requirement_no（如节点待办搜索行），但其自身 id 是
        // 节点 id 而非需求 id——曾把节点 id 当需求 id 生成跳转，点开必然"需求不存在"
        // （2026-08-27 实测：待办卡跳 requirementId=<节点id>）。凡对象带 requirement_id
        // 字段即视为挂在需求下的子对象，需求实体一律取 requirement_id / requirement_title；
        // bug 侧按同构规则防御（bug_id 优先）。
        // T119b（2026-08-27 实测修正）：requirement_node.search 的行不是扁平字段，而是嵌套
        // `requirement: { id, name }` 引用（agent-mcp read-result.ts stableObjectRef）——首版只认
        // 扁平 requirement_id，摸空后仍回落节点 id，线上复测原样复现。两种形态都要认。
        const nestedRequirement =
            record.requirement && typeof record.requirement === 'object' && !Array.isArray(record.requirement)
                ? (record.requirement as Record<string, unknown>)
                : undefined;
        const requirementId =
            (typeof record.requirement_id === 'string' ? record.requirement_id.trim() : '')
            || (typeof nestedRequirement?.id === 'string' ? nestedRequirement.id.trim() : '');
        const requirementTitle =
            (typeof record.requirement_title === 'string' ? record.requirement_title.trim() : '')
            || (typeof nestedRequirement?.name === 'string' ? nestedRequirement.name.trim() : '');
        const bugId = typeof record.bug_id === 'string' ? record.bug_id.trim() : '';
        const bugTitle = typeof record.bug_title === 'string' ? record.bug_title.trim() : '';
        const entityId = requirementNo ? (requirementId || id) : (bugId || id);
        const entityTitle = requirementNo
            ? (requirementId ? (requirementTitle || title) : title)
            : (bugId ? (bugTitle || title) : title);
        if (entityId && entityTitle && (requirementNo || bugNo)) {
            const code = requirementNo || bugNo;
            if (!sink.has(code)) {
                sink.set(code, {
                    type: requirementNo ? 'requirement' : 'bug',
                    id: entityId,
                    title: entityTitle,
                    subtitle: code,
                    routeKey: requirementNo ? 'requirement_detail' : 'bug_detail',
                    code,
                });
            }
        }
        Object.values(record).forEach((child) => visit(child, depth + 1));
    };
    visit(parsed, 0);
}

/** 只列 AI 文本里真正提到过编号的实体——受控展示，避免把查询结果全量刷成链接列表。 */
function pickMentionedEntities(
    text: string,
    pool: Map<string, ScannedEntity>,
    resolved?: ReadonlyMap<string, AgentEntityListItem>,
): AgentEntityListItem[] | undefined {
    if (pool.size === 0 && !resolved?.size) return undefined;
    const picked: AgentEntityListItem[] = [];
    const taken = new Set<string>();
    for (const [code, entity] of pool) {
        if (!text.includes(code)) continue;
        taken.add(code);
        picked.push({ type: entity.type, id: entity.id, title: entity.title, subtitle: entity.subtitle, routeKey: entity.routeKey });
        if (picked.length >= ENTITY_LIST_MAX_ITEMS) break;
    }
    // F25：主线程扫不到的编号，用回查补回来的实体兜底（subagent 建单场景）。
    // 同编号不重复添加——主线程那份是一手数据，优先。
    for (const [code, entity] of resolved ?? []) {
        if (picked.length >= ENTITY_LIST_MAX_ITEMS) break;
        if (taken.has(code) || !text.includes(code)) continue;
        taken.add(code);
        picked.push(entity);
    }
    return picked.length > 0 ? picked : undefined;
}

/** F25：主线程工具结果里已经捞到的编号——回查时用它跳过，省一次请求。 */
export function collectKnownEntityCodes(messages: readonly Message[]): Set<string> {
    return new Set(collectEntityItemsFromMessages(messages).keys());
}

/**
 * 从主线程 tool 结果扫出「编号 → 实体」映射（稳定 ID 来自 MCP，不从模型文本猜）。
 * 动态区 Abee 落库前用它把正文里的 BUG-/REQ- 写成可点 Markdown 链接。
 */
export function collectEntityItemsFromMessages(
    messages: readonly Message[],
): Map<string, AgentEntityListItem> {
    const pool = new Map<string, ScannedEntity>();
    for (const m of messages) {
        if (m.type !== 'tool') continue;
        const raw = typeof m.content === 'string' ? m.content : JSON.stringify(m.content);
        scanToolResultEntities(raw, pool);
    }
    const out = new Map<string, AgentEntityListItem>();
    for (const [code, entity] of pool) {
        out.set(code, {
            type: entity.type,
            id: entity.id,
            title: entity.title,
            subtitle: entity.subtitle,
            routeKey: entity.routeKey,
        });
    }
    return out;
}

/** LangGraph message.content 可以是纯文本，也可以是 content block 数组；只取文本块。 */
export function extractMessageText(content: Message['content']): string {
    if (typeof content === 'string') return content;
    if (!Array.isArray(content)) return '';
    return content
        .map((block) => {
            if (typeof block === 'string') return block;
            if (block && typeof block === 'object' && 'text' in block) {
                return String((block as { text: unknown }).text ?? '');
            }
            return '';
        })
        .join('');
}

/** codrive.* 工具名去掉 mcp 前缀，下划线转空格，便于阅读（不追求完美，够“日常读查”）。 */
function friendlyToolLabel(toolName: string): string {
    const marker = 'codrive_';
    const idx = toolName.lastIndexOf(marker);
    const short = idx >= 0 ? toolName.slice(idx + marker.length) : toolName;
    return short.replace(/_/g, ' ');
}

function toolStep(runId: string, tc: AiToolCall, result: ToolResultMessage | undefined, index: number): ThinkingStep {
    // T29：被写前确认门禁拦下的调用在 MCP 层是 isError，但它不是失败——什么都没写，
    // 只是在等用户点确认。显示成"失败"会让用户以为操作出错了，于是单列一个状态。
    const status = result === undefined
        ? 'running'
        : isWriteConfirmationPending((result as { content?: unknown }).content)
            ? 'awaiting_confirmation'
            : result.status === 'error' ? 'failed' : 'succeeded';
    return {
        id: tc.id || `${runId}-tool-${index}`,
        runId,
        kind: 'tool',
        text: `查询 ${friendlyToolLabel(tc.name)}`,
        toolName: tc.name,
        toolStatus: status,
        createdAt: new Date().toISOString(),
    };
}

/**
 * 把 LangGraph messages 投影成时间线：human→user 气泡；ai 消息的 tool_calls→
 * AgentThinkingBlock（复用 Abee 现有组件的"正在查询.../已完成N步"样式，工具结果按
 * tool_call_id 匹配后续的 tool 消息）；ai 消息的文本内容→assistant 气泡（走
 * AgentMessageText，markdown/表格/链接原生支持）。tool 消息本身不进时间线。
 */
/**
 * T89：多个连续的工具执行块（"已完成 · N 个处理步骤"）以及 thinking 与紧随其后的回复
 * 统一使用 Codrive V5 的 16px 间距；其余消息关系统一使用 24px 间距。
 * 与非 limen 链路 agentConversationTimeline.ts 的
 * resolveAgentConversationSpacingClass 是同一套判断思路，只是这里的 timeline 项类型不同
 * （'user'|'assistant'|'thinking' 三态，不是 message.role 那套）。
 */
export function resolveLimenTimelineSpacingClass(
    previous: LimenTimelineItem | null,
    current: LimenTimelineItem,
): string {
    if (!previous) return '';
    if (previous.type === 'thinking' && current.type === 'thinking') return 'mt-4';
    if (previous.type === 'thinking' && current.type === 'assistant') return 'mt-4';
    return 'mt-6';
}

/**
 * F25：`resolvedEntities` 是**按编号回查补回来的实体**（编号 → 实体）。批量建单改由
 * subagent 执行后主线程没有建单工具结果，本函数自己扫不到任何实体，回执里的编号点不动
 * （见 limenEntityResolve.ts）。补进来的项与主线程扫出来的同等对待——**都只用后端给的
 * 稳定 ID，不从模型文本猜 id**；同编号以主线程扫到的为准（那份是一手数据）。
 */
export function buildLimenTimeline(
    messages: Message[],
    isLoading: boolean,
    resolvedEntities?: ReadonlyMap<string, AgentEntityListItem>,
): LimenTimelineItem[] {
    const toolResultById = new Map<string, ToolResultMessage>();
    for (const m of messages) {
        if (m.type === 'tool') {
            const tm = m as ToolResultMessage;
            if (tm.tool_call_id) toolResultById.set(tm.tool_call_id, tm);
        }
    }

    const items: LimenTimelineItem[] = [];
    const lastIndex = messages.length - 1;
    // T9-A1：本轮（自上一条 human 起）工具结果里出现过的实体池；换轮清空。
    let roundEntityPool = new Map<string, ScannedEntity>();
    // T10：本轮最近一次 view_media 调用是否失败——按"最近一次"而非"曾经失败过"
    // 语义更新，重试成功后自动清除，避免已经看到图了还提示故障。
    let roundMediaAnalysisFailed = false;

    messages.forEach((m, index) => {
        const isLast = index === lastIndex;
        if (m.type === 'human') {
            const text = extractMessageText(m.content);
            // harness 看完图后回注的说明不是用户发言：整条跳过，**且必须在重置本轮状态之前**
            // ——它夹在一轮的中间，按 human 处理会把 roundEntityPool / roundMediaAnalysisFailed
            // 提前清掉，等于把这一轮劈成两轮。
            if (VIEW_MEDIA_ECHO_PATTERN.test(text.trimStart())) return;
            roundEntityPool = new Map();
            roundMediaAnalysisFailed = false;
            // T5：human 消息真实 content 可能带 <page_context> 前缀块（模型要看，用户不用看）。
            // T10：附件随 additional_kwargs.files 结构化携带，回显给用户看文件名即可。
            const files = (m as { additional_kwargs?: { files?: FileInMessage[] } }).additional_kwargs?.files;
            items.push({
                type: 'user',
                key: m.id ?? `human-${index}`,
                text: formatWriteConfirmationForDisplay(stripAttachmentsBlock(stripMentionsBlock(stripContextBlock(text)))),
                attachments: files && files.length > 0 ? files : undefined,
            });
            return;
        }
        if (m.type === 'tool') {
            scanToolResultEntities(extractMessageText(m.content), roundEntityPool);
            return;
        }
        if (m.type !== 'ai') return;

        const toolCalls = (m as { tool_calls?: AiToolCall[] }).tool_calls ?? [];
        if (toolCalls.length > 0) {
            const runId = m.id ?? `ai-${index}`;
            const results = toolCalls.map((tc) => (tc.id ? toolResultById.get(tc.id) : undefined));
            const allDone = results.every((r) => r !== undefined);
            toolCalls.forEach((tc, i) => {
                if (tc.name !== 'view_media') return;
                const result = results[i];
                if (!result) return;
                roundMediaAnalysisFailed = MEDIA_ANALYSIS_FAILURE_PATTERN.test(extractMessageText(result.content));
            });
            items.push({
                type: 'thinking',
                key: `${runId}-thinking`,
                thinking: {
                    runId,
                    status: allDone ? 'done' : 'running',
                    outcome: allDone ? 'completed' : undefined,
                    steps: toolCalls.map((tc, i) => toolStep(runId, tc, results[i], i)),
                    summary: allDone ? `已完成 ${toolCalls.length} 步` : '正在查询…',
                },
            });
        }

        // T62.1：纯空白文本（如模型偶发只吐了空格/换行）不产生气泡，也不该在下面
        // 折叠成一条空白的处理步骤——用 trim 后的判空，而不是原始字符串判空。
        const text = extractMessageText(m.content);
        // T106（插队bug：截图批量建需求完全无响应）：模型空转吐空文本、又没调任何工具时，
        // 之前这里什么都不 push，时间线一个元素都不新增，isLoading 正常结束、error 为空，
        // 用户看到的就是字面意义的"完全没反应"，连一句报错都没有。只在"这是最后一条消息
        // 且流已经真正结束"（不是 isLoading 中途、避免误判还在生成中的空文本）时兜底展示一条
        // 提示——这条规则与场景无关，普惠任何导致模型空转的情况，不止截图这一种。
        if (!text.trim() && isLast && !isLoading && toolCalls.length === 0) {
            items.push({
                type: 'assistant',
                key: m.id ?? `ai-empty-${index}`,
                text: '本轮未能生成有效回复，可能是没有可依据的信息，请重试或换个说法补充说明。',
                streaming: false,
            });
            return;
        }
        if (text.trim()) {
            items.push({
                type: 'assistant',
                key: m.id ?? `ai-text-${index}`,
                messageIndex: index,
                text,
                streaming: isLast && isLoading,
                entityList: pickMentionedEntities(text, roundEntityPool, resolvedEntities),
                mediaAnalysisFailed: roundMediaAnalysisFailed || undefined,
            });
        }
    });

    return foldNarrationIntoThinking(items);
}

/**
 * T62.1（Jory 点名，P0）：一轮回复（上一条 human 到下一条 human 之间）里，只有最后一条
 * assistant 文本是"正式回答"，之前出现过的 assistant 文本是模型的中间过程叙述（如"用户已
 * 确认，我用相同参数带上 confirm_token 重新提交。"），不该占用独立气泡——折进本轮最近的
 * AgentThinkingBlock 当一个叙述步骤，折叠区展开才看得到，字号比正文小一号（见
 * AgentThinkingBlock.tsx 的 StepRow）。
 *
 * 复用已有的 ThinkingStepKind 'thinking'（本来就是给"非工具步骤"用的，旧 orchestrator 链路
 * 的 progress 叙述步骤就是这个 kind），不新增枚举值——两条链路互斥（limen 开启时 orchestrator
 * 是死代码，见文件顶部 buildLimenTimeline 的模块注释），StepRow 已经按"非 tool kind 不显示
 * 状态徽标"处理，语义天然兼容。
 *
 * 边缘处理（对应 T62 任务清单）：
 * - 崩溃轮兜底：一轮只有 1 条 assistant 文本（无论是正常回答还是 run 中断前的最后一句）时
 *   不折叠，原样保留可见气泡——由"只折叠非最后一条"的规则自然满足，不需要额外分支。
 * - 流式中途：本函数每次都从当前 messages 全量重算，正在生成的最后一条文本天然就是
 *   "本轮最后一条"，本函数不需要感知 streaming 状态。
 * - 实体列表 / 图片分析失败提示：若某条本该被折叠的中间文本携带 entityList 或
 *   mediaAnalysisFailed，折叠区当前只是纯文本步骤、接不住这些结构化信息，为了不丢数据，
 *   这条不折叠，保持可见（"提升到可见层"，对应任务清单里两个选项之一）。
 */
function foldNarrationIntoThinking(items: LimenTimelineItem[]): LimenTimelineItem[] {
    const result: LimenTimelineItem[] = [];
    let i = 0;
    while (i < items.length) {
        if (items[i].type !== 'assistant' && items[i].type !== 'thinking') {
            result.push(items[i]);
            i += 1;
            continue;
        }
        let j = i;
        while (j < items.length && items[j].type !== 'user') j += 1;
        result.push(...foldRound(items.slice(i, j)));
        i = j;
    }
    return result;
}

function foldRound(roundItems: LimenTimelineItem[]): LimenTimelineItem[] {
    const assistantIndexes = roundItems
        .map((item, idx) => (item.type === 'assistant' ? idx : -1))
        .filter((idx) => idx >= 0);
    if (assistantIndexes.length <= 1) return roundItems;
    const lastAssistantIndex = assistantIndexes[assistantIndexes.length - 1];

    const output: LimenTimelineItem[] = [];
    let pendingThinkingIndex: number | null = null;

    roundItems.forEach((item, idx) => {
        if (item.type === 'thinking') {
            output.push(item);
            pendingThinkingIndex = output.length - 1;
            return;
        }
        const shouldFold = item.type === 'assistant'
            && idx !== lastAssistantIndex
            && !item.entityList
            && !item.mediaAnalysisFailed;
        if (!shouldFold) {
            output.push(item);
            return;
        }
        const narrationStep: ThinkingStep = {
            id: `${item.key}-narration`,
            runId: item.key,
            kind: 'thinking',
            text: item.text,
            createdAt: new Date().toISOString(),
        };
        if (pendingThinkingIndex === null) {
            const syntheticBlock: LimenTimelineItem = {
                type: 'thinking',
                key: `${item.key}-narration-wrap`,
                thinking: {
                    runId: item.key,
                    status: 'done',
                    outcome: 'completed',
                    steps: [narrationStep],
                    summary: '已完成 1 个处理步骤',
                },
            };
            output.push(syntheticBlock);
            pendingThinkingIndex = output.length - 1;
        } else {
            const block = output[pendingThinkingIndex] as Extract<LimenTimelineItem, { type: 'thinking' }>;
            const steps = [...block.thinking.steps, narrationStep];
            output[pendingThinkingIndex] = {
                ...block,
                thinking: {
                    ...block.thinking,
                    steps,
                    summary: block.thinking.status === 'running'
                        ? block.thinking.summary
                        : `已完成 ${steps.length} 个处理步骤`,
                },
            };
        }
    });

    return output;
}
