import assert from 'node:assert/strict';
import test from 'node:test';
import type { CaseGraphCase, CaseGraphResponse, CaseSetItem } from '../../api/testCase.js';
import {
    buildCaseMindmap,
    buildCaseMindNode,
    buildCaseTopic,
    CASE_MIND_ROOT_ID,
    findCaseByNodeId,
    findNodeAncestorIds,
    searchCaseMindNodes,
    type CaseMindNode,
} from './caseGraph.js';

function makeSet(): CaseSetItem {
    return {
        id: 'set-1',
        space_id: 'space-1',
        business_id: 'biz-1',
        module_id: 'mod-1',
        catalog_type: 'REQUIREMENT',
        name: '登录用例集',
        status: 'ACTIVE',
        effective_review_status: 'NONE',
        active_case_count: 3,
        approved_effective_count: 0,
        head_version: 2,
        commit_seq: 10,
        last_published_commit_seq: 8,
        has_unpublished_changes: true,
        version: 5,
        updated_at: '2026-10-20T00:00:00Z',
    };
}

function makeCase(overrides: Partial<CaseGraphCase> & { id: string; sort_key: string }): CaseGraphCase {
    return {
        display_no: 1,
        data: {
            title: '标题',
            precondition: '',
            test_object: '',
            test_type: '',
            level: 'P1',
            steps: [],
            custom_fields: {},
            tags: [],
        },
        lifecycle: 'ACTIVE',
        review_state: 'NONE',
        effective_review_state: 'NONE',
        case_version: 1,
        content_hash: 'h',
        group_id: undefined,
        ...overrides,
    };
}

function makeGraph(): CaseGraphResponse {
    return {
        set: makeSet(),
        view: 'working',
        version: 0,
        groups: [
            { id: 'g2', name: '子分组', parent_id: 'g1', sort_key: 'b' },
            { id: 'g1', name: '登录', sort_key: 'a' },
            { id: 'g3', name: '注册', sort_key: 'c' },
        ],
        cases: [
            makeCase({ id: 'c2', sort_key: 'b', group_id: 'g2', display_no: 2, lifecycle: 'DRAFT' }),
            makeCase({ id: 'c1', sort_key: 'a', group_id: 'g2', display_no: 1 }),
            makeCase({ id: 'c3', sort_key: 'c', display_no: 3, lifecycle: 'DEPRECATED' }),
        ],
    };
}

test('builds root=set name, groups as tree, cases as leaves with display_no prefix', () => {
    const model = buildCaseMindmap(makeGraph());
    assert.equal(model.nodeData.id, CASE_MIND_ROOT_ID);
    assert.equal(model.nodeData.topic, '登录用例集');
    assert.equal(model.groupCount, 3);
    assert.equal(model.caseCount, 3);

    // 顶层：g1、g3 两个分组（按 sort_key 排序）+ 无分组用例 c3
    const topIds = (model.nodeData.children ?? []).map((node) => node.id);
    assert.deepEqual(topIds, ['g__g1', 'g__g3', 'c__c3']);

    const g1 = model.nodeData.children![0];
    assert.equal(g1.children?.[0]?.id, 'g__g2');
    const g2 = g1.children![0];
    assert.deepEqual((g2.children ?? []).map((node) => node.topic), ['#1 标题', '#2 标题']);
});

test('collapses groups that directly contain cases by default', () => {
    const model = buildCaseMindmap(makeGraph());
    const g1 = model.nodeData.children![0];
    const g2 = g1.children![0];
    assert.equal(g1.expanded, true);
    assert.equal(g2.expanded, false);

    const expandedModel = buildCaseMindmap(makeGraph(), false);
    assert.equal(expandedModel.nodeData.children![0].children![0].expanded, true);
});

test('dims DRAFT cases and strikes through DEPRECATED cases with escaped HTML', () => {
    const graph = makeGraph();
    graph.cases.push(makeCase({
        id: 'c4',
        sort_key: 'd',
        display_no: 4,
        lifecycle: 'DEPRECATED',
        data: {
            title: '<b>注入</b>',
            precondition: '',
            test_object: '',
            test_type: '',
            level: '',
            steps: [],
            custom_fields: {},
            tags: [],
        },
    }));
    const model = buildCaseMindmap(graph);
    const byId = new Map<string, { style?: { color?: string }; dangerouslySetInnerHTML?: string }>();
    const walk = (node: { id: string; children?: unknown[] }) => {
        byId.set(node.id, node as never);
        for (const child of (node.children ?? []) as { id: string; children?: unknown[] }[]) walk(child);
    };
    walk(model.nodeData);

    const draft = byId.get('c__c2')!;
    assert.ok(draft.style?.color);
    assert.ok(!draft.dangerouslySetInnerHTML?.includes('line-through'), 'DRAFT 只变灰，不划线');

    const deprecated = byId.get('c__c4')!;
    assert.ok(deprecated.dangerouslySetInnerHTML?.includes('line-through'));
    assert.ok(deprecated.dangerouslySetInnerHTML?.includes('&lt;b&gt;'));
    assert.ok(!deprecated.dangerouslySetInnerHTML?.includes('<b>'));
});

test('attaches orphan groups and cases to the root defensively', () => {
    const graph = makeGraph();
    graph.groups.push({ id: 'g9', name: '孤儿分组', parent_id: 'missing', sort_key: 'z' });
    graph.cases.push(makeCase({ id: 'c9', sort_key: 'z', group_id: 'missing-group', display_no: 9 }));
    const model = buildCaseMindmap(graph);
    const topIds = (model.nodeData.children ?? []).map((node) => node.id);
    assert.ok(topIds.includes('g__g9'));
    assert.ok(topIds.includes('c__c9'));
});

test('findCaseByNodeId resolves cases only', () => {
    const model = buildCaseMindmap(makeGraph());
    assert.equal(findCaseByNodeId(model, 'c__c1')?.id, 'c1');
    assert.equal(findCaseByNodeId(model, 'g__g1'), undefined);
    assert.equal(findCaseByNodeId(model, CASE_MIND_ROOT_ID), undefined);
});

test('buildCaseTopic prefixes display_no, skips prefix for temp cases (display_no<=0)', () => {
    assert.equal(buildCaseTopic(makeCase({ id: 'x', sort_key: 'a', display_no: 12 })), '#12 标题');
    assert.equal(buildCaseTopic(makeCase({ id: 'tmp', sort_key: 'z', display_no: 0 })), '标题');
    assert.equal(buildCaseTopic(makeCase({ id: 'x', sort_key: 'a', display_no: 12 }), false), '标题');
});

test('md 真源集合（doc_key 非空）的用例节点不带「#序号」前缀', () => {
    const graph = makeGraph();
    graph.set = { ...graph.set, doc_key: 'MM-登录-ui-20261102-a1b2' };
    const model = buildCaseMindmap(graph);
    const g2 = model.nodeData.children![0].children![0];
    assert.deepEqual((g2.children ?? []).map((node) => node.topic), ['标题', '标题']);
    assert.equal(findCaseByNodeId(model, 'c__c1')?.display_no, 1, '编号仍保留在数据里，只是不显示');
});

test('adds review-state dot badges (IN_REVIEW/NEED_FIX/APPROVED), combined with deprecated strike-through', () => {
    const graph = makeGraph();
    graph.cases = [
        makeCase({ id: 'r1', sort_key: 'a', display_no: 1, effective_review_state: 'IN_REVIEW' }),
        makeCase({ id: 'r2', sort_key: 'b', display_no: 2, effective_review_state: 'NEED_FIX' }),
        makeCase({ id: 'r3', sort_key: 'c', display_no: 3, effective_review_state: 'APPROVED', lifecycle: 'DEPRECATED' }),
        makeCase({ id: 'r4', sort_key: 'd', display_no: 4 }),
    ];
    const model = buildCaseMindmap(graph, false);
    const byId = new Map<string, { dangerouslySetInnerHTML?: string }>();
    const walk = (node: { id: string; children?: unknown[] }) => {
        byId.set(node.id, node as never);
        for (const child of (node.children ?? []) as { id: string; children?: unknown[] }[]) walk(child);
    };
    walk(model.nodeData);

    assert.ok(byId.get('c__r1')!.dangerouslySetInnerHTML?.includes('--color-function-info'));
    assert.ok(byId.get('c__r2')!.dangerouslySetInnerHTML?.includes('--color-function-warning'));
    const approved = byId.get('c__r3')!.dangerouslySetInnerHTML;
    assert.ok(approved?.includes('--color-function-success'));
    assert.ok(approved?.includes('line-through'), '废弃删除线与角标可同时存在');
    assert.ok(!byId.get('c__r4')!.dangerouslySetInnerHTML?.includes('border-radius:50%'), 'NONE 不加角标');
});

test('buildCaseMindNode 的等级/类型徽标一律并入 HTML、放标题上方一行，不混用画在标题下方的原生 tags', () => {
    const plain = buildCaseMindNode(makeCase({
        id: 'b1',
        sort_key: 'a',
        display_no: 1,
        data: { title: '标题', precondition: '', test_object: '', test_type: '功能', level: 'P1', steps: [], custom_fields: {}, tags: [] },
    }));
    assert.equal(plain.tags, undefined, '不再用原生 tags');
    const html = plain.dangerouslySetInnerHTML ?? '';
    assert.ok(html.includes('>P1<') && html.includes('>功能<'), '徽标并入 HTML');
    assert.ok(html.indexOf('>功能<') < html.indexOf('<div>#1 标题</div>'), '徽标行在标题上方');
    assert.equal(plain.topic, '#1 标题', '徽标不污染 topic 文本');

    const dotted = buildCaseMindNode(makeCase({ id: 'b2', sort_key: 'b', display_no: 2, effective_review_state: 'IN_REVIEW' }));
    assert.equal(dotted.tags, undefined, 'HTML 节点不再设原生 tags');
    assert.ok(dotted.dangerouslySetInnerHTML?.includes('>P1<'), '等级徽标并入 HTML');

    const noBadge = buildCaseMindNode(makeCase({
        id: 'b3',
        sort_key: 'c',
        display_no: 3,
        data: { title: '标题', precondition: '', test_object: '', test_type: '', level: '', steps: [], custom_fields: {}, tags: [] },
    }));
    assert.equal(noBadge.tags, undefined);
    assert.equal(noBadge.dangerouslySetInnerHTML, undefined, '没有徽标/状态/角标的节点仍是纯文本');
});

test('findNodeAncestorIds returns group chain (excluding root and self)', () => {
    const model = buildCaseMindmap(makeGraph());
    assert.deepEqual(findNodeAncestorIds(model, 'c__c1'), ['g__g1', 'g__g2']);
    assert.deepEqual(findNodeAncestorIds(model, 'g__g2'), ['g__g1']);
    assert.deepEqual(findNodeAncestorIds(model, 'c__c3'), []);
    assert.deepEqual(findNodeAncestorIds(model, 'missing'), []);
});

test('searchCaseMindNodes matches groups and cases case-insensitively in tree order', () => {
    const graph = makeGraph();
    graph.cases.push(makeCase({
        id: 'c8',
        sort_key: 'x',
        display_no: 8,
        group_id: 'g3',
        data: { title: 'Login OK', precondition: '', test_object: '', test_type: '', level: '', steps: [], custom_fields: {}, tags: [] },
    }));
    const model = buildCaseMindmap(graph);
    assert.deepEqual(searchCaseMindNodes(model, '登录').map((hit) => hit.nodeId), ['g__g1']);
    assert.deepEqual(searchCaseMindNodes(model, 'login').map((hit) => hit.nodeId), ['c__c8']);
    // 用例 topic 带 #编号 前缀，可按编号检索
    assert.deepEqual(searchCaseMindNodes(model, '#2').map((hit) => hit.nodeId), ['c__c2']);
    assert.deepEqual(searchCaseMindNodes(model, '  '), []);
    assert.deepEqual(searchCaseMindNodes(model, '登录用例集'), [], '根节点不参与搜索');
});

test('renders group descriptions as a muted read-only note node with one child per line', () => {
    const set = makeSet();
    const graph: CaseGraphResponse = {
        set,
        view: 'markdown',
        version: 1,
        groups: [
            { id: 'g1', name: 'GET /balance', sort_key: '000001', description: '这是个什么接口\n\n- 前提一\n1. 前提二' },
            { id: 'g1-1', parent_id: 'g1', name: '正向', sort_key: '000001' },
        ],
        cases: [],
    };
    const model = buildCaseMindmap(graph, true, { descriptionLabel: '接口前提' });
    const group = model.nodeData.children![0];
    const note = group.children![0];
    assert.equal(note.id, 'd__g1');
    assert.equal(note.topic, '接口前提');
    assert.deepEqual(note.children!.map((child) => child.topic), ['这是个什么接口', '前提一', '前提二']);
    assert.equal(note.style?.color, group.children![1].style?.color ?? note.style?.color);
    assert.deepEqual(model.metaById.get('d__g1'), { kind: 'note', groupId: 'g1' });
    assert.deepEqual(model.metaById.get('d__g1__1'), { kind: 'note', groupId: 'g1' });
    assert.equal(findCaseByNodeId(model, 'd__g1'), undefined);
    assert.equal(group.children![1].id, 'g__g1-1');
    // 没有说明的分组不生成说明节点。
    assert.equal(group.children![1].children!.length, 0);
});

test('md 集合挂字段子节点：前置条件 / 操作→期望，回写坐标照 qc-infra', () => {
    const graph = makeGraph();
    graph.set = { ...graph.set, doc_key: 'MM-x' };
    graph.cases = [makeCase({
        id: 'c1', sort_key: 'a', group_id: 'g1', display_no: 1,
        raw: '**优先级**: P1\n**前置条件**: 已登录\n**测试步骤**:\n1. 打开 <!-- AS01 -->\n2. 查找\n**预期结果**:\n1. 打开成功\n2. ',
    })];
    const model = buildCaseMindmap(graph, true, { detailNodes: true, dialect: 'case_design' });
    const caseNode = model.nodeData.children![0].children!.find((n) => n.id === 'c__c1')!;
    assert.ok(caseNode);
    assert.equal(caseNode.expanded, false, '用例默认折叠子层');
    assert.deepEqual(caseNode.children!.map((n) => [n.id, n.topic, n.tags]), [
        ['f__c1__pre', '已登录', ['前置条件']],
        ['f__c1__s0', '打开', ['操作 #1']],
        ['f__c1__s1', '查找', ['操作 #2']],
    ]);
    assert.deepEqual(caseNode.children![1].children!.map((n) => [n.id, n.topic]), [['f__c1__x0', '打开成功']]);
    assert.equal(caseNode.children![2].children![0].topic, '（无）', '分列模板的空预期也给节点');
    const meta = model.metaById.get('f__c1__x1');
    assert.deepEqual(meta, { kind: 'field', caseId: 'c1', mark: { field: '预期结果', stepIndex: 1, part: 'row' }, label: '期望结果' });
    assert.equal(model.caseCount, 1);
});

test('筛选放行集：只画放行用例，子树无可见用例的分组整枝剪掉；分组强制展开', () => {
    const model = buildCaseMindmap(makeGraph(), true, { visibleCaseIds: new Set(['c3']) });
    assert.deepEqual((model.nodeData.children ?? []).map((n) => n.id), ['c__c3'], 'g1/g2/g3 都没有可见用例');
    assert.equal(model.caseCount, 1);
    assert.equal(model.metaById.has('g__g1'), false);
    const forced = buildCaseMindmap(makeGraph(), true, { visibleCaseIds: new Set(['c1']), forceExpandGroups: true });
    assert.deepEqual((forced.nodeData.children ?? []).map((n) => n.id), ['g__g1']);
    assert.equal(forced.nodeData.children![0].expanded, true);
    assert.equal(forced.nodeData.children![0].children![0].expanded, true);
});

test('展开记忆优先于默认折叠；强制展开分组时记忆不压过分组', () => {
    const memory = new Map([['g__g2', true], ['g__g1', false]]);
    const model = buildCaseMindmap(makeGraph(), true, { expandedById: memory });
    assert.equal(model.nodeData.children![0].expanded, false);
    assert.equal(model.nodeData.children![0].children![0].expanded, true);
    const forced = buildCaseMindmap(makeGraph(), true, { expandedById: memory, forceExpandGroups: true });
    assert.equal(forced.nodeData.children![0].expanded, true);
});

test('用例节点：优先级归档徽标 + 状态 pill', () => {
    const node = buildCaseMindNode(makeCase({
        id: 's', sort_key: 's', display_no: 4,
        data: { ...makeCase({ id: 'x', sort_key: 'x' }).data, level: 'P0（核心链路）', custom_fields: { 用例状态: '✅ 通过' } },
    }));
    assert.ok(node.dangerouslySetInnerHTML?.includes('>P0<'), '只显示档位');
    assert.ok(node.dangerouslySetInnerHTML?.includes('✅ 通过'));
    assert.ok(node.dangerouslySetInnerHTML?.includes('#16a34a'));
    const plain = buildCaseMindNode(makeCase({ id: 'p', sort_key: 'p', display_no: 5, data: { ...makeCase({ id: 'x', sort_key: 'x' }).data, level: 'p2' } }));
    assert.equal(plain.tags, undefined);
    assert.ok(plain.dangerouslySetInnerHTML?.includes('>P2<'), '没标状态也走同一套 HTML 徽标行');
});

test('buildCaseMindNode：普通集合的 DRAFT 用例加「草稿」徽标（传 draftLabel 才加；md 集合不传、不加）', () => {
    const plainData = { ...makeCase({ id: 'x', sort_key: 'x' }).data, level: '' };
    const draft = buildCaseMindNode(makeCase({ id: 'd1', sort_key: 'a', lifecycle: 'DRAFT', data: plainData }), true, '草稿');
    assert.ok(draft.dangerouslySetInnerHTML?.includes('>草稿<'), '草稿徽标并入 HTML、放标题上方');
    assert.ok(draft.style?.color, '仍灰显');
    const active = buildCaseMindNode(makeCase({ id: 'd2', sort_key: 'b', data: plainData }), true, '草稿');
    assert.equal(active.dangerouslySetInnerHTML, undefined, 'ACTIVE 且无徽标仍是纯文本');
    const noLabel = buildCaseMindNode(makeCase({ id: 'd3', sort_key: 'c', lifecycle: 'DRAFT', data: plainData }), false);
    assert.equal(noLabel.dangerouslySetInnerHTML, undefined, '不传 draftLabel（md 集合）不加徽标');

    const model = buildCaseMindmap(makeGraph(), true, { draftLabel: '草稿' });
    const byId = new Map<string, CaseMindNode>();
    const walk = (node: CaseMindNode) => {
        byId.set(node.id, node);
        for (const child of node.children ?? []) walk(child);
    };
    walk(model.nodeData);
    assert.ok(byId.get('c__c2')!.dangerouslySetInnerHTML?.includes('>草稿<'), 'DRAFT 用例带草稿徽标');
    assert.ok(!byId.get('c__c1')!.dangerouslySetInnerHTML?.includes('>草稿<'), 'ACTIVE 用例不带');
});

test('进行中评审的本轮标记画成节点角标色：通过绿 / 待修复橙 / 疑问黄，优先于 effective 状态色', () => {
    const inReview = (id: string) => makeCase({ id, sort_key: id, effective_review_state: 'IN_REVIEW' });
    const pass = buildCaseMindNode(inReview('m1'), true, undefined, 'PASS').dangerouslySetInnerHTML ?? '';
    const needFix = buildCaseMindNode(inReview('m2'), true, undefined, 'NEED_FIX').dangerouslySetInnerHTML ?? '';
    const question = buildCaseMindNode(inReview('m3'), true, undefined, 'QUESTION').dangerouslySetInnerHTML ?? '';
    const unmarked = buildCaseMindNode(inReview('m4'), true).dangerouslySetInnerHTML ?? '';
    assert.ok(pass.includes('--color-function-success'), '通过 → 绿');
    assert.ok(needFix.includes('--color-function-warning'), '待修复 → 橙');
    assert.ok(question.includes('--color-function-caution'), '疑问 → 黄');
    assert.ok(unmarked.includes('--color-function-info'), '未标记 → 评审中蓝');

    const model = buildCaseMindmap(makeGraph(), true, { reviewMarks: new Map([['c1', 'PASS']]) });
    const byId = new Map<string, CaseMindNode>();
    const walk = (node: CaseMindNode) => {
        byId.set(node.id, node);
        for (const child of node.children ?? []) walk(child);
    };
    walk(model.nodeData);
    assert.ok(byId.get('c__c1')!.dangerouslySetInnerHTML?.includes('--color-function-success'), 'buildCaseMindmap 透传 reviewMarks');
    assert.ok(!byId.get('c__c2')!.dangerouslySetInnerHTML?.includes('--color-function-success'), '没标记的不受影响');
});
