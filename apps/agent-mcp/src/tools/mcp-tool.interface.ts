import type { ZodRawShape, ZodTypeAny } from 'zod';

/** MCP 工具返回内容（文本块）。 */
export interface McpToolResult {
    content: Array<{ type: 'text'; text: string }>;
    structuredContent?: Record<string, unknown>;
    isError?: boolean;
}

/**
 * 一个 MCP 工具的契约。工具是 Nest injectable，可注入 AgentApiClient 等依赖；
 * 通过 MCP_TOOL / CONTEXT_MCP_TOOL 分别汇总到主 endpoint 与 Context endpoint。
 */
export interface McpTool {
    /** 工具名，保持 codrive.* 命名。 */
    readonly name: string;
    readonly description: string;
    /** 入参 Schema（zod raw shape，直接生成 MCP 工具定义）。 */
    readonly inputSchema: ZodRawShape;
    /** 测试或扩展工具必须显式提供输出 Schema；内置工具由稳定目录解析。 */
    readonly outputSchema?: ZodTypeAny;
    handle(args: Record<string, unknown>): Promise<McpToolResult>;
}

/** 多提供者注入 token：主 Agent MCP endpoint 的工具数组。 */
export const MCP_TOOL = Symbol('MCP_TOOL');

/** 多提供者注入 token：Context MCP endpoint 的工具数组。 */
export const CONTEXT_MCP_TOOL = Symbol('CONTEXT_MCP_TOOL');
