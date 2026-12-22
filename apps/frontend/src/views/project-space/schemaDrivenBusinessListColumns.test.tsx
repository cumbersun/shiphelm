/**
 * @file src/views/project-space/schemaDrivenBusinessListColumns.test.tsx
 * @module project-space
 * @description 项目、需求与 BUG 列表业务线列的 Schema 驱动回归测试。
 * @owner black-fe, miquel-fe, wick-fe
 */
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { renderToStaticMarkup } from 'react-dom/server';
import type { QueryPlatformSchema } from '@/api/queryPlatformApi';
import { createDefaultEntityViewConfig } from '@/components/advanced-entity/advancedEntityModel';
import { mapQuerySchemaToColumns } from '@/components/advanced-entity/queryViewPageModel';
import { createRequirementManagementConfig } from './requirementManagementConfig';

const projectPageSource = readFileSync(new URL('./project-manage/table/ProjectSpaceProjectsPage.tsx', import.meta.url), 'utf8');
const bugWorkspaceSource = readFileSync(new URL('./bugs/BugsWorkspace.tsx', import.meta.url), 'utf8');
const requirementScheduleCellSource = readFileSync(
    new URL('../../components/advanced-entity/RequirementScheduleCell.tsx', import.meta.url),
    'utf8',
);

function createSchema(
    entity: string,
    fields: QueryPlatformSchema['fieldGroups'][number]['fields'],
): QueryPlatformSchema {
    return {
        entity,
        fieldGroups: [{
            dataType: 'text',
            displayName: '列表字段',
            fields,
        }],
    };
}

test('builds project and Bug column settings only from columnable Schema fields', () => {
    const projectColumns = mapQuerySchemaToColumns(createSchema('project', [
        {
            key: 'name',
            label: '项目名称',
            dataType: 'text',
            capability: { columnable: true },
            columnDisplay: { jsonPath: '$.name' },
        },
        {
            key: 'project_source',
            label: '项目来源',
            dataType: 'enum',
            capability: { columnable: true },
            columnDisplay: { jsonPath: '$.projectSource', dictKey: 'projectSource' },
        },
        {
            key: 'internal',
            label: '内部字段',
            dataType: 'text',
            capability: { columnable: false },
            columnDisplay: { jsonPath: '$.internal' },
        },
    ]));
    const bugColumns = mapQuerySchemaToColumns(createSchema('bug', [
        {
            key: 'title',
            label: 'Bug 标题',
            dataType: 'text',
            capability: { columnable: true },
            columnDisplay: { jsonPath: '$.title' },
        },
        {
            key: 'discovery_method',
            label: '缺陷发现手段',
            dataType: 'enum',
            capability: { columnable: true },
            columnDisplay: { jsonPath: '$.discoveryMethod', dictKey: 'discoveryMethod' },
        },
        {
            key: 'hidden',
            label: '隐藏字段',
            dataType: 'text',
            capability: { columnable: false },
            columnDisplay: { jsonPath: '$.hidden' },
        },
    ]));

    assert.deepEqual(projectColumns.map((column) => column.key), ['name', 'project_source']);
    assert.deepEqual(bugColumns.map((column) => column.key), ['title', 'discovery_method']);
    assert.match(projectPageSource, /createProjectSchemaColumnDefs\(projectEntityView\?\.columns \?\? \[\]\)/);
    assert.match(projectPageSource, /PROJECT_DEFAULT_VISIBLE_PRESET_KEY_SET/);
    assert.match(projectPageSource, /PROJECT_COLUMN_DISPLAY_ORDER\.indexOf/);
    assert.match(projectPageSource, /columns=\{projectColumnDefs\}/);
    assert.match(projectPageSource, /columns: projectEntityView!\.columns/);
    assert.match(projectPageSource, /const debouncedProjectKeyword = useDebounce\(projectKeyword, \{ wait: 300 \}\)/);
    assert.match(projectPageSource, /keyword: debouncedProjectKeyword\.trim\(\) \|\| undefined/);
    assert.match(projectPageSource, /placeholder="按标题查找"/);
    assert.match(bugWorkspaceSource, /BUG_DEFAULT_HIDDEN_COLUMNS = new Set\(\['note'\]\)/);
    assert.match(bugWorkspaceSource, /BUG_COLUMN_DISPLAY_ORDER = \['bugNo', 'title'/);
    assert.match(bugWorkspaceSource, /isBugBuiltinListView/);
    assert.match(bugWorkspaceSource, /createBugSchemaColumnDefs\(bugListSchemaColumns\)/);
    assert.match(bugWorkspaceSource, /columns=\{bugColumnDefs\}/);
    assert.match(bugWorkspaceSource, /columns: entityViewState!\.columns/);
    assert.match(bugWorkspaceSource, /const debouncedKeyword = useDebounce\(keyword, \{ wait: 300 \}\)/);
    assert.match(bugWorkspaceSource, /placeholder="按标题查找"/);
    assert.doesNotMatch(bugWorkspaceSource, /搜索 BUG 编号 \/ 标题/);
});

test('renders project business-line columns as plain text instead of tags', () => {
    assert.match(projectPageSource, /useSchemaBusinessValue[\s\S]*?truncate text-\[14px\] font-normal/);
    assert.doesNotMatch(
        projectPageSource,
        /useSchemaBusinessValue[\s\S]*?<Tag variant="mono" tone="brand"/,
    );
});

test('builds requirement column settings from Schema and keeps schedule opt-in', () => {
    const schema = createSchema('requirement', [
        {
            key: 'title',
            label: '需求标题',
            dataType: 'text',
            capability: { columnable: true },
            columnDisplay: { jsonPath: '$.title' },
        },
        {
            key: 'current_visible_node',
            label: '需求状态',
            dataType: 'enum',
            capability: { columnable: true, filterable: true },
            columnDisplay: { jsonPath: '$.statusText' },
        },
        {
            key: 'status',
            label: '状态',
            dataType: 'enum',
            capability: { columnable: false, filterable: true },
            columnDisplay: { jsonPath: '$.status' },
        },
        {
            key: 'node_schedules',
            label: '需求排期',
            dataType: 'object',
            capability: { columnable: true },
        },
        {
            key: 'internal',
            label: '内部字段',
            dataType: 'text',
            capability: { columnable: false },
            columnDisplay: { jsonPath: '$.internal' },
        },
    ]);
    const config = createRequirementManagementConfig({
        schema,
        fields: [
            { key: 'current_visible_node', label: '需求状态', type: 'enum', operators: ['eq', 'neq', 'in'] },
            { key: 'status', label: '状态', type: 'enum', operators: ['eq', 'neq', 'in'] },
        ],
        collaboratorOptions: [],
        loadFieldOptions: async () => [],
    });
    const defaultConfig = createDefaultEntityViewConfig(config.columns);
    const scheduleColumn = config.columns.find((column) => column.key === 'node_schedules');
    const scheduleHeaderMarkup = renderToStaticMarkup(<>{scheduleColumn?.header}</>);

    assert.deepEqual(config.columns.map((column) => column.key), [
        'title',
        'current_visible_node',
        'node_schedules',
    ]);
    assert.deepEqual(defaultConfig.columns?.visible, ['title', 'current_visible_node']);
    assert.deepEqual(defaultConfig.columns?.order, ['title', 'current_visible_node', 'node_schedules']);
    assert.equal(config.columns.find((column) => column.key === 'current_visible_node')?.label, '需求状态');
    assert.equal(config.fields.find((field) => field.key === 'current_visible_node')?.label, '需求状态');
    assert.equal(config.fields.find((field) => field.key === 'status')?.label, '状态');
    assert.match(scheduleHeaderMarkup, /需求排期/);
    assert.match(scheduleHeaderMarkup, /节点/);
    assert.match(scheduleHeaderMarkup, /负责人/);
    assert.match(scheduleHeaderMarkup, /排期/);
    assert.match(
        requirementScheduleCellSource,
        /SCHEDULE_CONTAINER_CLASS = '-mx-2 w-\[calc\(100%\+16px\)\] max-w-\[calc\(100%\+16px\)\] overflow-hidden'/,
    );
    assert.match(requirementScheduleCellSource, /grid-cols-\[minmax\(0,7fr\)_minmax\(0,8fr\)_minmax\(0,11fr\)\]/);
    assert.doesNotMatch(requirementScheduleCellSource, /min-w-\[560px\]/);
    assert.doesNotMatch(requirementScheduleCellSource, /CircleMinus/);
    assert.match(requirementScheduleCellSource, /CalendarDays size=\{16\}/);
    assert.match(requirementScheduleCellSource, /min-h-\[44px\]/);
    assert.match(requirementScheduleCellSource, /index === schedules\.length - 1/);
    assert.match(requirementScheduleCellSource, /\[border-bottom-color:var\(--app-border\)\]/);
});
