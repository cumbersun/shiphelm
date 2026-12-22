#!/usr/bin/env node
import { StdioServerTransport } from '@modelcontextprotocol/sdk/server/stdio.js';
import { loadConfig } from './config.js';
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
    process.stderr.write(`[mcp-server] fatal: ${String(err)}\n`);
    process.exit(1);
});
