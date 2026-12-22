/**
 * 界面对"外部写入"的感知（REQ-3774 子需求 C）。
 *
 * 要解决的现象很具体：人停在需求详情页不动，另一个人（或 Agent 经 MCP）改了同一个
 * 需求的产物，页面上什么也不会发生——直到手动刷新。此前前端对"自己没发起过的变更"
 * 完全没有感知通道，所有刷新都挂在自己的 mutation 成功回调上。
 *
 * 三档，互不依赖，任何一档出问题都不会让页面比改动之前更差：
 *   C-1 聚焦刷新——切走再切回来就重拉（已在各 query 上逐个打开）；
 *   C-3 SSE 主通道——本文件，秒级；
 *   C-2 版本探针——SSE 没连上时每 N 秒问一次"变了没"，几十字节。
 *
 * 这里只收信号不收数据：帧里只有"什么对象变了"，收到后自己去 invalidate 重新拉。
 */
import { request } from '@/utils/request';

export type RealtimeObjectType = 'requirement' | 'work_item' | 'bug';

export interface RealtimeObject {
    type: RealtimeObjectType;
    id: string;
}

export interface RealtimeSignal {
    event: string;
    object_type: RealtimeObjectType;
    object_id: string;
    changed_at?: string;
    /** agent 或 human。前端不据此改行为，但排查"页面没刷新"时第一个要看它。 */
    source?: string;
}

export interface RealtimeConnectedFrame {
    type: 'connected';
    objects: string[];
    /** 服务端判定当前用户看不见、因此没有订阅的对象。不静默丢是刻意的。 */
    denied: string[];
    at: number;
}

export interface RequirementVersion {
    artifacts: string;
    work_items: string;
    activity: string;
    schedules: string;
    probe_interval_seconds: number;
    /**
     * 服务端说"现在该不该建 SSE 连接"，取值就是 Nacos 的 `Realtime.SSE.Enabled`。
     *
     * 前端**不另设开关**：两个开关必然漂移。EventSource 的 onerror 拿不到状态码，
     * 前端自己分不清"服务端关了"和"网络抖了一下"，所以这件事必须由服务端告知。
     * 缺字段时按 false 处理（见 normalizeRequirementVersion）——老后端还没下发这个字段时
     * 宁可不连，也不要在网关没放行的环境里重演 2026-09-16 那次 P0。
     */
    sse_enabled: boolean;
}

/** 断线重连的退避区间：1s 起步，翻倍，封顶 30s。 */
const RECONNECT_MIN_MS = 1_000;
const RECONNECT_MAX_MS = 30_000;

/**
 * 连续失败到这个次数就不再重连。
 *
 * 为什么要有这个上限：EventSource 的 onerror **拿不到 HTTP 状态码**，
 * "服务端把 SSE 关了（503）"与"网络抖了一下"走的是同一条回调，前端区分不了。
 * 没有上限时，服务端一旦长期不可用（例如 Nacos 把 Realtime.SSE.Enabled 关掉，
 * 要等网关侧放行流式响应之后才会重新打开），每个页签都会每 30 秒重试一次、
 * 永远不停——控制台和 Network 面板被红色报错刷屏，请求也是纯粹的浪费。
 * 2026-09-16 生产 P0 期间把 SSE 关掉之后就是这个现象。
 *
 * 停掉重连是安全的：兜底的版本探针（C-2）是另一个独立的循环，它的判据是
 * "SSE 没连上"，因此这里停得越干脆，探针反而跑得越稳——页面的实时性由它保底。
 * 代价是服务端重新打开 SSE 之后，已经停掉的页签要等用户切换需求或刷新才会重连；
 * 而重新打开本身就要重启 api，是一次发布动作，这个代价可以接受。
 */
const MAX_CONSECUTIVE_FAILURES = 3;

export function realtimeObjectKey(object: RealtimeObject): string {
    return `${object.type}:${object.id}`;
}

export function buildRealtimeStreamUrl(objects: RealtimeObject[]): string {
    const value = objects.map(realtimeObjectKey).join(',');
    return `/api/realtime/stream?objects=${encodeURIComponent(value)}`;
}

export interface RealtimeStreamHandlers {
    onSignal: (signal: RealtimeSignal) => void;
    /** 连上了：参数是服务端确认订阅成功的对象，以及被拒的那些。 */
    onConnected?: (frame: RealtimeConnectedFrame) => void;
    /** 掉线了。前端据此切回探针模式。 */
    onDisconnected?: () => void;
}

export interface RealtimeStream {
    close: () => void;
}

/**
 * 打开一条实时信号连接。
 *
 * 用 EventSource 而不是 fetch+ReadableStream：EventSource 自带断线重连与
 * Last-Event-ID，而这条通道只推信号、不需要自定义请求头。
 * 同源 cookie 会自动带上，与页面其它请求同一套鉴权。
 *
 * 服务端在 SSE 被关掉时返回 503，EventSource 会走 onerror——与网络断开同一条路径，
 * 前端一视同仁地退回探针，不必区分"关掉了"和"连不上"。
 * 正因为区分不了，连续失败 MAX_CONSECUTIVE_FAILURES 次就彻底停手，
 * 不能无限重试（见该常量的注释）。
 */
export function openRealtimeStream(
    objects: RealtimeObject[],
    handlers: RealtimeStreamHandlers,
): RealtimeStream {
    if (objects.length === 0) {
        return { close: () => undefined };
    }
    let source: EventSource | null = null;
    let retryTimer: ReturnType<typeof setTimeout> | undefined;
    let backoff = RECONNECT_MIN_MS;
    let closed = false;
    let consecutiveFailures = 0;

    const connect = () => {
        if (closed) return;
        source = new EventSource(buildRealtimeStreamUrl(objects));
        source.onopen = () => {
            // 连上过就把预算还回去：之后再断是新的一轮故障，应当重新享有完整的重试次数。
            backoff = RECONNECT_MIN_MS;
            consecutiveFailures = 0;
        };
        source.onmessage = (event) => {
            let payload: unknown;
            try {
                payload = JSON.parse(event.data as string);
            } catch {
                return;
            }
            if (!payload || typeof payload !== 'object') return;
            const frame = payload as Record<string, unknown>;
            if (frame.type === 'ping') return;
            if (frame.type === 'connected') {
                handlers.onConnected?.(frame as unknown as RealtimeConnectedFrame);
                return;
            }
            if (typeof frame.object_type === 'string' && typeof frame.object_id === 'string') {
                handlers.onSignal(frame as unknown as RealtimeSignal);
            }
        };
        source.onerror = () => {
            // EventSource 自己也会重连，但它的节奏不可控（浏览器实现各异），
            // 而我们需要"断开期间切回探针"这个明确的状态。所以自己关掉自己退避重连。
            source?.close();
            source = null;
            handlers.onDisconnected?.();
            if (closed) return;
            consecutiveFailures += 1;
            if (consecutiveFailures >= MAX_CONSECUTIVE_FAILURES) {
                // 停手。注意这里**不**动 onDisconnected 的语义——上面已经通知过了，
                // 调用方据此把自己标成"没连上"，探针会一直跑下去。
                return;
            }
            retryTimer = setTimeout(connect, backoff);
            backoff = Math.min(backoff * 2, RECONNECT_MAX_MS);
        };
    };

    connect();

    return {
        close: () => {
            closed = true;
            if (retryTimer) clearTimeout(retryTimer);
            source?.close();
            source = null;
        },
    };
}

/** C-2 版本探针：四类协作数据各自的最后变更时刻，返回体几十字节。 */
export async function fetchRequirementVersion(requirementId: string): Promise<RequirementVersion> {
    const { data } = await request.get<unknown>(
        `/api/requirements/${encodeURIComponent(requirementId)}/version`,
        { skipErrorToast: true },
    );
    return normalizeRequirementVersion(data);
}

/**
 * 把 /version 的返回体整成扁平的 RequirementVersion。
 *
 * request.get 拿到的是平台信封 { code, message, data: {...} }，此前这里把信封当成
 * RequirementVersion 直接返回：每一轮 next.work_items 都是 undefined，
 * `undefined !== undefined` 永远为假——探针 30 秒跑得很勤快，却一次作废都不会发生。
 * 2026-09-10 test 实测：写入后探针跑了两轮、/version 明明变了、页面纹丝不动，根因就是这里。
 * 信封与扁平两种形状都收，字段缺失给空串，别让一个形状差异把整条兜底链路无声关掉。
 */
export function normalizeRequirementVersion(raw: unknown): RequirementVersion {
    const record = (raw && typeof raw === 'object') ? raw as Record<string, unknown> : {};
    const inner = (record.data && typeof record.data === 'object' && !('work_items' in record))
        ? record.data as Record<string, unknown>
        : record;
    const str = (v: unknown) => (typeof v === 'string' ? v : '');
    const interval = Number(inner.probe_interval_seconds);
    return {
        artifacts: str(inner.artifacts),
        work_items: str(inner.work_items),
        activity: str(inner.activity),
        schedules: str(inner.schedules),
        probe_interval_seconds: Number.isFinite(interval) && interval > 0 ? interval : 0,
        // 只认真正的 true。缺字段、null、字符串 "false" 一律当关闭——
        // 这个开关是"要不要发请求"的闸门，含糊的取值必须倒向不发。
        sse_enabled: inner.sse_enabled === true,
    };
}
