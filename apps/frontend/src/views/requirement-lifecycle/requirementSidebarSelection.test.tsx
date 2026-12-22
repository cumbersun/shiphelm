import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { RequirementDetailSidebarV5, RequirementWatcherSidebarSection } from './RequirementDetailSidebarV5';
import { RelatedRequirementsSidebarField } from './RelatedRequirementsSidebarField';
import { notifyRequirementDetailEditStart } from './requirementDetailEditSession';
import type { Requirement } from '@/types/requirementWorkflow';
import type { ReactNode } from 'react';

const api = vi.hoisted(() => ({ addMembers: vi.fn().mockResolvedValue(undefined), deleteMember: vi.fn().mockResolvedValue(undefined) }));
// Only replace third-party controls and data boundaries; the sidebar's draft and save logic is real.
vi.mock('@gate/gate-ui', () => ({
    Avatar: () => <span />,
    Tooltip: ({ children }: { children: ReactNode }) => children,
    Checkbox: () => <span />,
    showNotification: vi.fn(),
    SearchSelect: ({ onChange, onDropdownClose }: { onChange: (id: string) => void; onDropdownClose: () => void }) => <div>
        <button onClick={() => onChange('chosen-id')}>选择候选项</button>
        <button onClick={onDropdownClose}>关闭选择器</button>
    </div>,
    SearchMultiSelect: ({ onChange, onDropdownClose }: { onChange: (ids: string[]) => void; onDropdownClose: () => void }) => <div>
        <button onClick={() => onChange(['chosen-id'])}>选择候选项</button>
        <button onClick={onDropdownClose}>关闭选择器</button>
    </div>,
}));
vi.mock('@/ui', async () => {
    const gate = await import('@gate/gate-ui');
    return { PopupMenu: () => null, SidebarUserSelect: gate.SearchSelect, SidebarUserMultiSelect: gate.SearchMultiSelect };
});
vi.mock('@/api/requirementApi', () => ({
    useProjectsQuery: () => ({ data: { list: [] } }),
    useUsersQuery: () => ({ data: { list: [{ id: 'chosen-id', username: '候选用户' }] } }),
    useSearchRequirementsForRelatedQuery: () => ({ data: [] }),
    useRequirementTypeSwitchPreview: () => ({ data: undefined, isLoading: false, isFetching: false, isError: false }),
    addRequirementMembers: api.addMembers,
    deleteRequirementMember: api.deleteMember,
}));
vi.mock('@/api/tagApi', () => ({ useRequirementInteractionPolicyQuery: () => ({ data: {}, refetch: vi.fn() }) }));
vi.mock('@/api/activityApi', () => ({ scheduleActivityTimelineRefresh: vi.fn() }));
vi.mock('@/api/iterationApi', () => ({ useIterationsQuery: () => ({ data: { list: [] } }), formatIterationOptionLabel: () => '' }));
vi.mock('@/components/work-item-tags/WorkItemTagField', () => ({ WorkItemTagField: () => null }));
vi.mock('@/utils/errorToast', () => ({ showErrorToast: vi.fn() }));
vi.mock('@/components/BusinessLineMultiCascader', () => ({ BusinessLineMultiCascader: ({ onChange, onDropdownClose }: { onChange: (ids: string[]) => void; onDropdownClose: () => void }) => <div><button onClick={() => onChange(['chosen-id'])}>选择候选项</button><button onClick={onDropdownClose}>关闭选择器</button></div> }));

const requirement = { id: 'test', priority: 'P2', status: 'in_progress', cards: {}, participants: {}, members: [], relatedRequirements: [] } as unknown as Requirement;

it('关联需求单选不等待保存关闭，失败保留重试入口', async () => {
    let reject!: (error: Error) => void;
    const pending = new Promise<void>((_, fail) => { reject = fail; });
    const save = vi.fn().mockImplementationOnce(() => pending).mockResolvedValue(undefined);
    render(<QueryClientProvider client={new QueryClient()}><MemoryRouter>
        <RelatedRequirementsSidebarField multiple={false} selectedRequirements={[]} onChange={save} />
    </MemoryRouter></QueryClientProvider>);
    fireEvent.click(screen.getByRole('button', { name: '添加关联需求' }));
    fireEvent.click(screen.getByRole('button', { name: '选择候选项' }));
    expect(screen.queryByRole('button', { name: '选择候选项' })).toBeNull();
    expect(screen.queryByText('保存中…')).toBeNull();
    expect(save).toHaveBeenCalledExactlyOnceWith(['chosen-id']);
    fireEvent.click(screen.getByRole('button', { name: '添加关联需求' }));
    expect(save).toHaveBeenCalledTimes(1);
    await act(async () => { reject(new Error('offline')); await pending.catch(() => undefined); });
    expect(screen.getByRole('alert')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '选择候选项' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '重试保存' }));
    await waitFor(() => expect(save).toHaveBeenCalledTimes(2));
    expect(save.mock.calls[1]).toEqual(save.mock.calls[0]);
});
function mount(watchers = false, onPatch = vi.fn()) {
    return render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><MemoryRouter>
        {watchers ? <RequirementWatcherSidebarSection requirement={requirement} /> : <RequirementDetailSidebarV5 requirement={requirement} onPatch={onPatch} />}
    </MemoryRouter></QueryClientProvider>);
}

describe('属性多选草稿', () => {
    it('协作业务线未改动时切换字段不提交', async () => {
        const onPatch = vi.fn();
        mount(false, onPatch);
        fireEvent.click(screen.getByRole('button', { name: /协作业务线/ }));
        await act(async () => notifyRequirementDetailEditStart());
        expect(onPatch).not.toHaveBeenCalled();
    });
    it.each(['关联需求', '协作业务线'])('切换字段时提交%s草稿', async (field) => {
        const onPatch = vi.fn();
        mount(false, onPatch);
        fireEvent.click(screen.getByRole('button', { name: field === '关联需求' ? '添加关联需求' : /协作业务线/ }));
        fireEvent.click(screen.getByRole('button', { name: '选择候选项' }));
        act(() => notifyRequirementDetailEditStart());
        await waitFor(() => expect(onPatch).toHaveBeenCalledExactlyOnceWith(field === '关联需求' ? { relatedRequirementIds: ['chosen-id'] } : { businessIds: ['chosen-id'] }));
    });

    it('切换字段时保存关注人草稿', async () => {
        api.addMembers.mockClear();
        mount(true);
        fireEvent.click(screen.getByRole('button', { name: '添加关注人' }));
        fireEvent.click(screen.getByRole('button', { name: '选择候选项' }));
        act(() => notifyRequirementDetailEditStart());
        await waitFor(() => expect(api.addMembers).toHaveBeenCalledOnce());
        expect(api.addMembers).toHaveBeenCalledWith('test', expect.objectContaining({ memberType: 'WATCHER' }));
    });
});


it.each(['关联需求', '协作业务线', '关注人'])('%s在请求未完成时立即收起，失败不重新打开且可重试', async field => {
    let reject!: (reason: Error) => void;
    const pending = new Promise<void>((_, fail) => { reject = fail; });
    const save = field === '关注人' ? api.addMembers : vi.fn();
    save.mockReset(); save.mockImplementationOnce(() => pending).mockResolvedValue(undefined);
    mount(field === '关注人', save);
    const trigger = field === '关联需求' ? '添加关联需求' : field === '关注人' ? '添加关注人' : '编辑协作业务线';
    fireEvent.click(screen.getByRole('button', { name: trigger }));
    fireEvent.click(screen.getByRole('button', { name: '选择候选项' }));
    act(() => notifyRequirementDetailEditStart());
    expect(screen.queryByRole('button', { name: '选择候选项' })).toBeNull();
    expect(screen.queryByText('保存中…')).toBeNull();
    expect(save).toHaveBeenCalledTimes(1);
    act(() => notifyRequirementDetailEditStart());
    expect(save).toHaveBeenCalledTimes(1);
    await act(async () => { reject(new Error('offline')); await pending.catch(() => {}); });
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '选择候选项' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '重试保存' }));
    await waitFor(() => expect(save).toHaveBeenCalledTimes(2));
    expect(save.mock.calls[1]).toEqual(save.mock.calls[0]);
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
});

it('关联需求全文已显示时不弹明细，截断后支持焦点预览，扩大后关闭', async () => {
    let width = 240;
    const observers: Array<() => void> = [];
    vi.stubGlobal('ResizeObserver', class { constructor(callback: ResizeObserverCallback) { observers.push(() => callback([], this as unknown as ResizeObserver)); } observe() {} unobserve() {} disconnect() {} });
    const clientWidth = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(() => width);
    const clientHeight = vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(20);
    const scrollWidth = vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockReturnValue(140);
    const nativeStyle = window.getComputedStyle;
    const style = vi.spyOn(window, 'getComputedStyle').mockImplementation(element => { const result = nativeStyle(element); result.overflowX = 'hidden'; result.overflowY = 'hidden'; return result; });
    try {
        render(<QueryClientProvider client={new QueryClient()}><MemoryRouter>
            <RelatedRequirementsSidebarField selectedRequirements={[{ id: 'related', title: '关联需求名称', requirementNo: 'REQ-123' }]} />
        </MemoryRouter></QueryClientProvider>);
        fireEvent.focus(screen.getByRole('button', { name: '编辑关联需求' }));
        expect(screen.queryByRole('list', { name: '全部关联需求' })).toBeNull();
        expect(document.querySelector('[title]')).toBeNull();
        act(() => { width = 70; observers.forEach(callback => callback()); });
        fireEvent.blur(screen.getByRole('button', { name: '编辑关联需求' }));
        fireEvent.focus(screen.getByRole('button', { name: '编辑关联需求' }));
        expect(await screen.findByRole('list', { name: '全部关联需求' })).toBeTruthy();
        act(() => { width = 240; observers.forEach(callback => callback()); });
        await waitFor(() => expect(screen.queryByRole('list', { name: '全部关联需求' })).toBeNull());
    } finally {
        clientWidth.mockRestore(); clientHeight.mockRestore(); scrollWidth.mockRestore(); style.mockRestore(); vi.unstubAllGlobals();
    }
});
