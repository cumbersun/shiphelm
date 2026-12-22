import assert from 'node:assert/strict';
import test from 'node:test';
import { resolveRequirementIterationIconState } from './resolveRequirementIterationIcon.ts';

test('uses the minus ring when iteration is disabled or missing dates', () => {
    assert.equal(resolveRequirementIterationIconState({ enabled: false, startDate: '2026-07-05', endDate: '2026-07-24' }), 'none');
    assert.equal(resolveRequirementIterationIconState({ enabled: true }), 'none');
    assert.equal(resolveRequirementIterationIconState({ enabled: true, startDate: '2026-07-05' }), 'none');
});

test('picks passed, current, and upcoming icons from the current date', () => {
    assert.equal(
        resolveRequirementIterationIconState({
            enabled: true,
            startDate: '2026-06-15',
            endDate: '2026-07-04',
            now: '2026-07-10',
        }),
        'passed',
    );
    assert.equal(
        resolveRequirementIterationIconState({
            enabled: true,
            startDate: '2026-07-05',
            endDate: '2026-07-24',
            now: '2026-07-10',
        }),
        'current',
    );
    assert.equal(
        resolveRequirementIterationIconState({
            enabled: true,
            startDate: '2026-07-25',
            endDate: '2026-08-14',
            now: '2026-07-10',
        }),
        'upcoming',
    );
});

test('treats the start and end days as still in the current period', () => {
    assert.equal(
        resolveRequirementIterationIconState({
            enabled: true,
            startDate: '2026-07-05',
            endDate: '2026-07-24',
            now: '2026-07-05',
        }),
        'current',
    );
    assert.equal(
        resolveRequirementIterationIconState({
            enabled: true,
            startDate: '2026-07-05',
            endDate: '2026-07-24',
            now: '2026-07-24',
        }),
        'current',
    );
});
