import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { AGENT_MCP_CASE_TOOL_NAMES, AGENT_MCP_TOOL_NAMES } from './tool-catalog';

// 为什么有这个文件（2026-09-24）：
//
// Abee 专家的工具勾选清单（apps/abee-expert/expert.json 的 config.enabled_tools）与本包的
// 工具目录（tool-catalog.ts）是**两份各自维护的清单**，此前没有任何东西把它们钉在一起。
// 结果：master 上的 expert.json 勾着 9 个本目录里根本不存在的工具名，其中
// codrive.context.v1.* / v2.* 四个自 2026-08-25 收口为 context.browse/search/read 之后
// 就已失效，错了整整一个月无人发现——因为两边都"自己看自己是对的"。
//
// 危害不是勾了个空名字那么轻：发版时若拿仓库这份 expert.json 覆盖 limen 的专家层，
// 会一次性把这些不存在的工具名写进线上专家配置，凭空制造僵尸工具；而 limen 的系统 MCP
// 清单**只增不删**，僵尸会一直累积，旧新并存有让模型选错工具的风险。
//
// 所以这里把两份清单钉死：expert.json 勾的每个 MCP 工具都必须在目录里真实存在，
// 目录里没被勾的必须恰好等于下面那份**有意排除**清单。任一边漂移，本用例立刻失败。

const EXPERT_JSON = join(process.cwd(), '..', 'abee-expert', 'expert.json');

/** limen 侧的工具名前缀：codrive.a.b → mcp__codriver_agent_mcp__codrive_a_b。 */
const LIMEN_PREFIX = 'mcp__codriver_agent_mcp__';

/**
 * 有意不给 Abee 的目录工具。
 *
 * 增删这份清单 = 改变 Abee 的能力边界，改之前先想清楚，别为了让本用例变绿而往里加。
 * - codrive.work_item.delete：删除工作项不可撤销，不交给模型；人工在 Web 端操作。
 * - codrive.abee.daily.submit：仅供日报总结专家交付结果，不开放给通用 Abee 专家。
 * - codrive.case_*（2026-10-21，4 个）：用例管理按会话 case_capabilities 放量中（§4.0-5），
 *   主要消费方是 ATK 链路；放量期不改 Abee 的能力边界，limen 清单只增不删，
 *   等放量收口后再评估是否勾选。
 */
const INTENTIONALLY_EXCLUDED: readonly string[] = [
    'codrive.work_item.delete',
    'codrive.abee.daily.submit',
    ...AGENT_MCP_CASE_TOOL_NAMES,
];

/**
 * expert.json 里允许出现的非 MCP 工具（limen 平台内置，不来自本目录）。
 * 它们不受目录约束，但也不允许随便多出来——多出来通常意味着复制粘贴了别的专家的配置。
 */
const ALLOWED_BUILTIN_TOOLS: readonly string[] = [
    'ask_user_input',
    'bash',
    'read_file',
    'view_media',
    'web_fetch',
    'web_search',
    'write_file',
];

/** 正向映射（点→下划线）无歧义；反向会把 codrive.lark_chat.get 这类含下划线的名字拆错。 */
function toLimenToolName(catalogName: string): string {
    return `${LIMEN_PREFIX}${catalogName.replace(/\./g, '_')}`;
}

function readEnabledTools(): string[] {
    const raw = JSON.parse(readFileSync(EXPERT_JSON, 'utf8')) as {
        config?: { enabled_tools?: unknown };
    };
    const tools = raw.config?.enabled_tools;
    if (!Array.isArray(tools)) {
        throw new Error('expert.json: config.enabled_tools 缺失或不是数组');
    }
    return tools.map(String);
}

describe('Abee 专家的工具勾选与 MCP 工具目录一致', () => {
    const enabled = readEnabledTools();
    const enabledMcp = enabled.filter((name) => name.startsWith(LIMEN_PREFIX));
    const enabledBuiltin = enabled.filter((name) => !name.startsWith(LIMEN_PREFIX));
    const catalogAsLimenNames = new Map(
        AGENT_MCP_TOOL_NAMES.map((name) => [toLimenToolName(name), name] as const),
    );

    it('勾选的每个 MCP 工具都在目录里真实存在', () => {
        const unknown = enabledMcp.filter((name) => !catalogAsLimenNames.has(name));
        // 失败时直接把短名列出来，省得对着 mcp__ 长前缀肉眼比对。
        expect(unknown.map((name) => name.slice(LIMEN_PREFIX.length))).toEqual([]);
    });

    it('目录里未勾选的工具恰好等于有意排除清单', () => {
        const missing = AGENT_MCP_TOOL_NAMES
            .filter((name) => !enabledMcp.includes(toLimenToolName(name)))
            .sort();
        expect(missing).toEqual([...INTENTIONALLY_EXCLUDED].sort());
    });

    it('非 MCP 工具都在内置白名单内', () => {
        expect([...enabledBuiltin].sort()).toEqual([...ALLOWED_BUILTIN_TOOLS].sort());
    });

    it('勾选清单没有重复项', () => {
        expect(new Set(enabled).size).toBe(enabled.length);
    });

    it('MCP 工具数 = 目录数 − 有意排除数', () => {
        // 这条是发版自检用的算式：过去记成「目录数 == 专家 tools N」，
        // 既没扣掉有意排除项、也没扣掉内置工具，按那个口径每次自检都会误报。
        expect(enabledMcp).toHaveLength(AGENT_MCP_TOOL_NAMES.length - INTENTIONALLY_EXCLUDED.length);
    });
});
