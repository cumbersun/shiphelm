import assert from 'node:assert/strict';
import test from 'node:test';
import {
    formatSkillHubUpdatedAt,
    skillHubColumnLabels,
    skillHubUsageLabel,
    sortSkillHubItems,
} from './skillHubListPresentation.ts';

test('uses the Figma column labels for each SkillHub tab', () => {
    assert.deepEqual(skillHubColumnLabels('all'), [
        '名称', '使用场景', '级别', '所有者', '版本', '调用次数', '收藏人数', '最近更新时间',
    ]);
    assert.deepEqual(skillHubColumnLabels('mine'), [
        '名称', '使用场景', '级别', '所有者', '版本', '调用次数', '收藏', '最近创建时间',
    ]);
    assert.deepEqual(skillHubColumnLabels('favorited'), [
        '名称', '分类', '级别', '创建者', '版本', '调用次数', '收藏', '最近创建时间',
    ]);
});

test('sorts SkillHub items by the selected metric', () => {
    const skills = [
        { skillId: 'older-popular', updatedAt: 1_000, createdAt: 1_000, callCount: 20, favoriteCount: 3 },
        { skillId: 'newer-favorite', updatedAt: 3_000, createdAt: 3_000, callCount: 2, favoriteCount: 30 },
        { skillId: 'middle', updatedAt: 2_000, createdAt: 2_000, callCount: 8, favoriteCount: 8 },
    ];

    assert.deepEqual(sortSkillHubItems(skills, 'recent').map((skill) => skill.skillId), ['newer-favorite', 'middle', 'older-popular']);
    assert.deepEqual(sortSkillHubItems(skills, 'calls').map((skill) => skill.skillId), ['older-popular', 'middle', 'newer-favorite']);
    assert.deepEqual(sortSkillHubItems(skills, 'favorites').map((skill) => skill.skillId), ['newer-favorite', 'middle', 'older-popular']);
});

test('formats recent updates like the Figma list and falls back to a date', () => {
    const now = Date.UTC(2026, 8, 8, 12);
    assert.equal(formatSkillHubUpdatedAt(now - 2 * 60 * 60 * 1_000, now), '今天');
    assert.equal(formatSkillHubUpdatedAt(now - 3 * 24 * 60 * 60 * 1_000, now), '3 天前');
    assert.equal(formatSkillHubUpdatedAt(now - 65 * 24 * 60 * 60 * 1_000, now), '2 月前');
    assert.equal(formatSkillHubUpdatedAt(Date.UTC(2025, 0, 2), now), '2025-01-02');
    assert.equal(formatSkillHubUpdatedAt(undefined, now), '—');
});

test('prefers the configured usage scenario and falls back to normalized category', () => {
    assert.equal(skillHubUsageLabel({ skillId: 'scenario', applicableAudienceScenarios: '研发提效', category: '开发' }), '研发提效');
    assert.equal(skillHubUsageLabel({ skillId: 'long-scenario', applicableAudienceScenarios: '全体研发：适用于后台 CRUD 与关联表开发', category: '开发' }), '开发');
    assert.equal(skillHubUsageLabel({ skillId: 'category', category: '开发' }), '开发');
});
