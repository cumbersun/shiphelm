import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';

const root = join(process.cwd(), '..', 'abee-expert');
const roles = ['group-todo/extract', 'group-todo/review', 'daily-summary', 'daily-summary/ordinary'];

describe('后台证据专家可实际读取二进制资源', () => {
    for (const role of roles) {
        it(`${role} 可读文本、表格和图片，仍禁止业务写工具`, () => {
            const { config } = JSON.parse(readFileSync(join(root, role, 'expert.json'), 'utf8'));
            expect(config.enabled_tools).toEqual(expect.arrayContaining(['read_file', 'bash', 'view_media']));
            const business = config.enabled_tools.filter((tool: string) => tool.startsWith('mcp__'));
            expect(business.filter((tool: string) => /_(save|delete|create|update|complete|batch_grant)$/.test(tool))).toEqual([]);
            const prompt = readFileSync(join(root, role, 'system_prompt.md'), 'utf8');
            expect(prompt).toContain('abee-evidence-reading');
            expect(prompt).not.toMatch(/\/(?:mnt|workspace|Users|home)\//);
        });
    }
});

describe('TODO 范围与执行前置条件分开编码', () => {
    for (const role of ['extract', 'review']) {
        it(`${role} 的提示词和 Skill 保持同一字段语义`, () => {
            for (const file of ['system_prompt.md', 'SKILL.md']) {
                const contract = readFileSync(join(root, 'group-todo', role, file), 'utf8');
                expect(contract).toContain('范围约束不写入 condition_text');
                expect(contract).toContain('Web不纳入');
                expect(contract).toContain('审批通过后');
            }
        });
    }
});
