/**
 * @file src/views/project-space/project-manage/detail/gantt/components/ProjectGanttBar.tsx
 * @module project-space/project-manage/detail
 * @description 项目甘特图排期条（SVAR taskTemplate）
 * @owner miquel-fe
 */
import type { CSSProperties } from 'react';
import { Tooltip } from '@gate/gate-ui';
import type { IApi } from '@svar-ui/react-gantt';
import { formatDate } from '../../detailFormModel';
import { PROJECT_GANTT_PALETTE, PROJECT_GANTT_REQUIREMENT_ROW_HEIGHT, formatGanttRange } from '../projectGanttModel';
import type { ProjectGanttTask } from '../projectGanttSvarAdapter';

type ProjectGanttBarGeometry = { $x?: number; $y?: number; $w?: number };

// 10px 半粗数字约 6px/字，加左右内边距；条宽不足时文字移到条形右侧
const PROJECT_GANTT_BAR_CHAR_WIDTH = 6;
const PROJECT_GANTT_BAR_PADDING = 12;

/** 需求行整行底色：SVAR 时间轴的行背景为 canvas，借需求条模板向左右铺满所在行 */
function ProjectGanttRequirementBand({ geometry, api }: { geometry: ProjectGanttBarGeometry; api: IApi }) {
    const x = geometry.$x ?? 0;
    const y = geometry.$y ?? 0;
    const rowTop = Math.floor(y / PROJECT_GANTT_REQUIREMENT_ROW_HEIGHT) * PROJECT_GANTT_REQUIREMENT_ROW_HEIGHT;
    const { _scales: scales } = api.getState() as { _scales?: { width?: number } };
    return (
        <span
            aria-hidden="true"
            className="project-gantt-requirement-band"
            style={{
                left: -x,
                top: rowTop - y,
                width: scales?.width ?? 0,
                height: PROJECT_GANTT_REQUIREMENT_ROW_HEIGHT,
            }}
        />
    );
}

function ProjectGanttBar({ data, api }: { data: unknown; api: IApi }) {
    const task = data as ProjectGanttTask & ProjectGanttBarGeometry;
    const isRequirement = task.rowType === 'requirement';
    const band = isRequirement ? <ProjectGanttRequirementBand geometry={task} api={api} /> : null;

    if (!task.range) {
        return isRequirement
            ? band
            : <span className="project-gantt-unscheduled text-[11px] text-[var(--color-text-text-secondary)]">未排期</span>;
    }

    const color = PROJECT_GANTT_PALETTE[task.colorIndex % PROJECT_GANTT_PALETTE.length];
    const rangeText = formatGanttRange(task.range);
    const labelOutside = (task.$w ?? 0) < rangeText.length * PROJECT_GANTT_BAR_CHAR_WIDTH + PROJECT_GANTT_BAR_PADDING;

    return (
        <>
            {band}
            <Tooltip label={`${task.text}：${formatDate(task.plannedStartAt)} - ${formatDate(task.plannedEndAt)}`}>
                <div
                    className={`${isRequirement ? 'project-gantt-summary-bar' : 'project-gantt-node-bar'} project-gantt-bar flex items-center overflow-hidden rounded px-1.5 text-[10px] font-semibold shadow-sm`}
                    style={{
                        '--project-gantt-palette': color.soft,
                        background: isRequirement
                            ? color.soft
                            : `linear-gradient(to right, ${color.progress} 0, ${color.progress} 4px, var(--color-cmpt-button-soft,#f5f6f7) 4px, var(--color-cmpt-button-soft,#f5f6f7) 100%)`,
                        border: isRequirement ? `1px solid ${color.border}` : 'none',
                        color: 'var(--color-text-text-primary)',
                    } as CSSProperties}
                >
                    {labelOutside ? null : <span className="truncate">{rangeText}</span>}
                </div>
            </Tooltip>
            {labelOutside ? (
                <span className="project-gantt-bar-label text-[10px] font-semibold text-[var(--color-text-text-secondary)]">{rangeText}</span>
            ) : null}
        </>
    );
}

export { ProjectGanttBar };
