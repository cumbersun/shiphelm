/**
 * @file src/views/project-space/project-manage/detail/projectRelatedRequirementsQuery.test.ts
 * @module project-space/project-manage/detail
 * @description 项目关联需求查询配置回归测试。
 * @owner miquel-fe
 */
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import type { EntityFieldDef } from '@/components/advanced-entity/advancedEntityTypes';
import { buildEntityListPreferenceStorageKey, saveEntityListPreferences } from '@/components/advanced-entity/entityListPreferenceStorage';
import { normalizeEntityGroupBy } from '@/components/advanced-entity/advancedEntityModel';
import {
    applyProjectRelatedRequirementsColumnWidths,
    buildProjectRelatedRequirementsConfig,
    buildProjectRelatedRequirementsListPreferenceContext,
    loadProjectRelatedRequirementsGroupBy,
    mapRequirementManagementRowToRequirement,
    resolveProjectRelatedRequirementsColumnOrder,
    resolveProjectRelatedRequirementsDefaultVisibleKeys,
    saveProjectRelatedRequirementsGroupBy,
} from './projectRelatedRequirementsQuery';
import type { RequirementListColumnOption } from '@/views/project-space/requirementManagementConfig';

const fields: EntityFieldDef[] = [
    {
        key: 'project',
        label: '所属项目',
        type: 'relation',
        operators: ['eq'],
        groupable: false,
        sortable: false,
    },
    {
        key: 'created_at',
        label: '创建时间',
        type: 'date',
        operators: ['eq'],
        groupable: false,
        sortable: true,
    },
    {
        key: 'status',
        label: '需求状态',
        type: 'enum',
        operators: ['eq'],
        groupable: true,
        sortable: false,
    },
    {
        key: 'priority',
        label: '优先级',
        type: 'enum',
        operators: ['eq'],
        groupable: true,
        sortable: false,
    },
];

test('buildProjectRelatedRequirementsConfig pins the current project with created_at desc sort', () => {
    const config = buildProjectRelatedRequirementsConfig('project-1', fields);
    assert.equal(config.baseView, 'all');
    assert.deepEqual(config.sort, [{ field: 'created_at', order: 'desc' }]);
    assert.equal(config.filter?.type, 'group');
    assert.deepEqual(config.filter?.children, [{
        type: 'condition',
        field: 'project',
        op: 'eq',
        value: 'project-1',
    }]);
});

test('buildProjectRelatedRequirementsConfig forwards groupBy for server-side grouping', () => {
    const config = buildProjectRelatedRequirementsConfig('project-1', fields, ['status']);
    assert.deepEqual(config.groupBy, ['status']);
});

test('resolves project related requirement default visible columns from schema keys', () => {
    const columns: RequirementListColumnOption[] = [
        { key: 'title', label: '需求名称', width: 290 },
        { key: 'priority', label: '优先级', width: 155 },
        { key: 'current_visible_node', label: '需求状态', width: 140 },
        { key: 'planned_online_at', label: '预计上线时间', width: 128 },
        { key: 'lead_business', label: '主导业务线', width: 160 },
        { key: 'pd', label: 'PD', width: 240 },
        { key: 'pm', label: 'PM', width: 245 },
        { key: 'project', label: '所属项目', width: 280 },
    ];
    assert.deepEqual(
        resolveProjectRelatedRequirementsDefaultVisibleKeys(columns, [{
            key: 'current_visible_node',
            label: '需求状态',
            jsonPath: '$.statusText',
        }, {
            key: 'planned_online_at',
            label: '预计上线时间',
            jsonPath: '$.expectedGoLive',
        }, {
            key: 'lead_business',
            label: '主导业务线',
            jsonPath: '$.leadBusiness',
        }]),
        [
            'title',
            'priority',
            'current_visible_node',
            'planned_online_at',
            'lead_business',
            'pd',
            'pm',
        ],
    );
});

test('orders default visible columns by the project detail design before other list columns', () => {
    const columns: RequirementListColumnOption[] = [
        { key: 'project', label: '所属项目', width: 280 },
        { key: 'title', label: '需求名称', width: 290 },
        { key: 'priority', label: '优先级', width: 155 },
        { key: 'current_visible_node', label: '需求状态', width: 140 },
        { key: 'planned_online_at', label: '预计上线时间', width: 128 },
        { key: 'lead_business', label: '主导业务线', width: 160 },
        { key: 'pd', label: 'PD', width: 240 },
        { key: 'pm', label: 'PM', width: 245 },
    ];
    assert.deepEqual(
        resolveProjectRelatedRequirementsColumnOrder(columns),
        [
            'title',
            'priority',
            'current_visible_node',
            'planned_online_at',
            'lead_business',
            'pd',
            'pm',
            'project',
        ],
    );
});

test('applyProjectRelatedRequirementsColumnWidths uses compact defaults for known columns', () => {
    const columns: RequirementListColumnOption[] = [
        { key: 'title', label: '需求名称', width: 290, minWidth: 220 },
        { key: 'priority', label: '优先级', width: 155, minWidth: 82 },
        { key: 'current_visible_node', label: '需求状态', width: 140, minWidth: 120 },
        { key: 'planned_online_at', label: '预计上线时间', width: 128 },
        { key: 'lead_business', label: '主导业务线', width: 160 },
        { key: 'pd', label: 'PD', width: 240, minWidth: 96 },
        { key: 'pm', label: 'PM', width: 245, minWidth: 96 },
        { key: 'project', label: '所属项目', width: 280, minWidth: 120 },
    ];
    const compact = applyProjectRelatedRequirementsColumnWidths(columns);
    assert.equal(compact.find((column) => column.key === 'title')?.width, 200);
    assert.equal(compact.find((column) => column.key === 'priority')?.width, 96);
    assert.equal(compact.find((column) => column.key === 'current_visible_node')?.width, 104);
    assert.equal(compact.find((column) => column.key === 'pd')?.width, 112);
    assert.equal(compact.find((column) => column.key === 'project')?.width, 210);
});

test('mapRequirementManagementRowToRequirement merges query column values', () => {
    const requirement = mapRequirementManagementRowToRequirement({
        id: 'req-1',
        title: '需求 A',
        summary: '摘要',
        projectName: '项目 A',
        status: 'in_progress',
        statusText: '进行中',
        priority: 'P2',
        PM: '-',
        PD: '-',
        DEV: '-',
        QC: '-',
        updatedAt: 1_700_000_000_000,
        creatorId: 'user-1',
        participantIds: [],
        watcherIds: [],
        favoriteUserIds: [],
        queryColumnValues: {
            expectedGoLive: '2026-01-01',
            leadBusiness: '业务线 A',
        },
    }, 'project-1');
    assert.equal(requirement.id, 'req-1');
    assert.equal(requirement.projectId, 'project-1');
    assert.equal(requirement.expectedGoLive, '2026-01-01');
    assert.equal(requirement.businessName, '业务线 A');
});

test('persists related requirement grouping per project via entity list preferences', () => {
    const storage = {
        values: new Map<string, string>(),
        getItem(key: string) { return this.values.get(key) ?? null; },
        setItem(key: string, value: string) { this.values.set(key, value); },
        removeItem(key: string) { this.values.delete(key); },
    };

    const projectOneContext = buildProjectRelatedRequirementsListPreferenceContext('project-1', 'space-1', 'user-1');
    const projectTwoContext = buildProjectRelatedRequirementsListPreferenceContext('project-2', 'space-1', 'user-1');

    assert.equal(projectOneContext.viewId, 'project-related:project-1');
    assert.equal(
        buildEntityListPreferenceStorageKey(projectOneContext),
        'aicp.advanced-entity.list-preferences.v2.requirements.space-1.user-1.project-related%3Aproject-1',
    );

    saveProjectRelatedRequirementsGroupBy(projectOneContext, ['status', 'priority'], storage);
    saveProjectRelatedRequirementsGroupBy(projectTwoContext, ['priority'], storage);

    assert.deepEqual(loadProjectRelatedRequirementsGroupBy(projectOneContext, fields, storage), ['status', 'priority']);
    assert.deepEqual(loadProjectRelatedRequirementsGroupBy(projectTwoContext, fields, storage), ['priority']);
    assert.notEqual(
        buildEntityListPreferenceStorageKey(projectOneContext),
        buildEntityListPreferenceStorageKey(projectTwoContext),
    );

    saveProjectRelatedRequirementsGroupBy(projectOneContext, [], storage);
    assert.deepEqual(loadProjectRelatedRequirementsGroupBy(projectOneContext, fields, storage), []);
});

test('loads stored groupBy before schema fields are available', () => {
    const storage = {
        values: new Map<string, string>(),
        getItem(key: string) { return this.values.get(key) ?? null; },
        setItem(key: string, value: string) { this.values.set(key, value); },
        removeItem(key: string) { this.values.delete(key); },
    };
    const context = buildProjectRelatedRequirementsListPreferenceContext('project-1', 'space-1', 'user-1');
    saveEntityListPreferences(context, { groupBy: ['custom_field'] }, storage);
    assert.deepEqual(loadProjectRelatedRequirementsGroupBy(context, [], storage), ['custom_field']);
    assert.deepEqual(normalizeEntityGroupBy(['custom_field'], []), ['custom_field']);
});

test('ProjectRequirementsTab hydrates related requirement grouping before persisting changes', () => {
    const source = readFileSync(new URL('./tabs/ProjectRequirementsTab.tsx', import.meta.url), 'utf8');
    assert.match(source, /loadProjectRelatedRequirementsGroupBy\([\s\S]*?listPreferenceContext/);
    assert.match(source, /saveProjectRelatedRequirementsGroupBy\(listPreferenceContext, groupBy\)/);
    assert.match(source, /hydratedPreferenceKey !== preferenceKey/);
    assert.match(source, /skipNextGroupBySaveRef/);
    assert.match(source, /canPersistGroupPreferences/);
    assert.match(source, /Boolean\(spaceId\?\.trim\(\)\)/);
    assert.match(source, /buildEntityListPreferenceStorageKey/);
    assert.match(source, /buildProjectRelatedRequirementsListPreferenceContext/);
});

test('ProjectRequirementsTab refreshes related requirements in place after creating one', () => {
    const source = readFileSync(new URL('./tabs/ProjectRequirementsTab.tsx', import.meta.url), 'utf8');
    assert.match(source, /const handleRequirementCreated = \(\) => \{[\s\S]*?setListRefreshKey\(\(current\) => current \+ 1\)/);
    assert.match(source, /<CreateRequirementPage[\s\S]*?navigateAfterCreated=\{false\}[\s\S]*?onCreated=\{handleRequirementCreated\}/);
});

test('overview latest progress uses the same activity content layout as the activity tab', () => {
    const source = readFileSync(new URL('./components/ProjectDetailOverviewPanel.tsx', import.meta.url), 'utf8');
    assert.match(source, /className="activity-timeline__content"/);
    assert.doesNotMatch(source, /whitespace-pre-wrap[\s\S]*ActivityContent/);
});
