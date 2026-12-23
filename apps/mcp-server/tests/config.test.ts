import { describe, it, expect, beforeEach, afterEach } from 'vitest';
import { loadConfig } from '../src/config.js';

describe('loadConfig', () => {
    const originalBackendUrl = process.env.BACKEND_URL;
    const originalBackendTimeoutMs = process.env.BACKEND_TIMEOUT_MS;

    beforeEach(() => {
        delete process.env.BACKEND_URL;
        delete process.env.BACKEND_TIMEOUT_MS;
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
    });

    it('returns default ShipHelm MCP server config when env vars are unset', () => {
        expect(loadConfig()).toEqual({
            backendUrl: 'http://127.0.0.1:9090',
            backendTimeoutMs: 10_000,
            serverName: 'shiphelm-mcp',
            serverVersion: '0.1.0',
        });
    });

    it('reads BACKEND_URL and BACKEND_TIMEOUT_MS from environment variables', () => {
        process.env.BACKEND_URL = 'https://your-shiphelm-backend.example.com';
        process.env.BACKEND_TIMEOUT_MS = '25000';

        expect(loadConfig()).toEqual({
            backendUrl: 'https://your-shiphelm-backend.example.com',
            backendTimeoutMs: 25_000,
            serverName: 'shiphelm-mcp',
            serverVersion: '0.1.0',
        });
    });
});
