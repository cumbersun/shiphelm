import { render, screen, waitFor, cleanup } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { afterEach, expect, it, vi } from 'vitest';
import { RequirementCreateEntry } from './RequirementCreateEntry';
const mocks = vi.hoisted(() => ({ get: vi.fn(), form: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: { get: mocks.get } }));
vi.mock('./CreateRequirementPage', () => ({ CreateRequirementPage: (props: any) => {
    mocks.form(props); return <div>新建需求表单：{props.initialValues?.title ?? '普通创建'}</div>;
} }));
vi.mock('@gate/gate-ui', () => ({ Alert: ({ title, children }: any) => <div role="alert">{title}{children}</div>, Button: ({ children, ...p }: any) => <button {...p}>{children}</button> }));
vi.mock('@/ui/ConcentricRing', () => ({ ConcentricRing: () => <span>加载中</span> }));
afterEach(() => { cleanup(); vi.clearAllMocks(); });
function open(path: string) {
    return render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <MemoryRouter initialEntries={[path]}><Routes>
            <Route path="/requirements/create" element={<RequirementCreateEntry />} />
            <Route path="/requirements/:id" element={<div>已有需求</div>} />
        </Routes></MemoryRouter>
    </QueryClientProvider>);
}
it('keeps ordinary creation without loading monitor data', () => {
    open('/requirements/create'); expect(screen.getByText(/普通创建/)).toBeTruthy(); expect(mocks.get).not.toHaveBeenCalled();
});
it('loads authorized prefill and passes source through the existing form', async () => {
    mocks.get.mockResolvedValue({ data: { title: '滑点设置候选', description: '<p>待确认</p>', spaceId: 'space-1', leadBusinessId: 'business-1' } });
    open('/requirements/create?competitorDeliveryId=delivery-1&competitorItemId=item-1');
    await screen.findByText(/滑点设置候选/);
    expect(mocks.get).toHaveBeenCalledWith('/api/competitor-monitor/prefill/delivery-1/item-1', { skipErrorToast: true });
    expect(mocks.form.mock.lastCall?.[0]).toMatchObject({ spaceId: 'space-1', competitorMonitorSource: { deliveryId: 'delivery-1', itemId: 'item-1' }, initialValues: { description: '<p>待确认</p>' } });
});
it('fails closed for unauthorized and incomplete sources', async () => {
    mocks.get.mockRejectedValue(new Error('forbidden'));
    open('/requirements/create?competitorDeliveryId=delivery-1&competitorItemId=item-1');
    await screen.findByRole('alert'); expect(mocks.form).not.toHaveBeenCalled();
});
it('opens existing requirement instead of another form', async () => {
    mocks.get.mockResolvedValue({ data: { spaceId: 'space-1', existingRequirementId: 'requirement-1' } });
    open('/requirements/create?competitorDeliveryId=delivery-1&competitorItemId=item-1');
    await waitFor(() => expect(screen.getByText('已有需求')).toBeTruthy()); expect(mocks.form).not.toHaveBeenCalled();
});
