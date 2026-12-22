import assert from 'node:assert/strict';
import test from 'node:test';
import {
    buildProjectAgentContextOverride,
    isProjectAgentContextOverride,
} from './projectAgentContext.ts';

test('builds a readable project detail context for embedded drawers', () => {
    const override = buildProjectAgentContextOverride({
        projectId: ' project-1 ',
        name: ' 核心交易 ',
        spaceId: ' space-1 ',
        spaceName: ' 交易平台 ',
        updatedAt: 1785292800,
        currentUserRoles: [' PM ', 'QC'],
    });

    assert.deepEqual(override, {
        context: {
            page_type: 'project_detail',
            page_context_id: 'project-1',
            entity: {
                type: 'project_detail',
                id: 'project-1',
                space_id: 'space-1',
                space_name: '交易平台',
                title: '核心交易',
                version: '1785292800',
                current_user_role: 'PM',
                current_user_roles: ['PM', 'QC'],
            },
        },
        label: '项目 · 核心交易',
    });
});

test('uses a generic label while project detail is loading', () => {
    const override = buildProjectAgentContextOverride({
        projectId: 'project-2',
    });

    assert.equal(override.context.page_context_id, 'project-2');
    assert.deepEqual(override.context.entity, {
        type: 'project_detail',
        id: 'project-2',
    });
    assert.equal(override.label, '项目详情');
});

test('only clears the override owned by the closing project drawer', () => {
    const override = buildProjectAgentContextOverride({
        projectId: 'project-1',
        name: '核心交易',
    });

    assert.equal(isProjectAgentContextOverride(override, 'project-1'), true);
    assert.equal(isProjectAgentContextOverride(override, 'project-2'), false);
    assert.equal(
        isProjectAgentContextOverride(
            {
                context: {
                    page_type: 'requirement_detail',
                    page_context_id: 'project-1',
                },
                label: '需求详情',
            },
            'project-1',
        ),
        false,
    );
});
