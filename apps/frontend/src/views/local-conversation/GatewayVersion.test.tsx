import { expect, test } from 'vitest';
import { getGatewayUpgradeNotice, isGatewayVersionFatal } from '@/api/gatewayApi';

test.each([
    ['0.4.2', true, true],
    ['0.4.3', true, true],
    ['0.4.4', false, true],
    ['0.4.5', false, false],
    ['0.4.6', false, false],
] as const)('Gateway %s uses inclusive fatal threshold and upgrade notice', (version, blocked, notice) => {
    const status = { enabled: true, gateway_version: version, latest_version: '0.4.5', fatal_version: '0.4.3', warn_version: '0.4.4' };
    expect(isGatewayVersionFatal(status)).toBe(blocked);
    expect(!!getGatewayUpgradeNotice(status)).toBe(notice);
    if (!blocked && notice) expect(getGatewayUpgradeNotice(status)).toBe('当前代理版本较低，建议升级');
});
