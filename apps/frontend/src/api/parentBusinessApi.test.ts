import assert from 'node:assert/strict';
import test from 'node:test';
import {
    countSelectableBusinessTreeOptions,
    normalizeBusinessLineSelectionIds,
    getEditableBusinessTreeCascaderOptions,
    getBusinessTreeCascaderOptions,
    getSelectableBusinessTreeCascaderOptions,
    resolveBusinessLineCascaderPath,
    resolveBusinessLineCascaderPaths,
    resolveBusinessLineOptionLabels,
    resolveBusinessLineOptionSelection,
    type BusinessChild,
    type BusinessSpaceTree,
    type ParentBusiness,
} from './parentBusinessApi.js';

const childA: BusinessChild = {
    id: 'business-child-a',
    spaceId: 'space-risk',
    spaceName: 'Risk',
    name: 'Codriver',
    status: 'ACTIVE',
    createdAt: 1,
    updatedAt: 1,
};

const childB: BusinessChild = {
    id: 'business-child-b',
    spaceId: 'space-risk',
    spaceName: 'Risk',
    name: 'Payments',
    status: 'ACTIVE',
    createdAt: 2,
    updatedAt: 2,
};

const parent: ParentBusiness = {
    id: 'business-parent',
    spaceId: 'space-risk',
    spaceName: 'Risk',
    name: 'Platform',
    status: 'ACTIVE',
    iterationMode: 'week',
    createdAt: 1,
    updatedAt: 1,
    hasChildren: true,
    children: [childA, childB],
};

const tree: BusinessSpaceTree[] = [{
    id: 'space-risk',
    name: 'Risk',
    status: 'ACTIVE',
    businesses: [parent],
}];

test('builds a three-level business option tree with nonselectable spaces', () => {
    const options = getBusinessTreeCascaderOptions(tree);
    const space = options[0];
    const business = space?.children?.[0];
    const child = business?.children?.[0];

    assert.equal(space?.nonSelectable, true);
    assert.equal(business?.nonSelectable, undefined);
    assert.equal(business?.iterationType, 'week');
    assert.equal(child?.title, 'Risk / Platform / Codriver');
    assert.equal(countSelectableBusinessTreeOptions(options), 3);
});

test('filters inactive businesses only from selectable business options', () => {
    const inactiveChild: BusinessChild = {
        ...childB,
        id: 'business-child-inactive',
        status: 'INACTIVE',
    };
    const inactiveParent: ParentBusiness = {
        ...parent,
        id: 'business-parent-inactive',
        status: 'INACTIVE',
        children: [],
    };
    const mixedTree: BusinessSpaceTree[] = [{
        ...tree[0],
        businesses: [{
            ...parent,
            children: [childA, inactiveChild],
        }, inactiveParent],
    }];

    const selectableOptions = getSelectableBusinessTreeCascaderOptions(mixedTree);
    const allOptions = getBusinessTreeCascaderOptions(mixedTree);

    assert.equal(resolveBusinessLineOptionSelection(selectableOptions, childA.id)?.id, childA.id);
    assert.equal(resolveBusinessLineOptionSelection(selectableOptions, inactiveChild.id), null);
    assert.equal(resolveBusinessLineOptionSelection(selectableOptions, inactiveParent.id), null);
    assert.equal(resolveBusinessLineOptionSelection(allOptions, inactiveChild.id)?.id, inactiveChild.id);
});

test('keeps inactive businesses visible but disabled in editable business options', () => {
    const inactiveChild: BusinessChild = {
        ...childB,
        id: 'business-child-inactive',
        status: 'INACTIVE',
    };
    const inactiveParent: ParentBusiness = {
        ...parent,
        id: 'business-parent-inactive',
        status: 'INACTIVE',
        children: [{ ...childA, id: 'child-under-inactive-parent' }],
    };
    const mixedTree: BusinessSpaceTree[] = [{
        ...tree[0],
        businesses: [{
            ...parent,
            children: [childA, inactiveChild],
        }, inactiveParent],
    }];

    const editableOptions = getEditableBusinessTreeCascaderOptions(mixedTree);
    const activeChildOption = editableOptions[0]?.children?.[0]?.children?.[0];
    const inactiveChildOption = editableOptions[0]?.children?.[0]?.children?.[1];
    const inactiveParentOption = editableOptions[0]?.children?.[1];

    assert.equal(activeChildOption?.disabled, false);
    assert.equal(inactiveChildOption?.disabled, true);
    assert.equal(inactiveChildOption?.label, `${inactiveChild.name}（已停用）`);
    assert.equal(inactiveParentOption?.disabled, true);
    assert.equal(inactiveParentOption?.label, `${inactiveParent.name}（已停用）`);
    assert.equal(inactiveParentOption?.children?.[0]?.disabled, true);
    assert.equal(resolveBusinessLineOptionSelection(editableOptions, inactiveChild.id)?.id, inactiveChild.id);
});

test('resolves business paths and labels without allowing a space value', () => {
    const options = getBusinessTreeCascaderOptions(tree);

    assert.deepEqual(resolveBusinessLineCascaderPath(options, 'business-child-a'), [
        'space-risk',
        'business-parent',
        'business-child-a',
    ]);
    assert.equal(resolveBusinessLineCascaderPath(options, 'space-risk'), undefined);
    assert.deepEqual(resolveBusinessLineCascaderPaths(options, ['business-parent']), [
        ['space-risk', 'business-parent', 'business-child-a'],
        ['space-risk', 'business-parent', 'business-child-b'],
    ]);
    assert.deepEqual(resolveBusinessLineOptionLabels(options, ['business-child-a']), [
        'Risk / Platform / Codriver',
    ]);
    assert.deepEqual(resolveBusinessLineOptionLabels(options, ['business-parent']), [
        'Risk / Platform',
    ]);
    assert.deepEqual(resolveBusinessLineOptionSelection(options, 'business-child-a'), {
        id: 'business-child-a',
        name: 'Codriver',
        level: 3,
        label: 'Risk / Platform / Codriver',
        iterationType: 'week',
        spaceId: 'space-risk',
        spaceName: 'Risk',
        parentId: 'business-parent',
        parentName: 'Platform',
    });
});

test('preserves selected parent and child IDs while dropping space IDs', () => {
    const options = getBusinessTreeCascaderOptions(tree);

    assert.deepEqual(
        normalizeBusinessLineSelectionIds(
            options,
            ['space-risk', 'business-parent', 'business-child-a', 'business-child-a'],
        ),
        ['business-parent', 'business-child-a'],
    );
});
