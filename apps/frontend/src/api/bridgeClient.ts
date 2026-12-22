// 已下线 Topic 的兼容边界：保留旧组件所需类型，连接始终不可用且不发起本机请求。
// 旧页面与 store 的整体删除属于后续清理。
import { topicApi, type ConvMsg, type TopicPlan, type TurnSpec } from './topicApi';

export class BridgeUnavailableError extends Error {
    constructor() {
        super('旧协作功能已下线，请使用当前本地对话');
        this.name = 'BridgeUnavailableError';
    }
}

interface BridgeConn {
    baseUrl: string;
    token: string;
}

const activeRounds = new Map<
    string,
    {
        controller: AbortController;
        sessionIds: Set<string>;
    }
>();

const roundKey = (topicId: string, roundId: string) => `${topicId}:${roundId}`;
const CHOICES_BLOCK = /```choices[^\n]*\n([\s\S]*?)```/g;

function firstChoiceBlock(content: string): Record<string, unknown> | null {
    if (!content || !content.includes('```choices')) return null;
    CHOICES_BLOCK.lastIndex = 0;
    let match: RegExpExecArray | null;
    while ((match = CHOICES_BLOCK.exec(content)) !== null) {
        try {
            const parsed = JSON.parse(match[1].trim());
            if (parsed && typeof parsed === 'object' && Array.isArray((parsed as { options?: unknown }).options)) {
                return parsed as Record<string, unknown>;
            }
        } catch {
            /* ignore invalid choice block */
        }
    }
    return null;
}

async function pauseForChoice(
    topicId: string,
    roundId: string,
    result: { messageId: string; text: string },
    turn: TurnSpec,
    remainingTurns: TurnSpec[],
): Promise<boolean> {
    const choices = firstChoiceBlock(result.text);
    if (!choices || remainingTurns.length === 0) return false;
    await topicApi.pauseRound(roundId, {
        topicId,
        waitingMessageId: result.messageId,
        waitingAgentId: turn.agentId,
        choices,
        remainingTurns,
    });
    return true;
}

// 依赖拓扑排序：把带 dependsOn 的 turns 排成可串行执行的顺序（保持原顺序为稳定 tiebreak）。
// 依赖成环 / 指向不存在的 agent 时强制取队首推进，避免死锁。用于顺序接力模式真正串行化（方案1）。
function topoOrderTurns(turns: TurnSpec[]): TurnSpec[] {
    const ids = new Set(turns.map((t) => t.agentId));
    const done = new Set<string>();
    const out: TurnSpec[] = [];
    let remaining = [...turns];
    while (remaining.length > 0) {
        const idx = remaining.findIndex((t) => (t.dependsOn ?? []).every((d) => done.has(d) || !ids.has(d)));
        const next = idx >= 0 ? remaining[idx] : remaining[0];
        remaining = remaining.filter((t) => t !== next);
        out.push(next);
        done.add(next.agentId);
    }
    return out;
}

function resolveBridge(): BridgeConn | null {
    // Topic and the local Bridge have been retired; never probe a stale service.
    return null;
}

export function isBridgeAvailable(): boolean {
    return resolveBridge() !== null;
}

/** 本机 bridge 连接信息（baseUrl + token），供 dev/terminal 客户端复用。服务退役后始终返回 null。 */
export function getBridgeConn(): { baseUrl: string; token: string } | null {
    return resolveBridge();
}

/** 单个 Provider 的探活结果（对齐 bridge `GET /v1/topic/providers`）。 */
export interface ProviderProbe {
    ok: boolean;
    version?: string;
    error?: string;
    defaultModel?: string;
    defaultModelSource?: 'configured' | 'fallback';
    models?: { value: string; label: string; aliases?: string[] }[];
    /** CLI 已安装但未登录 / 凭证失效（区别于"未安装"）；UI 提示"去登录"而非"去安装"。 */
    needsAuth?: boolean;
    /**
     * 失败原因判别：
     *  - "not_found"  ：PATH / 常见位置都找不到可执行文件 → 提示去安装；
     *  - "exec_error" ：找到了但跑不起来（环境/权限/PATH 异常）→ 提示检查环境或重装；
     *  - "needs_auth" ：已安装未登录 → 提示去登录（与 needsAuth 同义）。
     */
    code?: 'not_found' | 'exec_error' | 'needs_auth';
}

/**
 * 探测本机各 AI Provider CLI 是否可用（claude / codex / cursor）。
 * 直连本机 bridge 的 `/v1/topic/providers`；bridge 未连接时抛错，由调用方降级提示。
 */
export async function probeProviders(): Promise<Record<string, ProviderProbe>> {
    const data = await bridgeJson<{ providers: Record<string, ProviderProbe> }>('/v1/topic/providers');
    return data.providers ?? {};
}

/**
 * 调用本机 bridge 把一段文本翻译成目标语言（默认简体中文），保留 Markdown 结构。
 * 复用 `/v1/translate/markdown`（单 turn、无工具）；供「思考过程一键翻译」等本地 AI 轻任务复用。
 */
export async function translateMarkdown(text: string, targetLang = '简体中文'): Promise<string> {
    const data = await bridgeJson<{ text?: string }>('/v1/translate/markdown', {
        method: 'POST',
        body: JSON.stringify({ text, targetLang }),
    });
    return data.text ?? '';
}

/** 自治任务：让本机 AI 根据目标生成可验收的验收标准（单 turn、无工具）。返回字符串数组。 */
export async function suggestAcceptance(goal: string, provider?: string, context?: string): Promise<string[]> {
    try {
        const data = await bridgeJson<{ criteria?: string[] }>('/v1/topic/suggest-acceptance', {
            method: 'POST',
            body: JSON.stringify({ goal, provider, context }),
        });
        return data.criteria?.filter(Boolean) ?? [];
    } catch (err) {
        console.warn('[topic] suggest-acceptance bridge fallback', err);
        return fallbackAcceptanceCriteria(goal, context);
    }
}

function fallbackAcceptanceCriteria(goal: string, context?: string): string[] {
    const target = goal.trim().replace(/\s+/g, ' ');
    const hasCodeContext = /apps\/|src\/|代码|接口|组件|页面|后端|前端|API|api/i.test(`${goal} ${context ?? ''}`);
    const criteria = [
        `围绕“${target || '目标'}”产出完整结果，覆盖背景、核心方案、关键结论和后续动作`,
        '内容与已知上下文保持一致，不引入未经验证的事实、接口或实现细节',
        '输出结构清晰，可被读者直接用于评审、执行或继续迭代',
    ];
    if (hasCodeContext) {
        criteria.splice(1, 0, '涉及代码或接口时需说明影响范围，并与现有实现保持一致');
    }
    criteria.push('最终交付物应明确列出未解决问题、风险点或需要人工确认的事项');
    return criteria.slice(0, 5);
}

/** 通用 bridge JSON 请求（带 bearer）。桌面端不可用时抛 BridgeUnavailableError。 */
export async function bridgeJson<T>(path: string, init?: RequestInit): Promise<T> {
    const conn = resolveBridge();
    if (!conn) throw new BridgeUnavailableError();
    const res = await bridgeFetch(conn, path, init ?? { method: 'GET' });
    if (!res.ok) {
        let msg = `bridge ${res.status}`;
        try {
            const j = (await res.json()) as { message?: string; error?: string };
            msg = j.message || j.error || msg;
        } catch {
            /* ignore */
        }
        throw new Error(msg);
    }
    return (await res.json()) as T;
}

async function bridgeFetch(conn: BridgeConn, path: string, init: RequestInit): Promise<Response> {
    const headers = new Headers(init.headers);
    if (conn.token) headers.set('Authorization', `Bearer ${conn.token}`);
    headers.set('Content-Type', 'application/json');
    return fetch(`${conn.baseUrl}${path}`, { ...init, headers });
}

// 归一化：bridge 事件 → 后端 ingest 事件 schema。
function normalize(ev: Record<string, unknown>): Record<string, unknown> | null {
    const type = ev.type as string;
    switch (type) {
        case 'message.delta':
            return { type, delta: ev.textDelta ?? '' };
        case 'message.thinking_delta':
            return { type, delta: ev.thinkingDelta ?? '' };
        case 'message.tool_use': {
            const tool = (ev.tool ?? {}) as { toolUseId?: string; name?: string; input?: unknown };
            return { type, toolUseId: tool.toolUseId, name: tool.name, input: tool.input };
        }
        case 'message.tool_result': {
            const result = (ev.result ?? {}) as { isError?: boolean; preview?: string };
            return { type, toolUseId: ev.toolUseId, isError: !!result.isError, preview: result.preview ?? '' };
        }
        case 'claude_session':
            return { type, claudeSessionId: ev.claudeSessionId };
        case 'message.complete': {
            const meta = (ev.meta ?? {}) as { costUSD?: number; durationMs?: number; usage?: { input?: number; output?: number } };
            return {
                type,
                // 权威全文回灌：云端据此覆盖增量拼接的正文，自愈丢帧/重试重复（对齐 Pilot）。
                content: (ev.content as string) ?? '',
                costUSD: meta.costUSD ?? 0,
                durationMs: meta.durationMs ?? 0,
                inputTokens: meta.usage?.input ?? 0,
                outputTokens: meta.usage?.output ?? 0,
            };
        }
        case 'message.failed':
            return { type, error: ev.error ?? 'failed', aborted: ev.error === '已中止' };
        case 'heartbeat':
            return { type };
        default:
            return null;
    }
}

// 消费一个 bridge agent-turn 的 SSE 流：
//  - 主路径（丝滑）：每条事件**立即**用 onLocalEvent 渲染到本地 store，零云端往返。
//  - 副路径（异步持久化）：归一化后在后台批量回灌云端（落 Mongo + 广播给其他观察者），不阻塞渲染。
async function consumeTurn(
    conn: BridgeConn,
    topicId: string,
    roundId: string,
    messageId: string,
    sessionId: string,
    signal: AbortSignal,
    hooks?: LocalRenderHooks,
): Promise<string> {
    const res = await bridgeFetch(conn, `/v1/topic/agent-turn/sessions/${sessionId}/stream`, {
        method: 'GET',
        headers: { Accept: 'text/event-stream' },
        signal,
    });
    if (!res.body) return '';
    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    let buf = '';
    let batch: Record<string, unknown>[] = [];
    // 收集本 turn 最终正文（供多 agent 协作的上游承接 + 主持人整合使用）。
    let finalText = '';
    // 回灌失败会导致云端缺这批事件（delta 缺字 / 永远收不到 complete）。带重试，失败退回队头，绝不静默丢弃。
    const flush = async () => {
        if (batch.length === 0) return;
        const events = batch;
        batch = [];
        for (let attempt = 0; attempt < 3; attempt++) {
            try {
                await topicApi.ingestEvents(roundId, messageId, { topicId, events });
                return;
            } catch {
                if (signal.aborted) return;
                await new Promise((r) => setTimeout(r, 300 * (attempt + 1)));
            }
        }
        batch = [...events, ...batch];
    };
    // 后台串行 flush 链：不阻塞读取/渲染主循环（持久化彻底异步化）。
    let flushChain: Promise<void> = Promise.resolve();
    const scheduleFlush = () => {
        flushChain = flushChain.then(flush);
    };
    for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        buf += decoder.decode(value, { stream: true });
        let idx: number;
        while ((idx = buf.indexOf('\n\n')) >= 0) {
            const frame = buf.slice(0, idx);
            buf = buf.slice(idx + 2);
            const line = frame.split('\n').find((l) => l.startsWith('data:'));
            if (!line) continue;
            let parsed: Record<string, unknown>;
            try {
                parsed = JSON.parse(line.slice(5).trim());
            } catch {
                continue;
            }
            // artifact 事件不走 ingest：直接调云端登记 HTML 产物（落 Mongo + 广播 artifact.created → 消息内联卡片）。
            if (parsed.type === 'artifact') {
                const html = parsed.html as string | undefined;
                if (html) {
                    void topicApi
                        .createArtifact(topicId, {
                            artifactId: parsed.artifactId as string,
                            title: (parsed.title as string) || 'HTML 预览',
                            html,
                            workdirPath: parsed.workdirPath as string | undefined,
                            entryFile: parsed.entryFile as string | undefined,
                            sourceMessageId: messageId,
                            iterateFromArtifactId: parsed.iterateFromArtifactId as string | undefined,
                        })
                        .catch(() => {});
                }
                continue;
            }
            // 累计正文：delta 拼接 + complete 权威覆盖（供承接/整合）。
            if (parsed.type === 'message.delta') finalText += (parsed.textDelta as string) ?? '';
            else if (parsed.type === 'message.complete') {
                const c = parsed.content as string | undefined;
                if (c) finalText = c;
            }
            const norm = normalize(parsed);
            if (norm) {
                // 主路径：立即本地渲染（带上 messageId，供 store 归并到对应消息）。
                hooks?.onLocalEvent?.(topicId, { ...norm, messageId });
                // 副路径：入队，后台异步回灌云端。
                batch.push(norm);
            }
            // 终结事件 / 攒够一批 → 后台 flush（不 await，渲染不被阻塞）。
            if (parsed.type === 'message.complete' || parsed.type === 'message.failed' || batch.length >= 16) {
                scheduleFlush();
            }
        }
    }
    // 流结束：确保剩余事件（含 complete）持久化干净（durability）。
    scheduleFlush();
    await flushChain;
    for (let i = 0; i < 4 && batch.length > 0 && !signal.aborted; i++) {
        await flush();
    }
    return finalText;
}

async function runTurn(
    conn: BridgeConn,
    topicId: string,
    roundId: string,
    turn: TurnSpec,
    parentMessageId: string | undefined,
    signal: AbortSignal,
    hooks?: LocalRenderHooks,
    roundState?: { sessionIds: Set<string> },
): Promise<{ messageId: string; text: string }> {
    // 1) 云端建占位消息（返回 messageId）
    const { messageId } = await topicApi.createAgentPlaceholder(roundId, {
        topicId,
        agentId: turn.agentId,
        agentDisplayName: turn.agentDisplayName,
        selectionReason: turn.reason,
        parentMessageId,
    });
    // 本地立刻建占位（不等云端 SSE echo）：消息瞬间出现 + 标记本地驱动（云端 echo 去重）。
    hooks?.onPlaceholder?.({
        messageId,
        topicId,
        agentId: turn.agentId,
        agentDisplayName: turn.agentDisplayName,
        selectionReason: turn.reason,
        roundId,
        parentMessageId,
    });
    // 2) 本机 bridge 启动 agent-turn
    // 注意：初始 POST 不传 signal，确保即使 abort 在等待响应期间触发，
    // 也能拿到 sessionId，再显式通知 bridge 停止 AI 进程（见步骤 3）。
    const startRes = await bridgeFetch(conn, '/v1/topic/agent-turn', {
        method: 'POST',
        body: JSON.stringify({
            messageId,
            topicId,
            agentId: turn.agentId,
            agentDisplayName: turn.agentDisplayName,
            roleDefId: turn.roleDefId,
            systemPrompt: turn.systemPrompt,
            messages: turn.messages,
            toolPolicy: turn.toolPolicy,
            repoRootForTools: turn.repoRootForTools,
            artifactSlot: turn.artifactSlot,
            resumeSessionId: turn.resumeSessionId,
            persistSession: turn.persistSession,
            model: turn.model,
            maxTurns: turn.maxTurns,
            provider: turn.provider,
        }),
        // 不传 signal：必须拿到 sessionId 才能通知 bridge 停止
    });
    const { sessionId } = (await startRes.json()) as { sessionId: string };
    roundState?.sessionIds.add(sessionId);
    // 3) 拿到 sessionId 后检查：若 abort 在等待 POST 响应期间已触发，立即通知 bridge 停止
    if (signal.aborted) {
        roundState?.sessionIds.delete(sessionId);
        void abortBridgeSession(conn, sessionId);
        throw new DOMException('Aborted', 'AbortError');
    }
    // 4) 订阅 bridge 流：本地即时渲染 + 异步回灌云端
    try {
        const text = await consumeTurn(conn, topicId, roundId, messageId, sessionId, signal, hooks);
        return { messageId, text };
    } finally {
        roundState?.sessionIds.delete(sessionId);
    }
}

async function abortBridgeSession(conn: BridgeConn, sessionId: string): Promise<void> {
    for (let i = 0; i < 3; i++) {
        try {
            const res = await bridgeFetch(conn, `/v1/topic/agent-turn/sessions/${sessionId}/abort`, { method: 'POST', body: '{}' });
            if (res.ok) return;
        } catch {
            if (i < 2) await new Promise((r) => setTimeout(r, 300));
        }
    }
}

export async function abortTopicRound(topicId: string): Promise<void> {
    const conn = resolveBridge();
    if (!conn) return;
    const rounds = [...activeRounds.entries()].filter(([key]) => key.startsWith(`${topicId}:`));
    for (const [, state] of rounds) {
        state.controller.abort();
        await Promise.all([...state.sessionIds].map((sessionId) => abortBridgeSession(conn, sessionId)));
    }
}

function toConvMessages(messages: Awaited<ReturnType<typeof topicApi.listMessages>>['items']): ConvMsg[] {
    return messages
        .filter((m) => m.role === 'user' || m.role === 'agent')
        .map((m) => ({
            role: m.role === 'user' ? 'user' : 'assistant',
            agentDisplayName: m.agentDisplayName,
            content: m.content,
        }));
}

async function refreshTurnContext(topicId: string, parentMessageId: string | undefined, summary?: string): Promise<ConvMsg[]> {
    if (parentMessageId) {
        const { items } = await topicApi.listThreadReplies(parentMessageId);
        return toConvMessages(items);
    }
    const { items } = await topicApi.listMessages(topicId, { limit: 30 });
    const conv = toConvMessages(items);
    if (summary?.trim()) {
        return [{ role: 'assistant', agentDisplayName: '会话摘要', content: `（以下是之前讨论的摘要，请基于它继续）\n\n${summary}` }, ...conv];
    }
    return conv;
}

async function maybeUpdateSummary(conn: BridgeConn, topicId: string, plan: TopicPlan, provider: string | undefined, signal: AbortSignal): Promise<void> {
    if (signal.aborted || plan.orchestrate?.ordered) return;
    try {
        const topic = await topicApi.getThread(topicId);
        const { items } = await topicApi.listMessages(topicId, { limit: 20 });
        const newMessages = toConvMessages(items).slice(-12);
        if (newMessages.length < 4) return;
        const res = await bridgeFetch(conn, '/v1/topic/summarize', {
            method: 'POST',
            body: JSON.stringify({
                topic: { id: topic.topicId, title: topic.title },
                existingSummary: topic.summary ?? '',
                newMessages,
                provider,
            }),
            signal,
        });
        if (!res.ok) return;
        const data = (await res.json()) as { summary?: string };
        const next = data.summary?.trim();
        if (next && next !== (topic.summary ?? '').trim()) {
            await topicApi.patchThread(topicId, { summary: next }).catch(() => undefined);
        }
    } catch {
        /* summary is opportunistic */
    }
}

/**
 * 执行一轮编排计划（Mode A）。
 * - needsBridgeOrchestrate（smart/sequential）：先调本机 bridge 编排选角，再按返回过滤 turns。
 * - 否则直接执行 plan.turns。
 * 完成后通知云端 round.complete。
 */
// 本地优先回显钩子：驱动方前端用这两个回调把 bridge 流即时渲染到本地 store（绕过云端往返）。
export interface LocalRenderHooks {
    onPlaceholder?: (info: { messageId: string; topicId: string; agentId: string; agentDisplayName?: string; selectionReason?: string; roundId: string; parentMessageId?: string }) => void;
    onLocalEvent?: (topicId: string, evt: Record<string, unknown>) => void;
}

export async function runPlan(
    topicId: string,
    roundId: string,
    plan: TopicPlan,
    opts?: { parentMessageId?: string; signal?: AbortSignal; modelByProvider?: Record<string, string | undefined> } & LocalRenderHooks,
): Promise<void> {
    const conn = resolveBridge();
    if (!conn) throw new BridgeUnavailableError();
    const controller = new AbortController();
    const externalSignal = opts?.signal;
    if (externalSignal) {
        if (externalSignal.aborted) controller.abort();
        else externalSignal.addEventListener('abort', () => controller.abort(), { once: true });
    }
    const signal = controller.signal;
    const state = { controller, sessionIds: new Set<string>() };
    activeRounds.set(roundKey(topicId, roundId), state);
    const hooks: LocalRenderHooks = { onPlaceholder: opts?.onPlaceholder, onLocalEvent: opts?.onLocalEvent };
    let paused = false;

    const overrideModel = <T extends { provider: string; model?: string }>(turn: T): T => {
        const model = opts?.modelByProvider?.[turn.provider]?.trim();
        return model ? { ...turn, model } : turn;
    };

    let turns = plan.turns.map(overrideModel);
    let parallel = plan.parallel;
    const integrator = plan.integrator ? overrideModel(plan.integrator) : undefined;

    if (plan.needsBridgeOrchestrate && plan.orchestrate) {
        try {
            const res = await bridgeFetch(conn, '/v1/topic/orchestrate', {
                method: 'POST',
                body: JSON.stringify(plan.orchestrate),
                signal,
            });
            const decision = (await res.json()) as { turns?: { agentId: string; reason?: string; task?: string; dependsOn?: string[] }[]; parallel?: boolean };
            const byId = new Map(turns.map((t) => [t.agentId, t]));
            const picked: TurnSpec[] = [];
            for (const t of decision.turns ?? []) {
                const spec = byId.get(t.agentId);
                // 多 agent 协作：把编排器指派的 task / dependsOn 回填到 turn 模板。
                if (spec) picked.push({ ...spec, reason: t.reason ?? spec.reason, task: t.task, dependsOn: t.dependsOn });
            }
            turns = picked.length > 0 ? picked : turns.slice(0, 1);
            // 自由讨论：开场只保留「第一个发言人」（编排器排序后的首位 = 最适合开场的那位）。
            // 即使 bridge 未重建、仍按多人返回，这里也强制裁到 1 位；后续谁发言由 @ 反应循环按需决定。
            if (plan.mode === 'free-discussion') turns = turns.slice(0, 1);
            parallel = !plan.orchestrate.ordered && (decision.parallel ?? false);
        } catch {
            // 编排失败兜底：只让第一个成员发言
            turns = turns.slice(0, 1);
            parallel = false;
        }
    }

    // 自由讨论：开场永远串行（逐一发言，后者承接前者，像真实团队讨论），不受编排器 decision.parallel 影响。
    // 这里独立强制，使其在后端未重启（ordered 标志未生效）时也始终串行。
    if (plan.mode === 'free-discussion') parallel = false;

    if (turns.length === 0) {
        await topicApi.completeRound(roundId, topicId).catch(() => {});
        return;
    }

    // 选角已定：回传最终编排（含理由 + task/dependsOn）→ 云端 SSE 广播 orchestrator.plan，
    // 让编排卡显示真实发言者 + 工单（谁做什么、依赖谁）（对齐 Pilot 并增强）。
    void topicApi
        .publishPlan(roundId, {
            topicId,
            parallel,
            turns: turns.map((t) => ({ agentId: t.agentId, displayName: t.agentDisplayName, reason: t.reason, task: t.task, dependsOn: t.dependsOn })),
        })
        .catch(() => {});

    // 给每个 worker 的 systemPrompt 追加「本轮指派」（聚焦点 + 选你原因），让它只做自己那一块。
    const withAssignment = (t: TurnSpec): TurnSpec =>
        t.task
            ? { ...t, systemPrompt: `${t.systemPrompt}\n\n---\n\n【本轮指派】\n- 你的聚焦点：${t.task}${t.reason ? `\n- 选你的原因：${t.reason}` : ''}\n只产出这一块，不要覆盖其他角色的任务；收尾会有「主持人」把大家的发言整合成统一结论。` }
            : t;

    // 本轮各 worker 的产出（供主持人整合 + 下游承接 + 自由讨论反应裁决）。messageId 供反应裁决回传"上一波来源"。
    const outputs: { agentId: string; displayName: string; text: string; messageId: string }[] = [];
    // 跨波累计各 agentId 的最新产出，供 dependsOn 显式注入（顺序接力 / 并行 / 自由讨论反应共用）。
    const outById = new Map<string, { displayName: string; text: string }>();

    try {
        if (!parallel) {
            // 顺序接力：严格串行，每次只跑一个角色（方案1）。即使编排器给了 dependsOn，也按拓扑排序后逐个执行，
            // 不再用 Promise.all 让同波兄弟角色并发——保证「遇到确认选择框即停、下游角色等待」的语义落到角色级。
            const ordered = topoOrderTurns(turns);
            let prev: { result: { messageId: string; text: string }; turn: TurnSpec } | null = null;
            for (let i = 0; i < ordered.length; i += 1) {
                const t = ordered[i];
                if (signal.aborted) break;
                // 方案2：前置 gate —— 在派发当前角色之前，先判定前一个角色是否抛出了待人工确认的选择框。
                // 命中则挂起本回合且「不派发」当前及后续角色（remainingTurns = ordered.slice(i) 非空 → 必定挂起）。
                if (prev && (await pauseForChoice(topicId, roundId, prev.result, prev.turn, ordered.slice(i)))) {
                    paused = true;
                    return;
                }
                // 刷新实时对话（让后接力的角色看到前者运行中的发言）。但刷新只取持久化消息流，
                // 会丢掉云端注入的附件文档/工作纪要前缀；故刷新成功后重新前置 contextPrefix，保证 AI 始终看到附件文档。
                const live = await refreshTurnContext(topicId, opts?.parentMessageId, plan.orchestrate?.topic?.summary as string | undefined).catch(() => null);
                const base = live ? [...(t.contextPrefix ?? []), ...live] : t.messages;
                // 被串行化的依赖角色仍显式注入上游产出（与并行 DAG 分支一致），避免依赖上下文丢失。
                const upstream = (t.dependsOn ?? []).map((d) => outById.get(d)).filter((u): u is { displayName: string; text: string } => !!u && u.text.trim().length > 0);
                const messages = upstream.length
                    ? [...upstream.map((u) => ({ role: 'user' as const, content: `【你的输入 · 来自${u.displayName}】\n${u.text}` })), ...base]
                    : base;
                const r = await runTurn(conn, topicId, roundId, withAssignment({ ...t, messages }), opts?.parentMessageId, signal, hooks, state);
                outputs.push({ agentId: t.agentId, displayName: t.agentDisplayName, text: r.text, messageId: r.messageId });
                outById.set(t.agentId, { displayName: t.agentDisplayName, text: r.text });
                prev = { result: r, turn: t };
            }
        } else {
            // 并行模式（parallel）：DAG 拓扑执行，无依赖者同波并发；依赖者在上游完成后跑，并把上游产出显式注入。
            // 并行模式不为选择框挂起（语义上各角色独立发言，确认交互留给后续回合）；需要「遇确认即停」请用顺序接力。
            const turnIds = new Set(turns.map((t) => t.agentId));
            const done = new Set<string>();
            let remaining = [...turns];
            while (remaining.length > 0 && !signal.aborted) {
                let wave = remaining.filter((t) => (t.dependsOn ?? []).every((d) => done.has(d) || !turnIds.has(d)));
                if (wave.length === 0) wave = [remaining[0]]; // 依赖成环/无法满足 → 强制推进，避免死锁
                remaining = remaining.filter((t) => !wave.includes(t));
                await Promise.all(
                    wave.map(async (t) => {
                        const upstream = (t.dependsOn ?? []).map((d) => outById.get(d)).filter((u): u is { displayName: string; text: string } => !!u && u.text.trim().length > 0);
                        const messages = upstream.length
                            ? [...upstream.map((u) => ({ role: 'user' as const, content: `【你的输入 · 来自${u.displayName}】\n${u.text}` })), ...t.messages]
                            : t.messages;
                        const r = await runTurn(conn, topicId, roundId, withAssignment({ ...t, messages }), opts?.parentMessageId, signal, hooks, state);
                        outById.set(t.agentId, { displayName: t.agentDisplayName, text: r.text });
                        done.add(t.agentId);
                        outputs.push({ agentId: t.agentId, displayName: t.agentDisplayName, text: r.text, messageId: r.messageId });
                    }),
                );
            }
        }

        // 自由讨论：初始波结束后进入「反应循环」——把上一波发言里的 @ 提及交后端裁决（方案 B：预算/是否继续的权威在后端），
        // 后端按预算返回下一批反应 turn（一律串行执行），直到收敛(空)或触顶。整合者在其后才追加，故主持人始终收尾。
        if (plan.mode === 'free-discussion' && !signal.aborted && !opts?.parentMessageId) {
            let sources = outputs.filter((o) => o.text.trim().length > 0).map((o) => o.messageId);
            while (sources.length > 0 && !signal.aborted) {
                let reactive: TurnSpec[];
                try {
                    const res = await topicApi.nextTurns(roundId, { topicId, sourceMessageIds: sources });
                    reactive = (res.turns ?? []).map(overrideModel);
                } catch {
                    break; // 裁决失败 → 收敛
                }
                if (reactive.length === 0) break; // 后端判定收敛 / 触顶
                const waveMsgIds: string[] = [];
                let stop = false;
                for (const t of reactive) {
                    if (signal.aborted) break;
                    const live = await refreshTurnContext(topicId, opts?.parentMessageId, plan.orchestrate?.topic?.summary as string | undefined).catch(() => null);
                    const base = live ? [...(t.contextPrefix ?? []), ...live] : t.messages;
                    const upstream = (t.dependsOn ?? []).map((d) => outById.get(d)).filter((u): u is { displayName: string; text: string } => !!u && u.text.trim().length > 0);
                    const messages = upstream.length
                        ? [...upstream.map((u) => ({ role: 'user' as const, content: `【你的输入 · 来自${u.displayName}】\n${u.text}` })), ...base]
                        : base;
                    const r = await runTurn(conn, topicId, roundId, withAssignment({ ...t, messages }), opts?.parentMessageId, signal, hooks, state);
                    outputs.push({ agentId: t.agentId, displayName: t.agentDisplayName, text: r.text, messageId: r.messageId });
                    outById.set(t.agentId, { displayName: t.agentDisplayName, text: r.text });
                    waveMsgIds.push(r.messageId);
                    // 反应 turn 抛出确认选择框：停止继续拉人，把决策权交还用户（v1：不自动重启，下一条用户消息再续）。
                    if (firstChoiceBlock(r.text)) {
                        stop = true;
                        break;
                    }
                }
                if (stop) break;
                sources = waveMsgIds;
            }
        }

        // 收敛：≥2 个角色有实质产出且为顶层对话时，追加「主持人」整合 turn + 维护工作纪要。
        if (!signal.aborted && integrator && !opts?.parentMessageId) {
            const real = outputs.filter((o) => o.text.trim().length > 0);
            if (real.length >= 2) {
                await runIntegrator(conn, topicId, roundId, integrator, real, signal, hooks, state).catch(() => {});
            }
        }
        await maybeUpdateSummary(conn, topicId, plan, plan.orchestrate?.provider ?? turns[0]?.provider, signal);
    } finally {
        activeRounds.delete(roundKey(topicId, roundId));
        if (!paused) await topicApi.completeRound(roundId, topicId).catch(() => {});
    }
}

/** 解析整合者输出里的 ```worklog``` 代码块（共享白板正文）。 */
function parseWorklogBlock(text: string): string | null {
    const m = text.match(/```worklog\s*([\s\S]*?)```/i);
    const body = m?.[1]?.trim();
    return body && body.length > 0 ? body : null;
}

/** 把工作纪要写入本话题的 worklog 文档（存在则覆盖，否则新建）；驱动文件 tab 实时更新。 */
async function saveWorklog(topicId: string, content: string): Promise<void> {
    try {
        const { items } = await topicApi.listTopicDocs(topicId);
        const existing = items.find((d) => d.deliverableType === 'worklog');
        if (existing) await topicApi.patchDoc(existing.docId, { content });
        else await topicApi.createDoc(topicId, { title: '工作纪要', content, deliverableType: 'worklog', visibility: 'shared' });
    } catch {
        /* worklog is best-effort */
    }
}

/** 主持人（整合者）turn：把本轮各角色发言收敛成统一结论，并解析/保存 worklog。 */
async function runIntegrator(
    conn: BridgeConn,
    topicId: string,
    roundId: string,
    spec: NonNullable<TopicPlan['integrator']>,
    workers: { displayName: string; text: string }[],
    signal: AbortSignal,
    hooks: LocalRenderHooks,
    state: { sessionIds: Set<string> },
): Promise<void> {
    let question = '';
    try {
        const { items } = await topicApi.listMessages(topicId, { limit: 10 });
        question = [...items].reverse().find((m) => m.role === 'user')?.content ?? '';
    } catch {
        /* question optional */
    }
    const workerBlock = workers.map((w) => `### ${w.displayName}\n${w.text}`).join('\n\n');
    const turn: TurnSpec = {
        agentId: spec.agentId,
        agentDisplayName: spec.displayName,
        roleDefId: 'integrator',
        reason: '整合本轮结论',
        provider: spec.provider,
        model: spec.model,
        maxTurns: 1,
        systemPrompt: spec.systemPrompt,
        messages: [
            ...(question ? [{ role: 'user' as const, content: `【用户问题】\n${question}` }] : []),
            { role: 'user' as const, content: `【本轮各角色发言】\n\n${workerBlock}\n\n请按你的职责整合成统一结论，并在末尾输出 worklog 代码块。` },
        ],
        toolPolicy: { tools: 'none', allowWorkdirAccess: false, skills: [] },
    };
    const { text } = await runTurn(conn, topicId, roundId, turn, undefined, signal, hooks, state);
    const block = parseWorklogBlock(text);
    if (block) await saveWorklog(topicId, block);
}
