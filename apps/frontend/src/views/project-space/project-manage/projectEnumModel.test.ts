/**
 * @file src/views/project-space/project-manage/projectEnumModel.test.ts
 * @module project-space/project-manage
 * @description 项目枚举转换与 label 查找回归测试。
 * @owner miquel-fe
 */
import assert from 'node:assert/strict';
import test from 'node:test';

import {
    buildProjectEnumLabelMap,
    lookupProjectEnumLabel,
    normalizeProjectEditStatus,
    normalizeProjectEnumKey,
    projectBenefitLabel,
    resolveProjectBenefitValue,
    resolveProjectHealthStatusIconVariant,
    displayProjectLevel,
    displayProjectType,
    toProjectEnumSelectOptions,
    toProjectLevelSelectOptions,
} from './projectEnumModel.ts';

const statusItems = [
    { key: 'pending_approval', cnValue: '待立项', enValue: 'Pending Approval' },
    { key: 'pending_closure', cnValue: '待结项', enValue: 'Pending Closure' },
];

test('toProjectEnumSelectOptions maps cnValue to label', () => {
    assert.deepEqual(toProjectEnumSelectOptions(statusItems), [
        { value: 'pending_approval', label: '待立项' },
        { value: 'pending_closure', label: '待结项' },
    ]);
});

test('toProjectLevelSelectOptions uses item_key as label', () => {
    assert.deepEqual(toProjectLevelSelectOptions([
        { key: 'S', cnValue: 'S级', enValue: 'S' },
        { key: 'A', cnValue: 'A级', enValue: 'A' },
    ]), [
        { value: 'S', label: 'S' },
        { value: 'A', label: 'A' },
    ]);
});

test('displayProjectLevel shows key instead of cnValue', () => {
    assert.equal(displayProjectLevel('S'), 'S');
    assert.equal(displayProjectLevel(''), '—');
    assert.equal(displayProjectLevel(undefined), '—');
});

test('project type labels prefer enum data and retain historical meaning without changing values', () => {
    assert.equal(displayProjectType('BUSINESS'), '业务立项项目');
    assert.equal(displayProjectType('TECH'), '技术立项项目');
    assert.equal(displayProjectType('ITERATION'), '常规迭代需求');
    assert.equal(displayProjectType('BUSINESS', [{ key: 'BUSINESS', cnValue: '历史业务项目', enValue: '' }]), '历史业务项目');
    assert.equal(displayProjectType('iteration', [{ key: 'iteration', cnValue: '常规迭代项目', enValue: '' }]), '常规迭代项目');
    assert.equal(displayProjectType('unknown'), 'unknown');
    assert.equal(displayProjectType(null), '—');
});

test('lookupProjectEnumLabel falls back to raw key when inactive value missing', () => {
    assert.equal(lookupProjectEnumLabel(statusItems, 'planning'), 'planning');
    assert.equal(lookupProjectEnumLabel(statusItems, 'pending_approval'), '待立项');
});

test('normalizeProjectEnumKey aliases pending_close to pending_closure', () => {
    assert.equal(normalizeProjectEnumKey('pending_close'), 'pending_closure');
    assert.equal(normalizeProjectEditStatus('planning'), 'pending_approval');
});

test('resolveProjectBenefitValue maps legacy Chinese labels to contract keys', () => {
    const options = [
        { value: 'meet_expectation', label: '达成' },
        { value: 'below_expectation', label: '未达预期' },
    ];
    assert.equal(resolveProjectBenefitValue('meet_expectation', options), 'meet_expectation');
    assert.equal(resolveProjectBenefitValue('已达成', options), 'meet_expectation');
    assert.equal(projectBenefitLabel('meet_expectation', options), '达成');
});

test('buildProjectEnumLabelMap indexes item_key to cnValue', () => {
    assert.deepEqual(buildProjectEnumLabelMap(statusItems), {
        pending_approval: '待立项',
        pending_closure: '待结项',
    });
});

test('resolveProjectHealthStatusIconVariant maps contract keys and legacy aliases', () => {
    assert.equal(resolveProjectHealthStatusIconVariant('normal'), 'normal');
    assert.equal(resolveProjectHealthStatusIconVariant('at_risk'), 'at_risk');
    assert.equal(resolveProjectHealthStatusIconVariant('off_track'), 'off_track');
    assert.equal(resolveProjectHealthStatusIconVariant('healthy'), 'normal');
    assert.equal(resolveProjectHealthStatusIconVariant('risk'), 'at_risk');
    assert.equal(resolveProjectHealthStatusIconVariant('critical'), 'off_track');
    assert.equal(resolveProjectHealthStatusIconVariant('unknown'), 'default');
    assert.equal(resolveProjectHealthStatusIconVariant(null), 'default');
});
