import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { showNotification } from '@gate/gate-ui';
import { showErrorToast } from '@/utils/errorToast';
import type { Requirement, WorkItem } from '@/types/requirementWorkflow';
import { WorkItemExecutionDocumentsPanel } from './WorkItemExecutionDocumentsPanel';
import { WorkItemExecutionViewV5 } from './WorkItemExecutionViewV5';

const api = vi.hoisted(() => ({
    count: 1, remove: vi.fn().mockResolvedValue({}),
    producerId: 'user',
    upload: vi.fn().mockResolvedValue({ artifact_id: 'new-doc' }),
    patch: vi.fn().mockResolvedValue({ file_name: '设计.md', format: 'markdown', mime_type: 'text/markdown' }),
    refetch: vi.fn().mockResolvedValue({}),
    resolve: vi.fn().mockResolvedValue({ body: '文档正文', fileName: '设计.md', mimeType: 'text/markdown' }),
    updatedAt: new Date(2026, 8, 16, 14, 30, 45).getTime(),
}));
vi.mock('@/api/requirementApi', () => ({
    useRequirementArtifactsQuery: () => ({ data: { artifacts: Array.from({ length: api.count }, (_, i) => ({ id: i ? `doc${i}` : 'doc', name: i ? `设计${i}.md` : '设计.md', fileName: '设计.md', format: 'markdown', producer: { id: api.producerId, username: '文档创建者', avatarUrl: '/author.png' }, updatedAt: api.updatedAt })) }, refetch: api.refetch }),
    useDeleteRequirementArtifactMutation: () => ({ mutateAsync: api.remove }),
    usePatchRequirementArtifactMutation: () => ({ mutateAsync: api.patch }),
    useUploadRequirementArtifactMutation: () => ({ mutateAsync: api.upload }),
    useCreateRequirementArtifactLinkMutation: () => ({ mutateAsync: vi.fn() }),
}));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (select: any) => select({ user: { userId: 'user' } }) }));
vi.mock('@/utils/errorToast', () => ({ showErrorToast: vi.fn() }));
vi.mock('@/hooks/useRequirementArtifactContent', async (original) => ({
    ...await original<object>(),
    useRequirementArtifactContent: () => ({ resolveArtifactFile: api.resolve, putArtifactContent: vi.fn(), isArtifactContentLoading: () => false }),
}));
vi.mock('@/components/ArtifactPreviewModal', () => ({
    ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX: 1700,
    ArtifactPreviewModal: ({ startInEditMode, loading, onSave, onClose }: any) => <div role="dialog" aria-label={startInEditMode ? '编辑正文预览' : '文档预览'}>{startInEditMode && <button disabled={loading} onClick={() => onSave('修订后的正文')}>保存正文</button>}<button onClick={onClose}>关闭预览</button></div>,
}));
vi.mock('@/views/requirement-workflow/runtimeApi', () => ({ useTaskWorkflow: () => ({ data: { publication: null } }) }));
vi.mock('@/views/navigation', () => ({ useDocumentTitle: vi.fn() }));
vi.mock('@/api/requirementQualityReviewApi', () => ({ useRequirementQualityReviewQuery: () => ({}) }));
vi.mock('@/components/activity/ActivityTimelinePanel', () => ({ ActivityTimelinePanel: () => null }));
vi.mock('./LocalToolsHeaderButton', () => ({ LocalToolsHeaderButton: ({ disabledReason }: { disabledReason?: string }) => <button disabled={Boolean(disabledReason)}>本地工具</button> }));
vi.mock('./MulticaHeaderButton', () => ({ MulticaHeaderButton: () => null }));
vi.mock('./WorkItemExecutionDescriptionPanel', () => ({ WorkItemExecutionDescriptionPanel: () => null }));
vi.mock('./WorkItemRequirementStagePanel', () => ({ WorkItemRequirementStagePanel: () => null }));
vi.mock('./WorkItemExecutionSidebarV5', () => ({ WorkItemExecutionSidebarV5: () => null }));
vi.mock('./RequirementInfoReviewWorkspace', () => ({ RequirementInfoReviewWorkspace: () => null }));
vi.mock('./RequirementCollaborationAssessmentWorkspace', () => ({ RequirementCollaborationAssessmentWorkspace: () => null }));
vi.mock('./RequirementQualityReviewWorkspace', () => ({ RequirementQualityReviewWorkspace: () => null }));
vi.mock('@/ui', async () => ({
    ...await import('@/ui/SectionHeaderTitle'),
    ...await import('@/ui/SectionLoading'),
    ...await import('@/ui/InlineLoading'),
    ...await import('@/ui/PopupMenu'),
    ...await import('@/ui/DangerConfirmDialog'),
    Tag: ({ children }: { children: React.ReactNode }) => <span>{children}</span>,
}));
const props = { requirementId: 'req', workItemId: 'task', requirementNodeId: 'node' };
const requirement: Requirement = { id: 'req', title: '父需求', requirementNo: 'REQ-5119', status: 'in_progress', description: '', projectId: 'project', priority: 'P2', creatorId: 'user', actualProposer: null, expectedGoLive: null, participants: { PM: [], PD: [], UI: [], DEV: [], QC: [] }, cards: {}, updatedAt: 0 };
const completedTask: WorkItem = { id: 'task', requirementId: 'req', requirementNodeId: 'node', nodeTitle: '开发', workItemType: 'task', title: '开发任务', status: 'completed', assigneeUserId: 'user', assigneeName: '负责人' };
function renderTask(options: { requirement?: Partial<Requirement>; task?: Partial<WorkItem>; embeddedPreview?: boolean } = {}) {
    return render(<MemoryRouter><WorkItemExecutionViewV5 requirement={{ ...requirement, ...options.requirement }} workItem={{ ...completedTask, ...options.task }} embeddedPreview={options.embeddedPreview} onBackToRequirement={() => undefined} /></MemoryRouter>);
}
function selectFile(container: HTMLElement) {
    const file = new File(['# 补充文档'], '补充.md', { type: 'text/markdown' });
    fireEvent.change(container.querySelector('input[type="file"]')!, { target: { files: [file] } });
    return file;
}
beforeEach(() => { localStorage.clear(); vi.clearAllMocks(); api.count = 1; api.producerId = 'user'; api.updatedAt = new Date(2026, 8, 16, 14, 30, 45).getTime(); });
it.each(['seconds', 'milliseconds'])('shows the author and compact date with a complete time tooltip for %s timestamps', (unit) => {
    if (unit === 'seconds') api.updatedAt /= 1000;
    render(<WorkItemExecutionDocumentsPanel {...props} />);
    expect(screen.getByTitle('设计.md').textContent).toBe('设计.md');
    expect(screen.getByRole('img', { name: '文档创建者' })).toBeTruthy();
    expect(screen.queryByText('文档创建者')).toBeNull();
    expect(screen.getByText('09-16 14:30').getAttribute('title')).toBe('2026-09-16 14:30:45');
});
it('opens the document from its card, and keeps edit/delete in a separate menu', async () => {
    render(<WorkItemExecutionDocumentsPanel {...props} />);
    fireEvent.click(screen.getByRole('button', { name: '预览 设计.md' }));
    expect(screen.getByRole('dialog', { name: '文档预览' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '关闭预览' }));
    fireEvent.click(screen.getByRole('button', { name: '更多操作：设计.md' }));
    expect(screen.queryByRole('dialog', { name: '文档预览' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '编辑正文' }));
    expect(screen.getByRole('dialog', { name: '编辑正文预览' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '关闭预览' }));
    fireEvent.click(screen.getByRole('button', { name: '更多操作：设计.md' }));
    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    expect(api.remove).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    await waitFor(() => expect(api.remove).toHaveBeenCalledWith('doc'));
});
it('keeps read-only documents previewable while disabling edits, deletion, and upload', () => {
    render(<WorkItemExecutionDocumentsPanel {...props} readOnlyReason="需求已完成，无法操作文档" />);
    expect(screen.getByRole('button', { name: '文档操作' }).hasAttribute('disabled')).toBe(true);
    fireEvent.keyDown(screen.getByRole('button', { name: '预览 设计.md' }), { key: 'Enter' });
    expect(screen.getByRole('dialog', { name: '文档预览' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '关闭预览' }));
    fireEvent.click(screen.getByRole('button', { name: '更多操作：设计.md' }));
    expect(screen.getByRole('button', { name: '编辑正文' }).hasAttribute('disabled')).toBe(true);
    expect(screen.getByRole('button', { name: '删除' }).hasAttribute('disabled')).toBe(true);
    expect(api.remove).not.toHaveBeenCalled();
});
it('collapses and reopens the document body without dropping the header actions', async () => {
    render(<WorkItemExecutionDocumentsPanel {...props} />);
    fireEvent.click(screen.getByRole('button', { name: '折叠文档' }));
    await waitFor(() => expect(screen.queryByRole('button', { name: '预览 设计.md' })).toBeNull());
    expect(screen.getByRole('button', { name: '文档操作' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '展开文档' }));
    expect(screen.getByRole('button', { name: '预览 设计.md' })).toBeTruthy();
});

it('folds task documents in list view and preserves preview after expansion', () => {
    api.count = 4;
    render(<WorkItemExecutionDocumentsPanel {...props} />);
    fireEvent.click(screen.getByRole('button', { name: '切换为列表' }));
    expect(screen.getAllByRole('article')).toHaveLength(3);
    fireEvent.click(screen.getByRole('button', { name: '更多（1）' }));
    expect(screen.getAllByRole('article')).toHaveLength(4);
    fireEvent.click(screen.getByRole('button', { name: '预览 设计3.md' }));
    expect(screen.getByRole('dialog', { name: '文档预览' })).toBeTruthy();
});

it.each([false, true])('allows uploading to a completed task and refreshes documents (embedded=%s)', async (embeddedPreview) => {
    const { container } = renderTask({ embeddedPreview });
    expect(screen.getByRole('button', { name: '文档操作' }).hasAttribute('disabled')).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: '文档操作' }));
    expect(screen.getByRole('button', { name: '上传文档' }).hasAttribute('disabled')).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: '上传文档' }));
    const file = selectFile(container);
    await waitFor(() => expect(api.upload).toHaveBeenCalledWith({ file, nodeId: 'node', workItemId: 'task', title: '补充.md', format: 'markdown', artifactType: 'FINAL' }));
    await waitFor(() => expect(api.refetch).toHaveBeenCalled());
    expect(showNotification).toHaveBeenCalledWith({ type: 'success', message: '已上传为最终产物' });
    expect(screen.getByRole('button', { name: '本地工具' }).hasAttribute('disabled')).toBe(true);
});

it('allows saving an existing own document and confirming deletion after task completion', async () => {
    renderTask();
    fireEvent.click(screen.getByRole('button', { name: '更多操作：设计.md' }));
    fireEvent.click(screen.getByRole('button', { name: '编辑正文' }));
    await waitFor(() => expect(screen.getByRole('button', { name: '保存正文' }).hasAttribute('disabled')).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: '保存正文' }));
    await waitFor(() => expect(api.patch).toHaveBeenCalledWith({ artifactId: 'doc', content: '修订后的正文', format: 'markdown', title: '设计.md' }));
    await waitFor(() => expect(api.refetch).toHaveBeenCalled());
    fireEvent.click(screen.getByRole('button', { name: '关闭预览' }));
    fireEvent.click(screen.getByRole('button', { name: '更多操作：设计.md' }));
    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    expect(api.remove).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    await waitFor(() => expect(api.remove).toHaveBeenCalledWith('doc'));
});

it.each([
    { name: 'completed requirement', requirement: { status: 'completed' as const } },
    { name: 'terminated requirement', requirement: { status: 'terminated' as const } },
    { name: 'another assignee even with execute access', task: { assigneeUserId: 'other', canExecute: true } },
    { name: 'system review', task: { workItemType: 'review' } },
])('keeps documents read-only for $name', async (options) => {
    const { container } = renderTask(options);
    expect(screen.getByRole('button', { name: '文档操作' }).hasAttribute('disabled')).toBe(true);
    selectFile(container);
    expect(api.upload).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '预览 设计.md' }));
    expect(screen.getByRole('dialog', { name: '文档预览' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '关闭预览' }));
    fireEvent.click(screen.getByRole('button', { name: '更多操作：设计.md' }));
    expect(screen.getByRole('button', { name: '编辑正文' }).hasAttribute('disabled')).toBe(true);
    expect(screen.getByRole('button', { name: '删除' }).hasAttribute('disabled')).toBe(true);
    expect(api.patch).not.toHaveBeenCalled();
    expect(api.remove).not.toHaveBeenCalled();
});

it('does not allow editing another author document after completion', () => {
    api.producerId = 'another-author';
    renderTask();
    fireEvent.click(screen.getByRole('button', { name: '更多操作：设计.md' }));
    expect(screen.queryByRole('button', { name: '编辑正文' })).toBeNull();
    expect(api.patch).not.toHaveBeenCalled();
});

it('rejects uploads without a task node', () => {
    const { container } = renderTask({ task: { requirementNodeId: '' } });
    selectFile(container);
    expect(api.upload).not.toHaveBeenCalled();
});

it('still uploads documents for an unfinished task', async () => {
    const { container } = renderTask({ task: { status: 'in_progress' } });
    selectFile(container);
    await waitFor(() => expect(api.upload).toHaveBeenCalledOnce());
    await waitFor(() => expect(api.refetch).toHaveBeenCalled());
});

it('reports an upload failure and lets a completed task retry', async () => {
    const error = new Error('上传失败');
    api.upload.mockRejectedValueOnce(error);
    const { container } = renderTask();
    selectFile(container);
    await waitFor(() => expect(showErrorToast).toHaveBeenCalledWith(error, '本地产物上传失败'));
    expect(api.refetch).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: '文档操作' }).hasAttribute('disabled')).toBe(false);
    selectFile(container);
    await waitFor(() => expect(api.refetch).toHaveBeenCalled());
    expect(api.upload).toHaveBeenCalledTimes(2);
});
