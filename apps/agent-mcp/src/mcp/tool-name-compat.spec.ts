import { describe, expect, it } from 'vitest';
import { AGENT_MCP_TOOL_NAMES } from '../tools/tool-catalog';
import {
  CURSOR_TOOL_NAME_PATTERN,
  exposedToolName,
  usesCursorToolAliases,
} from './tool-name-compat';

describe('Cursor MCP tool-name compatibility', () => {
  it('creates unique aliases accepted by Cursor for the complete catalog', () => {
    const aliases = AGENT_MCP_TOOL_NAMES.map((name) => exposedToolName(name, 'cursor'));

    expect(new Set(aliases).size).toBe(AGENT_MCP_TOOL_NAMES.length);
    expect(aliases.every((name) => CURSOR_TOOL_NAME_PATTERN.test(name))).toBe(true);
    expect(aliases).toContain('codrive_requirement_list');
    expect(aliases).toContain('codrive_requirement_node_search');
    expect(aliases).toContain('codrive_work_item_save');
    expect(aliases.every((name) => `gateai_agent_mcp${name}`.length < 60)).toBe(true);
  });

  it('keeps canonical names on the standard surface', () => {
    expect(exposedToolName('codrive.requirement.list', 'standard')).toBe('codrive.requirement.list');
  });

  it('only enables aliases on the cursor compatibility surface', () => {
    expect(usesCursorToolAliases('cursor')).toBe(true);
    expect(usesCursorToolAliases('standard')).toBe(false);
  });
});
