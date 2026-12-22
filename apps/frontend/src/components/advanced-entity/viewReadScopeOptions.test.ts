import test from 'node:test';
import assert from 'node:assert/strict';
import { buildViewReadScopeOptions, visibleViewReadScopeBusinesses, toggleViewReadScopeBusiness, viewReadScopeBusinessSelection, normalizeViewReadScopeBusinessIds } from './viewReadScopeOptions';

const businesses = [{ id: 'root', name: '平台', memberIds: ['one','two'] }, { id: 'child', parentId: 'root', name: '研发', memberIds: ['one'] }];

test('business rows have one selectable entry per business and no duplicate whole-business nodes', () => {
    const options = buildViewReadScopeOptions(businesses, []);
    assert.deepEqual(options.map(option => option.id), ['root', 'child']);
    assert.deepEqual(options.map(option => option.label), ['平台', '研发']);
    assert.equal(options[1].pathLabel, '平台 / 研发');
    assert.equal(options[1].depth, 1);
    assert.equal(options[0].memberCount, 2);
});

test('expansion only reveals children and search includes their parent context', () => {
    const options = buildViewReadScopeOptions(businesses, []);
    assert.deepEqual(visibleViewReadScopeBusinesses(options, new Set(), '').map(option => option.id), ['root']);
    assert.deepEqual(visibleViewReadScopeBusinesses(options, new Set(['root']), '').map(option => option.id), ['root','child']);
    assert.deepEqual(visibleViewReadScopeBusinesses(options, new Set(), '研发').map(option => option.id), ['root','child']);
    assert.deepEqual(visibleViewReadScopeBusinesses(options, new Set(), '不存在'), []);
});

test('unavailable selected businesses retain a removable label instead of exposing their ID', () => {
    const options = buildViewReadScopeOptions([], ['gone']);
    assert.equal(options[0].id, 'gone');
    assert.equal(options[0].label, '已失效的业务线');
});

test('parent selection grants children, supports half selection and preserves other grants', () => {
    const options = buildViewReadScopeOptions([...businesses, { id: 'child-2', parentId: 'root', name: '测试' }, { id: 'standalone', name: '独立' }], []);
    assert.deepEqual(toggleViewReadScopeBusiness(options, ['standalone'], 'root'), ['standalone', 'root']);
    assert.deepEqual(viewReadScopeBusinessSelection(options, ['child'], 'root'), { checked: false, indeterminate: true });
    assert.deepEqual(viewReadScopeBusinessSelection(options, ['child', 'child-2'], 'root'), { checked: true, indeterminate: false });
    assert.deepEqual(toggleViewReadScopeBusiness(options, ['child', 'child-2', 'standalone'], 'root'), ['standalone']);
    assert.deepEqual(toggleViewReadScopeBusiness(options, ['child'], 'root'), ['root']);
});

test('childless roots remain directly selectable and parent grants stay dynamic', () => {
    const options = buildViewReadScopeOptions([...businesses, { id: 'standalone', name: '独立' }], ['gone']);
    assert.deepEqual(toggleViewReadScopeBusiness(options, [], 'standalone'), ['standalone']);
    assert.deepEqual(toggleViewReadScopeBusiness(options, ['standalone'], 'standalone'), []);
    assert.deepEqual(normalizeViewReadScopeBusinessIds(options, ['root', 'child', 'gone']), ['root', 'gone']);
    assert.deepEqual(toggleViewReadScopeBusiness(options, ['root'], 'child'), []);
});


test('saved parent grants cover newly added children and excluding a child keeps only sibling grants', () => {
    const before = buildViewReadScopeOptions(businesses, []);
    const saved = toggleViewReadScopeBusiness(before, [], 'root');
    assert.deepEqual(saved, ['root']);
    const after = buildViewReadScopeOptions([...businesses, { id: 'new-child', parentId: 'root', name: '新增二级' }], saved);
    assert.deepEqual(viewReadScopeBusinessSelection(after, saved, 'new-child'), { checked: true, indeterminate: false });
    assert.deepEqual(toggleViewReadScopeBusiness(after, saved, 'child'), ['new-child']);
    assert.deepEqual(viewReadScopeBusinessSelection(after, ['new-child'], 'root'), { checked: false, indeterminate: true });
    assert.deepEqual(normalizeViewReadScopeBusinessIds(after, ['child']), ['child']);
});
