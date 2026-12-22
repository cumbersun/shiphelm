import { afterEach, expect, it, vi } from 'vitest';
const store = vi.hoisted(() => ({ getState: vi.fn(), subscribe: vi.fn((_listener: unknown) => vi.fn()) }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: store }));
import { installWebProAuthSync } from './index';
afterEach(() => { delete window.__codriveWebPro; vi.clearAllMocks(); });
it('未开启监控没有桥接时不订阅用户状态', () => {
    installWebProAuthSync(); expect(store.subscribe).not.toHaveBeenCalled();
});
it('等待认证完成再同步身份，监控失败不影响状态更新', () => {
    const syncUser = vi.fn(); window.__codriveWebPro = { syncUser };
    store.getState.mockReturnValue({ loading: true, user: null });
    installWebProAuthSync(); expect(syncUser).not.toHaveBeenCalled();
    const listener = store.subscribe.mock.calls[0][0] as unknown as (state: unknown) => void;
    listener({ loading: false, user: { userId: 'user-1' } });
    expect(syncUser).toHaveBeenLastCalledWith('user-1');
    listener({ loading: false, user: null }); expect(syncUser).toHaveBeenLastCalledWith(null);
    syncUser.mockImplementation(() => { throw new Error('SDK failed'); });
    expect(() => listener({ loading: false, user: null })).not.toThrow();
});
