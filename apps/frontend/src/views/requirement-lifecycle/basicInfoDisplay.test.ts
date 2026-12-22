import assert from 'node:assert/strict';
import test from 'node:test';
import type { ParentBusiness } from '@/api/parentBusinessApi';
import {
    resolveRequirementBusinessLineDisplayText,
    resolveRequirementBusinessLineDisplayTexts,
    resolveRequirementDetailSpaceId,
    resolveRequirementIterationDisplayText,
} from './basicInfoDisplay.ts';

const businessLines: ParentBusiness[] = [
    {
        id: 'business-parent',
        spaceId: 'space-from-requirement',
        spaceName: '研发空间',
        name: 'Web3',
        status: 'ACTIVE',
        createdAt: 0,
        updatedAt: 0,
        hasChildren: true,
        children: [
            {
                id: 'business-child',
                spaceId: 'space-from-requirement',
                spaceName: '研发空间',
                name: 'Web3 BE',
                status: 'ACTIVE',
                createdAt: 0,
                updatedAt: 0,
            },
        ],
    },
];

test('uses the requirement space for a bare board URL', () => {
    assert.equal(
        resolveRequirementDetailSpaceId('space-from-requirement', null),
        'space-from-requirement',
    );
    assert.equal(
        resolveRequirementDetailSpaceId(undefined, 'space-from-url'),
        'space-from-url',
    );
});

test('renders resolved business names and never falls back to an internal id', () => {
    assert.equal(
        resolveRequirementBusinessLineDisplayText(businessLines, 'business-child'),
        'Web3 / Web3 BE',
    );
    assert.equal(
        resolveRequirementBusinessLineDisplayText([], 'cdda4e3d-922d-426e-8169-467d96323f55'),
        '',
    );
    assert.equal(
        resolveRequirementBusinessLineDisplayText([], 'business-child', 'Web3 BE'),
        'Web3 BE',
    );
    assert.deepEqual(
        resolveRequirementBusinessLineDisplayTexts(businessLines, ['business-child', 'unknown-id']),
        ['Web3 / Web3 BE'],
    );
});

test('renders an iteration name without exposing an unresolved iteration id', () => {
    assert.equal(
        resolveRequirementIterationDisplayText(
            [{ value: 'iteration-1', label: '2026 双周迭代 16（8.3～8.14）' }],
            'iteration-1',
        ),
        '2026 双周迭代 16（8.3～8.14）',
    );
    assert.equal(resolveRequirementIterationDisplayText([], 'iteration-unknown'), '');
    assert.equal(
        resolveRequirementIterationDisplayText([], 'iteration-unknown', '2026 双周迭代 16'),
        '2026 双周迭代 16',
    );
});
