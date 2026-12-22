import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { App } from '@/app';
import { createHarnessClient } from './api';
import type { Catalog, Detail, Expert } from './types';

const version = 'a'.repeat(64), oldVersion = 'b'.repeat(64);
const source: Expert = {key:'codrive_abee',name:'Codrive Abee',version,active:true,originalPackage:true,model:'physical-abee',declaredModel:'abee',owner:'operator',skills:['xlsx-reading'],tools:['read_file','ask_user_input','legacy.blocked'],
    capabilities:{read:true,edit:true,publish:true,manage:true}, lifecycle:{state:'enabled',revision:1},
    publication:{version,revision:8,history:[{version,revision:8,actor:'operator',rollback:false,created_at:'2026-11-15T02:00:00Z'},{version:oldVersion,revision:7,actor:'operator',rollback:false,created_at:'2026-11-14T02:00:00Z'}]}};
const archived: Expert = {...source,key:'archived_expert',name:'归档专家',lifecycle:{state:'archived',revision:2}};
const catalog: Catalog = {experts:[source,{...source,version:oldVersion,active:false},archived],assistants:[]};
const detail: Detail = {expert:source.key,base_version:version,name:source.name!,model:source.model,tools:source.tools,active:true,prompt:'完整原 Prompt\n保留工具别名与业务规则。',capabilities:source.capabilities,
    packageEditor:{bindings:[{skill_id:'xlsx-reading',inject_prompt:true}],available:[{skill_id:'xlsx-reading',description:'只读 Excel 读取',files:[{path:'SKILL.md',bytes:8,sha256:'f'.repeat(64),content:'# Excel\n原规则'}]}],
        configuration:{key:source.key,models:['abee','review','inherit'],disabledTools:['legacy.blocked'],tools:source.tools,
            modelProfiles:[{name:'abee',display_name:'Abee Flash',physicalModel:'physical-abee',business:'gate-abee',rule:'abee-rule',parameters:{max_tokens:4096},thinking_level_config:{supported:true,allowed:['high','max'],default:'high'}},
                {name:'review',display_name:'需求审核 Flash',physicalModel:'physical-review',business:'gate-review',rule:'review-rule',parameters:{max_tokens:8192},thinking_level_config:{supported:true,allowed:['high'],default:'high'}}],
            values:{name:'Codrive Abee',description:'业务专家',modelName:'abee',thinkingLevel:'max',enabledTools:source.tools,children:[]}}}};
const me = {user:{id:'operator',name:'operator',accountLabel:'operator'},role:'member',moduleKeys:['harness'],membershipVersion:1};
function response(body: unknown, status = 200) { return new Response(JSON.stringify(body),{status,headers:{'content-type':'application/json'}}); }
function setup(options: {readonly?: boolean; deny?: boolean; failSubmit?: boolean; unpublished?: boolean; consoleRole?: 'viewer' | 'editor' | 'admin'} = {}) {
    const state = {saved:undefined as unknown, reads:0, drafts:0, submissions:0, login:0, activated:undefined as unknown, revoked:false, consoleRole:options.consoleRole};
    const fetcher = vi.fn(async (url: string, init?: RequestInit) => {
        const body = init?.body ? JSON.parse(String(init.body)) : undefined;
        if (url === '/api/console/me' && state.consoleRole === 'viewer') return response({data:{reason:'CONSOLE_ACCESS_DENIED'}},403);
        if (url.startsWith('/api/spaces?')) return response({code:200,data:{list:[],total:0}});
        if (url === '/api/console/me') return response({data:{...me,moduleKeys:options.deny || state.revoked ? [] : ['harness']}});
        if (url === '/api/console/harness/identity') return state.consoleRole ? response({data:{user:{id:'ordinary',name:'普通人员',accountLabel:'operator'},user_key:'operator',userId:'ordinary',harness_role:state.consoleRole}}) : response({},404);
        const path = url.replace('/api/ish/admin/api/','');
        if (state.revoked) return response({data:{reason:'MODULE_FORBIDDEN'},message:'未获该业务模块权限'},403);
        if (path === 'public-config') return response({selfServicePublications:true,trialEnabled:true});
        if (path === 'login') {state.login++; expect(body).toEqual({}); return response({username:'operator',role:options.readonly ? 'viewer' : 'editor',csrf:'synthetic-csrf'});}
        if (path === 'trial/threads') return response({threads:[],more:false});
        if (path === 'trial/uploads/config') return response({allowed_extensions:['.png'],max_file_size_mb:2,max_total_size_mb:10,max_files_per_message:5,max_text_chars_per_file:8000});
        if (path === 'catalog') return response(options.unpublished ? {...catalog,experts:[{...source,active:false,publication:undefined}]} : catalog);
        expect(init?.credentials).toBe('include');
        expect((init?.headers as Record<string,string>)['X-CSRF-Token']).toBe('synthetic-csrf');
        if (path === 'experts/read') {state.reads++; expect(body).toEqual({expert:source.key,baseVersion:version}); return response(options.readonly ? {...detail,capabilities:{read:true,edit:false}} : options.unpublished ? {...detail,active:false} : detail);}
        if (path === 'drafts/create') {state.drafts++; return response({id:'work-copy',revision:1,expert:source.key});}
        if (path === 'drafts/publish-live') {state.submissions++; state.saved = body; return options.failSubmit ? response({error:'ISH_EXPERT_PUBLICATION_CONFLICT'},409) : response({expert:source.key,version,publicationRevision:9,activated:true});}
        if (path === 'experts/activate') {state.activated=body;return response({expert:source.key,version:body.version,publicationRevision:9,activated:true});}
        throw new Error(`Unexpected request ${url}`);
    });
    vi.stubGlobal('fetch',fetcher);
    return {state,fetcher};
}
function LocationProbe() {const location=useLocation();return <span data-testid="location">{location.pathname}{location.search}{location.hash}</span>;}
function mount(path='/harness') {return render(<MemoryRouter initialEntries={[path]}><App/><LocationProbe/></MemoryRouter>);}
afterEach(() => vi.unstubAllGlobals());

describe('Harness Console migration', () => {
    it('opens an old trial bookmark in Console while preserving its selected space', async () => {
        vi.stubGlobal('ResizeObserver',class {observe(){} unobserve(){} disconnect(){}});
        setup();
        const search='?spaceId=17c767e4-b8a7-4aab-ae92-8c013cab560b';
        mount(`/harness${search}#trial-panel`);
        await waitFor(() => expect(screen.getByTestId('location').textContent).toBe(`/harness/trial${search}`));
        await screen.findByRole('textbox',{name:'发送给专家的消息'});
    });
    it.each(['#editor-panel','#history-panel','#binding-panel','#unknown-panel'])('returns legacy %s to the expert list without changing any configuration', async hash => {
        const {state}=setup(); mount(`/harness${hash}`);
        await screen.findByText('1 个专家');
        expect(screen.getByTestId('location').textContent).toBe('/harness');
        expect(state.drafts).toBe(0);expect(state.submissions).toBe(0);
    });
    it.each([['#skills-panel','skills'],['#mcp-panel','mcps'],['#access-panel','access']])('maps legacy %s without granting a viewer management access', async (hash,route) => {
        const {fetcher}=setup({consoleRole:'viewer'});mount(`/harness${hash}`);
        await screen.findByRole('heading',{name:'暂无访问权限'});
        expect(screen.getByTestId('location').textContent).toBe(`/harness/${route}`);
        expect(fetcher.mock.calls.every(([url])=>!url.includes('/api/skills/')&&!url.includes('/api/system-mcps/')&&!url.includes('/api/experts/access/'))).toBe(true);
    });
    it('keeps a legacy deep link in the existing SSO return URL when logged out', async () => {
        vi.stubGlobal('fetch',vi.fn(async()=>response({},401)));
        const path='/harness?spaceId=17c767e4-b8a7-4aab-ae92-8c013cab560b#trial-panel';
        mount(path);
        expect((await screen.findByRole('link',{name:'前往登录'})).getAttribute('href')).toBe(`/login?redirect=${encodeURIComponent('/console'+path)}`);
    });
    it('lists one row per expert, supports archive/search, and does not create a working copy when reading', async () => {
        const {state} = setup(); const user = userEvent.setup(); mount();
        await screen.findByText('1 个专家');
        expect(screen.queryByText('归档专家')).toBeNull();
        await user.click(screen.getByRole('checkbox',{name:'显示已归档'}));
        await user.click(screen.getByRole('button',{name:'筛选'}));
        expect(screen.getByText('2 个专家')).toBeTruthy();
        await user.type(screen.getByRole('textbox',{name:'搜索专家'}),'codrive');
        await user.click(screen.getByRole('button',{name:'筛选'}));
        expect(screen.getByText('1 个专家')).toBeTruthy();
        await user.click(screen.getByRole('link',{name:'配置专家'}));
        await screen.findByLabelText('专家名称');
        expect(state.reads).toBe(1); expect(state.drafts).toBe(0);
    });
    it('blocks unauthorized deep links before any ISH call', async () => {
        const {fetcher} = setup({deny:true}); mount('/harness/experts/codrive_abee');
        await screen.findByRole('heading',{name:'暂无访问权限'});
        expect(fetcher.mock.calls.every(([url]) => url === '/api/console/me' || url === '/api/console/harness/identity')).toBe(true);
    });
    it('keeps readonly Prompt and Skill file inspection usable without exposing edits', async () => {
        setup({readonly:true}); const user = userEvent.setup(); mount('/harness/experts/codrive_abee');
        await screen.findByLabelText('专家名称');
        expect(screen.queryByRole('button',{name:'提交配置'})).toBeNull();
        await user.click(screen.getByRole('tab',{name:'Prompt'}));
        expect((screen.getByRole('textbox',{name:'源 Prompt'}) as HTMLTextAreaElement).readOnly).toBe(true);
        await user.click(screen.getByRole('tab',{name:'Skill'}));
        await user.click(screen.getByRole('button',{name:'查看文件（1）'}));
        expect(screen.getByText('# Excel 原规则')).toBeTruthy();
        expect((screen.getByRole('checkbox',{name:'xlsx-reading'}) as HTMLInputElement).disabled).toBe(true);
    });
    it('submits one full original configuration including model reset, disabled grants and Skill bindings', async () => {
        const {state} = setup(); const user = userEvent.setup(); mount('/harness/experts/codrive_abee');
        await screen.findByLabelText('专家名称');
        await user.click(screen.getByRole('combobox',{name:'专家模型'}));
        await user.click(await screen.findByRole('option',{name:'需求审核 Flash'}));
        await user.click(screen.getByRole('tab',{name:'Prompt'}));
        await user.type(screen.getByRole('textbox',{name:'源 Prompt'}),'\n追加配置');
        await user.click(screen.getByRole('button',{name:'提交配置'}));
        await waitFor(() => expect(state.submissions).toBe(1));
        expect(state.drafts).toBe(1);
        expect(state.saved).toEqual({id:'work-copy',revision:1,publicationRevision:8,prompt:detail.prompt+'\n追加配置',configuration:{...detail.packageEditor!.configuration.values,modelName:'review',thinkingLevel:''},skillBindings:detail.packageEditor!.bindings});
        await screen.findByRole('status');
    });
    it('preserves input and working revision on conflicts; retries do not allocate more copies', async () => {
        const {state} = setup({failSubmit:true}); const user = userEvent.setup(); mount('/harness/experts/codrive_abee?tab=prompt');
        const input = await screen.findByRole('textbox',{name:'源 Prompt'}); await user.type(input,'保留修改');
        await user.click(screen.getByRole('button',{name:'提交配置'}));
        await screen.findByRole('alert'); expect((input as HTMLTextAreaElement).value).toBe(detail.prompt+'保留修改');
        await user.click(screen.getByRole('button',{name:'提交配置'}));
        await waitFor(() => expect(state.submissions).toBe(2)); expect(state.drafts).toBe(1);
    });
    it('requires confirmation to leave unsaved input and can continue editing', async () => {
        setup(); const user=userEvent.setup(); mount('/harness/experts/codrive_abee?tab=prompt');
        await user.type(await screen.findByRole('textbox',{name:'源 Prompt'}),'未提交');
        await user.click(screen.getByRole('button',{name:'返回列表'}));
        await screen.findByRole('dialog',{name:'放弃未保存的修改？'});
        await user.click(screen.getByRole('button',{name:'继续填写'}));
        expect((screen.getByRole('textbox',{name:'源 Prompt'}) as HTMLTextAreaElement).value).toContain('未提交');
        await user.click(screen.getByRole('button',{name:'返回列表'}));
        await user.click(screen.getByRole('button',{name:'放弃修改'}));
        await screen.findByText('1 个专家');
    });
    it('confirms a rollback and reuses the original publication revision contract', async () => {
        const {state} = setup(); const user = userEvent.setup(); mount('/harness/experts/codrive_abee?tab=history');
        const buttons = await screen.findAllByRole('button',{name:'回退到此版本'});
        await user.click(buttons[1]);
        const dialog = await screen.findByRole('dialog',{name:'回退专家版本'});
        expect(state.activated).toBeUndefined();
        await user.click(within(dialog).getByRole('button',{name:'确认回退'}));
        await waitFor(() => expect(state.activated).toEqual({expert:source.key,version:oldVersion,revision:8,rollback:true}));
    });
    it('rechecks Console permission after a denied management request', async () => {
        const {state} = setup(); const user = userEvent.setup(); mount();
        await screen.findByText('1 个专家'); state.revoked=true;
        await user.click(screen.getByRole('button',{name:'刷新专家'}));
        await screen.findByRole('heading',{name:'暂无访问权限'});
        expect(screen.queryByText('1 个专家')).toBeNull();
    });
});

it('renews the ISH session on an explicit retry after expiry without storing CSRF', async () => {
    let logins=0, expired=true;
    vi.stubGlobal('fetch',vi.fn(async (url:string) => {
        if (url.endsWith('/public-config')) return response({selfServicePublications:true,trialEnabled:true});
        if (url.endsWith('/login')) return response({username:'operator',role:'editor',csrf:`csrf-${++logins}`});
        if (expired) {expired=false; return response({error:'ISH_ADMIN_SESSION_DENIED'},401);}
        return response(catalog);
    }));
    const client=createHarnessClient();
    await expect(client.catalog()).rejects.toMatchObject({status:401});
    expect((await client.catalog()).experts.length).toBe(3);
    expect(logins).toBe(2);
    expect(sessionStorage.getItem('ish-admin-csrf')).toBeNull();
});


it('lets an ordinary Codrive user open published expert trials without Console administration', async () => {
    vi.stubGlobal('ResizeObserver',class {observe(){} disconnect(){}});
    setup({consoleRole:'viewer'}); mount('/harness');
    await screen.findByRole('heading',{name:'开始与专家对话'});
    expect(screen.queryByRole('link',{name:'人员权限'})).toBeNull();
    expect(screen.queryByRole('link',{name:'操作记录'})).toBeNull();
    expect(screen.getByRole('combobox',{name:'对话空间'}).textContent).toContain('不限定空间');
});
it('denies ordinary users a configuration deep link without loading the private Prompt', async () => {
    const {fetcher}=setup({consoleRole:'viewer'}); mount('/harness/experts/codrive_abee');
    await screen.findByRole('heading',{name:'暂无访问权限'});
    expect(fetcher.mock.calls.some(([url])=>url.endsWith('/experts/read'))).toBe(false);
});
it('removes configuration controls when the live Console module grant is revoked', async () => {
    const {state}=setup({consoleRole:'editor'}); mount('/harness/experts/codrive_abee');
    await screen.findByLabelText('专家名称');
    state.consoleRole='viewer';
    await act(async()=>window.dispatchEvent(new Event('focus')));
    await screen.findByRole('heading',{name:'暂无访问权限'});
    expect(screen.queryByLabelText('专家名称')).toBeNull();
});

it('enables an imported source at its exact version without manufacturing a new draft', async () => {
    const {state} = setup({unpublished:true}), user = userEvent.setup();
    mount('/harness/experts/codrive_abee');
    await user.click(await screen.findByRole('button', {name:'启用此版本'}));
    await user.click(screen.getByRole('button', {name:'确认启用'}));
    await waitFor(() => expect(state.activated).toEqual({expert:source.key, version, revision:0, rollback:false}));
    expect(state.drafts).toBe(0);
    expect(state.submissions).toBe(0);
});
