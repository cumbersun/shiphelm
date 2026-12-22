import assert from 'node:assert/strict';
import test from 'node:test';
import { aggregateSubtreeSetCounts, type ModuleParentRef } from './caseModuleCounts.js';

test('aggregateSubtreeSetCounts sums self + all descendants to each ancestor (TC_M01_008)', () => {
    // 树：root(a) → b → d ；root(a) → c
    const modules: ModuleParentRef[] = [
        { id: 'a' },
        { id: 'b', parent_id: 'a' },
        { id: 'c', parent_id: 'a' },
        { id: 'd', parent_id: 'b' },
    ];
    const direct = new Map<string, number>([['a', 1], ['b', 2], ['c', 3], ['d', 4]]);
    const result = aggregateSubtreeSetCounts(modules, direct);
    assert.equal(result.get('d'), 4, '叶子=自身');
    assert.equal(result.get('b'), 6, 'b=自身2+子d4');
    assert.equal(result.get('c'), 3);
    assert.equal(result.get('a'), 10, 'a=自身1+b子树6+c子树3');
});

test('aggregateSubtreeSetCounts: modules without direct counts default to 0', () => {
    const modules: ModuleParentRef[] = [{ id: 'p' }, { id: 'ch', parent_id: 'p' }];
    const result = aggregateSubtreeSetCounts(modules, new Map([['ch', 5]]));
    assert.equal(result.get('ch'), 5);
    assert.equal(result.get('p'), 5, '父自身 0 + 子 5');
});

test('aggregateSubtreeSetCounts tolerates parent cycles without infinite recursion', () => {
    const modules: ModuleParentRef[] = [
        { id: 'x', parent_id: 'y' },
        { id: 'y', parent_id: 'x' },
    ];
    const result = aggregateSubtreeSetCounts(modules, new Map([['x', 1], ['y', 2]]));
    // 不期望精确值，只要能终止并给出每个节点一个数
    assert.equal(typeof result.get('x'), 'number');
    assert.equal(typeof result.get('y'), 'number');
});
