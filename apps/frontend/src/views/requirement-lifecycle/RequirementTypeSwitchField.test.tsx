import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeAll, beforeEach, expect, it, vi } from 'vitest';
import type { Requirement } from '@/types/requirementWorkflow';
import { RequirementTypeSwitchField } from './RequirementTypeSwitchField';

const successPreview = {
    data: {
        currentType: 'PRODUCT' as const, targetType: 'QUICK_OPT' as const, noop: false,
        sourceVersion: 'sv-1', planVersion: 'pv-1',
    },
    isError: false,
    error: undefined as unknown,
};

const mocks = vi.hoisted(() => ({
    preview: vi.fn(),
    invalidate: vi.fn(),
    refetch: vi.fn(),
    mutateAsync: vi.fn(),
    notify: vi.fn(),
    previewResult: {
        data: {
            currentType: 'PRODUCT' as const, targetType: 'QUICK_OPT' as const, noop: false,
            sourceVersion: 'sv-1', planVersion: 'pv-1',
        },
        isError: false,
        isStale: false,
        isFetching: false,
        error: undefined as unknown,
    },
}));

vi.mock('@gate/gate-ui', async (importOriginal) => {
    const actual = await importOriginal<typeof import('@gate/gate-ui')>();
    const { MockModal } = await import('@/ui/test/gateUiMocks');
    return { ...actual, Modal: MockModal, showNotification: mocks.notify };
});
vi.mock('@/store/useCurrentUserStore', () => ({
    useCurrentUserStore: (select: (state: { user: { userId: string; is_super_admin: boolean } }) => unknown) =>
        select({ user: { userId: 'u-1', is_super_admin: false } }),
}));
vi.mock('@/api/requirementApi', () => ({
    useRequirementTypeSwitchPreview: (_id: string, enabled: boolean) => {
        const result = mocks.previewResult;
        return {
            data: enabled && !result.isError ? result.data : undefined,
            error: enabled ? result.error : undefined,
            isLoading: false, isFetching: enabled && result.isFetching, isStale: Boolean(result.isStale), isError: enabled && result.isError,
            refetch: (...args: unknown[]) => mocks.refetch(...args),
        };
    },
    useRequirementTypeSwitchMutation: () => ({
        mutateAsync: mocks.mutateAsync.mockImplementation(async () => {
            mocks.invalidate({ queryKey: ['requirement-type-switch-preview', 'req-1'] });
            return { id: 'req-1' };
        }),
        isPending: false,
    }),
    invalidateRequirementCollectionQueries: vi.fn(),
}));
vi.mock('@/api/activityApi', () => ({ scheduleActivityTimelineRefresh: vi.fn() }));

beforeAll(() => {
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: () => ({
        matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {},
    }) });
    HTMLElement.prototype.scrollIntoView = () => {};
});

const clients: QueryClient[] = [];
beforeEach(() => {
    mocks.preview.mockReset();
    mocks.refetch.mockReset();
    mocks.refetch.mockImplementation(async () => mocks.previewResult);
    mocks.mutateAsync.mockReset();
    mocks.mutateAsync.mockResolvedValue({ id: 'req-1' });
    mocks.notify.mockReset();
    mocks.previewResult = {
        data: successPreview.data,
        isError: false,
        isStale: false,
        isFetching: false,
        error: undefined,
    };
});
afterEach(() => { clients.forEach((client) => client.clear()); clients.length = 0; });

function requirement(overrides: Partial<Requirement> = {}): Requirement {
    return {
        id: 'req-1',
        templateName: '新产品需求',
        status: 'in_progress',
        members: [{ roleKey: 'PD', memberType: 'PARTICIPANT', users: [{ userId: 'u-1' }] }],
        ...overrides,
    } as unknown as Requirement;
}

function mount(overrides: Partial<Requirement> = {}) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    client.invalidateQueries = mocks.invalidate;
    clients.push(client);
    render(
        <ThemeProvider>
            <QueryClientProvider client={client}>
                <RequirementTypeSwitchField requirement={requirement(overrides)} currentUser={{ userId: 'u-1' } as never} editable />
            </QueryClientProvider>
        </ThemeProvider>,
    );
}

it('点击类型字段展开下拉，选择另一类型后先弹确认框，确认后才发起切换', async () => {
    mount();
    // 有权限时即展示后端判定的统一类型名称。
    expect(screen.getByText('常规需求')).toBeTruthy();
    expect(screen.queryByRole('combobox')).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: '切换需求类型' }));
    expect(await screen.findByRole('option', { name: '快速优化' })).toBeTruthy();
    expect(mocks.refetch).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole('option', { name: '快速优化' }));
    expect(await screen.findByText('切换需求类型')).toBeTruthy();
    expect(screen.getByText('切换后需求类型将由「常规需求」变更为「快速优化」，是否确认？')).toBeTruthy();
    // 确认前不发请求
    expect(mocks.mutateAsync).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(mocks.mutateAsync).toHaveBeenCalledTimes(1));
    expect(mocks.mutateAsync).toHaveBeenCalledWith(expect.objectContaining({
        targetType: 'QUICK_OPT', sourceVersion: 'sv-1', planVersion: 'pv-1',
    }));
});

it('下拉刷新未返回时确认按钮进入 loading，拿到最新版本号后才提交', async () => {
    let finish: (value: unknown) => void = () => {};
    const pending = new Promise((resolve) => { finish = resolve; });
    mocks.previewResult = { ...successPreview, isStale: false, isFetching: true, isError: false, error: undefined };
    mocks.refetch.mockImplementation(() => pending);
    mount();
    fireEvent.click(screen.getByRole('button', { name: '切换需求类型' }));
    fireEvent.click(await screen.findByRole('option', { name: '快速优化' }));
    await screen.findByText('切换需求类型');
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(screen.getByRole('button', { name: '确认' }).hasAttribute('data-loading') || (screen.getByRole('button', { name: '确认' }) as HTMLButtonElement).disabled).toBe(true));
    expect(mocks.mutateAsync).not.toHaveBeenCalled();

    finish({
        data: { ...successPreview.data, sourceVersion: 'sv-2', planVersion: 'pv-2' },
        isError: false,
    });
    await waitFor(() => expect(mocks.mutateAsync).toHaveBeenCalledTimes(1));
    expect(mocks.mutateAsync).toHaveBeenCalledWith(expect.objectContaining({
        targetType: 'QUICK_OPT', sourceVersion: 'sv-2', planVersion: 'pv-2',
    }));
});

it('缓存过期后立即展开下拉，后台请求结束前不阻塞', async () => {
    mocks.previewResult = { ...successPreview, isStale: true, isFetching: false };
    mocks.refetch.mockImplementation(() => new Promise(() => {}));
    mount();
    fireEvent.click(screen.getByRole('button', { name: '切换需求类型' }));
    expect(await screen.findByRole('option', { name: '快速优化' })).toBeTruthy();
    expect(mocks.refetch).toHaveBeenCalledTimes(1);
});

it('确认框点取消不发请求', async () => {
    mount();
    fireEvent.click(screen.getByRole('button', { name: '切换需求类型' }));
    fireEvent.click(await screen.findByRole('option', { name: '快速优化' }));
    await screen.findByText('切换需求类型');
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    await waitFor(() => expect(screen.queryByText('切换需求类型')).toBeNull());
    expect(mocks.mutateAsync).not.toHaveBeenCalled();
});

it('当前模板不支持切换时，类型字段获得焦点才在字段上冒泡；可以切换时不提示', async () => {
    const message = '当前需求模板「快速优化需求」不支持切换类型';
    mount();
    fireEvent.focus(screen.getByRole('button', { name: '切换需求类型' }));
    expect(screen.queryByRole('tooltip')).toBeNull();
    expect(mocks.notify).not.toHaveBeenCalled();

    mocks.previewResult = {
        data: undefined as never,
        isError: true,
        isStale: false,
        isFetching: false,
        error: new Error(message),
    };
    mount();
    const field = screen.getAllByRole('button', { name: '切换需求类型' })[1];
    fireEvent.focus(field);
    expect((await screen.findByRole('tooltip')).textContent).toContain(message);
    fireEvent.mouseLeave(field.parentElement!);
    expect(screen.queryByRole('tooltip')).toBeNull();
    expect(mocks.notify).not.toHaveBeenCalled();
});

it('无切换权限时类型字段为纯文本，不可点击', () => {
    mount({ members: [] });
    expect(screen.queryByRole('button', { name: '切换需求类型' })).toBeNull();
    expect(screen.getByText('新产品需求')).toBeTruthy();
});
