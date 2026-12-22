import assert from 'node:assert/strict';
import test from 'node:test';
import { formatCaseDateTime } from './format.js';

test('formatCaseDateTime 固定按北京时间展示，与需求列表同一口径', () => {
    assert.equal(formatCaseDateTime('2026-11-18T07:02:00Z'), '2026-11-18 15:02');
    assert.equal(formatCaseDateTime('2026-11-18T16:30:00+08:00'), '2026-11-18 16:30');
});

test('formatCaseDateTime 空值给占位、解析失败回退原文', () => {
    assert.equal(formatCaseDateTime(undefined), '-');
    assert.equal(formatCaseDateTime(''), '-');
    assert.equal(formatCaseDateTime('not-a-date'), 'not-a-date');
});
