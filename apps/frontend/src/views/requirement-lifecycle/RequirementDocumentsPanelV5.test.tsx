import type { ComponentProps } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { WorkItem } from '@/types/requirementWorkflow';
import { RequirementDocumentsPanelV5 } from './RequirementDocumentsPanelV5';

const mocks = vi.hoisted(() => ({
    workItems: { data: { pages: [{ items: [] as WorkItem[] }] }, isLoading: false, isError: false,
        hasNextPage: false, isFetchingNextPage: false, fetchNextPage: vi.fn().mockResolvedValue(undefined),
        refetch: vi.fn().mockResolvedValue(undefined) },
    documents: { data: { canUpload: true as boolean | undefined, artifacts: [] as Array<{ id: string; name: string; fileName: string; format: string; source_url?: string; producer?: { id: string } }> }, isLoading: false, isError: false, refetch: vi.fn().mockResolvedValue(undefined) },
    createLink: vi.fn().mockResolvedValue(undefined),
    upload: vi.fn().mockResolvedValue(undefined),
    notify: vi.fn(),
    patch: vi.fn().mockResolvedValue({ artifact_id: 'requirement-doc', file_name: 'notes.md', format: 'markdown', mime_type: 'text/markdown', size_bytes: 4, updated_at: 1 }),
    user: null as { userId: string } | null,
    resolve: vi.fn().mockResolvedValue({ fileName: 'notes.md', body: '# 原文', format: 'markdown' }),
	acceptanceReports: { data: { reports: [] as Array<{ id: string; workItemId: string; title: string; environment: 'production'; lastSubmittedAt: string; updatedAt: string; documentType: 'ACCEPTANCE_REPORT'; requirementId: string }> }, isLoading: false, isError: false },
}));
vi.mock('@/api/workItemsApi', () => ({ useRequirementDocumentWorkItemsQuery: () => mocks.workItems }));
vi.mock('@/api/requirementApi', () => ({
    useRequirementArtifactsQuery: () => mocks.documents,
    useCreateRequirementArtifactLinkMutation: () => ({ mutateAsync: mocks.createLink, isPending: false }),
    useUploadRequirementArtifactMutation: () => ({ mutateAsync: mocks.upload }),
    useDeleteRequirementArtifactMutation: () => ({ mutateAsync: vi.fn() }),
    useDeleteRequirementDocumentMutation: () => ({ mutateAsync: vi.fn() }),
    usePatchRequirementArtifactMutation: () => ({ mutateAsync: mocks.patch, isPending: false }),
}));
vi.mock('@/api/acceptanceReportApi', () => ({ useRequirementAcceptanceReportsQuery: () => mocks.acceptanceReports }));
vi.mock('@gate/gate-ui', async () => ({
    Tooltip: ({ children }: ComponentProps<'span'>) => <>{children}</>,
    Avatar: ({ children }: ComponentProps<'span'>) => <span>{children}</span>,
    showNotification: mocks.notify,
    Modal: (await import('@/ui/test/gateUiMocks')).MockModal,
    Input: ({ invalid, error, ...props }: ComponentProps<'input'> & { invalid?: boolean; error?: boolean }) => <input {...props} />,
    Button: ({ type, loading, ...props }: ComponentProps<'button'> & { loading?: boolean }) => <button {...props} />,
}));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (select: (state: { user: typeof mocks.user }) => unknown) => select({ user: mocks.user }) }));
vi.mock('@/hooks/useRequirementArtifactContent', () => ({
    useRequirementArtifactContent: () => ({ resolveArtifactFile: mocks.resolve, isArtifactContentLoading: () => false, putArtifactContent: vi.fn() }),
    getRequirementArtifactFileName: () => '', getRequirementArtifactMimeType: () => '',
}));
vi.mock('@/components/ArtifactPreviewModal', () => ({
    ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX: 1100,
    ArtifactPreviewModal: ({ body, canEditContent, startInEditMode, onSave }: { body: string; canEditContent?: boolean; startInEditMode?: boolean; onSave?: (body: string) => Promise<void> }) => (
        <div role="dialog" aria-label="文档预览" data-editing={String(Boolean(startInEditMode))}>
            {body}{canEditContent && onSave ? <button type="button" onClick={() => void onSave('# 新正文')}>保存正文</button> : null}
        </div>
    ),
}));
vi.mock('./RequirementConfirmDialogV5', () => ({ RequirementConfirmDialogV5: () => null }));
vi.mock('@/ui', async () => ({
    SectionLoading: () => <div role="status">加载中</div>,
    InlineLoading: () => <span>正在上传</span>,
    PopupMenu: (await import('@/ui/PopupMenu')).PopupMenu,
}));

const item = (node: string, count: number) => ({
    id: `task-${node}`, requirementId: 'req', nodeCode: node, requirementNodeId: node,
    nodeTitle: node, title: node, status: 'completed', workItemType: 'requirement',
    finalArtifacts: Array.from({ length: count }, (_, i) => ({ id: `${node}-${i}`, title: `${node}-${i}.md`, format: 'markdown' })),
}) as WorkItem;

beforeEach(() => {
    vi.clearAllMocks();
    mocks.documents.data.canUpload = true;
    mocks.workItems.data.pages = [{ items: [item('design', 3), item('dev', 1)] }];
    mocks.workItems.hasNextPage = false;
    mocks.documents.data.artifacts = [{ id: 'requirement-doc', name: 'notes.md', fileName: 'notes.md', format: 'markdown' }];
    mocks.user = null;
	    mocks.acceptanceReports.data.reports = [];
    vi.stubGlobal('matchMedia', () => ({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
});

it('shows requirement and all work-item documents without a node filter', () => {
    render(<RequirementDocumentsPanelV5 reqId="req" />);
    expect(screen.getAllByRole('article')).toHaveLength(4);
    expect(screen.getByRole('button', { name: '更多（1）' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '切换到当前节点' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '更多（1）' }));
    expect(screen.getAllByRole('article')).toHaveLength(5);
    expect(screen.getByRole('article', { name: 'notes.md' })).toBeTruthy();
    expect(screen.getByRole('article', { name: 'dev-0.md' })).toBeTruthy();
    expect(screen.getByRole('article', { name: 'notes.md' }).querySelector('.requirement-document-node')).toBeNull();
    expect(screen.getByRole('article', { name: 'dev-0.md' }).querySelector('.requirement-document-node')?.textContent).toBe('dev');
});

it('shows requirement documents before any work item exists', () => {
    mocks.workItems.data.pages = [{ items: [] }];
    render(<RequirementDocumentsPanelV5 reqId="req" />);
    expect(screen.getByRole('article', { name: 'notes.md' })).toBeTruthy();
    expect(screen.getByRole('button', { name: '文档操作' })).toBeTruthy();
});

it('opens a submitted acceptance report through its work item instead of the artifact preview', () => {
    mocks.workItems.data.pages = [{ items: [] }];
    mocks.documents.data.artifacts = [];
    mocks.acceptanceReports.data.reports = [{
        id: 'report-1', documentType: 'ACCEPTANCE_REPORT', requirementId: 'req', workItemId: 'work-item-1',
        title: '产品验收报告', environment: 'production', lastSubmittedAt: '2026-10-08T01:30:00Z', updatedAt: '2026-10-08T01:30:00Z',
    }];
    const openAcceptanceReport = vi.fn();
    render(<RequirementDocumentsPanelV5 reqId="req" onOpenAcceptanceReport={openAcceptanceReport} />);
    fireEvent.click(screen.getByRole('button', { name: '打开验收报告 产品验收报告' }));
    expect(openAcceptanceReport).toHaveBeenCalledWith('work-item-1');
});

it('includes documents from later work-item pages and requests the next page', async () => {
    mocks.workItems.data.pages = [{ items: [item('design', 1)] }, { items: [item('last-node', 1)] }];
    mocks.workItems.hasNextPage = true;
    render(<RequirementDocumentsPanelV5 reqId="req" />);
    expect(screen.getByRole('article', { name: 'last-node-0.md' })).toBeTruthy();
    await waitFor(() => expect(mocks.workItems.fetchNextPage).toHaveBeenCalled());
});

it('uploads a requirement document without node or work-item fields', async () => {
    render(<RequirementDocumentsPanelV5 reqId="req" />);
    const file = new File(['hello'], 'new.md', { type: 'text/markdown' });
    fireEvent.change(screen.getByLabelText('选择要上传的需求文档'), { target: { files: [file] } });
    await waitFor(() => expect(mocks.upload).toHaveBeenCalledWith({
        file, title: 'new.md', format: 'markdown', artifactType: 'FINAL',
    }));
    await waitFor(() => expect(mocks.documents.refetch).toHaveBeenCalled());
});

it('hides the upload action for terminated requirements', () => {
    render(<RequirementDocumentsPanelV5 reqId="req" readOnly />);
    expect(screen.queryByRole('button', { name: '文档操作' })).toBeNull();
});

it('keeps a genuinely empty section compact', () => {
    mocks.workItems.data.pages = [{ items: [] }];
    mocks.documents.data.artifacts = [];
    render(<RequirementDocumentsPanelV5 reqId="req" />);
    expect(screen.getByText('暂无文档')).toBeTruthy();
    expect(screen.queryByRole('article')).toBeNull();
});

it('opens the plus menu before choosing upload or link', async () => {
    render(<RequirementDocumentsPanelV5 reqId="req" />);
    expect(screen.queryByText('上传文档')).toBeNull();
    const chooseFile = vi.spyOn(screen.getByLabelText('选择要上传的需求文档'), 'click');
    fireEvent.click(screen.getByRole('button', { name: '文档操作' }));
    expect(await screen.findByText('添加链接')).toBeTruthy();
    fireEvent.click(screen.getByText('上传文档'));
    expect(chooseFile).toHaveBeenCalledTimes(1);
});

it('validates and creates a requirement link without task or node ownership', async () => {
    render(<RequirementDocumentsPanelV5 reqId="req" />);
    fireEvent.click(screen.getByRole('button', { name: '文档操作' }));
    fireEvent.click(await screen.findByText('添加链接'));
    fireEvent.change(screen.getByPlaceholderText('请输入链接名称'), { target: { value: ' Design ' } });
    const url = screen.getByPlaceholderText('https://example.com/document');
    fireEvent.change(url, { target: { value: 'javascript:alert(1)' } });
    fireEvent.click(screen.getByRole('button', { name: '添加' }));
    expect(mocks.createLink).not.toHaveBeenCalled();
    expect(screen.getByRole('alert')).toBeTruthy();
    fireEvent.change(url, { target: { value: 'https://example.com/design' } });
    fireEvent.keyDown(url, { key: 'Enter' });
    await waitFor(() => expect(mocks.createLink).toHaveBeenCalledWith({
        title: 'Design', url: 'https://example.com/design', artifactType: 'FINAL',
    }));
    await waitFor(() => expect(screen.queryByPlaceholderText('请输入链接名称')).toBeNull());
    expect(mocks.documents.refetch).toHaveBeenCalled();
});

it('opens requirement links directly instead of loading file content', () => {
    mocks.workItems.data.pages = [{ items: [] }];
    mocks.documents.data.artifacts = [{ id: 'link', name: 'Design', fileName: '', format: 'link', source_url: 'https://example.com/design' }];
    const open = vi.spyOn(window, 'open').mockImplementation(() => null);
    render(<RequirementDocumentsPanelV5 reqId="req" />);
    fireEvent.click(screen.getByRole('link', { name: '打开链接 Design' }));
    expect(open).toHaveBeenCalledWith('https://example.com/design', '_blank', 'noopener,noreferrer');
    open.mockRestore();
});

it.each([false, undefined])('hides document actions without confirmed upload permission (%s)', (permission) => {
    mocks.documents.data.canUpload = permission;
    render(<RequirementDocumentsPanelV5 reqId="req" />);
    expect(screen.queryByRole('button', { name: '文档操作' })).toBeNull();
    expect(screen.queryByLabelText('选择要上传的需求文档')).toBeNull();
    expect(screen.getByRole('article', { name: 'notes.md' })).toBeTruthy();
});

describe('document body editing', () => {
    beforeEach(() => {
        mocks.workItems.data.pages = [{ items: [] }];
        mocks.user = { userId: 'me' };
        mocks.documents.data.artifacts = [
            { id: 'requirement-doc', name: 'notes.md', fileName: 'notes.md', format: 'markdown', producer: { id: 'me' } },
            { id: 'other-doc', name: 'other.md', fileName: 'other.md', format: 'markdown', producer: { id: 'someone' } },
        ];
    });
    const openMenu = async (title: string) => {
        fireEvent.click(screen.getByRole('button', { name: `更多操作：${title}` }));
        await screen.findAllByText('预览');
    };

    it('offers body editing only for markdown documents produced by the current user', async () => {
        render(<RequirementDocumentsPanelV5 reqId="req" />);
        await openMenu('notes.md');
        expect(screen.getByText('编辑正文')).toBeTruthy();
        fireEvent.keyDown(document.activeElement ?? document.body, { key: 'Escape' });
        await waitFor(() => expect(screen.queryByText('编辑正文')).toBeNull());
        await openMenu('other.md');
        expect(screen.queryByText('编辑正文')).toBeNull();
    });

    it('hides body editing in read-only requirements', async () => {
        render(<RequirementDocumentsPanelV5 reqId="req" readOnly />);
        await openMenu('notes.md');
        expect(screen.queryByText('编辑正文')).toBeNull();
    });

    it('opens the editor and saves the body through the artifact patch API', async () => {
        render(<RequirementDocumentsPanelV5 reqId="req" />);
        await openMenu('notes.md');
        fireEvent.click(screen.getByText('编辑正文'));
        const dialog = await screen.findByRole('dialog', { name: '文档预览' });
        expect(dialog.getAttribute('data-editing')).toBe('true');
        await waitFor(() => expect(dialog.textContent).toContain('# 原文'));
        fireEvent.click(screen.getByRole('button', { name: '保存正文' }));
        await waitFor(() => expect(mocks.patch).toHaveBeenCalledWith({
            artifactId: 'requirement-doc', content: '# 新正文', format: 'markdown', title: 'notes.md',
        }));
        await waitFor(() => expect(screen.getByRole('dialog', { name: '文档预览' }).textContent).toContain('# 新正文'));
        expect(mocks.documents.refetch).toHaveBeenCalled();
    });

    it('lets plain preview switch to editing for editable documents', async () => {
        render(<RequirementDocumentsPanelV5 reqId="req" />);
        fireEvent.click(screen.getByRole('button', { name: '预览 notes.md' }));
        const dialog = await screen.findByRole('dialog', { name: '文档预览' });
        expect(dialog.getAttribute('data-editing')).toBe('false');
        expect(screen.getByRole('button', { name: '保存正文' })).toBeTruthy();
    });
});
