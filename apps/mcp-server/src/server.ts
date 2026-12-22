import { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import type { Config } from './config.js';
import { BackendClient } from './client/backend-client.js';
import { registerAllTools } from './tools/index.js';

export function createServer(config: Config): McpServer {
    const server = new McpServer({
        name: config.serverName,
        version: config.serverVersion,
    });

    const client = new BackendClient(config);
    registerAllTools(server, client);

    return server;
}
