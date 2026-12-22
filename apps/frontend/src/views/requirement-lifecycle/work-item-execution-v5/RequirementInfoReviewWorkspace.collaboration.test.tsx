import { ThemeProvider } from '@gate/gate-ui';
import type { ReactNode } from 'react';
import { MemoryRouter } from 'react-router-dom';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import type { RequirementInfoReviewDetail } from '@/api/requirementReviewApi';
import type { Requirement, WorkItem } from '@/types/requirementWorkflow';
import { createEmptyRequirementInfoReviewValues } from './requirementInfoReviewModel';
import { RequirementInfoReviewWorkspace } from './RequirementInfoReviewWorkspace';

const mocks = vi.hoisted(() => ({
    detail: undefined as RequirementInfoReviewDetail | undefined,
    confirm: vi.fn(),
    empty: { data: { list: [] } },
    tree: { data: { list: [{ id: 'space', name: '测试空间', status: 'ACTIVE', businesses: [
        { id: 'a', name: '业务线 A', status: 'ACTIVE', children: [] },
        { id: 'b', name: '业务线 B', status: 'ACTIVE', children: [] },
    ] }] }, isSuccess: true },
}));
vi.mock('@gate/gate-ui', async (importOriginal) => ({
    ...await importOriginal<typeof import('@gate/gate-ui')>(),
    Tooltip: ({ children }: { children: ReactNode }) => children,
    showNotification: vi.fn(),
}));
vi.mock('@/api/requirementReviewApi', () => ({
    useRequirementInfoReviewQuery: () => ({ data: mocks.detail }),
    useRetryRequirementInfoReviewMutation: () => ({}),
    useConfirmRequirementInfoReviewMutation: () => ({ mutateAsync: mocks.confirm, isPending: false }),
}));
vi.mock('@/api/parentBusinessApi', async (importOriginal) => ({
    ...await importOriginal<typeof import('@/api/parentBusinessApi')>(),
    useBusinessTreeQuery: () => mocks.tree,
}));
vi.mock('@/api/requirementApi', () => ({ useProjectsQuery: () => mocks.empty, useUsersQuery: () => mocks.empty }));
vi.mock('@/api/iterationApi', () => ({ useIterationsQuery: () => mocks.empty, formatIterationOptionLabel: () => '' }));
vi.mock('@/components/RichTextEditor', () => ({ RichTextEditor: () => null }));
vi.mock('@gate/popover', async (importOriginal) => {
    const { MockPopover } = await import('@/ui/test/gateUiMocks');
    return { ...await importOriginal<typeof import('@gate/popover')>(), Popover: MockPopover };
});

beforeAll(() => {
    vi.stubGlobal('matchMedia', (media: string) => ({ matches: false, media, onchange: null,
        addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn(), dispatchEvent: vi.fn(),
    }));
});
afterAll(() => vi.unstubAllGlobals());
beforeEach(() => {
    mocks.confirm.mockReset().mockResolvedValue({});
    mocks.detail = {
        workItemId: 'review-test', reviewType: 'REQUIREMENT_INFO_REVIEW', taskStatus: 'in_progress', reviewStatus: 'pending_confirm', aiStatus: '',
        currentRound: { roundId: 'round-test', roundNo: 1, status: 'pending_confirm', manualReview: true, manualFallback: false },
        sourceSnapshot: { editableFields: {
            ...createEmptyRequirementInfoReviewValues(), title: '规则回归', description: '<p>描述</p>', priority: 'P2',
            sites: ['MAIN'], complexity: 'L2', requirementType: '其它', clientTypes: ['web'], projectId: 'project-test',
            initiatingBusinessId: 'a', leadBusinessId: 'b', collaborationBusinessIds: [],
        }, contextFields: { project: null, iteration: null, initiatingBusiness: null, leadBusiness: null, proposer: null, owner: null,
            businessLines: [], followers: [], versions: [], relatedRequirements: [], feedbackTickets: [], testCaseSets: [], testPlans: [],
        }, capturedAt: '2026-10-16T00:00:00Z' },
        aiSuggestion: null, confirmation: null, error: null, permissions: { canRetry: false, canConfirm: true },
    };
});

const requirement = { id: 'requirement-test', spaceId: 'space', businessId: 'a', leadBusinessId: 'b', businessIds: ['a'], members: [] } as unknown as Requirement;
const workItem = { id: 'review-test' } as WorkItem;
function page() {
    return <ThemeProvider><MemoryRouter><RequirementInfoReviewWorkspace requirement={requirement} workItem={workItem} onConfirmed={() => {}} /></MemoryRouter></ThemeProvider>;
}

describe('信息审查协作业务线提交', () => {
    it.each(['new snapshot', 'historical snapshot'])('preserves initiator collaboration when confirming %s', async (source) => {
        if (source === 'new snapshot') mocks.detail!.sourceSnapshot!.editableFields.collaborationBusinessIds = ['a'];
        mocks.detail!.latestSites = ['AU'];
        mocks.detail!.latestInfoFields = { requirementType: '其它', complexity: 'L3', clientTypes: ['APP'] };
        render(page());
        await screen.findByRole('button', { name: '测试空间 / 业务线 A' });
        fireEvent.click(screen.getByRole('button', { name: '确认' }));
        await waitFor(() => expect(mocks.confirm).toHaveBeenCalledWith(expect.objectContaining({
            roundId: 'round-test', values: expect.objectContaining({
                initiatingBusinessId: 'a', leadBusinessId: 'b', collaborationBusinessIds: ['a'],
                sites: ['AU'], complexity: 'L3', requirementType: '其它', clientTypes: ['APP'],
            }),
        })));
    });

    it('keeps an explicit clear through query refresh and confirmation', async () => {
        const view = render(page());
        fireEvent.click(await screen.findByRole('button', { name: '测试空间 / 业务线 A' }));
        fireEvent.click(screen.getByRole('button', { name: '清除业务线 A' }));
        mocks.detail = { ...mocks.detail! };
        view.rerender(page());
        fireEvent.click(screen.getByRole('button', { name: '确认' }));
        await waitFor(() => expect(mocks.confirm).toHaveBeenCalledWith(expect.objectContaining({
            values: expect.objectContaining({ initiatingBusinessId: 'a', collaborationBusinessIds: [] }),
        })));
    });
});
