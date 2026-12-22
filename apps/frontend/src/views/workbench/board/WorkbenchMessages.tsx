import { memo, useEffect, useMemo, useRef } from 'react';
import { WorkbenchVirtualRows } from './WorkbenchVirtualRows';
import { ChevronRight } from 'lucide-react';
import type { WorkbenchMention } from '@/api/workbenchApi';
import { parseActivityMentionHref } from '@/components/activity/activityMentionMarkdown';
import { EmptyState } from '@/ui/EmptyState';
import { TaskProgressCommentBody } from '@/components/activity/TaskProgressCommentBody';
import { resolveAbeeAwareAvatarUrl } from '@/components/activity/abeeAvatar';
import { taskRemindPath } from '@/views/requirement-lifecycle/taskRemindLink';

interface WorkbenchMessagesProps {
    mentions: WorkbenchMention[];
    loading: boolean;
    /** 筛选后为空时替换默认文案。 */
    emptyLabel?: string;
    activeCommentId?: string;
    hasMore?: boolean;
    loadingMore?: boolean;
    loadMoreFailed?: boolean;
    onLoadMore?: () => void;
    onOpen: (mention: WorkbenchMention) => void;
    onComplete?: (mention: WorkbenchMention) => void;
}

function formatMessageTime(value: string) {
    const timestamp = new Date(value).getTime();
    if (!Number.isFinite(timestamp)) return '';
    const elapsed = Math.max(0, Date.now() - timestamp);
    const minutes = Math.floor(elapsed / 60_000);
    if (minutes < 1) return '刚刚';
    if (minutes < 60) return `${minutes}分钟前`;
    const hours = Math.floor(minutes / 60);
    if (hours < 24) return `${hours}小时前`;
    const days = Math.floor(hours / 24);
    if (days < 30) return `${days}天前`;
    const date = new Date(timestamp);
    const year = date.getFullYear();
    const month = String(date.getMonth() + 1).padStart(2, '0');
    const day = String(date.getDate()).padStart(2, '0');
    return `${year}-${month}-${day}`;
}

type MessageContentPart =
    | { key: string; type: 'text'; value: string }
    | { key: string; type: 'mention'; userId: string; username: string };

function parseMessageContent(value: string): MessageContentPart[] {
    const content = value.trim();
    const parts: MessageContentPart[] = [];
    const pattern = /\[([^\]]+)]\((#activity-mention-[^)]+)\)/g;
    let cursor = 0;
    let match: RegExpExecArray | null;
    while ((match = pattern.exec(content)) !== null) {
        const userId = parseActivityMentionHref(match[2]);
        if (!userId) continue;
        if (match.index > cursor) {
            parts.push({
                key: `text-${cursor}`,
                type: 'text',
                value: content.slice(cursor, match.index).replace(/\(#activity-mention-[^)]+\)/g, ''),
            });
        }
        parts.push({
            key: `mention-${match.index}-${userId}`,
            type: 'mention',
            userId,
            username: match[1].replace(/^@/, '').trim() || '用户',
        });
        cursor = pattern.lastIndex;
    }
    if (cursor < content.length) {
        parts.push({
            key: `text-${cursor}`,
            type: 'text',
            value: content.slice(cursor).replace(/\(#activity-mention-[^)]+\)/g, ''),
        });
    }
    return parts.length ? parts : [{ key: 'text-0', type: 'text', value: content }];
}

export const WorkbenchMessageRow = memo(function WorkbenchMessageRow({
    mention,
    active = false,
    onOpen,
    onComplete,
}: {
    mention: WorkbenchMention;
    active?: boolean;
    onOpen: (mention: WorkbenchMention) => void;
    onComplete?: (mention: WorkbenchMention) => void;
}) {
    const when = formatMessageTime(mention.at);
    const content = parseMessageContent(mention.content);
    const avatarUrl = resolveAbeeAwareAvatarUrl(mention.author);
    const structuredProgress = (mention.objectType === 'task' && Boolean(mention.taskProgress)) || (mention.objectType === 'bug' && Boolean(mention.bugProgress));
    const urge = mention.type === 'task_urge';
    const urgeHref = urge && mention.requirementId && mention.objectId
        ? taskRemindPath({ requirementId: mention.requirementId, workItemId: mention.objectId, spaceId: mention.spaceId, cardId: mention.nodeCode, urgeId: mention.id, intent: 'open' })
        : '';
    const objectMeta = {
        requirement: { label: '需求评论', entity: '需求' },
        task: { label: '任务评论', entity: '任务' },
        project: { label: '项目评论', entity: '项目' },
        bug: { label: 'BUG评论', entity: 'BUG' },
        feedback: { label: '反馈评论', entity: '反馈' },
    }[mention.objectType];
    const objectTitle = mention.objectTitle || mention.requirementTitle || '未命名对象';
    if (urge) {
        return (
            <div
                role="group"
                aria-label={`${mention.author.name} 催了你一下，请尽快完成任务 ${mention.objectTitle}`}
                className={`group flex min-h-[118px] w-full shrink-0 cursor-pointer items-start gap-3 border-0 px-2 py-3 text-left outline-none ${active ? 'bg-[var(--color-bg-secondary,#fafafa)]' : 'bg-transparent'}`}
                onClick={() => onOpen(mention)}
            >
                <span className="relative size-[36px] shrink-0">
                    {avatarUrl ? <img src={avatarUrl} alt="" className="size-[36px] rounded-full object-cover" /> : (
                        <span className="flex size-[36px] items-center justify-center rounded-full bg-[var(--app-accent-soft)] text-[12px] font-semibold text-[var(--app-accent)]">{mention.author.name.slice(0, 1)}</span>
                    )}
                    {!mention.read ? <span className="absolute -right-0.5 -top-0.5 size-2 rounded-full border border-solid border-[var(--color-bg-primary)] bg-[var(--app-danger)]" aria-label="未读" /> : null}
                </span>
                <span className="flex min-w-0 flex-1 flex-col items-start gap-2">
                    <span className="block max-w-full text-[14px] leading-[1.3] text-[var(--color-text-text-primary)]">
                        <span className="font-medium">{mention.author.name}</span>
                        <span> 催了你一下，请尽快完成任务 </span>
                        <a href={urgeHref} className="text-[var(--color-link-default,var(--app-accent,#0068ff))]" onClick={(event) => { event.stopPropagation(); onOpen(mention); }}>{mention.objectTitle}</a>
                    </span>
                    <button
                        type="button"
                        disabled={mention.taskCompleted}
                        className="h-7 cursor-pointer rounded-full border border-solid border-[var(--color-line-border-subtle,#e8e8ec)] bg-[var(--color-bg-primary,#fff)] px-3 text-[13px] text-[var(--color-text-text-primary)] transition-colors enabled:hover:bg-[var(--color-cmpt-input,#f5f6f7)] disabled:cursor-not-allowed disabled:text-[var(--color-text-text-tertiary,#a0a3a7)]"
                        onClick={(event) => {
                            event.stopPropagation();
                            if (!mention.taskCompleted) onComplete?.(mention);
                        }}
                    >
                        {mention.taskCompleted ? '已完成' : '完成任务'}
                    </button>
                    <time dateTime={mention.at} className="text-[12px] leading-[1.3] text-[var(--color-text-text-tertiary,#a0a3a7)]">{when}</time>
                </span>
            </div>
        );
    }
    return (
        <button
            type="button"
            onClick={() => onOpen(mention)}
            aria-current={active ? 'true' : undefined}
            data-workbench-progress-message={structuredProgress || undefined}
            className={`group flex ${structuredProgress ? 'min-h-[210px]' : 'h-[90px]'} w-full shrink-0 cursor-pointer items-start gap-3 border-0 px-2 py-3 text-left outline-none transition-[background-color,box-shadow] duration-200 hover:bg-[var(--color-bg-secondary,#fafafa)] focus-visible:bg-[var(--color-bg-secondary,#fafafa)] focus-visible:shadow-[0_0_0_2px_var(--app-accent-soft)] ${active ? 'bg-[var(--color-bg-secondary,#fafafa)]' : 'bg-transparent'}`}
        >
            <span className="relative size-[36px] shrink-0">
                {avatarUrl ? (
                    <img src={avatarUrl} alt="" className="size-[36px] rounded-full object-cover" />
                ) : (
                    <span className="flex size-[36px] items-center justify-center rounded-full bg-[var(--app-accent-soft)] text-[12px] font-semibold text-[var(--app-accent)]">
                        {mention.author.name.slice(0, 1)}
                    </span>
                )}
                {!mention.read ? (
                    <span className="absolute -right-0.5 -top-0.5 size-2 rounded-full border border-solid border-[var(--color-bg-primary)] bg-[var(--app-danger)]" aria-label="未读" />
                ) : null}
            </span>

            <div className={`flex ${structuredProgress ? '' : 'h-[66px]'} min-w-0 flex-1 flex-col items-start gap-2 p-0`}>
                <span className="flex h-4 min-w-0 items-center">
                    <span className="flex min-w-0 items-center gap-1 !text-[12px] !leading-[1.3]">
                        <span className="shrink-0 font-medium text-[var(--color-text-text-primary)]">{mention.author.name}</span>
                        <span className="shrink-0 text-[var(--color-text-text-secondary,#84888c)]">
                            {objectMeta.label}
                        </span>
                        <span
                            className="inline-flex min-w-0 max-w-full items-center gap-0.5 text-[var(--color-link-default,var(--app-accent,#0068ff))] transition-colors group-hover:text-[var(--color-link-pressed,#004fd9)]"
                            aria-label={`关联${objectMeta.entity}：${mention.contextLabel ? `${mention.contextLabel}，` : ''}${objectTitle}`}
                        >
                            {mention.contextLabel ? (
                                <>
                                    <span className="max-w-40 truncate" title={mention.contextLabel}>{mention.contextLabel}</span>
                                    <ChevronRight className="size-2.5 shrink-0" strokeWidth={1.5} aria-hidden="true" />
                                </>
                            ) : null}
                            <span className="max-w-64 truncate" title={objectTitle}>{objectTitle}</span>
                        </span>
                    </span>
                </span>
                {structuredProgress ? (
                    <div className="w-full min-w-0">
                        <TaskProgressCommentBody
                            item={{ taskProgress: mention.taskProgress, bugProgress: mention.bugProgress, origin: mention.origin, content: { format: 'markdown', raw: mention.content } }}
                            handlerName={mention.bugProgress ? mention.bugProgressHandlerName : mention.taskProgressHandlerName}
                        />
                    </div>
                ) : <span className="block h-[18px] max-w-full line-clamp-1 !text-[14px] !leading-[1.3] text-[var(--color-text-text-primary)]">
                    {content.map((part) => part.type === 'mention' ? (
                        <span
                            key={part.key}
                            aria-label={`提及 ${part.username}`}
                            data-mention-user-id={part.userId}
                            className="mr-2 inline text-[var(--color-link-default,var(--app-accent,#0068ff))]"
                        >
                            @{part.username}
                        </span>
                    ) : part.value)}
                </span>}
                <time dateTime={mention.at} className="flex h-4 items-center whitespace-nowrap !text-[12px] font-normal !leading-[1.3] text-[var(--color-text-text-tertiary,#a0a3a7)]">
                    {when}
                </time>
            </div>
        </button>
    );
});

export function WorkbenchMessages({ mentions, loading, emptyLabel = '最近 7 天暂无消息', activeCommentId, hasMore = false, loadingMore = false, loadMoreFailed = false, onLoadMore, onOpen, onComplete }: WorkbenchMessagesProps) {
    const scrollRef = useRef<HTMLDivElement>(null);
    const loadMoreRef = useRef<HTMLDivElement>(null);
    const rows = useMemo(() => mentions.map(mention => ({ key: mention.id, height: mention.type === 'task_urge' ? 118 : (mention.objectType === 'task' && mention.taskProgress) || (mention.objectType === 'bug' && mention.bugProgress) ? 210 : 90, value: mention })), [mentions]);
    // 与看板列一致：哨兵进入底部 320px 预加载区时取下一页；失败后停止自动重试，改为手动点击。
    useEffect(() => {
        const root = scrollRef.current;
        const target = loadMoreRef.current;
        if (!root || !target || !hasMore || !onLoadMore || loadingMore || loadMoreFailed) return;
        const observer = new IntersectionObserver((entries) => {
            if (entries.some((entry) => entry.isIntersecting)) onLoadMore();
        }, { root, rootMargin: '0px 0px 320px 0px' });
        observer.observe(target);
        return () => observer.disconnect();
    }, [hasMore, loadMoreFailed, loadingMore, onLoadMore, mentions.length]);
    if (loading) {
        return (
            <div className="space-y-4 py-3">
                {[1, 2, 3].map((item) => (
                    <div key={item} className="flex animate-pulse items-start gap-4">
                        <div className="size-[36px] shrink-0 rounded-full bg-[var(--color-bg-tertiary)]" />
                        <div className="flex-1 space-y-2 py-0.5">
                            <div className="h-3 w-1/3 rounded bg-[var(--color-bg-tertiary)]" />
                            <div className="h-4 w-4/5 rounded bg-[var(--color-bg-tertiary)]" />
                            <div className="h-3 w-14 rounded bg-[var(--color-bg-tertiary)]" />
                        </div>
                    </div>
                ))}
            </div>
        );
    }
    if (mentions.length === 0) {
        return <EmptyState label={emptyLabel} className="flex-1 justify-center py-0" />;
    }
    return (
        <div
            ref={scrollRef}
            aria-label="待回复消息列表"
            className="flex min-h-0 w-full flex-1 flex-col items-start overflow-y-auto overscroll-contain"
        >
            <WorkbenchVirtualRows rows={rows} scrollRef={scrollRef} renderRow={({ value: mention }) => (
                <WorkbenchMessageRow
                    key={mention.id}
                    mention={mention}
                    active={mention.id === activeCommentId}
                    onOpen={onOpen}
                    onComplete={onComplete}
                />
            )} />
            {hasMore || loadingMore ? (
                <div ref={loadMoreRef} className="flex h-8 w-full shrink-0 items-center justify-center text-xs text-[var(--color-text-text-tertiary)]">
                    {loadingMore ? <span role="status" className="inline-flex items-center gap-1.5"><span className="size-1.5 animate-pulse rounded-full bg-[var(--app-accent)]" />加载更多</span> : loadMoreFailed && onLoadMore ? (
                        <button type="button" className="cursor-pointer border-0 bg-transparent text-[var(--app-accent)]" onClick={onLoadMore}>加载失败，点击重试</button>
                    ) : null}
                </div>
            ) : null}
        </div>
    );
}
