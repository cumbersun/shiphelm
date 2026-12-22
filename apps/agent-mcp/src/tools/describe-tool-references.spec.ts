import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { AGENT_MCP_TOOL_NAMES } from './tool-catalog';

// 为什么有这个文件（2026-09-24 / REQ-5209）：
//
// save-requirement 的 template_id describe 里写着「Do NOT call codrive.reference.list ...
// to pick a template」——而 codrive.reference.list **从来不在工具目录里**，全仓只有这一处
// 提到它。于是 describe 同时做了两件坏事：禁止模型用一个不存在的工具，又没告诉它真正
// 该用的 codrive.template.list。模型既不敢挑模板、也不知道怎么挑，表现成"缺少类型参数"。
//
// 这类错误完全静默：类型检查看不出（就是个字符串）、没人断言 describe 内容、线上也不报错，
// 只是模型行为变差。所以钉一条：**描述文本里提到的 codrive.* 工具名必须真实存在**。
//
// 扫描范围刻意只限 describe 文本，不是整份文件。文件里另有两类合法的"目录外工具名"：
//   - wire 层旧契约（codrive.bug.create / .update 等）：工具合并后对后端仍发旧名，
//     见 save-bug.tool.ts 头部说明；
//   - Legacy 保留实现（codrive.context.v1.read）：只保留、不注册进目录。
// 它们不会进模型的视野，不该被这条守卫拦。

const toolsDirectory = join(process.cwd(), 'src', 'tools');
const KNOWN_TOOL_NAMES = new Set<string>(AGENT_MCP_TOOL_NAMES);

/** 去掉注释：沿革年表里合法地记着大量已下线工具名，那是历史记录不是引用。 */
function stripComments(source: string): string {
    return source
        .replace(/\/\*[\s\S]*?\*\//g, '')
        .split('\n')
        .map((line) => {
            const idx = line.indexOf('//');
            return idx >= 0 ? line.slice(0, idx) : line;
        })
        .join('\n');
}

/**
 * 抽出所有会送到模型眼前的描述文本：`.describe(...)` 的实参，以及 `description = ...`。
 * 用括号计数而不是正则一把梭——describe 的实参经常是跨行的字符串拼接。
 */
function extractDescribeText(code: string): string {
    const chunks: string[] = [];

    for (const marker of ['.describe(']) {
        let cursor = 0;
        for (;;) {
            const start = code.indexOf(marker, cursor);
            if (start < 0) break;
            let depth = 0;
            let i = start + marker.length - 1;
            for (; i < code.length; i++) {
                if (code[i] === '(') depth++;
                else if (code[i] === ')') {
                    depth--;
                    if (depth === 0) break;
                }
            }
            chunks.push(code.slice(start, i + 1));
            cursor = i + 1;
        }
    }

    // `readonly description = '...' + '...';` —— 取到该语句结尾的分号。
    const descriptionAssignment = /description\s*=\s*([\s\S]*?);\s*\n/g;
    for (const match of code.matchAll(descriptionAssignment)) {
        chunks.push(match[1]);
    }

    return chunks.join('\n');
}

const productionToolFiles = readdirSync(toolsDirectory)
    .filter((name) => name.endsWith('.ts') && !name.endsWith('.spec.ts') && !name.endsWith('.test.ts'))
    .map((name) => join(toolsDirectory, name));

describe('describe 文本里引用的工具名都真实存在', () => {
    it.each(productionToolFiles)('%s', (file) => {
        const text = extractDescribeText(stripComments(readFileSync(file, 'utf8')));
        const referenced = new Set(text.match(/codrive(?:\.[a-z0-9_]+){2,}/g) ?? []);
        const unknown = [...referenced].filter((name) => !KNOWN_TOOL_NAMES.has(name));
        expect(unknown, `${file} 的 describe 里引用了目录中不存在的工具名`).toEqual([]);
    });
});
