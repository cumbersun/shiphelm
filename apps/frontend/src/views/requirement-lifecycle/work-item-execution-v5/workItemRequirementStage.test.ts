import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import type { MulticaBinding } from '@/api/multicaApi';
import type { WorkItem } from '@/types/requirementWorkflow';
import { resolveWorkItemRequirementStage } from './workItemRequirementStage';

const workItem: WorkItem = {
    id: 'work-item-1',
    requirementId: 'requirement-1',
    requirementNodeId: 'requirement-node-id',
    nodeCode: 'requirement_test',
    nodeTitle: '',
    workItemType: 'requirement',
    title: '深度功能测试',
    assigneeName: 'QC',
    status: 'in_progress',
};

const binding: MulticaBinding = {
    id: 'binding-1',
    work_item_id: workItem.id,
    requirement_node_id: workItem.requirementNodeId,
    workspace_id: 'workspace-1',
    workspace_slug: 'qa-space',
    agent_id: 'agent-1',
    remote_issue_id: 'issue-1',
    remote_identifier: 'ALL-14',
    remote_issue_url: 'https://multica.example/qa-space/issues/ALL-14',
    initial_status: 'todo',
    state: 'bound',
    metadata: {
        version: 1,
        workspace: { id: 'workspace-1', slug: 'qa-space', name: 'QA Space' },
        agent: { id: 'agent-1', name: 'QA Agent' },
    },
};

test('resolves the bound Multica issue snapshot', () => {
    assert.deepEqual(resolveWorkItemRequirementStage(workItem, binding), {
        issueIdentifier: 'ALL-14',
        issueTitle: '[Codrive] 深度功能测试 - 需求测试',
        issueURL: 'https://multica.example/qa-space/issues/ALL-14',
        workspaceName: 'QA Space',
        agentName: 'QA Agent',
    });
});

test('falls back to binding identifiers when legacy metadata names are absent', () => {
    assert.deepEqual(resolveWorkItemRequirementStage(workItem, {
        ...binding,
        remote_identifier: '',
        metadata: {},
    }), {
        issueIdentifier: 'issue-1',
        issueTitle: '[Codrive] 深度功能测试 - 需求测试',
        issueURL: 'https://multica.example/qa-space/issues/ALL-14',
        workspaceName: 'qa-space',
        agentName: 'agent-1',
    });
});

test('renders the requirement stage section before the description section', () => {
    const viewSource = readFileSync(new URL('./WorkItemExecutionViewV5.tsx', import.meta.url), 'utf8');
    const stagePosition = viewSource.indexOf('<WorkItemRequirementStagePanel');
    const descriptionPosition = viewSource.indexOf('<WorkItemExecutionDescriptionPanel');

    assert.ok(stagePosition >= 0, 'expected the requirement stage panel to be rendered');
    assert.ok(descriptionPosition >= 0, 'expected the description panel to be rendered');
    assert.ok(stagePosition < descriptionPosition, 'expected the requirement stage panel before description');
});
