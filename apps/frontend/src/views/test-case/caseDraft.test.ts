import assert from 'node:assert/strict';
import test from 'node:test';
import type { CaseData, CaseDraftPatch, CaseGraphCase, CaseGraphResponse, CaseSetItem } from '../../api/testCase.js';
import {
    applyDraftToGraph,
    caseDraftReducer,
    classifyDraftNode,
    computeCaseMoveAfterId,
    countDraftChanges,
    decideNewNodeKind,
    emptyCaseData,
    getCommitConflictsFromError,
    initialCaseDraftState,
    isCaseComplete,
    isDraftDirty,
    parseCaseTitleFromTopic,
    predictNewNodeKind,
    resolveDraftMergeChoices,
    type CaseDraftAction,
    type CaseDraftLocalState,
} from './caseDraft.js';

function run(actions: CaseDraftAction[], from: CaseDraftLocalState = initialCaseDraftState): CaseDraftLocalState {
    return actions.reduce(caseDraftReducer, from);
}

function data(title: string): CaseData {
    return { ...emptyCaseData(title) };
}

function makeSet(): CaseSetItem {
    return {
        id: 'set-1',
        space_id: 'space-1',
        business_id: 'biz-1',
        module_id: 'mod-1',
        catalog_type: 'REQUIREMENT',
        name: '集合',
        status: 'ACTIVE',
        effective_review_status: 'NONE',
        active_case_count: 1,
        approved_effective_count: 0,
        head_version: 1,
        commit_seq: 3,
        last_published_commit_seq: 2,
        has_unpublished_changes: true,
        version: 4,
        updated_at: '2026-10-20T00:00:00Z',
    };
}

function makeCase(id: string, title: string, overrides: Partial<CaseGraphCase> = {}): CaseGraphCase {
    return {
        id,
        display_no: 1,
        data: data(title),
        lifecycle: 'ACTIVE',
        review_state: 'NONE',
        effective_review_state: 'NONE',
        case_version: 5,
        content_hash: 'h',
        sort_key: 'a',
        ...overrides,
    };
}

function makeGraph(): CaseGraphResponse {
    return {
        set: makeSet(),
        view: 'working',
        version: 0,
        groups: [{ id: 'g1', name: '分组', sort_key: 'a' }],
        cases: [makeCase('c1', '原标题', { group_id: 'g1' })],
    };
}

test('create/update/delete merge semantics on the same key', () => {
    // 临时用例：CREATE → UPDATE 合并进 CREATE；DELETE 直接移除 op
    let state = run([
        { type: 'createCase', tempId: 'tmp1', groupKey: 'g1', title: '新用例' },
        { type: 'updateCase', caseKey: 'tmp1', data: data('改名') },
    ]);
    assert.equal(state.ops.tmp1.op, 'CREATE');
    assert.equal(state.ops.tmp1.data.title, '改名');
    assert.equal(state.ops.tmp1.group_id, 'g1');
    state = caseDraftReducer(state, { type: 'deleteCase', caseKey: 'tmp1', isTemp: true });
    assert.equal(state.ops.tmp1, undefined);

    // 既有用例：UPDATE 带 base_version；再次 UPDATE 保留首个 base_version；DELETE 覆盖为 DELETE
    state = run([
        { type: 'updateCase', caseKey: 'c1', baseVersion: 5, data: data('v1') },
        { type: 'updateCase', caseKey: 'c1', baseVersion: 9, data: data('v2') },
    ]);
    assert.equal(state.ops.c1.op, 'UPDATE');
    assert.equal(state.ops.c1.base_version, 5);
    assert.equal(state.ops.c1.data.title, 'v2');
    state = caseDraftReducer(state, { type: 'deleteCase', caseKey: 'c1', isTemp: false });
    assert.equal(state.ops.c1.op, 'DELETE');
    assert.equal(state.ops.c1.base_version, 5);
    // 已删除后不再接受 UPDATE
    const after = caseDraftReducer(state, { type: 'updateCase', caseKey: 'c1', baseVersion: 5, data: data('x') });
    assert.equal(after.ops.c1.op, 'DELETE');
});

test('removeTempGroup cascades nested temp groups and their CREATE ops', () => {
    const state = run([
        { type: 'createGroup', tempId: 'ga', name: 'A' },
        { type: 'createGroup', tempId: 'gb', name: 'B', parentKey: 'ga' },
        { type: 'createCase', tempId: 'tc1', groupKey: 'gb', title: '甲' },
        { type: 'createCase', tempId: 'tc2', groupKey: 'g1', title: '乙' },
        { type: 'updateCase', caseKey: 'c9', baseVersion: 2, data: data('既有') },
        { type: 'removeTempGroup', tempId: 'ga' },
    ]);
    assert.deepEqual(state.newGroups, []);
    assert.equal(state.ops.tc1, undefined, '挂在被删临时分组下的新建用例应级联移除');
    assert.equal(state.ops.tc2.op, 'CREATE', '其他分组下的新建用例保留');
    assert.equal(state.ops.c9.op, 'UPDATE', 'UPDATE 不受分组删除影响');
});

test('dirty bookkeeping: saved/syncServer settle, edits re-dirty', () => {
    let state = run([{ type: 'createCase', tempId: 'tmp1', title: 'x' }]);
    assert.ok(isDraftDirty(state));
    state = caseDraftReducer(state, { type: 'saved', draftRev: 2, seq: state.seq });
    assert.equal(isDraftDirty(state), false);
    assert.equal(state.draftRev, 2);
    state = caseDraftReducer(state, { type: 'renameGroup', tempId: 'none', name: 'n' });
    assert.ok(isDraftDirty(state), '任何编辑动作都应重新置脏');
    state = caseDraftReducer(state, { type: 'syncServer', patch: { ops: {} }, draftRev: 7 });
    assert.equal(isDraftDirty(state), false);
    assert.equal(state.draftRev, 7);
    assert.equal(countDraftChanges(state), 0);
});

test('classifyDraftNode resolves prefixed, raw-temp and unknown ids', () => {
    const state = run([
        { type: 'createCase', tempId: 'rawcase', title: 'x' },
        { type: 'createGroup', tempId: 'rawgroup', name: 'g' },
        { type: 'updateCase', caseKey: 'c1', baseVersion: 1, data: data('y') },
    ]);
    assert.deepEqual(classifyDraftNode('case-mind-root', state), { kind: 'root' });
    assert.deepEqual(classifyDraftNode('g__g1', state), { kind: 'group', groupId: 'g1', isTemp: false });
    assert.deepEqual(classifyDraftNode('g__rawgroup', state), { kind: 'group', groupId: 'rawgroup', isTemp: true });
    assert.deepEqual(classifyDraftNode('c__c1', state), { kind: 'case', caseId: 'c1', isTemp: false });
    assert.deepEqual(classifyDraftNode('c__rawcase', state), { kind: 'case', caseId: 'rawcase', isTemp: true });
    assert.deepEqual(classifyDraftNode('rawcase', state), { kind: 'case', caseId: 'rawcase', isTemp: true });
    assert.deepEqual(classifyDraftNode('rawgroup', state), { kind: 'group', groupId: 'rawgroup', isTemp: true });
    assert.deepEqual(classifyDraftNode('nope', state), { kind: 'unknown' });
});

test('decideNewNodeKind: toolbar prefix > sibling reference > parent rule', () => {
    const state = run([{ type: 'createCase', tempId: 'tmpcase', groupKey: 'g1', title: 'x' }]);
    assert.equal(decideNewNodeKind({ nodeId: 'tmpg-1', parentId: 'g__g1' }, state), 'group');
    assert.equal(decideNewNodeKind({ nodeId: 'tmpc-1', parentId: 'case-mind-root' }, state), 'case');
    // Enter 在根级用例旁 → 参照兄弟是用例 → 用例（父规则会误判为分组）
    assert.equal(
        decideNewNodeKind({
            nodeId: 'newid',
            parentId: 'case-mind-root',
            siblingType: 'after',
            parentChildIds: ['g__g1', 'c__c1', 'newid'],
        }, state),
        'case',
    );
    // Tab 在根上 → 分组；Tab 在分组下 → 用例
    assert.equal(decideNewNodeKind({ nodeId: 'n1', parentId: 'case-mind-root' }, state), 'group');
    assert.equal(decideNewNodeKind({ nodeId: 'n2', parentId: 'g__g1' }, state), 'case');
});

test('computeCaseMoveAfterId skips temp siblings', () => {
    const state = run([{ type: 'createCase', tempId: 'tmpx', groupKey: 'g1', title: 'x' }]);
    const siblings = ['c__c9', 'tmpx', 'c__c1'];
    assert.equal(computeCaseMoveAfterId(siblings, 'c__c1', state), 'c9', '跳过临时用例取最近既有前驱');
    assert.equal(computeCaseMoveAfterId(siblings, 'c__c9', state), undefined, '首位无前驱');
});

test('applyDraftToGraph overlays UPDATE/DELETE/CREATE and new groups', () => {
    const graph = makeGraph();
    graph.cases.push(makeCase('c2', '待删', { sort_key: 'b' }));
    const state = run([
        { type: 'updateCase', caseKey: 'c1', baseVersion: 5, data: data('草稿标题') },
        { type: 'deleteCase', caseKey: 'c2', isTemp: false, baseVersion: 1 },
        { type: 'createGroup', tempId: 'ng1', name: '新分组' },
        { type: 'createCase', tempId: 'tc1', groupKey: 'ng1', title: '新用例' },
    ]);
    const merged = applyDraftToGraph(graph, state);
    const byId = new Map(merged.cases.map((item) => [item.id, item]));
    assert.equal(byId.get('c1')?.data.title, '草稿标题');
    assert.equal(byId.get('c2'), undefined, 'DELETE 的用例不再出现在脑图');
    const temp = byId.get('tc1');
    assert.ok(temp);
    assert.equal(temp.lifecycle, 'DRAFT');
    assert.equal(temp.display_no, 0);
    assert.equal(temp.group_id, 'ng1');
    assert.ok(merged.groups.some((group) => group.id === 'ng1' && group.name === '新分组'));
    // 原 graph 不被修改
    assert.equal(graph.cases.length, 2);
    assert.equal(graph.cases[0].data.title, '原标题');
});

test('parseCaseTitleFromTopic strips display_no prefix only', () => {
    assert.equal(parseCaseTitleFromTopic('#12 登录成功'), '登录成功');
    assert.equal(parseCaseTitleFromTopic('无前缀标题'), '无前缀标题');
    assert.equal(parseCaseTitleFromTopic('#abc 不是编号'), '#abc 不是编号');
});

test('rebase refreshes base_version for UPDATE/DELETE and resolveDraftMergeChoices picks mine', () => {
    let state = run([
        { type: 'updateCase', caseKey: 'c1', baseVersion: 5, data: data('mine') },
        { type: 'createCase', tempId: 'tmp1', title: 'new' },
    ]);
    state = caseDraftReducer(state, { type: 'rebase', versions: { c1: 9, tmp1: 3, missing: 1 } });
    assert.equal(state.ops.c1.base_version, 9);
    assert.equal(state.ops.tmp1.base_version, undefined, 'CREATE 不参与 rebase');

    const serverPatch: CaseDraftPatch = {
        ops: {
            c1: { op: 'UPDATE', base_version: 9, data: data('server') },
            c2: { op: 'DELETE', base_version: 2, data: data('') },
        },
        new_groups: [{ temp_id: 'ng', name: 'g' }],
    };
    const resolved = resolveDraftMergeChoices(serverPatch, state.ops, ['c1', 'ghost']);
    assert.equal(resolved.ops.c1.data.title, 'mine', '选我的 → 本地 op 覆盖');
    assert.equal(resolved.ops.c2.op, 'DELETE', '未选边的保留服务端');
    assert.deepEqual(resolved.new_groups, serverPatch.new_groups);
});

test('discardOps drops only the given keys', () => {
    let state = run([
        { type: 'updateCase', caseKey: 'c1', baseVersion: 5, data: data('a') },
        { type: 'createCase', tempId: 'tmp1', title: 'b' },
    ]);
    state = caseDraftReducer(state, { type: 'discardOps', keys: ['c1', 'ghost'] });
    assert.equal(state.ops.c1, undefined);
    assert.equal(state.ops.tmp1.op, 'CREATE');
});

test('moveTempGroup rejects cycles and moveTempCase reparents', () => {
    let state = run([
        { type: 'createGroup', tempId: 'ga', name: 'A' },
        { type: 'createGroup', tempId: 'gb', name: 'B', parentKey: 'ga' },
        { type: 'createCase', tempId: 'tc', groupKey: 'ga', title: 'x' },
    ]);
    const cyclic = caseDraftReducer(state, { type: 'moveTempGroup', tempId: 'ga', parentKey: 'gb' });
    assert.equal(cyclic.newGroups.find((group) => group.temp_id === 'ga')?.parent_id, undefined, '成环移动被拒绝');
    state = caseDraftReducer(state, { type: 'moveTempGroup', tempId: 'gb', parentKey: undefined });
    assert.equal(state.newGroups.find((group) => group.temp_id === 'gb')?.parent_id, undefined);
    state = caseDraftReducer(state, { type: 'moveTempCase', tempId: 'tc', groupKey: 'g1' });
    assert.equal(state.ops.tc.group_id, 'g1');
    state = caseDraftReducer(state, { type: 'moveTempCase', tempId: 'tc', groupKey: undefined });
    assert.equal(state.ops.tc.group_id, undefined, '移回根清掉 group_id');
});

test('getCommitConflictsFromError extracts 409 conflicts from error.apiData.data.conflicts (TC_M06_011)', () => {
    // HTTP 409 的信封 {code,message,data:{conflicts}} 封装在 request 抛出的 error.apiData 上
    const conflictError = Object.assign(new Error('conflict'), {
        apiData: {
            code: 'CASE_CONFLICT_VERSION',
            message: 'conflict',
            data: { conflicts: [{ case_id: 'c1', kind: 'MERGE' }, { case_id: 'c2', kind: 'FIELD_VALIDATION' }] },
        },
    });
    const conflicts = getCommitConflictsFromError(conflictError);
    assert.equal(conflicts?.length, 2);
    assert.equal(conflicts?.[0].case_id, 'c1');

    // 非冲突错误 / 空冲突 / 非 Error → null（交由调用方继续抛出或走成功路径）
    assert.equal(getCommitConflictsFromError(Object.assign(new Error('x'), { apiData: { data: {} } })), null);
    assert.equal(getCommitConflictsFromError(Object.assign(new Error('x'), { apiData: { data: { conflicts: [] } } })), null);
    assert.equal(getCommitConflictsFromError(new Error('plain')), null);
    assert.equal(getCommitConflictsFromError({ apiData: { data: { conflicts: [{ case_id: 'c1' }] } } }), null, '非 Error 不处理');
});

test('updateCase 改回与服务端一致的内容即撤掉 UPDATE，一开始就一致则不记（「改回原名」不算未保存）', () => {
    const base = data('原标题');
    let state = run([{ type: 'updateCase', caseKey: 'c1', baseVersion: 5, data: data('改名'), baseData: base }]);
    assert.equal(countDraftChanges(state), 1);
    const seqAfterRename = state.seq;
    state = caseDraftReducer(state, { type: 'updateCase', caseKey: 'c1', baseVersion: 5, data: data('原标题'), baseData: base });
    assert.equal(state.ops.c1, undefined, '改回原值撤掉 UPDATE');
    assert.equal(countDraftChanges(state), 0);
    assert.ok(state.seq > seqAfterRename, '撤掉也是一次改动，autosave 要把服务端草稿同步掉');

    // 一开始就与服务端一致：不记 op、不脏化
    const same = caseDraftReducer(state, { type: 'updateCase', caseKey: 'c1', baseVersion: 5, data: { ...base }, baseData: base });
    assert.equal(same, state);

    // 逐字段比较：步骤/标签/自定义字段任一不同仍算改动；没传 baseData 维持原行为
    const stepped = { ...base, steps: [{ sid: 's1', step: '点', expected: '开' }] };
    assert.equal(caseDraftReducer(state, { type: 'updateCase', caseKey: 'c1', baseVersion: 5, data: stepped, baseData: base }).ops.c1?.op, 'UPDATE');
    assert.equal(caseDraftReducer(state, { type: 'updateCase', caseKey: 'c1', baseVersion: 5, data: { ...base, tags: ['a'] }, baseData: base }).ops.c1?.op, 'UPDATE');
    assert.equal(caseDraftReducer(state, { type: 'updateCase', caseKey: 'c1', baseVersion: 5, data: { ...base, custom_fields: { k: 'v' } }, baseData: base }).ops.c1?.op, 'UPDATE');
    assert.equal(caseDraftReducer(state, { type: 'updateCase', caseKey: 'c1', baseVersion: 5, data: { ...base } }).ops.c1?.op, 'UPDATE');
    // 临时用例不与服务端比较（CREATE 合并路径）
    const temp = run([{ type: 'createCase', tempId: 'tmp1', title: 'x' }, { type: 'updateCase', caseKey: 'tmp1', data: data('x'), baseData: data('x') }]);
    assert.equal(temp.ops.tmp1.op, 'CREATE');
});

test('predictNewNodeKind：节点未建出时按参照节点 / 父节点预判（键盘 Tab、Enter 的默认名用）', () => {
    const state = run([{ type: 'createCase', tempId: 'tmpcase', groupKey: 'g1', title: 'x' }]);
    assert.equal(predictNewNodeKind({ parentId: 'case-mind-root' }, state), 'group', 'Tab 在根上 → 分组');
    assert.equal(predictNewNodeKind({ parentId: 'g__g1' }, state), 'case', 'Tab 在分组上 → 用例');
    assert.equal(predictNewNodeKind({ parentId: 'case-mind-root', referenceId: 'c__c1' }, state), 'case', 'Enter 在根级用例旁 → 用例');
    assert.equal(predictNewNodeKind({ parentId: 'case-mind-root', referenceId: 'g__g2' }, state), 'group', 'Enter 在分组旁 → 分组');
    assert.equal(predictNewNodeKind({ parentId: 'g__g1', referenceId: 'tmpcase' }, state), 'case', '临时用例旁 → 用例');
    assert.equal(predictNewNodeKind({ parentId: 'g__g1', referenceId: 'nope' }, state), 'case', '认不出的参照退回父规则');
});

test('isCaseComplete 与服务端 lifecycleFor 同规则：标题 + 至少一步带预期 + 必填字段齐全', () => {
    const defs = [
        { field_key: 'owner', required: true, disabled: false },
        { field_key: 'legacy', required: true, disabled: true },
        { field_key: 'note', required: false, disabled: false },
    ];
    const full: CaseData = { ...emptyCaseData('登录'), steps: [{ sid: 's1', step: '输入账号', expected: '登录成功' }], custom_fields: { owner: 'qa' } };
    assert.equal(isCaseComplete(full, defs), true);
    assert.equal(isCaseComplete({ ...full, title: ' ' }, defs), false, '标题空');
    assert.equal(isCaseComplete({ ...full, steps: [] }, defs), false, '没有步骤');
    assert.equal(isCaseComplete({ ...full, steps: [{ sid: 's1', step: '输入账号', expected: ' ' }] }, defs), false, '步骤没有预期');
    assert.equal(isCaseComplete({ ...full, custom_fields: {} }, defs), false, '必填字段缺失；停用的必填不算');
    assert.equal(isCaseComplete({ ...full, custom_fields: {} }, []), true, '没有字段定义只看标题与步骤');
    assert.equal(isCaseComplete(emptyCaseData('新用例'), []), false, '脑图新建的默认用例保存后是草稿');
});
