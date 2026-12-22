import assert from 'node:assert/strict';
import test from 'node:test';
import {
    DEFAULT_SKILL_CATEGORY,
    SKILL_CATEGORY_OPTIONS,
    normalizeLegacySkillCategory,
    normalizeSkillCategory,
} from './skillCategory.ts';

test('skill category options match the SkillHub taxonomy', () => {
    assert.deepEqual(SKILL_CATEGORY_OPTIONS, [
        '产品',
        '开发',
        '测试',
        '项目管理',
        '设计',
        '数据',
        '其他',
    ]);
});

test('normalizes blank and unknown category values to the default category', () => {
    assert.equal(DEFAULT_SKILL_CATEGORY, '其他');
    assert.equal(normalizeSkillCategory(''), DEFAULT_SKILL_CATEGORY);
    assert.equal(normalizeSkillCategory('legacy-category'), DEFAULT_SKILL_CATEGORY);
});

test('keeps known category values unchanged', () => {
    assert.equal(normalizeSkillCategory('  项目管理  '), '项目管理');
});

test('normalizes legacy category values with skill context compensation', () => {
    assert.equal(normalizeLegacySkillCategory({ category: '文档', skillKey: 'digest' }), '产品');
    assert.equal(normalizeLegacySkillCategory({
        category: '产品',
        skillKey: 'competitive-research',
        name: 'competitive-research',
        description: 'Web3 竞品深度调研，AI 结构化输出',
    }), '产品');
    assert.equal(normalizeLegacySkillCategory({
        category: '产品',
        skillKey: 'prd-lite',
        description: '截图+知识库，快速生成轻量 PRD',
    }), '产品');
    assert.equal(normalizeLegacySkillCategory({
        category: '产品',
        skillKey: 'product-acceptance',
        description: 'PRD 为准四模块验收，输出 HTML 报告',
    }), '产品');
    assert.equal(normalizeLegacySkillCategory({ category: '设计', skillKey: 'figma-make-design-spec' }), '设计');
    assert.equal(normalizeLegacySkillCategory({ category: '安全测试', skillKey: 'csrf_test_001' }), '测试');
});

test('normalizes empty or unknown historical category values to the default category', () => {
    assert.equal(normalizeLegacySkillCategory({ category: '', skillKey: 'architect' }), DEFAULT_SKILL_CATEGORY);
    assert.equal(normalizeLegacySkillCategory({ category: '未知旧分类', name: 'go-code-reviewer', description: '专业的 Go 语言代码审查助手' }), DEFAULT_SKILL_CATEGORY);
    assert.equal(normalizeLegacySkillCategory({ category: '', skillKey: 'unknown-skill' }), DEFAULT_SKILL_CATEGORY);
});

test('maps old fine-grained categories to the new usage scenes', () => {
    for (const [category, expected] of [['竞品分析', '产品'], ['需求设计', '产品'], ['UI设计', '设计'], ['技术方案设计', '开发']]) {
        assert.equal(normalizeLegacySkillCategory({ category }), expected);
    }
    for (const category of SKILL_CATEGORY_OPTIONS) {
        assert.equal(normalizeLegacySkillCategory({ category }), category);
    }
});
