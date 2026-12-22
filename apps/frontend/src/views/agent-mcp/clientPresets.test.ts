import { describe, expect, it } from 'vitest';
import type { AgentMcpConnection } from '@/api/agentMcpCatalogApi';
import {
    buildClientConfig,
    buildClientFields,
    findClientPreset,
    MCP_CLIENT_PRESETS,
    MCP_SERVER_NAME,
    resolveClientEndpoint,
    SECRET_PLACEHOLDER,
} from './clientPresets';

const connection: AgentMcpConnection = {
    endpoint: 'http://gate-codriver-pre.fulltrust.link/agent-mcp/mcp',
    cursor_endpoint: 'http://gate-codriver-pre.fulltrust.link/agent-mcp/cursor/mcp',
    transport: 'streamable-http',
    server_name: 'codrive',
};

describe('mcp client presets', () => {
    it('covers the supported clients with unique ids', () => {
        const ids = MCP_CLIENT_PRESETS.map((preset) => preset.id);
        expect(ids).toEqual(['codex', 'claude-code', 'cursor', 'vscode', 'gemini-cli', 'other']);
        expect(new Set(ids).size).toBe(ids.length);
    });

    it('builds a config that carries the endpoint and the bearer header', () => {
        for (const preset of MCP_CLIENT_PRESETS) {
            const endpoint = resolveClientEndpoint(preset, connection);
            const text = preset.fields
                ? buildClientFields(preset, connection).map((field) => `${field.label}:${field.value}`).join('\n')
                : buildClientConfig(preset, connection);
            expect(text, preset.id).toContain(endpoint);
            expect(text, preset.id).toContain(`Bearer ${SECRET_PLACEHOLDER}`);
            expect(preset.steps.length, preset.id).toBeLessThanOrEqual(3);
        }
    });

    it('names every server codrive and emits valid JSON where the client expects JSON', () => {
        for (const preset of MCP_CLIENT_PRESETS) {
            const config = buildClientConfig(preset, connection);
            if (!config || preset.id === 'codex') continue;
            expect(() => JSON.parse(config), preset.id).not.toThrow();
            const parsed = JSON.parse(config) as Record<string, Record<string, unknown>>;
            const root = parsed.mcpServers ?? parsed.servers;
            expect(Object.keys(root), preset.id).toEqual([MCP_SERVER_NAME]);
        }
    });

    it('sends Cursor to the underscore-alias endpoint and everyone else to the main one', () => {
        const cursor = findClientPreset('cursor');
        expect(resolveClientEndpoint(cursor, connection)).toBe(connection.cursor_endpoint);
        expect(buildClientConfig(cursor, connection)).toContain('/agent-mcp/cursor/mcp');
        for (const preset of MCP_CLIENT_PRESETS.filter((item) => item.id !== 'cursor')) {
            expect(resolveClientEndpoint(preset, connection), preset.id).toBe(connection.endpoint);
        }
    });

    it('keeps the codex toml shape', () => {
        const config = buildClientConfig(findClientPreset('codex'), connection);
        expect(config).toContain('[mcp_servers.codrive]');
        expect(config).toContain('[mcp_servers.codrive.http_headers]');
        expect(config).toContain(`url = "${connection.endpoint}"`);
    });

    it('never emits a shell command that would leak the secret into history', () => {
        for (const preset of MCP_CLIENT_PRESETS) {
            const config = buildClientConfig(preset, connection, 'amcp_real_secret');
            expect(config, preset.id).not.toMatch(/^\s*(claude|codex|cursor|npx|curl)\s/m);
        }
    });

    it('renders nothing instead of half a config when the endpoint is missing', () => {
        for (const preset of MCP_CLIENT_PRESETS) {
            expect(buildClientConfig(preset, null), preset.id).toBe('');
            expect(buildClientFields(preset, null), preset.id).toEqual([]);
        }
        expect(findClientPreset('unknown-client').id).toBe('codex');
    });
});
