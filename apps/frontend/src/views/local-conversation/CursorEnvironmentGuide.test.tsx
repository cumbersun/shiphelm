import { afterEach, expect, test } from 'vitest';
import { cleanup, render, screen } from '@testing-library/react';
import { CursorEnvironmentGuide } from './CursorEnvironmentGuide';
import { cursorReadinessMessage, environmentReadiness } from './readiness';
import type { Capability, GatewayStatus } from './api';
afterEach(cleanup);
const cap = (code: string) => ({ provider: 'cursor', installed: true, available: false, probe_error_code: code, models: [] } as unknown as Capability);
test.each(['login_required', 'acp_unsupported', 'network_error', 'probe_timeout'])('installed CLI is sendable regardless of old diagnostic %s', (code) => {
    const gateway = { gateway_id: 'g', online: true, supports_conversation_ws_v1: true, provider_capabilities: [cap(code)] } as GatewayStatus;
    expect(environmentReadiness(gateway, true, false, true, false, 'cursor').ready).toBe(true);
    gateway.provider_capabilities[0].installed = false;
    gateway.provider_capabilities[0].available = true;
    expect(environmentReadiness(gateway, true, false, true, false, 'cursor')).toMatchObject({ ready: false, action: '检查安装' });
});
test.each(['codex', 'cursor', 'claude'])('selected %s uses native installation and login results', provider => {
    const gateway = { gateway_id: 'g', online: true, supports_conversation_ws_v1: true, provider_capabilities: [{ ...cap(''), provider }] } as GatewayStatus;
    const check = (installed: boolean, state: string) => environmentReadiness(gateway, true, false, true, false, provider, { provider, installed, authentication: { state, checked_at: '' } });
    expect(check(false, 'not_installed')).toMatchObject({ ready: false, toolWarning: '未安装' });
    expect(check(true, 'login_required')).toMatchObject({ ready: false, toolWarning: '未登录' });
    expect(check(true, 'expired')).toMatchObject({ ready: false, toolWarning: '登录已过期' });
    expect(check(true, 'authenticated').ready).toBe(true);
    expect(check(true, 'unknown').ready).toBe(true);
});
test('unknown diagnosis never exposes raw errors and guide explains permissions without rebinding', () => {
    expect(cursorReadinessMessage(cap('secret-token'))).not.toContain('secret-token');
    render(<CursorEnvironmentGuide capability={cap('probe_timeout')} />);
    expect(screen.getByText('cursor-agent login')).toBeTruthy();
    expect(screen.getByText(/文件与文件夹/)).toBeTruthy();
    expect(screen.getByText(/无需重新绑定账号/)).toBeTruthy();
    expect(screen.getByText(/可选模式以本机检测结果为准/)).toBeTruthy();
});
