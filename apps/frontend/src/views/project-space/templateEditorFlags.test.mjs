import assert from 'node:assert/strict';
import test from 'node:test';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';
import ts from 'typescript';

// Execute the editor's actual serialization helpers without mounting its API-backed UI.
const source = readFileSync(new URL('./TemplateEditorView.tsx', import.meta.url), 'utf8');
const helpers = source.slice(source.indexOf('const PHASE_CODE_OPTIONS'), source.indexOf('function buildPreviewData'));
const context = vm.createContext({});
vm.runInContext(ts.transpileModule(helpers, { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText, context);
const { fromTemplate, toPayload, serializeEditorState } = context;
const template = {
    name: '模板', description: '', status: 'PUBLISHED', isDefault: true,
    phases: [{ id: 'phase', phaseCode: 'START', phaseName: '新建', phaseOrder: 1, ownerRoleId: '',
        nodes: [{ id: 'node', nodeCode: 'start_1', title: '新建', statusText: '需求新建',
            description: '', series: 'P', roleId: 'pd', roleKey: 'PD', nodeType: 'WORKFLOW_CARD',
            canSkip: true, skipTaskGeneration: true, sortOrder: 1, promptTemplate: '', skills: [] }] }],
};
test('existing node flag survives load and save, including explicit false', () => {
    const phases = fromTemplate(template);
    assert.equal(phases[0].nodes[0].skipTaskGeneration, true);
    assert.equal(toPayload(template, phases).phases[0].nodes[0].skipTaskGeneration, true);
    phases[0].nodes[0].skipTaskGeneration = false;
    assert.equal(toPayload(template, phases).phases[0].nodes[0].skipTaskGeneration, false);
});
test('default flag is saved only for published templates', () => {
    const phases = fromTemplate(template);
    assert.equal(toPayload(template, phases).isDefault, true);
    assert.equal(toPayload({ ...template, isDefault: false }, phases).isDefault, false);
    assert.equal(toPayload({ ...template, status: 'DRAFT' }, phases).isDefault, false);
});
test('either flag change marks editor dirty', () => {
    const phases = fromTemplate(template);
    const initial = serializeEditorState(template, phases);
    assert.notEqual(serializeEditorState({ ...template, isDefault: false }, phases), initial);
    phases[0].nodes[0].skipTaskGeneration = false;
    assert.notEqual(serializeEditorState(template, phases), initial);
});
test('task definitions preserve null, empty list, stable keys and order across save', () => {
    const phases = fromTemplate(template);
    assert.equal(phases[0].nodes[0].defaultTaskRules, null);
    phases[0].nodes[0].defaultTaskRules = [];
    assert.equal(toPayload(template, phases).phases[0].nodes[0].defaultTaskRules.length, 0);
    phases[0].nodes[0].defaultTaskRules = [{ ruleKey: 'stable', title: '外审', roleId: 'pmo', taskKind: 'operation' }];
    assert.equal(toPayload(template, phases).phases[0].nodes[0].defaultTaskRules[0].ruleKey, 'stable');
    const before = serializeEditorState(template, phases);
    phases[0].nodes[0].defaultTaskRules[0].title = '需求外审';
    assert.notEqual(serializeEditorState(template, phases), before);
});

for (const isDefault of [false, true]) {
    test(`saving default toggle to ${isDefault} produces a confirmation change`, () => {
        const phases = fromTemplate(template);
        const before = context.snapshotEditorState({ ...template, isDefault: !isDefault }, phases);
        const after = context.snapshotEditorState({ ...template, isDefault }, phases);
        assert.ok(context.buildChangeSummary(before, after).some((change) => change.includes('默认模板')));
        assert.equal(toPayload({ ...template, isDefault }, phases).isDefault, isDefault);
    });
}
test('saving only skipTaskGeneration produces a confirmation change', () => {
    const phases = fromTemplate(template);
    const before = context.snapshotEditorState(template, phases);
    phases[0].nodes[0].skipTaskGeneration = false;
    const after = context.snapshotEditorState(template, phases);
    assert.ok(context.buildChangeSummary(before, after).some((change) => change.includes('任务生成')));
});

test('task Workflow selection survives template load and payload serialization', () => {
    const definition = structuredClone(template);
    definition.phases[0].nodes[0].defaultTaskRules = [{ ruleKey: 'pd', title: '设计', roleId: 'pd', taskKind: 'delivery', workflowId: 'published-workflow' }];
    const phases = fromTemplate(definition);
    assert.equal(toPayload(definition, phases).phases[0].nodes[0].defaultTaskRules[0].workflowId, 'published-workflow');
    phases[0].nodes[0].defaultTaskRules[0].workflowId = undefined;
    assert.equal(toPayload(definition, phases).phases[0].nodes[0].defaultTaskRules[0].workflowId, undefined);
});

test('development flow default can change independently of permission and phase selection', () => {
    const phases = fromTemplate(template);
    const flow = { enabled: true, phaseCodes: ['START'] };
    const basics = { ...template, developmentFlow: flow };
    const changed = { ...template, developmentFlow: { ...flow, defaultSkipped: true } };
    const before = context.snapshotEditorState(basics, phases);
    const after = context.snapshotEditorState(changed, phases);
    assert.deepEqual([...context.buildChangeSummary(before, after)], ['新建需求默认跳过研发流程']);
    assert.deepEqual([...context.buildChangeSummary(after, before)], ['新建需求默认开启研发流程']);
    assert.deepEqual(toPayload(changed, phases).developmentFlow, changed.developmentFlow);
});

test('skipped preview inserts a single manual node in the earliest selected phase', () => {
    const [start] = fromTemplate(template);
    const phase = (code) => ({...start, phaseCode: code, nodes: start.nodes.map((node) => ({...node, skipTaskGeneration: false}))});
    const preview = context.previewWithDevelopmentSkipped([start, phase('RESEARCH'), phase('IMPLEMENT'), phase('RELEASE')], ['IMPLEMENT', 'RESEARCH']);
    assert.deepEqual([...preview].map((p) => p.phaseCode), ['START', 'RESEARCH', 'RELEASE']);
    assert.deepEqual([...preview[1].nodes].map((node) => node.title), ['进行中']);
});
