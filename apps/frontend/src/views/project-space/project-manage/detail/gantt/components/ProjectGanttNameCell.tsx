/**
 * @file src/views/project-space/project-manage/detail/gantt/components/ProjectGanttNameCell.tsx
 * @module project-space/project-manage/detail
 * @description 项目甘特图左侧「需求/节点」列单元格
 * @owner miquel-fe
 */
import type { MouseEvent } from 'react';
import { PROJECT_GANTT_PALETTE } from '../projectGanttModel';
import type { ProjectGanttTask } from '../projectGanttSvarAdapter';
import { useProjectGanttContext } from '../projectGanttContext';

/** 与排期条同色的状态点：已排期实心、未排期空心；节点行用小号点区分层级 */
function ProjectGanttStatusDot({ task }: { task: ProjectGanttTask }) {
    const color = PROJECT_GANTT_PALETTE[task.colorIndex % PROJECT_GANTT_PALETTE.length].border;
    return (
        <span
            aria-hidden="true"
            className={`${task.rowType === 'node' ? 'h-1.5 w-1.5' : 'h-2 w-2'} shrink-0 rounded-full border-[1.5px] border-solid`}
            style={{ borderColor: color, background: task.range ? color : 'transparent' }}
        />
    );
}

// SVAR 表格主体 mousedown 时会 focus 表格容器（未传 preventScroll），浏览器随之滚动详情抽屉，
// 按钮在 mouseup 前移走导致首次点击丢失；只读单元格不需要 SVAR 的单元格聚焦
const stopGridFocus = (event: MouseEvent) => event.stopPropagation();

function ProjectGanttNameCell({ row }: { row: unknown }) {
    const task = row as ProjectGanttTask;
    const { expandedRequirementIds, onToggleRequirement, onOpenRequirement } = useProjectGanttContext();

    if (task.rowType === 'node') {
        return (
            <div onMouseDown={stopGridFocus} className="relative flex h-full min-w-0 items-center gap-1.5 pl-[44px] text-[12px] text-[var(--color-text-text-secondary)]">
                {/* 树形连接线：竖线对齐需求状态点中心，最后一个节点只画到行中点 */}
                <span aria-hidden="true" className={`project-gantt-tree-line${task.isLastNode ? ' project-gantt-tree-line-last' : ''}`} />
                <ProjectGanttStatusDot task={task} />
                <span className="truncate" title={task.text}>{task.text}</span>
            </div>
        );
    }

    const expanded = expandedRequirementIds.has(task.requirementId);

    return (
        <div onMouseDown={stopGridFocus} className="project-gantt-name-requirement flex h-full min-w-0 items-center gap-2">
            <button
                type="button"
                disabled={task.nodeCount === 0}
                aria-label={expanded ? '收起需求排期节点' : '展开需求排期节点'}
                className="flex h-5 w-5 shrink-0 cursor-pointer items-center justify-center rounded text-[15px] font-semibold leading-none text-[var(--color-text-text-secondary)] transition hover:bg-[var(--detail-drawer-bg,var(--color-bg-primary))] disabled:cursor-default disabled:opacity-40"
                onClick={() => onToggleRequirement(task.requirementId)}
            >
                <svg
                    width="14"
                    height="14"
                    viewBox="0 0 14 14"
                    fill="none"
                    aria-hidden="true"
                    className={expanded ? 'rotate-180 transition-transform' : 'transition-transform'}
                >
                    <path d="M7.21412 5.02922C7.10594 4.8887 6.89403 4.8887 6.78586 5.02922L4.05855 8.5721C3.92176 8.74979 4.04843 9.00716 4.27268 9.00716H9.7273C9.95154 9.00716 10.0782 8.74979 9.94143 8.5721L7.21412 5.02922Z" fill="currentColor" />
                </svg>
            </button>
            <ProjectGanttStatusDot task={task} />
            <div className="min-w-0 flex-1">
                <button
                    type="button"
                    className="block max-w-full truncate text-left text-[12px] font-semibold text-[var(--color-text-text-primary)] transition-colors hover:text-[var(--color-link-default)] hover:underline"
                    title={task.text}
                    onClick={() => onOpenRequirement(task.requirementId)}
                >
                    {task.text}
                </button>
            </div>
        </div>
    );
}

export { ProjectGanttNameCell };
