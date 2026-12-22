/**
 * @file src/views/project-space/queryViewManagementModel.test.ts
 * @module query-views
 * @description 视图管理测试。
 * @owner hankin
 */
import assert from 'node:assert/strict';
import test from 'node:test';
import { getViewSourceSpaces, applyFixedViewScope, moveViewColumn, getViewRowColor } from './queryViewManagementModel';
import { defaultViewSettings } from '@/api/queryViewManagementDefaults';
import { getSortDirectionLabels } from '@/components/advanced-entity/entitySortModel';
import { getViewRowColorLegends, viewRowColorLegends } from './queryViewRowColors';

test('row colors match every status legend and terminal status overrides stale node labels', () => {
    for (const entry of viewRowColorLegends.status) {
        assert.equal(getViewRowColor({ statusText: entry.label, status: 'in_progress' }, 'status'), entry.color);
        for (const value of entry.values) assert.equal(getViewRowColor({ status: value }, 'status'), entry.color);
    }
    assert.equal(getViewRowColor({ status: 'completed', statusText: '开发中' }, 'status'), viewRowColorLegends.status[6].color);
    assert.equal(getViewRowColor({ status: 'terminated', statusText: '测试中' }, 'status'), viewRowColorLegends.status[7].color);
    for (const entry of viewRowColorLegends.priority) assert.equal(getViewRowColor({ priority: entry.label }, 'priority'), entry.color);
    for (const entry of viewRowColorLegends.type) assert.equal(getViewRowColor({}, 'type', entry.values[0]), entry.color);
    assert.equal(getViewRowColor({ priority: 'P10' }, 'priority'), 'var(--color-text-text-tertiary)');
});
test('data source stays independent of visibility and legacy views retain multiple spaces', () => {
    assert.deepEqual(getViewSourceSpaces({ ...defaultViewSettings(), sourceSpaceIds: ['a', 'b'], sourceSpaceId: 'a' }, ['owner']), ['a', 'b']);
    assert.deepEqual(getViewSourceSpaces({ ...defaultViewSettings(), sourceSpaceId: 'source' }, ['owner', 'visible']), ['source']);
    assert.deepEqual(getViewSourceSpaces(defaultViewSettings(), ['old-a', 'old-b']), ['old-a', 'old-b']);
});
test('fixed membership intersects base filters and an empty fixed view never returns all items', () => {
    const filter = { field: 'status', operator: 'equals', value: 'open' };
    const scoped = applyFixedViewScope(filter, { ...defaultViewSettings(), viewType: 'fixed', itemIds: ['a'] });
    assert.deepEqual(scoped.children?.[0], filter);
    assert.deepEqual(scoped.children?.[1].value, ['a']);
    assert.notDeepEqual(applyFixedViewScope(filter, { ...defaultViewSettings(), viewType: 'fixed' }), filter);
    assert.equal(applyFixedViewScope(filter, defaultViewSettings()), filter);
});
test('column movement preserves membership, widths and frozen columns', () => {
    const config = { visible: ['name', 'status', 'priority'], order: ['name', 'status', 'priority'], widths: { name: 200 }, fixedLeft: ['name'] };
    const moved = moveViewColumn(config, 'priority', 'status');
    assert.deepEqual(moved.order, ['name', 'priority', 'status']);
    assert.deepEqual(moved.widths, config.widths);
    assert.deepEqual(moved.fixedLeft, ['name']);
    assert.equal(moveViewColumn(config, 'missing', 'status'), config);
});
test('sort directions use uniform labels and row indicators follow their rule', () => {
    assert.deepEqual(getSortDirectionLabels(), ['升序', '降序']);
    assert.equal(getViewRowColor({ priority: 'P0' }, 'none'), undefined);
    assert.match(getViewRowColor({ priority: 'P0' }, 'priority')!, /error/);
});

test('only complete filter rows affect queries, keeping false and zero while removing incomplete nested groups', async () => {
    const { completeViewFilter } = await import('./queryViewManagementModel');
    assert.deepEqual(completeViewFilter({ type: 'group', logic: 'and', children: [
        { type: 'condition', field: 'name', op: 'eq', value: '' },
        { type: 'condition', field: 'flag', op: 'eq', value: false },
        { type: 'condition', field: 'count', op: 'gte', value: 0 },
        { type: 'condition', field: 'assignee', op: 'empty' },
        { type: 'group', logic: 'or', children: [{ type: 'condition', field: 'status', op: 'in', value: [] }] },
    ] })?.children.map((c) => c.type === 'condition' && c.field), ['flag', 'count', 'assignee']);
});

test('fixed candidates use query schema title fields and search bug/feedback numbers', async () => {
    const { buildFixedViewCandidateFilter } = await import('./queryViewManagementModel');
    assert.deepEqual(buildFixedViewCandidateFilter('requirement', ' REQ-12 ').children, [{ field: 'title', operator: 'contains', value: 'REQ-12' }]);
    assert.deepEqual(buildFixedViewCandidateFilter('bug', 'BUG-12').children?.map((node) => node.field), ['title', 'bug_no']);
    assert.deepEqual(buildFixedViewCandidateFilter('feedback', 'FB-12').children?.map((node) => node.field), ['title', 'feedback_no']);
    assert.deepEqual(buildFixedViewCandidateFilter('project', '').children, []);
});
test('quick filter name defaults to option labels and empty operators, within 16 characters', async () => {
    const { getQuickFilterDefaultName } = await import('./queryViewManagementModel');
    assert.equal(getQuickFilterDefaultName({ type: 'group', logic: 'and', children: [{ type: 'condition', field: 'status', op: 'eq', value: 'done' }] }, [{ key: 'status', label: '状态', options: [{ value: 'done', label: '已完成' }] }]), '已完成');
    assert.equal(getQuickFilterDefaultName({ type: 'group', logic: 'and', children: [{ type: 'condition', field: 'status', op: 'empty' }] }, [{ key: 'status', label: '状态' }]), '状态为空');
});

test('default views and legacy terminated settings do not add an implicit status exclusion', () => {
    assert.equal(defaultViewSettings().showTerminated, undefined);
    const filters = [
        { logic: 'AND' as const, children: [] },
        { field: 'status', operator: 'equals', value: 'terminated' },
        { field: 'status', operator: 'not_equals', value: 'terminated' },
    ];
    for (const showTerminated of [false, true, undefined]) {
        for (const filter of filters) {
            const settings = { ...defaultViewSettings(), showTerminated };
            assert.equal(applyFixedViewScope(filter, settings), filter);
            const scoped = applyFixedViewScope(filter, { ...settings, viewType: 'fixed', itemIds: ['item-a'] });
            assert.equal(scoped.children?.[0], filter);
            assert.deepEqual(scoped.children?.[1], { field: 'id', operator: 'in', value: ['item-a'] });
        }
    }
});

test('width and freeze-only changes are distinct shared appearance snapshots for saving', async () => {
    const { getViewColumnAppearance } = await import('./queryViewManagementModel');
    const columns = { order: ['title', 'status'], visible: ['title', 'status'], widths: {} };
    const saved = getViewColumnAppearance(columns);
    assert.notDeepEqual(getViewColumnAppearance({ ...columns, fixedLeft: ['title'] }), saved);
    assert.notDeepEqual(getViewColumnAppearance({ ...columns, widths: { title: 200 } }), saved);
    assert.deepEqual(saved, { columnWidths: {}, fixedLeft: [] });
});

test('source-specific status legends and row colors do not reuse requirement lifecycle labels', () => {
    for (const entity of ['bugs', 'bug']) {
        const legends = getViewRowColorLegends(entity);
        assert.ok(legends.status.some(entry => entry.label === '已解决'));
        assert.ok(!legends.status.some(entry => entry.label === '设计中'));
        assert.deepEqual(legends.type.map(entry => entry.label), ['BUG']);
        for (const entry of legends.status) {
            assert.equal(getViewRowColor({ status: entry.values[0] }, 'status', entity), entry.color);
            assert.equal(getViewRowColor({ statusText: entry.label }, 'status', entity), entry.color);
        }
        assert.equal(getViewRowColor({ status: 'closed' }, 'status', entity), 'var(--color-text-text-tertiary)');
    }
    for (const entity of ['tasks', 'mission', 'projects', 'project']) {
        const legends = getViewRowColorLegends(entity);
        assert.ok(!legends.status.some(entry => entry.label === '设计中'));
        for (const entry of legends.status) assert.equal(getViewRowColor({ status: entry.values[0] }, 'status', entity), entry.color);
    }
});

test('task and project status legends match backend enums and ignore stale requirement node labels', async () => {
    const { readFile } = await import('node:fs/promises');
    const cases = [
        { entity: 'tasks', file: 'mission', enumName: 'MissionStatusOptions' },
        { entity: 'projects', file: 'project', enumName: 'ProjectStatusOptions' },
    ];
    for (const entry of cases) {
        const source = await readFile(new URL(`../../../../backend/internal/queryengine/enums/${entry.file}.go`, import.meta.url), 'utf8');
        const enumBody = source.split(`var ${entry.enumName} = []EnumOption{`)[1].split('\n}')[0];
        const options = [...enumBody.matchAll(/Value: "([^"]+)", DisplayName: "([^"]+)"/g)].map(match => ({ value: match[1], label: match[2] }));
        const legend = getViewRowColorLegends(entry.entity).status;
        assert.deepEqual(legend.map(item => ({ value: item.values[0], label: item.label })), options);
        for (const item of legend) {
            assert.equal(getViewRowColor({ status: item.values[0], statusText: '设计中', current_visible_node: '开发中' }, 'status', entry.entity), item.color);
            assert.equal(getViewRowColor({ status_text: item.label }, 'status', entry.entity), item.color);
        }
    }
});
