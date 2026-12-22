import type { ReactNode } from 'react';
import { beforeEach, expect, test, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { TaskDrawer } from './TaskDrawer';

const state = vi.hoisted(() => ({
    peopleLoading: true, peopleError: '', businessLoading: true, businessError: '',
    iterationLoading: false, iterationError: '', iterationEnabled: false,
    options: vi.fn(), create: vi.fn(), retryBusiness: vi.fn(),
}));
vi.mock('@/ui', async original => ({
    ...await original<typeof import('@/ui')>(),
    RightDrawer: ({ children }: { children: ReactNode }) => <div role="dialog">{children}</div>,
}));
vi.mock('./taskManagementRuntime', () => ({
    taskMockEnabled: false,
    getTaskGateway: async () => ({ options: state.options, create: state.create }),
    useRefreshTasks: () => async () => {},
}));
vi.mock('./useTaskPeople', () => ({ useTaskPeople: () => ({
    options: [{ value: 'me', label: '我' }], loading: state.peopleLoading, error: state.peopleError,
    onSearch: () => {}, retry: () => {},
}) }));
vi.mock('./useTaskMetadata', () => ({ useTaskMetadata: () => ({
    businessLines: [{ value: 'business', label: '业务线' }], iterations: [], businessLineLabel: '业务线',
    businessLoading: state.businessLoading, businessError: state.businessError,
    iterationLoading: state.iterationLoading, iterationError: state.iterationError,
    iterationEnabled: state.iterationEnabled, retryBusiness: state.retryBusiness, retryIterations: () => {},
}) }));
beforeEach(() => {
    Object.assign(state, { peopleLoading: true, peopleError: '', businessLoading: true, businessError: '', iterationLoading: false, iterationError: '', iterationEnabled: false });
    state.options.mockReset().mockImplementation(() => new Promise(() => {}));
    state.create.mockReset().mockResolvedValue({ id: 'created' });
    state.retryBusiness.mockReset();
});
function mount() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const close = vi.fn();
    const tree = () => <QueryClientProvider client={client}><MemoryRouter><TaskDrawer creating context={{ spaceId: 's', userId: 'me', userName: '我' }} onClose={close} /></MemoryRouter></QueryClientProvider>;
    const view = render(tree());
    return { close, refresh: () => view.rerender(tree()) };
}
function fillRequired() {
    fireEvent.change(screen.getByLabelText('任务名称'), { target: { value: '加载期间填写' } });
    fireEvent.change(screen.getByLabelText('主导业务线 *'), { target: { value: 'business' } });
}
test('选项尚未就绪时立即显示可编辑表单，不调用聚合选项接口；数据就绪不丢草稿并可创建', async () => {
    const view = mount();
    expect((screen.getByLabelText('任务名称') as HTMLInputElement).disabled).toBe(false);
    fillRequired();
    expect((screen.getByText('创建') as HTMLButtonElement).disabled).toBe(true);
    expect(state.options).not.toHaveBeenCalled();
    expect(state.create).not.toHaveBeenCalled();
    state.peopleLoading = false;
    state.businessLoading = false;
    view.refresh();
    expect((screen.getByLabelText('任务名称') as HTMLInputElement).value).toBe('加载期间填写');
    fireEvent.click(screen.getByText('创建'));
    await waitFor(() => expect(view.close).toHaveBeenCalledOnce());
    expect(state.create).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ title: '加载期间填写', businessLineId: 'business', assigneeId: 'me' }));
});
test.each(['peopleError', 'businessError', 'iterationError'] as const)('%s时保留表单并阻止创建，恢复后允许重试', field => {
    state.peopleLoading = false; state.businessLoading = false; state.iterationEnabled = true;
    state[field] = '选项加载失败';
    const view = mount(); fillRequired();
    expect(screen.getByLabelText('任务名称')).toBeTruthy();
    expect(screen.getByText('选项加载失败')).toBeTruthy();
    expect((screen.getByText('创建') as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByText('创建')); expect(state.create).not.toHaveBeenCalled();
    state[field] = ''; view.refresh();
    expect((screen.getByText('创建') as HTMLButtonElement).disabled).toBe(false);
});
test('启用迭代且正在加载时阻止创建；未启用迭代不额外阻塞', () => {
    state.peopleLoading = false; state.businessLoading = false;
    state.iterationEnabled = true; state.iterationLoading = true;
    const view = mount(); fillRequired();
    expect((screen.getByText('创建') as HTMLButtonElement).disabled).toBe(true);
    state.iterationEnabled = false; view.refresh();
    expect((screen.getByText('创建') as HTMLButtonElement).disabled).toBe(false);
});
