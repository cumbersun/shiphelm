import { describe, expect, it } from 'vitest';
import { getLegacyGatewayPlatform } from '@/api/gatewayApi';

describe('getLegacyGatewayPlatform', () => {
    it('maps mode-specific platforms to the legacy base name', () => {
        expect(getLegacyGatewayPlatform('codex-gui')).toBe('codex');
        expect(getLegacyGatewayPlatform('codex-cli')).toBe('codex');
        expect(getLegacyGatewayPlatform('claude-gui')).toBe('claude');
    });

    it('does not rewrite already compatible platform names', () => {
        expect(getLegacyGatewayPlatform('cursor')).toBeNull();
        expect(getLegacyGatewayPlatform('codex')).toBeNull();
    });
});
