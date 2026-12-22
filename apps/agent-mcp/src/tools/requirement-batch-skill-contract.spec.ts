import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
const skill = (name: string) => readFileSync(resolve(__dirname, `../../../abee-expert/${name}/SKILL.md`), 'utf8');
describe('批量需求 PRD 字段边界', () => {
    it('未识别项目用默认值，映射不唯一先确认，禁止猜测归属', () => {
        const text = skill('requirement-batch-create');
        expect(text).toContain('未识别到项目');
        expect(text).toContain('无法唯一匹配');
        expect(text).toContain('不得从当前页面项目、历史需求或其他条目推断');
    });
    it('共享编排按实际对象授权', () => {
        const text = skill('batch-create-execution');
        expect(text).not.toContain('这里固定填 `bug`');
        expect(text).toContain('建需求填 `requirement`');
    });
});

describe('批量建单跨入口合同', () => {
    it('共享规则覆盖入口、无空间、群身份和确认能力边界', () => {
        const text = skill('batch-create-execution');
        for (const rule of ['Web 悬浮窗、Lark 私聊、Lark 群聊', '群 ID 不是空间 ID', '以当前消息发送者', '确认能力不可用', 'codrive.space.list']) {
            expect(text).toContain(rule);
        }
        expect(text).not.toContain('你在主对话流里，系统按当前页面自动带上');
    });
    it('对象专属规则不再假定每个入口都有页面注入', () => {
        expect(skill('bug-batch-import')).not.toContain('空间归属由系统按当前页面自动带上');
        expect(skill('requirement-batch-create')).not.toContain('无页面上下文的第三方客户端');
    });
});

it('REQ-9756: both requirement and shared batch rules use P2 defaults', () => {
    expect(skill('requirement-batch-create')).toContain('后端缺省 P2');
    expect(skill('batch-create-execution')).toContain('整批默认 P2');
    expect(skill('requirement-batch-create')).not.toContain('后端缺省 P1');
});
