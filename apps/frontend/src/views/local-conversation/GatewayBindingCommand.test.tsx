import { afterEach, expect, test, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { GatewayBindingCommand } from './GatewayBindingCommand';

const mocks = vi.hoisted(() => ({ post: vi.fn(), copy: vi.fn(), userID: 'user-1' }));
vi.mock('@gate/gate-ui', async (importOriginal) => ({ ...await importOriginal<typeof import('@gate/gate-ui')>(), showNotification: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: { post: mocks.post } }));
vi.mock('@/utils/clipboard', () => ({ copyText: mocks.copy }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (selector: (state: unknown) => unknown) => selector({ user: { userId: mocks.userID } }) }));
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.useRealTimers(); mocks.userID = 'user-1'; });
function mount(bound = false) {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {}, dispatchEvent() { return false; } }));
    return render(<ThemeProvider><GatewayBindingCommand bound={bound} /></ThemeProvider>);
}

test('expiration removes personal command and remount never retains it', async () => {
    vi.useFakeTimers();
    mocks.post.mockResolvedValue({ data: { install_command: 'short-lived-token', binding_required: true, expires_in: 600 } });
    const view = mount();
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: '绑定当前账号' })); });
    expect(screen.getByText('short-lived-token')).toBeTruthy();
    act(() => { vi.advanceTimersByTime(600_000); });
    expect(screen.queryByText('short-lived-token')).toBeNull();
    expect(screen.getByText('绑定凭证已过期，请重新生成。')).toBeTruthy();
    view.unmount(); mount();
    expect(screen.getByRole('button', { name: '绑定当前账号' })).toBeTruthy();
    expect(mocks.post).toHaveBeenCalledTimes(1);
});

test('account switch clears a generated command', async () => {
    mocks.post.mockResolvedValue({ data: { install_command: 'account-one-token', binding_required: true, expires_in: 600 } });
    const view = mount();
    fireEvent.click(screen.getByRole('button', { name: '绑定当前账号' }));
    await screen.findByText('account-one-token');
    mocks.userID = 'user-2';
    view.rerender(<ThemeProvider><GatewayBindingCommand bound={false} /></ThemeProvider>);
    expect(screen.queryByText('account-one-token')).toBeNull();
    expect(mocks.post).toHaveBeenCalledTimes(1);
});

test('explicit binding replacement requires confirmation then asks backend for a fresh token', async () => {
    mocks.post.mockResolvedValue({ data: { install_command: './codriver-gateway service bind --bind-token fresh-token', binding_required: true, expires_in: 600 } });
    mount(true);
    fireEvent.click(screen.getByRole('button', { name: '重新绑定并覆盖' }));
    expect(mocks.post).not.toHaveBeenCalled();
    expect(screen.getByText(/旧设备的凭据将失效/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(mocks.post).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '重新绑定并覆盖' }));
    fireEvent.click(screen.getByRole('button', { name: '确认生成覆盖绑定命令' }));
    await screen.findByText('./codriver-gateway service bind --bind-token fresh-token');
    expect(mocks.post).toHaveBeenCalledWith('/api/execution/local-gateway/install-token', {});
    expect(screen.getByText(/10 分钟有效/)).toBeTruthy();
});

test('binding failure can retry and copy without downloading or installing', async () => {
    mocks.post.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({ data: { install_command: 'codriver-gateway service bind --bind-token fake' } });
    mocks.copy.mockResolvedValue(true);
    mount();
    expect(mocks.post).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '绑定当前账号' }));
    await screen.findByText(/无法生成绑定命令/);
    fireEvent.click(screen.getByRole('button', { name: '绑定当前账号' }));
    await screen.findByText('codriver-gateway service bind --bind-token fake');
    fireEvent.click(screen.getByRole('button', { name: '复制绑定命令' }));
    await waitFor(() => expect(mocks.copy).toHaveBeenCalledWith('codriver-gateway service bind --bind-token fake'));
    expect(mocks.post.mock.calls.every(([url]) => url === '/api/execution/local-gateway/install-token')).toBe(true);
});
