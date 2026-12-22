import assert from 'node:assert/strict';
import test from 'node:test';
import type { BusinessSpaceTree } from '@/api/parentBusinessApi';
import {
    findBusinessSpaceIdInTree,
    resolveLeadBusinessSpaceId,
    resolveRequirementCreateSpaceId,
} from './requirementCreateSpace';

test('prefers the space of the selected lead business line', () => {
    assert.equal(resolveRequirementCreateSpaceId({
        leadBusinessSpaceId: 'space-daodao',
        fallbackSpaceId: 'space-totoro',
    }), 'space-daodao');
});

test('falls back to the current entry space when lead business has no space', () => {
    assert.equal(resolveRequirementCreateSpaceId({
        leadBusinessSpaceId: '  ',
        fallbackSpaceId: 'space-totoro',
    }), 'space-totoro');
    assert.equal(resolveRequirementCreateSpaceId({
        leadBusinessSpaceId: null,
        fallbackSpaceId: 'space-totoro',
    }), 'space-totoro');
});

test('returns undefined when neither space is available', () => {
    assert.equal(resolveRequirementCreateSpaceId({
        leadBusinessSpaceId: undefined,
        fallbackSpaceId: '',
    }), undefined);
});

test('resolves lead business spaceId from cascader option or tree node', () => {
    assert.equal(resolveLeadBusinessSpaceId({
        optionSpaceId: 'space-from-option',
        businessSpaceId: 'space-from-tree',
    }), 'space-from-option');
    assert.equal(resolveLeadBusinessSpaceId({
        optionSpaceId: '  ',
        businessSpaceId: 'ba45768f-a62e-45ed-8713-aac64b43be4b',
    }), 'ba45768f-a62e-45ed-8713-aac64b43be4b');
});

test('finds spaceId for nested child business lines in businesses-tree', () => {
    const tree: BusinessSpaceTree[] = [
        {
            id: 'space-sally',
            name: 'sally02',
            status: 'ACTIVE',
            businesses: [],
        },
        {
            id: 'space-totoro',
            name: 'Totoro',
            status: 'ACTIVE',
            businesses: [
                {
                    id: 'biz-parent',
                    spaceId: 'space-totoro',
                    spaceName: 'Totoro',
                    name: '一级神',
                    status: 'ACTIVE',
                    hasChildren: true,
                    createdAt: 1,
                    updatedAt: 1,
                    children: [
                        {
                            id: 'a4f37de2-01ef-4090-9ed3-e3608ae88921',
                            spaceId: 'space-totoro',
                            spaceName: 'Totoro',
                            name: '烈空坐',
                            status: 'ACTIVE',
                            createdAt: 1,
                            updatedAt: 1,
                        },
                    ],
                },
            ],
        },
    ];

    assert.equal(
        findBusinessSpaceIdInTree(tree, 'a4f37de2-01ef-4090-9ed3-e3608ae88921'),
        'space-totoro',
    );
    assert.equal(findBusinessSpaceIdInTree(tree, 'biz-parent'), 'space-totoro');
    assert.equal(findBusinessSpaceIdInTree(tree, 'missing'), undefined);
});
