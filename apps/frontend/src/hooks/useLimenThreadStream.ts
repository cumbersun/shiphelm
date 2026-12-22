import { startTransition, useEffect, useMemo, useRef, useState } from 'react';
import { useStream } from '@langchain/langgraph-sdk/react';
import type { Message, Run } from '@langchain/langgraph-sdk';
import { createLimenStreamClient } from '@/api/limen/client';
import { getLimenCreateSource, getLimenExpertKey, getLimenModelName } from '@/views/codrive-agent/featureFlag';

interface UseLimenThreadStreamOptions {
    spaceId?: string;
    threadId?: string | null;
    /**
     * 助手隔离 hotfix：limen 助手 id，由 Provider 从 GET /api/abee/config（Nacos）拉取后传入，
     * 不再读构建参数。每次 run 都带它，limen 据此给 thread 盖 metadata.assistant_id 章。
     * 未配置时为空串（Provider 已打 error），行为与改前一致。
     */
    assistantId?: string;
    /** F26b：本流属于哪个入口，写进 thread metadata 供恢复端按入口筛选。默认悬浮窗。 */
    entry?: string;
    onThreadCreated?: (threadId: string) => void;
    /** T63：停滞探测发现 run 已在服务端**成功结束**、但本地流没收到结尾（isLoading 卡死、
     * 最终回答缺失）时回调。Provider 的恢复动作是把传给本 hook 的 threadId 置空一拍再传回，
     * 触发 SDK 按 threadId 重新拉取线程终态（与用户在历史列表里切换会话是同一条已验证路径）。
     * 不传时退化为展示"卡死重试"入口（保持 T55.7 的旧行为，用户永远有路可走）。 */
    onStreamDesynced?: () => void;
}

/**
 * 建 thread 后打标（PATCH metadata）的重试上限与退避间隔。
 *
 * 助手隔离 hotfix 之后，历史列表与"接回上次会话"都按 `create_source` 在服务端过滤：
 * 打标失败 = 这条会话从此不在本入口的列表里、也接不回来，不再是"无所谓"的日志级失败。
 * 所以：限次重试（不无限循环，后端持续故障时老实放弃），最终失败以 error 级别带全上下文
 * 打出，让它在控制台/监控里可查。
 */
export const THREAD_TAG_MAX_ATTEMPTS = 3;
export const THREAD_TAG_RETRY_DELAYS_MS: readonly number[] = [500, 2000];

export interface TagThreadMetadataResult {
    ok: boolean;
    /** 实际尝试次数（成功时 = 第几次成功；失败时 = 上限）。 */
    attempts: number;
    /** 最后一次失败的错误；ok 时为空。 */
    error?: unknown;
}

/** 纯函数：对 update 做限次重试。`sleep` 可注入，单测不用真等。 */
export async function tagThreadMetadataWithRetry(
    update: () => Promise<unknown>,
    options: {
        maxAttempts?: number;
        delaysMs?: readonly number[];
        sleep?: (ms: number) => Promise<void>;
    } = {},
): Promise<TagThreadMetadataResult> {
    const maxAttempts = Math.max(1, Math.floor(options.maxAttempts ?? THREAD_TAG_MAX_ATTEMPTS));
    const delays = options.delaysMs ?? THREAD_TAG_RETRY_DELAYS_MS;
    const sleep =
        options.sleep ?? ((ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms)));
    let lastError: unknown;
    for (let attempt = 1; attempt <= maxAttempts; attempt += 1) {
        try {
            await update();
            return { ok: true, attempts: attempt };
        } catch (err) {
            lastError = err;
            if (attempt < maxAttempts) {
                // 退避表比尝试次数短时，沿用最后一档；空表则不等直接重试。
                const delay = delays.length > 0 ? delays[Math.min(attempt - 1, delays.length - 1)] : 0;
                await sleep(delay);
            }
        }
    }
    return { ok: false, attempts: maxAttempts, error: lastError };
}

/** T55.7（T54 压测「四、崩溃计数器」）：20 个用例里 27/30 次崩溃都是这一种——run 意外
 * 崩溃后重连打到已不存在的 run，SDK 统一抛 HTTPError（status 字段是真实 HTTP 状态码，见
 * @langchain/langgraph-sdk 的 utils/async_caller.js）。这个 hook 只跟 run 的
 * stream/join 端点打交道，不会有别的业务语义 404 从这条路径冒出来，所以 status === 404
 * 在这里可以放心当成"对话被意外中断"处理，不会误伤真实业务错误。
 * 从 LimenAgentOverlay.tsx 移到这里：判断逻辑和下面的限次自动重试共用同一处定义，
 * 避免两处各写一份、后续改动漏改一处（呼应"批量工具 prompt 排除旧结构"那次踩坑的同一条纪律）。 */
export function isDeadRunNotFound(error: unknown): boolean {
    return Boolean(error) && typeof error === 'object' && (error as { status?: unknown }).status === 404;
}

/** Restore an explicit server cancellation as a stopped reply, while retaining real failures.
 * @param state SDK error and current local streaming state.
 * @returns Presentation state; no run is retried or changed.
 */
export function resolveLimenStopPresentation(state: { error: unknown; justStopped: boolean; isLoading: boolean }) {
    const cancelled = state.error === 'CANCELLED'
        || (state.error instanceof Error && state.error.message === 'CANCELLED');
    const abortedByStop = state.justStopped && typeof state.error === 'object' && state.error !== null
        && 'name' in state.error && state.error.name === 'AbortError';
    return {
        error: cancelled || abortedByStop ? undefined : state.error,
        justStopped: !state.isLoading && (state.justStopped || cancelled),
    };
}

/** T50.5 当初的顾虑是"对一个真死掉的 run 做无提示的自动循环"——用"限 2 次"而不是
 * "完全不做"来回应：dead-run 404 的安全重放已经被 confirm_token 幂等性实测证实
 * （T54 压测：30 次异常重放，零重复创建），没必要每次都逼用户手点"重试"；但仍然设上限，
 * 真遇到后端持续故障（重试 N 次仍 404）就老老实实交还手动重试，不做无限循环。
 * 纯函数、不碰任何 hook 状态，方便单独钉死边界值（0/1/2/3 次场景）。 */
export const MAX_AUTO_RETRY_ON_DEAD_RUN = 2;

export function shouldAutoRetryDeadRun(params: {
    error: unknown;
    attemptCount: number;
    hasPendingMessage: boolean;
}): boolean {
    return (
        isDeadRunNotFound(params.error)
        && params.hasPendingMessage
        && params.attemptCount < MAX_AUTO_RETRY_ON_DEAD_RUN
    );
}

/** T55.7（T54 压测：2 次"完全静默死亡"——无错误、无重试按钮，界面彻底不动，最终核实
 * 写操作确实没有执行）：SDK 有时候连 error 都不抛，isLoading 卡住不会自己变回 false。
 * 一段时间没有任何进展（无新消息/无工具进度、也没有 error）就判定为"疑似卡死"，主动给
 * 用户一个可操作的重试入口，而不是让他们对着"正在理解你的请求"等到天荒地老才自己放弃。
 * 同样是纯函数，不含真实时钟——测试传固定的 msSinceLastActivity，不用等真实 45 秒。 */
export const STREAM_STALL_TIMEOUT_MS = 45_000;

export function isStreamStalled(params: {
    isLoading: boolean;
    hasError: boolean;
    msSinceLastActivity: number;
    thresholdMs?: number;
}): boolean {
    const threshold = params.thresholdMs ?? STREAM_STALL_TIMEOUT_MS;
    return params.isLoading && !params.hasError && params.msSinceLastActivity >= threshold;
}

/** T63（QC 实测：xlsx 批量导入的每个长工具步骤都被误判"已中断"，重试又把用户消息重发，
 * 造成"上传一次、气泡重复、整轮执行 3 次"）：看门狗超时后不再直接宣判"已中断"，先到
 * 服务端核实最近一个 run 的真实状态再决定怎么办。三种探测结论：
 * - active（pending/running）：run 还活着——是慢，不是死。绝不能在这时候让用户重发消息。
 * - finished（success）：run 已经跑完，只是本地流没收到结尾（SSE 半路断了）——该做的是
 *   重新拉线程终态把结果显示出来，同样不能重发。
 * - dead（error/timeout/interrupted/查无 run）：真死了，走原有的"卡死提示 + 重试"。 */
export type LimenRunProbeState = 'active' | 'finished' | 'dead' | 'unknown';

export function classifyRunStatus(status: Run['status'] | undefined): LimenRunProbeState {
    if (status === 'pending' || status === 'running') return 'active';
    if (status === 'success') return 'finished';
    return 'dead';
}

/** 多个 run 时取最新创建的那个（服务端排序不做假设，客户端自己排）。 */
export function pickLatestRun(runs: readonly Run[] | null | undefined): Run | undefined {
    if (!runs || runs.length === 0) return undefined;
    return [...runs].sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at))[0];
}

export type LimenStallRecoveryAction = 'rejoin' | 'reload' | 'stalled';

/** T63 纯函数：看门狗超时 + 探测结论 → 恢复动作。
 * unknown（探测接口本身失败/还没有 threadId）兜底到 stalled——不能因为探测坏了就把
 * 用户永远晾着，此时退回旧行为，用户仍有重试入口（写操作有 confirm_token/批次幂等兜底）。 */
export function decideStallRecovery(probe: LimenRunProbeState): LimenStallRecoveryAction {
    if (probe === 'active') return 'rejoin';
    if (probe === 'finished') return 'reload';
    return 'stalled';
}

export type LimenRetryAction = 'rejoin' | 'reload' | 'resubmit';

/** T125（QC 实测 + limen 源码调查）：limen 把 429/额度类异常在图内吞掉——
 * `ModelUsageLimitMiddleware` 对任意 HTTP 429/402 不上抛、只往 SSE 发一个 `custom`
 * 事件（type:"error", event_type:"model_usage_limit_exceeded_error"）+ 空回复，然后
 * jump_to end，run 以 success 正常结束。SDK 视角流正常关闭、error 永远不置位——
 * 用户看到"AI 说了半句就没了"，零提示。limen 自家 webui 靠 DISPLAY_EVENT_TYPES
 * 白名单显示这类事件（frontend/src/core/hooks/use-thread-stream.ts），我们移植时
 * 裁掉了 custom 事件处理——这里按同一份白名单补回，字段语义与 limen 的
 * GuidanceEvent 完全对齐。 */
export interface LimenGuidanceEvent {
    type: 'guidance' | 'error' | 'warning';
    event_type: string;
    message?: string;
    capability?: string;
}

const GUIDANCE_DISPLAY_EVENT_TYPES = new Set([
    'capability_login_required',
    'capability_payment_required',
    'usage_limit_exceeded_error',
    'usage_limit_warning',
    'model_usage_limit_exceeded_error',
    'model_arrears_error',
    'upload_limits_error',
]);

export function toLimenGuidanceEvent(data: unknown): LimenGuidanceEvent | null {
    if (!data || typeof data !== 'object') return null;
    const event = data as Record<string, unknown>;
    const type = event.type;
    const eventType = event.event_type;
    if (
        typeof eventType !== 'string'
        || (type !== 'guidance' && type !== 'error' && type !== 'warning')
        || !GUIDANCE_DISPLAY_EVENT_TYPES.has(eventType)
    ) {
        return null;
    }
    return {
        type,
        event_type: eventType,
        ...(typeof event.message === 'string' ? { message: event.message } : {}),
        ...(typeof event.capability === 'string' ? { capability: event.capability } : {}),
    };
}

/** T125：看门狗 rejoin 环的上限。T63 的设计假设"探测到 run 还活着=是慢不是死"，
 * 于是每次 active 探测都重置活动计时、清掉提示——但 limen 侧 LLM 单次超时 600s、
 * SDK 层还有静默重试，run 可以长时间停在 running：探测→active→重置→再探测……
 * 构成无限静默循环，用户面前永远"正在生成"。这里给 active 判定计一个连续 streak
 * （任何真实消息活动都清零），达到上限（4 次 ≈ 3 分钟无任何产出）后置 prolonged，
 * UI 据此亮"仍在执行、已等待较久"的提示——不打断 run（它确实活着），但把知情权
 * 和停止入口交还给用户，不再无限静默。 */
export const MAX_SILENT_ACTIVE_PROBES = 4;

/** P-1 根因修复：每轮 run 显式钉死"断流不取消、且可续传"，不依赖 SDK 的默认推导。
 *
 * 光把 `reconnectOnMount` 打开就足以让 SDK 推出这两个值（见那里的注释），这里再显式下发一遍，
 * 是因为**默认推导链一旦在 SDK 升级中变化，故障形态是静默的**——run 会重新变成断流即取消，
 * 症状又是"前端空白、库里在涨"，而这类问题今天已经耗掉一整天。显式值让它在 diff 里可见、
 * 在测试里可断言。
 *
 * 语义代价（已知并接受）：`continue` 意味着用户关掉页面后 run **不再被自动取消**，会跑完。
 * 这对我们是期望行为——subagent 本来就在跑，取消只会让主线程收不到结果，反而更糟；
 * 真正的"取消"入口是停止按钮（打开 reconnectOnMount 后 `thread.stop()` 才会真正调
 * `client.runs.cancel`，见 SDK `dist/react/stream.lgp.js:289`）。
 */
export const LIMEN_RESUMABLE_SUBMIT_OPTIONS = {
    streamResumable: true,
    onDisconnect: 'continue',
} as const;

/** T117（BUG：「AI回答中断后会话窗口什么都不显示，连报错都没有」根因排查实测）：
 * 对着本机实装的 SDK 源码逐层读下来确认——`@langchain/langgraph-sdk@1.9.29`
 * （node_modules/.pnpm/@langchain+langgraph-sdk@1.9.29.../dist/）在"流已经开始、
 * 传输层中途直接断开"（kill 后端 pod / 断网）这一类场景下是**静默失败**的：
 *   1. `dist/client/stream/index.js` 的 `#pumpStream` 捕获到底层 fetch/SSE 抛出的
 *      网络错误后调用 `#failThreadWithError`，但这个函数只是把所有活跃订阅逐个
 *      `subscription.close()`——`SubscriptionHandle.close()`（同文件 257 行起）对
 *      所有挂起的 `for await` 迭代器 resolve `{ done: true }`，不是 reject/throw。
 *   2. `dist/stream/controller.js` 的 `#startRootPump` 用 `for await (const event
 *      of subscription)` 消费这个订阅：`done: true` 让循环正常退出（不进任何
 *      catch），随后 `if (!subscription.isPaused) break;` 直接跳出整个 pump——
 *      没有任何 `lifecycle: failed/completed/interrupted` 事件被合成，
 *      `LifecycleLoadingTracker`（isLoading 的唯一驱动源）和 submit-coordinator
 *      里等待终态事件的 `#awaitNextTerminal` 都永远等不到信号。
 * 结果：`rootStore.error` 不会被写入（没有任何代码路径在这条静默失败链路上调用
 * `reportError`），`isLoading` 也不会被复位——这正是 Jory 报告的"完全空白，连报错
 * 都没有"的第一手证据，不是黑盒猜测。
 *
 * 这条链路目前唯一的兜底就是本文件已有的 T55.7/T63 停滞看门狗（isStreamStalled +
 * probeLatestRunState + decideStallRecovery）：超时后到服务端核实，核实不到"活着"
 * 或"已完成"就判 dead/unknown → `stalled = true`。但看门狗只置了 `stalled`，从没
 * 覆盖过暴露给 UI 的 `isLoading`——composer 的可发送状态（AgentComposer.tsx:
 * `canSend = !running`）只认 isLoading，SDK 卡死的 isLoading 原样透出去的话，
 * 用户看到错误提示 + 重试按钮之后，composer 还会一直显示"运行中"，连打字发一条
 * 新消息都做不到。`resolveExposedIsLoading` 就是补这一个口子：只在 stalled 分支
 * 覆盖对外暴露的 isLoading，不动 `thread.isLoading` 本身——retry() 内部的
 * decideRetryAction 还要用未被覆盖的原始 SDK 值判断"本地是否已经确认收到终态"，
 * 覆盖 SDK 内部字段会让 probe 结果为 finished 时的分支误判成 resubmit（对照
 * useLimenThreadStream.test.ts 里 decideRetryAction 的既有边界值单测）。 */
export function resolveExposedIsLoading(params: { stalled: boolean; rawIsLoading: boolean }): boolean {
    return params.stalled ? false : params.rawIsLoading;
}

/** T63 纯函数：用户点"重试"（或其他手动恢复）时的动作决策。
 * run 还活着 → 重新挂流等它跑完，绝不重发消息（重发=消息重复+整轮重跑，QC 实测坐实）；
 * run 已成功结束但本地还卡在 loading → 重载线程终态；
 * 其余（真死了 / 已结束且本地也不在 loading / 探测失败）→ 允许重发，行为与旧版一致。 */
export function decideRetryAction(params: { probe: LimenRunProbeState; isLoading: boolean }): LimenRetryAction {
    if (params.probe === 'active') return 'rejoin';
    if (params.probe === 'finished' && params.isLoading) return 'reload';
    return 'resubmit';
}


/** T63：活动指纹——原来只看 messages.length，长文本流式输出（长度不变、内容在长）和
 * 长工具执行（没有新消息）都会被误判"无活动"。把"最后一条消息的内容规模"也算进指纹，
 * 让 token 级的流式更新也算活着。工具执行中真正无消息更新的场景靠上面的 run 探测兜底。 */
export function computeStreamActivitySignal(messages: readonly Message[]): string {
    const last = messages[messages.length - 1];
    if (!last) return '0';
    let contentSize = 0;
    if (typeof last.content === 'string') {
        contentSize = last.content.length;
    } else if (Array.isArray(last.content)) {
        // SDK 类型层面 content 数组只装对象块，但运行时按 unknown 防御（宽进严出）。
        for (const block of last.content as unknown[]) {
            if (typeof block === 'string') contentSize += block.length;
            else if (block && typeof block === 'object' && 'text' in block) {
                contentSize += String((block as { text: unknown }).text ?? '').length;
            }
        }
    }
    const toolCallCount = Array.isArray((last as { tool_calls?: unknown[] }).tool_calls)
        ? (last as { tool_calls?: unknown[] }).tool_calls!.length
        : 0;
    return `${messages.length}:${contentSize}:${toolCallCount}`;
}

/** T10：附件随消息提交的结构化字段，原样放进 human 消息的 additional_kwargs.files
 * （移植自 limen webui core/hooks/use-thread-stream.ts 的 FileInMessage，服务端按
 * is_current_turn_upload/is_file_id_consumed 消费，不是塞文本）。 */
export interface FileInMessage {
    file_id: string;
    filename: string;
    size: number;
    path: string;
    virtual_path: string;
    extension: string | null;
    is_current_turn_upload: boolean;
    is_file_id_consumed: boolean;
    /** T16：图片额外传到平台物料库后拿到的永久公网 URL，供建 Bug 时嵌入描述；
     * 非图片或平台上传失败时不带该字段（不进 <attachments> 块，见 limenAttachments.ts）。 */
    platform_url?: string;
}

/**
 * 基于 LangGraph SDK useStream 的对话 hook。移植自 limen webui 的
 * core/hooks/use-thread-stream.ts，裁掉了 Abee 不需要的 limen 专属能力
 * （thinking level / subagent 事件 / debug 事件等）——这些是 limen webui
 * 自己的产品功能，不在 Abee 的方案范围内。
 * T10：文件上传是例外——按方案接回，见 submit() 的 files 参数。
 * T7：expert mode 例外——保留并接入，专家须显式配置 key 才生效（见 featureFlag.ts
 * 的 getLimenExpertKey）；调用参数实测见方案 T2 行为规格第 5 条：
 * config.configurable.expert_mode 取字符串数组，服务端只取首元素，per-run 必带。
 * T3：暴露 error + retry，供断流重试；工具轨迹从 messages 里的 tool_calls/tool
 * 结果消息直接投影（limenMessageAdapter.ts），不依赖 SDK 的 getToolCalls
 * （实测 useStream() 默认返回的 BaseStream 类型没有这个方法）。
 * T4：新 thread 首次创建时补写 metadata.source。owner/assistant_id 都不用（也不能）
 * 前端传——实测（curl 对照）：owner 由 limen 从 x-gate-user-id 头自动盖章；
 * assistant_id 无论建 thread 时传还是 PATCH 传都会被服务端静默丢弃，它是在真的
 * 提交一次 run（带 assistantId）之后才由服务端自动补上的，不是可写的 metadata 字段。
 * HITL 卡片在 T6 补齐。
 */
export function useLimenThreadStream({ threadId, spaceId, assistantId = '', entry = 'floating', onThreadCreated, onStreamDesynced }: UseLimenThreadStreamOptions = {}) {
    const client = useMemo(() => createLimenStreamClient(undefined, spaceId), [spaceId]);
    const activeRef = useRef(true);
    const currentThreadRef = useRef(threadId);
    currentThreadRef.current = threadId;
    useEffect(() => {
        activeRef.current = true;
        return () => { activeRef.current = false; };
    }, []);
    const lastSentTextRef = useRef<string | null>(null);
    const lastSentFilesRef = useRef<FileInMessage[] | undefined>(undefined);
    // T55.7：限次自动重试的计数器 + 停滞看门狗的"最近一次活动时间"，都用 ref 存
    // （不触发重渲染），只在需要让 UI 感知时才同步进下面的 state。
    const autoRetryCountRef = useRef(0);
    const [autoRetryAttempt, setAutoRetryAttempt] = useState(0);
    const lastActivityAtRef = useRef(Date.now());
    const [stalled, setStalled] = useState(false);
    // T63：run 探测的并发闸（同一时刻只探一次）+ 已重挂过流的 run 集合（每个 run 只
    // rejoin 一次，失败才允许下个看门狗周期再试，防止对同一个 run 反复开新连接）。
    const probeInFlightRef = useRef(false);
    const rejoinedRunIdsRef = useRef(new Set<string>());
    // T117：用户手动点"停止"之后的轻提示信号——跟真正的错误/stalled 区分开，用户自己
    // 中断的不是系统故障（SDK 也确认 abort 不会写进 rootStore.error，见下面 stop() 的
    // 注释），前端这层只需要一个独立的"已停止"语境提示，不需要伪造一个错误状态来配合。
    const [justStopped, setJustStopped] = useState(false);
    // Reuse Limen's onCreated/run-list fallback; a local SSE abort alone is not a server cancellation.
    const latestRunRef = useRef<{ threadId: string; runId: string } | null>(null);
    const stopRequestRef = useRef<Promise<void> | null>(null);
    const refreshFailedHeadAfterSuccessRef = useRef(false);
    const [attemptError, setAttemptError] = useState<{ threadId: string | null; error: unknown } | null>(null);
    // T125：limen 经 custom 通道下发的引导/错误事件（429 限流、额度用尽等——这类场景
    // run 以 success 正常结束，SDK 的 error 永远不置位，这是它们唯一的信号）。
    const [guidance, setGuidance] = useState<LimenGuidanceEvent | null>(null);
    // T125：看门狗连续判定 run"活着但毫无产出"的次数与升级信号（见 MAX_SILENT_ACTIVE_PROBES）。
    const activeProbeStreakRef = useRef(0);
    const [prolonged, setProlonged] = useState(false);

    const thread = useStream({
        client,
        assistantId,
        threadId: threadId ?? null,
        messagesKey: 'messages',
        // P-1 根因修复（2026-09-01，对着 @langchain/langgraph-sdk@1.9.29 实装源码逐环确认）：
        //   1. `dist/react/stream.lgp.js:106` reconnectOnMount 不为 true → runMetadataStorage = null
        //   2. 同文件 :338  `streamResumable = submitOptions?.streamResumable ?? !!runMetadataStorage` → false
        //   3. 同文件 :349  `onDisconnect = submitOptions?.onDisconnect ?? (streamResumable ? 'continue' : 'cancel')` → 'cancel'
        //   4. `dist/client/runs/index.js:29` 它作为 `on_disconnect` 进 POST body
        // 于是 codrive→limen 的 SSE 一断，limen 就按约定 **取消整个 run**；而已经派发出去的
        // subagent 在自己的执行上下文里继续跑、继续写库，主线程的 task_tool 永远拿不到 result
        // ——这就是"服务端在跑、库里在涨、前端一片空白"的全部来由（limen 侧日志中的
        // cancel_on_disconnect=true 即此值）。
        //
        // 打开它还顺带救活了 T63 那套 rejoin：joinStream 靠 Last-Event-ID 从服务端持久化缓冲区
        // 回放，而**缓冲区只有 stream_resumable=true 才会存**——此前补丁逻辑是对的，但在源头
        // 就被关掉了，重挂根本无内容可回放。
        //
        // 用 sessionStorage（SDK 对 `true` 的取值，见 :109），按标签页隔离，不跨用户残留。
        reconnectOnMount: true,
        onCreated: (meta) => {
            const tid = meta.thread_id ?? threadId;
            if (tid) latestRunRef.current = { threadId: tid, runId: meta.run_id };
        },
        // Zero arity deliberately keeps the SDK's normal no-refetch streaming path.
        // Its cached history error otherwise survives an explicitly successful new turn.
        onFinish: () => {
            if (!refreshFailedHeadAfterSuccessRef.current) return;
            refreshFailedHeadAfterSuccessRef.current = false;
            onStreamDesynced?.();
        },
        onError: (error, meta) => setAttemptError({ threadId: meta?.thread_id ?? threadId ?? null, error }),
        onCustomEvent: (data: unknown) => {
            const event = toLimenGuidanceEvent(data);
            if (event) setGuidance(event);
        },
        onThreadId: (newThreadId) => {
            onThreadCreated?.(newThreadId);
            // limen webui 自己的实测行为也是先建 thread 再 PATCH 补 metadata（T1 抓包证实），
            // 这里照做；不阻塞 UI，不影响本轮对话继续。
            //
            // F26b：`entry` 是入口标。悬浮窗的"自动接回上次会话"按 updated_at 取最新一条，两个
            // 入口的会话混在一起时会接错（实测：刷新后悬浮窗把动态区那条接走了，还带着
            // activity_page_context 信封原文）。
            //
            // 助手隔离 hotfix：`create_source` 是同一个入口标在**服务端过滤白名单**里的落点。
            // limen `threads.search` 只认 create_source / assistant_id 两个 metadata 字段，`entry`
            // 不在白名单，传了会被静默忽略、照样返回全量——这才是 F26 当时"服务端过滤实测不生效"
            // 的真实边界；对 assistant_id / create_source 的过滤实测是生效的（假 id → 0 条）。
            // 两个字段都保留：entry 给前端筛（threadBelongsToEntry），create_source 给服务端筛。
            const metadata = { source: 'abee', entry, create_source: getLimenCreateSource(entry) };
            void tagThreadMetadataWithRetry(() => client.threads.update(newThreadId, { metadata })).then(
                (result) => {
                    if (result.ok) return;
                    // 打标失败 = 这条会话不会出现在本入口的历史列表、也不会被接回。error 级别 +
                    // 全上下文，让它可查，而不是淹没在 warn 里。
                    console.error(
                        '[useLimenThreadStream] thread metadata tagging failed; thread will be missing from this entry history',
                        { threadId: newThreadId, metadata, attempts: result.attempts, error: result.error },
                    );
                },
            );
        },
    });
    // The SDK can keep the previous thread-state error while a new run is streaming.
    // A failure from the new stream itself is surfaced by onError.
    const currentError = attemptError?.threadId === (threadId ?? null) ? attemptError.error : thread.error;

    /**
     * 旧会话"触碰即打标"（2026-09-07 迁移期兼容）。**必须在提交 run 之前完成。**
     *
     * 老会话（切换助手之前建的）metadata 里只有 `{source:'abee', entry}`，没有 `create_source`，
     * 它们能被列出来全靠 useLimenThreads 那路按旧 assistant_id 的兜底查询。
     *
     * 而 limen 会在**提交 run 的那一刻**把 thread 的 assistant_id 自动改写成本次 run 用的新
     * 助手 id（2026-09-07 test 实测确认）。于是存在一个致命的时序窗口：
     *   run 一提交 → assistant_id 变成新的（兜底查询再也捞不到它）
     *   而 create_source 若此时还没补上 → 主查询也筛不到它
     *   → **这条会话从所有列表里永久消失，且没有任何机制能再把它捞回来**
     * （实测复现过：一条老会话聊了一句之后，新旧两路都查不到了。）
     *
     * 所以打标必须**先于** run 完成，把这个窗口关掉；用 tagThreadMetadataWithRetry 限次重试。
     * 万一重试仍失败：照常放行用户这条消息（不能为了打标把对话卡死），但打 error 级日志——
     * 这条会话会落进上面那个空洞，需要人工补 create_source 才能捞回。
     *
     * 已打过标的会话重复 PATCH 是幂等的，不产生副作用；每条 thread 每个会话只做一次。
     */
    const backfilledThreadIdsRef = useRef(new Set<string>());
    async function backfillLegacyThreadTags(targetThreadId: string): Promise<void> {
        if (backfilledThreadIdsRef.current.has(targetThreadId)) return;
        backfilledThreadIdsRef.current.add(targetThreadId);
        // 直接 PATCH，不先读。两个理由：
        //   1. `GET /threads/:id` **不在后端代理白名单里**（只注册了 PATCH），打过去是 405
        //      ——白名单是逐条路由注册的，路径命中、方法没命中就是 405 而不是 404。
        //   2. 这个 PATCH 本身幂等：三个字段每次都写同样的值，重复执行没有副作用。
        const metadata = { source: 'abee', entry, create_source: getLimenCreateSource(entry) };
        const result = await tagThreadMetadataWithRetry(() => client.threads.update(targetThreadId, { metadata }));
        if (result.ok) return;
        // 走到这里 = 上面注释里那个空洞：run 马上要把 assistant_id 迁走，而标没打上。
        // error 级别 + 全上下文，让它可查、可人工补，而不是淹没在 warn 里。
        console.error(
            '[useLimenThreadStream] legacy thread tag backfill failed; thread may disappear from all history lists',
            { threadId: targetThreadId, metadata, attempts: result.attempts, error: result.error },
        );
    }

    /** 真正发起一次提交——submit() 和 retry() 共用，但只有 submit() 会重置重试计数器：
     * retry() 复用同一条 pending 消息，不算"新的一轮"。 */
    function sendMessage(text: string, files?: FileInMessage[], onDispatched?: (messageIndex: number) => void) {
        // 在既有会话里发言时先补旧标，**补完再提交 run**——run 会把 assistant_id 迁走，
        // 顺序反了就有"两头落空"的窗口（见 backfillLegacyThreadTags 的注释）。
        // 新建会话不走这里（没有 threadId），它由 onThreadId 那条打标路径负责。
        if (threadId) {
            const pendingThreadId = threadId;
            void backfillLegacyThreadTags(pendingThreadId).finally(() => {
                if (activeRef.current && currentThreadRef.current === pendingThreadId) submitToStream(text, files, onDispatched);
            });
            return;
        }
        submitToStream(text, files, onDispatched);
    }

    /** 真正打给 SDK 的那一下；从 sendMessage 拆出来，好让打标能排在它前面。 */
    function submitToStream(text: string, files?: FileInMessage[], onDispatched?: (messageIndex: number) => void) {
        latestRunRef.current = null;
        refreshFailedHeadAfterSuccessRef.current = Boolean(thread.error);
        setAttemptError(thread.error && threadId ? { threadId, error: undefined } : null);
        const hasFiles = files && files.length > 0;
        const newMessage = {
            type: 'human' as const,
            content: text,
            ...(hasFiles ? { additional_kwargs: { files } } : {}),
        };
        const messageIndex = thread.messages.length;
        const expertKey = getLimenExpertKey();
        thread.submit(
            { messages: [newMessage] },
            {
                ...LIMEN_RESUMABLE_SUBMIT_OPTIONS,
                optimisticValues(prev) {
                    const prevMessages = (prev?.messages ?? []) as Message[];
                    return { ...prev, messages: [...prevMessages, newMessage] };
                },
                // 不传 model_name 会退到不稳定的 auto 别名（方案 4 章已提到 502 风险）；
                // 每轮显式下发，和 limen 自己的 use-thread-stream.ts 做法一致。
                // expert_mode 同理必须 per-run 显式下发（漏带=当轮退回普通助手）；
                // 未配置 key 时不下发该字段，行为与切换前一致。
                config: {
                    configurable: {
                        model_name: getLimenModelName(),
                        title_enabled: false,
                        suggestions_enabled: false,
                        ...(expertKey ? { expert_mode: [expertKey] } : {}),
                    },
                },
            },
        );
        onDispatched?.(messageIndex);
    }

    function submit(text: string, files?: FileInMessage[], onDispatched?: (messageIndex: number) => void) {
        lastSentTextRef.current = text;
        lastSentFilesRef.current = files;
        autoRetryCountRef.current = 0;
        setAutoRetryAttempt(0);
        lastActivityAtRef.current = Date.now();
        setStalled(false);
        setJustStopped(false);
        setGuidance(null);
        activeProbeStreakRef.current = 0;
        setProlonged(false);
        sendMessage(text, files, onDispatched);
    }

    /** Reuse Limen cancelRun: stop the local stream, then explicitly interrupt the
     * current server run, using the native owned run list if onCreated was unavailable.
     * This never rolls back completed tools or resubmits a user message. */
    function stop() {
        setJustStopped(true);
        activeProbeStreakRef.current = 0;
        setProlonged(false);
        if (stopRequestRef.current) return stopRequestRef.current;
        const tid = threadId ?? latestRunRef.current?.threadId;
        const cached = latestRunRef.current;
        const cachedRun = cached && cached.threadId === tid ? cached.runId : undefined;
        const request = (async () => {
            await thread.stop();
            if (!tid) return;
            let runId = cachedRun;
            if (!runId) {
                const runs = await client.runs.list(tid, { limit: 10 });
                runId = pickLatestRun(runs.filter(run => run.status === 'running' || run.status === 'pending'))?.run_id;
            }
            if (runId) await client.runs.cancel(tid, runId, true, 'interrupt');
        })().catch(() => {
            setJustStopped(false);
            setStalled(true);
            console.warn('[useLimenThreadStream] server cancellation could not be confirmed', { threadId: tid });
        }).finally(() => { stopRequestRef.current = null; });
        stopRequestRef.current = request;
        return request;
    }

    /** T63：到服务端核实最近一个 run 的真实状态。任何异常（接口不通/还没有 threadId）
     * 都归入 unknown，由调用方兜底到旧行为——探测本身绝不能成为新的故障点。 */
    async function probeLatestRunState(): Promise<{ state: LimenRunProbeState; runId?: string }> {
        if (!threadId) return { state: 'unknown' };
        try {
            const receipt = latestRunRef.current;
            if (receipt?.threadId === threadId) {
                const run = await client.runs.get(threadId, receipt.runId);
                return { state: classifyRunStatus(run.status), runId: run.run_id };
            }
            const runs = await client.runs.list(threadId, { limit: 5 });
            const latest = pickLatestRun(runs);
            if (!latest) return { state: 'dead' };
            return { state: classifyRunStatus(latest.status), runId: latest.run_id };
        } catch {
            return { state: 'unknown' };
        }
    }

    /** T63：run 还活着时的恢复——重新挂上它的事件流（SSE 半路断了也能续上；如果原连接
     * 其实还活着，消息按 id 去重合并，多挂一次无害）。每个 run 只主动挂一次。 */
    function rejoinActiveRun(runId?: string) {
        lastActivityAtRef.current = Date.now();
        setStalled(false);
        if (!runId || rejoinedRunIdsRef.current.has(runId)) return;
        rejoinedRunIdsRef.current.add(runId);
        void Promise.resolve(thread.joinStream(runId)).catch(() => {
            // 挂流失败（run 恰好刚结束/接口瞬时抖动）：撤销标记，下个看门狗周期重新探测再决定。
            rejoinedRunIdsRef.current.delete(runId);
        });
    }

    /** T63：run 已在服务端成功结束、但本地流没收到结尾——先掐掉本地这条僵尸连接，再让
     * Provider 重挂线程（threadId 置空一拍再传回），从服务端拉到完整终态。没有接
     * onStreamDesynced 的调用方退回"卡死提示"，用户仍有手动出口。 */
    function recoverFromDesyncedStream() {
        if (!onStreamDesynced) {
            setStalled(true);
            return;
        }
        setStalled(false);
        void Promise.resolve(thread.stop()).catch(() => {
            // stop 对已结束的 run 可能拿到 404/409——本地 abort 已经生效，忽略即可。
        }).finally(() => {
            onStreamDesynced();
        });
    }

    /** 断网/后端 500 后重试：手动点"重试"按钮和下面的限次自动重试都走这一个函数。
     * T63：重发前先核实 run 状态——run 还活着就重新挂流而不是重发（重发=用户消息重复
     * +整轮重跑，QC 实测坐实）；run 已结束但本地卡 loading 就重载终态；只有确认真死了
     * （或探测不可用兜底）才重发最后一条用户消息（含附件），不需要用户重新打字。 */
    const unavailableThread = isDeadRunNotFound(currentError) && (!latestRunRef.current || latestRunRef.current.threadId !== threadId);
    async function retry() {
        if (unavailableThread) return;
        if (!lastSentTextRef.current) return;
        lastActivityAtRef.current = Date.now();
        setStalled(false);
        setJustStopped(false);
        setGuidance(null);
        activeProbeStreakRef.current = 0;
        setProlonged(false);
        const probe = await probeLatestRunState();
        if (!activeRef.current || currentThreadRef.current !== threadId) return;
        if (isDeadRunNotFound(currentError) && probe.state !== 'active' && probe.state !== 'finished') {
            setAttemptError({ threadId: threadId ?? null, error: { name: 'ThreadUnavailable' } });
            return;
        }
        const action = decideRetryAction({ probe: probe.state, isLoading: thread.isLoading });
        if (action === 'rejoin') {
            rejoinActiveRun(probe.runId);
            return;
        }
        if (action === 'reload') {
            recoverFromDesyncedStream();
            return;
        }
        sendMessage(lastSentTextRef.current, lastSentFilesRef.current);
    }

    // T55.7/T63：有新消息落地或最后一条消息内容还在增长（流式 token），都算"这一轮还活着"，
    // 刷新"最近活动"时间戳（停滞看门狗只关心"完全没有任何进展"，不是"响应慢"）。
    // T63 之前只看 messages.length，长回答流式输出期间长度不变，会被误判无活动。
    // 注意：不能加 thread.toolProgress 作为依赖——SDK 的 useStream() 把它实现成一个
    // getter，首次读取（哪怕只是取 .length）就会把 "tools" 悄悄塞进内部累积的
    // stream_mode 集合，之后每次 submit 都会带上这个值；而 limen 后端的
    // RunCreateStateful schema 当前不认 "tools" 这个 stream_mode，会导致所有后续消息
    // 100% 422（2026-08-23 实测复现，见 docs/jory/codriver-ai/ 对应排障记录）。
    // thread.toolCalls 同样不可用——本文件顶部已有实测记录：useStream() 默认返回的
    // BaseStream 类型上没有这个方法/属性。工具调用结果本来就会作为消息落进
    // thread.messages（见 limenMessageAdapter.ts 的投影逻辑）。
    const activitySignal = computeStreamActivitySignal(thread.messages as Message[]);
    const [streamRevision, setStreamRevision] = useState(0);
    useEffect(() => {
        lastActivityAtRef.current = Date.now();
        // T125：任何真实消息活动都说明这一轮在产出，清掉"活着但毫无产出"的升级信号。
        activeProbeStreakRef.current = 0;
        setProlonged(false);
        // 流式 token 增长时 messages.length 可能不变；用 revision 强制 React 重渲染，
        // 让动态区 @Abee 等只读 messages 引用的 UI 也能逐字刷新。
        // startTransition：逐字刷新降为低优先级，避免占满主线程把侧栏点击拖到输出结束才响应。
        startTransition(() => {
            setStreamRevision((revision) => revision + 1);
        });
    }, [activitySignal]);

    // T55.7：限次自动重试——dead-run 404 且还没到上限时自动重发，不再逼用户手点
    // （T54 压测：27/30 次崩溃是这一种，且 confirm_token 幂等重放已证实安全）。
    useEffect(() => {
        if (unavailableThread || !shouldAutoRetryDeadRun({
            error: currentError,
            attemptCount: autoRetryCountRef.current,
            hasPendingMessage: Boolean(lastSentTextRef.current),
        })) {
            return;
        }
        autoRetryCountRef.current += 1;
        setAutoRetryAttempt(autoRetryCountRef.current);
        retry();
        // eslint-disable-next-line react-hooks/exhaustive-deps -- 只在本轮错误变化时判定一次，
        // retry/submit 引用每次渲染都会变，放进依赖会导致误触发。
    }, [currentError]);


    // T55.7：停滞看门狗——isLoading 卡住且没有 error 时，每 5 秒检查一次是否已经
    // "疑似真静默死亡"（T54：2 次这种，写操作确实没执行，界面却彻底不动）。
    // T63：超过阈值不再直接宣判"卡死"，先探测 run 的服务端真实状态再分诊：
    // 还活着 → 重挂流继续等（长工具步骤是慢不是死，误宣判会诱导用户点重试重发消息）；
    // 已成功结束 → 重载线程终态（流断了没收到结尾，结果其实已经在服务端了）；
    // 真死了/探测失败 → 维持旧行为，亮"卡死重试"。
    useEffect(() => {
        if (!thread.isLoading) {
            setStalled(false);
            return undefined;
        }
        const timer = setInterval(() => {
            const looksStalled = isStreamStalled({
                isLoading: thread.isLoading,
                hasError: Boolean(currentError) || justStopped,
                msSinceLastActivity: Date.now() - lastActivityAtRef.current,
            });
            if (!looksStalled) {
                setStalled(false);
                return;
            }
            if (probeInFlightRef.current) return;
            probeInFlightRef.current = true;
            void probeLatestRunState()
                .then((probe) => {
                    const action = decideStallRecovery(probe.state);
                    if (action === 'rejoin') {
                        // T125：active 分支不再无限静默——连续 N 次探测都"活着但毫无
                        // 产出"（每次探测间隔 = 一个完整的 45s 停滞窗口）就置 prolonged，
                        // UI 亮"仍在执行、已等待较久"提示。仍然重置计时（探测节流）、
                        // 仍然不打断 run，只是不再瞒着用户。
                        activeProbeStreakRef.current += 1;
                        if (activeProbeStreakRef.current >= MAX_SILENT_ACTIVE_PROBES) {
                            setProlonged(true);
                        }
                        rejoinActiveRun(probe.runId);
                    } else if (action === 'reload') {
                        activeProbeStreakRef.current = 0;
                        recoverFromDesyncedStream();
                    } else {
                        activeProbeStreakRef.current = 0;
                        setStalled(true);
                    }
                })
                .finally(() => {
                    probeInFlightRef.current = false;
                });
        }, 5_000);
        return () => clearInterval(timer);
        // eslint-disable-next-line react-hooks/exhaustive-deps -- probeLatestRunState/rejoinActiveRun/
        // recoverFromDesyncedStream 每次渲染都是新引用，放进依赖会让定时器反复重建；它们内部
        // 只读 ref 和当次渲染的 threadId/thread，威胁模型与旧版一致。
    }, [thread.isLoading, currentError, threadId, justStopped]);

    return {
        /** 所有消息 */
        messages: thread.messages as Message[],
        /** 末条消息长度/工具数指纹；流式期间会随 token 增长变化。 */
        streamActivitySignal: activitySignal,
        /** activitySignal 变化时递增，供 UI 订阅流式正文刷新。 */
        streamRevision,
        /** 是否正在流式响应。T117：stalled 时强制复位为 false（原始 SDK 值可能永远卡
         * true，见文件顶部 resolveExposedIsLoading 的注释）——不这样做的话，composer
         * 会在错误提示 + 重试按钮都已经展示出来之后，还一直显示"运行中"，用户连输入
         * 框都用不了。 */
        isLoading: resolveExposedIsLoading({ stalled, rawIsLoading: thread.isLoading }),
        /** 真实错误与“已停止”提示互斥；刷新后的明确取消沿用相同提示。 */
        ...resolveLimenStopPresentation({ error: unavailableThread ? { name: 'ThreadUnavailable', cause: currentError } : currentError, justStopped, isLoading: thread.isLoading }),
        /** 当前活跃的 interrupt（如有） */
        interrupt: thread.interrupt,
        /** 发送用户消息 */
        submit,
        /** 重试最后一条用户消息 */
        retry,
        /** 停止当前流（本地 abort），额外记一次"用户主动停止"的信号（justStopped）。 */
        stop,
        /** T55.7：当前自动重试的尝试次数（0 表示未触发），达到 MAX_AUTO_RETRY_ON_DEAD_RUN
         * 后交还手动重试——UI 可用它展示"自动重试中 (n/上限)"。 */
        autoRetryAttempt,
        /** T55.7：停滞看门狗判定为"疑似卡死"（isLoading 卡住太久且始终没有 error）。 */
        stalled,
        /** T125：limen 经 custom 通道下发的引导/错误事件（429 限流、额度用尽等）——
         * 这类场景 run 正常 success 结束、SDK error 不置位，这是唯一的错误信号。 */
        guidance,
        /** T125：看门狗连续多次判定 run"活着但毫无产出"（≈3 分钟）——不打断 run，
         * 渲染层据此亮"仍在执行、已等待较久"提示，把知情权和停止入口交还用户。 */
        prolonged,
    };
}
