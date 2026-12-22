import assert from 'node:assert/strict';
import test from 'node:test';
import type { QualityLocation } from '@/api/requirementQualityReviewApi';
import { resolveQualityLocationRange } from './qualityLocation';

function location(overrides: Partial<QualityLocation>): QualityLocation {
    return {
        kind: 'exact',
        headingPath: [],
        blockId: null,
        lineStart: null,
        lineEnd: null,
        quote: null,
        occurrence: null,
        confidence: 'high',
        ...overrides,
    };
}

test('quality location honors the AI-provided quote occurrence', () => {
    const text = '相同目标\n其他内容\n相同目标';
    assert.deepEqual(
        resolveQualityLocationRange(text, location({ quote: '相同目标', occurrence: 2 })),
        { start: 10, end: 14 },
    );
});

test('quality location falls back to the complete line range', () => {
    const text = '第一行\n第二行\n第三行';
    assert.deepEqual(
        resolveQualityLocationRange(text, location({ lineStart: 2, lineEnd: 3 })),
        { start: 4, end: text.length },
    );
});

test('quality location falls back to the final heading path component', () => {
    const text = '# 背景\n正文\n## 验收标准\n内容';
    assert.deepEqual(
        resolveQualityLocationRange(text, location({ headingPath: ['背景', '验收标准'] })),
        { start: 11, end: 15 },
    );
});
