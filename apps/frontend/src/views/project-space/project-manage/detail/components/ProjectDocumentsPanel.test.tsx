import type { ComponentProps } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { ProjectDocumentsPanel } from './ProjectDocumentsPanel';

const api = vi.hoisted(() => ({
    remove: vi.fn(), preview: vi.fn(), refetch: vi.fn(), upload: vi.fn(), create: vi.fn(),
    loading: false, error: false, read: vi.fn(), count: 1, resolve: vi.fn(),
    link: null as { fileUrl: string; fileName: string } | null,
}));
vi.mock('@/api/attachmentApi', async original => ({
    ...await original<object>(),
    useAttachmentsQuery: (...args: unknown[]) => {
        api.read(...args);
        return { data: { list: Array.from({ length: api.count }, (_, i) => ({ id: `doc${i + 1}`, fileUrl: i === 0 ? '/设计.md' : `/设计${i}.md`, ...(i === 0 ? api.link : null), createdAt: '2026-09-17T09:00:00+08:00' })) }, isLoading: api.loading, isError: api.error, refetch: api.refetch };
    },
    useDeleteAttachmentsMutation: () => ({ mutateAsync: api.remove }),
    createAttachment: api.create,
}));
vi.mock('@/api/requirementApi', () => ({ resolveLarkDocumentTitle: api.resolve }));
vi.mock('@/api/projectMaterialsApi', () => ({ uploadProjectMaterial: api.upload }));
vi.mock('@/components/GlobalPreviewModal/store', () => ({ openPreviewModal: api.preview }));
vi.mock('@/utils/errorToast', () => ({ showErrorToast: vi.fn() }));
vi.mock('@/ui', async () => ({
    ...await import('@/ui/SectionHeaderTitle'), ...await import('@/ui/InlineLoading'), ...await import('@/ui/SectionLoading'),
    PopupMenu: (await import('@/ui/PopupMenu')).PopupMenu,
    DangerConfirmDialog: ({ open, onConfirm }: { open: boolean; onConfirm: () => void }) => open ? <button type="button" onClick={onConfirm}>确认删除</button> : null,
}));
vi.mock('@gate/gate-ui', async () => ({
    Tooltip: ({ children }: { children: React.ReactNode }) => children,
    PopupMenu: (await import('@/ui/test/gateUiMocks')).MockPopupMenu,
    Modal: (await import('@/ui/test/gateUiMocks')).MockModal,
    Input: ({ invalid, error, ...props }: ComponentProps<'input'> & { invalid?: boolean; error?: boolean }) => <input {...props} />,
    Button: ({ type, loading, ...props }: ComponentProps<'button'> & { loading?: boolean }) => <button {...props} />,
    showNotification: vi.fn(), Loading: () => <span role="status">加载中</span>,
}));
beforeEach(() => {
    localStorage.clear();
    vi.clearAllMocks(); api.count = 1; api.loading = false; api.error = false; api.link = null;
    api.remove.mockResolvedValue({}); api.refetch.mockResolvedValue({});
    api.resolve.mockResolvedValue({ title: '设计评审' });
    api.upload.mockResolvedValue({ url: '/uploaded.md' }); api.create.mockResolvedValue({});
});
it('card previews through the original same-origin content endpoint; menu actions never preview accidentally', async () => {
    render(<ProjectDocumentsPanel projectId="p1" />);
    expect(api.read).toHaveBeenCalledWith('project-document', 'p1');
    expect(screen.getByRole('article', { name: '设计.md' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '预览 设计.md' }));
    expect(api.preview).toHaveBeenCalledWith({ url: '/api/attachments/doc1/content', fileName: '设计.md' });
    api.preview.mockClear();
    fireEvent.click(screen.getByRole('button', { name: '更多操作：设计.md' }));
    expect(api.preview).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    expect(api.remove).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '确认删除' }));
    await waitFor(() => expect(api.remove).toHaveBeenCalledWith('doc1'));
    expect(api.preview).not.toHaveBeenCalled();
});
it('read-only users retain preview without upload or delete', () => {
    render(<ProjectDocumentsPanel projectId="p1" readOnly />);
    expect(screen.queryByRole('button', { name: '文档操作' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '预览 设计.md' }));
    expect(api.preview).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('button', { name: '删除' })).toBeNull();
});
it('upload retains its project-document entity and refresh pipeline', async () => {
    const { container } = render(<ProjectDocumentsPanel projectId="p1" />);
    const file = new File(['# 文档'], '上传.md', { type: 'text/markdown' });
    fireEvent.change(container.querySelector('input[type=file]')!, { target: { files: [file] } });
    await waitFor(() => expect(api.create).toHaveBeenCalledWith({ entityType: 'project-document', entityId: 'p1', fileUrl: '/uploaded.md', fileName: '上传.md' }));
    expect(api.upload).toHaveBeenCalledWith(file, { projectId: 'p1', category: 'project-document', entityType: 'project-document', entityId: 'p1' });
    expect(api.refetch).toHaveBeenCalledTimes(1);
});
it('Escape dismisses the document menu without closing the project drawer', async () => {
    const closeDrawer = vi.fn();
    render(<div onKeyDown={event => { if (event.key === 'Escape') closeDrawer(); }}><ProjectDocumentsPanel projectId="p1" /></div>);
    fireEvent.click(screen.getByRole('button', { name: '更多操作：设计.md' }));
    fireEvent.keyDown(screen.getByRole('button', { name: '删除' }), { key: 'Escape' });
    await waitFor(() => expect(screen.queryByRole('button', { name: '删除' })).toBeNull());
    expect(closeDrawer).not.toHaveBeenCalled();
});
it('document failure has a local retry instead of pretending to be an empty list', () => {
    api.error = true;
    render(<ProjectDocumentsPanel projectId="p1" />);
    expect(screen.getByText('文档加载失败')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    expect(api.refetch).toHaveBeenCalledTimes(1);
});

it('folds project documents in list view and keeps hidden cards inert until expanded', () => {
    api.count = 4;
    const { container } = render(<ProjectDocumentsPanel projectId="p1" />);
    fireEvent.click(screen.getByRole('button', { name: '切换为列表' }));
    expect(screen.getAllByRole('article')).toHaveLength(3);
    expect(container.querySelector('[inert]')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '更多（1）' }));
    expect(screen.getAllByRole('article')).toHaveLength(4);
    fireEvent.click(screen.getByRole('button', { name: '预览 设计3.md' }));
    expect(api.preview).toHaveBeenCalledWith({ url: '/api/attachments/doc4/content', fileName: '设计3.md' });
    fireEvent.click(screen.getByRole('button', { name: '收起' }));
    expect(screen.getAllByRole('article')).toHaveLength(3);
});

it('adds a Lark link to the project document list and refreshes it', async () => {
    const { rerender } = render(<ProjectDocumentsPanel projectId="p1" />);
    fireEvent.click(screen.getByRole('button', { name: '文档操作' }));
    fireEvent.click(await screen.findByRole('button', { name: '添加链接' }));
    const url = screen.getByPlaceholderText('粘贴飞书或 Lark 文档链接');
    fireEvent.change(url, { target: { value: 'https://test.feishu.cn.evil.test/docx/abc' } });
    fireEvent.click(screen.getByRole('button', { name: '添加' }));
    expect((await screen.findByRole('alert')).textContent).toBe('请输入有效的飞书或 Lark HTTPS 链接');
    expect(api.create).not.toHaveBeenCalled();
    fireEvent.change(url, { target: { value: 'https://test.feishu.cn/docx/abc' } });
    await waitFor(() => expect(screen.getByPlaceholderText('飞书链接自动识别名称')).toHaveProperty('value', '设计评审'));
    fireEvent.click(screen.getByRole('button', { name: '添加' }));
    await waitFor(() => expect(api.create).toHaveBeenCalledWith({
        entityType: 'project-document', entityId: 'p1', fileUrl: 'https://test.feishu.cn/docx/abc', fileName: '设计评审',
    }));
    await waitFor(() => expect(api.refetch).toHaveBeenCalledTimes(1));
    expect(api.upload).not.toHaveBeenCalled();

    api.link = { fileUrl: 'https://test.feishu.cn/docx/abc', fileName: '设计评审' };
    rerender(<ProjectDocumentsPanel projectId="p1" />);
    const open = vi.spyOn(window, 'open').mockImplementation(() => null);
    fireEvent.click(screen.getByRole('button', { name: '打开链接 设计评审' }));
    expect(open).toHaveBeenCalledWith(api.link.fileUrl, '_blank', 'noopener,noreferrer');
    expect(api.preview).not.toHaveBeenCalled();
    open.mockRestore();
});
