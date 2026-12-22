/** Agent MCP 对外 HTTP 接口统一使用的服务名全局前缀。 */
export const AGENT_MCP_HTTP_PREFIX = 'agent-mcp';

export type McpSurface = 'standard' | 'cursor';

/** Agent MCP 公共标准端点的 Nest 路由。 */
export const STANDARD_MCP_HTTP_ROUTE = 'mcp';

/** Agent MCP Cursor 兼容端点的 Nest 路由。 */
export const CURSOR_MCP_HTTP_ROUTE = 'cursor/mcp';

/** 兼容既有导入：默认指向公共标准端点。 */
export const MCP_HTTP_ROUTE = STANDARD_MCP_HTTP_ROUTE;

/** Context MCP Streamable HTTP 的 Nest 路由。 */
export const CONTEXT_MCP_HTTP_ROUTE = 'context/mcp';

/** Agent MCP Streamable HTTP 的绝对请求路径。 */
export const MCP_HTTP_PATH = `/${AGENT_MCP_HTTP_PREFIX}/${STANDARD_MCP_HTTP_ROUTE}`;

/** Agent MCP Cursor 兼容端点的绝对请求路径。 */
export const CURSOR_MCP_HTTP_PATH = `/${AGENT_MCP_HTTP_PREFIX}/${CURSOR_MCP_HTTP_ROUTE}`;

export function mcpPathForSurface(surface: McpSurface): string {
  return surface === 'cursor' ? CURSOR_MCP_HTTP_PATH : MCP_HTTP_PATH;
}

export function mcpRouteForSurface(surface: McpSurface): string {
  return surface === 'cursor' ? CURSOR_MCP_HTTP_ROUTE : STANDARD_MCP_HTTP_ROUTE;
}

export function mcpSurfaceForPath(path: string): McpSurface | undefined {
  if (path === MCP_HTTP_PATH || path === '/agent-mcp/external/mcp') return 'standard';
  if (path === CURSOR_MCP_HTTP_PATH || path === '/agent-mcp/external/cursor/mcp') return 'cursor';
  return undefined;
}

/** Context MCP Streamable HTTP 的绝对请求路径。 */
export const CONTEXT_MCP_HTTP_PATH = `/${AGENT_MCP_HTTP_PREFIX}/${CONTEXT_MCP_HTTP_ROUTE}`;

/** Context endpoint 的 MCP server info name。 */
export const CONTEXT_MCP_SERVER_NAME = 'gateai-aicp-context-mcp';

export const MCP_STREAMABLE_HTTP_ROUTES = [
  MCP_HTTP_ROUTE,
  CURSOR_MCP_HTTP_ROUTE,
  CONTEXT_MCP_HTTP_ROUTE,
  'external/mcp', 'external/cursor/mcp',
] as const;

export const MCP_STREAMABLE_HTTP_PATHS = [
  MCP_HTTP_PATH,
  CURSOR_MCP_HTTP_PATH,
  CONTEXT_MCP_HTTP_PATH,
  '/agent-mcp/external/mcp', '/agent-mcp/external/cursor/mcp',
] as const;

export function isMcpStreamableHttpPath(path: string): boolean {
  return (MCP_STREAMABLE_HTTP_PATHS as readonly string[]).includes(path);
}
