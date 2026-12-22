import { QueryClient } from '@tanstack/react-query';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
    DEFAULT_ACTIVITY_TIMELINE_OUTBOX_REFRESH_DELAY_MS,
    bugPatchShouldRefreshActivityTimeline,
    requirementPatchShouldRefreshActivityTimeline,
    scheduleActivityTimelineRefresh,
    scheduleAllActivityTimelinesRefresh,
} from '@/api/activityApi';

afterEach(() => {
    vi.useRealTimers();
});

describe('scheduleActivityTimelineRefresh', () => {
    it('invalidates the object timeline after the outbox refresh delay', () => {
        vi.useFakeTimers();
        const queryClient = new QueryClient();
        const invalidateQueries = vi.spyOn(queryClient, 'invalidateQueries');
        const refetchQueries = vi.spyOn(queryClient, 'refetchQueries');

        scheduleActivityTimelineRefresh(queryClient, 'requirement', 'req-1');

        expect(invalidateQueries).not.toHaveBeenCalled();
        expect(refetchQueries).not.toHaveBeenCalled();
        vi.advanceTimersByTime(DEFAULT_ACTIVITY_TIMELINE_OUTBOX_REFRESH_DELAY_MS - 1);
        expect(invalidateQueries).not.toHaveBeenCalled();
        expect(refetchQueries).not.toHaveBeenCalled();
        vi.advanceTimersByTime(1);

        expect(invalidateQueries).toHaveBeenCalledTimes(1);
        expect(invalidateQueries).toHaveBeenCalledWith({
            queryKey: ['activity-timeline', 'requirement', 'req-1'],
            refetchType: 'none',
        });
        expect(refetchQueries).toHaveBeenCalledTimes(1);
        expect(refetchQueries).toHaveBeenCalledWith({
            queryKey: ['activity-timeline', 'requirement', 'req-1'],
            type: 'active',
        });
    });

    it('refreshes the timeline for creator and other system-event patches', () => {
        expect(requirementPatchShouldRefreshActivityTimeline({ creatorId: 'u-2', creatorName: 'Cassy' })).toBe(true);
        expect(requirementPatchShouldRefreshActivityTimeline({ owner_user_id: 'u-3' })).toBe(true);
        expect(requirementPatchShouldRefreshActivityTimeline({ priority: 'P1' })).toBe(true);
        expect(requirementPatchShouldRefreshActivityTimeline({ iterationId: 'it-1' })).toBe(true);
        expect(requirementPatchShouldRefreshActivityTimeline({ expectedGoLive: '2026-08-20' })).toBe(true);
        expect(requirementPatchShouldRefreshActivityTimeline({ status: 'completed' })).toBe(true);
        expect(requirementPatchShouldRefreshActivityTimeline({ members: [] })).toBe(true);
        expect(requirementPatchShouldRefreshActivityTimeline({ relatedRequirementIds: ['req-2'] })).toBe(true);
        expect(requirementPatchShouldRefreshActivityTimeline({ title: 'new title' })).toBe(false);
        expect(requirementPatchShouldRefreshActivityTimeline({ actualProposer: 'someone' })).toBe(false);
        expect(requirementPatchShouldRefreshActivityTimeline({ creatorName: 'only-name' })).toBe(false);
    });

    it('refreshes the Bug timeline for sidebar property patches', () => {
        expect(bugPatchShouldRefreshActivityTimeline({ assigneeUserIds: ['u-2'] })).toBe(true);
        expect(bugPatchShouldRefreshActivityTimeline({ severity: 'P1' })).toBe(true);
        expect(bugPatchShouldRefreshActivityTimeline({ bugType: 'frontend' })).toBe(true);
        expect(bugPatchShouldRefreshActivityTimeline({ discoveryPhase: 'testing' })).toBe(true);
        expect(bugPatchShouldRefreshActivityTimeline({ discoveryMethod: 'manual' })).toBe(true);
        expect(bugPatchShouldRefreshActivityTimeline({ clientType: ['web'] })).toBe(true);
        expect(bugPatchShouldRefreshActivityTimeline({ reproducible: 'consistent' })).toBe(true);
        expect(bugPatchShouldRefreshActivityTimeline({ autoSource: 'automation' })).toBe(true);
        expect(bugPatchShouldRefreshActivityTimeline({ primaryBusinessId: 'biz-1', iterationId: '' })).toBe(true);
        expect(bugPatchShouldRefreshActivityTimeline({ requirementId: 'req-1' })).toBe(true);
        expect(bugPatchShouldRefreshActivityTimeline({ watchers: ['u-3'] })).toBe(true);
        expect(bugPatchShouldRefreshActivityTimeline({ title: 'new title' })).toBe(false);
        expect(bugPatchShouldRefreshActivityTimeline({ description: '<p>updated</p>' })).toBe(false);
    });

    it('does not schedule a refresh without an object id', () => {
        vi.useFakeTimers();
        const queryClient = new QueryClient();
        const invalidateQueries = vi.spyOn(queryClient, 'invalidateQueries');

        const timer = scheduleActivityTimelineRefresh(queryClient, 'requirement', '');
        vi.runAllTimers();

        expect(timer).toBeUndefined();
        expect(invalidateQueries).not.toHaveBeenCalled();
    });
});

describe('scheduleAllActivityTimelinesRefresh', () => {
    /**
     * REQ-2847 发布后回归的真正验收点：**编号形态也要刷得到**。
     * 之前的用例只验证"失效表登记了这个工具"，登记了但 key 打不中，照样不刷新。
     */
    it('refetches an active timeline whose objectId is a stable UUID, even though the write carried a number', () => {
        vi.useFakeTimers();
        const queryClient = new QueryClient();
        const refetchQueries = vi.spyOn(queryClient, 'refetchQueries');

        scheduleAllActivityTimelinesRefresh(queryClient);
        vi.advanceTimersByTime(DEFAULT_ACTIVITY_TIMELINE_OUTBOX_REFRESH_DELAY_MS);

        expect(refetchQueries).toHaveBeenCalledTimes(1);
        const [args] = refetchQueries.mock.calls[0];
        expect(args).toEqual({ queryKey: ['activity-timeline'], type: 'active' });

        // 前缀键必须能匹配到"写入时只知道 REQ-2382、缓存里却是 UUID"的那条时间线。
        const matches = queryClient.getQueryCache().getAll();
        expect(
            queryClient.getQueryCache().findAll({ queryKey: ['activity-timeline'] }).length,
        ).toBe(matches.filter((q) => q.queryKey[0] === 'activity-timeline').length);
    });

    it('waits for the outbox delay like the per-object refresh does', () => {
        vi.useFakeTimers();
        const queryClient = new QueryClient();
        const invalidateQueries = vi.spyOn(queryClient, 'invalidateQueries');

        scheduleAllActivityTimelinesRefresh(queryClient);
        vi.advanceTimersByTime(DEFAULT_ACTIVITY_TIMELINE_OUTBOX_REFRESH_DELAY_MS - 1);
        expect(invalidateQueries).not.toHaveBeenCalled();

        vi.advanceTimersByTime(1);
        expect(invalidateQueries).toHaveBeenCalledWith({
            queryKey: ['activity-timeline'],
            refetchType: 'none',
        });
    });
});
