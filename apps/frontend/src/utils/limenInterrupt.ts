import type { Message } from '@langchain/langgraph-sdk';

const ASK_USER_INPUT_TOOL_NAME = 'ask_user_input';

/** 用户点了"取消/跳过"时回填的续行文本，模型侧读到这句要停手、等下一步指示。逐字移植自 limen webui core/clarification.ts。 */
export const USER_DISMISS_CARD_MESSAGE = '[User dismissed — do not proceed, wait for next instruction]';

export type ClarificationQuestionType = 'single_select' | 'multi_select' | 'rank_priorities' | 'text_input';

export interface ClarificationQuestion {
    question: string;
    type: ClarificationQuestionType;
    options?: string[];
    placeholder?: string;
}

export interface ClarificationCardPayload {
    type: 'clarification_card';
    card_id: string;
    tool_call_id: string;
    questions: ClarificationQuestion[];
    clarification_type?: string;
    context?: string;
}

export interface ClarificationAnswer {
    question: string;
    selected?: string[];
    text?: string;
}

const VALID_QUESTION_TYPES: ClarificationQuestionType[] = ['single_select', 'multi_select', 'rank_priorities', 'text_input'];
const MAX_QUESTIONS = 4;
const MAX_OPTIONS = 6;

/**
 * 规范化 ask_user_input 工具调用里的原始 questions（模型输出，格式不保真）。
 * 移植自 limen webui core/clarification.ts 的 normalizeClarificationQuestions：
 * options 可能是纯字符串，也可能是 {label,value,...} 对象，统一取展示文案；
 * 题数/选项数超限直接截断；type 非法则退化为 single_select。
 */
export function normalizeClarificationQuestions(raw: unknown): ClarificationQuestion[] {
    if (!Array.isArray(raw)) return [];
    const normalized: ClarificationQuestion[] = [];
    for (const item of raw.slice(0, MAX_QUESTIONS)) {
        if (!item || typeof item !== 'object') continue;
        const record = item as Record<string, unknown>;
        const question = typeof record.question === 'string' ? record.question.trim() : '';
        if (!question) continue;
        const rawType = typeof record.type === 'string' ? record.type : '';
        const type = (VALID_QUESTION_TYPES as string[]).includes(rawType)
            ? (rawType as ClarificationQuestionType)
            : 'single_select';

        const options = normalizeOptions(record.options).slice(0, MAX_OPTIONS);
        const placeholder = typeof record.placeholder === 'string' ? record.placeholder : undefined;

        normalized.push({
            question,
            type,
            ...(options.length > 0 ? { options } : {}),
            ...(placeholder ? { placeholder } : {}),
        });
    }
    return normalized;
}

function normalizeOptions(raw: unknown): string[] {
    if (!Array.isArray(raw)) return [];
    return raw
        .map((opt) => {
            if (typeof opt === 'string') return opt;
            if (opt && typeof opt === 'object') {
                const record = opt as Record<string, unknown>;
                const label = record.label ?? record.value ?? record.text;
                return typeof label === 'string' ? label : '';
            }
            return '';
        })
        .map((s) => s.trim())
        .filter(Boolean);
}

/**
 * 把用户在卡片上的作答拼成续行文本发回给模型。移植自 limen webui
 * core/clarification.ts 的 formatClarificationAnswersToQA：跳过/空答案统一
 * 写"[No preference]"，保证模型能理解每一题都有明确回应（哪怕是弃权）。
 */
export function formatClarificationAnswersToQA(
    questions: ClarificationQuestion[],
    answers: ClarificationAnswer[],
): string {
    const byQuestion = new Map(answers.map((a) => [a.question, a]));
    const lines: string[] = [];
    for (const q of questions) {
        const answer = byQuestion.get(q.question);
        const text = answer?.text?.trim();
        const selected = answer?.selected?.filter(Boolean) ?? [];
        const value = text || (selected.length > 0 ? selected.join('、') : '');
        lines.push(`Q: ${q.question}`);
        lines.push(`A: ${value || '[No preference]'}`);
        lines.push('');
    }
    return lines.join('\n').trim();
}

/**
 * 从 messages 尾部判断是否存在「已发卡、尚未被后续 Human 闭合」的澄清卡，并从
 * tool_calls 重建规范化后的 payload。扫描逻辑（找最后一次 ask_user_input 工具
 * 调用，确认其后没有新的 human 消息）是通用 LangGraph 消息结构，非 limen 专属；
 * questions 规范化复用上面移植的 normalizeClarificationQuestions。
 */
export function getPendingClarificationCard(messages: Message[]): ClarificationCardPayload | null {
    const list = messages ?? [];
    let lastToolIdx = -1;
    let toolCallId: string | undefined;
    for (let i = list.length - 1; i >= 0; i--) {
        const m = list[i]!;
        if (m.type !== 'tool') continue;
        if ((m as { name?: string }).name !== ASK_USER_INPUT_TOOL_NAME) continue;
        const tcid = (m as { tool_call_id?: string }).tool_call_id;
        if (!tcid) continue;
        lastToolIdx = i;
        toolCallId = tcid;
        break;
    }
    if (lastToolIdx < 0 || !toolCallId) return null;

    for (let j = lastToolIdx + 1; j < list.length; j++) {
        if (list[j]!.type === 'human') return null;
    }

    for (let i = lastToolIdx - 1; i >= 0; i--) {
        const m = list[i]!;
        if (m.type !== 'ai') continue;
        const toolCalls = (
            m as { tool_calls?: { id?: string; name: string; args: Record<string, unknown> }[] }
        ).tool_calls;
        if (!toolCalls?.length) continue;
        const tc = toolCalls.find((t) => t.id === toolCallId && t.name === ASK_USER_INPUT_TOOL_NAME);
        if (!tc?.args) continue;
        const args = tc.args as {
            questions?: unknown;
            clarification_type?: string;
            context?: string;
        };
        const questions = normalizeClarificationQuestions(args.questions);
        if (questions.length === 0) return null;
        return {
            type: 'clarification_card',
            card_id: toolCallId,
            tool_call_id: toolCallId,
            questions,
            clarification_type: args.clarification_type,
            context: args.context,
        };
    }
    return null;
}

// ---- T29：写前确认卡 ----

/** agent-mcp 拦下未确认写操作时的错误码，见 apps/agent-mcp/src/tools/confirmation/。 */
const CONFIRM_REQUIRED_CODE = 'CONFIRM_REQUIRED';

export interface WriteConfirmationCardPayload {
    type: 'write_confirmation_card';
    card_id: string;
    tool: string;
    confirmToken: string;
    expiresAt?: string;
    summary?: { action: string; fields?: { label: string; value: string }[] };
}

/**
 * 用户点"确认执行"时回填的续行文本。要把 token 原样带回去，模型才能续行；
 * 同时明确"参数一个字都不要改"——参数漂移会被服务端拒掉，那种失败对用户没有意义。
 */
export function formatWriteConfirmationApproval(payload: WriteConfirmationCardPayload): string {
    return `[用户已确认执行] 请用与刚才**完全相同**的参数重新调用一次 ${payload.tool}，`
        + `并把 confirm_token 原样填成：${payload.confirmToken}`;
}

/** The generated execution instruction is private to the confirmation flow. */
export function formatWriteConfirmationForDisplay(text: string): string {
    return /^\[用户已确认执行\] 请用与刚才\*\*完全相同\*\*的参数重新调用一次 [\w.-]+，并把 confirm_token 原样填成：\S+$/.test(text)
        ? '已确认执行'
        : text;
}

/**
 * 从 messages 尾部找出「已拦下、尚未被后续 Human 闭合」的待确认写操作。
 * 扫描思路与上面的澄清卡一致：找最后一条命中的 tool 消息，确认它后面没有新的 human 消息。
 *
 * 容错取值：工具返回内容是 JSON 字符串，解析失败、字段缺失、token 不是字符串一律当作
 * "没有待确认卡"处理，绝不让一条格式异常的消息把整个对话面板卡住。
 */
export function getPendingWriteConfirmation(messages: Message[]): WriteConfirmationCardPayload | null {
    const list = messages ?? [];
    for (let i = list.length - 1; i >= 0; i--) {
        const m = list[i]!;
        if (m.type === 'human') return null;
        if (m.type !== 'tool') continue;
        const parsed = parseConfirmationEnvelope((m as { content?: unknown }).content);
        if (!parsed) continue;
        const cardId = (m as { tool_call_id?: string }).tool_call_id ?? `${i}`;
        return { ...parsed, card_id: cardId };
    }
    return null;
}

/** 这条工具结果是不是"被确认门禁拦下"——时间线要显示成待确认而不是失败。 */
export function isWriteConfirmationPending(content: unknown): boolean {
    return parseConfirmationEnvelope(content) !== null;
}

/** 工具 content 可能是 JSON 字符串、content-block 数组，或已解析的 object。 */
function coerceToolContentToEnvelope(content: unknown): unknown {
    if (content && typeof content === 'object' && !Array.isArray(content)) {
        return content;
    }
    const text = typeof content === 'string'
        ? content
        : Array.isArray(content)
            ? content.map((part) => (typeof part === 'string' ? part : (part as { text?: string })?.text ?? '')).join('')
            : '';
    if (!text) return null;
    try {
        return JSON.parse(text);
    } catch {
        return null;
    }
}

/**
 * 取 CONFIRM_REQUIRED 的 error 节点。
 * - 旧信封：顶层 `error`
 * - limen/MCP 包装：`{ code: MCP_TOOL_ERROR, message: { error } }`
 * - limen 现网形态（2026-09-07 test/pre 线程 state 实测）：`message` 是**再序列化一次的 JSON 字符串**
 *   `{ code: MCP_TOOL_ERROR, message: "{\"ok\":false,...,\"error\":{...}}" }`——此前只认对象形态，
 *   字符串直接返回 null，悬浮窗与评论区都拿不到服务端确认卡（连同 summary 逐字段摘要），
 *   只能靠模型转述，模型漏掉"描述"一行时用户就看不见误填。
 */
function extractConfirmRequiredError(envelope: unknown): { code?: unknown; details?: unknown } | null {
    if (!envelope || typeof envelope !== 'object') return null;
    const root = envelope as Record<string, unknown>;
    const top = root.error;
    if (top && typeof top === 'object') {
        return top as { code?: unknown; details?: unknown };
    }
    let message = root.message;
    if (typeof message === 'string') {
        const trimmed = message.trim();
        if (!trimmed.startsWith('{')) return null;
        try {
            message = JSON.parse(trimmed);
        } catch {
            return null;
        }
    }
    if (message && typeof message === 'object') {
        const nested = (message as Record<string, unknown>).error;
        if (nested && typeof nested === 'object') {
            return nested as { code?: unknown; details?: unknown };
        }
    }
    return null;
}

function parseConfirmationEnvelope(content: unknown): Omit<WriteConfirmationCardPayload, 'card_id'> | null {
    // 快路径：字符串/数组先看有没有码，避免对无关大包做 JSON.parse。
    if (typeof content === 'string' || Array.isArray(content)) {
        const preview = typeof content === 'string'
            ? content
            : content.map((part) => (typeof part === 'string' ? part : (part as { text?: string })?.text ?? '')).join('');
        if (!preview.includes(CONFIRM_REQUIRED_CODE)) return null;
    } else if (content && typeof content === 'object') {
        // object 形态用序列化探测码；没有码就不是确认卡。
        try {
            if (!JSON.stringify(content).includes(CONFIRM_REQUIRED_CODE)) return null;
        } catch {
            return null;
        }
    } else {
        return null;
    }

    const envelope = coerceToolContentToEnvelope(content);
    const error = extractConfirmRequiredError(envelope);
    if (!error || error.code !== CONFIRM_REQUIRED_CODE) return null;
    const details = error.details as Record<string, unknown> | undefined;
    const token = details?.confirm_token;
    const tool = details?.tool;
    if (typeof token !== 'string' || !token || typeof tool !== 'string' || !tool) return null;

    return {
        type: 'write_confirmation_card',
        tool,
        confirmToken: token,
        ...(typeof details?.expires_at === 'string' ? { expiresAt: details.expires_at } : {}),
        ...(isSummary(details?.summary) ? { summary: details.summary } : {}),
    };
}

function isSummary(value: unknown): value is { action: string; fields?: { label: string; value: string }[] } {
    if (!value || typeof value !== 'object') return false;
    const candidate = value as { action?: unknown; fields?: unknown };
    if (typeof candidate.action !== 'string') return false;
    if (candidate.fields === undefined) return true;
    return Array.isArray(candidate.fields)
        && candidate.fields.every((f) => f && typeof (f as { label?: unknown }).label === 'string'
            && typeof (f as { value?: unknown }).value === 'string');
}
