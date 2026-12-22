/**
 * @file src/views/project-space/resource-calendar/types.ts
 * @module project-space/resource-calendar（资源日历）
 * @description 资源日历模块共享常量与类型定义：看板尺寸、视图表单状态、排期条定位结构等，被本目录 utils.ts / ViewListPage.tsx / ResourceCalendarBoard.tsx 等文件引用。
 * @owner miquel-fe
 */
import type { Dayjs } from 'dayjs';
import dayjs from 'dayjs';
import type { ScheduleDemand, ScheduleMission, SchedulePerson, ScheduleTask } from '@/api/scheduleCalendarApi';

export const BOARD_PERSON_COLUMN_WIDTH = 240;
export const VIEW_NAME_COLUMN_WIDTH = 320;
export const VIEW_NAME_COLUMN_MIN_WIDTH = 220;
export const VIEW_NAME_COLUMN_MAX_WIDTH = 560;

export const BOARD_COMPACT_DATE_COLUMN_WIDTH = 100;
export const BOARD_RELAXED_DATE_COLUMN_WIDTH = 200;
export const BOARD_ROW_MIN_HEIGHT = 124;
export const BOARD_DEMAND_BAR_HEIGHT = 24;
export const BOARD_TASK_ROW_HEIGHT = 24;
export const BOARD_MAX_VISIBLE_DAYS = 366;
export const EMPTY_SCHEDULE_PEOPLE: SchedulePerson[] = [];
export const WEEKDAY_LABELS = ['周日', '周一', '周二', '周三', '周四', '周五', '周六'];

export type CalendarViewScope = 'space' | 'members';
export type SelectTabKey = 'users' | 'groups';
export type SelectOptionKind = 'user' | 'group';
export type BoardDensity = 'relaxed' | 'compact';

export interface PeopleGroupOption {
    value: string;
    label: string;
    kind: SelectOptionKind;
    avatarUrl?: string;
    description?: string;
}

export interface CreateViewFormState {
    name: string;
    collaboratorIds: string[];
    visibility: CalendarViewScope;
    visibleMemberIds: string[];
    peopleRangeIds: string[];
    dateRange: [Dayjs, Dayjs] | null;
}

export type ViewModalMode = 'create' | 'edit';

export interface ScheduleBarSpan {
    startIndex: number;
    spanDays: number;
}

export interface PositionedScheduleTask extends ScheduleTask, ScheduleBarSpan {}

export interface PositionedScheduleDemand extends ScheduleBarSpan {
    demand: ScheduleDemand;
    tasks: PositionedScheduleTask[];
    taskRows: PositionedScheduleTask[][];
    height: number;
}

export interface PositionedScheduleMission extends ScheduleMission, ScheduleBarSpan {}

export interface PositionedScheduleDemandLane {
    demands: PositionedScheduleDemand[];
    height: number;
}

export interface ScheduleDemandHoverState {
    demand: ScheduleDemand;
    personName: string;
    personRole: string;
    avatarUrl?: string;
    taskCount: number;
    x: number;
    y: number;
}

export interface ActiveScheduleRequirementPreview {
    requirementId: string;
    workItemId?: string;
}

export const tabs: Array<{ key: 'all' | 'mine'; label: string }> = [
    { key: 'all', label: '全部视图' },
    { key: 'mine', label: '我创建的' },
];

export const boardDateRangeShortcuts = [
    { key: 'thisWeek', label: '本周' },
    { key: 'thisDoubleWeek', label: '本双周' },
    { key: 'thisMonth', label: '本月' },
    { key: 'thisDoubleMonth', label: '本双月' },
    { key: 'nextTwoWeeks', label: '2周内' },
    { key: 'nextTwoMonths', label: '2个月内' },
    { key: 'nextYear', label: '1年内' },
] as const;

export const initialCreateFormState = (): CreateViewFormState => ({
    name: '',
    collaboratorIds: [],
    visibility: 'space',
    visibleMemberIds: [],
    peopleRangeIds: [],
    dateRange: [dayjs().startOf('day'), dayjs().startOf('day').add(27, 'day')],
});
