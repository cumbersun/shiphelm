import { beforeEach, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App } from 'antd';
import { ProjectSpaceBugDetailPage } from './ProjectSpaceBugDetailPage';

const state = vi.hoisted(() => ({
    detail: { data: undefined as any, isLoading: true, isError: false, isFetching: false, error: undefined as unknown, refetch: vi.fn() },
    patch: vi.fn().mockResolvedValue({}),
    docsError: false,
    workItems: [] as Array<{ id: string; title: string }>,
    artifactContent: vi.fn().mockResolvedValue('文档正文'),
}));
vi.mock('@/ui/RightDrawer', () => ({ RightDrawer: () => null }));
vi.mock('@/api/bugApi', () => ({
    useBugDetailQuery: () => state.detail,
    useBugEnumsQuery: () => ({ data: {} }),
    usePatchBugMutation: () => ({ mutateAsync: state.patch, isPending: false }),
    useBugDocumentsQuery: () => ({ data: [], isFetching: false, isError: false, refetch: vi.fn() }),
    useUploadBugDocumentMutation: () => ({ mutateAsync: vi.fn(), isPending: false }),
    useCreateBugDocumentLinkMutation: () => ({ mutateAsync: vi.fn(), isPending: false }),
    useDeleteBugDocumentMutation: () => ({ mutateAsync: vi.fn(), isPending: false }),
}));
vi.mock('@/api/parentBusinessApi', () => ({
    useBusinessTreeQuery: () => ({ data: { list: [] } }),
    getEditableBusinessTreeCascaderOptions: () => [],
    resolveBusinessLineOptionSelection: () => undefined,
}));
vi.mock('@/api/requirementApi', () => ({ useUsersQuery: () => ({ data: { list: [] } }), useSearchRequirementsForRelatedQuery: () => ({ data: [], isFetching: false }), fetchTasksByWorkItem: async () => [{ id: 'task', task_no: 'TASK-1' }] }));
vi.mock('@/api/artifactApi', () => ({
    listArtifactsByWorkItem: async () => [
        { artifact_id: 'old', task_id: 'task', file_name: '旧稿.md', format: 'markdown', mime_type: 'text/markdown', size_bytes: 20, created_at: 1 },
        { artifact_id: 'latest', task_id: 'task', file_name: '修复说明.md', format: 'markdown', mime_type: 'text/markdown', size_bytes: 1024, created_at: new Date(2026, 8, 16, 14, 30, 45).getTime() / 1000, producer: { username: '修复文档作者' } },
        { artifact_id: 'orphan', task_id: 'missing', file_name: '无效产物.md', created_at: 3 },
    ],
    getArtifactContent: state.artifactContent,
}));
vi.mock('@/api/workItemsApi', () => ({
    useWorkItemsQuery: () => ({ data: { items: state.workItems }, isError: state.docsError, isFetching: false, refetch: vi.fn() }),
    fetchWorkItem: vi.fn(),
}));
vi.mock('@/api/dashboardApi', () => ({ fetchDashboardRequirements: async () => ({ list: [], hasMore: false }) }));
vi.mock('@/views/requirement-lifecycle/work-item-execution-v5', () => ({ MulticaHeaderButton: () => null, LocalToolsHeaderButton: () => <button>本地工具</button> }));
vi.mock('@/views/requirement-lifecycle/RequirementDetailPreviewDrawer', () => ({ RequirementDetailPreviewDrawer: () => null }));
vi.mock('@/components/activity/ActivityTimelinePanel', () => ({ ActivityTimelinePanel: () => <div>动态内容</div> }));
vi.mock('@/components/RichTextEditor', () => ({
    RICH_TEXT_HTML_CONTENT_CLASS: 'rich-text',
    RichTextEditor: ({ value, onChange }: any) => <textarea aria-label="描述编辑器" value={value} onChange={event => onChange(event.target.value)} />,
}));
vi.mock('@/components/bug/BugStatusTransitionPopover', () => ({ BugStatusTransitionPopover: ({ children }: any) => children }));
vi.mock('@/components/work-item-tags/WorkItemTagField', () => ({ WorkItemTagField: () => null }));
vi.mock('./BugDocumentsPanel', () => ({ BugDocumentsPanel: () => null }));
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

beforeEach(() => {
    state.detail.data = undefined;
    state.detail.isLoading = true;
    state.detail.isError = false;
    state.detail.error = undefined;
    state.docsError = false;
    state.workItems = [];
    vi.clearAllMocks();
});


vi.mock('@gate/gate-ui', async () => ({
    ...await vi.importActual<typeof import('@gate/gate-ui')>('@gate/gate-ui'),
    Tooltip: ({children}:any)=>children,
    Avatar: ({name}:any)=><span>{name}</span>,
    Loading: ()=> <span>加载中</span>,
    SelectItemCheckIcon: ()=>null,
    Checkbox: ({checked}:any)=><input type="checkbox" checked={checked} readOnly/>,
    showNotification: vi.fn(),
    SearchSelect: ({ onChange, onDropdownClose }: any) => <div><button aria-label="清除关联需求" onClick={() => onChange(null)}>清除关联需求</button><button onClick={onDropdownClose}>关闭字段菜单</button></div>,
    Select: ({rightSection, onDropdownClose, onChange}:any)=><div>{rightSection}<button onClick={() => onChange('major')}>选择主要级别</button><button onClick={onDropdownClose}>关闭字段菜单</button></div>,
}));
function loaded() {
    state.detail.isLoading = false;
    state.detail.data = { id: 'bug', bugNo: 'BUG-1', title: '示例 BUG', description: '<p>原有描述</p>', status: 'new', severity: 'minor', attachments: [], assigneeUserIds: [], assignees: [], watcherUserIds: [], watchers: [] };
}


it('清除单选关联需求后立即收起，并只提交一次空关联', async () => {
    loaded();
    state.detail.data.requirementId='req';
    state.detail.data.requirementTitle='关联测试';
    view();
    const trigger = screen.getByRole('button', { name: '编辑关联需求' });
    fireEvent.click(trigger.firstElementChild as HTMLElement);
    fireEvent.click(screen.getByRole('button',{name:'清除关联需求'}));
    expect(screen.queryByRole('button', { name: '关闭字段菜单' })).toBeNull();
    await waitFor(()=>expect(state.patch).toHaveBeenCalledWith({requirementId:''}));
    expect(state.patch).toHaveBeenCalledTimes(1);
});

it('枚举选中后收起，保存失败在属性区重试原选择', async () => {
    loaded();
    state.patch.mockRejectedValueOnce(new Error('offline')).mockResolvedValue({});
    view();
    fireEvent.click(screen.getByRole('button', { name: /minor/ }));
    fireEvent.click(screen.getByRole('button', { name: '选择主要级别' }));
    fireEvent.click(screen.getByRole('button', { name: '关闭字段菜单' }));
    expect(screen.queryByRole('button', { name: '关闭字段菜单' })).toBeNull();
    fireEvent.click(await screen.findByRole('button', { name: '重试保存' }));
    await waitFor(() => expect(state.patch).toHaveBeenCalledTimes(2));
    expect(state.patch).toHaveBeenLastCalledWith({ severity: 'major' });
});
