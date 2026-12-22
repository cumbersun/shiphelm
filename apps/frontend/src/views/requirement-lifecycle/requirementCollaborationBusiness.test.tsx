import type { InputHTMLAttributes, ReactNode } from 'react';
import { ThemeProvider } from '@gate/gate-ui';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';
import { RequirementDetailSidebarV5 } from './RequirementDetailSidebarV5';
import { notifyRequirementDetailEditStart } from './requirementDetailEditSession';
import type { Requirement } from '@/types/requirementWorkflow';

const notify = vi.hoisted(() => vi.fn());
const businessSearch = vi.hoisted(() => vi.fn());
vi.mock('@/api/queryPlatformApi', () => ({ searchQueryPlatform: businessSearch }));
vi.mock('@gate/gate-ui', async (importOriginal) => {
    const actual = await importOriginal<typeof import('@gate/gate-ui')>();
    return {
        ...actual,
        Input: ({ value, onChange, placeholder }: InputHTMLAttributes<HTMLInputElement>) => <input value={value} onChange={onChange} placeholder={placeholder} />,
        Avatar: () => <span />,
        Tooltip: ({ children }: { children: ReactNode }) => children,
        Checkbox: ({ checked }: { checked?: boolean }) => <input type="checkbox" checked={checked} readOnly />,
        showNotification: notify,
    };
});
vi.mock('@gate/popover', async (importOriginal) => {
    const actual = await importOriginal<typeof import('@gate/popover')>();
    const { MockPopover } = await import('@/ui/test/gateUiMocks');
    return { ...actual, Popover: MockPopover };
});
vi.mock('@/api/requirementApi', () => ({
    useProjectsQuery: () => ({ data: { list: [] } }),
    useUsersQuery: () => ({ data: { list: [] } }),
    useSearchRequirementsForRelatedQuery: () => ({ data: [] }),
    useRequirementTypeSwitchPreview: () => ({ data: undefined, isLoading: false, isFetching: false, isError: false }),
}));
vi.mock('@/api/tagApi', () => ({ useRequirementInteractionPolicyQuery: () => ({ data: {}, refetch: vi.fn() }) }));
vi.mock('@/api/activityApi', () => ({ scheduleActivityTimelineRefresh: vi.fn() }));
vi.mock('@/api/iterationApi', () => ({ useIterationsQuery: () => ({ data: { list: [] } }), formatIterationOptionLabel: () => '' }));
vi.mock('@/components/work-item-tags/WorkItemTagField', () => ({ WorkItemTagField: () => null }));

beforeAll(() => {
    vi.stubGlobal('matchMedia', (media: string) => ({
        matches: false, media, onchange: null,
        addListener: vi.fn(), removeListener: vi.fn(),
        addEventListener: vi.fn(), removeEventListener: vi.fn(), dispatchEvent: vi.fn(),
    }));
});
afterAll(() => vi.unstubAllGlobals());

const options = [{
    value: 'space', label: '产品空间', nonSelectable: true,
    children: [{
        value: 'business', label: '交易业务', nonSelectable: true,
        children: [
            { value: 'spot', label: '现货' }, { value: 'contract', label: '合约' },
            { value: 'lead', label: '主导业务' }, { value: 'origin', label: '行情' },
        ],
    }],
}];

function mount(overrides: Partial<Requirement> = {}) {
    const onPatch = vi.fn();
    const requirement = {
        id: 'test', priority: 'P2', status: 'in_progress', cards: {}, participants: {}, members: [], relatedRequirements: [],
        leadBusinessId: 'lead', businessId: 'origin', businessIds: [], ...overrides,
    } as unknown as Requirement;
    const view = render(<ThemeProvider><QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><MemoryRouter>
        <RequirementDetailSidebarV5 requirement={requirement} businessOptions={options} onPatch={onPatch} />
    </MemoryRouter></QueryClientProvider></ThemeProvider>);
    return { ...view, onPatch };
}

function openMenu() {
    fireEvent.click(screen.getByRole('button', { name: '编辑协作业务线' }));
    fireEvent.click(screen.getByRole('button', { name: '产品空间' }));
    fireEvent.click(screen.getByRole('button', { name: '交易业务' }));
}

describe('需求协作业务线下拉', () => {
    it.each(['escape', 'outside', 'switch'])('%s关闭提交多选草稿', async (action) => {
        const { onPatch } = mount();
        openMenu();
        fireEvent.click(screen.getByRole('button', { name: '现货' }));
        if (action === 'escape') fireEvent.keyDown(screen.getByPlaceholderText('搜索业务线'), { key: 'Escape' });
        else if (action === 'outside') fireEvent.pointerDown(document.body);
        else act(() => notifyRequirementDetailEditStart());
        await waitFor(() => expect(screen.queryByPlaceholderText('搜索业务线')).toBeNull());
        expect(onPatch).toHaveBeenCalledExactlyOnceWith({ businessIds: ['spot'] });
    });

    it('与项目使用相同的紧凑菜单，选中后显示勾选标记，并支持三级展开', () => {
        const { container, onPatch } = mount();
        openMenu();
        expect(screen.queryByRole('group', { name: '查看业务线选项' })).toBeNull();
        const spot = screen.getByRole('button', { name: '现货' });
        expect(spot.style.height).toBe('32px');
        expect(spot.hasAttribute('data-cascader-option')).toBe(true);
        const panel = container.querySelector<HTMLElement>('[data-cascader-panel]');
        expect(panel?.className).toContain('[&_[data-cascader-option]]:!text-[13px]');
        expect(panel?.className).toContain('[&_[data-cascader-option]]:!font-normal');
        expect(panel?.className).toContain('[&_[data-cascader-option]]:!rounded-[6px]');
        expect(screen.queryByRole('checkbox')).toBeNull();
        expect(spot.querySelector<HTMLElement>('[style*="visibility"]')?.style.visibility).toBe('hidden');
        fireEvent.click(spot);
        expect(spot.querySelector<HTMLElement>('[style*="visibility"]')?.style.visibility).toBe('visible');
        expect(container.querySelector<HTMLElement>('[data-cascader-panel]')?.style.maxWidth).toBe('calc(100vw - 32px)');
        expect(onPatch).not.toHaveBeenCalled();
    });

    it('连续多选和搜索不提交，关闭保存最终草稿', async () => {
        const { onPatch } = mount();
        openMenu();
        fireEvent.click(screen.getByRole('button', { name: '现货' }));
        fireEvent.click(screen.getByRole('button', { name: '合约' }));
        fireEvent.click(screen.getByRole('button', { name: '现货' }));
        fireEvent.change(screen.getByPlaceholderText('搜索业务线'), { target: { value: '合约' } });
        expect(screen.queryByRole('button', { name: '现货' })).toBeNull();
        expect(screen.getByRole('button', { name: '合约，产品空间 / 交易业务' }).getAttribute('data-selected')).toBe('true');
        expect(onPatch).not.toHaveBeenCalled();
        fireEvent.keyDown(screen.getByPlaceholderText('搜索业务线'), { key: 'Escape' });
        await waitFor(() => expect(onPatch).toHaveBeenCalledExactlyOnceWith({ businessIds: ['contract'] }));
    });

    it('主导业务线不可选择，取消最后一项后关闭保存空数组', async () => {
        const { onPatch } = mount({ businessIds: ['spot'] });
        notify.mockClear();
        openMenu();
        fireEvent.click(screen.getByRole('button', { name: '主导业务' }));
        expect(notify).toHaveBeenLastCalledWith({ type: 'error', message: '协作业务线不能与主导业务线相同' });
        fireEvent.click(screen.getByRole('button', { name: '现货' }));
        fireEvent.keyDown(screen.getByPlaceholderText('搜索业务线'), { key: 'Escape' });
        await waitFor(() => expect(onPatch).toHaveBeenCalledExactlyOnceWith({ businessIds: [] }));
    });

    it.each([
        ['origin', '行情'],
        ['spot', '现货'],
        ['contract', '合约'],
    ])('发起业务线 %s 可同时作为协作，重新打开仍显示且可以清空', async (initiatorId, initiatorLabel) => {
        const view = mount({ businessId: initiatorId });
        notify.mockClear();
        openMenu();
        fireEvent.click(screen.getByRole('button', { name: initiatorLabel }));
        expect(screen.getByRole('button', { name: initiatorLabel }).getAttribute('data-selected')).toBe('true');
        expect(notify).not.toHaveBeenCalled();
        fireEvent.keyDown(screen.getByPlaceholderText('搜索业务线'), { key: 'Escape' });
        await waitFor(() => expect(view.onPatch).toHaveBeenCalledExactlyOnceWith({ businessIds: [initiatorId] }));
        view.unmount();

        const reopened = mount({ businessId: initiatorId, businessIds: [initiatorId] });
        expect(screen.getByRole('button', { name: '编辑协作业务线' }).parentElement?.textContent).toContain(initiatorLabel);
        openMenu();
        expect(screen.getByRole('button', { name: initiatorLabel }).getAttribute('data-selected')).toBe('true');
        fireEvent.click(screen.getByRole('button', { name: initiatorLabel }));
        fireEvent.keyDown(screen.getByPlaceholderText('搜索业务线'), { key: 'Escape' });
        await waitFor(() => expect(reopened.onPatch).toHaveBeenCalledExactlyOnceWith({ businessIds: [] }));
    });

    it('发起和主导是同一业务线时仍不能加入协作', () => {
        mount({ leadBusinessId: 'origin' });
        notify.mockClear();
        openMenu();
        fireEvent.click(screen.getByRole('button', { name: '行情' }));
        expect(notify).toHaveBeenLastCalledWith({ type: 'error', message: '协作业务线不能与主导业务线相同' });
        expect(screen.getByRole('button', { name: '行情' }).getAttribute('data-selected')).not.toBe('true');
    });

    it('没有修改时按 Esc 关闭不提交，终止需求不能打开下拉', async () => {
        const view = mount();
        openMenu();
        fireEvent.keyDown(document, { key: 'Escape' });
        await waitFor(() => expect(screen.queryByPlaceholderText('搜索业务线')).toBeNull());
        expect(view.onPatch).not.toHaveBeenCalled();
        view.unmount();
        mount({ status: 'terminated' });
        const trigger = screen.getByRole('button', { name: '编辑协作业务线' });
        expect((trigger as HTMLButtonElement).disabled).toBe(true);
        fireEvent.click(trigger);
        expect(screen.queryByPlaceholderText('搜索业务线')).toBeNull();
    });
});


describe('业务线展示名称查询', () => {
    const displayLabels = () => [...screen.getByRole('list', { name: '全部协作业务线' }).querySelectorAll('[role="listitem"]')].map(tag => tag.textContent);

    it('uses equals with a scalar ID, resolves dictionary names and moves unavailable entries last without saving', async () => {
        businessSearch.mockReset();
        let resolve!: (data: unknown) => void;
        businessSearch.mockImplementation(() => new Promise(done => { resolve = done; }));
        const ids = ['missing', 'spot', 'external', 'contract'];
        const { onPatch } = mount({ spaceId: 'space', businessIds: ids });
        fireEvent.click(screen.getByRole('button', { name: '查看全部协作业务线，共 4 项' }));
        await waitFor(() => expect(businessSearch).toHaveBeenCalledExactlyOnceWith({
            entity: 'requirement', spaceId: 'space', filter: { field: 'id', operator: 'equals', value: 'test' }, page: 1, pageSize: 1,
        }, { skipErrorToast: true }));
        expect(displayLabels()).toEqual(['名称加载中…', '现货', '名称加载中…', '合约']);
        await act(async () => resolve({ items: [], dicts: { collaborator_business: { external: '外部业务' } } }));
        await waitFor(() => expect(displayLabels()).toEqual(['现货', '外部业务', '合约', '业务线不可用']));
        expect(ids).toEqual(['missing', 'spot', 'external', 'contract']);
        expect(onPatch).not.toHaveBeenCalled();
    });

    it('distinguishes failed name loading from unavailable values and recovers with retry', async () => {
        businessSearch.mockReset();
        businessSearch.mockRejectedValue(new Error('查询失败'));
        const { onPatch } = mount({ spaceId: 'space', businessIds: ['external', 'spot'] });
        fireEvent.click(screen.getByRole('button', { name: '查看全部协作业务线，共 2 项' }));
        await screen.findByRole('alert', {}, { timeout: 4000 });
        expect(displayLabels()).toEqual(['名称加载失败', '现货']);
        expect(screen.getByRole('alert').textContent).toBe('业务线名称加载失败');
        let resolve!: (data: unknown) => void;
        businessSearch.mockImplementation(() => new Promise(done => { resolve = done; }));
        fireEvent.click(screen.getByRole('button', { name: '重试加载业务线名称' }));
        if (!screen.queryByRole('list', { name: '全部协作业务线' })) fireEvent.click(screen.getByRole('button', { name: '查看全部协作业务线，共 2 项' }));
        await waitFor(() => expect(displayLabels()).toEqual(['名称加载中…', '现货']));
        expect(screen.queryByRole('alert')).toBeNull();
        await act(async () => resolve({ items: [], dicts: { collaborator_business: { external: '名称恢复' } } }));
        await waitFor(() => expect(displayLabels()).toEqual(['名称恢复', '现货']));
        expect(screen.queryByRole('button', { name: '重试加载业务线名称' })).toBeNull();
        expect(onPatch).not.toHaveBeenCalled();
    });
});

it('协作业务线浮层按 ID 删除，保留其余正常及不可用业务线', async () => {
    const width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(1);
    const rect = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ width: 40 } as DOMRect);
    const { onPatch } = mount({ businessIds: ['missing', 'spot', 'contract'] });
    fireEvent.click(screen.getByRole('button', { name: '查看全部协作业务线，共 3 项' }));
    fireEvent.click(screen.getByRole('button', { name: '移除协作业务线：合约' }));
    await waitFor(() => expect(onPatch).toHaveBeenCalledExactlyOnceWith({ businessIds: ['missing', 'spot'] }));
    expect(screen.queryByPlaceholderText('搜索业务线')).toBeNull();
    width.mockRestore(); rect.mockRestore();
});
