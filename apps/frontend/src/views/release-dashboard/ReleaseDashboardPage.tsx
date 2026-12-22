import { usePublishPageSnapshot } from '@/views/codrive-agent/context/pageSnapshot';
import { MANAGEMENT_FILTER_SELECT_ICON_CLASS_NAME, MANAGEMENT_FILTER_SELECT_IDLE_TEXT_CLASS_NAME } from '@/components/advanced-entity/managementListStyles';
import { ReleaseListSkeleton } from '@/ui/ContentSkeletons';
import { useEffect, useMemo, useRef, useState } from 'react';
import styles from '@/views/project-space/ProjectSpaceManagementRenewal.module.css';
import releaseStyles from './ReleaseDashboardPage.module.css';
import { ReleaseBusinessDistribution, ReleaseClientDonut } from './components/ReleaseDistributionCharts';
import { ReleaseScopeFilter } from './components/ReleaseScopeFilter';
import { useDebounce } from 'ahooks';
import { Button, Select } from '@gate/gate-ui';
import { useQueryClient } from '@tanstack/react-query';
import { isAxiosError } from 'axios';
import { IconLayoutGrid as Monitor, IconChevronRight as ChevronRight, IconCalendar, IconClock, IconClipboardCheck, IconRefresh, IconX } from '@/ui/icons';
import { useSearchParams } from 'react-router-dom';
import releaseDrawerChevronRightIconUrl from '@/assets/release-dashboard/icon-chevron-right-small.svg';
import {
    useReleaseDashboardDayQuery,
    useReleaseDashboardAnomaliesQuery,
    useReleaseDashboardQuery,
} from '@/api/releaseDashboardApi';
import {
    AvatarStack,
    DataTablePagination,
    InlineLoading,
    Tag,
    MetricSummaryCard,
    PageHeader,
    RightDrawer,
    SearchInput,
} from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { AnimatedNumber } from '@/ui/AnimatedNumber';
import { RequirementBusinessLineCell } from '@/components/advanced-entity/RequirementListCells';
import type {
    ReleaseDashboardFilters,
    ReleaseDashboardRequirement,
    ReleaseDashboardStatus,
} from '@/types/releaseDashboard';
import {
    REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH,
    RequirementDetailPreviewDrawer,
} from '@/views/requirement-lifecycle/RequirementDetailPreviewDrawer';
import {
    buildReleaseBusinessColorMap,
    buildReleaseItemBorderStyle,
    formatReleaseDrawerTitle,
    formatReleaseRatio,
    getReleaseClientLabel,
    getReleaseDayCardHeight,
    getHorizontalScrollAvailability,
    getReleaseStatusLabel,
    getRemainingDayItemCount,
    parseReleaseScopePaths,
    serializeReleaseScopePaths,
} from './releaseDashboardViewModel';

const WEEKDAY_LABELS = ['周日', '周一', '周二', '周三', '周四', '周五', '周六'];
function parsePage(value: string | null) {
    const parsed = Number(value);
    return Number.isInteger(parsed) && parsed > 0 ? parsed : 1;
}

function priorityTone(priority: string) {
    const value = priority.toLowerCase();
    return value === 'p0' || value === 'p1' || value === 'p2' || value === 'p3' ? value : 'p3';
}

const RELEASE_STATUS_DOT_CLASS: Record<ReleaseDashboardStatus, string> = {
    COMPLETED: 'bg-tag-status-success-fg',
    OVERDUE: 'bg-tag-priority-p0-fg',
    PENDING: 'bg-tag-status-warning-fg',
};

/** 空值占位文字；状态用色点 + 文字。 */
function ReleasePlainText({ children, title }: { children: React.ReactNode; title?: string }) {
    return <span className="min-w-0 truncate text-[12px] leading-5 text-[var(--color-text-text-secondary,var(--app-text-muted))]" title={title}>{children}</span>;
}

function ReleaseStatusText({ status }: { status: ReleaseDashboardStatus }) {
    return (
        <span className="inline-flex shrink-0 items-center gap-1.5 text-[12px] leading-5 text-[var(--color-text-text-primary,var(--app-text))]">
            <span aria-hidden className={`size-1.5 rounded-full ${RELEASE_STATUS_DOT_CLASS[status] ?? 'bg-tag-status-warning-fg'}`} />
            {getReleaseStatusLabel(status)}
        </span>
    );
}

function formatMonthDay(value: string) {
    const [, month, day] = value.split('-');
    return `${month}/${day}`;
}

/** 看板卡片；enterDelay 为首次渲染时进场动效的错开时间（毫秒）。 */
function DashboardCard({ children, className = '', enterDelay = 0 }: { children: React.ReactNode; className?: string; enterDelay?: number }) {
    return (
        <section className={`${releaseStyles.card} ${releaseStyles.enter} ${className}`} style={{ '--enter-delay': `${enterDelay}ms` } as React.CSSProperties}>
            {children}
        </section>
    );
}

function DashboardCardHeader({ title, count, extra }: { title: string; count?: number; extra?: React.ReactNode }) {
    return (
        <div className={releaseStyles.cardHeader}>
            <h2 className={releaseStyles.cardTitle}>{title}</h2>
            {count !== undefined ? <span className={releaseStyles.cardCount}>{count}</span> : null}
            {extra ? <span className={releaseStyles.cardExtra}>{extra}</span> : null}
        </div>
    );
}


function MetricIcon({ children }: { children: React.ReactNode }) {
    return <span className={releaseStyles.metricIconInner}>{children}</span>;
}

function ReleaseMetricValue({ primary, suffix }: { primary: React.ReactNode; suffix: React.ReactNode }) {
    return (
        <span className="inline-flex items-end gap-1">
            <span><AnimatedNumber value={primary} /></span>
            <span className="pb-0.5 text-[12px] font-medium leading-[1.3]">{suffix}</span>
        </span>
    );
}

function PlatformCountDetail({ items }: { items: Array<{ clientType: string; count: number }> }) {
    if (items.length === 0) return <>暂无所属端数据</>;
    return (
        <span className="inline-flex items-center gap-2">
            {items.map((item, index) => (
                <span key={item.clientType} className="inline-flex items-center gap-2">
                    {index > 0 ? <span aria-hidden="true" className="h-2.5 w-px bg-[var(--color-text-text-tips,#c4c7ca)]" /> : null}
                    <span>{getReleaseClientLabel(item.clientType)} {item.count}</span>
                </span>
            ))}
        </span>
    );
}

function RequirementTitleButton({ item, onOpen, className }: { item: ReleaseDashboardRequirement; onOpen: (id: string) => void; className?: string }) {
    return (
        <button
            type="button"
            data-release-rhythm-title
            className={`min-w-0 cursor-pointer truncate border-0 bg-transparent p-0 text-left text-[var(--color-text-text-primary,var(--app-text))] hover:text-[var(--color-text-text-brand,var(--app-accent))] ${className ?? 'text-[12px] font-medium leading-[18px]'}`}
            title={`${item.requirementNo} · ${item.title}`}
            onClick={() => onOpen(item.id)}
        >
            {item.title}
        </button>
    );
}

export function TodayRequirementRow({ item, onOpen }: { item: ReleaseDashboardRequirement; onOpen: (id: string) => void }) {
    return (
        <div
            data-release-today-row
            className="group relative grid h-10 min-w-[760px] cursor-pointer grid-cols-[minmax(0,1fr)_132px_56px_120px_140px_84px] items-center gap-3 bg-[var(--release-panel-bg,var(--color-bg-primary,var(--app-surface)))] px-2 transition-colors hover:bg-[var(--color-bg-secondary,var(--app-surface-alt))] focus-within:bg-[var(--color-bg-secondary,var(--app-surface-alt))]"
            onClick={() => onOpen(item.id)}
        >
            <button
                type="button"
                aria-label={`查看需求 ${item.requirementNo} ${item.title}`}
                className="absolute inset-0 z-0 cursor-pointer border-0 bg-transparent p-0 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-[var(--color-text-text-brand,var(--app-accent))]"
                onClick={(event) => {
                    event.stopPropagation();
                    onOpen(item.id);
                }}
            />
            <span
                className="relative z-10 min-w-0 truncate text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]"
                title={`${item.requirementNo} · ${item.title}`}
            >
                {item.title}
            </span>
            <div className="pointer-events-none relative z-10 flex min-w-0 gap-1 overflow-hidden">
                {item.clientTypes.length ? item.clientTypes.map((clientType) => (
                    <Tag key={clientType} variant="mono" tone="endpoint">{getReleaseClientLabel(clientType)}</Tag>
                )) : <ReleasePlainText>-</ReleasePlainText>}
            </div>
            <span className="pointer-events-none relative z-10">{item.priority ? <Tag variant="priority" tone={priorityTone(item.priority)}>{item.priority}</Tag> : <ReleasePlainText>-</ReleasePlainText>}</span>
            <div className="pointer-events-none relative z-10 min-w-0 overflow-hidden">
                <RequirementBusinessLineCell value={item.business?.name || '-'} />
            </div>
            <div
                className="relative z-10 flex min-w-0 items-center"
                onClickCapture={(event) => {
                    event.stopPropagation();
                    onOpen(item.id);
                }}
            >
                <AvatarStack
                    items={item.productManagers.map((person) => ({ id: person.userId, name: person.username, avatarUrl: person.avatarUrl }))}
                    maxVisible={1}
                    size={20}
                    showNames
                    triggerNameMaxWidth={132}
                    emptyText="未配置"
                />
            </div>
            <div className="pointer-events-none relative z-10 flex h-full items-center justify-end gap-2">
                <ReleaseStatusText status={item.status} />
                <ChevronRight aria-hidden="true" size={14} stroke={1.5} className="shrink-0 text-[var(--color-icon-icon-secondary,var(--app-text-secondary))]" />
            </div>
        </div>
    );
}

/** 发布节奏卡片的副信息：所属端与业务线合成一行纯文字，超长省略，避免标签换行把卡片撑乱。 */
function ReleaseDayItemMeta({ item }: { item: ReleaseDashboardRequirement }) {
    const parts = [...item.clientTypes.map(getReleaseClientLabel), item.business?.name].filter(Boolean);
    if (parts.length === 0) return null;
    const text = parts.join(' · ');
    return (
        <span data-release-rhythm-meta className="min-w-0 truncate text-[11px] leading-4 text-[var(--color-text-text-secondary,var(--app-text-secondary))]" title={text}>
            {text}
        </span>
    );
}

function DayCard({
    day,
    weekKey,
    today,
    onOpenRequirement,
    onOpenDay,
    businessColors,
}: {
    day: { date: string; weekday: number; total: number; preview: ReleaseDashboardRequirement[] };
    weekKey: string;
    today: string;
    onOpenRequirement: (id: string) => void;
    onOpenDay: (date: string) => void;
    businessColors: Map<string, string>;
}) {
    const remaining = getRemainingDayItemCount(day.total);
    const selected = day.date === today;
    return (
        <article
            className={`flex min-w-[112px] flex-1 basis-[112px] shrink-0 flex-col gap-2 rounded-[8px] p-2.5 ${selected ? 'border border-solid border-[var(--release-day-selected-border)] bg-[var(--release-day-selected-bg)]' : 'bg-[var(--release-day-bg,var(--color-bg-secondary,var(--app-surface-alt)))]'}`}
            // 最小高度保证空日期整齐；多条发布时撑高，同一周的卡片随行内最高者等高，不裁切「还有 N 项」。
            style={{
                minHeight: getReleaseDayCardHeight(weekKey),
            }}
        >
            <div className="flex h-4 shrink-0 items-center justify-between text-[11px] leading-4 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                <span>{formatMonthDay(day.date)} {WEEKDAY_LABELS[day.weekday]}</span>
                {day.total > 0 ? (
                    <button
                        type="button"
                        aria-label={`查看 ${day.date} 的 ${day.total} 项发布需求`}
                        className="inline-flex h-4 min-w-4 items-center justify-center rounded-[2px] border border-solid border-[var(--color-line-border-subtle,#f2f3f4)] bg-[var(--release-panel-bg,var(--color-bg-primary,var(--app-surface)))] px-1 hover:border-[var(--color-text-text-brand,var(--app-accent))] hover:text-[var(--color-text-text-brand,var(--app-accent))]"
                        onClick={() => onOpenDay(day.date)}
                    >
                        {day.total}
                    </button>
                ) : (
                    <span className="inline-flex h-4 min-w-4 items-center justify-center rounded-[2px] border border-solid border-[var(--color-line-border-subtle,#f2f3f4)] bg-[var(--release-panel-bg,var(--color-bg-primary,var(--app-surface)))] px-1">0</span>
                )}
            </div>
            {day.preview.map((item) => (
                <div key={item.id} className="flex min-w-0 shrink-0 flex-col gap-0.5 overflow-hidden rounded-[2px] pl-2" style={buildReleaseItemBorderStyle(item.business ? businessColors.get(item.business.id) : undefined)}>
                    <RequirementTitleButton item={item} onOpen={onOpenRequirement} />
                    <ReleaseDayItemMeta item={item} />
                </div>
            ))}
            {remaining > 0 ? (
                <button data-release-rhythm-more type="button" className="flex h-4 w-fit shrink-0 items-center text-[11px] leading-4 text-[var(--color-text-text-secondary,var(--app-text-secondary))] hover:text-[var(--color-text-text-primary,var(--app-text))]" onClick={() => onOpenDay(day.date)}>
                    还有{remaining}项 <ChevronRight className="size-3" />
                </button>
            ) : null}
        </article>
    );
}

function WeekCalendarRow({
    week,
    today,
    onOpenRequirement,
    onOpenDay,
    businessColors,
}: {
    week: { key: string; days: Array<{ date: string; weekday: number; total: number; preview: ReleaseDashboardRequirement[] }> };
    today: string;
    onOpenRequirement: (id: string) => void;
    onOpenDay: (date: string) => void;
    businessColors: Map<string, string>;
}) {
    const scrollerRef = useRef<HTMLDivElement>(null);
    const [scrollAvailability, setScrollAvailability] = useState({ canScrollLeft: false, canScrollRight: false });

    useEffect(() => {
        const scroller = scrollerRef.current;
        if (!scroller) return;
        const updateScrollAvailability = () => {
            const next = getHorizontalScrollAvailability(scroller.scrollLeft, scroller.clientWidth, scroller.scrollWidth);
            setScrollAvailability((current) => (
                current.canScrollLeft === next.canScrollLeft && current.canScrollRight === next.canScrollRight ? current : next
            ));
        };
        const resizeObserver = new ResizeObserver(updateScrollAvailability);
        scroller.addEventListener('scroll', updateScrollAvailability, { passive: true });
        resizeObserver.observe(scroller);
        updateScrollAvailability();
        return () => {
            scroller.removeEventListener('scroll', updateScrollAvailability);
            resizeObserver.disconnect();
        };
    }, [week.days.length]);

    return (
        <div className="relative">
            <div ref={scrollerRef} className={`${releaseStyles.stagger} flex gap-1.5 overflow-x-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden`}>
                {week.days.map((day) => (
                    <DayCard
                        key={day.date}
                        day={day}
                        weekKey={week.key}
                        today={today}
                        onOpenRequirement={onOpenRequirement}
                        onOpenDay={onOpenDay}
                        businessColors={businessColors}
                    />
                ))}
            </div>
            {scrollAvailability.canScrollLeft ? <span data-release-scroll-mask="left" aria-hidden="true" className="pointer-events-none absolute inset-y-0 left-0 z-[1] w-10 bg-gradient-to-r from-[var(--release-panel-bg,var(--color-bg-primary,var(--app-surface)))] to-transparent" /> : null}
            {scrollAvailability.canScrollRight ? <span data-release-scroll-mask="right" aria-hidden="true" className="pointer-events-none absolute inset-y-0 right-0 z-[1] w-10 bg-gradient-to-l from-[var(--release-panel-bg,var(--color-bg-primary,var(--app-surface)))] to-transparent" /> : null}
            {scrollAvailability.canScrollLeft ? (
                <button
                    data-release-scroll-arrow="left"
                    type="button"
                    aria-label={`向左查看更多${week.key === 'CURRENT' ? '本周' : '下周'}发布需求`}
                    className="absolute left-[-12px] top-1/2 z-[2] flex size-6 -translate-y-1/2 items-center justify-center rounded-full border border-solid border-[var(--color-line-border-strong,var(--app-border))] bg-[var(--release-panel-bg,var(--color-bg-primary,var(--app-surface)))]"
                    onClick={() => scrollerRef.current?.scrollBy({ left: -118, behavior: 'smooth' })}
                >
                    <ChevronRight className="size-3.5 rotate-180" />
                </button>
            ) : null}
            {scrollAvailability.canScrollRight ? (
                <button
                    data-release-scroll-arrow="right"
                    type="button"
                    aria-label={`向右查看更多${week.key === 'CURRENT' ? '本周' : '下周'}发布需求`}
                    className="absolute right-[-12px] top-1/2 z-[2] flex size-6 -translate-y-1/2 items-center justify-center rounded-full border border-solid border-[var(--color-line-border-strong,var(--app-border))] bg-[var(--release-panel-bg,var(--color-bg-primary,var(--app-surface)))]"
                    onClick={() => scrollerRef.current?.scrollBy({ left: 118, behavior: 'smooth' })}
                >
                    <ChevronRight className="size-3.5" />
                </button>
            ) : null}
        </div>
    );
}

function ReleaseDrawerIcon({ src, size }: { src: string; size: 16 | 20 }) {
    return (
        <span
            aria-hidden="true"
            className="block shrink-0 bg-[var(--color-icon-icon-secondary,var(--app-text-secondary))]"
            style={{
                width: size,
                height: size,
                maskImage: `url("${src}")`,
                WebkitMaskImage: `url("${src}")`,
                maskPosition: 'center',
                WebkitMaskPosition: 'center',
                maskRepeat: 'no-repeat',
                WebkitMaskRepeat: 'no-repeat',
                maskSize: `${size}px ${size}px`,
                WebkitMaskSize: `${size}px ${size}px`,
            }}
        />
    );
}

export function RequirementDrawerList({ items, onOpenRequirement }: { items: ReleaseDashboardRequirement[]; onOpenRequirement: (id: string) => void }) {
    if (items.length === 0) return <EmptyState className="py-16" />;
    return (
        <div className={`${releaseStyles.stagger} w-full min-w-[656px]`}>
            {items.map((item) => {
                const manager = item.productManagers[0];
                const managerNames = item.productManagers.map((person) => person.username).filter(Boolean).join('、');
                const managerItems = manager ? [{ id: manager.userId, name: managerNames || manager.username, avatarUrl: manager.avatarUrl }] : [];
                return (
                    <button
                        key={item.id}
                        type="button"
                        aria-label={`查看需求 ${item.requirementNo} ${item.title}`}
                        className="grid h-[44px] w-full grid-cols-[minmax(240px,32fr)_minmax(130px,18fr)_minmax(56px,8fr)_minmax(112px,14fr)_minmax(120px,16fr)_minmax(96px,12fr)] items-center gap-4 border-0 bg-[var(--color-bg-primary,var(--app-surface))] px-2 py-0 text-left text-[var(--color-text-text-primary,var(--app-text))] transition-colors hover:bg-[var(--color-bg-secondary,var(--app-surface-alt))] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-[var(--color-text-text-brand,var(--app-accent))]"
                        onClick={() => onOpenRequirement(item.id)}
                    >
                        <span data-release-drawer-title className="min-w-0 truncate text-[14px] font-normal leading-[1.3]" title={`${item.requirementNo} · ${item.title}`}>{item.title}</span>
                        <span className="flex min-w-0 items-center gap-1 overflow-hidden">
                            {item.clientTypes.length ? item.clientTypes.map((clientType) => (
                    <Tag key={clientType} variant="mono" tone="endpoint">{getReleaseClientLabel(clientType)}</Tag>
                )) : <ReleasePlainText>-</ReleasePlainText>}
                        </span>
                        <span className="flex min-w-0 items-center overflow-hidden">
                            {item.priority ? <Tag variant="priority" tone={priorityTone(item.priority)}>{item.priority}</Tag> : <ReleasePlainText>-</ReleasePlainText>}
                        </span>
                        <span className="flex min-w-0 items-center overflow-hidden">
                            <RequirementBusinessLineCell value={item.business?.name || '-'} />
                        </span>
                        <span className="flex min-w-0 items-center overflow-hidden text-[14px] leading-[1.3]">
                            <AvatarStack
                                items={managerItems}
                                maxVisible={1}
                                size={20}
                                showNames
                                triggerNameMaxWidth={96}
                                emptyText="未配置"
                            />
                        </span>
                        <span className="flex h-full min-w-0 items-center justify-end gap-3 overflow-hidden">
                            <ReleaseStatusText status={item.status} />
                            <ReleaseDrawerIcon src={releaseDrawerChevronRightIconUrl} size={16} />
                        </span>
                    </button>
                );
            })}
        </div>
    );
}

function ReleaseDashboardSkeleton() {
    return (
        <div className={`flex min-h-0 flex-col gap-3.5 overflow-hidden ${styles.body}`}>
            <div className="h-[84px] animate-pulse rounded-[12px] bg-[var(--release-skeleton-bg,var(--color-bg-secondary,var(--app-surface-alt)))]" />
            <div className={releaseStyles.overview}>
                <div className="h-[560px] animate-pulse rounded-[12px] bg-[var(--release-skeleton-bg,var(--color-bg-secondary,var(--app-surface-alt)))]" />
                <div className="h-[560px] animate-pulse rounded-[12px] bg-[var(--release-skeleton-bg,var(--color-bg-secondary,var(--app-surface-alt)))]" />
            </div>
        </div>
    );
}

export function ReleaseDashboardPage() {
    const queryClient = useQueryClient();
    const [searchParams, setSearchParams] = useSearchParams();
    const [keywordInput, setKeywordInput] = useState(searchParams.get('keyword') ?? '');
    const debouncedKeyword = useDebounce(keywordInput, { wait: 300 });
    const clientType = (searchParams.get('clientType') || undefined) as ReleaseDashboardFilters['clientType'];
    const scopePaths = useMemo(() => parseReleaseScopePaths(searchParams.get('releaseScope') ?? ''), [searchParams]);
    const spaceIds = useMemo(() => [...new Set(scopePaths.map((path) => path[0]).filter(Boolean))], [scopePaths]);
    const businessIds = useMemo(() => [...new Set(scopePaths.filter((path) => path.length > 1).map((path) => path[path.length - 1]).filter(Boolean))], [scopePaths]);
    const todayPage = parsePage(searchParams.get('todayPage'));
    const selectedDay = searchParams.get('day') || undefined;
    const anomalies = !selectedDay && searchParams.get('anomalies') === '1';
    const anomalyPage = parsePage(searchParams.get('anomalyPage'));
    const dayPage = parsePage(searchParams.get('dayPage'));
    const requirementId = searchParams.get('requirementId');
    const filters = useMemo<ReleaseDashboardFilters>(() => ({ clientType, spaceIds, businessIds, keyword: debouncedKeyword.trim() || undefined }), [businessIds, clientType, debouncedKeyword, spaceIds]);
    usePublishPageSnapshot({
        filters: { ...filters, day: selectedDay, anomalies },
        read: { tool: 'codrive.release.query', args: { mode: selectedDay ? 'day' : anomalies ? 'anomalies' : 'overview', date: selectedDay,
            client_type: clientType, space_ids: spaceIds.length ? spaceIds : undefined,
            business_ids: businessIds.length ? businessIds : undefined, keyword: filters.keyword, page: selectedDay ? dayPage : anomalies ? anomalyPage : todayPage, page_size: 20 } },
    });
    const dashboardQuery = useReleaseDashboardQuery(filters, todayPage);
    const dayQuery = useReleaseDashboardDayQuery(selectedDay, filters, dayPage);

    const anomalyQuery = useReleaseDashboardAnomaliesQuery(anomalies, filters, anomalyPage);
    const drawerQuery = anomalies ? anomalyQuery : dayQuery;
    const closeReleaseDrawer = () => updateParams({ anomalies: undefined, anomalyPage: undefined, day: undefined, dayPage: undefined });
    const updateParams = (changes: Record<string, string | undefined | null>) => {
        setSearchParams((current) => {
            const next = new URLSearchParams(current);
            Object.entries(changes).forEach(([key, value]) => {
                if (value == null || value === '') next.delete(key);
                else next.set(key, value);
            });
            return next;
        }, { replace: true });
    };

    useEffect(() => {
        const currentKeyword = searchParams.get('keyword') ?? '';
        if (currentKeyword === debouncedKeyword.trim()) return;
        updateParams({ keyword: debouncedKeyword.trim() || undefined, todayPage: undefined, anomalyPage: undefined, dayPage: undefined });
        // URL state intentionally follows the debounced value only.
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [debouncedKeyword]);

    const openRequirement = (id: string) => {
        updateParams({ requirementId: id });
    };

    const closeRequirement = () => {
        updateParams({ requirementId: undefined });
        void queryClient.invalidateQueries({ queryKey: ['release-dashboard'] });
    };

    const isForbidden = isAxiosError(dashboardQuery.error) && dashboardQuery.error.response?.status === 403;
    const data = dashboardQuery.data;
    const businessDistributionTotal = useMemo(
        () => data?.businessDistribution.reduce((total, item) => total + item.count, 0) ?? 0,
        [data?.businessDistribution],
    );
    const businessColors = useMemo(() => buildReleaseBusinessColorMap(data?.businessDistribution ?? []), [data?.businessDistribution]);

    return (
        <div data-release-dashboard-page className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page} ${releaseStyles.page} project-space-renewal-page`}>
            <div className={styles.surface}>
            <PageHeader
                title="发布看板"
                variant="management"
                showIcon={false}
                className={styles.header}
            />
            <div data-release-dashboard-filters className={`flex w-full flex-wrap items-center gap-2 ${releaseStyles.filters}`}>
                <div className="flex w-full flex-wrap items-center gap-2">
                    <SearchInput
                        value={keywordInput}
                        onChange={(event) => setKeywordInput(event.currentTarget.value)}
                        placeholder="搜索需求名称/编号"
                        iconVariant="management-list"
                        className="w-60 max-w-full shrink-0"
                        styles={{ container: { borderRadius: 99 }, input: { borderRadius: 99 } }}
                        size="sm"
                    />
                    <Select
                        leftSection={<Monitor size={14} aria-hidden />}
                        data={[
                            { value: '', label: '全部所属端' },
                            { value: 'APP', label: 'APP' },
                            { value: 'WEB', label: 'WEB' },
                            { value: 'H5', label: 'H5' },
                            { value: 'BE', label: '服务端' },
                        ]}
                        value={clientType ?? ''}
                        onChange={(value: string | null) => updateParams({ clientType: value || undefined, todayPage: undefined, anomalyPage: undefined, dayPage: undefined })}
                        allowDeselect={false}
                        className="w-[200px] max-w-full shrink-0"
                        classNames={{ wrapper: 'management-filter-control', input: `!rounded-full !pl-8 !pr-8 ${clientType ? '' : MANAGEMENT_FILTER_SELECT_IDLE_TEXT_CLASS_NAME}`, section: MANAGEMENT_FILTER_SELECT_ICON_CLASS_NAME }}
                        size="sm"
                    />
                    <ReleaseScopeFilter
                        spaces={data?.spaceOptions ?? []}
                        paths={scopePaths}
                        onChange={(paths) => updateParams({
                            releaseScope: serializeReleaseScopePaths(paths) || undefined,
                            todayPage: undefined, anomalyPage: undefined, anomalies: undefined,
                            day: undefined,
                            dayPage: undefined,
                            requirementId: undefined,
                        })}
                    />
                    <div className="ml-auto flex items-center">
                        <Button
                            type="secondary"
                            size="xs"
                            leftSection={dashboardQuery.isFetching ? <InlineLoading size={14} /> : <IconRefresh size={14} stroke={1.5} aria-hidden />}
                            onClick={() => void queryClient.invalidateQueries({ queryKey: ['release-dashboard'] })}
                        >
                            刷新
                        </Button>
                    </div>
                </div>
            </div>


            {isForbidden ? <EmptyState className="py-32" label="暂无权限访问发布看板" /> : null}
            {!isForbidden && dashboardQuery.isLoading ? <ReleaseDashboardSkeleton /> : null}
            {!isForbidden && dashboardQuery.isError && !dashboardQuery.isLoading ? (
                <div className="flex flex-1 flex-col items-center justify-center gap-3 py-32">
                    <EmptyState label="发布看板加载失败" />
                    <Button type="secondary" size="xs" onClick={() => void dashboardQuery.refetch()}>重新加载</Button>
                </div>
            ) : null}

            {data ? (
                <main className={`${styles.body} ${releaseStyles.body}`}>
                    <div className={`${releaseStyles.metrics} ${releaseStyles.enter}`}>
                        <MetricSummaryCard
                            variant="management"
                            label="今日计划发布"
                            value={<ReleaseMetricValue primary={data.metrics.todayPlannedCount} suffix="项" />}
                            detail={<PlatformCountDetail items={data.metrics.todayPlatformCounts} />}
                            icon={<MetricIcon><IconClock size={16} stroke={1.75} aria-hidden /></MetricIcon>}
                            className={releaseStyles.metric}
                            contentClassName="!gap-1"
                            labelClassName={releaseStyles.metricLabel}
                            valueClassName={releaseStyles.metricValue}
                            detailClassName={releaseStyles.metricDetail}
                            iconClassName={releaseStyles.metricIcon}
                        />
                        <MetricSummaryCard
                            variant="management"
                            label="今日已完成"
                            value={<ReleaseMetricValue primary={data.metrics.todayCompletedCount} suffix={`/ ${data.metrics.todayPlannedCount}`} />}
                            detail={`${formatReleaseRatio(data.metrics.todayCompletionRatio)} 已完成`}
                            icon={<MetricIcon><IconClipboardCheck size={16} stroke={1.75} aria-hidden /></MetricIcon>}
                            className={releaseStyles.metric}
                            contentClassName="!gap-1"
                            labelClassName={releaseStyles.metricLabel}
                            valueClassName={releaseStyles.metricValue}
                            detailClassName={releaseStyles.metricDetail}
                            iconClassName={releaseStyles.metricIcon}
                        />
                        <MetricSummaryCard
                            variant="management"
                            label="未来两周发布"
                            value={<ReleaseMetricValue primary={data.metrics.windowReleaseCount} suffix="项" />}
                            detail={`覆盖 ${data.metrics.windowBusinessCount} 条业务线`}
                            icon={<MetricIcon><IconCalendar size={16} stroke={1.75} aria-hidden /></MetricIcon>}
                            className={releaseStyles.metric}
                            contentClassName="!gap-1"
                            labelClassName={releaseStyles.metricLabel}
                            valueClassName={releaseStyles.metricValue}
                            detailClassName={releaseStyles.metricDetail}
                            iconClassName={releaseStyles.metricIcon}
                        />
                    </div>

                    <div className={releaseStyles.overview}>
                        <div className={releaseStyles.column}>
                            <DashboardCard className={releaseStyles.todayCard} enterDelay={60}>
                                <DashboardCardHeader title="今日发布" count={data.today.pagination.totalItems} extra={<Button type="secondary" size="xs" onClick={() => updateParams({ anomalies: '1', day: undefined, anomalyPage: undefined })}>发布日期异常（{data.anomalySummary.total}）</Button>} />
                                <div className={releaseStyles.todayTable}>
                                    <div className={releaseStyles.todayHeader} aria-hidden="true">
                                        <span>需求</span><span>所属端</span><span>优先级</span><span>业务线</span><span>PD</span><span>状态</span>
                                    </div>
                                    <div className={`${releaseStyles.todayRows} ${releaseStyles.stagger}`}>
                                        {data.today.list.length ? data.today.list.map((item) => <TodayRequirementRow key={item.id} item={item} onOpen={openRequirement} />) : <EmptyState className="py-10" />}
                                    </div>
                                </div>
                                {data.today.pagination.totalPages > 1 ? (
                                    <div className={releaseStyles.todayPagination}>
                                        <DataTablePagination
                                            bordered={false}
                                            className="!flex-row !items-center !justify-center !gap-0 !p-0"
                                            pagination={{
                                                total: data.today.pagination.totalPages,
                                                value: data.today.pagination.page,
                                                size: 'sm',
                                                className: 'release-dashboard-today-pagination',
                                                classNames: {
                                                    root: '!flex !items-center !gap-1',
                                                    control: '!flex !h-7 !min-w-7 !items-center !justify-center !rounded-full !px-0 !text-[13px] !font-medium !leading-none data-[active=true]:!bg-[var(--color-bg-secondary,var(--app-surface-alt))] data-[active=true]:!text-[var(--color-text-text-primary,var(--app-text))]',
                                                    dots: '!flex !h-7 !min-w-7 !items-center !justify-center !px-0 !text-[13px] !leading-none',
                                                },
                                                onChange: (page) => updateParams({ todayPage: page === 1 ? undefined : String(page) }),
                                            }}
                                        />
                                    </div>
                                ) : null}
                            </DashboardCard>

                            <DashboardCard className={releaseStyles.calendarCard} enterDelay={120}>
                                <DashboardCardHeader title="未来两周发布节奏" count={data.metrics.windowReleaseCount} />
                                {data.calendar.map((week) => (
                                    <div key={week.key} className={releaseStyles.week}>
                                        <div className={releaseStyles.weekLabel}>
                                            <span>{week.label}</span>
                                            <span>{formatMonthDay(week.startDate)} — {formatMonthDay(week.endDate)}</span>
                                        </div>
                                        <WeekCalendarRow week={week} today={data.window.today} businessColors={businessColors} onOpenRequirement={openRequirement} onOpenDay={(date) => updateParams({ day: date, dayPage: undefined })} />
                                    </div>
                                ))}
                            </DashboardCard>
                        </div>

                        <div className={releaseStyles.column}>
                            <DashboardCard className={releaseStyles.distributionCard} enterDelay={60}>
                                <DashboardCardHeader title="所属端构成" extra="未来两周" />
                                {data.clientTypeDistribution.items.length ? (
                                    <ReleaseClientDonut items={data.clientTypeDistribution.items} total={data.clientTypeDistribution.totalMemberships} showLegend />
                                ) : <EmptyState className="py-10" />}
                            </DashboardCard>

                            <DashboardCard className={releaseStyles.distributionCard} enterDelay={120}>
                                <DashboardCardHeader title="业务发布分布" extra="未来两周" />
                                {data.businessDistribution.length ? (
                                    <ReleaseBusinessDistribution items={data.businessDistribution} total={businessDistributionTotal} />
                                ) : <EmptyState className="py-10" />}
                            </DashboardCard>
                        </div>
                    </div>
                </main>
            ) : null}

            <RightDrawer allowAgentCompanion open={Boolean(selectedDay) || anomalies} onOpenChange={(open) => { if (!open) closeReleaseDrawer(); }} width={REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH} dataNodeId="3464:429054" closeOnClickOutside={!requirementId}>
                <div className="flex h-full flex-col">
                    <div data-node-id="3464:429053" className="flex h-[50px] shrink-0 items-center justify-between gap-6 border-b border-solid border-[var(--color-line-divider-strong,var(--app-border))] px-8 py-3">
                        <h2 className="m-0 min-w-0 truncate text-[20px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">{anomalies ? '发布日期异常' : formatReleaseDrawerTitle(selectedDay)}</h2>
                        <button type="button" aria-label="关闭" className="flex size-5 shrink-0 cursor-pointer items-center justify-center border-0 bg-transparent p-0" onClick={() => closeReleaseDrawer()}>
                            <IconX size={20} stroke={1.5} aria-hidden />
                        </button>
                    </div>
                    <div className="min-h-0 flex-1 overflow-auto px-6 py-6">
                        {drawerQuery.isLoading ? <ReleaseListSkeleton /> : drawerQuery.isError ? (
                            <div className="py-10 text-center">
                                <EmptyState label="发布明细加载失败" />
                                <Button type="secondary" size="xs" onClick={() => void drawerQuery.refetch()}>重新加载</Button>
                            </div>
                        ) : <RequirementDrawerList items={drawerQuery.data?.list ?? []} onOpenRequirement={openRequirement} />}
                    </div>
                    {drawerQuery.data && drawerQuery.data.pagination.totalPages > 1 ? (
                        <div className="flex shrink-0 justify-center border-t border-solid border-[var(--color-line-divider-strong,var(--app-border))] p-4">
                            <DataTablePagination
                                bordered={false}
                                className="!flex-row !items-center !justify-center !gap-0 !p-0"
                                pagination={{
                                    total: drawerQuery.data.pagination.totalPages,
                                    value: drawerQuery.data.pagination.page,
                                    size: 'sm',
                                    className: 'release-dashboard-today-pagination',
                                    classNames: {
                                        root: '!flex !items-center !gap-1',
                                        control: '!flex !h-8 !min-w-8 !items-center !justify-center !rounded-full !px-0 !text-[14px] !font-medium !leading-none data-[active=true]:!bg-[var(--color-bg-secondary,var(--app-surface-alt))] data-[active=true]:!text-[var(--color-text-text-primary,var(--app-text))]',
                                        dots: '!flex !h-8 !min-w-8 !items-center !justify-center !px-0 !text-[14px] !leading-none',
                                    },
                                    onChange: (page) => updateParams({ [anomalies ? 'anomalyPage' : 'dayPage']: page === 1 ? undefined : String(page) }),
                                }}
                            />
                        </div>
                    ) : null}
                </div>
            </RightDrawer>

            <RequirementDetailPreviewDrawer
                open={Boolean(requirementId)}
                requirementId={requirementId}
                onOpenChange={(open) => { if (!open) closeRequirement(); }}
                onClosePreview={closeRequirement}
                requirementIds={data?.today.list.map((item) => item.id) ?? []}
                onRequirementIdChange={(id) => updateParams({ requirementId: id })}
            />
            </div>
        </div>
    );
}
