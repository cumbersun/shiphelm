import { beforeEach, expect, it, vi } from 'vitest';
import { forwardRef, useImperativeHandle, useRef } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App } from 'antd';
import { ProjectSpaceBugDetailPage } from './ProjectSpaceBugDetailPage';

const state = vi.hoisted(() => ({
    detail: { data: undefined as any, isLoading: true, isError: false, isFetching: false, error: undefined as unknown, refetch: vi.fn() },
    readHtml: undefined as undefined | (() => Promise<string>),
    artifactContent: vi.fn().mockResolvedValue('产物正文'),
    workItems: [] as Array<{ id: string; title?: string; assigneeUserId?: string; assigneeName?: string }>,
    patch: vi.fn().mockResolvedValue({}),
    docsError: false,
    documents: [] as Array<Record<string, unknown>>,
    documentContent: vi.fn().mockResolvedValue('文档正文'),
    uploadDocument: vi.fn().mockResolvedValue({ id: 'uploaded' }),
    uploadMaterial: vi.fn().mockResolvedValue({ url: 'https://cdn.example.com/shot.png' }),
    createAttachment: vi.fn().mockResolvedValue({ id: 'att' }),
    createLink: vi.fn().mockResolvedValue({ id: 'link' }),
    deleteDocument: vi.fn().mockResolvedValue(undefined),
}));
vi.mock('@/ui/RightDrawer', () => ({ RightDrawer: () => null }));
vi.mock('@/api/projectMaterialsApi', () => ({ uploadProjectMaterial: (...args: unknown[]) => state.uploadMaterial(...args) }));
vi.mock('@/api/attachmentApi', () => ({
    createAttachment: (...args: unknown[]) => state.createAttachment(...args),
    deleteAttachment: vi.fn(),
    getAttachmentContentUrl: (id: string) => `/api/attachments/${id}/content`,
}));
vi.mock('@/api/bugApi', () => ({
    useBugDetailQuery: () => state.detail,
    useBugEnumsQuery: () => ({ data: {} }),
    usePatchBugMutation: () => ({ mutateAsync: state.patch, isPending: false }),
    useBugDocumentsQuery: () => ({
        data: state.documents,
        isFetching: false,
        isError: state.docsError,
        refetch: vi.fn(),
    }),
    useUploadBugDocumentMutation: () => ({ mutateAsync: state.uploadDocument, isPending: false }),
    useCreateBugDocumentLinkMutation: () => ({ mutateAsync: state.createLink, isPending: false }),
    useDeleteBugDocumentMutation: () => ({ mutateAsync: state.deleteDocument, isPending: false }),
    getBugDocumentContent: state.documentContent,
}));
vi.mock('@/api/parentBusinessApi', () => ({
    useBusinessTreeQuery: () => ({ data: { list: [] } }),
    getEditableBusinessTreeCascaderOptions: () => [],
    resolveBusinessLineOptionSelection: () => undefined,
}));
vi.mock('@/api/requirementApi', () => ({ useUsersQuery: () => ({ data: { list: [] } }), useSearchRequirementsForRelatedQuery: () => ({ data: [], isFetching: false }), fetchTasksByWorkItem: async () => [{ id: 'task', task_no: 'TASK-1' }] }));
vi.mock('@/api/artifactApi', () => ({
    listArtifactsByWorkItem: async (workItemId: string) => [
        { artifact_id: 'old', task_id: 'task', file_name: '旧稿.md', format: 'markdown', mime_type: 'text/markdown', size_bytes: 20, created_at: 1 },
        { artifact_id: 'latest', task_id: 'task', file_name: '修复说明.md', format: 'markdown', mime_type: 'text/markdown', size_bytes: 1024, created_at: new Date(2026, 8, 16, 14, 30, 45).getTime() / 1000, producer: { username: '修复文档作者' } },
        { artifact_id: 'orphan', task_id: 'missing', file_name: '无效产物.md', created_at: 3 },
    ].map(artifact => ({ ...artifact, artifact_id: state.workItems.length > 1 ? `${artifact.artifact_id}-${workItemId}` : artifact.artifact_id })),
    getArtifactContent: state.artifactContent,
}));
vi.mock('@/api/workItemsApi', () => ({
    fetchWorkItem: vi.fn(),
    useWorkItemsQuery: () => ({ data: { items: state.workItems }, isFetching: false, isError: false, refetch: vi.fn() }),
}));
vi.mock('@/api/dashboardApi', () => ({ fetchDashboardRequirements: async () => ({ list: [], hasMore: false }) }));
vi.mock('@/views/requirement-lifecycle/work-item-execution-v5', () => ({ MulticaHeaderButton: () => null, LocalToolsHeaderButton: () => <button>本地工具</button> }));
vi.mock('@/views/requirement-lifecycle/RequirementDetailPreviewDrawer', () => ({ RequirementDetailPreviewDrawer: () => null }));
vi.mock('@/components/activity/ActivityTimelinePanel', () => ({ ActivityTimelinePanel: ({ bugAssigneeUserIds }: { bugAssigneeUserIds?: string[] }) => <div data-testid="bug-activity" data-executors={bugAssigneeUserIds?.join(',')}>动态内容</div> }));
vi.mock('@/components/rich-text-editor', async () => ({
    ...await vi.importActual<typeof import('@/components/rich-text-editor')>('@/components/rich-text-editor'),
    RichTextEditor: forwardRef(({ value, onChange, disabled }: any, ref) => {
        const currentValue = useRef(value);
        currentValue.current = value;
        useImperativeHandle(ref, () => ({ getHtmlAfterUploads: () => state.readHtml ? state.readHtml() : Promise.resolve(currentValue.current) }), []);
        return <textarea aria-label="描述编辑器" disabled={disabled} value={value} onChange={event => onChange(event.target.value)} />;
    }),
}));
vi.mock('@/components/bug/BugStatusTransitionPopover', () => ({ BugStatusTransitionPopover: ({ children }: any) => children }));
vi.mock('@/components/work-item-tags/WorkItemTagField', () => ({ WorkItemTagField: () => null }));
vi.mock('@/components/ArtifactPreviewModal', () => ({ ArtifactPreviewModal: ({ open, fileName, body, onClose }: any) => open ? <div role="dialog" aria-label={fileName}>{body}<button onClick={onClose}>关闭文档</button></div> : null }));

function view() {
    const close = vi.fn();
    const fullscreen = vi.fn();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const content = <QueryClientProvider client={client}><App><MemoryRouter>
        <ProjectSpaceBugDetailPage bugId="bug" embeddedPreview onClosePreview={close} onToggleFullscreen={fullscreen} />
    </MemoryRouter></App></QueryClientProvider>;
    return { ...render(content), close, fullscreen, content };
}

beforeEach(() => { localStorage.clear();
    state.readHtml = undefined;
    state.detail.data = undefined;
    state.detail.isLoading = true;
    state.detail.isError = false;
    state.detail.error = undefined;
    state.docsError = false;
    state.documents = [];
    state.workItems = [];
    vi.clearAllMocks();
});

it('real BUG entry keeps close and fullscreen available during initial loading', () => {
    const { close, fullscreen } = view();
    fireEvent.click(screen.getByRole('button', { name: '关闭BUG详情' }));
    fireEvent.click(screen.getByRole('button', { name: '全屏' }));
    expect(close).toHaveBeenCalledOnce();
    expect(fullscreen).toHaveBeenCalledOnce();
});

it('real BUG entry distinguishes permission, missing and retryable errors', () => {
    state.detail.isLoading = false;
    state.detail.isError = true;
    state.detail.error = new Error('Network Error');
    const { rerender, content } = view();
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    expect(state.detail.refetch).toHaveBeenCalledOnce();
    state.detail.error = { response: { status: 403 } };
    rerender(<div>{content}</div>);
    expect(screen.getByText('没有权限查看该BUG')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '重试' })).toBeNull();
});

function loaded() {
    state.detail.isLoading = false;
    state.detail.data = { id: 'bug', bugNo: 'BUG-1', title: '示例 BUG', description: '<p>原有描述</p>', status: 'new', severity: 'minor', attachments: [], assigneeUserIds: [], assignees: [], watcherUserIds: [], watchers: [] };
}

it('passes current Bug executors to activity feedback without watchers', () => {
    loaded();
    state.detail.data.assigneeUserIds = ['executor-1', 'executor-2'];
    state.detail.data.watcherUserIds = ['watcher'];
    view();
    expect(screen.getByTestId('bug-activity').getAttribute('data-executors')).toBe('executor-1,executor-2');
});

it.each(['', '<p><br></p>', '<p>&nbsp;</p>'])('shows an editable empty description for blank rich text: %s', (description) => {
    loaded();
    state.detail.data.description = description;
    view();
    // 可编辑的空描述显示输入提示，与需求描述一致
    expect(screen.getByText('请输入 BUG 描述，输入 / 快速插入内容')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '编辑 BUG 描述' }));
    expect(screen.getByRole('textbox', { name: '描述编辑器' })).toBeTruthy();
    expect(state.patch).not.toHaveBeenCalled();
});

it('keeps an image-only description visible instead of showing an empty state', () => {
    loaded();
    state.detail.data.description = '<p><img src="/example.png" alt="复现截图" /></p>';
    view();
    expect(screen.queryByText(/请输入 BUG 描述/)).toBeNull();
    expect(screen.getByRole('img', { name: '复现截图' })).toBeTruthy();
});

it('real BUG entry keeps cached detail visible after a refresh error and connects properties', async () => {
    loaded();
    state.detail.isError = true;
    state.detail.error = new Error('Network Error');
    view();
    expect(screen.getByRole('button', { name: '编辑 BUG 标题' })).toBeTruthy();
    const properties = screen.getByRole('button', { name: '显示属性' });
    fireEvent.click(properties);
    expect(properties.getAttribute('aria-expanded')).toBe('true');
    fireEvent.keyDown(screen.getByText('原有描述'), { key: 'Escape' });
    expect(properties.getAttribute('aria-expanded')).toBe('false');
    await waitFor(() => expect(document.activeElement).toBe(properties));
});

it('documents show a local retry instead of an empty result when loading fails', () => {
    loaded();
    state.docsError = true;
    view();
    expect(screen.getByText('文档加载失败')).toBeTruthy();
    expect(screen.getByRole('button', { name: '重新加载文档' })).toBeTruthy();
    expect(screen.queryByText('当前暂无文档')).toBeNull();
});

it.each(['outside', 'collapse'])('real BUG entry waits for uploaded HTML, then persists in the background: %s', async (action) => {
    loaded();
    let finishUpload!: (html: string) => void;
    let finishSave!: (value: unknown) => void;
    const upload = new Promise<string>(resolve => { finishUpload = resolve; });
    state.readHtml = () => upload;
    state.patch.mockImplementationOnce(() => new Promise(resolve => { finishSave = resolve; }));
    view();
    fireEvent.click(screen.getByText('原有描述'));
    const editor = screen.getByRole('textbox', { name: '描述编辑器' });
    fireEvent.change(editor, { target: { value: '<p><img src="blob:pending"></p>' } });
    if (action === 'outside') fireEvent.mouseDown(document.body);
    else fireEvent.click(screen.getByRole('button', { name: '折叠描述' }));
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 20)); });
    expect(state.patch).not.toHaveBeenCalled();
    expect(screen.queryByRole('textbox', { name: '描述编辑器' })).not.toBeNull();
    await act(async () => finishUpload('<p><img src="https://example.com/final.png"></p>'));
    await waitFor(() => expect(state.patch).toHaveBeenCalledOnce());
    expect(JSON.stringify(state.patch.mock.calls)).toContain('https://example.com/final.png');
    expect(JSON.stringify(state.patch.mock.calls)).not.toContain('blob:');
    // 乐观保存：上传完成即退出编辑，右上角提示保存状态
    await waitFor(() => expect(editor.isConnected).toBe(false));
    expect(screen.getByText('保存中…')).toBeTruthy();
    await act(async () => finishSave({}));
    await waitFor(() => expect(screen.getByText('已保存')).toBeTruthy());
});

it('document cards list bug documents and open preview from the dedicated API', async () => {
    loaded();
    state.documents = [{
        id: 'doc-1',
        kind: 'FILE',
        title: '修复说明.md',
        file_name: '修复说明.md',
        format: 'markdown',
        mime_type: 'text/markdown',
        size_bytes: 1024,
        created_at: new Date(2026, 8, 16, 14, 30, 45).getTime() / 1000,
    }];
    view();
    const card = await screen.findByRole('button', { name: '预览 修复说明.md' });
    expect(card.getAttribute('title')).toBe('修复说明.md');
    expect(screen.getByText('09-16 14:30').getAttribute('title')).toBe('2026-09-16 14:30:45');
    fireEvent.click(card);
    await waitFor(() => expect(screen.getByRole('dialog').textContent).toContain('文档正文'));
    expect(state.documentContent).toHaveBeenCalledExactlyOnceWith('bug', 'doc-1');
    fireEvent.click(screen.getByRole('button', { name: '关闭文档' }));
    expect(screen.queryByRole('dialog')).toBeNull();
});

it('folds BUG documents in list view and still previews after expansion', async () => {
    loaded();
    state.documents = Array.from({ length: 4 }, (_, i) => ({
        id: `doc-${i}`,
        kind: 'FILE',
        title: '修复说明.md',
        file_name: '修复说明.md',
        format: 'markdown',
        mime_type: 'text/markdown',
        size_bytes: 1024,
        created_at: 20,
    }));
    const { container } = view();
    fireEvent.click(screen.getByRole('button', { name: '切换为列表' }));
    const more = await screen.findByRole('button', { name: '更多（1）' });
    expect(screen.getAllByRole('article', { name: '修复说明.md' })).toHaveLength(3);
    expect(container.querySelector('[inert]')).toBeTruthy();
    fireEvent.click(more);
    expect(screen.getAllByRole('article', { name: '修复说明.md' })).toHaveLength(4);
    fireEvent.click(screen.getAllByRole('button', { name: '预览 修复说明.md' })[3]);
    await waitFor(() => expect(state.documentContent).toHaveBeenCalledWith('bug', 'doc-3'));
});

it('shows the same circular plus action as task documents', async () => {
    loaded();
    view();
    const plus = await screen.findByRole('button', { name: '文档操作' });
    expect(plus.className).toContain('detail-section-action-button');
    fireEvent.click(plus);
    expect(screen.getByRole('button', { name: '上传文档' })).toBeTruthy();
    expect(screen.getByRole('button', { name: '添加链接' })).toBeTruthy();
});

it('uploads a local file and adds a link from the document plus menu', async () => {
    loaded();
    const { container } = view();
    const plus = await screen.findByRole('button', { name: '文档操作' });
    const fileInput = container.querySelector('input[accept=".md,.markdown,.html,.htm,.xmind"]') as HTMLInputElement;
    fireEvent.change(fileInput, { target: { files: [new File(['# doc'], '复现.md', { type: 'text/markdown' })] } });
    await waitFor(() => expect(state.uploadDocument).toHaveBeenCalledWith({
        file: expect.any(File),
        title: '复现.md',
        format: 'markdown',
    }));
    fireEvent.click(plus);
    fireEvent.click(screen.getByRole('button', { name: '添加链接' }));
    fireEvent.change(screen.getByPlaceholderText('请输入链接名称'), { target: { value: '飞书文档' } });
    fireEvent.change(screen.getByPlaceholderText('https://example.com/document'), { target: { value: 'https://example.com/doc' } });
    fireEvent.click(screen.getByRole('button', { name: '添加' }));
    await waitFor(() => expect(state.createLink).toHaveBeenCalledWith({
        title: '飞书文档',
        url: 'https://example.com/doc',
    }));
});

it('uploads a supported description attachment from the native file input and skips an unsupported file', async () => {
    loaded();
    view();
    const button = screen.getByRole('button', { name: '上传附件' });
    const input = button.closest('.detail-description-attachments')?.querySelector('input[type="file"]') as HTMLInputElement;
    expect(input).toBeTruthy();
    expect(input.accept).toContain('image/*');
    expect(document.querySelector('.ant-upload')).toBeNull();
    fireEvent.change(input, { target: { files: [
        new File(['img'], 'shot.png', { type: 'image/png' }),
        new File(['x'], 'a.exe', { type: 'application/octet-stream' }),
    ] } });
    await waitFor(() => expect(state.uploadMaterial).toHaveBeenCalledTimes(1));
    expect(state.uploadMaterial).toHaveBeenCalledWith(expect.any(File), expect.objectContaining({
        category: 'bug-attachment',
        entityType: 'bug',
        entityId: 'bug',
    }));
    expect(state.uploadMaterial.mock.calls[0]?.[0].name).toBe('shot.png');
    await waitFor(() => expect(state.createAttachment).toHaveBeenCalledWith({
        entityType: 'bug',
        entityId: 'bug',
        fileUrl: 'https://cdn.example.com/shot.png',
        fileName: 'shot.png',
    }));
    expect(input.value).toBe('');
});

it('lists bug documents and deletes them from the card menu', async () => {
    loaded();
    state.documents = [{
        id: 'manual',
        kind: 'FILE',
        title: '外部文档.md',
        file_name: '外部文档.md',
        format: 'markdown',
        mime_type: 'text/markdown',
        size_bytes: 12,
        created_at: 20,
    }];
    view();
    expect(await screen.findByRole('article', { name: '外部文档.md' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '更多操作：外部文档.md' }));
    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    await waitFor(() => expect(state.deleteDocument).toHaveBeenCalledWith('manual'));
});
