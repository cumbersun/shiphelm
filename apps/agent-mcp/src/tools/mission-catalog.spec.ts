import { describe, expect, it } from 'vitest';
import { AGENT_MCP_TOOL_NAMES, isAgentMcpWriteTool } from './tool-catalog';

describe('REQ-6943 task management', () => {
    it('exposes independent task CRUD separately from execution records and Lark todos', () => {
        for (const suffix of ['list', 'get', 'save', 'delete']) {
            expect(AGENT_MCP_TOOL_NAMES).toContain(`codrive.mission.${suffix}`);
            expect(isAgentMcpWriteTool(`codrive.mission.${suffix}`)).toBe(['save', 'delete'].includes(suffix));
        }
    });
});
