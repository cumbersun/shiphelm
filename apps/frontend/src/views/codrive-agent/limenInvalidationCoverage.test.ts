import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

/**
 * 口径守卫：MCP 的写工具目录 与 前端"写完刷哪些视图"的登记表必须对齐。
 *
 * 这张表已经用同一种方式坏过四次，每次表现都是"Abee 干完了，界面纹丝不动，
 * 手动刷新才出现"，而且单测全绿：
 *   T73  工具名按点号写，limen 实际下发 `mcp__codriver_agent_mcp__codrive_bug_save`，一条没命中；
 *   T75  写需求 / 写项目的工具从来没被登记过；
 *   F25  批量建单改走 subagent，主线程根本不出现 codrive_bug_save；
 *   REQ-2847（本次）动态区改造后，表里留着已下线的 codrive.comment.save，
 *        新的 codrive.activity.save 没登记 —— QC 实测"评论要刷新页面才出现"。
 *
 * 共同点是：全靠人记得两边一起改。所以这里改成机器比对。
 */
const CATALOG = resolve(__dirname, '../../../../agent-mcp/src/tools/tool-catalog.ts');
const TABLE = resolve(__dirname, './limenActionResultInvalidation.ts');

/** 不写业务数据的写工具：界面无可刷新之物，登记了反而是噪音。 */
const NO_UI_EFFECT = new Set([
    // 只铸批量写授权票，本身不落库（真正建单的是 subagent，走 task_tool 那条登记）。
    'codrive.bug.batch_grant',
    // 只铸上传票并回传直传地址，产物记录要到 upload.complete 才落库（那一条已登记）。
    'codrive.artifact.upload.prepare',
]);

const WRITE_TARGETS = 'const WRITE_TOOL_TARGETS';
const ACTIVITY_PATHS = 'const ACTIVITY_TARGET_ARG_PATHS';

function writeToolsFromCatalog(): string[] {
    const src = readFileSync(CATALOG, 'utf8');
    const start = src.indexOf('AGENT_MCP_WRITE_TOOL_NAMES = [');
    const block = src.slice(start, src.indexOf('] as const;', start));
    return [...block.matchAll(/'(codrive\.[a-z_.]+)'/g)].map((m) => m[1]);
}

/**
 * 文件里有**两张**职责不同的表，必须分开校验：
 *   WRITE_TOOL_TARGETS        写完刷哪些集合（列表、工作台…）
 *   ACTIVITY_TARGET_ARG_PATHS 写完刷哪个对象的动态时间线
 * 起初我把两张表混成一个集合比对，结果只删掉前一张里的登记时守卫照样通过——
 * 假守卫比没有守卫更糟，所以按块切开各查各的。
 */
function keysOf(marker: string): Set<string> {
    const src = readFileSync(TABLE, 'utf8');
    const start = src.indexOf(marker);
    if (start < 0) throw new Error(`找不到表 ${marker}，刷新登记的守卫需要同步更新`);
    const block = src.slice(start, src.indexOf('\n};', start));
    // 只取当作**表键**出现的名字（`'codrive.x.y':`），避免把注释里提到的工具名算进来。
    return new Set([...block.matchAll(/'(codrive\.[a-z_.]+)'\s*:/g)].map((m) => m[1]));
}

describe('limen 写后刷新登记表 与 MCP 写工具目录 对齐', () => {
    it('每个会改业务数据的写工具都登记了刷新目标', () => {
        const registered = keysOf(WRITE_TARGETS);
        const missing = writeToolsFromCatalog()
            .filter((t) => !NO_UI_EFFECT.has(t))
            .filter((t) => !registered.has(t));
        expect(
            missing,
            `这些写工具没有登记刷新目标，Abee 操作完界面不会自动更新：\n  ${missing.join('\n  ')}`,
        ).toEqual([]);
    });

    it('两张表里都没有已下线工具的僵尸登记', () => {
        const live = new Set(writeToolsFromCatalog());
        const zombies = [...keysOf(WRITE_TARGETS), ...keysOf(ACTIVITY_PATHS)]
            .filter((t) => !live.has(t));
        expect(
            zombies,
            `这些工具已不在 MCP 写目录里，登记留着永远命中不了，只会掩盖真正的漏登记：\n  ${zombies.join('\n  ')}`,
        ).toEqual([]);
    });

    it('动态区写工具登记了时间线刷新目标', () => {
        expect(
            keysOf(ACTIVITY_PATHS).has('codrive.activity.save'),
            'codrive.activity.save 没登记动态时间线目标，评论发完详情页动态区不会刷新（QC 2026-09-03 报的就是这个）',
        ).toBe(true);
    });
});
