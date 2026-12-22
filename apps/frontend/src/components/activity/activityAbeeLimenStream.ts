import type { Message } from '@langchain/langgraph-sdk';
import { extractMessageText } from '@/views/codrive-agent/limenMessageAdapter';
import {
    getPendingClarificationCard,
    getPendingWriteConfirmation,
    type ClarificationCardPayload,
    type WriteConfirmationCardPayload,
} from '@/utils/limenInterrupt';

/** LangGraph SDK 消息可能是 plain object，也可能是带 getType() 的 class instance。 */
export function resolveLimenMessageType(message: Message): string {
    const candidate = message as Message & { getType?: () => string; type?: string };
    if (typeof candidate.getType === 'function') {
        const kind = candidate.getType();
        if (kind === 'human' || kind === 'user') return 'human';
        if (kind === 'ai' || kind === 'assistant') return 'ai';
        if (kind === 'tool') return 'tool';
        return kind;
    }
    const raw = String(candidate.type ?? '');
    if (raw === 'user') return 'human';
    if (raw === 'assistant') return 'ai';
    return raw;
}

/** 最后一条 human 消息下标；动态区 @Abee 提交后 optimistic human 在末尾。 */
export function findLastHumanMessageIndex(messages: readonly Message[]): number {
    for (let index = messages.length - 1; index >= 0; index -= 1) {
        if (resolveLimenMessageType(messages[index]) === 'human') return index;
    }
    return 0;
}

/**
 * 本轮扫描起点：只用 submit/resume 记下的 baseline。
 * baseline 尚落在已加载区间外（刷新接回 hydrate 中）时返回 null——不能回退到
 *「当前列表最后一条 human」，否则会短暂扫到上一轮 AI 正文再被本轮覆盖。
 * 线程被 clear 缩短后的恢复见 resolveActivityAbeeBaselineAfterSettledShrink。
 */
export function resolveTurnStartIndex(
    messages: readonly Message[],
    baselineCount: number,
): number | null {
    if (baselineCount >= 0 && baselineCount < messages.length) {
        return baselineCount;
    }
    return null;
}

/**
 * 首次进入 loading 时是否上调 baseline。
 * - 只允许向前追上 optimistic human（submit 时 baseline 偏早）。
 * - 禁止在 hydrate 未完成时把 resume 快照里的 baseline 改小（否则闪上一轮文案）。
 */
export function resolveActivityAbeeBaselineAdvance(
    storedBaseline: number,
    messages: readonly Message[],
): number | null {
    if (messages.length === 0) return null;
    // 快照 baseline 仍大于已加载长度：继续等 hydrate，绝不能改成更早的 human。
    if (storedBaseline >= messages.length) return null;
    const lastHuman = findLastHumanMessageIndex(messages);
    if (lastHuman > storedBaseline) return lastHuman;
    return null;
}

/**
 * 流已结束且 baseline 仍越界（线程被 clear 缩短）时，落到当前最后一条 human。
 * 与 hydrate 中途区分：必须已经历过 loading 且当前不在 loading。
 */
export function resolveActivityAbeeBaselineAfterSettledShrink(
    storedBaseline: number,
    messages: readonly Message[],
    params: { isLoading: boolean; sawLoading: boolean },
): number | null {
    if (params.isLoading || !params.sawLoading) return null;
    if (messages.length === 0) return null;
    if (storedBaseline < messages.length) return null;
    return findLastHumanMessageIndex(messages);
}

/** limen 本轮（baseline 之后）最后一条非空 AI 文本，用作动态区流式卡片正文。 */
export function extractLatestAssistantTextAfterBaseline(
    messages: readonly Message[],
    baselineCount: number,
): string {
    const start = resolveTurnStartIndex(messages, baselineCount);
    if (start == null) return '';
    let latest = '';
    for (let index = start; index < messages.length; index += 1) {
        const message = messages[index];
        if (resolveLimenMessageType(message) !== 'ai') continue;
        const text = extractMessageText(message.content);
        if (text.trim()) latest = text;
    }
    return latest;
}

type AiToolCallRef = { id?: string };

function messageToolCalls(message: Message): AiToolCallRef[] {
    return (message as { tool_calls?: AiToolCallRef[] }).tool_calls ?? [];
}

function messageToolCallId(message: Message): string | undefined {
    const id = (message as { tool_call_id?: string }).tool_call_id;
    return typeof id === 'string' && id ? id : undefined;
}

/** content-block 里是否只有 thinking、尚无用户可见 text（extractMessageText 会得到空串）。 */
export function messageHasThinkingWithoutText(content: Message['content']): boolean {
    if (extractMessageText(content).trim()) return false;
    if (!Array.isArray(content)) return false;
    return content.some((block) => {
        if (!block || typeof block !== 'object') return false;
        const typed = block as { type?: unknown; thinking?: unknown };
        return typed.type === 'thinking' || typeof typed.thinking === 'string';
    });
}

/**
 * 本轮（baseline 之后）是否仍未收口——对齐悬浮窗 T106：有 tool_calls / 纯 thinking /
 * hydrate 未齐时都不能当成「空完成」。
 */
export function isActivityAbeeTurnStillOpen(
    messages: readonly Message[],
    baselineCount: number,
): boolean {
    if (messages.length === 0) return true;
    const start = resolveTurnStartIndex(messages, baselineCount);
    if (start == null) return true;

    const resultIds = new Set<string>();
    for (let index = start; index < messages.length; index += 1) {
        const message = messages[index];
        if (resolveLimenMessageType(message) !== 'tool') continue;
        const toolCallId = messageToolCallId(message);
        if (toolCallId) resultIds.add(toolCallId);
    }

    for (let index = start; index < messages.length; index += 1) {
        const message = messages[index];
        if (resolveLimenMessageType(message) !== 'ai') continue;
        for (const toolCall of messageToolCalls(message)) {
            if (toolCall.id && !resultIds.has(toolCall.id)) return true;
        }
    }

    const last = messages[messages.length - 1];
    if (!last) return true;
    // last 必须落在本轮；否则 baseline 之后没有新消息（仍在等）。
    if (messages.length - 1 < start) return true;

    const lastType = resolveLimenMessageType(last);
    if (lastType === 'tool') return true;
    if (lastType !== 'ai') return false;

    const text = extractMessageText(last.content).trim();
    if (text) return false;
    if (messageToolCalls(last).length > 0) return true;
    if (messageHasThinkingWithoutText(last.content)) return true;
    return false;
}

export type ActivityAbeeLimenTurnResolution =
    | { kind: 'streaming'; assistantText: string }
    | {
        kind: 'awaiting_user';
        assistantText: string;
        clarification: ClarificationCardPayload | null;
        writeConfirmation: WriteConfirmationCardPayload | null;
    }
    | { kind: 'complete'; assistantText: string };

/**
 * 动态区 Abee 本轮收尾判定：仍在加载 / 工具或 thinking 未收口 → streaming；
 * 加载结束但仍有澄清/写前确认卡 → awaiting_user（不得落库）；
 * 加载结束且无待确认卡 → complete（可落库）。
 */
export function resolveActivityAbeeLimenTurn(
    messages: readonly Message[],
    baselineCount: number,
    isLoading: boolean,
): ActivityAbeeLimenTurnResolution {
    const assistantText = extractLatestAssistantTextAfterBaseline(messages, baselineCount);
    if (isLoading) {
        return { kind: 'streaming', assistantText };
    }

    const list = messages as Message[];
    // 确认/澄清卡优先：末条常是 tool(CONFIRM_REQUIRED)，若先判 stillOpen 会永远卡在 streaming。
    const clarification = getPendingClarificationCard(list);
    const writeConfirmation = getPendingWriteConfirmation(list);
    if (clarification || writeConfirmation) {
        return {
            kind: 'awaiting_user',
            assistantText,
            clarification,
            writeConfirmation,
        };
    }

    if (isActivityAbeeTurnStillOpen(messages, baselineCount)) {
        return { kind: 'streaming', assistantText };
    }

    return { kind: 'complete', assistantText };
}

/** 仅在 complete 时把 Abee 回复写入动态 replies。 */
export function shouldPersistActivityAbeeReply(
    resolution: ActivityAbeeLimenTurnResolution,
): boolean {
    return resolution.kind === 'complete';
}

/**
 * 刷新接回后常见时序：先 adoptThreadId，messages 仍是 [] 且 isLoading=false。
 * 若此时把 sawLoading 预置 true，会立刻走进 complete+空文案 →「Abee 未返回有效内容」。
 * 本轮还没见过 loading、也还没有 AI 正文时，应继续等 hydrate / 重挂流，不要落库或报错。
 * 工具/thinking 未收口、messages 尚未灌入时同样 defer。
 */
export function shouldDeferActivityAbeeFinalize(params: {
    sawLoading: boolean;
    isLoading: boolean;
    assistantText: string;
    stillOpen?: boolean;
    messageCount?: number;
    baselinePastEnd?: boolean;
}): boolean {
    if (params.isLoading) return true;
    if (params.assistantText.trim()) return false;
    if (!params.sawLoading) return true;
    if (params.stillOpen) return true;
    if ((params.messageCount ?? -1) === 0) return true;
    if (params.baselinePastEnd) return true;
    return false;
}
