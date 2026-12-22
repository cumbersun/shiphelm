import { test } from 'node:test';
import assert from 'node:assert/strict';
import type { Requirement, WorkItem } from '@/types/requirementWorkflow';
import { advanceError, canOperate, createState, eligibleTask, infoErrors, materialKey, materials, reachable, restoreState, transition, type Action, type Material, type StepID, type WorkflowState } from './model';
import { mockResult, seedFromRequirement } from './mock';
const info = { title: '测试方案', description: '完善设计流程', proposer: '测试经办人', date: '2026-10-15', priority: 'P2', module: 'Workflow', clients: 'web', complexity: 'L2', category: 'AI/网关/成本中心/内部工具', project: '测试项目', business: '研发' };
function run(state: WorkflowState, id: StepID) {
    const started = transition(state, { type: 'send', id, text: '开始', now: 100, runID: `${id}-${state.nodes[id].revision}` });
    return transition(started, { type: 'finish', id, runID: started.nodes[id].active!.id, result: mockResult(started, id, '补充'), now: 300 });
}
export function upTo(step: StepID) {
    let state = run(createState(info), 'info'); if (step === 'info') return state;
    state = run(transition(state, { type: 'advance' }), 'context');
    state = transition(state, { type: 'reference', id: 'guide', read: 'ready' }); if (step === 'context') return state;
    state = run(transition(state, { type: 'advance' }), 'solution');
    if (step === 'solution') return state;
    state = run(transition(state, { type: 'advance' }), 'collaboration');
    for (const key of ['宣发', 'SEO 验收', '风控验收', '安全验收']) state = transition(state, { type: 'collaboration', key, value: ['否'] });
    state = transition(state, { type: 'collaboration', key: 'TS 通知形式', value: ['不需要'] });
    state = transition(state, { type: 'collaboration', key: 'GatePay 对外变更', value: ['不涉及'] });
    return step === 'collaboration' ? state : transition(state, { type: 'advance' });
}
test('eligibility is limited to PD design tasks; access requires assignee and requirement PD', () => {
    const task = { nodeCode: 'research_1', roleKey: 'PD', assigneeUserId: 'u' } as WorkItem;
    const req = { participants: { PD: ['u'] } } as Requirement;
    assert.equal(eligibleTask(task), true); assert.equal(eligibleTask({ ...task, roleKey: 'UI' }), false);
    assert.equal(eligibleTask({ ...task, taskKind: 'operation' }), false); assert.equal(eligibleTask({ ...task, workItemType: 'review' }), false);
    assert.equal(eligibleTask({ ...task, nodeCode: 'review_1' }), false); assert.equal(eligibleTask({ ...task, taskSubType: 'review' }), false);
    assert.equal(canOperate(req, task, 'u'), true); assert.equal(canOperate(req, task, 'other'), false);
    assert.equal(canOperate({ ...req, members: [{ roleKey: 'DEV', users: [{ userId: 'u' }] }] }, task, 'u'), false);
});
test('first opening never executes, future steps are locked and basic fields must be reviewed', () => {
    const state = createState(info); assert.equal(state.nodes.info.active, undefined); assert.equal(reachable(state, 'solution'), false);
    assert.equal(transition(state, { type: 'select', id: 'solution' }).selected, 'info');
    assert.equal(transition(state, { type: 'send', id: 'delivery', text: 'start', now: 1, runID: 'r' }), state);
    assert.match(advanceError(state), /执行核对/); assert.ok(infoErrors({ ...info, date: '' }).date); assert.equal(advanceError(upTo('info')), '');
});
test('seed accepts seconds and milliseconds without inventing missing facts', () => {
    const req = { ...info, id: 'r', proposedAt: 1792022400, infoReviewClientTypes: [] } as unknown as Requirement;
    assert.match(seedFromRequirement(req).info.date, /^2026-/);
    assert.equal(seedFromRequirement({ ...req, proposedAt: req.proposedAt! * 1000 }).info.date, seedFromRequirement(req).info.date);
    assert.equal(seedFromRequirement({ ...req, proposedAt: null }).info.date, '');
});
test('adopting a suggestion keeps review valid; manual editing invalidates it', () => {
    let state = upTo('info'); state.suggestions.priority = 'P1';
    state = transition(state, { type: 'info', key: 'priority', value: 'P1', adopt: true }); assert.equal(advanceError(state), '');
    state = transition(state, { type: 'info', key: 'title', value: '修改名称' }); assert.match(advanceError(state), /执行核对/);
});
test('late result cannot overwrite fields edited during execution', () => {
    let state = transition(createState(info), { type: 'send', id: 'info', text: '核对', now: 1, runID: 'r' });
    state = transition(state, { type: 'info', key: 'title', value: '人工新内容' });
    state = transition(state, { type: 'finish', id: 'info', runID: 'r', result: { text: '旧结果', suggestions: { title: '过期' } }, now: 2 });
    assert.equal(state.info.title, '人工新内容'); assert.deepEqual(state.suggestions, {}); assert.equal(state.nodes.info.status, 'stale');
});
test('drafts, reading positions and queues belong to their original nodes', () => {
    let state = upTo('context');
    for (const action of [{ type: 'draft', id: 'info', text: '信息草稿' }, { type: 'draft', id: 'context', text: '资料草稿' }, { type: 'reading', id: 'info', scroll: 123, atLatest: false }, { type: 'pause', id: 'info', paused: true }, { type: 'send', id: 'info', text: '待处理', runID: 'queue', now: 10 }] as Action[]) state = transition(state, action);
    assert.equal(state.nodes.context.draft, '资料草稿'); assert.equal(state.nodes.info.scroll, 123); assert.equal(state.nodes.info.queue.length, 1); assert.equal(state.nodes.context.queue.length, 0);
});
test('running or queued work blocks advance; stop preserves partial output and queue', () => {
    let state = transition(upTo('info'), { type: 'send', id: 'info', text: '修改', now: 2, runID: 'r' });
    state = transition(state, { type: 'stream', id: 'info', runID: 'r', text: '已生成的部分' });
    state = transition(state, { type: 'send', id: 'info', text: '后续补充', now: 3, runID: 'q' }); assert.match(advanceError(state), /等待当前执行/);
    state = transition(state, { type: 'stop', id: 'info', now: 4 }); assert.equal(state.nodes.info.queue.length, 1); assert.equal(state.nodes.info.paused, true);
    assert.match(advanceError(state), /排队消息/); assert.equal(state.nodes.info.messages[state.nodes.info.messages.length - 1].text, '已生成的部分');
    assert.equal(transition(state, { type: 'finish', id: 'info', runID: 'r', result: { text: 'late' }, now: 5 }), state);
});
test('re-search preserves manual sources and exclusions', () => {
    let state = transition(upTo('context'), { type: 'reference', id: 'history', excluded: true });
    state = transition(state, { type: 'add-reference', material: { ...state.references[0], id: 'manual', origin: 'manual' } });
    state = run(state, 'context');
    assert.ok(state.references.some((m) => m.id === 'manual')); assert.equal(state.references.find((m) => m.id === 'history')?.excluded, true);
});
test('context can advance with failed or unread documents but only ready included documents become sources', () => {
    let state = transition(upTo('context'), { type: 'reference', id: 'history', excluded: true });
    state = transition(state, { type: 'reference', id: 'guide', read: 'failed' });
    state = transition(state, { type: 'add-reference', material: { ...state.references[0], id: 'link', read: 'unread', body: '', url: 'https://example.com' } });
    assert.equal(advanceError(state), '');
    state = run(transition(state, { type: 'advance' }), 'solution');
    assert.deepEqual(state.artifacts.find((m) => m.id === 'prd')?.sources?.map((m) => m.id), ['rule']);
    assert.deepEqual(materials(state).filter((m) => m.group === 'reference').map((m) => m.id), ['rule']);
    assert.equal(advanceError(state), ''); assert.equal(transition(state, { type: 'advance' }).selected, 'collaboration');
});
test('context still requires a completed retrieval, while an empty result needs no extra acknowledgement', () => {
    let state = transition(upTo('info'), { type: 'advance' });
    assert.match(advanceError(state), /请先检索上下文/);
    state = transition(state, { type: 'send', id: 'context', text: '检索', runID: 'empty', now: 1 });
    state = transition(state, { type: 'finish', id: 'context', runID: 'empty', result: { text: '暂无资料', references: [] }, now: 2 });
    assert.equal(advanceError(state), '');
    state = transition(state, { type: 'advance' }); assert.equal(state.selected, 'solution');
    assert.match(advanceError(state), /请先生成需求方案/);
    state = run(state, 'solution'); assert.equal(advanceError(state), '');
    assert.deepEqual(state.artifacts.find((m) => m.id === 'prd')?.sources, []);
});
test('five-step completion defaults to only confirmed PRD and is idempotent', () => {
    let state = upTo('delivery'); assert.equal(state.selected, 'delivery'); assert.deepEqual(state.selectedMaterials, ['prd@1']); assert.equal(advanceError(state), '');
    state = transition(state, { type: 'deliver', now: 1000 }); assert.equal(state.completed, true); assert.deepEqual(state.history[0].materials.map(materialKey), ['prd@1']);
    state = transition(state, { type: 'deliver', now: 1001 }); assert.equal(state.history.length, 1);
});
test('PRD edits preserve previous versions and invalidate downstream confirmation', () => {
    let state = upTo('delivery'); const old = state.artifacts.find((m) => m.id === 'prd')!;
    state = transition(state, { type: 'edit-material', id: 'prd', version: state.artifacts.find((m) => m.id === 'prd')!.version, text: `${old.body}\n补充验收` }); const next = state.artifacts.find((m) => m.id === 'prd')!;
    assert.equal(next.version, 2); assert.equal(next.versions?.[0].body, old.body); assert.equal(state.nodes.collaboration.status, 'stale'); assert.match(advanceError(state, 'delivery'), /前序/); assert.ok(state.artifacts.some((m) => m.id === 'prototype'));
});
test('collaboration changes do not regenerate PRD; TS none is mutually exclusive', () => {
    let state = upTo('delivery'); const old = state.artifacts.find((m) => m.id === 'prd')!;
    state = transition(state, { type: 'collaboration', key: 'TS 通知形式', value: ['不需要', '公告'] }); assert.deepEqual(state.collaboration['TS 通知形式'], ['不需要']); assert.deepEqual(state.artifacts.find((m) => m.id === 'prd'), old);
});
test('new rounds start at solution and keep immutable history', () => {
    let state = transition(upTo('delivery'), { type: 'deliver', now: 1 }); const old = structuredClone(state.history);
    state = transition(state, { type: 'new-round' }); assert.equal(state.selected, 'solution'); assert.equal(state.round, 2);
    state = transition(state, { type: 'edit-material', id: 'prd', version: state.artifacts.find((m) => m.id === 'prd')!.version, text: '新的方案正文' }); assert.deepEqual(state.history, old);
});
test('zero-material delivery needs second confirmation and never deletes old history', () => {
    let state = upTo('delivery'); state.selectedMaterials = []; state.history = [{ round: 0, at: '2026-10-01', materials: [state.artifacts[0]], collaboration: {}, manual: false }];
    state = transition(state, { type: 'deliver', now: 1 }); assert.equal(state.completed, false);
    state = transition(state, { type: 'deliver', now: 1, zeroConfirmed: true }); assert.equal(state.history.length, 2); assert.equal(state.history[0].materials.length, 1); assert.equal(state.history[1].materials.length, 0);
});
test('manual path skips unexecuted AI steps and still requires collaboration', () => {
    const file: Material = { id: 'file', name: '方案.md', version: 1, format: 'markdown', body: '# 手工方案', group: 'output', origin: 'manual', read: 'ready' };
    let state = transition(createState(info), { type: 'manual', files: [file] }); assert.equal(state.selected, 'collaboration'); assert.equal(state.nodes.info.status, 'skipped'); assert.deepEqual(state.selectedMaterials, []); assert.match(advanceError(state), /六项/);
    state = transition(state, { type: 'advance' }); assert.equal(state.selected, 'collaboration'); assert.equal(state.completed, false);
});
test('refresh preserves active output and pauses queue without redispatch', () => {
    let state = transition(createState(info), { type: 'send', id: 'info', text: '核对', now: 1, runID: 'r' }); state = transition(state, { type: 'send', id: 'info', text: '队列', now: 2, runID: 'q' });
    const restored = restoreState(state); assert.equal(restored.nodes.info.active, undefined); assert.equal(restored.nodes.info.status, 'interrupted'); assert.equal(restored.nodes.info.queue.length, 1); assert.equal(restored.nodes.info.paused, true);
});
test('restoring legacy confirmation records removes obsolete blockers without losing preview content', () => {
    for (const step of ['context', 'solution'] as const) {
        const previous = upTo(step);
        previous.nodes[step].draft = '保留草稿';
        const restored = restoreState(Object.assign(structuredClone(previous), {
            conflicts: [{ id: 'delivery-rule', choice: '' }], decisions: [{ id: 'incomplete-source', choice: '' }], acceptMissing: false,
            error: step === 'context' ? '请先处理资料中的规则差异；排除资料不会自动解决差异。' : '请先确认方案中的待决事项。',
        }));
        assert.deepEqual(restored, previous);
        assert.equal(advanceError(restored), '');
        assert.equal(transition(restored, { type: 'advance' }).selected, step === 'context' ? 'solution' : 'collaboration');
    }
});
test('an earlier confirmed node with unsent queued work blocks final delivery', () => {
    let state = upTo('delivery'); state = transition(state, { type: 'pause', id: 'info', paused: true }); state = transition(state, { type: 'send', id: 'info', text: '待核对', now: 5, runID: 'q' });
    assert.match(advanceError(state, 'delivery'), /前序步骤/); state = transition(state, { type: 'deliver', now: 6 }); assert.equal(state.completed, false);
});
test('switching to manual delivery preserves execution facts rather than labelling completed output unexecuted', () => {
    let state = createState({}); state.nodes.solution.status = 'waiting'; state.nodes.solution.messages = [{ id: 'reply', role: 'assistant', text: 'existing output', at: '2026-10-15' }];
    state = transition(state, { type: 'manual', files: [{ id: 'manual', name: '方案链接', url: 'https://example.com', version: 1, body: '', format: 'link', group: 'output', origin: 'manual', read: 'unread' }] });
    assert.equal(state.nodes.solution.status, 'bypassed'); assert.equal(state.nodes.info.status, 'skipped'); assert.equal(state.nodes.solution.messages[0].text, 'existing output');
});
test('a new manual round can continue without needing an AI-generated PRD', () => {
    const state = createState({}); state.manual = true; state.completed = true;
    const next = transition(state, { type: 'new-round' });
    assert.equal(next.selected, 'collaboration'); assert.match(advanceError(next), /六项/); assert.equal(next.nodes.collaboration.active, undefined);
});

test('editing targets the selected document, snapshots its sources and rejects stale saves', () => {
    let state = upTo('solution');
    const document: Material = { ...state.artifacts[0], id: 'another-document', name: '验收说明.md', nodeId: 'solution', version: 1 };
    state.artifacts.push(document);
    const before = structuredClone(document);
    const order = state.artifacts.map((m) => m.id);
    const unchanged = state.artifacts.find((m) => m.id === 'prd')!.body;
    state = transition(state, { type: 'edit-material', id: document.id, version: 1, text: '# 新的验收说明' });
    const updated = state.artifacts.find((m) => m.id === document.id)!;
    assert.deepEqual(state.artifacts.map((m) => m.id), order);
    assert.equal(updated.version, 2); assert.equal(state.artifacts.find((m) => m.id === 'prd')!.body, unchanged);
    assert.deepEqual(updated.versions?.[0].sources, before.sources);
    state.references[0].body = '后来的来源';
    assert.equal(updated.versions?.[0].sources?.[0].body, before.sources?.[0].body);
    const stale = transition(state, { type: 'edit-material', id: document.id, version: 1, text: '覆盖新版本' });
    assert.match(stale.error, /已有新版本/); assert.equal(stale.artifacts.find((m) => m.id === document.id)?.body, '# 新的验收说明');
    assert.equal(transition(state, { type: 'edit-material', id: document.id, version: 2, text: '# 新的验收说明' }), state);
});
test('manual context edits retain old text and invalidate dependent results without editing retrieved originals', () => {
    let state = upTo('solution');
    const original = state.references[0];
    assert.equal(transition(state, { type: 'edit-material', id: original.id, version: original.version, text: '改原文' }), state);
    state = transition(state, { type: 'add-reference', material: { ...original, id: 'manual-note', origin: 'manual', body: '手动资料' } });
    state = transition(state, { type: 'edit-material', id: 'manual-note', version: 1, text: '修改手动资料' });
    const note = state.references.find((m) => m.id === 'manual-note')!;
    assert.equal(note.version, 2); assert.equal(note.versions?.[0].body, '手动资料');
    assert.equal(state.nodes.solution.status, 'stale'); assert.equal(state.nodes.info.status, 'confirmed');
});
test('active or queued execution prevents document edits and legacy versions do not borrow new sources', async () => {
    const { materialVersions } = await import('./model');
    let state = upTo('solution');
    const doc = state.artifacts.find((m) => m.id === 'prd')!;
    const old = materialVersions({ ...doc, version: 2, versions: [{ version: 1, body: '旧正文' }] })[1];
    assert.equal(old.body, '旧正文'); assert.equal(old.sources, undefined);
    state = transition(state, { type: 'send', id: 'solution', text: '重新执行', now: 1, runID: 'active' });
    const blocked = transition(state, { type: 'edit-material', id: doc.id, version: doc.version, text: '人工修改' });
    assert.match(blocked.error, /执行结束/); assert.equal(blocked.artifacts.find((m) => m.id === doc.id)?.version, doc.version);
    const html = state.artifacts.find((m) => m.id === 'prototype')!;
    assert.equal(transition(state, { type: 'edit-material', id: html.id, version: html.version, text: 'HTML' }), state);
});
