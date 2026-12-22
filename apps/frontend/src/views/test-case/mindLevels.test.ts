import assert from 'node:assert/strict';
import test from 'node:test';
import type { CaseMindNode, CaseMindNodeMeta } from './caseGraph.js';
import { applyLevel, currentLevel, levelTargets, maxGroupDepth, shouldExpand } from './mindLevels.js';

function tree(): { root: CaseMindNode; meta: Map<string, CaseMindNodeMeta> } {
    const meta = new Map<string, CaseMindNodeMeta>();
    const group = (id: string, children: CaseMindNode[]): CaseMindNode => {
        meta.set(id, { kind: 'group', group: { id, name: id, sort_key: id } });
        return { id, topic: id, children };
    };
    const kase = (id: string, children: CaseMindNode[] = []): CaseMindNode => {
        meta.set(id, { kind: 'case', caseItem: { id } as never });
        return { id, topic: id, children, expanded: false };
    };
    const field = (id: string): CaseMindNode => {
        meta.set(id, { kind: 'field', caseId: 'c', mark: { field: 'x' }, label: 'x' });
        return { id, topic: id };
    };
    const root: CaseMindNode = {
        id: 'root',
        topic: 'root',
        children: [group('g1', [group('g1-1', [kase('c1', [field('f1')]), kase('c2')])]), group('g2', [kase('c3')])],
    };
    meta.set('root', { kind: 'root' });
    return { root, meta };
}

test('档位随分组层数出；规则：分组看层数、用例内部只在全部档展开', () => {
    const { root, meta } = tree();
    assert.equal(maxGroupDepth(meta, root), 2);
    assert.deepEqual(levelTargets(meta, root), [1, 2, 'case', 'all']);
    assert.equal(shouldExpand('group', 1, 1), false);
    assert.equal(shouldExpand('group', 1, 2), true);
    assert.equal(shouldExpand('case', 2, 'case'), false);
    assert.equal(shouldExpand('case', 2, 'all'), true);
});

test('applyLevel 与 currentLevel 互为单源', () => {
    const { root, meta } = tree();
    applyLevel(meta, root, 1);
    assert.equal(root.children![0].expanded, false);
    assert.equal(currentLevel(meta, root), 1);
    applyLevel(meta, root, 'case');
    assert.equal(root.children![0].children![0].expanded, true);
    assert.equal(root.children![0].children![0].children![0].expanded, false, '用例内部仍收起');
    assert.equal(currentLevel(meta, root), 'case');
    applyLevel(meta, root, 'all');
    assert.equal(root.children![0].children![0].children![0].expanded, true);
    assert.equal(currentLevel(meta, root), 'all');
    // 用户手动折了一枝：哪档都不符 → null
    root.children![1].expanded = false;
    assert.equal(currentLevel(meta, root), null);
});
