/**
 * @file src/views/project-space/resource-calendar/utils.test.ts
 * @module project-space/resource-calendar（资源日历）
 * @description 资源日历纯工具函数单测，覆盖编码/时间格式化/排期区间裁剪/lane 打包/状态文案等核心边界。
 * @owner miquel-fe
 */
import assert from 'node:assert/strict';
import test from 'node:test';
import dayjs from 'dayjs';
import type { ScheduleBug, SchedulePerson } from '@/api/scheduleCalendarApi';
import {
    canViewScheduleDemand,
    encodeGroupValue,
    encodeUserValue,
    formatBoardDate,
    countUnscheduledDemands,
    flattenUnscheduledDemandRows,
    formatScheduleEstimateDays,
    formatScheduleEstimateValue,
    formatScheduleViewTime,
    getAvatarText,
    getBoardShortcutDateRange,
    getBugStatusTone,
    getClippedScheduleSpan,
    getNormalizedBugStatus,
    getPositionedScheduleDemands,
    getPositionedScheduleMissions,
    getScheduleDemandKey,
    getSchedulePersonRole,
    getScheduleDemandStatusText,
    getScheduleStatusTone,
    getTaskStatusText,
    isTerminatedScheduleDemand,
    isBoardToday,
    isBoardWeekend,
    normalizeScheduleFilterSnapshot,
    packScheduleDemandLanes,
    packScheduleTaskRows,
    scheduleTasksOverlap,
    sortScheduleBugs,
} from './utils';

test('encodes user and group filter values', () => {
    assert.equal(encodeUserValue('u-1'), 'user:u-1');
    assert.equal(encodeGroupValue('g-1'), 'group:g-1');
});

test('formats schedule estimate value and days label', () => {
    assert.equal(formatScheduleEstimateValue(1.5), '1.5');
    assert.equal(formatScheduleEstimateValue(0.4), '0.4');
    assert.equal(formatScheduleEstimateValue(0.3 + 0.1), '0.4');
    assert.equal(formatScheduleEstimateValue(2), '2');
    assert.equal(formatScheduleEstimateValue(0), '0');
    assert.equal(formatScheduleEstimateValue(null), '');
    assert.equal(formatScheduleEstimateValue(undefined), '');
    assert.equal(formatScheduleEstimateDays(0), '0人天');
    assert.equal(formatScheduleEstimateDays(0.4), '0.4人天');
    assert.equal(formatScheduleEstimateDays(1.5), '1.5人天');
    assert.equal(formatScheduleEstimateDays(2), '2人天');
    assert.equal(formatScheduleEstimateDays(null), '');
    assert.equal(formatScheduleEstimateDays(undefined), '');
});

test('derives avatar fallback text from label', () => {
    assert.equal(getAvatarText('Alice'), 'A');
    assert.equal(getAvatarText('  b  '), 'B');
    assert.equal(getAvatarText('   '), '?');
    assert.equal(getAvatarText(''), '?');
});

test('formats schedule view created time', () => {
    assert.equal(formatScheduleViewTime(undefined), '-');
    assert.equal(formatScheduleViewTime(''), '-');
    const seconds = 1_700_000_000;
    assert.equal(formatScheduleViewTime(seconds), dayjs(seconds * 1000).format('YYYY/MM/DD HH:mm'));
    const millis = 1_700_000_000_000;
    assert.equal(formatScheduleViewTime(millis), dayjs(millis).format('YYYY/MM/DD HH:mm'));
    assert.equal(formatScheduleViewTime('2024-01-02T03:04:05'), '2024/01/02 03:04');
    assert.equal(formatScheduleViewTime('not-a-date'), 'not-a-date');
});

test('normalizes schedule filter snapshots deterministically', () => {
    const snapshot = normalizeScheduleFilterSnapshot(['user:z', 'group:a', 'user:a'], [dayjs('2024-01-01'), dayjs('2024-01-31')]);
    assert.deepEqual(snapshot.scopePersonIds, ['a', 'z']);
    assert.deepEqual(snapshot.scopeGroupIds, ['a']);
    assert.equal(snapshot.timeRangeStart, '2024-01-01');
    assert.equal(snapshot.timeRangeEnd, '2024-01-31');
});

test('resolves person role from department leaf segment', () => {
    assert.equal(getSchedulePersonRole({ userId: 'u', username: 'u', department: '研发中心/后端/支付组' }), '支付组');
    assert.equal(getSchedulePersonRole({ userId: 'u', username: 'u', department: ' 研发中心 ' }), '研发中心');
    assert.equal(getSchedulePersonRole({ userId: 'u', username: 'u' }), '成员');
});

test('detects weekends and today', () => {
    assert.equal(isBoardWeekend(dayjs('2024-06-08')), true);
    assert.equal(isBoardWeekend(dayjs('2024-06-10')), false);
    assert.equal(isBoardToday(dayjs()), true);
    assert.equal(isBoardToday(dayjs().add(1, 'day')), false);
});

test('builds board shortcut date ranges', () => {
    const [weekStart, weekEnd] = getBoardShortcutDateRange('thisWeek');
    assert.equal(weekEnd.diff(weekStart, 'day'), 6);
    assert.equal(weekStart.day(), 1);
    const [nextYearStart, nextYearEnd] = getBoardShortcutDateRange('nextYear');
    assert.ok(nextYearEnd.diff(nextYearStart, 'day') >= 364);
});

test('clips schedule spans to the visible range', () => {
    const rangeStart = dayjs('2024-06-03');
    const rangeEnd = dayjs('2024-06-09');
    assert.equal(getClippedScheduleSpan('2024-05-01', '2024-05-31', rangeStart, rangeEnd), null);
    assert.equal(getClippedScheduleSpan('2024-06-10', '2024-06-20', rangeStart, rangeEnd), null);
    assert.deepEqual(
        getClippedScheduleSpan('2024-06-05', '2024-06-07', rangeStart, rangeEnd),
        { startIndex: 2, spanDays: 3 },
    );
    assert.deepEqual(
        getClippedScheduleSpan('2024-06-01', '2024-06-20', rangeStart, rangeEnd),
        { startIndex: 0, spanDays: 7 },
    );
    assert.deepEqual(
        getClippedScheduleSpan('2024-06-07', '2024-06-05', rangeStart, rangeEnd),
        { startIndex: 2, spanDays: 3 },
    );
});

test('packs overlapping tasks into rows', () => {
    const span = (startIndex: number, spanDays: number) => ({ startIndex, spanDays, workItemId: '', title: '' });
    const rows = packScheduleTaskRows([span(0, 3), span(2, 2), span(5, 2)]);
    assert.equal(rows.length, 2);
    assert.equal(rows[0].length, 2);
    assert.equal(rows[1].length, 1);
});

test('packs overlapping demands into lanes and merges heights', () => {
    const lane = (startIndex: number, spanDays: number, height: number) => ({
        startIndex,
        spanDays,
        height,
        demand: { requirementId: '', title: '' },
        tasks: [],
        taskRows: [],
    });
    // 相邻不重叠的需求并入同一 lane，高度取最大值
    const merged = packScheduleDemandLanes([lane(0, 2, 40), lane(2, 2, 30), lane(5, 2, 50)]);
    assert.equal(merged.length, 1);
    assert.equal(merged[0].height, 50);
    // 时间上重叠的需求必须拆到不同 lane
    const split = packScheduleDemandLanes([lane(0, 3, 40), lane(2, 2, 30)]);
    assert.equal(split.length, 2);
    assert.equal(split[0].height, 40);
    assert.equal(split[1].height, 30);
});

test('detects schedule bar overlaps', () => {
    assert.equal(scheduleTasksOverlap({ startIndex: 0, spanDays: 3 }, { startIndex: 2, spanDays: 2 }), true);
    assert.equal(scheduleTasksOverlap({ startIndex: 0, spanDays: 2 }, { startIndex: 2, spanDays: 2 }), false);
});

test('derives demand keys from person and demand ids', () => {
    assert.equal(getScheduleDemandKey('p-1', 'd-2'), 'p-1:d-2');
});

test('maps task status text and tone', () => {
    assert.equal(getTaskStatusText('completed'), '已完成');
    assert.equal(getTaskStatusText('in_progress'), '进行中');
    assert.equal(getTaskStatusText(undefined), '未开始');
    assert.equal(getTaskStatusText('unknown'), 'unknown');
    assert.equal(getScheduleStatusTone('done'), 'completed');
    assert.equal(getScheduleStatusTone('pending'), 'pending');
    assert.equal(getScheduleStatusTone('active'), 'in_progress');
    assert.equal(getScheduleStatusTone(undefined), 'in_progress');
});

test('honors demand view permission', () => {
    assert.equal(canViewScheduleDemand({}), true);
    assert.equal(canViewScheduleDemand({ canView: false }), false);
});

test('recognizes terminated demands and excludes them from the calendar', () => {
    assert.equal(isTerminatedScheduleDemand({ status: 'TERMINATED' }), true);
    assert.equal(isTerminatedScheduleDemand({ status: 'in_progress' }), false);

    const person: SchedulePerson = {
        userId: 'p-1',
        username: '张三',
        demands: [
            {
                requirementId: 'terminated',
                title: '已终止需求',
                status: 'terminated',
                plannedStart: '2024-06-05',
                plannedEnd: '2024-06-06',
            },
            {
                requirementId: 'active',
                title: '进行中需求',
                status: 'in_progress',
                plannedStart: '2024-06-05',
                plannedEnd: '2024-06-06',
            },
        ],
    };
    const positioned = getPositionedScheduleDemands(person, dayjs('2024-06-03'), dayjs('2024-06-09'), new Set());
    assert.deepEqual(positioned.map(({ demand }) => demand.requirementId), ['active']);
});

test('flattenUnscheduledDemandRows creates one row per demand', () => {
    const rows = flattenUnscheduledDemandRows([
        {
            requirementId: 'req-1',
            title: '需求 A',
            tasks: [
                { workItemId: 'wi-1', title: '任务 1', node: 'UI 设计' },
                { workItemId: 'wi-2', title: '任务 2', node: '开发' },
            ],
        },
    ]);
    assert.equal(rows.length, 1);
});

test('counts demands with at least one task without plannedEnd', () => {
    const count = countUnscheduledDemands([
        {
            requirementId: 'req-1',
            title: '需求 A',
            tasks: [
                { workItemId: 'wi-1', title: '未排期' },
                { workItemId: 'wi-2', title: '已完成', plannedEnd: '2026-09-10' },
            ],
        },
    ]);
    assert.equal(count, 1);
});

test('excludes completed and terminated requirements from unscheduled stats', () => {
    const demands = [
        { requirementId: 'req-active', title: '进行中', status: 'ACTIVE', tasks: [{ workItemId: 'wi-1', title: '未排期' }] },
        { requirementId: 'req-done', title: '已完成', status: 'DONE', tasks: [{ workItemId: 'wi-2', title: '未排期' }] },
        { requirementId: 'req-terminated', title: '已终止', status: 'TERMINATED', tasks: [{ workItemId: 'wi-3', title: '未排期' }] },
        { requirementId: 'req-completed', title: '已完成', status: 'completed', tasks: [{ workItemId: 'wi-4', title: '未排期' }] },
    ];
    assert.equal(countUnscheduledDemands(demands), 1);
    assert.equal(flattenUnscheduledDemandRows(demands).length, 1);
    assert.equal(flattenUnscheduledDemandRows(demands)[0]?.requirementId, 'req-active');
});

test('flattens unscheduled demands into demand rows for modal table', () => {
    const rows = flattenUnscheduledDemandRows([
        {
            requirementId: 'req-1',
            title: '需求 A',
            tasks: [
                { workItemId: 'wi-1', title: '任务 1' },
                { workItemId: 'wi-2', title: '任务 2' },
            ],
        },
        {
            requirementId: 'req-2',
            title: '需求 B',
            tasks: [{ workItemId: 'wi-3', title: '任务 3' }],
        },
    ]);
    assert.equal(rows.length, 2);
    assert.equal(rows[0].rowKey, 'req-1');
    assert.equal(rows[1].title, '需求 B');
});

test('normalizes bug status typo and tones', () => {
    assert.equal(getNormalizedBugStatus('resloved'), 'resolved');
    assert.equal(getNormalizedBugStatus('NEW'), 'new');
    assert.equal(getNormalizedBugStatus(undefined), '');
    assert.equal(getBugStatusTone('new'), 'warning');
    assert.equal(getBugStatusTone('resolved'), 'muted');
    assert.equal(getBugStatusTone('handling'), 'success');
});

test('sorts bugs by status order then zh title', () => {
    const bug = (bugId: string, status: string, title: string): ScheduleBug => ({ bugId, status, title });
    const sorted = sortScheduleBugs([
        bug('1', 'handling', '乙'),
        bug('2', 'resolved', '甲'),
        bug('3', 'new', '丙'),
    ]);
    assert.deepEqual(sorted.map((item) => item.bugId), ['3', '1', '2']);
});

test('formats board date with fallback', () => {
    assert.equal(formatBoardDate(undefined), '-');
    assert.equal(formatBoardDate('2024-06-05'), '2024/06/05');
    assert.equal(formatBoardDate('bad'), 'bad');
});

test('builds positioned demands only from in-range tasks', () => {
    const person: SchedulePerson = {
        userId: 'p-1',
        username: '张三',
        demands: [
            {
                requirementId: 'r-1',
                title: '排期内需求',
                plannedStart: '2024-06-04',
                plannedEnd: '2024-06-06',
                tasks: [
                    { workItemId: 't-1', title: '任务1', plannedStart: '2024-06-05', plannedEnd: '2024-06-05' },
                ],
            },
        ],
    };
    const positioned = getPositionedScheduleDemands(person, dayjs('2024-06-03'), dayjs('2024-06-09'), new Set());
    assert.equal(positioned.length, 1);
    // 需求条跟着任务走：任务只占 06-05 这一天，条子就从 06-05 起、只画 1 天，
    // 不再铺满需求自己的 06-04 ~ 06-06
    assert.equal(positioned[0].startIndex, 2);
    assert.equal(positioned[0].spanDays, 1);
    assert.equal(positioned[0].tasks.length, 1);
    assert.equal(positioned[0].taskRows.length, 1);
});

test('demand bar spans the earliest and latest task of this person', () => {
    const person: SchedulePerson = {
        userId: 'p-1',
        username: '张三',
        demands: [
            {
                requirementId: 'r-1',
                title: '需求排期比任务宽',
                plannedStart: '2024-06-01',
                plannedEnd: '2024-06-20',
                tasks: [
                    { workItemId: 't-2', title: '晚的', plannedStart: '2024-06-08', plannedEnd: '2024-06-09' },
                    { workItemId: 't-1', title: '早的', plannedStart: '2024-06-05', plannedEnd: '2024-06-06' },
                ],
            },
        ],
    };
    const positioned = getPositionedScheduleDemands(person, dayjs('2024-06-03'), dayjs('2024-06-12'), new Set());
    assert.equal(positioned.length, 1);
    // 06-05 起（第 3 列）到 06-09 止，共 5 天；顺序乱给也要取到最早/最晚
    assert.equal(positioned[0].startIndex, 2);
    assert.equal(positioned[0].spanDays, 5);
});

test('demand without any dated task falls back to its own schedule', () => {
    const person: SchedulePerson = {
        userId: 'p-1',
        username: '张三',
        demands: [
            {
                requirementId: 'r-1',
                title: '任务没排期',
                plannedStart: '2024-06-05',
                plannedEnd: '2024-06-06',
                tasks: [{ workItemId: 't-1', title: '无排期任务' }],
            },
        ],
    };
    const positioned = getPositionedScheduleDemands(person, dayjs('2024-06-03'), dayjs('2024-06-09'), new Set());
    // 一个任务日期都取不到时按需求自己的排期画，否则整条消失会被当成数据丢失
    assert.equal(positioned.length, 1);
    assert.equal(positioned[0].startIndex, 2);
    assert.equal(positioned[0].spanDays, 2);
});

test('positions mission bars from people.missions and clips them to the board range', () => {
    const missions = getPositionedScheduleMissions({
        userId: 'u1',
        username: 'Sara',
        missions: [
            { missionId: 'm1', title: '任务一', plannedStart: '2024-06-01', plannedEnd: '2024-06-04' },
            { missionId: 'm2', title: '任务二', plannedStart: '2024-06-20', plannedEnd: '2024-06-21' },
        ],
    }, dayjs('2024-06-03'), dayjs('2024-06-09'));
    assert.deepEqual(missions.map(({ missionId, startIndex, spanDays }) => ({ missionId, startIndex, spanDays })), [
        { missionId: 'm1', startIndex: 0, spanDays: 2 },
    ]);
});

test('demand pill shows the current node name, terminal status wins', () => {
    const demand = (status?: string, phase?: string) => ({ requirementId: 'r', title: 't', status, phase });
    // 进行中的需求显示当前停留的节点名（模板节点 status_text）
    assert.equal(getScheduleDemandStatusText(demand('in_progress', 'UI 设计')), 'UI 设计');
    assert.equal(getScheduleDemandStatusText(demand(undefined, '需求开发')), '需求开发');
    // 终态压过节点名——需求已完成/已终止时不该还显示停在哪个节点
    assert.equal(getScheduleDemandStatusText(demand('DONE', 'UI 设计')), '已完成');
    assert.equal(getScheduleDemandStatusText(demand('TERMINATED', '需求开发')), '已终止');
    assert.equal(getScheduleDemandStatusText(demand('completed', 'UI 设计')), '已完成');
    // 没有节点名时退回整体状态，与改动前一致
    assert.equal(getScheduleDemandStatusText(demand('in_progress')), '进行中');
    assert.equal(getScheduleDemandStatusText(demand('in_progress', '   ')), '进行中');
    assert.equal(getScheduleDemandStatusText(demand()), '未开始');
});
