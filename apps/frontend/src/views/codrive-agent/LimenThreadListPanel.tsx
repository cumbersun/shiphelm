import { useContext } from 'react';
import { LimenScopeContext } from './store/limenSessionStore';
import { useMemo } from 'react';
import { useQueries } from '@tanstack/react-query';
import { createLimenStreamClient } from '@/api/limen/client';
import { IconLoader2, IconX } from '@/ui/icons';
import type { Message, Thread } from '@langchain/langgraph-sdk';
import { useLimenThreads } from '@/hooks/useLimenThreads';
import { extractMessageText } from './limenMessageAdapter';
import { getLimenCreateSource } from './featureFlag';
import type { LimenEntry } from './LimenThreadStreamContext';
import { stripContextBlock } from '@/utils/pageContext';
import { stripMentionsBlock } from '@/utils/limenMentions';
import { stripAttachmentsBlock } from '@/utils/limenAttachments';

type LimenThreadListPanelProps = {
    /** 本面板挂在哪个入口下：只列该入口自己的会话（服务端按 create_source 过滤）。 */
    entry: LimenEntry;
    /** 运行时拉到的 limen 助手 id（来自共享上下文，Nacos 下发）；服务端按它隔离业务。 */
    assistantId: string;
    /** 迁移期的旧助手 id 列表；老会话还挂在这些 id 上，要额外拉一路并入列表。 */
    legacyAssistantIds?: readonly string[];
    currentThreadId: string | null;
    onSelect: (threadId: string) => void;
    onClose: () => void;
};

const TITLE_MAX_CHARS = 40;
/** 最多为多少条缺标题的会话回补 state（每条一个请求，限流防止打开面板即刷屏）。 */
const TITLE_BACKFILL_LIMIT = 15;

/**
 * 会话标题优先用服务端 extracted.title（threads/search 默认不返回 values，
 * 所以取不到消息体；实测该字段就是首条用户消息的截断版）；退路是本地 values。
 * 两条路径都要剥掉 T5 的 <page_context> 块——注意服务端截断可能把该块截成
 * 半截（没有闭合标签），正则匹配不到，所以额外兜一个"未闭合前缀"的剥离。
 */
function stripLeadingContextBlock(raw: string): string {
    const stripped = stripAttachmentsBlock(stripMentionsBlock(stripContextBlock(raw))).trim();
    if (stripped && !stripped.startsWith('<page_context>')) return stripped;
    // 截断导致标签未闭合：整段都是上下文块，没有可读正文。
    return '';
}

function resolveThreadTitle(thread: Thread, backfilledText?: string): string {
    if (backfilledText) {
        const text = stripLeadingContextBlock(backfilledText);
        if (text) return text.length > TITLE_MAX_CHARS ? `${text.slice(0, TITLE_MAX_CHARS)}…` : text;
    }
    const extractedTitle = (thread as { extracted?: { title?: string } }).extracted?.title;
    if (typeof extractedTitle === 'string') {
        const text = stripLeadingContextBlock(extractedTitle);
        if (text) return text.length > TITLE_MAX_CHARS ? `${text.slice(0, TITLE_MAX_CHARS)}…` : text;
    }
    const values = thread.values as { messages?: Message[] } | undefined;
    const firstHuman = values?.messages?.find((m) => m.type === 'human');
    if (firstHuman) {
        const text = stripLeadingContextBlock(extractMessageText(firstHuman.content));
        if (text) return text.length > TITLE_MAX_CHARS ? `${text.slice(0, TITLE_MAX_CHARS)}…` : text;
    }
    return '未命名会话';
}

/** 相对时间，够用即可（不引第三方库）。 */
function formatRelativeTime(iso: string): string {
    const ts = Date.parse(iso);
    if (Number.isNaN(ts)) return '';
    const diffMinutes = Math.floor((Date.now() - ts) / 60_000);
    if (diffMinutes < 1) return '刚刚';
    if (diffMinutes < 60) return `${diffMinutes} 分钟前`;
    const diffHours = Math.floor(diffMinutes / 60);
    if (diffHours < 24) return `${diffHours} 小时前`;
    const diffDays = Math.floor(diffHours / 24);
    if (diffDays < 30) return `${diffDays} 天前`;
    return new Date(ts).toLocaleDateString('zh-CN');
}

/**
 * T9 第四批：聊天历史管理。
 * 服务端按 x-gate-user-id 强制过滤 owner（V1 已验证隔离）；助手隔离 hotfix 之后再叠
 * assistant_id（隔业务）+ create_source（隔入口）两层服务端过滤，前端不做归属判断，
 * 直接展示 threads.search 返回的列表；点击切换 threadId，历史由 SDK useStream
 * 按 threadId 自动恢复，前端不用自己搬消息。
 */
export function LimenThreadListPanel({
    entry,
    assistantId,
    legacyAssistantIds,
    currentThreadId,
    onSelect,
    onClose,
}: LimenThreadListPanelProps) {
    const { data, isLoading, isError, refetch } = useLimenThreads({
        assistantId,
        createSource: getLimenCreateSource(entry),
        legacyAssistantIds,
    });
    const scope = useContext(LimenScopeContext);
    const client = useMemo(() => createLimenStreamClient(undefined, scope.spaceId), [scope.spaceId]);
    const threads = useMemo(() => {
        const list = (data ?? []) as Thread[];
        return [...list].sort((a, b) => Date.parse(b.updated_at) - Date.parse(a.updated_at));
    }, [data]);

    // 服务端 extracted.title 是首条用户消息的截断版，而首问通常以 T5 的
    // <page_context> 块开头，截断后正文没了——对这些会话按需回补真实标题
    // （GET /threads/:id/state，T1 白名单内）；限流 + react-query 缓存，不会反复打。
    const needBackfill = useMemo(
        () =>
            threads
                .filter((t) => !resolveThreadTitle(t) || resolveThreadTitle(t) === '未命名会话')
                .slice(0, TITLE_BACKFILL_LIMIT)
                .map((t) => t.thread_id),
        [threads],
    );
    const backfillResults = useQueries({
        queries: needBackfill.map((threadId) => ({
            queryKey: ['limen-thread-title', scope.key, threadId],
            staleTime: 5 * 60_000,
            queryFn: async () => {
                const state = await client.threads.getState(threadId);
                const messages = (state.values as { messages?: Message[] } | undefined)?.messages ?? [];
                const firstHuman = messages.find((m) => m.type === 'human');
                return firstHuman ? extractMessageText(firstHuman.content) : '';
            },
        })),
    });
    const backfilledTitleById = useMemo(() => {
        const map = new Map<string, string>();
        needBackfill.forEach((threadId, index) => {
            const text = backfillResults[index]?.data;
            if (typeof text === 'string' && text) map.set(threadId, text);
        });
        return map;
    }, [needBackfill, backfillResults]);

    return (
        <div
            data-block="limen-thread-list"
            className="absolute inset-0 z-40 flex flex-col bg-[var(--app-surface)]"
        >
            <div className="flex h-11 flex-none items-center gap-2 border-b [border-bottom-style:solid] [border-bottom-color:var(--app-border)] px-4">
                <span className="flex-1 text-[13px] font-semibold text-[var(--app-text)]">历史会话</span>
                <button
                    type="button"
                    onClick={onClose}
                    title="返回当前对话"
                    aria-label="返回当前对话"
                    className="flex h-7 w-7 flex-none items-center justify-center rounded-md text-[var(--app-text-muted)] hover:bg-[var(--app-surface-alt)] hover:text-[var(--app-text)]"
                >
                    <IconX size={14} stroke={1.5} aria-hidden />
                </button>
            </div>

            <div className="min-h-0 flex-1 overflow-y-auto px-2 py-2">
                {isLoading && (
                    <div className="flex items-center justify-center gap-2 py-8 text-[12px] text-[var(--app-text-muted)]">
                        <IconLoader2 size={12} stroke={1.5} className="animate-spin" aria-hidden /> 正在加载会话…
                    </div>
                )}
                {isError && (
                    <div className="px-2 py-8 text-center text-[12px] text-[var(--app-text-muted)]">
                        会话列表加载失败
                        <button
                            type="button"
                            onClick={() => void refetch()}
                            className="ml-2 rounded-md border border-solid border-[var(--app-border)] px-2 py-0.5 text-[12px] text-[var(--app-text)] hover:bg-[var(--app-surface-alt)]"
                        >
                            重试
                        </button>
                    </div>
                )}
                {!isLoading && !isError && threads.length === 0 && (
                    <div className="px-2 py-8 text-center text-[12px] text-[var(--app-text-muted)]">
                        还没有历史会话
                    </div>
                )}
                {threads.map((thread) => {
                    const isCurrent = thread.thread_id === currentThreadId;
                    return (
                        <button
                            key={thread.thread_id}
                            type="button"
                            onClick={() => onSelect(thread.thread_id)}
                            data-current={isCurrent || undefined}
                            className={[
                                'mb-1 flex w-full flex-col items-start gap-0.5 rounded-md px-2.5 py-2 text-left',
                                isCurrent
                                    ? 'bg-[color-mix(in_srgb,var(--app-accent)_10%,var(--app-surface))]'
                                    : 'hover:bg-[var(--app-surface-alt)]',
                            ].join(' ')}
                        >
                            <span className="line-clamp-2 w-full break-words text-[13px] leading-[1.45] text-[var(--app-text)]">
                                {resolveThreadTitle(thread, backfilledTitleById.get(thread.thread_id))}
                            </span>
                            <span className="text-[11px] text-[var(--app-text-muted)]">
                                {formatRelativeTime(thread.updated_at)}
                                {isCurrent ? ' · 当前会话' : ''}
                            </span>
                        </button>
                    );
                })}
            </div>
        </div>
    );
}
