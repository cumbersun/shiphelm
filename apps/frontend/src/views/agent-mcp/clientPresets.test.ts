import { describe, expect, it } from 'vitest';
import type { AgentMcpConnection } from '@/api/agentMcpCatalogApi';
import {
    buildClientConfig,
    buildClientFields,
    DEFAULT_MCP_BACKEND_URL,
    findClientPreset,
    MCP_CLIENT_PRESETS,
    MCP_SERVER_COMMAND,
    MCP_SERVER_NAME,
    resolveClientBackendUrl,
    SECRET_PLACEHOLDER,
} from './clientPresets';

const connection: AgentMcpConnection = {
    endpoint: 'https://shiphelm.example.com/agent-mcp/mcp',
    cursor_endpoint: 'https://shiphelm.example.com/agent-mcp/cursor/mcp',
    transport: 'streamable-http',
    server_name: 'shiphelm',
};

describe('ShipHelm MCP client presets', () => {
    it('covers the supported clients with unique ids', () => {
        const ids = MCP_CLIENT_PRESETS.map((preset) => preset.id);
        expect(ids).toEqual(['cursor', 'claude-code', 'codex', 'vscode', 'gemini-cli', 'other']);
        expect(new Set(ids).size).toBe(ids.length);
    });

    it('builds shiphelm-mcp-server stdio configs with SHIPHELM_MCP_TOKEN and BACKEND_URL', () => {
        for (const preset of MCP_CLIENT_PRESETS) {
            const text = preset.fields
                ? buildClientFields(preset, connection).map((field) => `${field.label}:${field.value}`).join('\n')
                : buildClientConfig(preset, connection);
            expect(text, preset.id).toContain(MCP_SERVER_COMMAND);
            expect(text, preset.id).toContain('SHIPHELM_MCP_TOKEN');
            expect(text, preset.id).toContain(SECRET_PLACEHOLDER);
            expect(text, preset.id).toContain('BACKEND_URL');
            expect(text, preset.id).toContain('https://shiphelm.example.com');
            expect(text.toLowerCase(), preset.id).not.toContain('codrive');
            expect(preset.steps.length, preset.id).toBeLessThanOrEqual(3);
        }
    });

    it('names every server shiphelm and emits valid JSON where expected', () => {
        for (const preset of MCP_CLIENT_PRESETS) {
            const config = buildClientConfig(preset, connection);
            if (!config || preset.id === 'codex') continue;
            expect(() => JSON.parse(config), preset.id).not.toThrow();
            const parsed = JSON.parse(config) as Record<string, Record<string, unknown>>;
            const root = parsed.mcpServers ?? parsed.servers;
            expect(Object.keys(root), preset.id).toEqual([MCP_SERVER_NAME]);
        }
    });

    it('emits valid Codex TOML config for shiphelm-mcp-server', () => {
        const config = buildClientConfig(findClientPreset('codex'), connection, 'shmcp_test_token');
        expect(config).toContain('[mcp_servers.shiphelm]');
        expect(config).toContain('command = "shiphelm-mcp-server"');
        expect(config).toContain('[mcp_servers.shiphelm.env]');
        expect(config).toContain('SHIPHELM_MCP_TOKEN = "shmcp_test_token"');
        expect(config).toContain('BACKEND_URL = "https://shiphelm.example.com"');
    });

    it('never emits a shell command that would leak the token into shell history', () => {
        for (const preset of MCP_CLIENT_PRESETS) {
            const config = buildClientConfig(preset, connection, 'shmcp_real_secret');
            expect(config, preset.id).not.toMatch(/^\s*(claude|codex|cursor|npx|curl|export)\s/m);
        }
    });

    it('falls back to DEFAULT_MCP_BACKEND_URL when connection is missing', () => {
        expect(resolveClientBackendUrl(null)).toBe(DEFAULT_MCP_BACKEND_URL);
        for (const preset of MCP_CLIENT_PRESETS) {
            const text = preset.fields
                ? buildClientFields(preset, null).map((f) => f.value).join('\n')
                : buildClientConfig(preset, null);
            expect(text, preset.id).toContain(DEFAULT_MCP_BACKEND_URL);
        }
        expect(findClientPreset('unknown-client').id).toBe('cursor');
    });
});
