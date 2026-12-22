import assert from 'node:assert/strict';
import test from 'node:test';
import type { QualityFinding } from '@/api/requirementQualityReviewApi';
import { buildQualityAdviceDisplay } from './qualityAdvice';

function findingWithAdvice(suggestion: string, instructions: string[]): QualityFinding {
    return {
        id: 'Q-07',
        title: '涉及端未在 PRD 写明',
        severity: 'improvement',
        deduction: 0.5,
        role: 'PD',
        standards: [],
        tags: [],
        status: 'pending',
        statusNote: null,
        locationLabel: '§2 范围边界',
        locations: [],
        excerpt: '（文档未写）',
        suggestion,
        rationale: '',
        writePlan: {
            planId: 'WP-Q-07-R1',
            mode: 'manual_decision',
            riskLevel: 'high',
            reason: '',
            sourceGuard: { snapshotId: null, contentHash: null, sourceVersion: null },
            manualItems: instructions.map((instruction, index) => ({
                itemId: `MI-Q-07-${String(index + 1).padStart(2, '0')}`,
                instruction,
                locationIndex: 0,
            })),
            changes: [],
        },
    };
}

test('hides the summary when a manual instruction repeats it', () => {
    const finding = findingWithAdvice(
        '**在范围边界声明本期涉及端为 Web**：任务详情在 Codrive Web 端完成。',
        ['在范围边界声明本期涉及端为 Web：任务详情在 Codrive Web 端完成。'],
    );

    const display = buildQualityAdviceDisplay(finding);

    assert.equal(display.showSuggestion, false);
    assert.equal(display.manualItems.length, 1);
});

test('keeps a distinct summary and removes duplicate manual instructions', () => {
    const finding = findingWithAdvice('先确认涉及端，再补充范围边界。', [
        '在 §2 补充 Web 端范围。',
        '在 §2 补充 Web 端范围。',
        '2. 补充 APP 本期不落地。',
    ]);

    const display = buildQualityAdviceDisplay(finding);

    assert.equal(display.showSuggestion, true);
    assert.deepEqual(display.manualItems.map((item) => item.instruction), [
        '在 §2 补充 Web 端范围。',
        '2. 补充 APP 本期不落地。',
    ]);
});
