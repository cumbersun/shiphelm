import { describe, expect, it, vi } from 'vitest';
import type { AgentEntityListItem } from '@/api/codriveAgentTypes';
import {
    linkifyEntityCodesInMarkdown,
    stripEntityMarkdownLinks,
} from './activityAbeeEntityLinks';

vi.mock('@/api/bugApi', () => ({ fetchBugs: vi.fn() }));
vi.mock('@/api/queryApi', () => ({ aiQuery: vi.fn() }));

const bugEntity = (code: string, id: string): AgentEntityListItem => ({
    type: 'bug',
    id,
    title: '登录失败',
    subtitle: code,
    routeKey: 'bug_detail',
});

const reqEntity = (code: string, id: string): AgentEntityListItem => ({
    type: 'requirement',
    id,
    title: '支付重构',
    subtitle: code,
    routeKey: 'requirement_detail',
});

describe('linkifyEntityCodesInMarkdown', () => {
    it('rewrites bare BUG-/REQ- codes into internal markdown links', () => {
        const entities = new Map([
            ['BUG-2700', bugEntity('BUG-2700', 'bug-uuid-1')],
            ['REQ-2464', reqEntity('REQ-2464', 'req-uuid-1')],
        ]);
        const out = linkifyEntityCodesInMarkdown(
            'Bug 已创建成功\n- 编号: BUG-2700\n关联 REQ-2464',
            entities,
        );
        expect(out).toContain('[BUG-2700](/project-space/bugs/bug-uuid-1)');
        expect(out).toMatch(/\[REQ-2464\]\(\/project-space\/requirements-v2\?requirementId=req-uuid-1\)/);
    });

    it('does not rewrite codes that lack a resolved entity', () => {
        expect(linkifyEntityCodesInMarkdown('编号: BUG-9999', new Map())).toBe('编号: BUG-9999');
    });

    it('skips codes already inside markdown links or code spans', () => {
        const entities = new Map([['BUG-1', bugEntity('BUG-1', 'id-1')]]);
        expect(linkifyEntityCodesInMarkdown('[BUG-1](/already)', entities)).toBe('[BUG-1](/already)');
        expect(linkifyEntityCodesInMarkdown('代码里写 `BUG-1` 不要链', entities)).toBe('代码里写 `BUG-1` 不要链');
        expect(linkifyEntityCodesInMarkdown('```\nBUG-1\n```', entities)).toBe('```\nBUG-1\n```');
    });
});

describe('stripEntityMarkdownLinks', () => {
    it('unwraps entity markdown links for persist-match comparison', () => {
        expect(stripEntityMarkdownLinks(
            '编号: [BUG-2700](/project-space/bugs/uuid)\n[REQ-1](/project-space/requirements-v2?requirementId=x)',
        )).toBe('编号: BUG-2700\nREQ-1');
    });
});
