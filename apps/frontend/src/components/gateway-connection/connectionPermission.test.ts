import { expect, test } from 'vitest';
import { canCheckGatewayEnvironment, connectionStage } from './connectionState';
import { environmentReadiness } from '@/views/local-conversation/readiness';

test('a denied browser permission takes priority over cached local connection data', () => {
    const snapshot = { entry: 'menu' as const, checked: true, localOnline: true, localStatus: { enabled: true, platforms: [] }, permission: 'denied' as const };
    expect(connectionStage(snapshot)).toBe('browser');
    expect(environmentReadiness(undefined, true, false, false, false, 'codex', undefined, 'denied').action).toBe('检查浏览器权限');
});

test('environment switching requires a reachable local service and browser access', () => {
    expect(canCheckGatewayEnvironment(undefined, false, 'granted')).toBe(false);
    expect(canCheckGatewayEnvironment({ enabled: true }, true, 'denied')).toBe(false);
    expect(canCheckGatewayEnvironment({ enabled: true }, true, 'prompt')).toBe(false);
    expect(canCheckGatewayEnvironment(undefined, true, 'granted')).toBe(true);
    expect(canCheckGatewayEnvironment({ enabled: true }, false, undefined)).toBe(true);
});

test('a successful environment probe confirms a running Gateway across environments', () => {
    expect(canCheckGatewayEnvironment(undefined, false, 'granted', true)).toBe(true);
    expect(canCheckGatewayEnvironment(undefined, false, 'denied', true)).toBe(false);
});
