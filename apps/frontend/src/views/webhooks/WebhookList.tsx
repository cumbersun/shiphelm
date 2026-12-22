import { EmptyState } from '@/ui/EmptyState';
import { MoreVertical } from 'lucide-react';
import { Button, Skeleton } from '@gate/gate-ui';
import { PopupMenu, Tag } from '@/ui';
import type { UserWebhookItem } from '@/api/userWebhookApi';
import * as copy from './webhookCopy';

export interface WebhookListProps {
    items: UserWebhookItem[];
    loading?: boolean;
    canCreate: boolean;
    onCreate: () => void;
    onEdit: (item: UserWebhookItem) => void;
    onTest: (item: UserWebhookItem) => void;
    onToggleEnabled: (item: UserWebhookItem) => void;
    onResume: (item: UserWebhookItem) => void;
    onDeliveries: (item: UserWebhookItem) => void;
    onDelete: (item: UserWebhookItem) => void;
}

/** 与 MCP 页凭证行同款骨架屏：三行占位，列宽和高度都不跳。 */
function WebhookListSkeleton() {
    return (
        <div className="flex flex-col">
            {[0, 1, 2].map((row) => (
                <div key={row} className="flex items-center gap-4 border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] px-1 py-3">
                    <div className="flex min-w-[200px] flex-1 items-center gap-2 overflow-hidden">
                        <Skeleton h={16} w={100} />
                        <Skeleton h={16} w={200} />
                    </div>
                    <Skeleton h={16} w={110} />
                    <Skeleton h={16} w={64} />
                </div>
            ))}
        </div>
    );
}

/**
 * 我的 Webhook 列表。
 *
 * 行结构刻意与 MCP 页的凭证行一致（D23）：一行放完
 * 名称 · 地址 · 事件订阅数 · 状态 · ⋯ 菜单。用户从 MCP 页切过来不用重新认。
 *
 * 与 MCP 凭证行的唯一差别是**没有失效时间那一列**——Webhook 没有到期这个概念
 * （GitLab 也没有），空占一列只会让人以为漏配了什么（Q7）。
 */
export function WebhookList(props: WebhookListProps) {
    const { items, loading, canCreate, onCreate, onEdit, onTest, onToggleEnabled, onResume, onDeliveries, onDelete } = props;

    if (loading) return <WebhookListSkeleton />;

    if (items.length === 0) {
        return (
            <div className="flex flex-col items-start gap-3 rounded-[12px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] p-4">
                <EmptyState variant="compact" label={copy.WEBHOOK_EMPTY_TITLE} />
                <p className="m-0 max-w-[560px] text-[13px] leading-6 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                    {copy.WEBHOOK_EMPTY_DESC}
                </p>
                <Button type="primary" size="sm" disabled={!canCreate} onClick={onCreate}>新建 Webhook</Button>
            </div>
        );
    }

    return (
        <div className="flex flex-col">
            {items.map((item) => {
                const subscribed = item.events.length;
                const total = item.eventTotal;
                const menu = [
                    { key: 'edit', label: copy.ACTION_EDIT, onClick: () => onEdit(item) },
                    { key: 'test', label: copy.ACTION_TEST, onClick: () => onTest(item) },
                    { key: 'deliveries', label: copy.ACTION_DELIVERIES, onClick: () => onDeliveries(item) },
                    ...(item.pausedBySystem
                        ? [{ key: 'resume', label: copy.ACTION_RESUME, onClick: () => onResume(item) }]
                        : [{ key: 'toggle', label: item.enabled ? copy.ACTION_PAUSE : copy.ACTION_ENABLE, onClick: () => onToggleEnabled(item) }]),
                    { key: 'delete', label: copy.ACTION_DELETE, onClick: () => onDelete(item) },
                ];
                return (
                    <div key={item.id} className="flex flex-col border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))]">
                        {/*
                          整行可点，点开编辑抽屉——与「事件」页签的行为一致（D24）。
                          原来只有 ⋮ 菜单里才有「编辑」，一个要改订阅事件的人得先猜到去点那三个点。
                          行内的 ⋮ 菜单与「恢复」按钮各自 stopPropagation，免得点它们也顺带开了抽屉。
                        */}
                        <div
                            role="button"
                            tabIndex={0}
                            aria-label={`编辑 ${item.name}`}
                            onClick={() => onEdit(item)}
                            onKeyDown={(nativeEvent) => {
                                if (nativeEvent.target !== nativeEvent.currentTarget) return;
                                if (nativeEvent.key === 'Enter' || nativeEvent.key === ' ') {
                                    nativeEvent.preventDefault();
                                    onEdit(item);
                                }
                            }}
                            className="flex cursor-pointer flex-wrap items-center gap-x-4 gap-y-1 rounded-[8px] px-1 py-3 transition-colors hover:bg-[var(--color-cmpt-component-hover,var(--app-surface-alt))] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-[var(--color-text-text-primary)]"
                        >
                            <div className="flex min-w-0 basis-[240px] flex-1 items-center gap-2 overflow-hidden">
                                <span className="min-w-0 max-w-[40%] truncate text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">
                                    {item.name}
                                </span>
                                {/* 地址明文显示：它不是秘密，而且开发者需要一眼核对推到哪儿去了。 */}
                                <code className="min-w-0 flex-1 truncate font-mono text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]" title={item.url}>
                                    {item.url}
                                </code>
                            </div>

                            {/*
                              输出格式只在是 Lark 消息时标出来。默认（原始 JSON）不挂标签——
                              每行都挂一个「原始 JSON」是没有信息量的噪音，
                              而"这条会被转成群消息"是一条真需要一眼看见的事实。
                            */}
                            {item.format === 'lark' ? <Tag variant="category" tone="cyan">{copy.FORMAT_BADGE_LARK}</Tag> : null}

                            {/* 0 个事件是"建了但不会推"的状态，用 warning 让它自己跳出来。 */}
                            <Tag variant="status" tone={subscribed === 0 ? 'warning' : 'muted'}>
                                {copy.eventCountLabel(subscribed, total)}
                            </Tag>

                            <Tag
                                variant="status"
                                tone={item.pausedBySystem ? 'p0' : item.enabled ? 'success' : 'muted'}
                            >
                                {item.pausedBySystem ? '已自动暂停' : item.enabled ? '正常' : '已暂停'}
                            </Tag>

                            <span
                                className="shrink-0"
                                role="presentation"
                                onClick={(nativeEvent) => nativeEvent.stopPropagation()}
                                onKeyDown={(nativeEvent) => nativeEvent.stopPropagation()}
                            >
                            <PopupMenu>
                                <PopupMenu.Trigger>
                                    <button
                                        type="button"
                                        aria-label={`${item.name} 更多操作`}
                                        className="inline-flex size-8 shrink-0 cursor-pointer items-center justify-center rounded-[8px] border-0 bg-transparent p-0 text-[var(--color-text-text-secondary,var(--app-text-secondary))] transition-colors hover:bg-[var(--color-cmpt-component-hover,var(--app-surface-alt))] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-[var(--color-text-text-primary)]"
                                    >
                                        <MoreVertical size={16} strokeWidth={1.8} />
                                    </button>
                                </PopupMenu.Trigger>
                                <PopupMenu.Content menu={menu} />
                            </PopupMenu>
                            </span>
                        </div>

                        {item.pausedBySystem && (
                            <div className="mb-3 flex items-center justify-between gap-3 rounded-[8px] bg-[var(--color-bg-error-light,var(--tag-status-p0-bg))] px-3 py-2">
                                <span className="text-[12px] leading-5 text-[var(--color-text-text-error,var(--app-danger))]">{item.pausedReasonText}</span>
                                <Button
                                    type="secondary"
                                    size="xs"
                                    onClick={(nativeEvent?: { stopPropagation?: () => void }) => {
                                        nativeEvent?.stopPropagation?.();
                                        onResume(item);
                                    }}
                                >
                                    {copy.ACTION_RESUME}
                                </Button>
                            </div>
                        )}
                    </div>
                );
            })}
        </div>
    );
}
