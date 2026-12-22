import { describe, expect, it } from 'vitest';
import { z } from 'zod';
import type { McpTool } from '../tools/mcp-tool.interface';
import { ToolCatalogController } from './tool-catalog.controller';

describe('ToolCatalogController', () => {
    it('publishes registered tool titles, behavior and JSON Schema constraints', () => {
        const tool: McpTool = {
            name: 'codrive.requirement.context',
            description: '读取当前用户可见的需求上下文。',
            inputSchema: {
                requirement_id: z.string().min(1).describe('稳定需求 ID'),
                include_sections: z.array(z.enum(['members', 'nodes'])).max(5).optional(),
            },
            handle: async () => ({ content: [] }),
        };
        const controller = new ToolCatalogController(
            { mcpServer: { name: 'agent-mcp', version: '0.1.0' } } as never,
            [tool],
            [],
        );

        const result = controller.toolsCatalog();

        expect(result.summary).toEqual({
            total_tools: 1,
            read_tools: 1,
            write_tools: 0,
            agent_tools: 1,
            context_tools: 0,
        });
        expect(result.endpoints).toEqual([
            expect.objectContaining({
                id: 'agent',
                path: '/agent-mcp/mcp',
                server_name: 'agent-mcp',
                total_tools: 1,
            }),
            expect.objectContaining({
                id: 'context',
                path: '/agent-mcp/context/mcp',
                server_name: 'gateai-aicp-context-mcp',
                total_tools: 0,
                tools: [],
            }),
        ]);
        expect(result.tools[0]).toMatchObject({
            name: 'codrive.requirement.context',
            title: '需求 · 读取上下文',
            kind: 'read',
            requires_confirmation: false,
            annotations: {
                readOnlyHint: true,
                destructiveHint: false,
            },
            input_schema: {
                type: 'object',
                required: ['requirement_id'],
                additionalProperties: false,
                properties: {
                    requirement_id: {
                        type: 'string',
                        minLength: 1,
                        description: '稳定需求 ID',
                    },
                    include_sections: {
                        type: 'array',
                        maxItems: 5,
                    },
                },
            },
        });
        expect(result.tools[0]?.output_schema).toMatchObject({
            type: 'object',
            required: expect.arrayContaining(['ok', 'status', 'result', 'error']),
        });
    });

    it('groups the two MCP endpoints and unions their catalogs', () => {
        const agentTool: McpTool = {
            name: 'codrive.requirement.list',
            description: '查询需求。',
            inputSchema: {},
            handle: async () => ({ content: [] }),
        };
        const contextTool: McpTool = {
            name: 'codrive.context.browse',
            description: '浏览上下文。',
            inputSchema: {},
            outputSchema: z.object({}).passthrough(),
            handle: async () => ({ content: [] }),
        };
        // T18-1.1：主端点是能力全集，context 工具同时在主目录里（同一批单例）。
        const controller = new ToolCatalogController(
            { mcpServer: { name: 'gateai-aicp-agent-mcp', version: '0.1.0' } } as never,
            [agentTool, contextTool],
            [contextTool],
        );

        const result = controller.toolsCatalog();

        // total_tools 是去重后的全集（2），不是两个 endpoint 相加（会变 3）。
        expect(result.summary).toEqual({
            total_tools: 2,
            read_tools: 2,
            write_tools: 0,
            agent_tools: 2,
            context_tools: 1,
        });
        expect(result.endpoints[0]?.tools.map((tool) => tool.name)).toEqual([
            'codrive.requirement.list',
            'codrive.context.browse',
        ]);
        expect(result.endpoints[1]?.tools.map((tool) => tool.name)).toEqual([
            'codrive.context.browse',
        ]);
        expect(result.tools.map((tool) => tool.name)).toEqual([
            'codrive.requirement.list',
            'codrive.context.browse',
        ]);
    });

    // T18-1.1：原用例把"同一工具出现在两个 endpoint 目录"当错误，该不变量已推翻——
    // 那正是 Context 工具现在的常态。守卫方向反过来：context 不得暴露主目录没有的工具。
    it('accepts the same tool serving both endpoints', () => {
        const sharedTool: McpTool = {
            name: 'codrive.context.browse',
            description: '浏览上下文。',
            // Context 工具自带 outputSchema（生产实现如此），不走 mcpOutputSchemaForTool 的稳定目录。
            inputSchema: {},
            outputSchema: z.object({}).passthrough(),
            handle: async () => ({ content: [] }),
        };
        const controller = new ToolCatalogController(
            { mcpServer: { name: 'gateai-aicp-agent-mcp', version: '0.1.0' } } as never,
            [sharedTool],
            [sharedTool],
        );

        const result = controller.toolsCatalog();
        expect(result.summary.total_tools).toBe(1);
        expect(result.tools.map((tool) => tool.name)).toEqual(['codrive.context.browse']);
    });

    it('rejects a context tool missing from the main catalog', () => {
        const ghostTool: McpTool = {
            name: 'codrive.context.ghost',
            description: '不在主目录里的幽灵工具。',
            // Context 工具自带 outputSchema（生产实现如此），不走 mcpOutputSchemaForTool 的稳定目录。
            inputSchema: {},
            outputSchema: z.object({}).passthrough(),
            handle: async () => ({ content: [] }),
        };
        const controller = new ToolCatalogController(
            { mcpServer: { name: 'gateai-aicp-agent-mcp', version: '0.1.0' } } as never,
            [],
            [ghostTool],
        );

        expect(() => controller.toolsCatalog()).toThrow(
            'invalid MCP tool catalogs: Context catalog exposes tools missing from the Agent catalog: codrive.context.ghost',
        );
    });
});
