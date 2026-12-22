import { IconChevronDown, IconChevronRight } from '@/ui/icons';
/**
 * @file src/components/advanced-entity/EntityGroupRows.tsx
 * @module query-views
 * @description 分组标题、组合值标签与游标加载行。
 * @owner hankin
 */
import { ConcentricRing as GateLoading } from '@/ui/ConcentricRing';
import type { ReactNode } from 'react';
import { Button as GateButton, Skeleton } from '@gate/gate-ui';

import { Tag as CodriveTag } from '@/ui';
import type { EntityGroupPathSegment } from './advancedEntityTypes';
import type { EntityLeafState } from './useEntityCursorGrouping';
import { shouldRenderEntityGroupLoadStatus } from './useEntityCursorGrouping';
import type { ResolvedEntityGroupNode } from './entityGroupModel';

export function EntityGroupHeader({
    node,
    expanded,
    onToggle,
    stickyOffset = 10,
    fieldLabel,
}: {
    node: ResolvedEntityGroupNode;
    expanded: boolean;
    onToggle: () => void;
    stickyOffset?: number;
    fieldLabel?: string;
}) {
    const Icon = expanded ? IconChevronDown : IconChevronRight;
    const groupTone = node.depth === 0 ? 'space' : 'brand';
    return (
        <button
            type="button"
            className="sticky z-[4] flex min-h-8 w-fit max-w-full cursor-pointer items-center gap-2 border-0 bg-transparent px-2 py-1 text-left"
            style={{ left: stickyOffset, paddingInlineStart: 8 + node.depth * 16 }}
            data-entity-group-header="true"
            data-entity-group-depth={node.depth}
            aria-expanded={expanded}
            onClick={(event) => {
                event.stopPropagation();
                onToggle();
            }}
        >
            <Icon size={14} stroke={1.8} className="shrink-0 text-[var(--color-icon-icon-secondary,var(--app-text-muted))]" aria-hidden="true" />
            {fieldLabel ? <span className="text-[12px] text-[var(--color-text-text-tertiary)]">{fieldLabel}</span> : null}
            {node.valueLabels?.length ? node.valueLabels.map((label, index) => <CodriveTag key={`${index}:${label}`} variant="mono" tone={groupTone}>{label}</CodriveTag>) : <CodriveTag variant="mono" tone={groupTone}>{node.label}</CodriveTag>}
            <span className="text-[12px] font-normal text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                {node.count}
            </span>
        </button>
    );
}

export function EntityGroupContent({
    depth,
    children,
}: {
    depth: number;
    children: ReactNode;
}) {
    const groupDepth = Math.max(1, depth);
    return (
        <div
            className="min-w-0"
            style={{ paddingInlineStart: 8 + groupDepth * 16 }}
            data-entity-group-content="true"
        >
            {children}
        </div>
    );
}

export function EntityGroupLoadStatus<Row>({
    state,
    depth,
    path,
    onLoadMore,
    onRetry,
    skeletonLoading = false,
}: {
    state: EntityLeafState<Row>;
    depth: number;
    path: EntityGroupPathSegment[];
    onLoadMore: () => void;
    onRetry: () => void;
    skeletonLoading?: boolean;
}) {
    if (!shouldRenderEntityGroupLoadStatus(state)) return null;

    if (skeletonLoading && state.loading) {
        return <div role="status" aria-label="正在加载组内需求" aria-busy="true"
            className="flex min-h-9 items-center gap-4 py-1" style={{ paddingInlineStart: 8 + depth * 16 }}>
            <Skeleton w="36%" h={16} />
            <Skeleton w="15%" h={16} />
            <Skeleton w="20%" h={16} />
        </div>;
    }
    const isLoadingMore = state.loading && state.rows.length > 0;
    const showLoadMore = !state.error
        && state.loaded
        && state.rows.length > 0
        && (state.hasMore || isLoadingMore);
    return (
        <div
            className="flex min-h-9 w-full items-center gap-2 px-2 py-1 text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]"
            style={showLoadMore ? undefined : { paddingInlineStart: 8 + depth * 16 }}
            data-group-path={JSON.stringify(path)}
        >
            {state.loading && !isLoadingMore ? (
                <>
                    <GateLoading size={14} />
                    <span>正在加载组内数据</span>
                </>
            ) : state.error ? (
                <>
                    <span>{state.error}</span>
                    <GateButton type="text" size="xxs" px={0} onClick={onRetry}>重试</GateButton>
                </>
            ) : !state.loaded ? (
                <span>展开后加载组内数据</span>
            ) : state.rows.length === 0 ? (
                <span>暂无数据</span>
            ) : (
                <span
                    className="sticky left-1/2 inline-flex -translate-x-1/2 items-center justify-center"
                    data-group-load-status="viewport-centered"
                >
                    <GateButton
                        type="text"
                        size="xxs"
                        h={28}
                        px={8}
                        fz={13}
                        fw={500}
                        c="var(--app-accent)"
                        loading={isLoadingMore}
                        onClick={onLoadMore}
                    >
                        继续加载
                    </GateButton>
                </span>
            )}
        </div>
    );
}
