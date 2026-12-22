import { fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { WorkItemExecutionDescriptionPanel } from './WorkItemExecutionDescriptionPanel';

const api = vi.hoisted(() => ({
    query: { data: { artifacts: [] as any[] }, isLoading: false, isError: false, isFetching: false, refetch: vi.fn() },
    patch: vi.fn(),
}));
vi.mock('@/api/requirementApi', () => ({
    useRequirementArtifactsQuery: () => api.query,
    useDeleteRequirementArtifactMutation: () => ({ mutateAsync: vi.fn() }),
    useUploadRequirementArtifactMutation: () => ({ mutateAsync: vi.fn(), isPending: false }),
}));
vi.mock('@/api/workItemsApi', () => ({ usePatchWorkItemMutation: () => ({ mutate: api.patch }) }));
vi.mock('@/ui', async () => ({
    ...await import('@/ui/SectionHeaderTitle'),
    ...await import('@/ui/InlineLoading'),
}));
vi.mock('@/hooks/useRequirementArtifactContent', () => ({
    useRequirementArtifactContent: () => ({ resolveArtifactFile: vi.fn(), isArtifactContentLoading: () => false }),
    getRequirementArtifactFileName: () => '',
    getRequirementArtifactMimeType: () => '',
}));
vi.mock('@/components/ArtifactPreviewModal', () => ({ ArtifactPreviewModal: () => null, ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX: 1700 }));
vi.mock('@/components/rich-text-editor', async () => ({
    ...await vi.importActual<typeof import('@/components/rich-text-editor')>('@/components/rich-text-editor'),
    RichTextEditor: ({ value }: any) => <textarea aria-label="描述编辑器" defaultValue={value} />,
}));

const props = {
    requirement: { id: 'req', status: 'in_progress' } as any,
    workItem: { id: 'task', description: '<p><br></p>', status: 'pending' } as any,
    requirementNodeId: 'node',
    canUploadDraft: true,
};

beforeEach(() => {
    api.query.data = { artifacts: [] };
    api.query.isLoading = false;
    api.query.isError = false;
    api.query.isFetching = false;
    vi.clearAllMocks();
});

it('shows retry on attachment failure while preserving the description and upload entry', () => {
    api.query.isError = true;
    render(<WorkItemExecutionDescriptionPanel {...props} />);
    expect(screen.getByText('请输入描述，输入 / 快速插入内容')).toBeTruthy();
    expect(screen.getByText('附件加载失败')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '重新加载附件' }));
    expect(api.query.refetch).toHaveBeenCalledOnce();
    expect(screen.getByRole('button', { name: '上传本地物料' })).toBeTruthy();
    expect(api.patch).not.toHaveBeenCalled();
});

it('keeps cached attachments visible after a failed refresh and disables repeated retry while fetching', () => {
    api.query.data.artifacts = [{ id: 'file', name: '复现说明.md' }];
    api.query.isError = true;
    api.query.isFetching = true;
    render(<WorkItemExecutionDescriptionPanel {...props} />);
    expect(screen.getByText('复现说明.md')).toBeTruthy();
    expect(screen.getByRole('button', { name: '重新加载附件' }).hasAttribute('disabled')).toBe(true);
});

it('keeps a successfully empty attachment list quiet and the description editable', () => {
    render(<WorkItemExecutionDescriptionPanel {...props} />);
    expect(screen.queryByText('附件加载失败')).toBeNull();
    expect(screen.queryByText('暂无附件')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '编辑任务描述' }));
    expect(screen.getByRole('textbox', { name: '描述编辑器' })).toBeTruthy();
});
