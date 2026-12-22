/**
 * 把"某个对象变了"变成"重新拉对应的 query"（REQ-3774 子需求 C）。
 *
 * 两条通道，同一个出口：
 *   - SSE（C-3）：秒级，主通道；
 *   - 版本探针（C-2）：SSE 没连上时每 N 秒问一次，几十字节的返回体。
 *
 * 探针只在 SSE 断开时跑，且页面不可见时暂停——用户没在看的时候不必花这个钱。
 * 两者都只触发 invalidate，不携带业务数据，因此重复触发是安全的（最多多拉一次）。
 */
import { useEffect, useRef, useState } from 'react';
import { useQueryClient, type QueryClient } from '@tanstack/react-query';
import { isRequirementDeleting } from '@/api/requirementDeletion';
import {
    fetchRequirementVersion,
    openRealtimeStream,
    type RealtimeObject,
    type RealtimeSignal,
    type RequirementVersion,
} from '@/api/realtimeClient';

const DEFAULT_PROBE_INTERVAL_MS = 30_000;

/**
 * 事件名 → 要作废哪些 query。
 *
 * 匹配用前缀：后端的事件名是 `<资源>.<动作>`（artifact.created / work_item.updated…），
 * 前端关心的粒度只到资源。新增一个动作不需要改这张表。
 */
export function invalidateForSignal(queryClient: QueryClient, signal: RealtimeSignal) {
    const [resource] = signal.event.split('.');
    const objectId = signal.object_id;
    if (signal.object_type === 'requirement' && isRequirementDeleting(queryClient, objectId)) return;

    // 说明一件容易看错的事：这里的 object_id 是**收到这一帧的那个频道**的对象 id，
    // 不是事件源对象的 id。服务端在推 artifact.created 时，除了推给 artifact:<产物 id>，
    // 还会按归属再推一份到 requirement:<需求 id>——否则需求页订的是需求频道，
    // 产物事件永远到不了。所以在需求页收到 artifact.* 时，object_id 就是当前需求。
    switch (resource) {
        case 'artifact':
            // 两个产物 query 的 key 前缀相同（['requirement', id, 'artifacts', ...]），
            // 一次前缀 invalidate 覆盖。
            void queryClient.invalidateQueries({ queryKey: ['requirement', objectId, 'artifacts'] });
            break;
        case 'work_item':
            // 需求抽屉的任务列表用的是 ['work-items', query]（api/workItemsApi.ts），
            // 平台自己写入后作废的也是这个前缀（requirementApi.ts）。2026-09-10 test 实测：
            // 只作废 workbench/requirement 两个前缀，探针明明看到了变化、任务区却一动不动。
            void queryClient.invalidateQueries({ queryKey: ['work-items'] });
            void queryClient.invalidateQueries({ queryKey: ['workbench', 'work-items'] });
            void queryClient.invalidateQueries({ queryKey: ['workbench', 'board'] });
            void queryClient.invalidateQueries({ queryKey: ['requirement', objectId] });
            break;
        case 'node':
            void queryClient.invalidateQueries({ queryKey: ['requirement-node-schedules', objectId] });
            void queryClient.invalidateQueries({ queryKey: ['requirement', objectId] });
            break;
        case 'activity':
            // 动态区的 key 是 ['activity-timeline', objectType, objectId]，
            // 对象类型这一层在帧里拿不到，用前缀作废整棵——动态区通常只开一个。
            void queryClient.invalidateQueries({ queryKey: ['activity-timeline'] });
            break;
        case 'requirement':
        case 'bug':
            void queryClient.invalidateQueries({ queryKey: ['requirement', objectId] });
            void queryClient.invalidateQueries({ queryKey: ['workbench'] });
            break;
        default:
            // 认不出的资源不做任何事。宁可少刷一次，也不要因为一个没见过的事件名
            // 把整页的 query 全部作废。
            break;
    }
}

/** 版本探针发现哪一块变了，就只刷那一块。 */
export function invalidateForVersionDiff(
    queryClient: QueryClient,
    requirementId: string,
    previous: RequirementVersion,
    next: RequirementVersion,
) {
    if (isRequirementDeleting(queryClient, requirementId)) return;
    if (previous.artifacts !== next.artifacts) {
        void queryClient.invalidateQueries({ queryKey: ['requirement', requirementId, 'artifacts'] });
    }
    if (previous.work_items !== next.work_items) {
        // 与 invalidateForSignal 的 work_item 分支同一组 key，见那里的注释。
        void queryClient.invalidateQueries({ queryKey: ['work-items'] });
        void queryClient.invalidateQueries({ queryKey: ['workbench', 'work-items'] });
        void queryClient.invalidateQueries({ queryKey: ['requirement', requirementId] });
    }
    if (previous.activity !== next.activity) {
        void queryClient.invalidateQueries({ queryKey: ['activity-timeline'] });
    }
    if (previous.schedules !== next.schedules) {
        void queryClient.invalidateQueries({ queryKey: ['requirement-node-schedules', requirementId] });
    }
}

export interface UseRealtimeOptions {
    /** 探针针对哪个需求。不给就不跑探针，只有 SSE。 */
    probeRequirementId?: string;
    enabled?: boolean;
}

/**
 * 订阅一组对象的变更信号。objects 变化时会重连——因此调用方要保证它的引用稳定
 * （用 useMemo 或直接传字面量数组的元素级依赖）。
 */
export function useRealtime(objects: RealtimeObject[], options: UseRealtimeOptions = {}) {
    const queryClient = useQueryClient();
    const { probeRequirementId, enabled = true } = options;
    // 用 key 串做依赖，避免调用方每次渲染都传新数组导致反复重连。
    const objectsKey = objects.map((object) => `${object.type}:${object.id}`).sort().join(',');
    const connectedRef = useRef(false);
    /**
     * 服务端说现在能不能用 SSE（探针下发的 sse_enabled，即 Nacos 的 Realtime.SSE.Enabled）。
     *
     * **初值必须是 false**：在服务端明确说"能用"之前一条连接都不建。
     * 2026-09-16 生产 P0 的教训——网关没给 /api/realtime/ 放行流式响应时，
     * 连接会卡在"既不成功也不失败"，长期占着连接名额，最后把同域名下的正常接口饿死。
     * 前端靠 EventSource 的 onerror 分辨不出这种情况，所以只能等服务端发话。
     *
     * 代价：本 hook 的 SSE 依赖探针这条通道来得知开关，因此不传 probeRequirementId 时
     * SSE 不会启用。当前唯一调用方（BoardPageV5）一直传，不影响；将来新增调用方要留意。
     */
    const [sseAllowedByServer, setSseAllowedByServer] = useState(false);

    useEffect(() => {
        if (!sseAllowedByServer || !enabled || objectsKey === '') return undefined;
        const parsed: RealtimeObject[] = objectsKey.split(',').map((item) => {
            const [type, ...rest] = item.split(':');
            return { type: type as RealtimeObject['type'], id: rest.join(':') };
        });
        connectedRef.current = false;
        const stream = openRealtimeStream(parsed, {
            onConnected: () => {
                connectedRef.current = true;
            },
            onDisconnected: () => {
                connectedRef.current = false;
            },
            onSignal: (signal) => invalidateForSignal(queryClient, signal),
        });
        return () => {
            connectedRef.current = false;
            stream.close();
        };
    }, [sseAllowedByServer, enabled, objectsKey, queryClient]);

    useEffect(() => {
        if (!enabled || !probeRequirementId) return undefined;
        let cancelled = false;
        let timer: ReturnType<typeof setTimeout> | undefined;
        let previous: RequirementVersion | null = null;
        let intervalMs = DEFAULT_PROBE_INTERVAL_MS;

        const tick = async () => {
            if (cancelled) return;
            // SSE 连着就不探——主通道已经覆盖了，探针纯属多余流量。
            // 页面不可见也不探：用户没在看的时候不必花这个钱。
            if (!connectedRef.current && !document.hidden) {
                try {
                    const next = await fetchRequirementVersion(probeRequirementId);
                    if (cancelled) return;
                    // 服务端一旦说"可以了"（网关放行 + Nacos 改回 true），这里会让上面那个
                    // effect 重跑并建连接——**不需要重新发前端**，最迟一个探针周期自动恢复。
                    setSseAllowedByServer(next.sse_enabled);
                    if (next.probe_interval_seconds > 0) {
                        // 频率由服务端下发，改 Nacos 就能调，不必发一次前端。
                        intervalMs = next.probe_interval_seconds * 1_000;
                    }
                    if (previous) invalidateForVersionDiff(queryClient, probeRequirementId, previous, next);
                    previous = next;
                } catch {
                    // 探针失败不提示、不重试加速：它本来就是兜底，
                    // 真出问题的时候用户还有 C-1 的聚焦刷新。
                }
            }
            timer = setTimeout(() => void tick(), intervalMs);
        };

        // 第一次采样立刻做，不等一个周期：探针靠"前后两次不同"发现变化，基准越早建立，
        // 盲区越小。2026-09-10 test 实测：页面重载后第一次采样在 30 秒后，
        // 恰好落在一次外部写入之后——基准里已经是新值，那次变更永远没被发现。
        void tick();
        return () => {
            cancelled = true;
            if (timer) clearTimeout(timer);
        };
    }, [enabled, probeRequirementId, queryClient]);
}
