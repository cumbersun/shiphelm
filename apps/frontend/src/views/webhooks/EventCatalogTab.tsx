import { useMemo, useState } from 'react';
import { ChevronRight } from 'lucide-react';
import { Alert, Button, Skeleton } from '@gate/gate-ui';
import { SearchInput, Tag } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import type { UserWebhookEvent } from '@/api/userWebhookApi';
import { filterEvents } from './eventCatalogFilter';
import { EventDetailDrawer } from './EventDetailDrawer';
import * as copy from './webhookCopy';

export interface EventCatalogTabProps {
    events: UserWebhookEvent[];
    loading?: boolean;
    error?: boolean;
    onRetry?: () => void;
}

function CatalogSkeleton() {
    return (
        <div className="flex flex-col">
            {[0, 1, 2, 3, 4].map((row) => (
                <div key={row} className="flex items-center gap-4 border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] py-3">
                    <Skeleton h={16} w={220} />
                    <div className="min-w-0 flex-1"><Skeleton h={16} w="100%" /></div>
                    <Skeleton h={16} w={56} />
                </div>
            ))}
        </div>
    );
}

/** 事件目录页签，与 MCP 页的「MCP 工具」页签同款：搜索 + 一行一条 + 点开右侧抽屉（D24）。 */
export function EventCatalogTab({ events, loading, error, onRetry }: EventCatalogTabProps) {
    const [keyword, setKeyword] = useState('');
    const [selected, setSelected] = useState<UserWebhookEvent | null>(null);
    const visible = useMemo(() => filterEvents(events, keyword), [events, keyword]);

    return (
        <div className="flex flex-col gap-4">
            <p className="m-0 text-[13px] leading-6 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                {copy.EVENT_CATALOG_INTRO}
            </p>

            <SearchInput
                iconVariant="management-list"
                size="xs"
                h={32}
                styles={{ container: { borderRadius: 99 }, input: { borderRadius: 99 } }}
                value={keyword}
                onChange={(event) => setKeyword(event.target.value)}
                placeholder={copy.EVENT_CATALOG_SEARCH_PLACEHOLDER}
                className="w-[280px] max-w-full"
            />

            {loading ? <CatalogSkeleton /> : error ? (
                <Alert type="error" title="事件目录加载失败" rightSection={onRetry ? <Button type="secondary" size="sm" onClick={onRetry}>重新加载</Button> : undefined}>
                    暂时无法获取事件目录，请稍后重试。
                </Alert>
            ) : visible.length === 0 ? (
                <EmptyState label="没有匹配的事件" />
            ) : (
                <div className="flex flex-col">
                    {visible.map((event) => (
                        <button
                            key={event.type}
                            type="button"
                            onClick={() => setSelected(event)}
                            className="group flex cursor-pointer flex-wrap items-center gap-x-3 gap-y-1 border-0 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-transparent px-3 py-3 text-left transition-colors first:rounded-t-[8px] last:rounded-b-[8px] hover:bg-[var(--color-cmpt-component-hover,var(--app-surface-alt))] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-[var(--color-text-text-primary)]"
                        >
                            <div className="flex min-w-[240px] flex-col gap-0.5">
                                <span className="text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">{event.label}</span>
                                <code className="font-mono text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{event.type}</code>
                            </div>
                            <span className="min-w-0 flex-1 truncate text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                {event.hint ?? ''}
                            </span>
                            <Tag variant="category" tone="slate">{event.domain}</Tag>
                            <Tag variant="status" tone="muted">{event.action}</Tag>
                            <ChevronRight size={15} strokeWidth={1.8} className="text-[var(--color-text-text-tertiary,var(--app-text-muted))] transition-transform group-hover:translate-x-0.5" aria-hidden />
                        </button>
                    ))}
                </div>
            )}

            <EventDetailDrawer event={selected} onClose={() => setSelected(null)} />
        </div>
    );
}
