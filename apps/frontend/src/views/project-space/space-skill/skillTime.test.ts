import assert from 'node:assert/strict';
import test from 'node:test';
import { formatSkillHistoryTime, formatSkillTime, formatSkillUsageTime } from './skillTime';

test('formats skill history timestamps with year', () => {
    assert.equal(formatSkillTime(1782797500), '2026/06/30 13:31');
});

test('formats Skill detail history timestamps with seconds', () => {
    assert.equal(formatSkillHistoryTime(1782797500), '2026-06-30 13:31:40');
});

test('formats recent Skill usage timestamps for the timeline', () => {
    const now = Date.parse('2026-09-09T12:00:00+08:00');
    assert.equal(formatSkillUsageTime(Date.parse('2026-09-09T11:59:40+08:00'), now), '刚刚');
    assert.equal(formatSkillUsageTime(Date.parse('2026-09-09T11:55:00+08:00'), now), '5分钟前');
    assert.equal(formatSkillUsageTime(Date.parse('2026-09-09T10:00:00+08:00'), now), '2小时前');
    assert.equal(formatSkillUsageTime(Date.parse('2026-09-08T10:00:00+08:00'), now), '昨天');
    assert.equal(formatSkillUsageTime(Date.parse('2026-05-12T10:00:00+08:00'), now), '05-12');
    assert.equal(formatSkillUsageTime(Date.parse('2025-12-31T10:00:00+08:00'), now), '2025-12-31');
});
