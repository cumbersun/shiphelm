/**
 * @file src/components/advanced-entity/entityListTagCells.tsx
 * @module advanced-entity
 * @description 高级实体列表中的状态、优先级与分类标签渲染。
 * @owner beckham-be, miquel-fe, wick-fe
 */
import type { ReactNode } from 'react';
import { Popover } from 'antd';
import { Tag } from '@/ui';
import type { BugSeverity, BugStatus } from '@/types/bug';
import { getProjectListStatusMeta } from '@/views/project-space/project-manage/table/ProjectSpaceProjectsPageModel';
import {
    BUG_SEVERITY_CODE,
    BUG_SEVERITY_TONE,
    BUG_STATUS_LABELS,
    CLIENT_TYPE_VISIBLE_COUNT,
    resolveEntityPriorityMeta,
    resolvePriorityTone,
    resolveProjectStatusTone,
    resolveRequirementQueryViewStatusMeta,
    resolveTaskStatusMeta,
} from './entityListTagModel';

export {
    parseEntityClientTypes,
    resolveClientTypeLabels,
} from './entityListTagModel';

export function renderBugStatusTag(status: string, displayLabel?: string): ReactNode {
    const meta = BUG_STATUS_LABELS[status as BugStatus];
    if (meta) {
        return <Tag variant="status" tone={meta.tone}>{meta.label}</Tag>;
    }
    const label = displayLabel && displayLabel !== '-' ? displayLabel : status;
    if (!label) {
        return <span className="text-[12px] text-[var(--app-text-muted)]">-</span>;
    }
    return <Tag variant="status" tone="muted">{label}</Tag>;
}

export function renderBugSeverityTag(severity: string, displayLabel?: string): ReactNode {
    const tone = BUG_SEVERITY_TONE[severity as BugSeverity] ?? 'p3';
    const label = BUG_SEVERITY_CODE[severity as BugSeverity]
        ?? (displayLabel && displayLabel !== '-' ? displayLabel : severity);
    if (!label) {
        return <span className="text-[12px] text-[var(--app-text-muted)]">-</span>;
    }
    return <Tag variant="priority" tone={tone}>{label}</Tag>;
}

export function renderEntityPriorityTag(priority: string, displayLabel?: string): ReactNode {
    const meta = resolveEntityPriorityMeta(priority);
    if (!meta) {
        if (displayLabel && displayLabel !== '-') {
            return <Tag variant="status" tone="muted">{displayLabel}</Tag>;
        }
        return <span className="text-[12px] text-[var(--app-text-muted)]">-</span>;
    }
    return (
        <Tag variant="priority" tone={resolvePriorityTone(priority)}>
            {meta.label}
        </Tag>
    );
}

export function renderProjectStatusTag(status: string): ReactNode {
    const meta = getProjectListStatusMeta(status);
    return <Tag variant="status" tone={resolveProjectStatusTone(status)}>{meta.label}</Tag>;
}

export function renderTaskStatusTag(status: string, displayLabel?: string): ReactNode {
    const meta = resolveTaskStatusMeta(status, displayLabel);
    return <Tag variant="status" tone={meta.tone}>{meta.label}</Tag>;
}

export function renderRequirementQueryViewStatusTag(
    raw: string,
    display: string,
    lifecycleStatus?: string,
): ReactNode {
    const meta = resolveRequirementQueryViewStatusMeta(raw, display, lifecycleStatus);
    if (!meta) {
        return <span className="text-[12px] text-[var(--app-text-muted)]">-</span>;
    }
    return <Tag variant="status" tone={meta.tone}>{meta.label}</Tag>;
}

export function renderEntityClientTypeTags(types: string[], labels: string[]): ReactNode {
    if (types.length === 0) {
        return <span className="text-[12px] text-[var(--app-text-muted)]">-</span>;
    }

    const visibleTypes = types.slice(0, CLIENT_TYPE_VISIBLE_COUNT);
    const hiddenCount = Math.max(0, types.length - visibleTypes.length);

    return (
        <span className="inline-flex min-w-0 flex-wrap items-center gap-1">
            {visibleTypes.map((type, index) => (
                // 「所属端」用设计系统里同名的 mono/endpoint（15% 透明底 + 同色文字），不是 category 分类色
                <Tag key={type} variant="mono" tone="endpoint">
                    {labels[index] ?? type}
                </Tag>
            ))}
            {hiddenCount > 0 ? (
                <Popover
                    trigger="click"
                    placement="bottomLeft"
                    arrow={false}
                    overlayClassName="[&_.ant-popover-inner]:!rounded-[8px] [&_.ant-popover-inner]:!p-3 [&_.ant-popover-inner]:!shadow-[0_8px_24px_rgba(0,0,0,0.12)]"
                    content={(
                        <ul className="m-0 flex list-none flex-col gap-3 p-1">
                            {labels.map((label) => (
                                <li
                                    key={label}
                                    className="text-[14px] leading-none text-[var(--color-text-text-primary,var(--app-text))]"
                                >
                                    {label}
                                </li>
                            ))}
                        </ul>
                    )}
                >
                    <button
                        type="button"
                        aria-label={`查看全部 ${labels.length} 个所属端`}
                        className="inline-flex h-5 min-w-5 shrink-0 items-center justify-center rounded-full border-0 bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-1.5 text-[10px] font-medium leading-none text-[var(--color-text-text-secondary,var(--app-text-secondary))] transition-colors hover:bg-[var(--color-bg-tertiary,var(--app-surface-alt))] hover:text-[var(--color-text-text-primary,var(--app-text))]"
                    >
                        +{hiddenCount}
                    </button>
                </Popover>
            ) : null}
        </span>
    );
}
