import { ConfigError } from './errors.js';

export const DEFAULT_BACKEND_URL = 'http://127.0.0.1:9090';
export const DEFAULT_BACKEND_TIMEOUT_MS = 10_000;

export interface Config {
    /** Base URL of the Go backend inner server */
    backendUrl: string;
    /** Independent personal MCP token sent as Authorization: Bearer <token> */
    mcpToken: string;
    /** Timeout for backend HTTP requests in ms */
    backendTimeoutMs: number;
    /** Server name reported in MCP initialize */
    serverName: string;
    /** Server version reported in MCP initialize */
    serverVersion: string;
}

function parseBackendUrl(rawValue: string | undefined): string {
    const candidate = rawValue === undefined ? DEFAULT_BACKEND_URL : rawValue.trim();
    if (!candidate) {
        throw new ConfigError('Invalid BACKEND_URL: must be a non-empty http:// or https:// URL.');
    }

    let parsed: URL;
    try {
        parsed = new URL(candidate);
    } catch {
        throw new ConfigError('Invalid BACKEND_URL: must be a valid http:// or https:// URL.');
    }

    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
        throw new ConfigError('Invalid BACKEND_URL: protocol must be http: or https:.');
    }

    if (parsed.username || parsed.password) {
        throw new ConfigError('Invalid BACKEND_URL: embedded credentials in URL are not allowed.');
    }

    return candidate.replace(/\/+$/, '');
}

function parseMcpToken(env: NodeJS.ProcessEnv): string {
    // Priority: SHIPHELM_MCP_TOKEN (primary) > MCP_TOKEN (compatibility alias)
    const primary = env.SHIPHELM_MCP_TOKEN?.trim();
    const alias = env.MCP_TOKEN?.trim();
    const token = primary || alias;

    if (!token) {
        throw new ConfigError(
            'Missing required MCP credential: set SHIPHELM_MCP_TOKEN (or compatibility alias MCP_TOKEN) to a valid personal MCP token.',
        );
    }

    if (/[\s\u0000-\u001f\u007f]/.test(token)) {
        throw new ConfigError(
            'Invalid SHIPHELM_MCP_TOKEN: token must not contain whitespace or control characters.',
        );
    }

    return token;
}

function parseBackendTimeoutMs(rawValue: string | undefined): number {
    if (rawValue === undefined) {
        return DEFAULT_BACKEND_TIMEOUT_MS;
    }

    const trimmed = rawValue.trim();
    if (!trimmed) {
        throw new ConfigError('Invalid BACKEND_TIMEOUT_MS: must be a positive number in milliseconds.');
    }

    const parsed = Number(trimmed);
    if (!Number.isFinite(parsed) || parsed <= 0) {
        throw new ConfigError('Invalid BACKEND_TIMEOUT_MS: must be a positive number in milliseconds.');
    }

    return parsed;
}

export function loadConfig(env: NodeJS.ProcessEnv = process.env): Config {
    return {
        backendUrl: parseBackendUrl(env.BACKEND_URL),
        mcpToken: parseMcpToken(env),
        backendTimeoutMs: parseBackendTimeoutMs(env.BACKEND_TIMEOUT_MS),
        serverName: 'shiphelm-mcp',
        serverVersion: '0.1.0',
    };
}
