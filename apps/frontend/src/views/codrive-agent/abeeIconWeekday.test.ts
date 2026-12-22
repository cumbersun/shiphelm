import assert from 'node:assert/strict';
import test from 'node:test';
import { getAbeeIconWeekday, msUntilNextShanghaiMidnight } from './abeeIconWeekday';

// 边界值均先用脚本核算过东八区偏移后的真实 UTCDay，不是拍脑袋写的常量：
// 2023-12-31T16:00:00Z -> 东八区 2024-01-01 00:00:00（周一整点）
// 2024-01-05T15:59:59.999Z -> 东八区 2024-01-05 23:59:59.999（周五最后一毫秒）
// 2024-01-05T16:00:00Z -> 东八区 2024-01-06 00:00:00（周六第一毫秒）

test('周一 00:00:00 整（东八区）返回 mon', () => {
    assert.equal(getAbeeIconWeekday(new Date('2023-12-31T16:00:00.000Z')), 'mon');
});

test('周五 23:59:59.999（东八区，最后一毫秒）仍返回 fri', () => {
    assert.equal(getAbeeIconWeekday(new Date('2024-01-05T15:59:59.999Z')), 'fri');
});

test('周六 00:00:00.000（东八区，第一毫秒）返回 weekend', () => {
    assert.equal(getAbeeIconWeekday(new Date('2024-01-05T16:00:00.000Z')), 'weekend');
});

test('周六正午（东八区）返回 weekend', () => {
    assert.equal(getAbeeIconWeekday(new Date('2024-01-06T04:00:00.000Z')), 'weekend');
});

test('周日正午（东八区）返回 weekend', () => {
    assert.equal(getAbeeIconWeekday(new Date('2024-01-07T04:00:00.000Z')), 'weekend');
});

test('UTC 星期与东八区星期不同（跨天）时按东八区判断，不是按 UTC', () => {
    // UTC 是周日 16:00，但东八区已经是周一 00:00 —— 必须返回 mon，不能返回 weekend。
    assert.equal(getAbeeIconWeekday(new Date('2023-12-31T16:00:00.000Z')), 'mon');
});

test('msUntilNextShanghaiMidnight：正好在东八区零点时，返回完整一天的毫秒数', () => {
    assert.equal(msUntilNextShanghaiMidnight(new Date('2023-12-31T16:00:00.000Z')), 24 * 60 * 60 * 1000);
});

test('msUntilNextShanghaiMidnight：东八区 23:59:59.999 时，只剩 1 毫秒', () => {
    assert.equal(msUntilNextShanghaiMidnight(new Date('2024-01-05T15:59:59.999Z')), 1);
});

test('msUntilNextShanghaiMidnight：东八区中午 12:00 时，剩 12 小时', () => {
    assert.equal(msUntilNextShanghaiMidnight(new Date('2024-01-06T04:00:00.000Z')), 12 * 60 * 60 * 1000);
});
