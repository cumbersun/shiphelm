import assert from 'node:assert/strict';
import test from 'node:test';
import type { EntityQueryResponse } from '@/components/advanced-entity/advancedEntityTypes.js';
import type { RequirementsPageResponse } from '@/types/requirementList.js';
import type { Requirement } from '@/types/requirementWorkflow.js';
import {
    REQUIREMENT_ALL_VIEW_ID,
    buildLegacyRequirementsQuery,
    createRequirementManagementQuery,
    mapLegacyRequirementToManagementRow,
} from './requirementManagementLegacyAdapter.js';
import type { RequirementManagementRow } from './requirementManagementMockApi.js';

const legacyRequirement: Requirement = {
    id: 'requirement-id',
    requirementNo: 'REQ-2026-001',
    title: '旧接口需求',
    description: '',
    projectId: 'project-a',
    projectName: '项目 A',
    priority: 'P1',
    creatorId: 'creator-a',
    creatorName: 'Creator A',
    actualProposer: null,
    expectedGoLive: null,
    participants: {
        PM: [],
        PD: [],
        UI: [],
        DEV: [],
        QC: [],
    },
    members: [
        {
            roleKey: 'PM',
            users: [{ userId: 'pm-a', username: 'sara-pm' }],
        },
        {
            roleKey: 'DEV',
            users: [{ userId: 'dev-a', username: 'ken-dev' }],
        },
    ],
    status: 'in_progress',
    statusText: '验证进行中',
    cards: {},
    updatedAt: 1_718_000_000,
};

const legacyResponse: RequirementsPageResponse = {
    list: [legacyRequirement],
    page: 1,
    pageSize: 20,
    total: 1,
    hasMore: false,
    summary: {
        total: 1,
        inProgress: 1,
        completed: 0,
        terminated: 0,
    },
};

test('maps the legacy requirement DTO into the advanced-list row model', () => {
    const row = mapLegacyRequirementToManagementRow(legacyRequirement);

    assert.equal(row.id, 'requirement-id');
    assert.equal(row.requirementNo, 'REQ-2026-001');
    assert.equal(row.PM, 'sara-pm');
    assert.equal(row.DEV, 'ken-dev');
    assert.equal(row.PD, '-');
    assert.equal(row.members?.[0]?.users[0]?.username, 'sara-pm');
    assert.equal(row.statusText, '进行中');
    assert.deepEqual(row.participantIds, ['pm-a', 'dev-a']);
    assert.equal(row.updatedAt, 1_718_000_000_000);
});

test('converts compatible filters and sorting to the legacy list query', () => {
    const result = buildLegacyRequirementsQuery({
        viewId: REQUIREMENT_ALL_VIEW_ID,
        spaceId: 'space-a',
        page: 2,
        pageSize: 50,
        config: {
            filter: {
                type: 'group',
                logic: 'and',
                children: [
                    { type: 'condition', field: 'projectName', op: 'contains', value: '项目' },
                    { type: 'condition', field: 'status', op: 'eq', value: 'in_progress' },
                ],
            },
            sort: [{ field: 'updatedAt', order: 'desc' }],
        },
    });

    assert.deepEqual(result.query, {
        page: 2,
        pageSize: 50,
        spaceId: 'space-a',
        title: undefined,
        projectName: '项目',
        status: 'in_progress',
        sortField: 'updatedAt',
        sortOrder: 'desc',
    });
    assert.deepEqual(result.warnings, []);
});

test('uses the legacy API only for the all-requirements view', async () => {
    const calls: string[] = [];
    const mockResponse: EntityQueryResponse<RequirementManagementRow> = {
        list: [],
        page: 1,
        pageSize: 20,
        total: 0,
    };
    const query = createRequirementManagementQuery({
        fetchLegacyRequirements: async () => {
            calls.push('legacy');
            return legacyResponse;
        },
        queryMockRequirements: async () => {
            calls.push('mock');
            return mockResponse;
        },
    });

    const allResult = await query({
        viewId: REQUIREMENT_ALL_VIEW_ID,
        config: {},
        page: 1,
        pageSize: 20,
    });
    const tabResult = await query({
        viewId: 'system_created',
        config: { baseView: 'created' },
        page: 1,
        pageSize: 20,
    });

    assert.deepEqual(calls, ['legacy', 'mock']);
    assert.equal(allResult.list[0]?.id, 'requirement-id');
    assert.equal(tabResult, mockResponse);
});
