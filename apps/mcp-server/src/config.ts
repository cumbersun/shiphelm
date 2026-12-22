export interface Config {
    /** Base URL of the Go backend inner server */
    backendUrl: string;
    /** Timeout for backend HTTP requests in ms */
    backendTimeoutMs: number;
    /** Server name reported in MCP initialize */
    serverName: string;
    /** Server version reported in MCP initialize */
    serverVersion: string;
}

export function loadConfig(): Config {
    return {
        backendUrl: process.env.BACKEND_URL ?? 'http://127.0.0.1:9090',
        backendTimeoutMs: Number(process.env.BACKEND_TIMEOUT_MS) || 10_000,
        serverName: 'gateai-aicp-mcp',
        serverVersion: '0.1.0',
    };
}
