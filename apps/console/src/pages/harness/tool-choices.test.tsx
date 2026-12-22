import { describe, expect, it, vi } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { ToolChoices } from './editor';
import type { ToolDetail } from './types';

const details: ToolDetail[] = [
    {name:'ask_user_input',group:'builtin',description:'向用户提问或请其确认，并等待回复',available:true},
    {name:'view_media',group:'builtin',description:'查看图片并用于分析',available:false,reason:'本环境未开启图片功能'},
    {name:'write_file',group:'builtin',description:'写出文件',available:false,reason:'本环境未开启原文件功能'},
    {name:'summarize_todo_pages',group:'business',description:'按群待办规则汇总分页查询结果（Abee）',available:true},
    {name:'mcp_codrive_bug_search',group:'mcp',service:{key:'codriver_agent_mcp',name:'Codrive'},description:'查询 Bug',available:true},
    {name:'mcp_docs_read',group:'mcp',service:{key:'docs',name:'Docs'},description:'读取文档',available:true},
];
const tools = details.map(item => item.name);
const box = (name: string) => screen.getByRole('checkbox',{name: new RegExp(`^${name}`)}) as HTMLInputElement;

describe('expert tool choices', () => {
    it('groups built-in, business and each MCP service with descriptions and selected counts', () => {
        render(<ToolChoices locked={false} title="专家工具" tools={tools} details={details} selected={['mcp_codrive_bug_search']} disabled={[]} onChange={() => {}}/>);
        for (const title of ['通用内置工具','业务内置工具（Abee）','MCP · Codrive','MCP · Docs']) expect(screen.getByRole('region',{name:title})).toBeTruthy();
        expect(within(screen.getByRole('region',{name:'MCP · Codrive'})).getByText('已选 1 / 1')).toBeTruthy();
        expect(screen.getByText('查询 Bug')).toBeTruthy();
    });

    it('shows why a tool is unavailable, blocks new selection and still allows clearing an existing one', async () => {
        const onChange = vi.fn();
        render(<ToolChoices locked={false} title="专家工具" tools={tools} details={details} selected={['view_media']} disabled={[]} onChange={onChange}/>);
        expect(screen.getByText('本环境未开启原文件功能')).toBeTruthy();
        expect(box('write_file').disabled).toBe(true);
        expect(box('view_media').disabled).toBe(false);
        await userEvent.click(box('view_media'));
        expect(onChange).toHaveBeenLastCalledWith([]);
        await userEvent.click(box('ask_user_input'));
        expect(onChange).toHaveBeenLastCalledWith(['view_media','ask_user_input']);
    });

    it('filters by name or description', async () => {
        render(<ToolChoices locked={false} title="专家工具" tools={tools} details={details} selected={[]} disabled={[]} onChange={() => {}}/>);
        await userEvent.type(screen.getByRole('textbox',{name:'搜索专家工具'}),'文档');
        expect(screen.queryByRole('checkbox',{name:/^mcp_codrive_bug_search/})).toBeNull();
        expect(box('mcp_docs_read')).toBeTruthy();
    });

    it('keeps the original flat list when ISH sends no grouping', () => {
        render(<ToolChoices locked={false} title="专家工具" tools={['read_file','legacy.blocked']} selected={[]} disabled={['legacy.blocked']} onChange={() => {}}/>);
        expect(screen.queryByRole('textbox')).toBeNull();
        expect(box('legacy.blocked').disabled).toBe(true);
        expect(screen.getByText(/原包安全策略/)).toBeTruthy();
    });
});
