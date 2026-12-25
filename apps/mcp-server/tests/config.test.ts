import { describe, it, expect, beforeEach, afterEach } from 'vitest';
import { loadConfig } from '../src/config.js';
import { ConfigError } from '../src/errors.js';

const SYNTHETIC_TEST_TOKEN = 'shmcp_test0001_syntheticSecretTokenValue999';
const SYNTHETIC_ALIAS_TOKEN = 'shmcp_test0002_syntheticAliasTokenValue888';

describe('loadConfig', () => {
    const originalBackendUrl = process.env.BACKEND_URL;
    const originalBackendTimeoutMs = process.env.BACKEND_TIMEOUT_MS;
    const originalShiphelmMcpToken = process.env.SHIPHELM_MCP_TOKEN;
    const originalMcpToken = process.env.MCP_TOKEN;

    beforeEach(() => {
        delete process.env.BACKEND_URL;
        delete process.env.BACKEND_TIMEOUT_MS;
        delete process.env.SHIPHELM_MCP_TOKEN;
        delete process.env.MCP_TOKEN;
    });

    afterEach(() => {
        if (originalBackendUrl === undefined) {
            delete process.env.BACKEND_URL;
        } else {
            process.env.BACKEND_URL = originalBackendUrl;
        }

        if (originalBackendTimeoutMs === undefined) {
            delete process.env.BACKEND_TIMEOUT_MS;
        } else {
            process.env.BACKEND_TIMEOUT_MS = originalBackendTimeoutMs;
        }

        if (originalShiphelmMcpToken === undefined) {
            delete process.env.SHIPHELM_MCP_TOKEN;
        } else {
            process.env.SHIPHELM_MCP_TOKEN = originalShiphelmMcpToken;
        }

        if (originalMcpToken === undefined) {
            delete process.env.MCP_TOKEN;
        } else {
            process.env.MCP_TOKEN = originalMcpToken;
        }
    });

    it('returns default ShipHelm MCP server config when SHIPHELM_MCP_TOKEN is set', () => {
        process.env.SHIPHELM_MCP_TOKEN = SYNTHETIC_TEST_TOKEN;

        expect(loadConfig()).toEqual({
            backendUrl: 'http://127.0.0.1:9090',
            mcpToken: SYNTHETIC_TEST_TOKEN,
            backendTimeoutMs: 10_000,
            serverName: 'shiphelm-mcp',
            serverVersion: '0.1.0',
        });
    });

    it('reads BACKEND_URL, SHIPHELM_MCP_TOKEN, and BACKEND_TIMEOUT_MS from environment variables', () => {
        process.env.BACKEND_URL = 'https://your-shiphelm-backend.example.com/';
        process.env.SHIPHELM_MCP_TOKEN = `  ${SYNTHETIC_TEST_TOKEN}  `;
        process.env.BACKEND_TIMEOUT_MS = '25000';

        expect(loadConfig()).toEqual({
            backendUrl: 'https://your-shiphelm-backend.example.com',
            mcpToken: SYNTHETIC_TEST_TOKEN,
            backendTimeoutMs: 25_000,
            serverName: 'shiphelm-mcp',
            serverVersion: '0.1.0',
        });
    });

    it('supports MCP_TOKEN compatibility alias and prioritizes SHIPHELM_MCP_TOKEN', () => {
        process.env.MCP_TOKEN = SYNTHETIC_ALIAS_TOKEN;
        expect(loadConfig().mcpToken).toBe(SYNTHETIC_ALIAS_TOKEN);

        process.env.SHIPHELM_MCP_TOKEN = SYNTHETIC_TEST_TOKEN;
        expect(loadConfig().mcpToken).toBe(SYNTHETIC_TEST_TOKEN);
    });

    it('fails closed when MCP token is missing or blank', () => {
        expect(() => loadConfig()).toThrow(ConfigError);

        process.env.SHIPHELM_MCP_TOKEN = '   \t  ';
        expect(() => loadConfig()).toThrow(ConfigError);
    });

    it('fails closed when MCP token contains whitespace without echoing token', () => {
        const badToken = 'shmcp_test0003_bad token with spaces';
        process.env.SHIPHELM_MCP_TOKEN = badToken;

        let caught: unknown;
        try {
            loadConfig();
        } catch (err) {
            caught = err;
        }
        expect(caught).toBeInstanceOf(ConfigError);
        expect((caught as Error).message).not.toContain(badToken);
        expect((caught as Error).message).not.toContain('shmcp_test0003');
    });

    it('fails closed on invalid BACKEND_URL values', () => {
        process.env.SHIPHELM_MCP_TOKEN = SYNTHETIC_TEST_TOKEN;

        for (const invalidUrl of [
            '',
            '   ',
            'not-a-url',
            'ftp://127.0.0.1:9580',
            'file:///etc/passwd',
            'http://user:secretpass@127.0.0.1:9580',
        ]) {
            process.env.BACKEND_URL = invalidUrl;
            let caught: unknown;
            try {
                loadConfig();
            } catch (err) {
                caught = err;
            }
            expect(caught).toBeInstanceOf(ConfigError);
            expect((caught as Error).message).not.toContain('secretpass');
            expect((caught as Error).message).not.toContain(SYNTHETIC_TEST_TOKEN);
        }
    });

    it('fails closed on invalid BACKEND_TIMEOUT_MS values', () => {
        process.env.SHIPHELM_MCP_TOKEN = SYNTHETIC_TEST_TOKEN;

        for (const invalidTimeout of ['', '   ', 'abc', '0', '-500', 'Infinity', 'NaN']) {
            process.env.BACKEND_TIMEOUT_MS = invalidTimeout;
            expect(() => loadConfig()).toThrow(ConfigError);
        }
    });
});
