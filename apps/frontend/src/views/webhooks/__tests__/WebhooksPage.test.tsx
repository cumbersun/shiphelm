import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render as rtlRender, screen } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import type { ReactNode } from 'react';
import { WebhooksPage } from '../WebhooksPage';
import { WebhookDeliveryDrawer } from '../WebhookDeliveryDrawer';
import type { UserWebhookItem, UserWebhookListResponse, UserWebhookCatalogResponse, UserWebhookDelivery } from '@/api/userWebhookApi';

const render = (ui: ReactNode) => rtlRender(<ThemeProvider>{ui}</ThemeProvider>);

interface QueryState<T> {
    data?: T;
    isPending: boolean;
    isPaused: boolean;
    isError: boolean;
    isFetching?: boolean;
    error?: Error;
    refetch: () => unknown;
}

const state = vi.hoisted(() => ({
    list: {} as QueryState<UserWebhookListResponse>,
    catalog: {} as QueryState<UserWebhookCatalogResponse>,
    deliveries: {} as QueryState<UserWebhookDelivery[]>,
    refetch: vi.fn(), mutateAsync: vi.fn(),
}));
vi.mock('@/api/userWebhookApi', async (original) => ({
    ...await original<typeof import('@/api/userWebhookApi')>(),
    useUserWebhooksQuery: () => state.list,
    useUserWebhookCatalogQuery: () => state.catalog,
    useUserWebhookDeliveriesQuery: () => state.deliveries,
    useDeleteUserWebhookMutation: () => ({ mutateAsync: state.mutateAsync }),
    usePatchUserWebhookMutation: () => ({ mutateAsync: state.mutateAsync }),
    useResumeUserWebhookMutation: () => ({ mutateAsync: state.mutateAsync }),
    useTestUserWebhookMutation: () => ({ mutateAsync: state.mutateAsync }),
    useCreateUserWebhookMutation: () => ({ mutateAsync: state.mutateAsync }),
    useReplayUserWebhookDeliveryMutation: () => ({ mutateAsync: state.mutateAsync }),
}));
vi.mock('@gate/gate-ui', async () => {
    const actual = await vi.importActual<typeof import('@gate/gate-ui')>('@gate/gate-ui');
    return { ...actual, showNotification: vi.fn() };
});
// Gate's portal is an external boundary; retain the actual content and callbacks.
vi.mock('@gate/popover', async () => await vi.importActual('@gate/popover'));
vi.mock('@/ui', async (original) => ({
    ...await original<typeof import('@/ui')>(),
    RightDrawer: ({ open, children }: { open: boolean; children: ReactNode }) => open ? <div role="dialog">{children}</div> : null,
}));
const item: UserWebhookItem = {
    id: 'sample', name: '示例订阅', url: 'https://example.com/hook', events: [], eventLabels: [],
    eventTotal: 3, enabled: true, pausedBySystem: false, format: 'raw', createdAt: '', updatedAt: '',
};
const ready = <T,>(data: T) => ({ data, isPending: false, isPaused: false, isError: false, refetch: state.refetch });
beforeEach(() => {
    vi.clearAllMocks();
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: vi.fn(() => ({ matches: false, addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn() })) });
    vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
    state.list = ready({ items: [], used: 0, limit: 3 });
    state.catalog = ready({ events: [] });
    state.deliveries = ready([]);
});

describe('Webhook page feedback and navigation', () => {
    it('shows a retry action instead of an empty list when loading fails', () => {
        state.list = { ...ready(undefined), isError: true, error: new Error('network') };
        render(<WebhooksPage />);
        expect(screen.getByText('Webhook 加载失败')).toBeTruthy();
        expect(screen.queryByText('还没有 Webhook')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '重新加载' }));
        expect(state.refetch).toHaveBeenCalledTimes(1);
    });
    it('shows offline feedback instead of an endless skeleton', () => {
        state.list = { ...ready(undefined), isPaused: true, isPending: true };
        render(<WebhooksPage />);
        expect(screen.getByText('Webhook 加载失败')).toBeTruthy();
        expect(screen.queryByText('还没有 Webhook')).toBeNull();
    });
    it('keeps unavailable service separate from an empty result and disables creation', () => {
        state.list = { ...ready(undefined), isError: true, error: new Error('FEATURE_DISABLED') };
        render(<WebhooksPage />);
        expect(screen.getByText('尚未开启')).toBeTruthy();
        expect(screen.queryByText('还没有 Webhook')).toBeNull();
        expect((screen.getByRole('button', { name: '新建 Webhook' }) as HTMLButtonElement).disabled).toBe(true);
    });
    it('retains existing rows during a background reload', () => {
        state.list = { ...ready({ items: [item], used: 1, limit: 3 }), isFetching: true };
        render(<WebhooksPage />);
        fireEvent.click(screen.getByRole('button', { name: '编辑 示例订阅' }));
        expect((screen.getByDisplayValue(item.url) as HTMLInputElement).value).toBe(item.url);
        expect(state.mutateAsync).not.toHaveBeenCalled();
    });
    it('allows catalog search and retries catalog errors', () => {
        state.catalog = { ...ready(undefined), isError: true };
        render(<WebhooksPage />);
        fireEvent.click(screen.getByRole('tab', { name: '事件' }));
        expect(screen.getByPlaceholderText('搜索事件名称或说明')).toBeTruthy();
        expect(screen.getByText('事件目录加载失败')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '重新加载' }));
        expect(state.refetch).toHaveBeenCalledTimes(1);
    });
    it('provides an explicit delivery drawer close action', () => {
        const onClose = vi.fn();
        render(<WebhookDeliveryDrawer item={item} onClose={onClose} />);
        fireEvent.click(screen.getByRole('button', { name: '关闭投递记录' }));
        expect(onClose).toHaveBeenCalledTimes(1);
    });
    it('does not present failed delivery queries as no deliveries', () => {
        state.deliveries = { ...ready(undefined), isError: true };
        render(<WebhookDeliveryDrawer item={item} onClose={() => {}} />);
        expect(screen.getByText('投递记录加载失败')).toBeTruthy();
        expect(screen.queryByText('暂无投递记录')).toBeNull();
    });
});
