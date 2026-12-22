import { afterEach, expect, it, vi } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { App } from '@/app';
import type { Catalog, Detail, Expert, OwnedDraft } from './types';

const version = 'a'.repeat(64), candidate = 'b'.repeat(64), digest = 'c'.repeat(64), updated = 'd'.repeat(64);
const id = '11111111-1111-4111-8111-111111111111';
const expert: Expert = {key:'codrive_abee',name:'Abee',version,active:true,model:'flash',originalPackage:true,owner:'operator',skills:['original-skill'],tools:['read_file'],capabilities:{read:true,edit:true,publish:true,manage:true,delete:true},publication:{version,revision:8}};
const detail: Detail = {expert:expert.key,base_version:version,name:'Abee',model:'flash',tools:['read_file'],active:true,prompt:'原 Prompt',capabilities:expert.capabilities,
    packageEditor:{bindings:[{skill_id:'original-skill',inject_prompt:true}],available:[],configuration:{key:expert.key,models:['flash'],tools:['read_file'],disabledTools:[],values:{name:'Abee',description:'原描述',modelName:'flash',enabledTools:['read_file'],children:[]}}}};
const skill = {id:'original-skill',description:'原资源',version,revision:3,archived:false,owner:'operator',currentVersion:version,files:[{path:'SKILL.md',size:10,is_text:true},{path:'references/notes.txt',size:6,is_text:true}],versions:[{version,created_by:'operator',created_at:'2026-11-16T01:00:00Z'}],capabilities:{edit:true,manage:true,delete:true},hasApiExecution:false};
const plan = {id:skill.id,version:updated,revision:3,previewDigest:digest,changes:{added:[],removed:[],unchanged:['SKILL.md'],changed:['references/notes.txt']},unchanged:false,publishedExpertsChanged:false};
const report = {key:expert.key,name:'Abee',action:'new_candidate',previewDigest:digest,packageDigest:updated,disabledTools:['legacy.blocked'],removedChildren:[],changes:{added:[],changed:['expert.json'],removed:[],unchanged:[]},dependencies:{models:['flash'],tools:['read_file'],skills:['original-skill']},files:[{path:'expert.json',sha256:updated}],bindings:[{consumer:'expert',tools:{added:[],removed:[]}}],ignored:[],wrapper:null};
function response(body: unknown, status = 200) {return new Response(JSON.stringify(body),{status,headers:{'content-type':'application/json'}});}
function setup(options: {role?: 'admin' | 'editor' | 'viewer'; bound?: boolean; importConflict?: boolean; skillConflict?: boolean} = {}) {
    const role = options.role ?? 'admin';
    const catalog: Catalog = {experts:[structuredClone(expert)],assistants:[]};
    const state = {calls:[] as {path:string;body:Record<string,unknown>}[],draft:undefined as OwnedDraft | undefined,skillContent:'原资源正文',skillSaved:false,policyRevision:4};
    const fetcher = vi.fn(async (url: string, init?: RequestInit) => {
        if (url === '/api/console/me') return response({data:{user:{id:'operator',name:'operator',accountLabel:'operator'},role:role === 'admin' ? 'admin' : 'member',moduleKeys:['harness'],membershipVersion:1}});
        if (url === '/api/console/harness/identity') return response({data:{user:{id:'operator',name:'operator',accountLabel:'operator'},user_key:'operator',userId:'operator',harness_role:role}});
        const path = url.replace('/api/ish/admin/api/',''), body = init?.body ? JSON.parse(String(init.body)) : {};
        state.calls.push({path,body});
        if (path === 'public-config') return response({selfServicePublications:true,trialEnabled:true,skillsEnabled:true,systemMcpsEnabled:true,copyEnabled:true,importEnabled:true,exportEnabled:true,lifecycleEnabled:true});
        if (path === 'login') return response({username:'operator',role,csrf:'fixture-csrf'});
        if (path === 'catalog') return response(catalog);
        expect(init?.credentials).toBe('include');
        expect((init?.headers as Record<string,string>)['X-CSRF-Token']).toBe('fixture-csrf');
        if (path === 'experts/create' || path === 'experts/copy') {
            const key = String(body.key);
            state.draft={id,revision:1,expert:key,base_version:candidate,prompt:path.endsWith('copy') ? detail.prompt : body.prompt,packageEditor:detail.packageEditor};
            catalog.experts.push({...expert,key,name:body.name,version:candidate,active:false,publication:{revision:0}});
            return response(state.draft);
        }
        if (path === 'experts/read') return response({...detail,expert:body.expert,base_version:body.baseVersion,active:body.baseVersion === version});
        if (path === 'drafts/read') return response(state.draft);
        if (path === 'drafts/create') {state.draft={id,revision:1,expert:expert.key,base_version:version,prompt:detail.prompt,packageEditor:detail.packageEditor}; return response(state.draft);}
        if (path === 'drafts/publish-live') return response({expert:body.id === id ? state.draft?.expert : expert.key,version:updated,publicationRevision:1,activated:true});
        if (path === 'imports/preview') return response(report);
        if (path === 'imports/commit') return options.importConflict ? response({error:'ISH_IMPORT_PREVIEW_STALE'},409) : response({unchanged:true,activated:false});
        if (path === 'experts/lifecycle') return response({expert:expert.key,state:'enabled',revision:6,references:{routes:options.bound ? ['abee'] : [],configured:[],drafts:['unapplied']},history:[]});
        if (path === 'experts/lifecycle/change') return response({expert:expert.key,state:body.state,revision:7});
        if (path === 'experts/access/read') return response({key:expert.key,owner:'operator',revision:state.policyRevision,editors:[],viewers:[],capabilities:expert.capabilities});
        if (path === 'experts/access/save') return response({...body,revision:++state.policyRevision});
        if (path === 'system-mcps/list') return response({servers:[{key:'codriver_agent_mcp',revision:'2',health:'healthy',active_count:1,total_count:2,last_synced_at:null,updated_by:'operator'}]});
        if (path === 'system-mcps/read') return response({key:'codriver_agent_mcp',revision:'2',tools:[{status:'active',tool:{name:'mcp_codrive_abee_todos',description:'原查询契约',inputSchema:{type:'object',required:['group_id']}}},{status:'retired',tool:{name:'legacy.tool.name',inputSchema:{type:'object'}}}]});
        if (path === 'system-mcps/sync') return response({outcome:'failed',revision:'3'});
        if (path === 'skills/list') return response({items:[skill],nextAfter:null});
        if (path === 'skills/read') return response({...skill,version:state.skillSaved ? updated : version,currentVersion:state.skillSaved ? updated : version,revision:state.skillSaved ? 4 : 3});
        if (path === 'skills/file') return response({content:body.path === 'SKILL.md' ? '# 原 Skill' : state.skillContent});
        if (path === 'skills/preview') return response(plan);
        if (path === 'skills/commit') {
            if (options.skillConflict) return response({error:'ISH_SKILL_PREVIEW_STALE'},409);
            state.skillContent=body.content; state.skillSaved=true; return response({id:skill.id,version:updated,revision:4,unchanged:false});
        }
        if (path === 'skills/applyPreview') return response({...plan,expert:expert.key,draftId:id,draftRevision:1,injectPrompt:true,addedTools:['read_file'],sharedChildren:[]});
        if (path === 'skills/apply') {state.draft={id,revision:2,expert:expert.key,base_version:candidate,prompt:detail.prompt,packageEditor:detail.packageEditor}; catalog.experts.push({...expert,version:candidate,active:false}); return response(state.draft);}
        throw new Error(`Unexpected fixture request: ${path}`);
    });
    vi.stubGlobal('fetch',fetcher);
    return state;
}
function mount(path='/harness') {render(<MemoryRouter initialEntries={[path]}><App/></MemoryRouter>);}
afterEach(() => vi.unstubAllGlobals());

it('creates an owned candidate and submits the same server draft without creating another copy', async () => {
    const state=setup(), user=userEvent.setup(); mount();
    await user.click(await screen.findByRole('button',{name:'新建专家'}));
    const dialog=screen.getByRole('dialog',{name:'新建文本专家'});
    await user.type(within(dialog).getByLabelText('专家标识'),'new_expert');
    await user.type(within(dialog).getByLabelText('新专家名称'),'新专家');
    await user.type(within(dialog).getByLabelText('新专家 Prompt'),'只读业务 Prompt');
    await user.click(within(dialog).getByRole('button',{name:'创建专家'}));
    await screen.findByRole('textbox',{name:'专家名称'});
    await user.click(screen.getByRole('button',{name:'提交配置'}));
    await waitFor(() => expect(state.calls.filter(call=>call.path==='drafts/publish-live')).toHaveLength(1));
    expect(state.calls.find(call=>call.path==='experts/create')?.body).toMatchObject({expert:expert.key,baseVersion:version,key:'new_expert',name:'新专家',prompt:'只读业务 Prompt'});
    expect(state.calls.filter(call=>call.path==='drafts/create')).toHaveLength(0);
    expect(state.calls.find(call=>call.path==='drafts/publish-live')?.body).toMatchObject({id,revision:1,publicationRevision:0,prompt:'只读业务 Prompt',skillBindings:detail.packageEditor!.bindings});
});

it('copies the exact source version without resending or replacing Prompt and tool definitions', async () => {
    const state=setup(), user=userEvent.setup(); mount();
    await user.click(await screen.findByRole('button',{name:'Abee的更多操作'}));
    await user.click(screen.getByRole('menuitem',{name:'复制专家'}));
    await user.type(screen.getByLabelText('专家标识'),'copy_expert');
    await user.click(screen.getByRole('button',{name:'创建副本'}));
    await screen.findByRole('textbox',{name:'专家名称'});
    expect(state.calls.find(call=>call.path==='experts/copy')?.body).toEqual({baseVersion:version,expert:expert.key,key:'copy_expert',name:'Abee 副本'});
});

it('replays the exact ZIP and public Skill preview digest, then stops after an uncertain commit', async () => {
    const state=setup({importConflict:true}), user=userEvent.setup(); mount('/harness/imports');
    await user.upload(await screen.findByLabelText('专家原包 ZIP'),new File(['original zip'],'expert.zip',{type:'application/zip'}));
    await user.upload(screen.getByLabelText('公共 Skill 原包'),new File(['skill zip'],'original-skill.zip',{type:'application/zip'}));
    await user.click(screen.getByRole('button',{name:'预检原包'}));
    await screen.findByRole('region',{name:'原包预检结果'});
    expect(state.calls.some(call=>call.path==='imports/commit')).toBe(false);
    await user.click(screen.getByRole('checkbox',{name:'已核对文件、模型与工具绑定差异'}));
    await user.click(screen.getByRole('button',{name:'确认导入候选'}));
    await screen.findByRole('alert');
    const preview=state.calls.find(call=>call.path==='imports/preview')!;
    expect(state.calls.find(call=>call.path==='imports/commit')?.body).toEqual({...preview.body,previewDigest:digest,confirm:true});
    expect(preview.body.skillZips).toEqual([{skillId:'original-skill',zipBase64:btoa('skill zip')}]);
    expect(screen.queryByRole('button',{name:'确认导入候选'})).toBeNull();
    expect(state.calls.filter(call=>call.path==='imports/commit')).toHaveLength(1);
});

it('allows leaving after an unchanged import receipt and protects a newly selected ZIP again', async () => {
    const state=setup(), user=userEvent.setup(); mount('/harness/imports');
    const upload=await screen.findByLabelText('专家原包 ZIP');
    async function commit() {
        await user.click(screen.getByRole('button',{name:'预检原包'}));
        await screen.findByRole('region',{name:'原包预检结果'});
        await user.click(screen.getByRole('checkbox',{name:'已核对文件、模型与工具绑定差异'}));
        await user.click(screen.getByRole('button',{name:'确认导入候选'}));
        await screen.findByText('已有相同内容版本，未创建或启用新版本。');
    }
    await user.upload(upload,new File(['original zip'],'expert.zip',{type:'application/zip'}));
    await commit();
    await user.upload(upload,new File(['new zip'],'next.zip',{type:'application/zip'}));
    await user.click(screen.getByRole('link',{name:'返回专家'}));
    await screen.findByRole('dialog',{name:'放弃未保存的修改？'});
    await user.click(screen.getByRole('button',{name:'继续填写'}));
    await commit();
    await user.click(screen.getByRole('link',{name:'返回专家'}));
    await screen.findByText('1 个专家');
    expect(screen.queryByRole('dialog',{name:'放弃未保存的修改？'})).toBeNull();
    expect(state.calls.filter(call=>call.path==='imports/commit')).toHaveLength(2);
    expect(state.calls.some(call=>call.path==='drafts/publish-live')).toBe(false);
});

it('invalidates a preview on changed files and rejects the combined upload size before an API call', async () => {
    const state=setup(), user=userEvent.setup(); mount('/harness/imports');
    const input=await screen.findByLabelText('专家原包 ZIP');
    await user.upload(input,new File(['small'],'expert.zip',{type:'application/zip'}));
    await user.click(screen.getByRole('button',{name:'预检原包'})); await screen.findByRole('region',{name:'原包预检结果'});
    await user.upload(input,new File([new Uint8Array(2*1024*1024+1)],'large.zip',{type:'application/zip'}));
    expect(screen.queryByRole('region',{name:'原包预检结果'})).toBeNull();
    await user.click(screen.getByRole('button',{name:'预检原包'}));
    expect(screen.getByRole('alert').textContent).toContain('2 MiB');
    expect(state.calls.filter(call=>call.path==='imports/preview')).toHaveLength(1);
});

it('preserves lifecycle revision, binding protection and explicit reason/confirmation', async () => {
    const state=setup({bound:true}), user=userEvent.setup(); mount();
    await user.click(await screen.findByRole('button',{name:'Abee的更多操作'})); await user.click(screen.getByRole('menuitem',{name:'启停与归档'}));
    const select=await screen.findByRole('combobox',{name:'目标状态'}); await user.click(select);
    expect(screen.queryByRole('option',{name:'归档'})).toBeNull(); await user.keyboard('{Escape}');
    expect((screen.getByRole('button',{name:'确认变更'}) as HTMLButtonElement).disabled).toBe(true);
    await user.type(screen.getByLabelText('变更原因'),'暂停新请求');
    await user.click(screen.getByRole('checkbox',{name:'确认变更此专家的状态'})); await user.click(screen.getByRole('button',{name:'确认变更'}));
    await waitFor(()=>expect(state.calls.find(call=>call.path==='experts/lifecycle/change')?.body).toEqual({expert:expert.key,state:'disabled',revision:6,reason:'暂停新请求'}));
});

it('shows original MCP names and schemas and reports failed synchronization without changing bindings', async () => {
    const state=setup(), user=userEvent.setup(); mount('/harness/mcps');
    await user.click(await screen.findByRole('button',{name:'查看工具'}));
    await user.click(await screen.findByRole('button',{name:'mcp_codrive_abee_todos · 可用'}));
    await screen.findByText(/group_id/);
    expect(screen.getByRole('button',{name:'legacy.tool.name · 已停用'})).toBeTruthy();
    await user.click(screen.getByRole('button',{name:'同步目录'}));
    await screen.findByText(/同步失败，已保留原目录/);
    expect(state.calls.find(call=>call.path==='system-mcps/sync')?.body).toEqual({key:'codriver_agent_mcp'});
    expect(state.calls.some(call=>call.path==='drafts/publish-live')).toBe(false);
});

it('saves expert asset grants with the original policy revision and leaves business scope untouched', async () => {
    const state=setup(), user=userEvent.setup(); mount('/harness/access?expert=codrive_abee');
    await user.type(await screen.findByLabelText('专家协作编辑账号'),'editor-a\neditor-b');
    await user.type(screen.getByLabelText('专家只读账号'),'reader-a');
    await user.click(screen.getByRole('button',{name:'保存专家权限'}));
    await screen.findByText('权限已保存并记录审计。');
    expect(state.calls.find(call=>call.path==='experts/access/save')?.body).toEqual({key:expert.key,owner:'operator',revision:4,editors:['editor-a','editor-b'],viewers:['reader-a']});
});

it('reuses the complete Skill file explorer and verifies changes before a library version commit', async () => {
    const state=setup(), user=userEvent.setup(); mount('/harness/skills');
    await user.click(await screen.findByRole('button',{name:/original-skill 原资源/}));
    await user.click(await screen.findByRole('button',{name:'notes.txt'}));
    const input=await screen.findByRole('textbox',{name:'Skill 文件内容'});
    await user.clear(input); await user.type(input,'保留中文、引号与新资源');
    await user.click(screen.getByRole('button',{name:'保存'}));
    const dialog=await screen.findByRole('dialog',{name:'确认 Skill 变更'});
    expect(state.calls.some(call=>call.path==='skills/commit')).toBe(false);
    await user.click(within(dialog).getByRole('button',{name:'确认保存版本'}));
    await screen.findByText('已保存库内版本；已发布专家保持不变');
    const preview=state.calls.find(call=>call.path==='skills/preview')!;
    expect(preview.body).toEqual({id:skill.id,revision:3,path:'references/notes.txt',content:'保留中文、引号与新资源'});
    expect(state.calls.find(call=>call.path==='skills/commit')?.body).toEqual({...preview.body,previewDigest:digest,confirm:true});
    expect(state.calls.some(call=>call.path==='drafts/publish-live')).toBe(false);
});

it('keeps a changed Skill file after a stale preview response and does not retry automatically', async () => {
    const state=setup({skillConflict:true}), user=userEvent.setup(); mount('/harness/skills');
    await user.click(await screen.findByRole('button',{name:/original-skill 原资源/})); await user.click(await screen.findByRole('button',{name:'notes.txt'}));
    const input=await screen.findByRole('textbox',{name:'Skill 文件内容'}); await user.type(input,'保留修改');
    await user.click(screen.getByRole('button',{name:'保存'}));
    await user.click(within(await screen.findByRole('dialog',{name:'确认 Skill 变更'})).getByRole('button',{name:'确认保存版本'}));
    await screen.findByText(/当前修改保留/);
    expect((input as HTMLTextAreaElement).value).toBe('原资源正文保留修改');
    expect(state.calls.filter(call=>call.path==='skills/commit')).toHaveLength(1);
});

it('applies an immutable Skill version to one server candidate without publishing the expert', async () => {
    const state=setup(), user=userEvent.setup(); mount('/harness/skills?expert=codrive_abee');
    await user.click(await screen.findByRole('button',{name:/original-skill 原资源/}));
    await user.click(await screen.findByRole('button',{name:'加入当前专家'}));
    const dialog=await screen.findByRole('dialog',{name:'加入当前专家'});
    await user.click(within(dialog).getByRole('button',{name:'确认加入专家'}));
    await screen.findByRole('link',{name:'继续配置专家'});
    expect(state.calls.find(call=>call.path==='skills/apply')?.body).toEqual({id:skill.id,version,draftId:id,draftRevision:1,injectPrompt:true,previewDigest:digest,confirm:true});
    expect(state.calls.filter(call=>call.path==='drafts/create')).toHaveLength(1);
    expect(state.calls.some(call=>call.path==='drafts/publish-live')).toBe(false);
    await user.click(screen.getByRole('link',{name:'继续配置专家'}));
    await screen.findByRole('tab',{name:'Skill'});
    expect(state.calls.find(call=>call.path==='drafts/read')?.body).toEqual({id});
});

it.each(['/harness/skills','/harness/imports','/harness/access','/harness/mcps'])('denies a trial-only user the private management route %s', async path => {
    const state=setup({role:'viewer'}); mount(path);
    await screen.findByRole('heading',{name:'暂无访问权限'});
    expect(state.calls.every(call=>['login','public-config','catalog'].includes(call.path))).toBe(true);
});

it('uses Harness editing authority for system MCP management without global admin', async () => {
    const state=setup({role:'editor'}); mount('/harness/mcps');
    await screen.findByRole('heading',{name:'MCP 管理'});
    await screen.findByText('codriver_agent_mcp');
    expect(state.calls.some(call=>call.path==='system-mcps/list')).toBe(true);
});
