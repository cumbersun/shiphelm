import { Controller, Get, Inject, UseGuards } from '@nestjs/common';
import { toJsonSchemaCompat } from '@modelcontextprotocol/sdk/server/zod-json-schema-compat.js';
import { z, type ZodRawShape } from 'zod';
import { AppConfigService } from '../config/config.service';
import { CONTEXT_MCP_TOOL, MCP_TOOL, type McpTool } from '../tools/mcp-tool.interface';
import {
    agentMcpToolAnnotations,
    agentMcpToolKind,
    agentMcpToolLogic,
    agentMcpToolTitle,
} from '../tools/tool-metadata';
import { mcpOutputSchemaForTool } from '../tools/tool-output-schema';
import { McpRequestOriginGuard } from '../auth/mcp-request-origin.guard';
import {
    CONTEXT_MCP_HTTP_PATH,
    CONTEXT_MCP_SERVER_NAME,
    MCP_HTTP_PATH,
} from './mcp-routes';

// 避免 Zod 宽泛 raw shape 在目录映射中触发 TypeScript 深层泛型实例化。
const objectSchema = z.object as unknown as (
    shape: ZodRawShape,
) => z.ZodObject<ZodRawShape>;
const schemaToJson = toJsonSchemaCompat as unknown as (
    schema: unknown,
    options: { strictUnions: boolean; pipeStrategy: 'input' | 'output' },
) => Record<string, unknown>;

/** 管理面只读目录：复用实际注册的工具实例和 Schema，不接受业务调用参数。 */
@Controller('catalog')
@UseGuards(McpRequestOriginGuard)
export class ToolCatalogController {
    constructor(
        private readonly config: AppConfigService,
        @Inject(MCP_TOOL) private readonly tools: McpTool[],
        @Inject(CONTEXT_MCP_TOOL) private readonly contextTools: McpTool[],
    ) {}

    @Get('tools')
    toolsCatalog() {
        this.assertContextIsSubsetOfAgent(this.tools, this.contextTools);
        const agentTools = this.tools.map((tool) => this.serializeTool(tool));
        const contextTools = this.contextTools.map((tool) => this.serializeTool(tool));
        // context 目录是主目录的子集，直接拼接会把四个 Context 工具重复计一遍。
        // 全集去重后即主目录本身；endpoints 里仍各自报各自 endpoint 的可见条数。
        const tools = agentTools;
        return {
            service: {
                id: 'agent-mcp',
                name: this.config.mcpServer.name,
                version: this.config.mcpServer.version,
                transport: 'Streamable HTTP',
                scope: 'agent_dialogue',
            },
            summary: {
                total_tools: tools.length,
                read_tools: tools.filter((tool) => tool.kind === 'read').length,
                write_tools: tools.filter((tool) => tool.kind === 'write').length,
                agent_tools: agentTools.length,
                context_tools: contextTools.length,
            },
            endpoints: [
                {
                    id: 'agent',
                    path: MCP_HTTP_PATH,
                    server_name: this.config.mcpServer.name,
                    total_tools: agentTools.length,
                    tools: agentTools,
                },
                {
                    id: 'context',
                    path: CONTEXT_MCP_HTTP_PATH,
                    server_name: CONTEXT_MCP_SERVER_NAME,
                    total_tools: contextTools.length,
                    tools: contextTools,
                },
            ],
            tools,
        };
    }

    private serializeTool(tool: McpTool) {
        const kind = agentMcpToolKind(tool.name);
        return {
            name: tool.name,
            title: agentMcpToolTitle(tool.name),
            description: tool.description,
            purpose: tool.description,
            kind,
            requires_confirmation: kind === 'write',
            logic: agentMcpToolLogic(tool.name),
            annotations: agentMcpToolAnnotations(tool.name),
            input_schema: schemaToJson(objectSchema(tool.inputSchema).strict(), {
                strictUnions: true,
                pipeStrategy: 'input',
            }),
            output_schema: schemaToJson(
                tool.outputSchema ?? mcpOutputSchemaForTool(tool.name),
                { strictUnions: true, pipeStrategy: 'output' },
            ),
        };
    }

    /**
     * T18-1.1：原先这里校验"两个 endpoint 目录不得重名"。主端点改为能力全集后，
     * Context browse/search/read 同时出现在两处（同一批单例），重名是预期而非错误。
     * 守卫改为与 tools.module.verifyMcpToolCatalogs 同向：context 必须是 agent 的子集。
     */
    private assertContextIsSubsetOfAgent<T extends { name: string }>(
        agentTools: T[],
        contextTools: T[],
    ): void {
        const agentNames = new Set(agentTools.map((tool) => tool.name));
        const missing = contextTools
            .map((tool) => tool.name)
            .filter((name) => !agentNames.has(name));
        if (missing.length > 0) {
            throw new Error(
                `invalid MCP tool catalogs: Context catalog exposes tools missing from the Agent catalog: ${[...new Set(missing)].sort().join(',')}`,
            );
        }
    }
}
