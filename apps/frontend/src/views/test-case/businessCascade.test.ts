import { test } from 'node:test';
import assert from 'node:assert/strict';
import { pruneBusinessCascadeByAvailable } from './businessCascade';
import type { BusinessLineCascaderOption } from '@/api/parentBusinessApi';

const tree: BusinessLineCascaderOption[] = [
    {
        value: 'space-1', label: '空间一', nonSelectable: true,
        children: [
            { value: 'biz-a', label: '业务A', children: [{ value: 'biz-a1', label: '子A1' }] },
            { value: 'biz-b', label: '业务B' },
        ],
    },
    {
        value: 'space-2', label: '空间二', nonSelectable: true,
        children: [{ value: 'biz-c', label: '业务C' }],
    },
] as BusinessLineCascaderOption[];

test('只保留能力位名单内的业务线，空分支整枝剪掉', () => {
    const pruned = pruneBusinessCascadeByAvailable(tree, ['biz-a']);
    assert.equal(pruned.length, 1);
    assert.equal(pruned[0].value, 'space-1');
    assert.equal(pruned[0].children?.length, 1);
    assert.equal(pruned[0].children?.[0].value, 'biz-a');
    // 子业务线不在名单 → 被剪
    assert.equal(pruned[0].children?.[0].children, undefined);
});

test('一级不在名单但二级在 → 一级降级为分组节点保留', () => {
    const pruned = pruneBusinessCascadeByAvailable(tree, ['biz-a1']);
    const parent = pruned[0].children?.[0];
    assert.equal(parent?.value, 'biz-a');
    assert.equal(parent?.nonSelectable, true);
    assert.equal(parent?.children?.[0].value, 'biz-a1');
    assert.equal(parent?.children?.[0].nonSelectable, undefined);
});

test('名单为空 → 整树剪空', () => {
    assert.deepEqual(pruneBusinessCascadeByAvailable(tree, []), []);
});

test('名单全覆盖 → 结构保持，空间层仍为分组', () => {
    const pruned = pruneBusinessCascadeByAvailable(tree, ['biz-a', 'biz-a1', 'biz-b', 'biz-c']);
    assert.equal(pruned.length, 2);
    assert.equal(pruned[0].nonSelectable, true);
    assert.equal(pruned[0].children?.length, 2);
    assert.equal(pruned[0].children?.[0].children?.[0].value, 'biz-a1');
});
