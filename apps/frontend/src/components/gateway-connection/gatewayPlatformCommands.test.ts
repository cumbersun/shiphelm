import { describe, expect, it } from 'vitest';
import {
    bashSingleQuote,
    buildGatewayBindCommand,
    buildGatewayInstallGuide,
    buildGatewayServiceCommand,
    formatGatewayDevicePlatform,
    normalizeGatewayExecutable,
    powershellSingleQuote,
} from './gatewayPlatformCommands';

describe('gatewayPlatformCommands', () => {
    it('quotes values safely for Linux Bash and Windows PowerShell', () => {
        expect(bashSingleQuote("abc'def")).toBe("'abc'\\''def'");
        expect(powershellSingleQuote("abc'def")).toBe("'abc''def'");
    });

    it('normalizes legacy codriver-gateway paths to shiphelm-gateway per platform', () => {
        expect(normalizeGatewayExecutable('~/.local/bin/codriver-gateway status', 'linux'))
            .toBe('shiphelm-gateway status');
        expect(normalizeGatewayExecutable('~/.local/bin/codriver-gateway status', 'windows'))
            .toBe('shiphelm-gateway.exe status');
    });

    it('builds Linux Bash and Windows PowerShell bind commands from structured fields', () => {
        const data = {
            bind_command: "codriver-gateway service bind --backend-url 'https://shiphelm.example.com' --bind-token 'tok_123'",
            backend_url: 'https://shiphelm.example.com/',
            install_token: 'tok_123',
        };
        const linuxCmd = buildGatewayBindCommand(data, 'linux');
        const windowsCmd = buildGatewayBindCommand(data, 'windows');

        expect(linuxCmd).toBe("shiphelm-gateway service bind --backend-url 'https://shiphelm.example.com' --bind-token 'tok_123'");
        expect(windowsCmd).toBe("shiphelm-gateway.exe service bind --backend-url 'https://shiphelm.example.com' --bind-token 'tok_123'");
        expect(linuxCmd).not.toContain('codriver-gateway');
        expect(windowsCmd).not.toContain('codriver-gateway');
    });

    it('falls back to normalizing bind_command when structured fields are absent', () => {
        const data = {
            bind_command: "codriver-gateway service bind --backend-url 'https://shiphelm.example.com' --bind-token 'tok_abc'",
        };
        expect(buildGatewayBindCommand(data, 'linux')).toContain('shiphelm-gateway service bind');
        expect(buildGatewayBindCommand(data, 'windows')).toContain('shiphelm-gateway.exe service bind');
    });

    it('generates service commands with shiphelm-gateway binary names', () => {
        expect(buildGatewayServiceCommand('status', 'linux')).toBe('shiphelm-gateway status');
        expect(buildGatewayServiceCommand('restart', 'windows')).toBe('shiphelm-gateway.exe restart');
    });

    it('generates Linux and Windows install guides without macOS-only or legacy brand assumptions', () => {
        const linuxGuide = buildGatewayInstallGuide('linux');
        const windowsGuide = buildGatewayInstallGuide('windows');
        expect(linuxGuide.installCommand).toContain('shiphelm-gateway');
        expect(linuxGuide.installCommand).not.toContain('codriver');
        expect(windowsGuide.installCommand).toContain('shiphelm-gateway.exe');
        expect(windowsGuide.installCommand).toContain('$env:LOCALAPPDATA');
    });

    it('formats gateway device platform and arch labels cleanly', () => {
        expect(formatGatewayDevicePlatform('linux', 'amd64')).toBe('Linux (amd64)');
        expect(formatGatewayDevicePlatform('windows', 'amd64')).toBe('Windows (amd64)');
        expect(formatGatewayDevicePlatform('darwin', 'arm64')).toBe('macOS (arm64)');
        expect(formatGatewayDevicePlatform('', '')).toBe('未知系统');
    });
});
