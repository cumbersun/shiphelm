import assert from 'node:assert/strict';
import test from 'node:test';
import { resolveRegionalScheduleDefaultNode } from './regionalRequirementModel';

const nodes = [
    { id: 'start', nodeCode: 'rg_start' },
    { id: 'assessment', nodeCode: 'rg_assess' },
    { id: 'local-review', nodeCode: 'rg_local_review' },
    { id: 'follow-up', nodeCode: 'rg_followup' },
    { id: 'local-acceptance', nodeCode: 'rg_accept' },
    { id: 'release', nodeCode: 'rg_release' },
    { id: 'review-overlay', isReview: true },
];

test('opens the business node identified by the server instead of the first unfinished task group', () => {
    const selected = resolveRegionalScheduleDefaultNode(nodes, {
        status: 'in_progress',
        regionalCurrentNodeCode: 'rg_local_review',
        cards: {
            start: { status: 'done' },
            assessment: { status: 'pending' },
            'local-review': { status: 'pending' },
        },
    });

    assert.equal(selected?.id, 'local-review');
});

test('opens local acceptance after completing the non-development flow even if an older current node is still cached', () => {
    const selected = resolveRegionalScheduleDefaultNode(nodes, {
        status: 'completed',
        regionalCurrentNodeCode: 'rg_assess',
        cards: {
            start: { status: 'done' },
            assessment: { status: 'done' },
            'local-review': { status: 'done' },
            'follow-up': { status: 'done' },
            'local-acceptance': { status: 'done' },
            release: { status: 'skipped' },
        },
    });

    assert.equal(selected?.id, 'local-acceptance');
});
