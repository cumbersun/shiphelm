import assert from 'node:assert/strict';
import test from 'node:test';
import { buildAISuggestedOverviewForm, buildParsedSkillOverviewForm, generateSkillOverviewDraft } from './skillOverviewDraft';

test('generates a complete employee overview from updated metadata', () => {
    const overview = generateSkillOverviewDraft('风险检查', '检查风险并输出登记表');
    assert.equal(overview.oneLineOverview, '检查风险并输出登记表');
    assert.ok(overview.suitableScenarios.length > 0);
    assert.ok(overview.unsuitableScenarios.length > 0);
    assert.ok(overview.requiredInputs.length > 0);
    assert.ok(overview.expectedOutputs.length > 0);
});

test('regeneration replaces stale overview text after version upload', () => {
    const overview = generateSkillOverviewDraft('新版 Skill', '新版能力说明');
    assert.equal(overview.oneLineOverview, '新版能力说明');
    assert.equal(overview.oneLineOverview.includes('旧版'), false);
});

test('initial create overview uses SKILL.md description and leaves AI fields empty', () => {
    assert.deepEqual(buildParsedSkillOverviewForm('  来自 SKILL.md 的一句话概览  '), {
        oneLineOverview: '来自 SKILL.md 的一句话概览',
        capabilities: [],
        outcomes: [],
        suitableScenarios: '',
        unsuitableScenarios: '',
        requiredInputs: '',
        expectedOutputs: '',
    });
});

test('AI suggestion fills scenario fields without replacing the parsed one-line overview', () => {
    const result = buildAISuggestedOverviewForm('保留 SKILL.md 概览', {
        oneLineOverview: 'AI 生成概览',
        capabilities: [{ title: '分析任务', description: '根据输入识别任务重点。' }],
        outcomes: [{ title: '得到结论', description: '输出可复核的结论。' }],
        suitableScenarios: ['场景一', '场景二'],
        unsuitableScenarios: ['不适合场景'],
        requiredInputs: ['输入材料'],
        expectedOutputs: ['结构化结果'],
    });

    assert.equal(result.oneLineOverview, '保留 SKILL.md 概览');
    assert.deepEqual(result.capabilities, [{ title: '分析任务', description: '根据输入识别任务重点。' }]);
    assert.deepEqual(result.outcomes, [{ title: '得到结论', description: '输出可复核的结论。' }]);
    assert.equal(result.suitableScenarios, '场景一\n场景二');
    assert.equal(result.unsuitableScenarios, '不适合场景');
    assert.equal(result.requiredInputs, '输入材料');
    assert.equal(result.expectedOutputs, '结构化结果');
});
