import type { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import type { BackendClient } from '../client/backend-client.js';
import { registerGetTask } from './platform-get-task.js';
import { registerUpdateTaskStatus } from './platform-update-task-status.js';
import { registerSubmitTaskResult } from './platform-submit-task-result.js';
import { registerGetSkill } from './platform-get-skill.js';

export function registerAllTools(server: McpServer, client: BackendClient): void {
    registerGetTask(server, client);
    registerUpdateTaskStatus(server, client);
    registerSubmitTaskResult(server, client);
    registerGetSkill(server, client);
}
