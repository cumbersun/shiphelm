import { afterEach, describe, expect, it, vi } from 'vitest';
import { renderHook } from '@testing-library/react';
import { useCodriveAgentVisibility } from './useCodriveAgentVisibility';

let username = '';
vi.mock('@/store/useCurrentUserStore', () => ({
    useCurrentUserStore: (selector: (state: { user: { username: string } | null }) => unknown) =>
        selector({ user: username ? { username } : null }),
}));

afterEach(() => {
    username = '';
    vi.unstubAllEnvs();
});

describe('Abee 入口可见性', () => {
    it('已登录用户无需白名单请求即可看到入口', () => {
        username = 'abee-user';
        vi.stubEnv('VITE_CODRIVE_AGENT_ENABLED', 'true');
        const fetchSpy = vi.spyOn(globalThis, 'fetch');
        try {
            expect(renderHook(() => useCodriveAgentVisibility()).result.current).toBe(true);
            expect(fetchSpy).not.toHaveBeenCalled();
        } finally {
            fetchSpy.mockRestore();
        }
    });

    it('未登录或全局关闭时不显示入口', () => {
        vi.stubEnv('VITE_CODRIVE_AGENT_ENABLED', 'true');
        expect(renderHook(() => useCodriveAgentVisibility()).result.current).toBe(false);
        username = 'abee-user';
        vi.stubEnv('VITE_CODRIVE_AGENT_ENABLED', 'false');
        expect(renderHook(() => useCodriveAgentVisibility()).result.current).toBe(false);
    });
});
