import { createLimenActionTracker } from '@/lib/analytics/limenActionTracker';
import { trackAgentEvent } from './telemetry/agentTelemetry';
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import type { Message, Thread } from '@langchain/langgraph-sdk';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useLimenThreadStream, type FileInMessage } from '@/hooks/useLimenThreadStream';
import { useLimenThreads } from '@/hooks/useLimenThreads';
import { scheduleActivityTimelineRefresh, scheduleAllActivityTimelinesRefresh } from '@/api/activityApi';
import { ABEE_CONFIG_QUERY_KEY, fetchAbeeConfig, normalizeAbeeAssistantId, normalizeAbeeLegacyAssistantIds } from '@/api/limen/config';
import { getLimenCreateSource } from './featureFlag';
import { useAgentEntryEnabledForCurrentClient } from './agentEntryPreference';
import { useCodriveAgentVisibility } from './hooks/useCodriveAgentVisibility';
import { UNSAFE_LocationContext } from 'react-router-dom';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { createLimenSessionStore, LimenScopeContext, useScopedLimenStore } from './store/limenSessionStore';
import { useAgentOverlayStore } from './store/agentOverlayStore';
import { ACTIVITY_REFRESH_ALL_KEY, collectLimenWriteInvalidationTargets, DISPATCH_REFRESH_TARGETS } from './limenActionResultInvalidation';
import { applyLimenWriteInvalidation } from './limenWriteInvalidationRunner';
import { hasUnfinishedSubagentDispatch } from './limenErrorPresentation';

type LimenThreadStreamBase = ReturnType<typeof useLimenThreadStream>;

/** F26：在原有流之上补入口语义；动态区刷新接回还会用到 threadId / adoptThreadId。 */
export type LimenThreadStream = LimenThreadStreamBase & {
    /** 本 Provider 代表哪个入口，供调用方判断与埋点。 */
    entry: LimenEntry;
    /** 助手隔离 hotfix：运行时拉到的 limen 助手 id（Nacos 下发）；未配置为空串。 */
    assistantId: string;
    /** 迁移期的旧助手 id 列表（Nacos 下发）；历史列表要额外按它们各拉一路。 */
    legacyAssistantIds: readonly string[];
    /** 本入口当前 limen 会话 id；未建会话时为 null。 */
    threadId: string | null;
    /** 弃用**本入口**当前会话，下一轮重开一条；不影响其它入口。 */
    resetThread: () => void;
    /**
     * 接回已有会话（同实体刷新动态区 @Abee）。
     * 只写**本入口**的会话身份，绝不碰其它入口。
     */
    adoptThreadId: (nextThreadId: string) => void;
};

/**
 * 低频 API：submit / 会话身份。threadId 变化才会换引用；
 * **不**随每个 stream token 更新——动态区 Panel/Composer 只订这份，避免思考中打字卡顿。
 */
export type LimenThreadStreamApi = {
    entry: LimenEntry;
    assistantId: string;
    /** 迁移期的旧助手 id 列表（Nacos 下发）；历史列表要额外按它们各拉一路。 */
    legacyAssistantIds: readonly string[];
    threadId: string | null;
    resetThread: () => void;
    adoptThreadId: (nextThreadId: string) => void;
    submit: (text: string, files?: FileInMessage[], onDispatched?: (index: number) => void) => void;
    stop: () => Promise<void>;
    retry: () => Promise<void>;
    /** 读最新 messages，不订阅 live 更新。 */
    getMessages: () => Message[];
    getIsLoading: () => boolean;
    getError: () => unknown;
};

/** 高频 live：messages / isLoading / streamRevision 等，每个 token 都会变。 */
export type LimenThreadStreamLive = Pick<
    LimenThreadStreamBase,
    | 'messages'
    | 'streamActivitySignal'
    | 'streamRevision'
    | 'isLoading'
    | 'error'
    | 'interrupt'
    | 'autoRetryAttempt'
    | 'stalled'
    | 'justStopped'
    | 'guidance'
    | 'prolonged'
>;

const LimenThreadStreamApiContext = createContext<LimenThreadStreamApi | null>(null);
const LimenThreadStreamLiveContext = createContext<LimenThreadStreamLive | null>(null);

/**
 * floating（浮窗）和 docked（半屏）是两个独立挂载的 LimenAgentOverlay 组件实例
 * （见 CodriveAgentFloatingChrome / CodriveAgentPanel）。两者原本各自独立调用
 * useLimenThreadStream，各自维护一份 SDK client——threadId 虽然通过
 * limenSessionStore 共享，但"历史由 SDK 按 threadId 恢复"这句话在两个独立
 * client 之间并不是同步的：切到另一个实例相当于换了一个全新的 SDK 连接，要
 * 重新走一遍网络请求才能拿到消息，界面因此会有一段肉眼可见的空白（复现
 * 报告：问完一个较长的问题或收到较长回答后展开半屏，聊天区短暂空白，过一会
 * 才刷出来）。
 *
 * 根治办法：只在这一个 Provider 里调用一次 useLimenThreadStream，两个实例都
 * 从这里读同一份 messages/isLoading/…，不再各自建连接——floating 已经加载好
 * 的内容，docked 直接复用，不需要重新请求。
 */
/** F25：派发未收口期间的重取节奏与上限（5 秒一次、最多 2 分钟）。 */
const DISPATCH_REFRESH_INTERVAL_MS = 5_000;
const DISPATCH_REFRESH_MAX_TICKS = 24;

/**
 * F26：入口标识。Abee 现在有两个入口，会话诉求正好相反——
 * 悬浮窗要**带着历史**连续对话，动态区 @机器人 要**每次干净上下文**。
 * limen 的会话（thread）不区分来源，归属关系必须由我们自己维护。
 *
 * 开放字符串而非联合枚举：将来新入口（工作台面板、移动端、IM 机器人…）
 * 自己起个名字就能接入，这里一行都不用改。约定小写 + 冒号分层，
 * 例如 `activity:REQ-1234`（同一需求页复用同一条会话）。
 */
export type LimenEntry = 'floating' | 'activity' | (string & {});

export const LIMEN_ENTRY_FLOATING = 'floating';
/** 需求/任务/Bug 详情动态区 @机器人。一次性会话：每换一个实体重开一条。 */
export const LIMEN_ENTRY_ACTIVITY = 'activity';

/**
 * 会话策略随入口而定：
 * - **恢复型**（floating）：threadId 存共享 store，打开时自动接回上次会话；
 * - **一次性**（其余入口）：threadId 只活在本 Provider 的局部 state 里，
 *   不自动恢复、**也绝不读写共享 store**——这正是 F26 事故的根源所在，
 *   两个诉求相反的入口共用一份内存状态，谁后动谁生效。
 */
function isResumableEntry(entry: LimenEntry): boolean {
    return entry === LIMEN_ENTRY_FLOATING;
}

/**
 * F26b：这条会话属不属于本入口。
 *
 * 「自动接回上次会话」原本是**按 updated_at 取整个列表最新的一条**。F26 让动态区有了
 * 自己的会话之后，这个取法必然出错：动态区刚 @ 过，刷新页面悬浮窗就把动态区那条接走了
 * （实测：聊天区出现动态区的问答，还带着 activity_page_context 信封原文）。
 *
 * 判定放在前端做：`entry` 不在 limen `threads.search` 的 metadata 过滤白名单里
 * （白名单只有 create_source / assistant_id，其余字段静默忽略、照样返回全量——F26 当时
 * 看到的"过滤不生效"就是这个边界）。列表本身带回了完整 metadata，前端筛是可靠的。
 * 助手隔离 hotfix 之后列表已先按 create_source 在服务端筛过，这里是第二道保险。
 *
 * 兼容口径：**没有 entry 标记的历史会话一律算悬浮窗的**。打标是 F26b 才加的，
 * 在此之前建的会话全部来自悬浮窗（动态区当时复用的就是悬浮窗那条），这样老用户
 * 刷新后仍能接回自己的对话，不会平白丢历史。
 */
export function threadBelongsToEntry(thread: Pick<Thread, 'metadata'>, entry: LimenEntry): boolean {
    const tagged = (thread.metadata as { entry?: unknown } | undefined)?.entry;
    if (typeof tagged !== 'string' || tagged.trim() === '') {
        return entry === LIMEN_ENTRY_FLOATING;
    }
    return tagged === entry;
}

export function LimenThreadStreamProvider({
    children,
    entry = LIMEN_ENTRY_FLOATING,
}: {
    children: ReactNode;
    /** 见 LimenEntry。省略即悬浮窗，保持既有调用点行为不变。 */
    entry?: LimenEntry;
}) {
    const visible = useCodriveAgentVisibility();
    const entryEnabled = useAgentEntryEnabledForCurrentClient();
    const overlayOpen = useAgentOverlayStore((state) => state.open);
    // 跟 CodriveAgentPanel/CodriveAgentFloatingChrome 原本各自判断的条件保持一致——
    // 不满足时不建立真正的 limen 连接，行为跟"整个功能没渲染"等价，不引入原来没有
    // 的副作用（比如凭空建一个从未被用到的 thread）。
    const featureEnabled = visible && entryEnabled;

    // 助手隔离 hotfix：limen 助手 id 由后端从 Nacos 下发（GET /api/abee/config），不再是构建参数。
    // 拿到之前不建连接——否则首条 run 会以空 assistant_id 提交，thread 被盖上错误的章、
    // 从此在本入口的历史里筛不出来。拉取失败也放行（退回"无助手过滤"的旧行为 + error 日志），
    // 不能因为一个配置接口把整条对话链路打死。全局缓存一份，多个 Provider 共享同一次请求。
    const abeeConfigQuery = useQuery({
        queryKey: ABEE_CONFIG_QUERY_KEY,
        queryFn: fetchAbeeConfig,
        enabled: featureEnabled,
        staleTime: Infinity,
        gcTime: Infinity,
        retry: 2,
    });
    const abeeConfigSettled = abeeConfigQuery.isSuccess || abeeConfigQuery.isError;
    const assistantId = normalizeAbeeAssistantId(abeeConfigQuery.data);
    // 迁移期：老会话还挂在被借用的旧助手 id 上，列表要额外拉一路，否则用户"历史全没了"。
    const legacyAssistantIds = useMemo(
        () => normalizeAbeeLegacyAssistantIds(abeeConfigQuery.data, assistantId),
        [abeeConfigQuery.data, assistantId],
    );
    useEffect(() => {
        if (!featureEnabled || !abeeConfigSettled) return;
        if (abeeConfigQuery.isError) {
            console.error('[LimenThreadStreamProvider] abee config fetch failed; running without assistant_id', abeeConfigQuery.error);
        } else if (!assistantId) {
            console.error('[LimenThreadStreamProvider] Nacos Limen.AssistantID is empty; Abee threads will not be isolated by assistant');
        }
    }, [featureEnabled, abeeConfigSettled, abeeConfigQuery.isError, abeeConfigQuery.error, assistantId]);

    const shouldConnect = featureEnabled && abeeConfigSettled;

    const location = useContext(UNSAFE_LocationContext)?.location;
    const userId = useCurrentUserStore((state) => state.user?.userId);
    const spaceId = new URLSearchParams(location?.search ?? '').get('spaceId')?.trim() || '';
    const key = JSON.stringify([userId, assistantId, entry, spaceId]);
    const stores = useMemo(() => new Map<string, ReturnType<typeof createLimenSessionStore>>(), [userId]);
    const scope = useMemo(() => {
        const store = stores.get(key) ?? createLimenSessionStore();
        stores.set(key, store);
        return { store, key, spaceId };
    }, [stores, key, spaceId]);
    return <LimenScopeContext.Provider value={scope}>
        <ScopedStream key={key} {...{ entry, shouldConnect, assistantId, legacyAssistantIds, overlayOpen }}>{children}</ScopedStream>
    </LimenScopeContext.Provider>;
}

function ScopedStream({ children, entry, shouldConnect, assistantId, legacyAssistantIds, overlayOpen }: {
    children: ReactNode; entry: LimenEntry; shouldConnect: boolean; assistantId: string;
    legacyAssistantIds: readonly string[]; overlayOpen: boolean;
}) {
    const { spaceId } = useContext(LimenScopeContext);
    const resumable = isResumableEntry(entry);

    // 两条会话身份来源都无条件取（hooks 顺序必须稳定），按入口策略二选一使用。
    const storeThreadId = useScopedLimenStore((s) => s.threadId);
    const storeSetThreadId = useScopedLimenStore((s) => s.setThreadId);
    const resumeAttempted = useScopedLimenStore((s) => s.resumeAttempted);
    const markResumeAttempted = useScopedLimenStore((s) => s.markResumeAttempted);
    /** 一次性入口的会话身份：只活在本 Provider 里，随组件卸载而丢弃。 */
    const [localThreadId, setLocalThreadId] = useState<string | null>(null);

    const threadId = resumable ? storeThreadId : localThreadId;
    const setThreadId = resumable ? storeSetThreadId : setLocalThreadId;

    /**
     * 弃用当前会话、下一轮重新开一条。
     *
     * 各入口只能重置**自己**的会话——动态区调它不会影响悬浮窗，反之亦然。
     * 这是 F26 的核心约束：跨入口读写会话状态一律禁止（有守卫测试钉死）。
     */
    const resetThread = useCallback(() => {
        setThreadId(null);
    }, [setThreadId]);

    const adoptThreadId = useCallback((nextThreadId: string) => {
        const trimmed = nextThreadId.trim();
        if (!trimmed) return;
        setThreadId(trimmed);
    }, [setThreadId]);

    // T63：run 已在服务端结束、但本地流没收到结尾（isLoading 卡死）时的恢复通道——
    // 把传给 hook 的 threadId 置空一拍再传回，SDK 会按 threadId 重新拉取线程终态
    // （与用户在历史列表切换会话是同一条已验证路径）。store 里的 threadId 本身不动，
    // 期间用户看到的只是聊天区一次与"切会话"等价的短暂刷新。
    const [reattachDetached, setReattachDetached] = useState(false);
    const requestStreamReattach = useCallback(() => setReattachDetached(true), []);
    useEffect(() => {
        if (!reattachDetached) return undefined;
        const timer = window.setTimeout(() => setReattachDetached(false), 50);
        return () => window.clearTimeout(timer);
    }, [reattachDetached]);

    const analyticsThreadIdRef = useRef(threadId);
    analyticsThreadIdRef.current = threadId;
    const actionTrackerRef = useRef<ReturnType<typeof createLimenActionTracker>>();
    if (!actionTrackerRef.current) {
        actionTrackerRef.current = createLimenActionTracker((props) => trackAgentEvent('agent_action_result', props));
    }

    const stream = useLimenThreadStream({
        threadId: shouldConnect && !reattachDetached ? threadId : null,
        assistantId,
        spaceId,
        entry,
        onThreadCreated: shouldConnect ? setThreadId : undefined,
        onStreamDesynced: requestStreamReattach,
    });

    // QC 2026-08-24 实测：Abee 建 Bug / 建子任务成功后，对应列表页不刷新，要手动刷新才能
    // 看见新数据——不是表单发起的写操作，走不到 bugApi/workItemsApi mutation 的 onSuccess
    // invalidate。这里在唯一的共享消息流上补一道：扫描新出现的、真正写成功的工具调用，
    // 命中就 invalidate 对应列表（详见 limenActionResultInvalidation.ts）。
    // BUG-1881 同源问题：还要把受影响需求的"动态"时间线一并刷新，否则该需求页要手动刷新
    // 才能看到 Abee 刚做的操作。
    useEffect(() => {
        actionTrackerRef.current?.observe(stream.messages as Message[], stream.isLoading, threadId);
    }, [stream.messages, stream.isLoading, threadId]);

    const queryClient = useQueryClient();
    const processedWriteToolCallIdsRef = useRef(new Set<string>());
    useEffect(() => {
        const activityRefreshKeys = new Set<string>();
        const targets = collectLimenWriteInvalidationTargets(
            stream.messages,
            processedWriteToolCallIdsRef.current,
            activityRefreshKeys,
        );
        applyLimenWriteInvalidation(queryClient, targets);
        // 键形如 `${objectType}:${objectId}`，见 limenActionResultInvalidation.ts。
        for (const key of activityRefreshKeys) {
            // REQ-2847 回归兜底：object_id 可能是编号（REQ-2382）而 queryKey 用的是稳定
            // UUID，精确失效必然打不中。收到这个标记就把动态时间线整组重取。
            if (key === ACTIVITY_REFRESH_ALL_KEY) {
                scheduleAllActivityTimelinesRefresh(queryClient);
                continue;
            }
            const [objectType, objectId] = key.split(':');
            scheduleActivityTimelineRefresh(queryClient, objectType as Parameters<typeof scheduleActivityTimelineRefresh>[1], objectId);
            // T77：动态时间线和评论列表是同一实体的两种视图，实体被写过之后两者都可能变，
            // 但评论列表走的是 ['comments', entityType, entityId] 这套完全不同的 key，
            // 只刷时间线的话，Abee 发完评论当前页的评论区仍是旧的。
            void queryClient.invalidateQueries({ queryKey: ['comments', objectType, objectId] });
        }
    }, [stream.messages, queryClient]);

    /**
     * F25（2026-09-01 线上实测定位）：批量建单派给 subagent 之后，**数据是异步到达的，
     * 而且到达时间不可知**——今天实测最快 11 秒、最慢 8 分钟。上面那道失效只在
     * `stream.messages` 变化时跑，而 P-1 发作时 subagent 的写入不产生任何主线程消息，
     * 派发那一刻刷的那一次（数据还没建出来）之后就再也不刷了。用户于是看到：
     * 界面一直转圈、列表一直是旧的，而数据其实早就建好了。
     *
     * 所以在「派发未收口」这个窗口内定时重取，直到收口或超时。
     * **只读重取，不重发消息、不碰状态机**——这是它跟已撤除的自动恢复的本质区别。
     *
     * 窗口取 2 分钟：覆盖今天实测的绝大多数（11s/21s/38s/70s）；再长就变成对着一个
     * 已经救不回来的场景空耗请求，那时该由用户手动刷新，或等 limen 修好回传。
     */
    const dispatchPending = hasUnfinishedSubagentDispatch(stream.messages as never);
    useEffect(() => {
        if (!dispatchPending) return undefined;
        let ticks = 0;
        const timer = window.setInterval(() => {
            ticks += 1;
            applyLimenWriteInvalidation(queryClient, new Set(DISPATCH_REFRESH_TARGETS));
            if (ticks >= DISPATCH_REFRESH_MAX_TICKS) window.clearInterval(timer);
        }, DISPATCH_REFRESH_INTERVAL_MS);
        return () => window.clearInterval(timer);
    }, [dispatchPending, queryClient]);

    // 应用每次真正重启，threadId/resumeAttempted 都从头开始（纯内存 state，不落
    // localStorage），SDK 默认行为是 threadId 传 null 就新建一条空对话——用户体感
    // 是"每次打开都空白，之前的对话消失了"。这里复用历史会话列表同一个查询接口
    // （服务端已按 x-gate-user-id 强制隔离），自动接上"最近更新"的那一条，不用等
    // 用户手动点历史会话列表。提到 Provider 之后只跑一次，不再需要靠
    // resumeAttempted 防两个组件实例的竞态（虽然那份保险逻辑不冲突，继续复用它）。
    // 助手隔离 hotfix：再叠两层服务端过滤——assistant_id 隔业务、create_source 隔入口
    // （取值见 featureFlag.ts 的 getLimenCreateSource）。未配置 assistant_id 时空串不进
    // 过滤条件（useLimenThreads 内归一化），行为退回改前，不会把列表筛成 0 条。
    const { data: recentThreads, isSuccess: recentThreadsLoaded } = useLimenThreads(
        { assistantId, createSource: getLimenCreateSource(entry), legacyAssistantIds },
        // 普通页面初始化不依赖 Limen；用户打开 Abee 后才查询可恢复的历史。
        shouldConnect && resumable && overlayOpen,
    );
    useEffect(() => {
        // F26：只有恢复型入口才接回上次会话。一次性入口（动态区）每次都要干净上下文，
        // 自动恢复会把上一条实体的对话带过来，正是它当初要清空会话的原因。
        if (!resumable) return;
        if (!shouldConnect || resumeAttempted || threadId || !recentThreadsLoaded) {
            return;
        }
        const list = (recentThreads ?? []) as Thread[];
        if (list.length === 0) {
            markResumeAttempted();
            return;
        }
        const mine = list.filter((t) => threadBelongsToEntry(t, entry));
        if (mine.length === 0) {
            markResumeAttempted();
            return;
        }
        const mostRecent = [...mine].sort(
            (a, b) => Date.parse(b.updated_at) - Date.parse(a.updated_at),
        )[0];
        setThreadId(mostRecent.thread_id);
    }, [
        resumable,
        shouldConnect,
        resumeAttempted,
        threadId,
        recentThreadsLoaded,
        recentThreads,
        markResumeAttempted,
        setThreadId,
        entry,
    ]);

    // API 命令经 ref 转发，保证 apiValue 不随每个 token 换引用。
    const streamCommandsRef = useRef(stream);
    streamCommandsRef.current = stream;
    const stableCommands = useMemo(() => ({
        submit: (text: string, files?: FileInMessage[], onDispatched?: (index: number) => void) => {
            actionTrackerRef.current?.start(streamCommandsRef.current.messages as Message[], analyticsThreadIdRef.current);
            streamCommandsRef.current.submit(text, files, onDispatched);
        },
        stop: () => Promise.resolve(streamCommandsRef.current.stop()).then(() => undefined),
        retry: () => {
            actionTrackerRef.current?.start(streamCommandsRef.current.messages as Message[], analyticsThreadIdRef.current);
            return Promise.resolve(streamCommandsRef.current.retry()).then(() => undefined);
        },
        getMessages: () => streamCommandsRef.current.messages as Message[],
        getIsLoading: () => streamCommandsRef.current.isLoading,
        getError: () => streamCommandsRef.current.error,
    }), []);

    const apiValue = useMemo<LimenThreadStreamApi>(() => ({
        ...stableCommands,
        entry,
        assistantId,
        legacyAssistantIds,
        threadId,
        resetThread,
        adoptThreadId,
    }), [stableCommands, entry, assistantId, legacyAssistantIds, threadId, resetThread, adoptThreadId]);

    const liveValue = useMemo<LimenThreadStreamLive>(() => ({
        messages: stream.messages,
        streamActivitySignal: stream.streamActivitySignal,
        streamRevision: stream.streamRevision,
        isLoading: stream.isLoading,
        error: stream.error,
        interrupt: stream.interrupt,
        autoRetryAttempt: stream.autoRetryAttempt,
        stalled: stream.stalled,
        justStopped: stream.justStopped,
        guidance: stream.guidance,
        prolonged: stream.prolonged,
    }), [
        stream.messages,
        stream.streamActivitySignal,
        stream.streamRevision,
        stream.isLoading,
        stream.error,
        stream.interrupt,
        stream.autoRetryAttempt,
        stream.stalled,
        stream.justStopped,
        stream.guidance,
        stream.prolonged,
    ]);

    return (
        <LimenThreadStreamApiContext.Provider value={apiValue}>
            <LimenThreadStreamLiveContext.Provider value={liveValue}>
                {children}
            </LimenThreadStreamLiveContext.Provider>
        </LimenThreadStreamApiContext.Provider>
    );
}

function useMergedLimenThreadStream(
    api: LimenThreadStreamApi | null,
    live: LimenThreadStreamLive | null,
): LimenThreadStream | null {
    return useMemo(() => {
        if (!api || !live) return null;
        return {
            ...live,
            entry: api.entry,
            assistantId: api.assistantId,
            legacyAssistantIds: api.legacyAssistantIds,
            threadId: api.threadId,
            resetThread: api.resetThread,
            adoptThreadId: api.adoptThreadId,
            submit: api.submit,
            stop: api.stop,
            retry: api.retry,
        };
    }, [api, live]);
}

/** LimenAgentOverlay 的 floating/docked 两个实例都从这里读同一份共享状态。 */
export function useSharedLimenThreadStream(): LimenThreadStream {
    const api = useContext(LimenThreadStreamApiContext);
    const live = useContext(LimenThreadStreamLiveContext);
    const stream = useMergedLimenThreadStream(api, live);
    if (!stream) {
        throw new Error(
            'useSharedLimenThreadStream must be used within LimenThreadStreamProvider',
        );
    }
    return stream;
}

/** 动态区等可选接入点：Provider 外返回 null，不抛错。会随 live 高频更新。 */
export function useOptionalSharedLimenThreadStream(): LimenThreadStream | null {
    const api = useContext(LimenThreadStreamApiContext);
    const live = useContext(LimenThreadStreamLiveContext);
    return useMergedLimenThreadStream(api, live);
}

/** 只订 API/会话身份：不随 token 重渲染。动态区 Panel / Composer 用这份。 */
export function useOptionalSharedLimenThreadStreamApi(): LimenThreadStreamApi | null {
    return useContext(LimenThreadStreamApiContext);
}

/** 只订 live：流式卡片 / finalize 宿主用这份。 */
export function useOptionalSharedLimenThreadStreamLive(): LimenThreadStreamLive | null {
    return useContext(LimenThreadStreamLiveContext);
}
