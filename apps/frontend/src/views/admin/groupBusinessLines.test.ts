import assert from 'node:assert/strict';
import test from 'node:test';
import {
    expandGroupBusinessBindingIds,
    formatGroupBusinessBindingLabel,
    groupBusinessCascaderOptions,
} from './groupBusinessLines.ts';

const lines = [
    {
        id: 'parent',
        name: '交易',
        status: 'ACTIVE',
        children: [
            { id: 'spot', name: '现货', status: 'ACTIVE' },
            { id: 'inactive-child', name: '停用', status: 'INACTIVE' },
        ],
    },
    { id: 'leaf', name: '钱包', status: 'ACTIVE', children: [] },
    { id: 'paused', name: '停用一级', status: 'INACTIVE', children: [] },
];

test('group binding options keep a childless parent and block parents that have active children', () => {
    assert.deepEqual(groupBusinessCascaderOptions(lines), [
        {
            value: 'parent',
            label: '交易',
            title: '交易',
            nonSelectable: true,
            children: [{ value: 'spot', label: '现货', title: '交易 / 现货' }],
        },
        { value: 'leaf', label: '钱包', title: '钱包' },
    ]);
});

test('editing a stored parent binding expands it to the active children before save', () => {
    assert.deepEqual(expandGroupBusinessBindingIds(['parent', 'leaf', 'spot'], lines), ['spot', 'leaf']);
    assert.deepEqual(expandGroupBusinessBindingIds(['unknown'], []), []);
});

test('saving drops inactive and unknown bindings and children of inactive parents', () => {
    const inactiveParent = {
        id: 'inactive-parent', name: '停用父级', status: 'INACTIVE',
        children: [{ id: 'orphan', name: '启用子级', status: 'ACTIVE' }],
    };
    assert.deepEqual(expandGroupBusinessBindingIds(
        ['parent', 'inactive-child', 'paused', 'unknown', 'orphan', ' leaf ', 'spot'],
        [...lines, inactiveParent],
    ), ['spot', 'leaf']);
});

test('only enabled children expand and removing an expanded child does not select it again', () => {
    const tree = [{ ...lines[0], children: [
        { id: 'spot', name: '现货', status: 'ACTIVE' },
        { id: 'futures', name: '合约', status: 'ACTIVE' },
    ] }, lines[1]];
    assert.deepEqual(expandGroupBusinessBindingIds(['parent', 'leaf'], tree), ['spot', 'futures', 'leaf']);
    assert.deepEqual(expandGroupBusinessBindingIds(['spot', 'leaf'], tree), ['spot', 'leaf']);
});

test('a parent with only inactive children remains a selectable leaf', () => {
    const tree = [{ ...lines[0], children: [{ id: 'inactive-child', name: '停用', status: 'INACTIVE' }] }];
    assert.deepEqual(expandGroupBusinessBindingIds(['parent', 'inactive-child'], tree), ['parent']);
});

test('group binding labels include the parent business line', () => {
    assert.equal(formatGroupBusinessBindingLabel({
        businessId: 'spot',
        businessName: '现货',
        parentBusinessName: '交易',
    }), '交易 / 现货');
    assert.equal(formatGroupBusinessBindingLabel({ businessId: 'leaf', businessName: '钱包' }), '钱包');
});
