import { useEffect, useMemo, useRef } from 'react';
import { EmptyState } from '@/ui/EmptyState';
import { gantt } from 'dhtmlx-gantt';
import type { ScheduleTaskDateChange, RequirementScheduleGanttModel } from './RequirementScheduleGanttModel';
import {
    REQUIREMENT_GANTT_PALETTE,
    formatGanttScheduleLabel,
    getGanttDurationDays,
} from './requirementScheduleGanttTheme';
import 'dhtmlx-gantt/codebase/dhtmlxgantt.css';
import './RequirementScheduleGantt.css';

type ScheduleGanttScale = 'day' | 'week' | 'month';
export type { ScheduleGanttScale };
export type RequirementScheduleEditField = 'assignee' | 'title';

const GANTT_GRID_MERGED_HEADER_LABEL = '节点/任务';
const GANTT_GRID_MERGED_HEADER_COLUMNS = ['taskTitle', 'assigneeName', 'statusText'] as const;

interface RequirementScheduleGanttProps {
    model: RequirementScheduleGanttModel;
    readonly?: boolean;
    selectedCardId?: string;
    resetVersion?: number;
    /** Let a bounded drawer own the height and use the chart’s internal scrolling. */
    fillContainer?: boolean;
    scale?: ScheduleGanttScale;
    onTaskFieldEdit?: (taskId: string, field: RequirementScheduleEditField) => void;
    onTaskDateChange?: (change: ScheduleTaskDateChange) => void;
}

interface GanttTaskRecord {
    id: string;
    text: string;
    start_date: Date;
    end_date: Date;
    duration: number;
    progress: number;
    parent?: string;
    open?: boolean;
    type?: string;
    rowType: 'node' | 'task';
    assigneeName: string;
    assigneeAvatarUrl?: string;
    taskTitle: string;
    nodeTitle: string;
    phaseName: string;
    status: string;
    statusText: string;
    cardId: string;
    isUnscheduled: boolean;
    colorIndex: number;
    scheduleLabel: string;
    textColor: string;
}

export function RequirementScheduleGantt({
    model,
    readonly = false,
    selectedCardId,
    resetVersion = 0,
    fillContainer = false,
    scale = 'day',
    onTaskFieldEdit,
    onTaskDateChange,
}: RequirementScheduleGanttProps) {
    const shellRef = useRef<HTMLDivElement | null>(null);
    const containerRef = useRef<HTMLDivElement | null>(null);
    const handlerRef = useRef(onTaskDateChange);
    const editHandlerRef = useRef(onTaskFieldEdit);
    const readonlyRef = useRef(readonly);
    const selectedCardIdRef = useRef(selectedCardId);

    useEffect(() => {
        handlerRef.current = onTaskDateChange;
        editHandlerRef.current = onTaskFieldEdit;
        readonlyRef.current = readonly;
        selectedCardIdRef.current = selectedCardId;
    }, [onTaskFieldEdit, onTaskDateChange, readonly, selectedCardId]);

    const ganttData = useMemo(() => {
        const nodeColorIndexById = new Map(model.nodes.map((node, index) => [node.id, index % REQUIREMENT_GANTT_PALETTE.length]));
        const resolveColorIndex = (nodeId: string) => nodeColorIndexById.get(nodeId) ?? 0;

        return {
            data: [
                ...model.nodes.map<GanttTaskRecord>((node) => {
                    const colorIndex = resolveColorIndex(node.id);
                    return {
                        id: node.id,
                        text: node.title,
                        start_date: node.startDate,
                        end_date: node.endDate,
                        duration: getGanttDurationDays(node.startDate, node.endDate),
                        progress: node.progress,
                        open: false,
                        type: String(gantt.config.types.project ?? 'project'),
                        rowType: 'node',
                        assigneeName: '',
                        assigneeAvatarUrl: undefined,
                        taskTitle: node.title,
                        nodeTitle: node.title,
                        phaseName: node.phaseName,
                        status: node.progress >= 1 ? 'done' : node.progress > 0 ? 'active' : 'pending',
                        statusText: `${node.completedCount}/${node.taskCount}`,
                        cardId: node.cardId,
                        isUnscheduled: false,
                        colorIndex,
                        scheduleLabel: formatGanttScheduleLabel(node.startDate, node.endDate),
                        textColor: '#070808',
                    };
                }),
                ...model.tasks.map<GanttTaskRecord>((task) => {
                    const parentId = `node:${task.nodeId || task.cardId || task.nodeTitle}`;
                    const colorIndex = resolveColorIndex(parentId);
                    return {
                        id: task.id,
                        text: task.isUnscheduled ? '待排期' : task.taskTitle,
                        start_date: task.startDate,
                        end_date: task.endDate,
                        duration: task.durationDays,
                        progress: task.status === 'done' ? 1 : task.status === 'active' ? 0.45 : 0,
                        parent: parentId,
                        rowType: 'task',
                        assigneeName: task.assigneeName,
                        assigneeAvatarUrl: task.assigneeAvatarUrl,
                        taskTitle: task.taskTitle,
                        nodeTitle: task.nodeTitle,
                        phaseName: task.phaseName,
                        status: task.status,
                        statusText: task.statusText,
                        cardId: task.cardId,
                        isUnscheduled: task.isUnscheduled,
                        colorIndex,
                        scheduleLabel: formatGanttScheduleLabel(task.startDate, task.endDate, task.isUnscheduled),
                        textColor: '#070808',
                    };
                }),
            ],
            links: model.links,
        };
    }, [model]);

    useEffect(() => {
        if (!containerRef.current || model.taskCount === 0) return;

        configureGanttBase(fillContainer);
        applyGanttScale(scale);
        applyReadonly(readonly);

        const eventIds = [
            gantt.attachEvent('onBeforeTaskDrag', (id) => {
                const task = gantt.getTask(id) as unknown as GanttTaskRecord;
                return task.rowType !== 'node';
            }),
            gantt.attachEvent('onAfterTaskDrag', (id) => {
                if (readonlyRef.current) return true;
                const task = gantt.getTask(id) as unknown as GanttTaskRecord;
                if (task.rowType === 'node') return true;
                if (!task.start_date || !task.end_date) return true;
                handlerRef.current?.({
                    taskId: String(id),
                    startDate: new Date(task.start_date.getTime()),
                    endDate: new Date(task.end_date.getTime()),
                });
                return true;
            }),
            gantt.attachEvent('onBeforeLightbox', () => false),
            gantt.attachEvent('onTaskClick', (id, event) => {
                const task = gantt.getTask(id) as unknown as GanttTaskRecord & { $open?: boolean };
                if (task.rowType === 'node') {
                    if (task.$open) gantt.close(id);
                    else gantt.open(id);
                    gantt.render();
                    event?.preventDefault?.();
                    return false;
                }
                const field = resolveEditFieldFromEvent(event);
                if (!field) return true;
                if (readonlyRef.current) return false;
                editHandlerRef.current?.(String(id), field);
                event?.preventDefault?.();
                return true;
            }),
        ];

        gantt.templates.task_class = (_start, _end, task) => {
            const data = task as unknown as GanttTaskRecord;
            if (data.rowType === 'node') {
                return `requirement-gantt-node-summary requirement-gantt-task-readonly requirement-gantt-palette-${data.colorIndex}`;
            }
            const classNames = [
                'requirement-gantt-task-bar',
                `requirement-gantt-palette-${data.colorIndex}`,
            ];
            if (data.isUnscheduled) classNames.push('requirement-gantt-task-unscheduled');
            return classNames.join(' ');
        };
        gantt.templates.task_text = (_start, _end, task) => {
            const data = task as unknown as GanttTaskRecord;
            return escapeHtml(data.scheduleLabel);
        };
        gantt.templates.tooltip_text = (_start, _end, task) => {
            const data = task as unknown as GanttTaskRecord;
            if (data.rowType === 'node') {
                return [
                    `<b>${escapeHtml(data.nodeTitle)}</b>`,
                    `任务完成：${escapeHtml(data.statusText)}`,
                    escapeHtml(data.phaseName),
                ].filter(Boolean).join('<br/>');
            }
            return [
                `<b>${escapeHtml(data.taskTitle)}</b>`,
                `负责人：${escapeHtml(data.assigneeName)}`,
                `节点：${escapeHtml(data.nodeTitle)}`,
                `排期：${escapeHtml(data.scheduleLabel)}`,
                escapeHtml(data.phaseName),
            ].filter(Boolean).join('<br/>');
        };
        gantt.templates.grid_row_class = (_start, _end, task) => (
            (task as unknown as GanttTaskRecord).rowType === 'node' ? 'requirement-gantt-node-row' : ''
        );
        gantt.templates.task_row_class = (_start, _end, task) => (
            (task as unknown as GanttTaskRecord).rowType === 'node' ? 'requirement-gantt-node-row' : ''
        );

        const container = containerRef.current;
        eventIds.push(
            gantt.attachEvent('onGanttRender', () => {
                if (container) applyMergedGridHeader(container);
                return true;
            }),
        );

        gantt.init(containerRef.current);
        gantt.clearAll();
        gantt.parse(ganttData);
        fitGanttToTasks(ganttData.data);

        // Observe the host rather than the chart: setSizes mutates the chart dimensions.
        const resizeObserver = fillContainer ? new ResizeObserver(() => gantt.setSizes()) : null;
        if (shellRef.current) resizeObserver?.observe(shellRef.current);

        return () => {
            resizeObserver?.disconnect();
            eventIds.forEach((eventId) => gantt.detachEvent(eventId));
            gantt.clearAll();
        };
    }, [ganttData, model.taskCount, readonly, resetVersion, scale, fillContainer]);

    useEffect(() => {
        if (!containerRef.current || model.taskCount === 0) return;
        applyGanttScale(scale);
        applyReadonly(readonly);
        gantt.render();
    }, [readonly, scale, model.taskCount]);

    if (model.taskCount === 0) {
        return (
            <div className={`requirement-schedule-gantt-shell flex min-h-[240px] items-center justify-center rounded-md ${fillContainer ? 'requirement-schedule-gantt-fill' : ''}`}>
                <EmptyState label="暂无任务排期，先在任务管理中新增任务。" />
            </div>
        );
    }

    return (
        <div ref={shellRef} className={`requirement-schedule-gantt-shell rounded-md ${fillContainer ? 'requirement-schedule-gantt-fill' : ''}`}>
            <div ref={containerRef} className="requirement-schedule-gantt requirement-schedule-gantt-container" />
        </div>
    );
}

function configureGanttBase(fillContainer: boolean) {
    gantt.config.autosize = fillContainer ? false : 'y';
    gantt.config.select_task = false;
    gantt.config.row_height = 46;
    gantt.config.bar_height = 24;
    gantt.config.scale_height = 30;
    gantt.config.grid_width = 410;
    gantt.config.grid_resize = true;
    gantt.config.drag_progress = false;
    gantt.config.drag_links = false;
    gantt.config.order_branch = false;
    gantt.config.show_links = true;
    gantt.config.show_progress = false;
    gantt.config.columns = [
        {
            name: 'taskTitle',
            label: '',
            width: 250,
            resize: true,
            tree: true,
            template: (task) => renderTaskTitleCell(task as unknown as GanttTaskRecord),
        },
        {
            name: 'assigneeName',
            label: '',
            width: 56,
            align: 'center',
            resize: false,
            template: (task) => {
                const data = task as unknown as GanttTaskRecord;
                return data.rowType === 'node' ? '' : renderAssigneeGridCell(data);
            },
        },
        {
            name: 'statusText',
            label: '',
            width: 104,
            align: 'center',
            template: (task) => renderStatusGridCell(task as unknown as GanttTaskRecord),
        },
    ];
}

function applyReadonly(readonly: boolean) {
    gantt.config.readonly = readonly;
    gantt.config.drag_move = !readonly;
    gantt.config.drag_resize = !readonly;
}

function applyGanttScale(scale: ScheduleGanttScale) {
    if (scale === 'month') {
        gantt.config.scales = [
            { unit: 'month', step: 1, format: '%m月' },
        ];
        return;
    }

    if (scale === 'week') {
        gantt.config.scales = [
            { unit: 'week', step: 1, format: '第%W周' },
        ];
        return;
    }

    gantt.config.scales = [
        { unit: 'day', step: 1, format: '%d日' },
    ];
}

function fitGanttToTasks(tasks: GanttTaskRecord[]) {
    if (tasks.length === 0) return;
    const firstStart = tasks.reduce((min, task) => (task.start_date < min ? task.start_date : min), tasks[0].start_date);
    gantt.showDate(firstStart);
}

function renderTaskTitleCell(task: GanttTaskRecord): string {
    if (task.rowType === 'node') {
        return `<span class="requirement-gantt-node-title" title="${escapeHtml(task.nodeTitle)}">${escapeHtml(task.nodeTitle)}</span>`;
    }
    return renderEditableGridCell(task.taskTitle, 'title');
}

function renderStatusGridCell(task: GanttTaskRecord): string {
    if (task.rowType === 'node') {
        const percent = `${Math.round(task.progress * 100)}%`;
        return [
            '<div class="requirement-gantt-node-metrics">',
            `<span class="requirement-gantt-metric-tag">${escapeHtml(percent)}</span>`,
            `<span class="requirement-gantt-metric-tag">${escapeHtml(task.statusText)}</span>`,
            '</div>',
        ].join('');
    }
    return `<span class="requirement-gantt-status">${escapeHtml(task.statusText)}</span>`;
}

function renderAssigneeGridCell(task: GanttTaskRecord): string {
    const fallback = escapeHtml(task.assigneeName.slice(0, 1).toUpperCase() || '?');
    const avatar = task.assigneeAvatarUrl
        ? `<img class="requirement-gantt-assignee-avatar" src="${escapeHtml(task.assigneeAvatarUrl)}" alt="${escapeHtml(task.assigneeName)}" />`
        : `<span class="requirement-gantt-assignee-avatar requirement-gantt-assignee-avatar-fallback">${fallback}</span>`;
    return [
        `<button type="button" class="requirement-gantt-edit-cell requirement-gantt-assignee-cell" data-gantt-edit-field="assignee" title="${escapeHtml(task.assigneeName)}">`,
        avatar,
        '</button>',
    ].join('');
}

function renderEditableGridCell(value: string, field: RequirementScheduleEditField): string {
    const titleClass = field === 'title' ? ' requirement-gantt-title-cell' : '';
    return `<button type="button" class="requirement-gantt-edit-cell${titleClass}" data-gantt-edit-field="${field}" title="${escapeHtml(value)}">${escapeHtml(value)}</button>`;
}

function resolveEditFieldFromEvent(event?: Event): RequirementScheduleEditField | null {
    const target = event?.target;
    if (!(target instanceof Element)) return null;
    const editable = target.closest<HTMLElement>('[data-gantt-edit-field]');
    const field = editable?.dataset.ganttEditField;
    return field === 'assignee' || field === 'title' ? field : null;
}

function escapeHtml(value: string): string {
    return value
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/"/g, '&quot;')
        .replace(/'/g, '&#39;');
}

function applyMergedGridHeader(container: HTMLElement) {
    const scale = container.querySelector<HTMLElement>('.gantt_grid_scale');
    if (!scale) return;

    const headerCells = GANTT_GRID_MERGED_HEADER_COLUMNS
        .map((columnName) => scale.querySelector<HTMLElement>(`.gantt_grid_head_${columnName}`))
        .filter((cell): cell is HTMLElement => Boolean(cell));
    if (headerCells.length !== GANTT_GRID_MERGED_HEADER_COLUMNS.length) return;

    const mergedWidth = headerCells.reduce((total, cell) => total + cell.offsetWidth, 0);
    headerCells.forEach((cell, index) => {
        cell.textContent = '';
        cell.classList.add('requirement-gantt-grid-head-merged-part');
        if (index < headerCells.length - 1) {
            cell.style.borderRight = 'none';
        }
    });

    scale.querySelectorAll<HTMLElement>('.gantt_grid_column_resize_wrap').forEach((wrap) => {
        const columnIndex = Number(wrap.getAttribute('column_index'));
        wrap.style.display = Number.isFinite(columnIndex) && columnIndex < headerCells.length - 1 ? 'none' : '';
    });

    let overlay = scale.querySelector<HTMLElement>('.requirement-gantt-grid-head-merged');
    if (!overlay) {
        overlay = document.createElement('div');
        overlay.className = 'requirement-gantt-grid-head-merged';
        scale.appendChild(overlay);
    }
    overlay.textContent = GANTT_GRID_MERGED_HEADER_LABEL;
    overlay.style.width = `${mergedWidth}px`;
}
