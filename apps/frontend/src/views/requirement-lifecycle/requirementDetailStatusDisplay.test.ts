import assert from 'node:assert/strict';
import test from 'node:test';
import {
    resolveRequirementActiveNodeTitle,
    resolveRequirementDetailStatusLabel,
} from './requirementDetailStatusDisplay.tsx';

test('detail status uses the same server status text as the list, not a flow node title', () => {
    for (const statusText of ['需求新建', '设计中', '测试中', '预发测试中', '发布中']) {
        const requirement = { status: 'in_progress' as const, statusText };
        const label = resolveRequirementDetailStatusLabel(requirement, { currentNodeTitle: '需求方案设计' });
        assert.equal(label, statusText);
    }
});

test('detail status falls back to pending when no flow node title exists', () => {
    const label = resolveRequirementDetailStatusLabel({
        status: 'in_progress',
    });

    assert.equal(label, '待启动');
});

test('detail status keeps completed and terminated lifecycle labels', () => {
    assert.equal(resolveRequirementDetailStatusLabel({ status: 'completed', statusText: '发布中' }), '已完成');
    assert.equal(resolveRequirementDetailStatusLabel({ status: 'terminated', statusText: '设计中' }), '已终止');
});

test('active node title comes from the first active card in the flow', () => {
    const title = resolveRequirementActiveNodeTitle(
        {
            status: 'in_progress',
            cards: {
                a: { status: 'done' },
                b: { status: 'active' },
                c: { status: 'pending' },
            },
        } as never,
        [
            ['phase-1', { cards: [{ id: 'a', title: '需求提出' }, { id: 'b', title: '需求开发' }] }],
            ['phase-2', { cards: [{ id: 'c', title: '需求验收' }] }],
        ],
    );

    assert.equal(title, '需求开发');
});

test('prefers the first incomplete card over a later active card', () => {
    const title = resolveRequirementActiveNodeTitle(
        {
            status: 'in_progress',
            cards: {
                a: { status: 'pending' },
                b: { status: 'active' },
            },
        } as never,
        [
            ['phase-1', { cards: [{ id: 'a', title: '需求提出' }, { id: 'b', title: '需求开发' }] }],
        ],
    );

    assert.equal(title, '需求提出');
});

test('returns undefined when every card is done (all completed)', () => {
    const title = resolveRequirementActiveNodeTitle(
        {
            status: 'in_progress',
            cards: {
                a: { status: 'done' },
                b: { status: 'done' },
            },
        } as never,
        [
            ['phase-1', { cards: [{ id: 'a', title: '需求提出' }, { id: 'b', title: '需求开发' }] }],
        ],
    );

    assert.equal(title, undefined);
});

test('detail status label falls back to completed when every visible card is done', () => {
    const label = resolveRequirementDetailStatusLabel(
        { status: 'in_progress' },
        {
            currentNodeTitle: undefined,
            phases: [
                ['phase-1', { cards: [{ id: 'a', title: '需求提出', status: 'done' }] }],
            ],
        },
    );

    assert.equal(label, '已完成');
});

test('detail status label falls back to pending when there are no flow cards at all', () => {
    const label = resolveRequirementDetailStatusLabel(
        { status: 'in_progress' },
        { currentNodeTitle: undefined, phases: [] },
    );

    assert.equal(label, '待启动');
});

test('falls back to the first incomplete card when no card is explicitly active', () => {
    const title = resolveRequirementActiveNodeTitle(
        {
            status: 'in_progress',
            cards: {
                a: { status: 'done' },
                b: { status: 'pending' },
                c: { status: 'pending' },
            },
        } as never,
        [
            ['phase-1', { cards: [{ id: 'a', title: '需求提出' }, { id: 'b', title: '需求开发' }] }],
            ['phase-2', { cards: [{ id: 'c', title: '需求验收' }] }],
        ],
    );

    assert.equal(title, '需求开发');
});

test('reads status merged onto phase cards when cards map keys differ', () => {
    const title = resolveRequirementActiveNodeTitle(
        {
            status: 'in_progress',
            cards: {},
        } as never,
        [
            ['phase-1', {
                cards: [
                    { id: 'def-a', title: '需求提出', status: 'done' },
                    { id: 'def-b', title: '需求开发', status: 'active', cardId: 'runtime-b' },
                ],
            }],
        ],
    );

    assert.equal(title, '需求开发');
});

test('missing server status preserves the legacy node fallback', () => {
    assert.equal(resolveRequirementDetailStatusLabel({ status: 'in_progress', statusText: ' ' }, { currentNodeTitle: '需求方案设计' }), '需求方案设计');
});

test('detail status preserves suspended lifecycle label over stale status text', () => {
    assert.equal(resolveRequirementDetailStatusLabel({ status: 'suspended', statusText: '设计中' }), '挂起');
});
