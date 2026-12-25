#!/usr/bin/env node
import { StdioServerTransport } from '@modelcontextprotocol/sdk/server/stdio.js';
import { loadConfig } from './config.js';
import { redactSensitiveText } from './errors.js';
import { createServer } from './server.js';

async function main(): Promise<void> {
    const config = loadConfig();
    const server = createServer(config);
    const transport = new StdioServerTransport();

    await server.connect(transport);

    // All logging must go to stderr — stdout is reserved for MCP JSON-RPC messages
    process.stderr.write(`[mcp-server] started (backend=${config.backendUrl})\n`);
}

main().catch((err) => {
    const secrets = [process.env.SHIPHELM_MCP_TOKEN ?? '', process.env.MCP_TOKEN ?? ''];
    const rawMessage = err instanceof Error ? `${err.name}: ${err.message}` : String(err);
    process.stderr.write(`[mcp-server] fatal: ${redactSensitiveText(rawMessage, secrets)}\n`);
    process.exit(1);
});
