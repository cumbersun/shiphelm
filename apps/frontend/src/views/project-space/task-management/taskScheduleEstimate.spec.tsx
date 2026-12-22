import { expect, test } from 'vitest';
import { newTaskDraft, withTaskScheduleEstimate } from './taskManagementModel';
const draft = newTaskDraft({ spaceId: 's', userId: 'u', userName: '用户' });
test.each([
    ['2026-09-20', '2026-09-20', 1],
    ['2026-12-31', '2027-01-02', 3],
    ['2026-09-20', null, null],
    ['2026-09-21', '2026-09-20', null],
])('排期 %s 到 %s 默认预估工时 %s', (startDate, endDate, estimate) => {
    expect(withTaskScheduleEstimate({ ...draft, startDate, endDate }).estimate).toBe(estimate);
});
test.each([0, 0.5, 3])('保留人工预估工时 %s', estimate => {
    expect(withTaskScheduleEstimate({ ...draft, startDate: '2026-09-20', endDate: '2026-09-21', estimate }).estimate).toBe(estimate);
});
