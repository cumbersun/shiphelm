import assert from 'node:assert/strict';
import test from 'node:test';
import {
    collectSkippableFlowCards,
    filterSkippedFlowCards,
    filterSkippedStageTasks,
} from './flowSkipControls.ts';

const phases = [
    ['phase-a', {
        title: '阶段 A',
        phaseOrder: 1,
        cards: [
            { id: 'node-a', title: '需求文档生成' },
            { id: 'node-b', title: '逐模块测试' },
        ],
    }],
    ['phase-b', {
        title: '阶段 B',
        phaseOrder: 2,
        cards: [
            { id: 'node-c', title: 'PD 验收' },
        ],
    }],
] satisfies Array<[string, {
    title: string;
    phaseOrder: number;
    cards: Array<{ id: string; title: string }>;
}]>;

const cardStates = {
    'node-a': { canSkip: true, status: 'pending' },
    'node-b': { canSkip: true, status: 'skipped' },
    'node-c': { canSkip: false, status: 'pending' },
};

test('collects canSkip nodes for the skip control bar including skipped nodes', () => {
    assert.deepEqual(collectSkippableFlowCards(phases, cardStates), [
        { id: 'node-a', title: '需求文档生成', status: 'pending' },
        { id: 'node-b', title: '逐模块测试', status: 'skipped' },
    ]);
});

test('filters tasks by their owning node and reveals them again when stages are restored', () => {
    const cards = {
        design: { status: 'done', nodeId: 'design-node' },
        test: { status: 'skipped', requirementNodeId: 'test-node' },
        acceptance: { status: 'pending', nodeId: 'acceptance-node' },
        followup: { status: 'done' },
    } as const;
    const tasks = [
        { id: 'design', requirementNodeId: 'design-node' },
        { id: 'test', requirementNodeId: 'test-node' },
        { id: 'old-test', requirementNodeId: '', extra: { cardId: 'test' } },
        { id: 'local', requirementNodeId: 'acceptance-node', nodeCode: 'test' },
        { id: 'followup', requirementNodeId: '', nodeCode: 'followup' },
        { id: 'unassigned', requirementNodeId: '' },
    ];

    assert.deepEqual(
        filterSkippedStageTasks(tasks, cards, ['design', 'test']).map(task => task.id),
        ['local', 'followup', 'unassigned'],
    );
    assert.deepEqual(filterSkippedStageTasks(tasks, {
        ...cards,
        test: { ...cards.test, status: 'pending' },
    }), tasks);
});

test('hides skipped canSkip nodes from the flow while keeping other nodes visible', () => {
    const filtered = filterSkippedFlowCards(phases, cardStates);

    assert.deepEqual(
        filtered.map(([, phase]) => phase.cards.map((card) => card.id)),
        [['node-a'], ['node-c']],
    );
});

test('hides a group-skipped card even when it has no individual skip control', () => {
    const grouped = filterSkippedFlowCards(phases, cardStates, ['node-c']);
    assert.deepEqual(grouped.flatMap(([, phase]) => phase.cards.map((card) => card.id)), ['node-a']);

    const restored = filterSkippedFlowCards(phases, cardStates);
    assert.deepEqual(restored.flatMap(([, phase]) => phase.cards.map((card) => card.id)), ['node-a', 'node-c']);
});

test('hides previously completed development cards alongside skipped cards and keeps manual follow-up visible', () => {
    const flow = [
        ['design', { cards: [{ id: 'design', title: '需求设计' }, { id: 'followup', title: '进行中' }] }],
        ['test', { cards: [{ id: 'test', title: '测试验证' }] }],
        ['release', { cards: [{ id: 'release', title: '生产发布' }] }],
    ] as const;
    const cards = { design: { status: 'done' }, followup: { status: 'active' }, test: { status: 'skipped' }, release: { status: 'pending' } };
    const grouped = filterSkippedFlowCards(flow, cards, ['design', 'test']);
    assert.deepEqual(grouped.flatMap(([, phase]) => phase.cards.map(card => card.title)), ['进行中', '生产发布']);
    const restored = filterSkippedFlowCards(flow, { ...cards, followup: { status: 'skipped', canSkip: true }, test: { status: 'pending' } });
    assert.deepEqual(restored.flatMap(([, phase]) => phase.cards.map(card => card.title)), ['需求设计', '测试验证', '生产发布']);
    assert.equal(cards.design.status, 'done');
});
