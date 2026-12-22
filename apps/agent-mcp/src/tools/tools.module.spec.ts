import { describe, expect, it } from 'vitest';
import type { McpTool } from './mcp-tool.interface';
import {
    AGENT_MCP_CONTEXT_TOOL_NAMES,
    AGENT_MCP_TOOL_NAMES,
    verifyMcpToolCatalogs,
} from './tools.module';

function tools(names: readonly string[]): McpTool[] {
    return names.map((name) => ({
        name,
        description: name,
        inputSchema: {},
        handle: async () => ({ content: [] }),
    }));
}

describe('verifyMcpToolCatalogs', () => {
    it('accepts the full main catalog with the context catalog as its subset', () => {
        const agentTools = tools(AGENT_MCP_TOOL_NAMES);
        const contextTools = tools(AGENT_MCP_CONTEXT_TOOL_NAMES);

        expect(verifyMcpToolCatalogs(agentTools, contextTools)).toEqual({
            agentTools,
            contextTools,
        });
    });

    // T18-1.1：原用例断言"同一工具进两个目录就抛错"，该不变量已推翻（主目录是全集、
    // context 是其子集）。守卫方向反过来后，要挡的是"context 暴露了主目录没有的能力"。
    it('fails fast when the context catalog exposes a tool missing from the main catalog', () => {
        expect(() => verifyMcpToolCatalogs(
            tools(AGENT_MCP_TOOL_NAMES),
            [...tools(AGENT_MCP_CONTEXT_TOOL_NAMES), ...tools(['codrive.context.ghost'])],
        )).toThrow(
            'invalid MCP tool catalogs: Context catalog exposes tools missing from the Agent catalog: codrive.context.ghost',
        );
    });

    it('still allows the same tool instance to serve both endpoints', () => {
        const agentTools = tools(AGENT_MCP_TOOL_NAMES);
        const shared = agentTools.filter((tool) => tool.name.startsWith('codrive.context.'));

        expect(shared).toHaveLength(3);
        expect(() => verifyMcpToolCatalogs(agentTools, shared)).not.toThrow();
    });

    it('retains exact-catalog validation for each endpoint', () => {
        expect(() => verifyMcpToolCatalogs(
            tools(AGENT_MCP_TOOL_NAMES.slice(1)),
            tools(AGENT_MCP_CONTEXT_TOOL_NAMES),
        )).toThrow('invalid Agent MCP tool catalog');

        expect(() => verifyMcpToolCatalogs(
            tools(AGENT_MCP_TOOL_NAMES),
            tools(AGENT_MCP_CONTEXT_TOOL_NAMES.slice(1)),
        )).toThrow('invalid Context MCP tool catalog');
    });
});
