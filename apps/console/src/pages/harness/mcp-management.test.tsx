import {afterEach, expect, it, vi} from 'vitest';
import {fireEvent, render, screen, waitFor, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {MemoryRouter} from 'react-router-dom';
import {App} from '@/app';
import type {McpConfiguration} from './mcp-service-dialog';

const configuration: McpConfiguration = {key:'fixture',display_name:'内部检索',endpoint:'https://mcp.example/mcp',transport:'streamable-http',status:'active',auth_mode:'header_inject',headers_template:{Authorization:'Bearer ${x-limen-codrive-token}'},catalog_headers_template:{Authorization:'[已配置，保持不变]'},call_context:{mode:'_meta',template:{space:'${x-limen-codrive-space-id}'}}};
const response = (body: unknown, status = 200) => new Response(JSON.stringify(body),{status,headers:{'Content-Type':'application/json'}});
function fixture({existing=false, conflict=false, role='editor', holdSave=false}: {existing?: boolean; conflict?: boolean; role?: 'editor' | 'viewer'; holdSave?: boolean} = {}) {
    let saved = existing ? {configuration: structuredClone(configuration), revision:'1', archived:false} : undefined;
    let release: (() => void) | undefined;
    const calls: {path: string; body: Record<string, unknown>}[] = [];
    vi.stubGlobal('fetch',vi.fn(async (url: string, init?: RequestInit) => {
        if(url === '/api/console/me') return response({data:{user:{id:'operator',name:'operator',accountLabel:'operator'},role:'member',moduleKeys: role === 'viewer' ? [] : ['harness'],membershipVersion:1}});
        if(url === '/api/console/harness/identity') return response({data:{user:{id:'operator',name:'operator',accountLabel:'operator'},user_key:'operator',userId:'operator',harness_role:role}});
        const path = url.replace('/api/ish/admin/api/',''), body = init?.body ? JSON.parse(String(init.body)) : {};
        calls.push({path,body});
        if(path === 'login') return response({username:'operator',role,csrf:'fixture-csrf'});
        if(path === 'public-config') return response({systemMcpsEnabled:true,selfServicePublications:true,trialEnabled:true});
        if(path === 'catalog') return response({experts:[],assistants:[]});
        expect(init?.credentials).toBe('include');
        expect((init?.headers as Record<string,string>)['X-CSRF-Token']).toBe('fixture-csrf');
        if(path === 'system-mcps/list') return response({management:{authenticationModes:['none','header_inject']},servers:saved ? [{key:saved.configuration.key,display_name:saved.configuration.display_name,revision:saved.revision,archived:saved.archived,status:saved.configuration.status,managed:true,health:'healthy',active_count:1,last_synced_at:null,updated_by:'operator'}] : []});
        if(path === 'system-mcps/read') return response({...saved,key:saved?.configuration.key,tools:[{status:'active',public_name:'mcp_fixture_read',tool:{name:'record.read',description:'原工具说明',inputSchema:{type:'object'}}}]});
        if(path === 'system-mcps/sync') return response({outcome:'ok',diff:{added:['record.read'],updated:[],removed:[]}});
        if(path === 'system-mcps/save') {
            if(holdSave) await new Promise<void>(resolve => {release=resolve;});
            if(conflict) return response({error:'ISH_MCP_REVISION_CONFLICT'},409);
            saved = {configuration:body.configuration as McpConfiguration, revision:String(Number(body.revision)+1),archived:false};
            return response({key:saved.configuration.key,revision:saved.revision});
        }
        if(path === 'system-mcps/archive') {saved = {...saved!,revision:String(Number(saved!.revision)+1),archived:Boolean(body.archived)}; return response({key:saved.configuration.key,revision:saved.revision,archived:saved.archived});}
        throw new Error(`unexpected fixture request ${path}`);
    }));
    render(<MemoryRouter initialEntries={['/harness/mcps']}><App/></MemoryRouter>);
    return {calls, resume: () => release?.()};
}
afterEach(() => vi.unstubAllGlobals());

it('creates a service with a real save request, then discovers tools and preserves their raw identity', async () => {
    const state=fixture(), user=userEvent.setup();
    await user.click(await screen.findByRole('button',{name:'新增 MCP'}));
    const dialog=await screen.findByRole('dialog',{name:'新增 MCP 服务'});
    await user.type(within(dialog).getByLabelText('服务标识'),'docs');
    await user.type(within(dialog).getByLabelText('服务名称'),'文档检索');
    await user.type(within(dialog).getByLabelText('MCP 地址'),'https://docs.example/mcp');
    await user.click(within(dialog).getByRole('button',{name:'保存服务'}));
    await screen.findByRole('cell',{name:'文档检索'});
    const save=state.calls.find(call=>call.path==='system-mcps/save')!;
    expect(save.body).toEqual({revision:'0',configuration:{key:'docs',display_name:'文档检索',endpoint:'https://docs.example/mcp',transport:'streamable-http',status:'active',auth_mode:'none',headers_template:{},catalog_headers_template:{},call_context:{mode:'_meta',template:{}}}});
    await user.click(screen.getByRole('button',{name:'同步目录'}));
    await screen.findByText(/同步成功：新增 1/);
    await user.click(screen.getByRole('button',{name:'查看工具'}));
    await user.click(await screen.findByRole('button',{name:'record.read · 可用'}));
    await screen.findByText('原工具说明');
    expect(screen.getByText('专家中名称：mcp_fixture_read')).toBeTruthy();
    expect(state.calls.find(call=>call.path==='system-mcps/sync')?.body).toEqual({key:'docs'});
});

it('retains all editor values and secret markers after a revision conflict', async () => {
    const state=fixture({existing:true,conflict:true}), user=userEvent.setup();
    await user.click(await screen.findByRole('button',{name:'编辑服务'}));
    const dialog=await screen.findByRole('dialog',{name:'编辑 MCP 服务'});
    expect((within(dialog).getByLabelText('服务标识') as HTMLInputElement).disabled).toBe(true);
    expect((within(dialog).getByLabelText('目录同步认证头') as HTMLTextAreaElement).value).toBe(JSON.stringify(configuration.catalog_headers_template,null,2));
    await user.clear(within(dialog).getByLabelText('服务名称')); await user.type(within(dialog).getByLabelText('服务名称'),'修改后的服务');
    await user.click(within(dialog).getByRole('button',{name:'保存服务'}));
    await within(dialog).findByText(/服务配置已变化/);
    expect((within(dialog).getByLabelText('服务名称') as HTMLInputElement).value).toBe('修改后的服务');
    const sent=state.calls.find(call=>call.path==='system-mcps/save')!.body.configuration as McpConfiguration;
    expect(sent.catalog_headers_template).toEqual(configuration.catalog_headers_template);
    expect(sent.headers_template).toEqual(configuration.headers_template);
    expect(sent.call_context).toEqual(configuration.call_context);
});

it('validates JSON before saving and prevents duplicate submission while a save is in flight', async () => {
    const state=fixture({existing:true,holdSave:true}), user=userEvent.setup();
    await user.click(await screen.findByRole('button',{name:'编辑服务'}));
    const dialog=await screen.findByRole('dialog',{name:'编辑 MCP 服务'}), context=within(dialog).getByLabelText('调用上下文模板');
    fireEvent.change(context,{target:{value:'[]'}});
    await user.click(within(dialog).getByRole('button',{name:'保存服务'}));
    await within(dialog).findByText(/调用上下文必须/);
    expect(state.calls.some(call=>call.path==='system-mcps/save')).toBe(false);
    fireEvent.change(context,{target:{value:'{}'}});
    await user.dblClick(within(dialog).getByRole('button',{name:'保存服务'}));
    await waitFor(() => expect(state.calls.filter(call=>call.path==='system-mcps/save')).toHaveLength(1));
    expect((within(dialog).getByRole('button',{name:'保存中…'}) as HTMLButtonElement).disabled).toBe(true);
    state.resume(); await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
});

it('archives and restores using the latest service revision, with a visible server receipt', async () => {
    const state=fixture({existing:true}), user=userEvent.setup();
    await user.click(await screen.findByRole('button',{name:'归档服务'}));
    await user.click(await screen.findByRole('button',{name:'恢复服务'}));
    await screen.findByRole('button',{name:'归档服务'});
    expect(state.calls.filter(call=>call.path==='system-mcps/archive').map(call=>call.body)).toEqual([{key:'fixture',revision:'1',archived:true},{key:'fixture',revision:'2',archived:false}]);
});

it('keeps viewer access on trial and does not request private MCP configuration', async () => {
    const state=fixture({role:'viewer'});
    await screen.findByRole('heading',{name:'暂无访问权限'});
    expect(state.calls.some(call=>call.path.startsWith('system-mcps/'))).toBe(false);
});
