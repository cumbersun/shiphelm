import { beforeEach, expect, it, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import type { ReactNode } from 'react';
import type { ActivityNotificationGroup as NotificationGroup } from '@/api/notificationsApi';
import { NotificationObjectDetail } from './NotificationObjectDetail';
const api = vi.hoisted(() => ({ workItem: vi.fn() }));
vi.mock('@/api/workItemsApi', () => ({ fetchWorkItem: api.workItem }));
vi.mock('@/views/project-space/task-management/taskManagementRuntime', () => ({ useTaskContext: (spaceId: string) => ({ spaceId, userId: 'me' }) }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (selector: (s: unknown) => unknown) => selector({ user: { userId: 'me' } }) }));
vi.mock('@/ui', () => ({ RightDrawer: ({ children }: { children: ReactNode }) => <div>{children}</div> }));
vi.mock('@/ui/DetailLoadState', () => ({ DetailLoadState: ({ loading, onRetry, onClose }: { loading: boolean; onRetry: () => void; onClose: () => void }) => <div>{loading ? '加载中' : '加载失败'}<button onClick={onRetry}>重试</button><button onClick={onClose}>关闭</button></div> }));
vi.mock('@/views/requirement-lifecycle/RequirementDetailPreviewDrawer', () => ({ RequirementDetailPreviewDrawer: (p: Record<string, unknown>) => <output data-testid="requirement">{JSON.stringify(p)}</output> }));
vi.mock('@/views/project-space/bugs/BugDetailPreviewDrawer', () => ({ BugDetailPreviewDrawer: (p: Record<string, unknown>) => <output data-testid="bug">{JSON.stringify(p)}</output> }));
vi.mock('@/views/project-space/project-manage/detail/ProjectDetailDrawer', () => ({ ProjectDetailDrawer: (p: Record<string, unknown>) => <output data-testid="project">{JSON.stringify(p)}</output> }));
vi.mock('@/views/project-space/task-management/TaskDrawer', () => ({ TaskDrawer: (p: Record<string, unknown>) => <output data-testid="mission">{JSON.stringify(p)}</output> }));
vi.mock('@/views/project-space/feedback/FeedbackDetailPanel', () => ({ FeedbackDetailPanel: (p: Record<string, unknown>) => <output data-testid="feedback">{JSON.stringify(p)}</output> }));
const group = { objectId: 'object', requirementId: 'req', spaceId: 'space', rootId: 'root', latestId: 'reply' } as NotificationGroup;
function mount(type: NotificationGroup['objectType'], close = vi.fn()) {
    return render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><MemoryRouter><NotificationObjectDetail group={{ ...group, objectType: type }} onClose={close} /></MemoryRouter></QueryClientProvider>);
}
beforeEach(() => { vi.clearAllMocks(); api.workItem.mockResolvedValue({ id: 'object', workItemType: 'task', taskKind: 'development' }); });
it.each(['requirement', 'bug', 'project', 'mission', 'feedback'] as const)('passes exact message and thread IDs into the existing %s detail', async type => {
    mount(type);
    const props = JSON.parse((await screen.findByTestId(type)).textContent!);
    expect(props).toMatchObject({ initialCommentId: 'reply', initialParentCommentId: 'root' });
    if (type === 'mission') expect(props.context.spaceId).toBe('space');
});
it('resolves a work item before opening its requirement task view', async () => {
    mount('task');
    expect(JSON.parse((await screen.findByTestId('requirement')).textContent!)).toMatchObject({ requirementId: 'req', initialWorkItemId: 'object', initialCommentId: 'reply', closeInitialWorkItemOnExit: true });
    expect(api.workItem).toHaveBeenCalledWith('object');
});
it('shows a retryable error instead of opening the wrong work item', async () => {
    api.workItem.mockRejectedValueOnce(new Error('unavailable'));
    mount('task');
    await screen.findByText('加载失败');
    expect(screen.queryByTestId('requirement')).toBeNull();
    fireEvent.click(screen.getByText('重试'));
    await screen.findByTestId('requirement');
});

it('routes operation work items to their requirement node like the workbench', async () => {
    api.workItem.mockResolvedValue({ id: 'object', workItemType: 'task', taskKind: 'operation', nodeCode: 'design' });
    mount('task');
    const props = JSON.parse((await screen.findByTestId('requirement')).textContent!);
    expect(props.initialSelectedCardId).toBe('design');
    expect(props.initialWorkItemId).toBeUndefined();
});
it('keeps an operation with a missing node in an explicit error state', async () => {
    api.workItem.mockResolvedValue({ id: 'object', workItemType: 'task', taskKind: 'operation' });
    mount('task');
    await screen.findByText('加载失败');
    expect(screen.queryByTestId('requirement')).toBeNull();
});

it('opens a parent requirement without inheriting the child message focus', async () => {
    render(<QueryClientProvider client={new QueryClient()}><MemoryRouter><NotificationObjectDetail group={{ ...group, objectType: 'requirement', objectId: 'parent', rootId: '', latestId: '' }} onClose={vi.fn()} /></MemoryRouter></QueryClientProvider>);
    const props = JSON.parse((await screen.findByTestId('requirement')).textContent!);
    expect(props.requirementId).toBe('parent');
    expect(props.initialCommentId).toBeUndefined();
    expect(props.initialParentCommentId).toBeUndefined();
    expect(props.initialWorkItemId).toBeUndefined();
});

it('opens an urge task using the existing task drawer without treating the urge as a comment', async () => {
    render(<QueryClientProvider client={new QueryClient()}><MemoryRouter><NotificationObjectDetail group={{ ...group, kind: 'task_urge', objectType: 'task' }} onClose={vi.fn()} /></MemoryRouter></QueryClientProvider>);
    const props = JSON.parse((await screen.findByTestId('requirement')).textContent!);
    expect(props).toMatchObject({ requirementId: 'req', initialWorkItemId: 'object', closeInitialWorkItemOnExit: true, syncFullscreenWithUrl: false });
    expect(props.initialCommentId).toBeUndefined();
    expect(props.initialParentCommentId).toBeUndefined();
});

it('opens urge completion in the requirement drawer, focuses the node and keeps the completion intent local', async () => {
    api.workItem.mockResolvedValue({ id: 'object', workItemType: 'task', taskKind: 'development', nodeCode: 'development' });
    render(<QueryClientProvider client={new QueryClient()}><MemoryRouter><NotificationObjectDetail group={{ ...group, kind: 'task_urge', objectType: 'task' }} completeTask onClose={vi.fn()} /></MemoryRouter></QueryClientProvider>);
    const props = JSON.parse((await screen.findByTestId('requirement')).textContent!);
    expect(props).toMatchObject({ requirementId: 'req', initialCompleteWorkItemId: 'object', initialSelectedCardId: 'development', syncFullscreenWithUrl: false });
    expect(props.initialWorkItemId).toBeUndefined();
    expect(props.initialCommentId).toBeUndefined();
});
