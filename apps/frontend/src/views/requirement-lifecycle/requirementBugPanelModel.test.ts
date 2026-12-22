import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { buildRequirementBugSearchRequest } from './requirementBugPanelModel.ts';

const panelSource = readFileSync(new URL('./RequirementBugPanelV5.tsx', import.meta.url), 'utf8');

test('builds the requirement Bug query with multi-select and mine filters', () => {
    const request = buildRequirementBugSearchRequest('req-1', {
        keyword: '登录',
        statuses: ['new', 'handling'],
        severities: ['blocker', 'major'],
        mine: 'created',
    });

    assert.equal(request.entity, 'requirement_bug');
    assert.equal(request.requirementId, 'req-1');
    assert.deepEqual(request.sort, [{ key: 'updated_at', direction: 'desc' }]);
    assert.deepEqual(request.filter, {
        logic: 'and',
        children: [
            { logic: 'or', children: [
                { field: 'title', operator: 'contains', value: '登录' },
                { field: 'bug_no', operator: 'contains', value: '登录' },
            ] },
            { field: 'status', operator: 'in', value: ['new', 'handling'] },
            { field: 'severity', operator: 'in', value: ['blocker', 'major'] },
            { field: 'mine_created', operator: 'eq', value: true },
        ],
    });
});

test('uses the assignee mine filter independently and leaves empty filters out', () => {
    const request = buildRequirementBugSearchRequest('req-1', {
        keyword: '  ',
        statuses: [],
        severities: [],
        mine: 'assigned',
    });

    assert.deepEqual(request.filter, {
        logic: 'and',
        children: [{ field: 'mine_assigned', operator: 'eq', value: true }],
    });
});

test('uses Gate UI MultiSelect for status and severity filters', () => {
    assert.match(panelSource, /MultiSelect as GateMultiSelect/);
    assert.match(panelSource, /<GateMultiSelect[\s\S]*?placeholder="全部状态"/);
    assert.match(panelSource, /<GateMultiSelect[\s\S]*?placeholder="全部严重程度"/);
    assert.doesNotMatch(panelSource, /Select as AntdSelect/);
    assert.doesNotMatch(panelSource, /<AntdSelect/);
});

test('uses the Gate UI sm variant for every filter control', () => {
    assert.match(panelSource, /<GateInput\s+size="sm"[\s\S]{0,280}placeholder="查询 BUG 编号/);
    assert.match(panelSource, /<GateMultiSelect\s+size="sm"[\s\S]{0,280}placeholder="全部状态"/);
    assert.match(panelSource, /<GateMultiSelect\s+size="sm"[\s\S]{0,280}placeholder="全部严重程度"/);
    assert.match(panelSource, /<GateSelect\s+size="sm"[\s\S]{0,280}value=\{sortValue/);
});

test('keeps the compact filters in one 28px row', () => {
    assert.match(panelSource, /flex min-w-0 flex-nowrap items-center gap-2/);
    assert.match(panelSource, /<GateInput[\s\S]{0,120}h=\{28\}[\s\S]{0,120}w-\[180px\]/);
    assert.match(panelSource, /<GateMultiSelect[\s\S]{0,180}w-\[120px\][\s\S]{0,180}--gui-multiSelect-h:28px/);
    assert.match(panelSource, /<GateSelect[\s\S]{0,180}h=\{28\}[\s\S]{0,180}w-\[112px\]/);
    assert.match(panelSource, /presentation === 'table' && !readOnly \? \(\s*<RequirementSectionActionButton title="新增缺陷" onClick=\{openCreateBug\}>/);
    assert.match(panelSource, /<div className="ml-auto flex shrink-0 items-center gap-2">[\s\S]*?RequirementSectionActionButton title="新增缺陷"/);
    assert.match(panelSource, /const bugCreateDrawer = !readOnly/);
});

test('uses 28px quick-filter buttons', () => {
    assert.match(panelSource, /className=\{`h-7 rounded-full px-4 text-\[14px\]/);
});

test('renders the creator avatar and labels the action column', () => {
    assert.match(panelSource, /id: 'actions',[\s\S]{0,80}header: '操作'/);
    assert.match(panelSource, /avatarUrl: bug\.createdByAvatarUrl/);
    assert.doesNotMatch(panelSource, /<span className="truncate text-\[12px\] text-\[var\(--app-text\)\]" title=\{bug\.createdByName/);
});

test('shows creator details with the same hover avatar card as assignees', () => {
    assert.match(panelSource, /function BugUserHoverAvatar/);
    assert.match(panelSource, /<BugUserHoverAvatar[\s\S]{0,240}userName: bug\.createdByName \|\| bug\.createdById \|\| '-'/);
    assert.match(panelSource, /avatarUrl: bug\.createdByAvatarUrl/);
    assert.doesNotMatch(panelSource, /id: 'creator',[\s\S]{0,500}<GateAvatar/);
});

test('uses the same DataTable foundation as Bug management', () => {
    assert.match(panelSource, /DataTable,[^\n]+type DataTableColumnDef/);
    assert.match(panelSource, /MANAGEMENT_DATA_TABLE_CLASS_NAME/);
    assert.match(panelSource, /<DataTable<BugListItem>/);
    assert.doesNotMatch(panelSource, /Table as GateTable|<GateTable\.Container/);
});

test('removes the Gate Table gradient container and reuses the Bug management header class', () => {
    assert.doesNotMatch(panelSource, /GateTable\.Container|!bg-none/);
    assert.match(panelSource, /tableClassName=\{MANAGEMENT_DATA_TABLE_CLASS_NAME\}/);
    assert.match(panelSource, /stickyHeader=\{false\}/);
    assert.match(panelSource, /bordered=\{false\}/);
    assert.match(panelSource, /surface=\{false\}/);
});

test('uses compact metadata columns so the title retains the flexible width', () => {
    assert.match(panelSource, /id: 'status',[\s\S]*?meta: \{ width: 96/);
    assert.match(panelSource, /id: 'severity',[\s\S]*?meta: \{ width: 56/);
    assert.match(panelSource, /id: 'assignee',[\s\S]*?meta: \{ width: 56/);
    assert.match(panelSource, /id: 'creator',[\s\S]*?meta: \{ width: 56/);
});

test('keeps the DataTable full-width with its stable built-in row hover', () => {
    assert.match(panelSource, /className="w-full !overflow-visible !rounded-none !border-0"/);
    assert.doesNotMatch(panelSource, /hover:shadow|hover:-translate/);
});

test('excludes closed and suspended bugs through the existing status operator', () => {
    const request = buildRequirementBugSearchRequest('req-1', {
        keyword: '',
        statuses: [],
        severities: [],
        mine: undefined,
        excludedStatuses: ['closed', 'suspended'],
    });
    assert.deepEqual(request.filter, {
        logic: 'and',
        children: [{ field: 'status', operator: 'all_not_in', value: ['closed', 'suspended'] }],
    });
});

test('sorts Bug numbers through the numeric server field', () => {
    const request = buildRequirementBugSearchRequest('req-1', {
        keyword: '', statuses: ['new'], severities: [], mine: 'assigned', sort: 'bugNo:desc',
    });
    assert.deepEqual(request.sort, [{ key: 'bug_seq', direction: 'desc' }]);
    assert.match(panelSource, /value: 'bugNo:desc', label: 'BUG 编号降序'/);
});

test('shows the requirement Bug filters on the leftover table and leaves closed statuses unchecked', () => {
    assert.match(panelSource, /if \(presentation === 'table'\)/);
    assert.match(panelSource, /\{bugFilters\}/);
    assert.match(panelSource, /REMAINING_ISSUE_UNCHECKED_STATUSES = new Set\(\['closed', 'suspended'\]\)/);
    assert.match(panelSource, /REMAINING_ISSUE_UNCHECKED_STATUSES\.has\(option\.value\)/);
    assert.match(panelSource, /presentation === 'table' \? null : \(/);
    assert.match(panelSource, /mine: presentation === 'table' \? undefined : mineFilter/);
});

test('loads status filters from the shared server options instead of the display dictionary', () => {
    assert.match(panelSource, /queryFn: fetchRequirementBugStatusOptions/);
    assert.match(panelSource, /data=\{statusOptionsQuery.data \?\? \[\]\}/);
    assert.doesNotMatch(panelSource, /data=\{Object.entries\(BUG_STATUS_LABELS\)/);
});

for (const keyword of ['BUG-3438', '3438', 'bug-3438']) {
    test(`searches title or number for ${keyword} while retaining requirement scope`, () => {
        const request = buildRequirementBugSearchRequest('req-1', {
            keyword: ` ${keyword} `, statuses: ['new'], severities: [], mine: undefined,
        });
        assert.equal(request.requirementId, 'req-1');
        assert.deepEqual(request.filter.children?.[0], { logic: 'or', children: [
            { field: 'title', operator: 'contains', value: keyword },
            { field: 'bug_no', operator: 'contains', value: keyword },
        ] });
        assert.deepEqual(request.filter.children?.[1], { field: 'status', operator: 'in', value: ['new'] });
    });
}
