import { z } from 'zod';
import type { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import type { BackendClient } from '../client/backend-client.js';

const inputSchema = z.object({
    skillId: z.string().describe('The skill ID to fetch, e.g. "code-review"'),
});

function isLegacyRaySkill(skillId: string): boolean {
    const normalized = skillId.trim().toLowerCase();
    return normalized === 'ray' || normalized.startsWith('ray/') || normalized.startsWith('ray:') || normalized.startsWith('ray-');
}

export function registerGetSkill(server: McpServer, client: BackendClient): void {
    server.tool(
        'platform_get_skill',
        'Fetch the full platform-managed skill guide (Markdown) for a given skillId.',
        inputSchema.shape,
        async ({ skillId }) => {
            if (isLegacyRaySkill(skillId)) {
                return {
                    content: [
                        {
                            type: 'text' as const,
                            text: 'Legacy ray/trace skills are disabled for Codrive task execution. Use Nexus MCP context_snapshot, get_text, get_neighbors, and search_health for context access.',
                        },
                    ],
                    isError: true,
                };
            }
            const response = await client.getSkillContent(skillId);
            if (!response.content) {
                return {
                    content: [
                        {
                            type: 'text' as const,
                            text: `Skill "${skillId}" has no platform-managed content.`,
                        },
                    ],
                    isError: true,
                };
            }
            return {
                content: [{ type: 'text' as const, text: response.content }],
            };
        },
    );
}
