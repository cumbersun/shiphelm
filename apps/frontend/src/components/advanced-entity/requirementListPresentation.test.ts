import assert from 'node:assert/strict';
import test from 'node:test';
import { formatRequirementListTime } from './requirementListPresentation';

test('需求列表统一秒/毫秒/ISO时间到北京时间，保留秒级精度', () => {
    const timestamp = Date.parse('2026-10-22T12:30:01Z');
    for (const input of [timestamp, timestamp / 1000, String(timestamp / 1000), '2026-10-22T12:30:01Z', '2026-10-22T20:30:01+08:00', '2026-10-22 20:30:01']) {
        assert.equal(formatRequirementListTime(input, true), '2026-10-22 20:30:01');
        assert.equal(formatRequirementListTime(input), '2026-10-22');
    }
});
test('自然日不跨日，午夜不显示24时，不依赖浏览器本地时区', () => {
    const previous = process.env.TZ;
    try {
        process.env.TZ = 'America/Los_Angeles';
        assert.equal(formatRequirementListTime('2026-10-22'), '2026-10-22');
        assert.equal(formatRequirementListTime('2026-10-21T16:00:00Z', true), '2026-10-22 00:00:00');
        assert.equal(formatRequirementListTime('2026-10-22 20:30:01', true), '2026-10-22 20:30:01');
    } finally { if (previous === undefined) delete process.env.TZ; else process.env.TZ = previous; }
});
test('缺失、零与非法时间不伪造有效日期', () => {
    for (const input of [null, undefined, '', 0, -1, Infinity, 'invalid', {}, []]) assert.equal(formatRequirementListTime(input), undefined);
});

test('排期区分同日、范围、单侧与缺失，跨时区保持北京时间', async () => {
    const { formatRequirementListSchedule, requirementTimeKind } = await import('./requirementListPresentation');
    const previous = process.env.TZ;
    try {
        process.env.TZ = 'America/Los_Angeles';
        assert.equal(formatRequirementListSchedule({ plannedStartAt: '2026-11-01T16:00:00Z', plannedEndAt: '2026-11-02T15:59:59Z' }), '2026-11-02');
        assert.equal(formatRequirementListSchedule({ plannedStartAt: '2026-12-31', plannedEndAt: '2027-01-02' }), '2026-12-31 ～ 2027-01-02');
        assert.equal(formatRequirementListSchedule({ plannedStartAt: '2026-11-02' }), '开始于 2026-11-02');
        assert.equal(formatRequirementListSchedule({ plannedEndAt: '2026-11-02' }), '截止 2026-11-02');
        assert.equal(formatRequirementListSchedule({ plannedStartAt: 'invalid' }), '待排期');
        assert.equal(requirementTimeKind('released_at'), 'timestamp');
        assert.equal(requirementTimeKind('released_date'), 'date');
        assert.equal(requirementTimeKind('title'), undefined);
    } finally { if (previous === undefined) delete process.env.TZ; else process.env.TZ = previous; }
});
