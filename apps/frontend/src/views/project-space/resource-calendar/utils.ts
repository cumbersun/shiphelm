/**
 * @file src/views/project-space/resource-calendar/utils.ts
 * @module project-space/resource-calendar（资源日历）
 * @description 资源日历纯工具函数：视图筛选快照、看板排期条定位与 lane 打包、状态文案/BUG 排序等，被本目录各视图组件引用，含 utils.test.ts 单测覆盖。
 * @owner miquel-fe
 */
import type { CSSProperties, MouseEvent } from 'react';
import type { Dayjs } from 'dayjs';
import dayjs from 'dayjs';
import type {
    ScheduleBug,
    ScheduleDemand,
    SchedulePerson,
    ScheduleUnscheduledDemand,
    ScheduleView,
    ScheduleViewGroup,
    ScheduleViewPerson,
} from '@/api/scheduleCalendarApi';
import type { LifecycleUser } from '@/api/requirementApi';
import type { UserGroup } from '@/api/userGroupApi';
import { BUG_STATUS_LABEL, type BugStatus } from '@/types/bug';
import {
    BOARD_DEMAND_BAR_HEIGHT,
    BOARD_TASK_ROW_HEIGHT,
    WEEKDAY_LABELS,
    boardDateRangeShortcuts,
    type CreateViewFormState,
    type PeopleGroupOption,
    type PositionedScheduleDemand,
    type PositionedScheduleMission,
    type PositionedScheduleDemandLane,
    type PositionedScheduleTask,
    type ScheduleBarSpan,
    type ScheduleDemandHoverState,
} from './types';

export function encodeUserValue(id: string) {
    return `user:${id}`;
}

export function encodeGroupValue(id: string) {
    return `group:${id}`;
}

/**
 * 把 `user:id` / `group:id` 编码值拆回 id 数组。
 * 与 encodeUserValue / encodeGroupValue 成对，行为对齐 scheduleCalendarApi.splitSchedulePeopleGroupValues。
 */
function splitPeopleGroupValues(values: string[]) {
    return values.reduce<{ userIds: string[]; groupIds: string[] }>((acc, value) => {
        if (value.startsWith('group:')) {
            acc.groupIds.push(value.slice('group:'.length));
        } else if (value.startsWith('user:')) {
            acc.userIds.push(value.slice('user:'.length));
        }
        return acc;
    }, { userIds: [], groupIds: [] });
}

export function getAvatarText(label: string) {
    return label.trim().slice(0, 1).toUpperCase() || '?';
}

export function formatScheduleViewTime(value: string | number | undefined) {
    if (value === undefined || value === null || value === '') return '-';
    if (typeof value === 'number') {
        return dayjs(value > 10_000_000_000 ? value : value * 1000).format('YYYY/MM/DD HH:mm');
    }
    const parsed = dayjs(value);
    return parsed.isValid() ? parsed.format('YYYY/MM/DD HH:mm') : value;
}

export function getScheduleViewDateRange(view: ScheduleView): [Dayjs, Dayjs] | null {
    const start = view.filter?.timeRangeStart ? dayjs(view.filter.timeRangeStart) : null;
    const end = view.filter?.timeRangeEnd ? dayjs(view.filter.timeRangeEnd) : null;
    if (start?.isValid() && end?.isValid()) return [start, end];
    return null;
}

export function getScheduleViewPeopleValues(view: ScheduleView) {
    return [
        ...(view.filter?.scopePersonIds ?? []).map(encodeUserValue),
        ...(view.filter?.scopeGroupIds ?? []).map(encodeGroupValue),
    ];
}

export function normalizeScheduleFilterSnapshot(peopleValues: string[], range: [Dayjs, Dayjs] | null) {
    const peopleRange = splitPeopleGroupValues(peopleValues);
    return {
        timeRangeStart: range?.[0]?.format('YYYY-MM-DD') ?? '',
        timeRangeEnd: range?.[1]?.format('YYYY-MM-DD') ?? '',
        scopePersonIds: [...peopleRange.userIds].sort(),
        scopeGroupIds: [...peopleRange.groupIds].sort(),
    };
}

export function isSameScheduleFilterSnapshot(
    left: ReturnType<typeof normalizeScheduleFilterSnapshot>,
    right: ReturnType<typeof normalizeScheduleFilterSnapshot>,
) {
    return JSON.stringify(left) === JSON.stringify(right);
}

export function getSchedulePersonRole(person: SchedulePerson) {
    return person.department?.split('/').pop()?.trim() || person.department || '成员';
}

export function formatBoardDateHead(date: Dayjs) {
    if (isBoardToday(date)) return `今日 ${date.format('M/D')}`;
    return `${WEEKDAY_LABELS[date.day()]} ${date.format('M/D')}`;
}

export function formatBoardDate(value?: string) {
    if (!value) return '-';
    const parsed = dayjs(value);
    return parsed.isValid() ? parsed.format('YYYY/MM/DD') : value;
}

export function isBoardWeekend(date: Dayjs) {
    return date.day() === 0 || date.day() === 6;
}

export function isBoardToday(date: Dayjs) {
    return date.isSame(dayjs(), 'day');
}

export function getBoardWeekStart(date: Dayjs) {
    const daysFromMonday = (date.day() + 6) % 7;
    return date.startOf('day').subtract(daysFromMonday, 'day');
}

export function getBoardShortcutDateRange(key: (typeof boardDateRangeShortcuts)[number]['key']): [Dayjs, Dayjs] {
    const today = dayjs().startOf('day');
    const weekStart = getBoardWeekStart(today);
    switch (key) {
        case 'thisWeek':
            return [weekStart, weekStart.add(6, 'day')];
        case 'thisDoubleWeek':
            return [weekStart, weekStart.add(13, 'day')];
        case 'thisMonth':
            return [today.startOf('month'), today.endOf('month')];
        case 'thisDoubleMonth':
            return [today.startOf('month'), today.add(1, 'month').endOf('month')];
        case 'nextTwoWeeks':
            return [today, today.add(13, 'day')];
        case 'nextTwoMonths':
            return [today, today.add(2, 'month').subtract(1, 'day')];
        case 'nextYear':
            return [today, today.add(1, 'year').subtract(1, 'day')];
        default:
            return [today, today];
    }
}

export function schedulePersonToOption(person: SchedulePerson): PeopleGroupOption {
    return {
        value: encodeUserValue(person.userId),
        label: person.username,
        kind: 'user',
        avatarUrl: person.avatarUrl,
        description: [person.department, person.userKey].filter(Boolean).join(' · ') || undefined,
    };
}

export function getScheduleDemandKey(personId: string, demandId: string) {
    return `${personId}:${demandId}`;
}

export function isTerminatedScheduleDemand(demand: Pick<ScheduleDemand, 'status'>) {
    return demand.status?.toLowerCase() === 'terminated';
}

export function getTaskStatusText(status?: string) {
    const statusTextMap: Record<string, string> = {
        active: '进行中',
        pending: '待处理',
        in_progress: '进行中',
        completed: '已完成',
        done: '已完成',
        skipped: '已跳过',
        terminated: '已终止',
    };
    const normalizedStatus = status?.toLowerCase();
    return normalizedStatus ? statusTextMap[normalizedStatus] ?? status ?? normalizedStatus : '未开始';
}

/** 资源日历排期条估点数字，如 1.5 / 0.4 / 0；未填估点时返回空串。 */
export function formatScheduleEstimateValue(value?: number | string | null): string {
    const numeric = typeof value === 'string' ? Number(value) : value;
    if (numeric == null || !Number.isFinite(numeric) || numeric < 0) return '';
    // 一位小数；用 toFixed 再回读，避免 0.3+0.1 浮点噪声落成整数 0。
    const rounded = Number(numeric.toFixed(1));
    return Number.isInteger(rounded) ? String(rounded) : rounded.toFixed(1);
}

/** 资源日历估点完整文案（含单位），如 1.5人天；用于 hover / aria。 */
export function formatScheduleEstimateDays(value?: number | string | null): string {
    const valueText = formatScheduleEstimateValue(value);
    return valueText ? `${valueText}人天` : '';
}

/**
 * 需求条上那枚胶囊的文案。
 *
 * 进行中的需求显示它当前停留的节点名（「UI 设计」「需求开发」，后端取模板节点的 status_text），
 * 终态则压过节点名——已完成/已终止的需求再显示停在哪个节点没有意义。
 * 口径与后端 CurrentVisibleNodeResolver 的 CASE 表达式一致。
 */
export function getScheduleDemandStatusText(demand: Pick<ScheduleDemand, 'status' | 'phase'>): string {
    const tone = getScheduleStatusTone(demand.status);
    const phase = demand.phase?.trim();
    if (tone !== 'completed' && phase) return phase;
    return getTaskStatusText(demand.status);
}

export function getScheduleBarStyle(span: ScheduleBarSpan, dateColumnWidth: number): CSSProperties {
    const originalLeft = span.startIndex * dateColumnWidth;
    const originalWidth = Math.max(span.spanDays * dateColumnWidth, 56);
    const minimumVisibleWidth = Math.min(dateColumnWidth, originalWidth);
    const maximumCompressedLeft = originalLeft + originalWidth - minimumVisibleWidth;
    const compressedLeft = `clamp(${originalLeft}px, var(--resource-calendar-scroll-left, 0px), ${maximumCompressedLeft}px)`;

    return {
        left: compressedLeft,
        width: `calc(${originalLeft + originalWidth}px - ${compressedLeft})`,
    };
}

export function getClippedScheduleSpan(
    startValue: string | undefined,
    endValue: string | undefined,
    rangeStart: Dayjs,
    rangeEnd: Dayjs,
): ScheduleBarSpan | null {
    if (!startValue || !endValue) return null;
    const start = dayjs(startValue).startOf('day');
    const end = dayjs(endValue).startOf('day');
    if (!start.isValid() || !end.isValid()) return null;
    const normalizedStart = start.isAfter(end) ? end : start;
    const normalizedEnd = end.isBefore(start) ? start : end;
    if (normalizedEnd.isBefore(rangeStart, 'day') || normalizedStart.isAfter(rangeEnd, 'day')) return null;
    const visibleStart = normalizedStart.isBefore(rangeStart, 'day') ? rangeStart : normalizedStart;
    const visibleEnd = normalizedEnd.isAfter(rangeEnd, 'day') ? rangeEnd : normalizedEnd;
    return {
        startIndex: Math.max(visibleStart.diff(rangeStart, 'day'), 0),
        spanDays: Math.max(visibleEnd.diff(visibleStart, 'day') + 1, 1),
    };
}

export function scheduleTasksOverlap(left: ScheduleBarSpan, right: ScheduleBarSpan) {
    return left.startIndex < right.startIndex + right.spanDays && right.startIndex < left.startIndex + left.spanDays;
}

export function packScheduleTaskRows(tasks: PositionedScheduleTask[]) {
    const rows: PositionedScheduleTask[][] = [];
    [...tasks]
        .sort((left, right) => left.startIndex - right.startIndex || left.spanDays - right.spanDays)
        .forEach((task) => {
            const availableRow = rows.find((row) => !row.some((rowTask) => scheduleTasksOverlap(rowTask, task)));
            if (availableRow) {
                availableRow.push(task);
            } else {
                rows.push([task]);
            }
        });
    return rows;
}

export function packScheduleDemandLanes(demands: PositionedScheduleDemand[]) {
    const lanes: PositionedScheduleDemandLane[] = [];
    [...demands]
        .sort((left, right) => left.startIndex - right.startIndex || left.spanDays - right.spanDays)
        .forEach((demand) => {
            const availableLane = lanes.find((lane) => !lane.demands.some((laneDemand) => scheduleTasksOverlap(laneDemand, demand)));
            if (availableLane) {
                availableLane.demands.push(demand);
                availableLane.height = Math.max(availableLane.height, demand.height);
            } else {
                lanes.push({ demands: [demand], height: demand.height });
            }
        });
    return lanes;
}

/**
 * 需求条的起止时间取「当前责任人在该需求下所有子任务」的最早开始与最晚结束，
 * 而不是需求自身的排期——看板是按人排的，需求整体区间会把这个人没参与的时间也画进来。
 * 一个任务日期都取不到时才退回需求自身排期，否则整条消失会被当成数据丢失。
 */
function getDemandScheduleDates(demand: ScheduleDemand): { start?: string; end?: string } {
    let start: Dayjs | null = null;
    let end: Dayjs | null = null;
    (demand.tasks ?? []).forEach((task) => {
        const taskStart = task.plannedStart ? dayjs(task.plannedStart).startOf('day') : null;
        const taskEnd = task.plannedEnd ? dayjs(task.plannedEnd).startOf('day') : null;
        if (taskStart?.isValid() && (!start || taskStart.isBefore(start))) start = taskStart;
        if (taskEnd?.isValid() && (!end || taskEnd.isAfter(end))) end = taskEnd;
    });
    // 任务只填了一头时用另一头补齐，画成单日条而不是整条丢掉
    const resolvedStart = start ?? end;
    const resolvedEnd = end ?? start;
    if (!resolvedStart || !resolvedEnd) return { start: demand.plannedStart, end: demand.plannedEnd };
    return {
        start: (resolvedStart as Dayjs).format('YYYY-MM-DD'),
        end: (resolvedEnd as Dayjs).format('YYYY-MM-DD'),
    };
}

export function getPositionedScheduleDemands(
    person: SchedulePerson,
    rangeStart: Dayjs,
    rangeEnd: Dayjs,
    collapsedDemandKeys: Set<string>,
): PositionedScheduleDemand[] {
    return (person.demands ?? []).reduce<PositionedScheduleDemand[]>((acc, demand) => {
        if (isTerminatedScheduleDemand(demand)) return acc;
        const demandDates = getDemandScheduleDates(demand);
        const demandSpan = getClippedScheduleSpan(demandDates.start, demandDates.end, rangeStart, rangeEnd);
        if (!demandSpan) return acc;
        const tasks = (demand.tasks ?? [])
            .map((task) => {
                const span = getClippedScheduleSpan(task.plannedStart, task.plannedEnd, rangeStart, rangeEnd);
                return span ? { ...task, ...span } : null;
            })
            .filter((task): task is PositionedScheduleTask => Boolean(task));
        const demandKey = getScheduleDemandKey(person.userId, demand.requirementId);
        const expanded = !collapsedDemandKeys.has(demandKey);
        const taskRows = expanded ? packScheduleTaskRows(tasks) : [];
        acc.push({
            demand,
            tasks,
            taskRows,
            startIndex: demandSpan.startIndex,
            spanDays: demandSpan.spanDays,
            height: BOARD_DEMAND_BAR_HEIGHT + (taskRows.length > 0 ? taskRows.length * BOARD_TASK_ROW_HEIGHT + 4 : 0),
        });
        return acc;
    }, []);
}

export function getPositionedScheduleMissions(
    person: SchedulePerson,
    rangeStart: Dayjs,
    rangeEnd: Dayjs,
): PositionedScheduleMission[] {
    return (person.missions ?? []).reduce<PositionedScheduleMission[]>((acc, mission) => {
        const span = getClippedScheduleSpan(mission.plannedStart, mission.plannedEnd, rangeStart, rangeEnd);
        if (span) acc.push({ ...mission, ...span });
        return acc;
    }, []);
}

export function canViewScheduleDemand(demand: { canView?: boolean }) {
    return demand.canView !== false;
}

/** 已终止/已完成需求不参与未排期统计，口径与后端 batchGetUnscheduledWorkItems 一致。 */
export function isExcludedUnscheduledRequirementStatus(status?: string) {
    const normalized = status?.trim().toLowerCase();
    return normalized === 'terminated' || normalized === 'done' || normalized === 'completed';
}

export function filterCountableUnscheduledDemands(demands: ScheduleUnscheduledDemand[]) {
    return demands.filter((demand) => !isExcludedUnscheduledRequirementStatus(demand.status));
}

export interface UnscheduledDemandTableRow {
    rowKey: string;
    requirementId: string;
    title: string;
    status?: string;
    phase?: string;
    statusText?: string;
    canView?: boolean;
}

/** 未排期需求数：后端已按需求聚合，每个需求只计一次；前端再过滤终态需求兜底。 */
export function countUnscheduledDemands(demands: ScheduleUnscheduledDemand[]) {
    return filterCountableUnscheduledDemands(demands).length;
}

/** 未排期弹窗按需求展开，每个需求只展示一行。 */
export function flattenUnscheduledDemandRows(demands: ScheduleUnscheduledDemand[]): UnscheduledDemandTableRow[] {
    return filterCountableUnscheduledDemands(demands).map((demand) => ({
        rowKey: demand.requirementId,
        requirementId: demand.requirementId,
        title: demand.title,
        status: demand.status,
        phase: demand.phase,
        statusText: demand.statusText,
        canView: demand.canView,
    }));
}

export function getScheduleStatusTone(status?: string) {
    const normalizedStatus = status?.toLowerCase();
    if (['completed', 'done', 'skipped', 'terminated'].includes(normalizedStatus ?? '')) return 'completed';
    if (normalizedStatus === 'pending') return 'pending';
    return 'in_progress';
}

export function getScheduleDemandHoverStyle(hoverState: ScheduleDemandHoverState): CSSProperties {
    if (typeof window === 'undefined') {
        return { left: hoverState.x + 12, top: hoverState.y + 12 };
    }
    const left = Math.min(hoverState.x + 12, window.innerWidth - 292);
    const top = Math.min(hoverState.y + 12, window.innerHeight - 172);
    return {
        left: Math.max(12, left),
        top: Math.max(12, top),
    };
}

export function createScheduleDemandHoverState(
    event: MouseEvent<HTMLElement>,
    demand: ScheduleDemand,
    person: SchedulePerson,
    personRole: string,
    taskCount: number,
): ScheduleDemandHoverState {
    return {
        demand,
        personName: person.username,
        personRole,
        avatarUrl: person.avatarUrl,
        taskCount,
        x: event.clientX,
        y: event.clientY,
    };
}

export function shouldHideScheduleDemandHover(event: MouseEvent<HTMLElement>, hoverState: ScheduleDemandHoverState | null) {
    if (!hoverState) return false;
    return Math.hypot(event.clientX - hoverState.x, event.clientY - hoverState.y) > 50;
}

export function clearScheduleDemandHoverTimer(timerRef: { current: number | null }) {
    if (!timerRef.current) return;
    window.clearTimeout(timerRef.current);
    timerRef.current = null;
}

export function getNormalizedBugStatus(status?: string) {
    return status?.toLowerCase() === 'resloved' ? 'resolved' : status?.toLowerCase() ?? '';
}

export function getBugStatusLabel(status?: string) {
    if (!status) return '未处理';
    const normalizedStatus = getNormalizedBugStatus(status);
    return BUG_STATUS_LABEL[normalizedStatus as BugStatus] ?? status;
}

export function getBugStatusTone(status?: string) {
    const normalizedStatus = getNormalizedBugStatus(status);
    if (normalizedStatus === 'new' || normalizedStatus === 'reopened' || normalizedStatus === 'suspended') return 'warning';
    if (normalizedStatus === 'resolved' || normalizedStatus === 'closed' || normalizedStatus === 'rejected') return 'muted';
    return 'success';
}

export function getBugDrawerStatusLabel(status?: string) {
    return getNormalizedBugStatus(status) === 'handling' ? '进行中' : getBugStatusLabel(status);
}

export function sortScheduleBugs(bugs: ScheduleBug[]) {
    const statusOrder: Record<string, number> = {
        new: 0,
        handling: 1,
        resolved: 2,
    };
    return [...bugs].sort((left, right) => {
        const leftOrder = statusOrder[getNormalizedBugStatus(left.status)] ?? 1;
        const rightOrder = statusOrder[getNormalizedBugStatus(right.status)] ?? 1;
        return leftOrder - rightOrder || left.title.localeCompare(right.title, 'zh-CN');
    });
}

export function scheduleUserToOption(user: ScheduleViewPerson): PeopleGroupOption {
    const label = user.username || user.name || user.id;
    return {
        value: encodeUserValue(user.id),
        label,
        kind: 'user',
        avatarUrl: user.avatarUrl,
        description: [user.department, user.userKey].filter(Boolean).join(' · ') || undefined,
    };
}

export function scheduleGroupToOption(group: ScheduleViewGroup): PeopleGroupOption {
    return {
        value: encodeGroupValue(group.id),
        label: group.name,
        kind: 'group',
        description: group.memberCount !== undefined ? `${group.memberCount} 人` : undefined,
    };
}

export function getScheduleViewInitialOptions(view: ScheduleView): PeopleGroupOption[] {
    return [
        ...(view.writeUsers ?? []).map(scheduleUserToOption),
        ...(view.readUsers ?? []).map(scheduleUserToOption),
        ...(view.filterData?.scopePerson ?? []).map(scheduleUserToOption),
        ...(view.writeGroups ?? []).map(scheduleGroupToOption),
        ...(view.readGroups ?? []).map(scheduleGroupToOption),
        ...(view.filterData?.scopeGroup ?? []).map(scheduleGroupToOption),
    ];
}

export function getScheduleViewMemberValues(users?: ScheduleViewPerson[], groups?: ScheduleViewGroup[]) {
    return [
        ...(users ?? []).map((user) => encodeUserValue(user.id)),
        ...(groups ?? []).map((group) => encodeGroupValue(group.id)),
    ];
}

export function buildFormStateFromScheduleView(view: ScheduleView): CreateViewFormState {
    return {
        name: view.name,
        collaboratorIds: getScheduleViewMemberValues(view.writeUsers, view.writeGroups),
        visibility: view.visibility === 'custom' ? 'members' : 'space',
        visibleMemberIds: getScheduleViewMemberValues(view.readUsers, view.readGroups),
        peopleRangeIds: getScheduleViewPeopleValues(view),
        dateRange: getScheduleViewDateRange(view),
    };
}

export function userToOption(user: LifecycleUser): PeopleGroupOption {
    const id = user.id || user.userId || '';
    return {
        value: encodeUserValue(id),
        label: user.username,
        kind: 'user',
        avatarUrl: user.avatarUrl,
        description: [user.department, user.userKey].filter(Boolean).join(' · ') || undefined,
    };
}

export function groupToOption(group: UserGroup): PeopleGroupOption {
    return {
        value: encodeGroupValue(group.id),
        label: group.name,
        kind: 'group',
        description: group.memberCount !== undefined ? `${group.memberCount} 人` : group.description,
    };
}
