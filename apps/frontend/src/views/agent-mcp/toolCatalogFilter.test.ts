import { describe, expect, it } from 'vitest';
import type { AgentMcpToolItem } from '@/api/agentMcpCatalogApi';
import { filterTools } from './ToolCatalogTab';

const tools: AgentMcpToolItem[] = [
    { name: 'codrive.requirement.list', title: '需求 · 查询列表', description: '按条件查询需求', kind: 'read', requires_confirmation: false, inputs: [] },
    { name: 'codrive.bug.save', title: 'Bug · 保存', description: '新建或更新 Bug', kind: 'write', requires_confirmation: true, inputs: [], domain: 'Bug' },
    { name: 'codrive.user.me', title: '用户 · 读取当前用户', description: '读取当前登录用户', kind: 'read', requires_confirmation: false, inputs: [] },
];

describe('tool catalog filter', () => {
    it('combines keyword and permission filters', () => {
        expect(filterTools(tools, '', 'all')).toHaveLength(3);
        expect(filterTools(tools, '', 'write').map((tool) => tool.name)).toEqual(['codrive.bug.save']);
        expect(filterTools(tools, 'bug', 'read')).toEqual([]);
        expect(filterTools(tools, 'bug', 'write').map((tool) => tool.name)).toEqual(['codrive.bug.save']);
    });

    it('matches name, title, description and domain case-insensitively', () => {
        expect(filterTools(tools, 'REQUIREMENT', 'all').map((tool) => tool.name)).toEqual(['codrive.requirement.list']);
        expect(filterTools(tools, '当前用户', 'all').map((tool) => tool.name)).toEqual(['codrive.user.me']);
        expect(filterTools(tools, 'Bug', 'all').map((tool) => tool.name)).toEqual(['codrive.bug.save']);
    });

    it('keeps the server order instead of re-ranking by relevance', () => {
        expect(filterTools(tools, 'codrive', 'all').map((tool) => tool.name)).toEqual(tools.map((tool) => tool.name));
    });

    it('returns nothing when the keyword matches no tool', () => {
        expect(filterTools(tools, '不存在的工具', 'all')).toEqual([]);
    });
});
