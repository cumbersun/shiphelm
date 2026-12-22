import { test, expect, vi } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter, useNavigate } from 'react-router-dom';
import { createTaskFake } from './taskManagementFake';
import { newTaskDraft } from './taskManagementModel';
import type { TaskGateway } from './taskManagementGateway';
import { TaskManagementPage } from './TaskManagementPage';
const runtime = vi.hoisted(() => ({ gateway: undefined as TaskGateway | undefined }));
vi.mock('./taskManagementRuntime', () => ({ taskMockEnabled: true, getTaskGateway: async () => runtime.gateway, useTaskContext: (spaceId: string) => ({ spaceId, userId: 'me', userName: '我' }) }));
vi.mock('@/ui', () => ({ PageHeader: ({ title }: { title: string }) => <h1>{title}</h1>, CreateButton: ({ children, onClick }: any) => <button onClick={onClick}>{children}</button> }));
vi.mock('@/components/advanced-entity/AdvancedEntityListPage', () => ({ AdvancedEntityListPage: ({ spaceId, onRowClick, primaryAction }: any) => <>{primaryAction}<button onClick={() => onRowClick({ id: 'selected' })}>空间列表 {spaceId}</button></> }));
vi.mock('./TaskDrawer', () => ({ TaskDrawer: ({ context, taskId, creating, onClose }: any) => <div role="dialog">{context.spaceId}:{creating ? '新建' : taskId}<button onClick={onClose}>关闭详情</button></div> }));
function SwitchSpace() { const navigate = useNavigate(); return <button onClick={() => navigate('/project-space/tasks?spaceId=other&independentTask=old')}>切换空间</button>; }
test('详情 URL 可恢复，切换空间清除旧任务，并在新空间创建', async () => {
    runtime.gateway = createTaskFake();
    const context = { spaceId: 's', userId: 'me', userName: '我' };
    await runtime.gateway.create(context, { ...newTaskDraft(context), title: '旧任务', businessLineId: 'demo-business' });
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><MemoryRouter initialEntries={['/project-space/tasks?spaceId=s&independentTask=old']}><SwitchSpace /><TaskManagementPage /></MemoryRouter></QueryClientProvider>);
    expect(screen.getByRole('dialog').textContent).toContain('s:old');
    fireEvent.click(screen.getByText('切换空间'));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await screen.findByText('空间列表 other');
    fireEvent.click(screen.getByRole('button', { name: '新建任务' }));
    expect(screen.getByRole('dialog').textContent).toContain('other:新建');
});
