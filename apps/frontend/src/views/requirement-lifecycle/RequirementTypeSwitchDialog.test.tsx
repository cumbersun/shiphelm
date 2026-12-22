import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { request } from '@/utils/request';
import type { RequirementTypeSwitchPreview } from '@/api/requirementApi';
import type { Requirement } from '@/types/requirementWorkflow';
import type { SsoUser } from '@/store/useCurrentUserStore';
import { RequirementTypeSwitchDialog, canSwitchRequirementType } from './RequirementTypeSwitchDialog';

const mocks = vi.hoisted(() => ({ notify: vi.fn() }));
vi.mock('@gate/gate-ui', async () => {
    const { MockModal } = await import('@/ui/test/gateUiMocks');
    return {
        Modal: MockModal,
        Button: ({ children, onClick, disabled }: { children: React.ReactNode; onClick?: () => void; disabled?: boolean }) => <button onClick={onClick} disabled={disabled}>{children}</button>,
        showNotification: mocks.notify,
    };
});
vi.mock('@/utils/request', () => ({ request: { get: vi.fn(), post: vi.fn() } }));
vi.mock('@/api/activityApi', () => ({ scheduleActivityTimelineRefresh: vi.fn() }));

function previewFixture(overrides: Partial<RequirementTypeSwitchPreview> = {}): RequirementTypeSwitchPreview {
    return {
        currentType: 'PRODUCT', targetType: 'QUICK_OPT', noop: false,
        fromTemplate: { id: 'tpl-r', name: '常规需求', type: 'PRODUCT' },
        toTemplate: { id: 'tpl-q', name: '快速优化', type: 'QUICK_OPT' },
        reopenTargetCurrent: false, sourceVersion: 'sv-1', planVersion: 'pv-1',
        nodes: [],
        tasks: { archived: [], restored: [], created: [] },
        warnings: [],
        ...overrides,
    };
}

const clients: QueryClient[] = [];
beforeEach(() => {
    mocks.notify.mockReset();
    vi.mocked(request.get).mockReset();
    vi.mocked(request.post).mockReset();
});
afterEach(() => { clients.forEach((client) => client.clear()); clients.length = 0; });

function mount(targetType: 'PRODUCT' | 'QUICK_OPT' = 'QUICK_OPT', onOpenChange = vi.fn()) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    clients.push(client);
    render(<QueryClientProvider client={client}><RequirementTypeSwitchDialog requirementId="req-1" targetType={targetType} open onOpenChange={onOpenChange} zIndex={1100} /></QueryClientProvider>);
    return { client, onOpenChange };
}

it('只展示类型切换文案，不展示流程明细，并在确认后提交', async () => {
    vi.mocked(request.get).mockResolvedValue({ data: previewFixture() });
    vi.mocked(request.post).mockResolvedValue({ data: { id: 'req-1' } });
    const { onOpenChange } = mount();

    expect(await screen.findByText('切换需求类型')).toBeTruthy();
    expect(await screen.findByText('切换后需求类型将由「常规需求」变更为「快速优化」，是否确认？')).toBeTruthy();
    // 不渲染明细列表与原因输入框
    expect(screen.queryByText('流程节点变化')).toBeNull();
    expect(screen.queryByLabelText('切换原因')).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false));
    expect(request.post).toHaveBeenCalledTimes(1);
    const [url, body] = vi.mocked(request.post).mock.calls[0] as [string, Record<string, string>];
    expect(url).toBe('/api/requirements/req-1/type-switch');
    expect(body).toMatchObject({ targetType: 'QUICK_OPT', sourceVersion: 'sv-1', planVersion: 'pv-1' });
    expect(body.idempotencyKey).toMatch(/^type-switch:req-1:/);
});

it('取消时不发起请求', async () => {
    vi.mocked(request.get).mockResolvedValue({ data: previewFixture() });
    const { onOpenChange } = mount();
    await screen.findByText('切换需求类型');
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(onOpenChange).toHaveBeenCalledWith(false);
    expect(request.post).not.toHaveBeenCalled();
});

it('切换版本过期(409)时提示重新确认并重新拉取预览', async () => {
    vi.mocked(request.get)
        .mockResolvedValueOnce({ data: previewFixture() })
        .mockResolvedValueOnce({ data: previewFixture({ planVersion: 'pv-2' }) });
    vi.mocked(request.post).mockRejectedValueOnce(Object.assign(new Error('需求已变化'), { status: 409 }));
    const { onOpenChange } = mount();

    await screen.findByText('切换需求类型');
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(request.get).toHaveBeenCalledTimes(2));
    expect(onOpenChange).not.toHaveBeenCalledWith(false);
    expect(mocks.notify).toHaveBeenCalledWith(expect.objectContaining({ type: 'warning' }));
});

it.each([
    ['super admin', { is_super_admin: true }, {}, true],
    ['requirement owner', {}, { owner_user_id: 'u-1' }, true],
    ['PD member', {}, { members: [{ roleKey: 'PD', users: [{ userId: 'u-1' }] }] }, true],
    ['PD watcher', {}, { members: [{ roleKey: 'PD', memberType: 'WATCHER', users: [{ userId: 'u-1' }] }] }, false],
    ['BE member', {}, { members: [{ roleKey: 'BE', users: [{ userId: 'u-1' }] }] }, false],
] as const)('%s switch entry visibility', (_name, user, requirement, allowed) => {
    const current = { userId: 'u-1', is_super_admin: false, ...user } as SsoUser;
    expect(canSwitchRequirementType({ id: 'req-1', ...requirement } as unknown as Requirement, current)).toBe(allowed);
});
