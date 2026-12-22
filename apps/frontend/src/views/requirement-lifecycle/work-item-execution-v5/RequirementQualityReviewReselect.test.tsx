import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { beforeEach, expect, it, vi } from 'vitest';
import type { WorkItem } from '@/types/requirementWorkflow';
import { RequirementQualityReviewWorkspace } from './RequirementQualityReviewWorkspace';

const mocks = vi.hoisted(() => ({
    detail: null as any,
    reselect: vi.fn(),
}));

vi.mock('@/api/requirementQualityReviewApi', () => ({
    useRequirementQualityReviewQuery: () => ({ data: mocks.detail, isLoading: false, isError: false }),
    useQualityLarkAuthStatusQuery: () => ({ data: null, isLoading: false }),
    useQualityRoundQuery: () => ({ data: null, isLoading: false }),
    useStartQualityReviewMutation: () => ({ mutateAsync: vi.fn(), isPending: false }),
    useConfirmExternalQualityFindingMutation: () => ({ mutateAsync: vi.fn(), isPending: false }),
    useReselectQualityReviewMutation: () => ({ mutateAsync: mocks.reselect, isPending: false }),
    useRetryQualityReviewMutation: () => ({ mutateAsync: vi.fn(), isPending: false }),
    useConfirmQualityFailureMutation: () => ({ mutateAsync: vi.fn(), isPending: false }),
    useConfirmAllQualityFindingsMutation: () => ({ mutateAsync: vi.fn(), isPending: false }),
    useSaveManualQualityFindingMutation: () => ({ mutateAsync: vi.fn(), isPending: false }),
    useApplyQualityFindingMutation: () => ({ mutateAsync: vi.fn(), isPending: false }),
    useNotApplicableQualityFindingMutation: () => ({ mutateAsync: vi.fn(), isPending: false }),
}));
vi.mock('@/api/requirementApi', () => ({
    fetchRequirementArtifactContent: vi.fn(),
    invalidateRequirementCollectionQueries: vi.fn(),
}));
vi.mock('@gate/gate-ui', async (importOriginal) => ({
    ...await importOriginal<typeof import('@gate/gate-ui')>(),
    Alert: ({ title, children }: { title: string; children: React.ReactNode }) => <div>{title}{children}</div>,
    Button: ({ children, onClick, disabled }: { children: React.ReactNode; onClick?: () => void; disabled?: boolean }) => <button disabled={disabled} onClick={onClick}>{children}</button>,
    Textarea: () => <textarea />,
    showNotification: vi.fn(),
}));
vi.mock('../QualityReviewMaterialSelectDialog', () => ({ QualityReviewMaterialSelectDialog: () => null }));
vi.mock('@/components/MarkdownPreviewEditor', () => ({ MarkdownPreviewEditor: () => null }));
vi.mock('@/components/ArtifactPreviewBody', () => ({ ArtifactPreviewBody: () => null }));

beforeEach(() => {
    mocks.reselect.mockReset().mockResolvedValue({});
    mocks.detail = {
        workItemId: 'quality-1', taskStatus: 'pending', unitId: 'unit-1', status: 'invalidated',
        cycleId: 'cycle-1', cycleNo: 1, currentRoundId: 'round-old', currentRoundNo: 1,
        sourceArtifact: null,
        workingArtifact: { artifactId: 'deleted-tech', checksum: 'old', fileName: 'technical.md', format: 'md' },
        availableArtifacts: [{ artifactId: 'new-prd', checksum: 'new', fileName: 'prd.md', format: 'md' }],
        workingLocationOverrides: [], review: null, resolutions: [], roundSummaries: [],
        error: { code: 'QUALITY_SOURCE_CHANGED', message: '已删除', retryable: true },
        autoPassReason: '', manualPass: false, manualPassedBy: null, manualPassedAt: null,
        permissions: { canApplyStructured: false, canEditManual: false, canMarkNotApplicable: false, canConfirmAll: false, canRetry: false, canConfirmFailure: false, canReselect: true },
    };
});

it('shows the active PRD and sends a guarded reselect request instead of opening the deleted document', async () => {
    render(<QueryClientProvider client={new QueryClient()}><RequirementQualityReviewWorkspace workItem={{ id: 'quality-1', requirementId: 'req-1' } as WorkItem} /></QueryClientProvider>);
    expect(screen.getByText(/本次主审 PRD：technical.md/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'prd.md' }));
    await waitFor(() => expect(mocks.reselect).toHaveBeenCalledWith({
        cycleId: 'cycle-1', roundId: 'round-old', expectedArtifactId: 'deleted-tech', expectedChecksum: 'old', artifactId: 'new-prd',
    }));
    expect(screen.queryByText('去编辑')).toBeNull();
});
