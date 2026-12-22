/**
 * @file src/views/project-space/queryViewProjectEnumColumn.test.ts
 * @module project-space
 * @description 视图页项目枚举列判定：健康度 / 项目类型要和项目管理页走同一套中文映射，
 *              而不是被 `_status` 后缀误判成状态列、或落到默认分支原样吐英文。
 */
import assert from 'node:assert/strict';
import test from 'node:test';
import { displayQueryViewProjectType, resolveQueryViewProjectEnumField } from './queryViewProjectEnumColumn';

test('项目类型展示与查询的历史值归一化一致', () => {
    for (const value of ['BUSINESS', '业务立项项目', 'construction']) {
        assert.equal(displayQueryViewProjectType(value), '0-1建设型');
    }
    for (const value of ['TECH', '技术立项项目', 'evolution']) {
        assert.equal(displayQueryViewProjectType(value), '阶段演进型');
    }
    assert.equal(displayQueryViewProjectType('ITERATION'), '常规迭代项目');
    assert.equal(displayQueryViewProjectType('IMPROVEMENT'), '业务改善型');
    assert.equal(displayQueryViewProjectType('GOVERNANCE'), '基础治理型');
    assert.equal(displayQueryViewProjectType('BUSINESS', [{ key: 'BUSINESS', cnValue: '历史名称', enValue: '' }]), '0-1建设型');
    assert.equal(displayQueryViewProjectType('construction', [{ key: 'construction', cnValue: '空间建设型', enValue: '' }]), '空间建设型');
    assert.equal(displayQueryViewProjectType('unknown'), 'unknown');
    assert.equal(displayQueryViewProjectType(''), '—');
});

test('projects 实体下 health_status / healthStatus 判为健康度列', () => {
    assert.equal(resolveQueryViewProjectEnumField('projects', 'health_status'), 'healthStatus');
    assert.equal(resolveQueryViewProjectEnumField('projects', 'healthStatus'), 'healthStatus');
});

test('projects 实体下 project_type / projectType 判为项目类型列', () => {
    assert.equal(resolveQueryViewProjectEnumField('projects', 'project_type'), 'projectType');
    assert.equal(resolveQueryViewProjectEnumField('projects', 'projectType'), 'projectType');
});

test('projects 实体下 project_level / projectLevel 判为项目等级列', () => {
    assert.equal(resolveQueryViewProjectEnumField('projects', 'project_level'), 'projectLevel');
    assert.equal(resolveQueryViewProjectEnumField('projects', 'projectLevel'), 'projectLevel');
});

test('projects 实体下 benefit_achievement / benefitAchievement 判为收益达成列', () => {
    assert.equal(resolveQueryViewProjectEnumField('projects', 'benefit_achievement'), 'projectBenefit');
    assert.equal(resolveQueryViewProjectEnumField('projects', 'benefitAchievement'), 'projectBenefit');
});

test('非 projects 实体不参与，避免把需求 / bug 的同名字段也映射掉', () => {
    assert.equal(resolveQueryViewProjectEnumField('requirements', 'health_status'), null);
    assert.equal(resolveQueryViewProjectEnumField('bugs', 'project_type'), null);
    assert.equal(resolveQueryViewProjectEnumField('requirements', 'project_level'), null);
    assert.equal(resolveQueryViewProjectEnumField(undefined, 'health_status'), null);
});

test('项目状态列不被抢走，仍应走原来的状态渲染', () => {
    assert.equal(resolveQueryViewProjectEnumField('projects', 'status'), null);
    assert.equal(resolveQueryViewProjectEnumField('projects', 'project_status'), null);
});
