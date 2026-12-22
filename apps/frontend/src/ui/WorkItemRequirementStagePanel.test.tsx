import type { ReactNode } from 'react';
import { fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { MulticaBinding } from '@/api/multicaApi';
import type { WorkItem } from '@/types/requirementWorkflow';
import { MulticaBindingPanel, WorkItemRequirementStagePanel } from '@/views/requirement-lifecycle/work-item-execution-v5/WorkItemRequirementStagePanel';

const mocks = vi.hoisted(() => ({
    binding: null as MulticaBinding | null,
    error: false,
    refetch: vi.fn(),
}));

vi.mock('antd', () => ({
    Tooltip: ({ children }: { children: ReactNode }) => <>{children}</>,
}));

vi.mock('@/api/multicaApi', async (importOriginal) => {
    const original = await importOriginal<typeof import('@/api/multicaApi')>();
    return {
        ...original,
        useMulticaBindingQuery: () => ({ data: mocks.binding, isLoading: false, isError: mocks.error, refetch: mocks.refetch }),
    };
});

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

describe('WorkItemRequirementStagePanel', () => {
    beforeEach(() => {
        mocks.binding = null;
    });

    it('shows the bound issue with workspace and agent metadata and links to Multica', () => {
        mocks.binding = {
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

        render(<WorkItemRequirementStagePanel workItem={workItem} />);

        expect(screen.getByRole('region', { name: 'Multica任务' })).toBeTruthy();
        expect(screen.queryByRole('heading', { name: '需求开发' })).toBeNull();
        expect(screen.queryByLabelText('需求阶段说明')).toBeNull();
        const multicaLogo = screen.getByRole('img', { name: 'Multica' });
        expect(multicaLogo.getAttribute('src')).toContain('multica-logo.png');
        expect(multicaLogo.getAttribute('width')).toBe('20');
        expect(multicaLogo.getAttribute('height')).toBe('20');
        expect(screen.getByText('QA Space')).toBeTruthy();
        expect(screen.getByText('QA Agent')).toBeTruthy();
        const issueIdentifier = screen.getByText('ALL-14');
        const issueTitle = screen.getByText('[Codrive] 深度功能测试 - 需求测试');
        expect(issueTitle.tagName).toBe('SPAN');
        expect(issueIdentifier.nextElementSibling).toBe(issueTitle);
        expect(screen.queryByRole('link', { name: '打开 Multica Issue 标题 ALL-14' })).toBeNull();

        const link = screen.getByRole('link', { name: '打开 Multica Issue ALL-14' });
        expect(link.getAttribute('href')).toBe('https://multica.example/qa-space/issues/ALL-14');
        expect(link.getAttribute('target')).toBe('_blank');
        expect(screen.getAllByRole('link')).toHaveLength(1);
    });

    it('does not render an issue stage card when the work item is not bound', () => {
        const { container } = render(<WorkItemRequirementStagePanel workItem={workItem} />);
        expect(container.childElementCount).toBe(0);
    });
});

it('shows an existing Mission issue without a requirement-test title or execution gate', () => {
    mocks.binding = { id: 'binding', mission_id: 'mission', workspace_id: 'ws', workspace_slug: 'qa', agent_id: 'agent', state: 'bound', initial_status: 'backlog', metadata: {}, remote_identifier: 'MUL-8', remote_issue_url: 'https://multica.test/qa/issues/MUL-8' };
    render(<MulticaBindingPanel target={{ type: 'mission', id: 'mission' }} issueTitle="[Codrive] MIS-8 临时任务" />);
    expect(screen.getByText('[Codrive] MIS-8 临时任务')).toBeTruthy();
    expect(screen.queryByText(/需求测试/)).toBeNull();
    expect(screen.getByRole('link', { name: '打开 Multica Issue MUL-8' }).getAttribute('href')).toBe(mocks.binding.remote_issue_url);
});

it('shows a binding read failure and offers retry', () => {
    mocks.binding = null;
    mocks.error = true;
    render(<MulticaBindingPanel target={{ type: 'mission', id: 'mission' }} issueTitle="临时任务" />);
    expect(screen.getByRole('alert').textContent).toContain('Multica 信息加载失败');
    fireEvent.click(screen.getByRole('button', { name: '重试加载 Multica 信息' }));
    expect(mocks.refetch).toHaveBeenCalledTimes(1);
    mocks.error = false;
});
