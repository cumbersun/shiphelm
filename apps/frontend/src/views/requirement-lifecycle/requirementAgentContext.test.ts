import assert from 'node:assert/strict';
import test from 'node:test';
import type { Requirement } from '@/types/requirementWorkflow';
import {
    buildRequirementAgentEntity,
    buildRequirementAgentNodeContext,
} from './requirementAgentContext.ts';

test('builds ordered Agent nodes from phases and selects the first ordered active node', () => {
    const phases: Requirement['phases'] = [
        {
            phaseCode: 'M4',
            phaseName: '协同交付',
            phaseOrder: 4,
            cards: [
                { nodeCode: 'V5', title: '联调', status: 'active', series: 'V', sortOrder: 2 },
                { nodeCode: 'V3', title: '开发', status: 'active', series: 'V', sortOrder: 1 },
            ],
        },
        {
            phaseCode: 'M3',
            phaseName: '方案确认',
            phaseOrder: 3,
            cards: [
                { nodeCode: 'P5', title: 'PRD 精化', status: 'pending', series: 'P', sortOrder: 2 },
                { nodeCode: 'P3', title: 'PRD 生成', status: 'done', series: 'P', sortOrder: 1 },
            ],
        },
    ];

    const result = buildRequirementAgentNodeContext(phases);

    assert.deepEqual(result.nodes.map((node) => node.node_code), ['P3', 'P5', 'V3', 'V5']);
    assert.equal(result.currentNode?.node_code, 'V3');
});

test('selects the first ordered unfinished phase card when no node is active', () => {
    const phases: Requirement['phases'] = [
        {
            phaseCode: 'M3',
            phaseName: '方案确认',
            phaseOrder: 3,
            cards: [
                { nodeCode: 'P5', title: 'PRD 精化', status: 'pending', series: 'P', sortOrder: 2 },
                { nodeCode: 'P3', title: 'PRD 生成', status: 'skipped', series: 'P', sortOrder: 1 },
                { nodeCode: 'research_1', title: '需求方案设计', status: 'pending', series: 'P', sortOrder: 3 },
            ],
        },
    ];

    const result = buildRequirementAgentNodeContext(phases);

    assert.equal(result.currentNode?.node_code, 'P5');
});

test('uses the user-focused node instead of the active workflow node', () => {
    const phases: Requirement['phases'] = [
        {
            phaseCode: 'M3',
            phaseName: '方案确认',
            phaseOrder: 3,
            cards: [
                {
                    id: 'node-p3',
                    nodeCode: 'P3',
                    title: '需求文档生成',
                    status: 'active',
                    series: 'P',
                    sortOrder: 1,
                },
                {
                    id: 'node-p5',
                    nodeCode: 'P5',
                    title: 'PRD 持续精化',
                    status: 'pending',
                    series: 'P',
                    sortOrder: 2,
                },
            ],
        },
    ];

    const result = buildRequirementAgentNodeContext(phases, 'node-p5');

    assert.equal(result.currentNode?.node_code, 'P5');
});

test('keeps the current space in an embedded requirement detail override', () => {
    const entity = buildRequirementAgentEntity({
        requirementId: 'REQ-1',
        title: '侧边预览需求',
        updatedAt: 1784692776,
        spaceId: 'space-1',
        currentUserRole: 'PD',
        currentUserRoles: ['QC'],
        phases: [],
        members: [],
    });

    assert.equal(entity.type, 'requirement_detail');
    assert.equal(entity.id, 'REQ-1');
    assert.equal(entity.space_id, 'space-1');
    assert.equal(entity.current_user_role, 'PD');
    assert.deepEqual(entity.current_user_roles, ['QC']);
});
