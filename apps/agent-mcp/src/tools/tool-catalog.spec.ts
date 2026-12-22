import { describe, expect, it } from 'vitest';
import {
    AGENT_MCP_CASE_TOOL_NAMES,
    AGENT_MCP_CONTEXT_TOOL_NAMES,
    AGENT_MCP_TOOL_NAMES,
    AGENT_MCP_WRITE_TOOL_NAMES,
    isAgentMcpCaseTool,
    isAgentMcpContextTool,
    isAgentMcpWriteTool,
} from './tool-catalog';

describe('Agent MCP tool catalog', () => {
    // T18-1.1（2026-08-17）：本用例原名 "keeps Context V1 tools on their own catalog"，
    // 断言主目录**不含** codrive.context.*。该不变量已被有意推翻——主端点要成为能力全集，
    // 第三方接入只配一个 Endpoint；context 端点保留为受限别名。理由详见 tool-catalog.ts 沿革注释。
    it('exposes all Context tools on the main catalog and keeps the context endpoint restricted', () => {
        expect(AGENT_MCP_CONTEXT_TOOL_NAMES).toEqual([
            'codrive.context.browse',
            'codrive.context.read',
            'codrive.context.search',
        ]);
        expect(AGENT_MCP_TOOL_NAMES.filter((name) => name.startsWith('codrive.context.')))
            .toEqual(AGENT_MCP_CONTEXT_TOOL_NAMES);
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.artifact.get');
        // 2026-09-20 下架 codrive.bug.batch_create / codrive.requirement.batch_create 后 51 → 49。
        // 2026-09-22 MCP 周审查第三轮补 codrive.project.get（项目正文/标签/关联项目）后 49 → 50；
        // 再补协作群读写两条（codrive.lark_chat.get / .save）后 50 → 52。
        // 2026-09-24 REQ-5209 新增 codrive.image.upload（内联图片落图床换公网 URL）后 52 → 53。
        // REQ-5237 搬入只读飞书文档块工具后 53 → 54。
        // REQ-5237 再搬入工作表与单元格两个只读工具后 54 → 56。
        // REQ-5237 再搬入多维表格记录工具后 56 → 57。
        // REQ-5237 再搬入知识库节点工具后 57 → 58。
        // REQ-5237 增加按日期读取当前群已发布日报工具后 58 → 59。
        // REQ-5237 增加日报 publish/skip 交付工具后 59 → 60。
        // 2026-10-21 用例管理（§8）四个工具（case_set.save/.get、case_write_request.get、
        // case_field_rule.list）后 60 → 64。
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.abee.daily.submit');
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.abee.daily_summaries');
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.abee.todos');
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.case_set.get');

        // context 端点仍是主目录的真子集（受限别名，不是第二套能力）。
        expect(AGENT_MCP_CONTEXT_TOOL_NAMES.every((name) => AGENT_MCP_TOOL_NAMES.includes(name)))
            .toBe(true);
        expect(new Set([...AGENT_MCP_TOOL_NAMES, ...AGENT_MCP_CONTEXT_TOOL_NAMES]).size)
            .toBe(AGENT_MCP_TOOL_NAMES.length);
        // 三个统一 Context Tool 都是只读能力，scope=codrive:read 时仍应可见。
        expect(AGENT_MCP_CONTEXT_TOOL_NAMES.some(isAgentMcpWriteTool)).toBe(false);
        expect(AGENT_MCP_CONTEXT_TOOL_NAMES.every(isAgentMcpContextTool)).toBe(true);
        expect(isAgentMcpContextTool('codrive_context_browse')).toBe(true);
        expect(isAgentMcpContextTool('codrive_context_search')).toBe(true);
        expect(isAgentMcpContextTool('codrive_context_read')).toBe(true);
        expect(isAgentMcpContextTool('codrive.context.v1.read')).toBe(false);
        expect(isAgentMcpContextTool('codrive.context.v2.read')).toBe(false);
    });

    it('keeps the complete source catalog sorted and duplicate-free', () => {
        expect([...AGENT_MCP_TOOL_NAMES].sort()).toEqual(AGENT_MCP_TOOL_NAMES);
        expect(new Set(AGENT_MCP_TOOL_NAMES).size).toBe(AGENT_MCP_TOOL_NAMES.length);
        expect([...AGENT_MCP_CONTEXT_TOOL_NAMES].sort()).toEqual(AGENT_MCP_CONTEXT_TOOL_NAMES);
        expect(new Set(AGENT_MCP_CONTEXT_TOOL_NAMES).size).toBe(AGENT_MCP_CONTEXT_TOOL_NAMES.length);
    });

    it('classifies write tools and their Cursor aliases as writes', () => {
        // master 写目录 27，加用例管理 codrive.case_set.save 后 28。
        expect(new Set(AGENT_MCP_WRITE_TOOL_NAMES).size).toBe(AGENT_MCP_WRITE_TOOL_NAMES.length);
        for (const name of AGENT_MCP_WRITE_TOOL_NAMES) {
            expect(isAgentMcpWriteTool(name)).toBe(true);
            expect(isAgentMcpWriteTool(name.replaceAll('.', '_'))).toBe(true);
        }
        expect(isAgentMcpWriteTool('codrive.requirement.list')).toBe(false);
    });

    it('classifies case tools (and aliases) for the capability gate', () => {
        // 用例管理按会话 case_capabilities.enabled 放量；这组名单供
        // filterToolsForRequest 过滤，save 同时也必须在写目录里（codrive:read 不可见）。
        expect(AGENT_MCP_CASE_TOOL_NAMES).toEqual([
            'codrive.case_field_rule.list',
            'codrive.case_markdown.import',
            'codrive.case_review.act',
            'codrive.case_review.query',
            'codrive.case_set.act',
            'codrive.case_set.get',
            'codrive.case_set.list',
            'codrive.case_set.save',
            'codrive.case_write_request.get',
        ]);
        for (const name of AGENT_MCP_CASE_TOOL_NAMES) {
            expect(AGENT_MCP_TOOL_NAMES).toContain(name);
            expect(isAgentMcpCaseTool(name)).toBe(true);
            expect(isAgentMcpCaseTool(name.replaceAll('.', '_'))).toBe(true);
        }
        expect(isAgentMcpWriteTool('codrive.case_set.save')).toBe(true);
        expect(isAgentMcpWriteTool('codrive.case_set.get')).toBe(false);
        expect(isAgentMcpCaseTool('codrive.bug.get')).toBe(false);
    });
});
