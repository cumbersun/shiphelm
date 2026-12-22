import { expect, it } from 'vitest';
import { AGENT_MCP_CASE_TOOL_NAMES, isAgentMcpWriteTool } from './tool-catalog';

it.each([
    ['codrive.case_set.list', false],
    ['codrive.case_markdown.import', true],
    ['codrive.case_review.query', false],
    ['codrive.case_review.act', true],
    ['codrive.case_set.act', true],
] as const)('gates %s by case capability and the correct credential scope', (name, write) => {
    expect([...AGENT_MCP_CASE_TOOL_NAMES]).toContain(name);
    expect(isAgentMcpWriteTool(name)).toBe(write);
});
