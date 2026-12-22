import { test } from 'node:test';
import assert from 'node:assert/strict';
import { buildTemplatePreset } from './templatePresets';

const roles = ['PD', 'UI', 'PMO', 'DEV', 'QC'].map(roleKey => ({ roleKey, roleId: `env-${roleKey}` }));
test('产品需求预设完整节点、状态与任务分工', () => {
    const phases = buildTemplatePreset('product', roles);
    assert.deepEqual(phases.map(p => p.phaseCode), ['START', 'RESEARCH', 'REVIEW', 'SCHEDULING', 'IMPLEMENT', 'TEST', 'PRE_RELEASE', 'RELEASE']);
    assert.deepEqual(phases.map(p => p.nodes[0].statusText), ['新建', '设计中', '待评审', '排期中', '开发中', '测试中', '预发测试中', '发布中']);
    assert.equal(phases[0].nodes[0].title, '新建');
    assert.equal(phases[1].nodes[0].nodeCode, 'research_1');
    assert.equal(phases[0].nodes[0].skipTaskGeneration, true);
    assert.deepEqual(phases.map(p => p.nodes[0].defaultTaskRules?.map(r => [r.title, r.roleId, r.taskKind])), [
        [], [['产品方案设计', 'env-PD', 'delivery'], ['UI设计', 'env-UI', 'delivery']],
        [['需求外审', 'env-PD', 'operation']], [['评估排期', 'env-PMO', 'operation']],
        [['开发联调', 'env-DEV', 'delivery']],
        [['测试验证', 'env-QC', 'delivery'], ['PD验收', 'env-PD', 'operation'], ['UI验收', 'env-UI', 'operation']],
        [['预发测试', 'env-QC', 'delivery'], ['PD预发验收', 'env-PD', 'operation'], ['UI预发验收', 'env-UI', 'operation']],
        [['发布', 'env-DEV', 'operation'], ['线上验收', 'env-QC', 'operation'], ['PD线上验收', 'env-PD', 'operation']],
    ]);
    assert.deepEqual(phases[3].nodes[0].defaultTaskRules?.map(r => r.taskSubType), ['default']);
    assert.deepEqual(phases[5].nodes[0].defaultTaskRules?.map(r => r.taskSubType), [null, 'default', 'default']);
    assert.deepEqual(phases[6].nodes[0].defaultTaskRules?.map(r => r.taskSubType), [null, 'default', 'default']);
    assert.deepEqual(phases[7].nodes[0].defaultTaskRules?.map(r => r.taskSubType), ['release', 'default', 'default']);
    for (const [i, p] of phases.entries()) {
        assert.equal(p.phaseOrder, i + 1);
        assert.equal(p.nodes[0].canSkip, false);
        assert.deepEqual(p.nodes[0].skills, []);
        const rules = p.nodes[0].defaultTaskRules!;
        assert.equal(new Set(rules.map(r => r.ruleKey)).size, rules.length);
    }
});
test('快速优化只生成四个节点，不依赖 UI/PMO 角色', () => {
    const phases = buildTemplatePreset('quick', roles.filter(r => !['UI', 'PMO'].includes(r.roleKey)));
    assert.deepEqual(phases.map(p => p.phaseCode), ['START', 'IMPLEMENT', 'TEST', 'RELEASE']);
    assert.equal(phases[0].nodes[0].title, '新建');
    assert.equal(phases[0].nodes[0].statusText, '新建');
    assert.equal(phases[2].nodes[0].defaultTaskRules?.length, 1);
    assert.ok(phases.every(p => p.nodes[0].canSkip === false));
});
test('缺失角色明确报错且每次创建独立配置', () => {
    assert.throws(() => buildTemplatePreset('product', []), /PD/);
    const a = buildTemplatePreset('product', roles);
    a[1].nodes[0].defaultTaskRules![0].title = 'changed';
    assert.equal(buildTemplatePreset('product', roles)[1].nodes[0].defaultTaskRules![0].title, '产品方案设计');
});

test('复制模板保留新版字段、默认 Skill 和规则的 null/空数组语义', async () => {
    const { cloneTemplatePhases } = await import('./templatePresets');
    const template = {
        id: 'tpl', templateKey: 'tpl', name: '模板', description: '', version: 1, status: 'PUBLISHED', isDefault: true,
        phases: [{ id: 'phase', phaseCode: 'START', phaseName: '启动', phaseOrder: 5, ownerRoleId: 'env-PD', nodes: [{
            id: 'node', nodeCode: 'start_1', title: '新建', statusText: '需求新建', description: '说明', series: 'P', category: 'PD',
            roleId: 'env-PD', roleKey: 'PD', nodeType: 'WORKFLOW_CARD', sortOrder: 3, canSkip: false,
            skipTaskGeneration: true, defaultTaskRules: [{ ruleKey: 'r', title: '任务', roleId: 'env-PD', taskKind: 'delivery' as const }],
            promptTemplate: 'prompt', phaseCode: 'START', phaseName: '启动', phaseOrder: 5, defaultSkillId: 'skill',
            skills: [{ id: 'link', skillId: 'skill', skillKey: 's', name: 'Skill', sortOrder: 1, isDefault: true }],
        }] }],
    };
    const result = cloneTemplatePhases(template);
    assert.equal(result[0].phaseOrder, 1);
    assert.equal(result[0].ownerRoleId, 'env-PD');
    const node = result[0].nodes[0];
    assert.equal(node.statusText, '需求新建');
    assert.equal(node.skipTaskGeneration, true);
    assert.equal(node.canSkip, false);
    assert.deepEqual(node.skills, [{ skillId: 'skill', sortOrder: 1, isDefault: true }]);
    node.defaultTaskRules![0].title = 'edited';
    assert.equal(template.phases[0].nodes[0].defaultTaskRules[0].title, '任务');
    for (const rules of [null, []]) {
        const legacy = { ...template, phases: [{ ...template.phases[0], nodes: [{ ...template.phases[0].nodes[0], defaultTaskRules: rules }] }] };
        assert.deepEqual(cloneTemplatePhases(legacy)[0].nodes[0].defaultTaskRules, rules);
    }
});

test('复制旧操作型规则时将未指定子类型归一为 default', async () => {
    const { cloneTemplatePhases } = await import('./templatePresets');
    const template = {
        id: 'tpl', templateKey: 'tpl', name: '模板', description: '', version: 1, status: 'DRAFT', isDefault: false,
        phases: [{ id: 'phase', phaseCode: 'REVIEW', phaseName: '评审', phaseOrder: 1, ownerRoleId: 'env-PD', nodes: [{
            id: 'node', nodeCode: 'review_1', title: '评审', statusText: '', description: '', series: 'P', category: 'PD',
            roleId: 'env-PD', nodeType: 'WORKFLOW_CARD', sortOrder: 1, canSkip: false, promptTemplate: '', phaseCode: 'REVIEW', phaseName: '评审', phaseOrder: 1, defaultSkillId: '',
            defaultTaskRules: [{ ruleKey: 'review', title: '评审', roleId: 'env-PD', taskKind: 'operation' as const }],
        }] }],
    };
    assert.equal(cloneTemplatePhases(template)[0]?.nodes[0]?.defaultTaskRules?.[0]?.taskSubType, 'default');
});
