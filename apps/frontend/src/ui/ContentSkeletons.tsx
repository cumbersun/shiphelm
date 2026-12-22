import type { CSSProperties, ReactNode } from 'react';
import { Skeleton } from '@gate/gate-ui';
import './ContentSkeletons.css';

const ROWS = [0, 1, 2];
const TITLE_WIDTHS = ['68%', '52%', '76%'];

/** Decorative placeholders share one accessible status, never fake actionable controls. */
function SkeletonRegion({ label, children, className = '' }: { label: string; children: ReactNode; className?: string }) {
    return <div role="status" aria-label={label} aria-busy="true" className={`content-skeleton min-w-0 ${className}`}>
        <div aria-hidden="true">{children}</div>
    </div>;
}

export function DocumentCardsSkeleton() {
    return <SkeletonRegion label="正在加载文档列表" className="requirement-documents-panel doc-preview-panel">
        <div className="requirement-documents-list">
            <div className="requirement-document-grid doc-skeleton-grid">
                {['68%', '82%', '56%', '74%'].map(width => (
                    <div key={width} className="requirement-document-card">
                        <Skeleton w="100%" h={84} radius={0} />
                        <div className="requirement-document-header flex flex-col gap-2">
                            <Skeleton w={width} h={14} />
                            <div className="flex h-5 items-center justify-between">
                                <Skeleton w={16} h={16} radius={99} /><Skeleton w={60} h={10} />
                            </div>
                        </div>
                    </div>
                ))}
            </div>
        </div>
    </SkeletonRegion>;
}

export function DocumentRowsSkeleton() {
    return <SkeletonRegion label="正在加载文档列表" className="requirement-documents-panel doc-list-panel">
        <div className="requirement-document-grid">
            {ROWS.map((row) => <div key={row} className="requirement-document-card">
                <div className="requirement-document-card-main requirement-document-card-content pointer-events-none">
                    <Skeleton w="100%" h={36} radius={8} />
                    <Skeleton w={TITLE_WIDTHS[row]} h={12} />
                    <Skeleton w={16} h={16} radius={99} /><Skeleton w={64} h={10} />
                </div>
            </div>)}
        </div>
    </SkeletonRegion>;
}

export function DocumentPreviewSkeleton() {
    return <SkeletonRegion label="正在加载文档正文">
        <div className="mx-auto flex w-full max-w-[900px] flex-col gap-4 p-6">
            <Skeleton w="45%" h={22} />
            {[92, 84, 66, 89, 75].map(width => <Skeleton key={width} w={`${width}%`} h={13} />)}
        </div>
    </SkeletonRegion>;
}

export function TaskRowsSkeleton() {
    return <SkeletonRegion label="正在加载任务列表">
        <div className="flex flex-col gap-2">{ROWS.map((row) => <div key={row} className="content-skeleton-task-row flex h-7 min-w-0 items-center gap-2 px-2">
            <div className="w-6 shrink-0"><Skeleton w={14} h={14} radius={99} /></div>
            <div className="min-w-0 flex-1"><Skeleton w={TITLE_WIDTHS[row]} h={14} /></div>
            <div className="content-skeleton-task-owner flex w-[180px] shrink-0 items-center gap-2"><Skeleton w={20} h={20} radius={99} /><Skeleton w={48} h={12} /></div>
            <div className="content-skeleton-task-date w-[140px] shrink-0"><Skeleton w={112} h={14} /></div>
            <div className="w-7 shrink-0" />
        </div>)}</div>
    </SkeletonRegion>;
}

export function RelatedBugRowsSkeleton() {
    return <SkeletonRegion label="正在加载关联 BUG">
        <div className="flex flex-col gap-2">{ROWS.map((row) => <div key={row} className="flex h-7 min-w-0 items-center gap-2 px-2">
            <div className="min-w-0 flex-1"><Skeleton w={TITLE_WIDTHS[row]} h={14} /></div>
            <Skeleton w={64} h={20} radius={4} /><Skeleton w={28} h={18} radius={4} /><Skeleton w={20} h={20} radius={99} /><div className="w-7 shrink-0" />
        </div>)}</div>
    </SkeletonRegion>;
}

export function ActivitySkeleton() {
    return <SkeletonRegion label="正在加载动态">
        <div className="flex flex-col gap-5 py-1">{ROWS.map((row) => <div key={row} className="flex min-w-0 items-start gap-3">
            <Skeleton w={28} h={28} radius={99} />
            <div className="flex min-w-0 flex-1 flex-col gap-3 py-1">
                <div className="flex items-center gap-3"><Skeleton w={72} h={12} /><Skeleton w={56} h={10} /></div>
                <Skeleton w={TITLE_WIDTHS[row]} h={12} />
                {row === 1 ? <Skeleton w="38%" h={12} /> : null}
            </div>
        </div>)}</div>
    </SkeletonRegion>;
}

/** Only scaffold the time axis and names. No fabricated dates, bars or progress. */
export function GanttSkeleton({ label = '正在加载需求排期', leftWidth = 410, rowHeight = 46, rows = 4 }: {
    label?: string; leftWidth?: number; rowHeight?: number; rows?: number;
} = {}) {
    return <SkeletonRegion label={label} className="w-full">
        <div className="overflow-x-auto">
            <div className="content-skeleton-gantt" style={{ '--skeleton-left-width': `${leftWidth}px`, minWidth: leftWidth + 320 } as CSSProperties}>
                <div className="content-skeleton-gantt-head"><Skeleton w={88} h={12} /></div>
                <div className="content-skeleton-gantt-dates">{[0, 1, 2, 3, 4, 5].map((col) => <Skeleton key={col} w={28} h={10} />)}</div>
                {Array.from({ length: rows }, (_, row) => <div key={row} className="contents">
                    <div className="content-skeleton-gantt-name" style={{ height: rowHeight }}><Skeleton w={TITLE_WIDTHS[row % 3]} h={14} /></div>
                    <div className="content-skeleton-gantt-track" style={{ height: rowHeight }} />
                </div>)}
            </div>
        </div>
    </SkeletonRegion>;
}

export function ProjectStatisticsSkeleton() {
    return <SkeletonRegion label="正在加载项目统计">
        <div className="flex items-center gap-3 py-2"><Skeleton w={44} h={24} /><Skeleton w={72} h={24} /></div>
        <div className="project-statistics-inset flex items-center gap-2 py-3"><Skeleton w={170} h={24} /><Skeleton w={48} h={12} /></div>
        <div className="project-statistics-inset grid gap-[16px] [grid-template-columns:repeat(auto-fit,minmax(min(100%,280px),1fr))]">
            {[0, 1].map((card) => <div key={card} className="flex h-[294px] flex-col gap-4 rounded-[10px] border border-solid border-[var(--color-line-border-subtle)] p-4">
                <Skeleton w={100} h={16} /><Skeleton w={142} h={12} />
                <div className="my-auto flex flex-col gap-4">{TITLE_WIDTHS.map((width) => <Skeleton key={width} w={width} h={10} />)}</div>
            </div>)}
        </div>
    </SkeletonRegion>;
}

export function MetricsOverviewSkeleton() {
    return <SkeletonRegion label="正在加载效能度量" className="mx-6 my-6">
        <div className="grid grid-cols-1 gap-6 md:grid-cols-2 lg:grid-cols-4">{[0, 1, 2, 3].map((card) => <div key={card} className="flex min-w-0 flex-col gap-4 py-6">
            <Skeleton w={104} h={14} /><Skeleton w={84} h={30} /><Skeleton w="70%" h={12} />
        </div>)}</div>
        <div className="mt-6 flex flex-col gap-5">
            <div className="flex items-center justify-between"><Skeleton w={128} h={18} /><Skeleton w={120} h={28} radius={99} /></div>
            <div className="content-skeleton-metrics-table">
                <div className="flex h-8 items-center gap-6 bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-3">{[3, 1, 1, 1, 1].map((flex, i) => <div key={i} style={{ flex }}><Skeleton w="65%" h={12} /></div>)}</div>
                {[0, 1, 2, 3, 4].map((row) => <div key={row} className="flex h-10 items-center gap-6 px-3">{[3, 1, 1, 1, 1].map((flex, col) => <div key={col} style={{ flex }}><Skeleton w={col ? '48%' : TITLE_WIDTHS[row % 3]} h={14} /></div>)}</div>)}
            </div>
        </div>
    </SkeletonRegion>;
}

export function ReleaseListSkeleton() {
    return <SkeletonRegion label="正在加载当日需求" className="overflow-x-auto">
        <div className="min-w-[656px]">{[0, 1, 2, 3, 4].map((row) => <div key={row} className="grid h-[44px] grid-cols-[minmax(240px,32fr)_minmax(130px,18fr)_minmax(56px,8fr)_minmax(112px,14fr)_minmax(120px,16fr)_minmax(96px,12fr)] items-center gap-4 px-2">
            <Skeleton w={TITLE_WIDTHS[row % 3]} h={14} /><Skeleton w={72} h={20} /><Skeleton w={28} h={18} /><Skeleton w={80} h={18} />
            <div className="flex items-center gap-2"><Skeleton w={20} h={20} radius={99} /><Skeleton w={48} h={12} /></div><Skeleton w={64} h={20} />
        </div>)}</div>
    </SkeletonRegion>;
}

export function KnowledgeCardsSkeleton() {
    return <SkeletonRegion label="正在加载上下文引擎">
        <div className="grid grid-cols-3 gap-6">{[0, 1, 2, 3, 4, 5].map((card) => <div key={card} className="flex min-w-0 flex-col gap-3 rounded-xl bg-[var(--color-bg-secondary,var(--app-surface-alt))] p-5">
            <div className="flex items-start gap-4"><div className="flex h-[39px] min-w-0 flex-1 flex-col justify-center gap-2"><Skeleton w={TITLE_WIDTHS[card % 3]} h={16} /><Skeleton w={56} h={12} /></div><Skeleton w={36} h={36} radius={8} /></div>
            <div className="flex gap-1"><Skeleton w={64} h={18} /><Skeleton w={48} h={18} /></div>
        </div>)}</div>
    </SkeletonRegion>;
}

export function ResourceCalendarSkeleton() {
    return <div className="min-w-0 w-full">
        <div className="content-skeleton flex flex-wrap items-center gap-3 p-4" aria-hidden="true"><Skeleton w={180} h={32} radius={8} /><Skeleton w={108} h={28} radius={99} /><Skeleton w={176} h={28} radius={99} /></div>
        <GanttSkeleton label="正在加载资源日历" leftWidth={240} rowHeight={124} rows={3} />
    </div>;
}
