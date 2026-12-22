import {beforeEach, expect, test, vi} from 'vitest';
import {act, fireEvent, render, screen, waitFor} from '@testing-library/react';
import {QueryClient, QueryClientProvider} from '@tanstack/react-query';
import {AcceptanceTestBenchEntry} from './AcceptanceTestBenchEntry';
import {getAcceptanceManagementCapabilities} from '@/api/productAcceptanceReviewApi';
vi.mock('@/api/productAcceptanceReviewApi', () => ({getAcceptanceManagementCapabilities: vi.fn()}));
vi.mock('./AcceptanceTestBench', () => ({AcceptanceTestBench: ({onForbidden}: {onForbidden: () => void}) => <div>需求池、抽选结果、生成任务<button onClick={onForbidden}>模拟后端拒绝</button></div>}));
function mount(enabled = true, userId = 'user') {
    return render(<QueryClientProvider client={new QueryClient({defaultOptions: {queries: {retry: false}}})}><AcceptanceTestBenchEntry userId={userId} enabled={enabled} /></QueryClientProvider>);
}
beforeEach(() => { vi.resetAllMocks(); });
test('能力接口明确允许后，普通用户可以打开测试台', async () => {
    let allow!: (capability: {canManage: boolean; canTest: boolean}) => void;
    vi.mocked(getAcceptanceManagementCapabilities).mockReturnValue(new Promise(resolve => { allow = resolve; }));
    mount();
    expect(screen.queryByRole('button', {name: '验收测试台'})).toBeNull();
    await act(async () => { allow({canManage: false, canTest: true}); });
    fireEvent.click(await screen.findByRole('button', {name: '验收测试台'}));
    expect(await screen.findByText('需求池、抽选结果、生成任务')).toBeTruthy();
});
test.each([{canManage: true, canTest: false}, {canManage: true}])('能力接口关闭或缺省时隐藏入口 %j', async capability => {
    vi.mocked(getAcceptanceManagementCapabilities).mockResolvedValue(capability);
    await act(async () => { mount(); });
    expect(getAcceptanceManagementCapabilities).toHaveBeenCalled();
    expect(screen.queryByRole('button', {name: '验收测试台'})).toBeNull();
});
test('重新进入任务管理时等待当前权限，旧缓存不能显示入口', async () => {
    const client = new QueryClient();
    const key = ['acceptance-management', 'user', 'capabilities'];
    client.setQueryData(key, {canManage: false, canTest: true});
    vi.mocked(getAcceptanceManagementCapabilities).mockResolvedValue({canManage: false});
    render(<QueryClientProvider client={client}><AcceptanceTestBenchEntry userId="user" /></QueryClientProvider>);
    expect(screen.queryByRole('button', {name: '验收测试台'})).toBeNull();
    await waitFor(() => expect(client.getQueryData(key)).toEqual({canManage: false}));
    expect(screen.queryByRole('button', {name: '验收测试台'})).toBeNull();
});
test('能力接口失败时隐藏入口', async () => {
    vi.mocked(getAcceptanceManagementCapabilities).mockRejectedValue(new Error('network'));
    await act(async () => { mount(); });
    expect(getAcceptanceManagementCapabilities).toHaveBeenCalled();
    expect(screen.queryByRole('button', {name: '验收测试台'})).toBeNull();
});
test('演示模式和未登录时隐藏入口且不查询权限', () => {
    const {unmount} = mount(false);
    expect(screen.queryByRole('button')).toBeNull();
    unmount();
    mount(true, '');
    expect(screen.queryByRole('button')).toBeNull();
    expect(getAcceptanceManagementCapabilities).not.toHaveBeenCalled();
});
test('后端拒绝时关闭测试台并重新检查入口权限', async () => {
    vi.mocked(getAcceptanceManagementCapabilities)
        .mockResolvedValueOnce({canManage: false, canTest: true})
        .mockResolvedValueOnce({canManage: false});
    mount();
    fireEvent.click(await screen.findByRole('button', {name: '验收测试台'}));
    fireEvent.click(await screen.findByRole('button', {name: '模拟后端拒绝'}));
    expect(screen.queryByText('需求池、抽选结果、生成任务')).toBeNull();
    await waitFor(() => expect(screen.queryByRole('button', {name: '验收测试台'})).toBeNull());
});
test('切换账号关闭旧测试台内容', async () => {
    vi.mocked(getAcceptanceManagementCapabilities).mockResolvedValue({canManage: false, canTest: true});
    const client = new QueryClient();
    const view = (userId: string) => <QueryClientProvider client={client}><AcceptanceTestBenchEntry userId={userId} /></QueryClientProvider>;
    const {rerender} = render(view('first'));
    fireEvent.click(await screen.findByRole('button', {name: '验收测试台'}));
    expect(await screen.findByText('需求池、抽选结果、生成任务')).toBeTruthy();
    rerender(view('second'));
    expect(screen.queryByText('需求池、抽选结果、生成任务')).toBeNull();
    expect(await screen.findByRole('button', {name: '验收测试台'})).toBeTruthy();
});
