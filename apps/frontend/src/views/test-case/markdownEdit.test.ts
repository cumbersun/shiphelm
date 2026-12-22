import assert from 'node:assert/strict';
import test from 'node:test';
import type { CaseMarkdownOp } from '../../api/testCase.js';
import {
    applyMdOpsToGraph,
    classifyMdNode,
    computeMdAfterId,
    decideMdNewNodeKind,
    findMdBodyHeadingLine,
    mdAddCase,
    mdAddGroup,
    mdDeleteCase,
    mdDeleteGroup,
    mdEditCase,
    mdMoveCase,
    mdPendingCase,
    predictMdNewNodeKind,
    mdRenameCase,
    mdRenameGroup,
    tempKindsFromList,
    tempKindsToList,
} from './markdownEdit.js';

test('classifyMdNode 按前缀与登记表分类', () => {
    assert.deepEqual(classifyMdNode('case-mind-root'), { kind: 'root' });
    assert.deepEqual(classifyMdNode('g__g1-2'), { kind: 'group', groupId: 'g1-2', isTemp: false });
    assert.deepEqual(classifyMdNode('c__g1-c3'), { kind: 'case', caseId: 'g1-c3', isTemp: false });
    assert.deepEqual(classifyMdNode('tmpc-abc'), { kind: 'case', caseId: 'tmpc-abc', isTemp: true });
    const kinds = new Map<string, 'case' | 'group'>([['xyz', 'group']]);
    assert.deepEqual(classifyMdNode('xyz', kinds), { kind: 'group', groupId: 'xyz', isTemp: true });
});

test('decideMdNewNodeKind 根下建分组、分组下建用例、插同级跟随邻居', () => {
    assert.equal(decideMdNewNodeKind({ nodeId: 'n1', parentId: 'case-mind-root' }), 'group');
    assert.equal(decideMdNewNodeKind({ nodeId: 'n1', parentId: 'g__g1' }), 'case');
    assert.equal(decideMdNewNodeKind({ nodeId: 'n1', parentId: 'g__g1', siblingType: 'after', parentChildIds: ['g__g1-1', 'n1'] }), 'group');
    assert.equal(decideMdNewNodeKind({ nodeId: 'tmpg-1', parentId: 'g__g1' }), 'group');
});

test('computeMdAfterId 取最近前序用例（含临时用例）', () => {
    assert.equal(computeMdAfterId(['c__g1-c1', 'tmpc-9', 'c__g1-c2'], 'c__g1-c2'), 'tmpc-9');
    assert.equal(computeMdAfterId(['c__g1-c1'], 'c__g1-c1'), undefined);
});

test('ops 归并：临时节点的改名/移动/删除折进 add_*，既有节点去重', () => {
    let ops: CaseMarkdownOp[] = [];
    ops = mdAddGroup(ops, 'tmpg-1', '新模块', 'g1');
    ops = mdRenameGroup(ops, 'tmpg-1', '改过名的模块');
    ops = mdAddCase(ops, 'tmpc-1', 'tmpg-1', '新用例');
    ops = mdRenameCase(ops, 'tmpc-1', '改过名的用例');
    ops = mdMoveCase(ops, 'tmpc-1', 'g1-1', 'g1-1-c2');
    assert.deepEqual(ops, [
        { op: 'add_group', temp_id: 'tmpg-1', name: '改过名的模块', parent_id: 'g1', after_id: undefined },
        { op: 'add_case', temp_id: 'tmpc-1', group_id: 'g1-1', after_id: 'g1-1-c2', title: '改过名的用例' },
    ]);
    ops = mdRenameGroup(ops, 'g1-2', '第一次');
    ops = mdRenameGroup(ops, 'g1-2', '第二次');
    ops = mdRenameCase(ops, 'g1-c1', 'A');
    ops = mdEditCase(ops, 'g1-c1', 'B', '**优先级**: P0');
    ops = mdMoveCase(ops, 'g1-c3', 'g1-2');
    ops = mdMoveCase(ops, 'g1-c3', 'g1-3', 'g1-3-c1');
    assert.deepEqual(ops.slice(2), [
        { op: 'rename_group', group_id: 'g1-2', name: '第二次' },
        { op: 'edit_case', case_id: 'g1-c1', title: 'B', raw: '**优先级**: P0' },
        { op: 'move_case', case_id: 'g1-c3', group_id: 'g1-3', after_id: 'g1-3-c1' },
    ]);
    assert.deepEqual(mdPendingCase(ops, 'g1-c1'), { title: 'B', raw: '**优先级**: P0' });
    assert.deepEqual(mdPendingCase(ops, 'tmpc-1'), { title: '改过名的用例', raw: undefined });

    // 删临时用例 = 撤销新增；删既有用例 = 丢掉它的待办再记 delete_case。
    ops = mdDeleteCase(ops, 'tmpc-1');
    ops = mdDeleteCase(ops, 'g1-c1');
    assert.ok(!ops.some((op) => op.temp_id === 'tmpc-1'));
    assert.ok(!ops.some((op) => op.op === 'edit_case'));
    assert.deepEqual(ops[ops.length - 1], { op: 'delete_case', case_id: 'g1-c1' });

    // 删临时分组 = 撤销新增；删既有分组丢掉指向它的待新增用例。
    ops = mdAddCase(ops, 'tmpc-2', 'g1-2', 'x');
    ops = mdDeleteGroup(ops, 'g1-2');
    assert.ok(!ops.some((op) => op.op === 'add_case' && op.group_id === 'g1-2'));
    assert.ok(!ops.some((op) => op.op === 'rename_group' && op.group_id === 'g1-2'));
    assert.deepEqual(ops[ops.length - 1], { op: 'delete_group', group_id: 'g1-2' });
    ops = mdDeleteGroup(ops, 'tmpg-1');
    assert.ok(!ops.some((op) => op.op === 'add_group'));
});

test('classifyMdNode 把重建画布后带前缀的临时节点判为临时', () => {
    assert.deepEqual(classifyMdNode('c__tmpc-1'), { kind: 'case', caseId: 'tmpc-1', isTemp: true });
    assert.deepEqual(classifyMdNode('g__tmpg-1'), { kind: 'group', groupId: 'tmpg-1', isTemp: true });
    const kinds = new Map<string, 'case' | 'group'>([['n9', 'case']]);
    assert.deepEqual(classifyMdNode('c__n9', kinds), { kind: 'case', caseId: 'n9', isTemp: true });
    assert.deepEqual(tempKindsFromList(tempKindsToList(kinds)), kinds);
});

test('applyMdOpsToGraph 把待保存 ops 叠加到图谱', () => {
    const graph = {
        set: { name: 'S' },
        groups: [
            { id: 'g1', name: 'M01', sort_key: '000001' },
            { id: 'g1-1', parent_id: 'g1', name: '子组', sort_key: '000001' },
            { id: 'g1-2', parent_id: 'g1', name: '子组二', sort_key: '000002' },
        ],
        cases: [
            { id: 'g1-1-c1', group_id: 'g1-1', display_no: 1, data: { ...emptyData(), title: 'A' }, lifecycle: 'ACTIVE', review_state: '', effective_review_state: '', case_version: 1, content_hash: '', sort_key: '000001', raw: 'raw-a' },
            { id: 'g1-1-c2', group_id: 'g1-1', display_no: 2, data: { ...emptyData(), title: 'B' }, lifecycle: 'ACTIVE', review_state: '', effective_review_state: '', case_version: 1, content_hash: '', sort_key: '000002', raw: 'raw-b' },
            { id: 'g1-2-c1', group_id: 'g1-2', display_no: 3, data: { ...emptyData(), title: 'C' }, lifecycle: 'ACTIVE', review_state: '', effective_review_state: '', case_version: 1, content_hash: '', sort_key: '000001', raw: 'raw-c' },
        ],
    } as const;
    const out = applyMdOpsToGraph(graph as unknown as Parameters<typeof applyMdOpsToGraph>[0], [
        { op: 'rename_group', group_id: 'g1-1', name: '改名' },
        { op: 'add_group', temp_id: 'tmpg-1', parent_id: 'g1', after_id: 'g1-1', name: '新组' },
        { op: 'add_case', temp_id: 'tmpc-1', group_id: 'tmpg-1', title: '新用例', raw: 'r' },
        { op: 'move_case', case_id: 'g1-1-c1', group_id: 'g1-2', after_id: 'g1-2-c1' },
        { op: 'edit_case', case_id: 'g1-1-c2', title: 'B2', raw: 'raw-b2' },
        { op: 'delete_group', group_id: 'g1-2' },
    ]);
    const groups = out.groups ?? [];
    const cases = out.cases ?? [];
    assert.equal(groups.find((g) => g.id === 'g1-1')?.name, '改名');
    const added = groups.find((g) => g.id === 'tmpg-1');
    assert.ok(added && added.parent_id === 'g1' && added.sort_key > '000001' && added.sort_key < '000002');
    assert.ok(!groups.some((g) => g.id === 'g1-2'));
    // g1-1-c1 先移进 g1-2，g1-2 随后被删 → 级联删掉；g1-2-c1 也没了。
    assert.deepEqual(cases.map((c) => c.id).sort(), ['g1-1-c2', 'tmpc-1']);
    const temp = cases.find((c) => c.id === 'tmpc-1');
    assert.ok(temp && temp.group_id === 'tmpg-1' && temp.lifecycle === 'DRAFT' && temp.display_no === 0 && temp.raw === 'r' && temp.data.title === '新用例');
    const edited = cases.find((c) => c.id === 'g1-1-c2');
    assert.ok(edited && edited.data.title === 'B2' && edited.raw === 'raw-b2');
    // 入参未被改动。
    assert.equal(graph.cases[1].data.title, 'B');
});

function emptyData() {
    return { title: '', precondition: '', test_object: '', test_type: '', level: '', steps: [], custom_fields: {}, tags: [] };
}

test('分组说明节点归为 note，不能作为新节点类型参照', () => {
    assert.deepEqual(classifyMdNode('d__g1'), { kind: 'note' });
    assert.deepEqual(classifyMdNode('d__g1__3'), { kind: 'note' });
    assert.equal(decideMdNewNodeKind({ nodeId: 'n1', parentId: 'g__g1', siblingType: 'after', parentChildIds: ['d__g1', 'n1'] }), 'case');
});

test('mdRenameCase 改回原标题即撤掉 rename_case；没有改名项时原样返回（不入撤销栈）', () => {
    let ops: CaseMarkdownOp[] = mdRenameCase([], 'g1-c1', '新名', '原名');
    assert.deepEqual(ops, [{ op: 'rename_case', case_id: 'g1-c1', title: '新名' }]);
    ops = mdRenameCase(ops, 'g1-c1', '原名', '原名');
    assert.deepEqual(ops, []);
    const untouched: CaseMarkdownOp[] = [{ op: 'rename_group', group_id: 'g1', name: 'G' }];
    assert.equal(mdRenameCase(untouched, 'g1-c1', '原名', '原名'), untouched);
    // 有 edit_case 时标题仍写进 edit_case（正文可能已改）
    const edited = mdRenameCase(mdEditCase([], 'g1-c1', '新名', 'raw'), 'g1-c1', '原名', '原名');
    assert.deepEqual(edited, [{ op: 'edit_case', case_id: 'g1-c1', title: '原名', raw: 'raw' }]);
});

test('mdRenameGroup 改回原名即撤掉 rename_group；没有改名项时原样返回', () => {
    let ops: CaseMarkdownOp[] = mdRenameGroup([], 'g1', '新名', '原名');
    assert.deepEqual(ops, [{ op: 'rename_group', group_id: 'g1', name: '新名' }]);
    ops = mdRenameGroup(ops, 'g1', '原名', '原名');
    assert.deepEqual(ops, []);
    const untouched: CaseMarkdownOp[] = [{ op: 'rename_case', case_id: 'g1-c1', title: 'x' }];
    assert.equal(mdRenameGroup(untouched, 'g1', '原名', '原名'), untouched);
});

test('findMdBodyHeadingLine 只认 1~4 级标题行，5 级与井号开头的普通文字放行', () => {
    assert.equal(findMdBodyHeadingLine('**优先级**: P0\n#### TC_M01_099: 注入用例\n## M09 注入模块'), '#### TC_M01_099: 注入用例');
    assert.equal(findMdBodyHeadingLine('# 顶级标题\r\n正文'), '# 顶级标题');
    assert.equal(findMdBodyHeadingLine('##### 小节\n#tag 不是标题\n#\n正文'), undefined);
    assert.equal(findMdBodyHeadingLine(''), undefined);
});

test('predictMdNewNodeKind：未建出的节点按参照节点 / 父节点预判（键盘建节点的默认名用）', () => {
    assert.equal(predictMdNewNodeKind({ parentId: 'case-mind-root' }), 'group');
    assert.equal(predictMdNewNodeKind({ parentId: 'g__g1' }), 'case');
    assert.equal(predictMdNewNodeKind({ parentId: 'case-mind-root', referenceId: 'g__g1' }), 'group');
    assert.equal(predictMdNewNodeKind({ parentId: 'g__g1', referenceId: 'c__g1-c1' }), 'case');
    assert.equal(predictMdNewNodeKind({ parentId: 'g__g1', referenceId: 'g__g1-1' }), 'group');
});
