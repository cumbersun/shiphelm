import { getApiErrorCode, request } from '@/utils/request';
import {
    getAssigneeScheduleQueryRange,
    normalizeAssigneeScheduleResponse,
    type AssigneeOccupiedRange,
    type FetchAssigneeScheduleInput,
    type UserScheduleBusyDatesResponse,
} from '@/views/requirement-lifecycle/assigneeSchedule';

export async function fetchAssigneeSchedule(
    input: FetchAssigneeScheduleInput,
): Promise<AssigneeOccupiedRange[]> {
    const assigneeUserId = input.assigneeUserId.trim();
    if (!assigneeUserId) return [];

    const { startDate, endDate } = getAssigneeScheduleQueryRange(input.anchorDate);
    const searchParams = new URLSearchParams({ startDate, endDate });
    const { data } = await request.get<UserScheduleBusyDatesResponse>(
        `/api/users/${encodeURIComponent(assigneeUserId)}/schedule-busy-dates?${searchParams.toString()}`,
        { skipErrorToast: true },
    );
    return normalizeAssigneeScheduleResponse(data);
}

export function getAssigneeScheduleErrorMessage(error: unknown): string {
    if (getApiErrorCode(error) === '403') return '无权查看该成员的排期。';
    return '人员排期加载失败，请重新打开重试';
}
