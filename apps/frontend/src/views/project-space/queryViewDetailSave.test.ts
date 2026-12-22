import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import ts from 'typescript';
import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { TASK_STATUSES } from './task-management/taskManagementModel';

const source = readFileSync(new URL('./QueryViewDetailPage.tsx', import.meta.url), 'utf8');

test('initializes the editable draft only from the current visit response, never the old cached view', () => {
    assert.match(source, /const viewQuery = useQueryViewDetailQuery\(viewId, !deleting\)/);
    assert.match(source, /if \(!viewQuery\.hydrationData \|\| viewQuery\.hydrationData\.id !== viewId \|\| !metadataQuery\.data\) return/);
    assert.match(source, /const nextDraft = createDraftFromDto\(\s*viewQuery\.hydrationData,/);
});

test('saves basic information immediately through the shared view update flow', () => {
    assert.match(
        source,
        /const saved = await persistDraft\(nextDraft, \{\s*persistConfig: false,\s*preserveLocalConfig: true,\s*successMessage: '基本信息已保存',\s*\}\);\s*if \(saved\) setBasicInfoOpen\(false\);/s,
    );
    assert.match(source, /submitting=\{saving\}/);
});

test('keeps the page save button connected to the same view update flow', () => {
    assert.match(
        source,
        /const handleSave = async \(\) => \{\s*if \(!draft\) return;\s*await persistDraft\(draft\);\s*\};/s,
    );
});

test('keeps the saved grouping when hydrating and resaving the detail draft', () => {
    assert.match(source, /config: buildQueryViewDetailConfig\(\s*mapped\.config,/s);
    assert.doesNotMatch(source, /groupBy:\s*undefined/);
    assert.match(
        source,
        /config: persistConfig \? candidateDraft\.config : undefined/,
    );
});

test('keeps the title search keyword as temporary page state', () => {
    assert.match(source, /const \[keyword, setKeyword\] = useState\(''\)/);
    assert.match(source, /const debouncedKeyword = useDebounce\(keyword, \{ wait: 300 \}\)/);
    assert.match(source, /value=\{keyword\}/);
    assert.match(
        source,
        /onChange=\{\(event\) => \{\s*setKeyword\(event\.target\.value\);\s*setPage\(1\);\s*\}\}/s,
    );
    assert.doesNotMatch(
        source,
        /updateConfig\(\(config\) => \(\{ \.\.\.config, keyword:/,
    );
});

test('shows the saved filter count before the filter popover is opened', () => {
    assert.match(
        source,
        /value=\{filterOpen \? filterDraft : draft\.config\.filter\}/,
    );
    assert.match(
        source,
        /if \(open\) \{\s*setSortOpen\(false\);\s*setGroupOpen\(false\);\s*setFilterDraft\(draft\.config\.filter\);\s*\}/s,
    );
});

test('uses the shared two-level header for requirement schedule columns', () => {
    assert.match(
        source,
        /const isScheduleColumn = isRequirementScheduleColumn\(column\)/,
    );
    assert.match(
        source,
        /nested=\{isScheduleColumn\}/,
    );
    assert.match(
        source,
        /return <RequirementScheduleCell schedules=\{readRequirementNodeSchedules\(row, column\)\} \/>;/,
    );
});

test('renders the view result table with the renewed DataTable', () => {
    assert.match(source, /<DataTable/);
    assert.match(source, /<Pagination/);
    assert.doesNotMatch(source, /<Table[<\s]/);
});

test('reuses shared entity list tag cells for status priority and client type columns', () => {
    assert.match(source, /from '@\/components\/advanced-entity\/entityListTagCells'/);
    assert.match(source, /renderEntityPriorityTag/);
    assert.match(source, /renderEntityClientTypeTags/);
    assert.match(source, /kind === 'clientType'/);
    assert.doesNotMatch(source, /getBugStatusClass/);
    assert.doesNotMatch(source, /getBugSeverityClass/);
});

test('writes standard query names for opened view objects instead of previewId', () => {
    assert.match(source, /function readQueryViewOpenedObjectId/);
    assert.match(source, /function mergeQueryViewOpenedObjectSearchParams/);
    assert.match(source, /params\.set\(PROJECT_ID_QUERY_PARAM, id\)/);
    assert.match(source, /params\.set\(BUG_ID_QUERY_PARAM, id\)/);
    assert.match(source, /mergeRequirementDrawerShareSearchParams/);
    assert.match(source, /initialWorkItemId=\{openedWorkItemId\}/);
    assert.doesNotMatch(source, /next\.set\('previewId'/);
});


test('renders mission status with the same labels as task details instead of bug statuses', () => {
    assert.match(source, /import \{ TASK_STATUSES, type TaskStatus \} from '\.\/task-management\/taskManagementModel'/);
    assert.match(source, /if \(entity === 'tasks'\) \{[\s\S]*?TASK_STATUSES\[raw as TaskStatus\]/);
});

test('uses the shared Tabler document icon for task view titles', () => {
    assert.match(source, /kind === 'title' && \(entity === 'requirements' \|\| entity === 'tasks' \|\| entity === 'feedbacks'\) \? <IconFileDescription/);
});

// Execute the actual status renderer, isolating only unrelated entity renderers and the UI primitive.
test('task view renders all four mission status labels even when a conflicting dictionary label exists', () => {
    const start = source.indexOf('function renderQueryViewStatus(');
    const end = source.indexOf('function getQueryViewColumnPresentation', start);
    const compiled = ts.transpileModule(source.slice(start, end), {
        compilerOptions: { jsx: ts.JsxEmit.React, module: ts.ModuleKind.CommonJS },
    }).outputText;
    const renderStatus = new Function('React', 'CodriveTag', 'TASK_STATUSES', `${compiled}; return renderQueryViewStatus;`)(React, 'span', TASK_STATUSES);
    for (const [status, expected] of Object.entries(TASK_STATUSES)) {
        const markup = renderToStaticMarkup(renderStatus('tasks', status, '错误的状态文案'));
        assert.ok(markup.includes(expected), `${status} must display ${expected}`);
        assert.ok(!markup.includes('错误的状态文案'));
    }
});


test('detail defaults to freezing the first visible column and preserves explicit unpinning and saved frozen columns', () => {
    const start = source.indexOf('function createColumnConfig(');
    const end = source.indexOf('function buildCollaborators(', start);
    const compiled = ts.transpileModule(source.slice(start, end), {
        compilerOptions: { module: ts.ModuleKind.CommonJS },
    }).outputText;
    const createColumns = new Function(`${compiled}; return createColumnConfig;`)();
    const keys = ['title', 'status', 'priority'];
    assert.deepEqual(createColumns(keys, [], {}).fixedLeft, ['title']);
    assert.deepEqual(createColumns(keys, [], {}, []).fixedLeft, []);
    assert.deepEqual(createColumns(keys, ['status', 'title'], {}).fixedLeft, ['status']);
    assert.deepEqual(createColumns(keys, [], {}, ['title', 'status']).fixedLeft, ['title', 'status']);
    assert.deepEqual(createColumns(keys, [], {}, ['removed']).fixedLeft, []);
    assert.deepEqual(createColumns([], [], {}).fixedLeft, []);
});

test('filter panel omits the terminated toggle and applying filters preserves saved management settings', () => {
    assert.doesNotMatch(source, /显示已终止数据|filterShowTerminated|setFilterShowTerminated/);
    const applyBlock = source.slice(source.indexOf('onApply={() => {'), source.indexOf('searchUserOptions={searchQueryUsers}'));
    assert.match(applyBlock, /\.\.\.current,/);
    assert.match(applyBlock, /filter: completeViewFilter\(filterDraft\)/);
    assert.doesNotMatch(applyBlock, /management:/);
});

test('list and grouping queries use user filters without legacy terminated exclusions', () => {
    assert.doesNotMatch(source, /applyViewTerminatedScope|management\.showTerminated/);
    assert.equal((source.match(/applyFixedViewScope\(built\.request\.filter, draft\.management\)/g) ?? []).length, 3);
});
