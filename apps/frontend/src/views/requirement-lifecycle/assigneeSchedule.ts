import dayjs, { type Dayjs } from 'dayjs';

export interface AssigneeOccupiedRange {
    plannedStartAt: string;
    plannedEndAt: string;
    workItemId?: string;
    taskTitle?: string;
    requirementId?: string;
    requirementName?: string;
    canView?: boolean;
}

export interface FetchAssigneeScheduleInput {
    assigneeUserId: string;
    anchorDate?: string;
}

export interface UserScheduleBusyTask {
    workItemId: string;
    title: string;
    requirementId?: string;
    requirementName?: string;
    plannedStart: string;
    plannedEnd: string;
    canView?: boolean;
}

export interface UserScheduleBusyDatesResponse {
    busyDays?: string[];
    tasks?: UserScheduleBusyTask[];
}

export interface AssigneeOccupiedRequirement {
    requirementId: string;
    requirementName: string;
    canView: boolean;
}

export const hiddenScheduleRequirementLabel = '*';

export function occupiedRequirementLabel(requirement: Pick<AssigneeOccupiedRequirement, 'requirementName' | 'canView'>): string {
    return requirement.canView ? requirement.requirementName : hiddenScheduleRequirementLabel;
}

const MAX_EXPANDED_DAYS = 366;

export function expandOccupiedRangesToDateSet(ranges: AssigneeOccupiedRange[]): Set<string> {
    const occupiedDates = new Set<string>();
    for (const range of ranges) {
        let cursor = dayjs(range.plannedStartAt).startOf('day');
        const end = dayjs(range.plannedEndAt).startOf('day');
        if (!cursor.isValid() || !end.isValid() || end.isBefore(cursor, 'day')) continue;

        let expandedDays = 0;
        while (!cursor.isAfter(end, 'day') && expandedDays < MAX_EXPANDED_DAYS) {
            occupiedDates.add(cursor.format('YYYY-MM-DD'));
            cursor = cursor.add(1, 'day');
            expandedDays += 1;
        }
    }
    return occupiedDates;
}

export function getAssigneeScheduleQueryRange(anchorDate?: string): {
    startDate: string;
    endDate: string;
} {
    const parsedAnchor = anchorDate ? dayjs(anchorDate) : dayjs();
    const anchor = parsedAnchor.isValid() ? parsedAnchor : dayjs();
    return {
        startDate: anchor.startOf('month').format('YYYY-MM-DD'),
        endDate: anchor.add(1, 'month').endOf('month').format('YYYY-MM-DD'),
    };
}

/** 双月 RangePicker 的开始/结束字段共享同一个左侧面板锚点。 */
export function buildAssigneeSchedulePickerValue(anchorDate?: string): [Dayjs, Dayjs] {
    const parsedAnchor = anchorDate ? dayjs(anchorDate) : dayjs();
    const start = (parsedAnchor.isValid() ? parsedAnchor : dayjs()).startOf('month');
    return [start, start];
}

/** 从 RangePicker 面板回调中取出本次真正发生导航的字段月份。 */
export function resolveAssigneeScheduleAnchorDate(
    pickerValues?: [Dayjs | null | undefined, Dayjs | null | undefined],
    changedRange: 'start' | 'end' = 'start',
): string | undefined {
    const changedPanel = pickerValues?.[changedRange === 'end' ? 1 : 0];
    if (!changedPanel?.isValid()) return undefined;
    return changedPanel.startOf('month').format('YYYY-MM-DD');
}

export function normalizeAssigneeScheduleResponse(
    response: UserScheduleBusyDatesResponse,
): AssigneeOccupiedRange[] {
    const taskRanges = (Array.isArray(response.tasks) ? response.tasks : [])
        .filter((task) => (
            dayjs(task.plannedStart, 'YYYY-MM-DD', true).isValid()
            && dayjs(task.plannedEnd, 'YYYY-MM-DD', true).isValid()
        ))
        .map((task) => ({
            plannedStartAt: task.plannedStart,
            plannedEndAt: task.plannedEnd,
            workItemId: task.workItemId,
            taskTitle: task.title,
            requirementId: task.requirementId,
            requirementName: task.requirementName,
            canView: task.canView === true,
        }));
    const taskOccupiedDates = expandOccupiedRangesToDateSet(taskRanges);
    const busyDays = Array.isArray(response.busyDays)
        ? response.busyDays.filter((date) => dayjs(date, 'YYYY-MM-DD', true).isValid())
        : [];
    const uncoveredBusyDays = [...new Set(busyDays)]
        .filter((date) => !taskOccupiedDates.has(date))
        .map((date) => ({
            plannedStartAt: date,
            plannedEndAt: date,
        }));

    return [...taskRanges, ...uncoveredBusyDays];
}

export function mapOccupiedRequirementsByDate(
    ranges: AssigneeOccupiedRange[],
): Map<string, AssigneeOccupiedRequirement[]> {
    const requirementsByDate = new Map<string, Map<string, AssigneeOccupiedRequirement>>();

    for (const range of ranges) {
        const requirementId = range.requirementId?.trim() ?? '';
        const requirementName = range.requirementName?.trim() ?? '';
        if (!requirementId || !requirementName) continue;

        for (const date of expandOccupiedRangesToDateSet([range])) {
            const requirements = requirementsByDate.get(date) ?? new Map();
            const current = requirements.get(requirementId);
            const canView = current?.canView === true || range.canView === true;
            let nextName = hiddenScheduleRequirementLabel;
            if (canView) {
                if (range.canView === true) nextName = requirementName;
                else if (current?.canView === true) nextName = current.requirementName;
            }
            requirements.set(requirementId, {
                requirementId,
                requirementName: nextName,
                canView,
            });
            requirementsByDate.set(date, requirements);
        }
    }

    return new Map(
        [...requirementsByDate].map(([date, requirements]) => [date, [...requirements.values()]]),
    );
}
