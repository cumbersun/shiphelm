import type { McpSurface } from './mcp-routes';

export const CURSOR_TOOL_NAME_PATTERN = /^[a-zA-Z0-9_-]+$/;

export function usesCursorToolAliases(surface: McpSurface): boolean {
  return surface === 'cursor';
}

/** Keep canonical codrive.* names internally while satisfying Cursor's tool-name validator. */
export function exposedToolName(canonicalName: string, surface: McpSurface): string {
  if (!usesCursorToolAliases(surface)) return canonicalName;
  const alias = canonicalName.replaceAll('.', '_');
  if (!CURSOR_TOOL_NAME_PATTERN.test(alias)) {
    throw new Error(`cannot create Cursor-compatible MCP tool name for ${canonicalName}`);
  }
  return alias;
}
