import { useContext } from 'react';
import { LimenScopeContext } from '@/views/codrive-agent/store/limenSessionStore';
import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import type { Thread } from '@langchain/langgraph-sdk';
import { createLimenStreamClient } from '@/api/limen/client';

/**
 * 会话列表过滤条件。两项都是 limen 服务端**真正会拼进 SQL** 的字段
 * （thread_service.py 的 _append_create_source_filter 白名单）：
 * - `createSource` 是**主判据**：隔离入口（悬浮窗 ↔ 评论区），同时天然只圈住 Abee 自己的
 *   会话（`codrive-abee-*` 这个取值只有我们写）。
 * - `assistantId` **不作主判据，只用于兜底捞老会话**（见 legacyAssistantIds）。
 *
 * 为什么 assistant_id 不能当主判据（2026-09-07 test 实测，别再改回去）：
 * **它不是我们能控制的字段——limen 会在每次提交 run 时把 thread 的 metadata.assistant_id
 * 自动改写成本次 run 用的那个 id。** 实测：一条 assistant_id 为旧助手的老会话，用新
 * assistantId 提交一次 run 之后，它的 assistant_id 当场变成了新 id。
 *
 * 于是"assistant_id AND create_source"这种组合过滤会制造一个**两头落空**的空洞：老会话被
 * 用户点开聊了一句 → assistant_id 被改成新的（旧路查不到了）→ 而它身上又没有 create_source
 * （新路的 AND 也不满足）→ 这条会话从所有列表里消失。实测确认过这个空洞真实存在。
 * 把主判据换成我们自己独占、系统不会动的 create_source，空洞就不存在了；
 * 附带好处：以后再换助手 id，历史列表完全不受影响。
 *
 * 白名单之外的 metadata 字段传了会被**静默忽略**（不报错、照样返回全量），
 * 所以别往这里加新字段来做隔离，要加先确认服务端白名单收不收。
 */
/** 单路查询的条数上限；合并后仍按这个数截断，列表长度对用户保持不变。 */
export const LIMEN_THREAD_PAGE_SIZE = 50;

export interface LimenThreadFilter {
    assistantId?: string | null;
    createSource?: string | null;
    /**
     * 迁移期兼容：切到 Codrive 专用助手之前的老会话还挂在这些旧助手 id 上（来自 Nacos
     * `Limen.LegacyAssistantIDs`，经 /api/abee/config 下发）。给了就额外各拉一路并入列表，
     * 空数组表示迁移期结束、只查新助手。
     */
    legacyAssistantIds?: readonly string[];
}

/**
 * 老会话是 Abee 的、还是"被借用的那个助手"自己业务的？
 *
 * 旧 id 是**共用**的——Abee 当初借的就是别的业务（如 Codriver-需求助手）的助手，所以按旧
 * assistant_id 拉回来的列表里两边的会话都有。判据用 `metadata.source === 'abee'`：这是
 * T4 起前端建 thread 后就补写的标记（`{ source: 'abee', entry }`），只有我们自己写，
 * 别的业务不会有。**这一步不能省**——省了就等于把当初"双向污染"那个 bug 原样请回来。
 *
 * 代价：当年那次打标是 best-effort（失败只打 warn），个别没打上标的老会话认不出来、
 * 捞不回——没有别的判据可用，只能接受。
 */
export function isLegacyAbeeThread(thread: Pick<Thread, 'metadata'>): boolean {
    return (thread.metadata as { source?: unknown } | undefined)?.source === 'abee';
}

/**
 * 合并新旧两路会话：按 thread_id 去重（新路优先，它的 metadata 更全），
 * 再按 updated_at 倒序，最后截到 limit 条。
 *
 * 排序放在合并之后而不是各路自己排——两路各自最新的几条穿插在一起才是用户眼里的"最近"，
 * 分别排完直接拼接会让旧会话整体沉到底部，"最近一条"就选错了。
 */
export function mergeLimenThreadLists(
    primary: readonly Thread[],
    legacy: readonly Thread[],
    limit = LIMEN_THREAD_PAGE_SIZE,
): Thread[] {
    const byId = new Map<string, Thread>();
    for (const thread of primary) byId.set(thread.thread_id, thread);
    for (const thread of legacy) {
        if (!byId.has(thread.thread_id)) byId.set(thread.thread_id, thread);
    }
    return [...byId.values()]
        .sort((a, b) => Date.parse(b.updated_at) - Date.parse(a.updated_at))
        .slice(0, limit);
}



/** 空串/纯空白一律当成"没配"——塞进过滤条件会筛出 0 条，表现为"历史全没了"。 */
function normalizeFilterValue(value: string | null | undefined): string | null {
    const trimmed = value?.trim();
    return trimmed ? trimmed : null;
}

/**
 * 过滤条件 → `threads.search` 的 metadata 参数。
 * 没有任何有效条件时返回 undefined（请求里不带 metadata 键，行为与改前完全一致）。
 */
export function buildLimenThreadSearchMetadata(filter: LimenThreadFilter = {}): Record<string, string> | undefined {
    const metadata: Record<string, string> = {};
    const createSource = normalizeFilterValue(filter.createSource);
    if (createSource) metadata.create_source = createSource;
    return Object.keys(metadata).length > 0 ? metadata : undefined;
}

/**
 * 会话列表，按 assistantId + createSource 在服务端过滤。移植自 limen webui 的
 * core/hooks/use-threads.ts——它的 sidebar 是传了 assistantId 的，我们移植时两个调用点
 * 都漏传，等于完全不隔离，会把同一用户名下别的业务的会话一并列出来
 * （hotfix/20260904-abee-assistant-isolation 补上）。
 */
export function useLimenThreads(filter: LimenThreadFilter = {}, enabled = true) {
    // 历史查询失败直接交给手动重试，避免 SDK 与 React Query 两层重试放大停服请求。
    const scope = useContext(LimenScopeContext);
    const client = useMemo(() => createLimenStreamClient({ maxRetries: 0 }, scope.spaceId), [scope.spaceId]);
    const metadata = buildLimenThreadSearchMetadata(filter);
    // 只保留有效且不等于当前助手的旧 id：空数组时下面整条旧路都不会发请求，
    // 迁移期结束后清空 Nacos 即自动退场。
    const legacyIds = useMemo(() => {
        const current = filter.assistantId?.trim() ?? '';
        const seen = new Set<string>(current ? [current] : []);
        const result: string[] = [];
        for (const raw of filter.legacyAssistantIds ?? []) {
            const id = raw?.trim();
            if (!id || seen.has(id)) continue;
            seen.add(id);
            result.push(id);
        }
        return result;
    }, [filter.assistantId, filter.legacyAssistantIds]);

    return useQuery({
        queryKey: [
            'limen-threads',
            scope.key,
            filter.assistantId ?? null,
            metadata?.create_source ?? null,
            legacyIds.join(','),
        ],
        // F26：一次性入口（动态区等）不做"接回上次会话"，这条列表查询对它没有意义。
        // 动态区面板在页面上可能同时挂多个实例，不关掉会平白多打若干次请求。
        enabled,
        retry: false,
        retryOnMount: false,
        refetchOnWindowFocus: false,
        refetchOnReconnect: false,
        queryFn: async () => {
            const primaryPromise = metadata
                ? client.threads.search({ limit: LIMEN_THREAD_PAGE_SIZE, metadata })
                : client.threads.search({ limit: LIMEN_THREAD_PAGE_SIZE });
            if (legacyIds.length === 0) return (await primaryPromise) as Thread[];

            // 旧路只按 assistant_id 查：老会话身上根本没有 create_source（那是本次隔离
            // hotfix 才开始写的），带上这个条件会把它们全筛掉，等于白查。
            const legacyPromises = legacyIds.map((assistantId) =>
                client.threads
                    .search({ limit: LIMEN_THREAD_PAGE_SIZE, metadata: { assistant_id: assistantId } })
                    // 旧路失败不能连累主列表：老会话捞不到最多是"历史少几条"，
                    // 主列表挂掉才是真事故。
                    .catch((error) => {
                        console.warn('[useLimenThreads] legacy thread query failed', { assistantId, error });
                        return [] as Thread[];
                    }),
            );
            const [primary, ...legacyLists] = await Promise.all([primaryPromise, ...legacyPromises]);
            const legacy = legacyLists.flat().filter(isLegacyAbeeThread);
            return mergeLimenThreadLists(primary as Thread[], legacy);
        },
    });
}
