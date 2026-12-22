import { recordColumns, RecordCells } from '@/components/ui/record-columns';
import { useRef, useState } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { PageHeader } from '@/components/layout/PageHeader';
import { Button } from '@/components/ui/button';
import { Select } from '@/components/ui/select';
import { Checkbox } from '@/components/ui/checkbox';
import { ConfigurationTabs as Tabs } from '@/components/ui/configuration-tabs';
import { Disclosure } from '@/components/ui/disclosure';
import { Dialog } from '@/components/ui/dialog';
import { ScrollArea } from '@/components/ui/scroll-area';
import { ErrorState, PageSkeleton } from '@/components/states';
import { useUnsavedNavigation } from '@/components/forms/useUnsavedNavigation';
import { useUnsavedChanges } from '@/components/forms/useUnsavedChanges';
import { DiscardChangesDialog } from '@/components/forms/DiscardChangesDialog';
import { useResource } from '@/lib/useResource';
import { formatDate } from '@/lib/utils';
import type { HarnessClient } from './api';
import type { Catalog, Configuration, Detail, Draft, EditorValues, Expert, Identity, OwnedDraft, PublicConfig, ToolDetail } from './types';
import { currentExperts } from './list';
import { ExpertUsage } from './expert-usage';

export function ExpertEditor({client, catalog, identity, config, refresh}: {
    client: HarnessClient; catalog: Catalog; identity: Identity; config: PublicConfig; refresh: () => Promise<void>;
}) {
    const {expert = ''} = useParams();
    const [params] = useSearchParams();
    const selected = params.get('version');
    const draftId = params.get('draft');
    const source = selected ? catalog.experts.find(row => row.key === expert && row.version === selected) : currentExperts(catalog.experts).find(row => row.key === expert);
    const [reload, setReload] = useState(0);
    const resource = useResource(async () => {
        if (!source) throw new Error('专家或版本不存在，或没有读取权限。');
        const detail = await client.read(source.key, source.version);
        const draft = draftId ? await client.request<OwnedDraft>('drafts/read', {id:draftId}) : undefined;
        if (draft && (draft.expert !== expert || draft.base_version !== source.version)) throw new Error('工作配置与所选专家版本不一致，请返回列表重新选择。');
        return {detail: draft ? {...detail,prompt:draft.prompt,packageEditor:draft.packageEditor} : detail,draft};
    }, `${expert}:${source?.version}:${draftId}:${reload}`);
    if (!resource.data) return resource.error ? <ErrorState message={resource.error.message} onRetry={resource.refresh} /> : <PageSkeleton variant="detail" />;
    return <EditorForm key={`${expert}:${resource.data.detail.base_version}:${draftId}:${reload}`} client={client} detail={resource.data.detail} initialDraft={resource.data.draft} source={source!} catalog={catalog} identity={identity} config={config}
        reload={() => {setReload(value => value + 1); void refresh();}} refresh={refresh} />;
}

const tabs = [
    {value: 'basic', label: '基本配置'}, {value: 'prompt', label: 'Prompt'}, {value: 'skills', label: 'Skill'},
    {value: 'tools', label: '工具'}, {value: 'children', label: '子专家'}, {value: 'history', label: '版本记录'},
    {value: 'usage', label: '调用方式'},
];
function EditorForm({client, detail, initialDraft, source, catalog, identity, config, reload, refresh}: {
    client: HarnessClient; detail: Detail; source: Expert; catalog: Catalog; identity: Identity; config: PublicConfig;
    initialDraft?: OwnedDraft;
    reload: () => void; refresh: () => Promise<void>;
}) {
    const navigate = useNavigate();
    const [params, setParams] = useSearchParams();
    const tab = tabs.some(item => item.value === params.get('tab')) ? params.get('tab')! : 'basic';
    const initial: EditorValues = {prompt: detail.prompt, ...(detail.packageEditor ? {configuration: detail.packageEditor.configuration.values, skillBindings: detail.packageEditor.bindings} : {})};
    const [values, setValues] = useState<EditorValues>(() => structuredClone(initial));
    const [saved, setSaved] = useState(() => structuredClone(initial));
    const publicationRevision = useRef(source.publication?.revision ?? 0);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const [notice, setNotice] = useState('');
    const [activation, setActivation] = useState<{version: string; rollback: boolean}>();
    const working = useRef<Draft | undefined>(initialDraft);
    const [needsActivation, setNeedsActivation] = useState(!!initialDraft && source.publication?.version !== source.version);
    const dirty = JSON.stringify(saved) !== JSON.stringify(values);
    const leave = useUnsavedChanges(dirty, busy);
    const navigation = useUnsavedNavigation(dirty, busy);
    const editable = config.selfServicePublications === true && (identity.role === 'admin' || (identity.role === 'editor' && detail.capabilities?.edit === true && source.capabilities?.publish === true));
    const canEnableSource = editable && !working.current && !source.publication && !detail.active &&
        source.originalPackage && (source.lifecycle?.state ?? 'enabled') === 'enabled';
    const settings = detail.packageEditor?.configuration;
    const update = (next: Partial<Configuration>) => setValues(previous => ({...previous, configuration: {...previous.configuration!, ...next}}));
    async function submit() {
        if (busy || !editable || (!dirty && !needsActivation)) return;
        setBusy(true); setError(''); setNotice('');
        try {
            working.current ??= await client.createDraft(detail);
            const result = await client.submit(working.current, values, publicationRevision.current, true);
            if (result.draft) working.current = result.draft;
            if (!result.activated) throw new Error('配置已保存，但未在当前环境生效，请刷新核对。');
            publicationRevision.current = result.publicationRevision;
            setSaved(structuredClone(values));
            setNeedsActivation(false);
            setNotice(`已在当前环境生效 · ${result.version.slice(0,12)} · 提交 ${result.publicationRevision}`);
            await refresh();
        } catch (failure) { setError((failure as Error).message); }
        finally { setBusy(false); }
    }
    async function activate() {
        if (busy || !activation) return;
        setBusy(true); setError('');
        try {
            const result = await client.activate(detail.expert, activation.version, publicationRevision.current, activation.rollback);
            if (!result.activated) throw new Error('未能确认版本已生效，请重新载入核对。');
            setActivation(undefined); await refresh(); reload();
        } catch (failure) {setError((failure as Error).message);}
        finally {setBusy(false);}
    }
    async function exportPackage() {
        if (busy) return;
        setBusy(true); setError('');
        try {
            const blob = await client.export(detail.expert, detail.base_version);
            const url = URL.createObjectURL(blob), anchor = document.createElement('a');
            anchor.href = url; anchor.download = `${detail.expert}-${detail.base_version.slice(0,12)}.zip`;
            document.body.append(anchor); anchor.click(); anchor.remove(); URL.revokeObjectURL(url);
        } catch (failure) {setError((failure as Error).message);}
        finally {setBusy(false);}
    }
    const backParams = new URLSearchParams(params); backParams.delete('tab'); backParams.delete('version');
    const versions = catalog.experts.filter(row => row.key === detail.expert);
    const model = settings?.modelProfiles?.find(item => item.name === values.configuration?.modelName);
    return <>
        <PageHeader title={values.configuration?.name || detail.name || detail.expert} action={<>
            <Button variant="subtle" disabled={busy} onClick={() => navigate(`/harness?${backParams}`)}>返回列表</Button>
            {canEnableSource && !dirty && <Button disabled={busy} onClick={() => setActivation({version:detail.base_version, rollback:false})}>启用此版本</Button>}
            {editable && <Button disabled={busy || (!dirty && !needsActivation)} aria-busy={busy} onClick={submit}>{busy ? '处理中…' : '提交配置'}</Button>}
        </>} />
        <div className="mb-5 flex flex-wrap items-center justify-between gap-3">
            <p className="muted-text text-ui">{detail.expert} · 版本 <code>{detail.base_version.slice(0,12)}</code> · 提交 {source.publication?.revision ?? 0} · {detail.active ? '当前生效' : '历史 / 未生效版本'}{dirty ? ' · 有未提交修改' : ''}</p>
            <div className="flex gap-2"><Button variant="subtle" size="sm" disabled={busy} onClick={() => leave.requestLeave(reload)}>重新载入</Button>{source.originalPackage && <Button variant="secondary" size="sm" disabled={busy} onClick={exportPackage}>导出原包</Button>}</div>
        </div>
        {!editable && <p className="muted-text mb-4 text-body">当前为只读配置。{config.selfServicePublications !== true ? '此环境尚未启用直接提交。' : '此账号没有提交此专家配置的权限。'}</p>}
        {error && <p role="alert" className="mb-4 rounded-md bg-muted px-4 py-3 text-body text-destructive">{error}</p>}
        {notice && <p role="status" className="mb-4 rounded-md bg-muted px-4 py-3 text-body">{notice}</p>}
        <Tabs value={tab} onValueChange={value => setParams({...Object.fromEntries(params), tab: value}, {replace: true})} items={tabs}>
            <div className="min-w-0">
                {tab === 'basic' && <div className="max-w-3xl space-y-5">
                    <label className="field-label">专家名称<input className="field" value={values.configuration?.name ?? detail.name} disabled={!settings || busy || !editable} onChange={event => update({name: event.target.value})}/></label>
                    {settings && <>
                        <label className="field-label">专家描述<textarea className="field h-auto" disabled={busy || !editable} rows={3} value={values.configuration!.description} onChange={event => update({description: event.target.value})}/></label>
                        <label className="field-label" htmlFor="expert-model">专家模型</label>
                        <Select id="expert-model" aria-label="专家模型" disabled={busy || !editable || settings.modelEditingLocked} value={values.configuration!.modelName} onValueChange={modelName => update({modelName, thinkingLevel: ''})}
                            options={settings.models.map(name => ({value: name, label: name === 'inherit' ? '跟随本轮请求' : settings.modelProfiles?.find(item => item.name === name)?.display_name || name}))}/>
                        {settings.modelEditingLocked && <p className="muted-text text-caption">此包的子专家委派模型受原配置约束，保留原模型设置。</p>}
                        <label className="field-label" htmlFor="thinking-level">思考档位</label>
                        <Select id="thinking-level" aria-label="思考档位" value={values.configuration!.thinkingLevel ?? ''} disabled={busy || !editable || settings.modelEditingLocked || values.configuration!.modelName === 'inherit'} onValueChange={thinkingLevel => update({thinkingLevel})}
                            options={[{value: '',label: '使用模型默认值'}, ...[...new Set([...(model?.thinking_level_config.supported ? model.thinking_level_config.allowed : settings.modelProfiles?.length ? [] : settings.thinkingLevels ?? []), ...(values.configuration!.thinkingLevel ? [values.configuration!.thinkingLevel!] : [])])].map(value => ({value,label: value}))]}/>
                        {model && <Disclosure title="当前环境模型参数"><dl className="my-3 grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2 text-body"><dt className="muted-text">实际模型</dt><dd className="break-all">{model.physicalModel}</dd><dt className="muted-text">业务路由</dt><dd className="break-all">{model.business} · {model.rule}</dd></dl><pre className="harness-code">{JSON.stringify(model.parameters,null,2)}</pre><p className="muted-text mt-2 text-caption">连接与默认参数由 Nacos 管理。切换仅影响新会话，旧会话保留固定设置。</p></Disclosure>}
                    </>}
                </div>}
                {tab === 'prompt' && <label className="field-label">源 Prompt<textarea className="field harness-prompt" aria-label="源 Prompt" aria-describedby="source-prompt-help" value={values.prompt} readOnly={busy || !editable} onChange={event => setValues(previous => ({...previous,prompt: event.target.value}))}/><span id="source-prompt-help" className="muted-text text-caption">保留原提示词内容；Skill 索引在提交时按绑定重新装配。</span></label>}
                {tab === 'tools' && settings && <ToolChoices locked={busy || !editable} title="专家工具" tools={settings.tools} details={settings.toolDetails} selected={values.configuration!.enabledTools} disabled={[...settings.disabledTools,...(values.configuration!.children.length ? ['task_tool'] : [])]} onChange={enabledTools => update({enabledTools})}/>}
                {tab === 'skills' && <div className="space-y-4">{detail.packageEditor?.available.length ? detail.packageEditor.available.map(skill => {
                    const binding = values.skillBindings?.find(item => item.skill_id === skill.skill_id);
                    const change = (selected: boolean, inject: boolean) => setValues(previous => ({...previous,skillBindings: [...(previous.skillBindings ?? []).filter(item => item.skill_id !== skill.skill_id), ...(selected ? [{skill_id: skill.skill_id,inject_prompt: inject}] : [])]}));
                    return <section key={skill.skill_id} className="space-y-3 rounded-md bg-muted/30 p-4">
                        <div className="flex flex-wrap items-center gap-5"><label className="flex items-center gap-2 text-body font-medium"><Checkbox disabled={busy || !editable} checked={!!binding} onChange={event => change(event.target.checked,binding?.inject_prompt ?? true)}/>{skill.skill_id}</label><label className="flex items-center gap-2 text-ui"><Checkbox checked={binding?.inject_prompt ?? false} disabled={busy || !editable || !binding} onChange={event => change(true,event.target.checked)}/>注入提示词</label></div>
                        {skill.description && <p className="muted-text text-body">{skill.description}</p>}
                        <SkillFiles files={skill.files ?? []}/>
                    </section>;
                }) : <p className="muted-text text-body">此专家没有可编辑的包内 Skill。</p>}</div>}
                {tab === 'children' && <div className="space-y-4">{values.configuration?.children.length ? values.configuration.children.map((child,index) => {
                    const change = (next: Partial<typeof child>) => update({children: values.configuration!.children.map((item,i) => i === index ? {...item,...next} : item)});
                    return <Disclosure key={child.name} title={child.name}>
                        <div className="my-4 max-w-3xl space-y-4">
                            <label className="field-label">{child.name} 描述<input className="field" disabled={busy || !editable} value={child.description} onChange={event => change({description:event.target.value})}/></label>
                            <label className="field-label">{child.name} Prompt<textarea className="field h-auto font-mono" readOnly={busy || !editable} rows={8} value={child.prompt} onChange={event => change({prompt:event.target.value})}/></label>
                            <Select aria-label={`${child.name} 模型`} disabled={busy || !editable} value={child.modelName} options={[...new Set(['inherit',...(settings?.models ?? [])])].map(value => ({value,label:value === 'inherit' ? '跟随父模型' : value}))} onValueChange={modelName => change({modelName})}/>
                            <ToolChoices locked={busy || !editable} title={`${child.name} 工具`} tools={settings?.childTools ?? (settings?.tools ?? []).filter(name => !['plan_create','plan_update'].includes(name))} details={settings?.toolDetails} selected={child.enabledTools} disabled={settings?.childDisabledTools?.[child.name] ?? []} onChange={enabledTools => change({enabledTools})}/>
                            <div className="grid gap-4 sm:grid-cols-2"><label className="field-label">最大轮数<input className="field" disabled={busy || !editable} type="number" value={child.maxTurns} onChange={event => change({maxTurns:Number(event.target.value)})}/></label><label className="field-label">超时（秒）<input className="field" disabled={busy || !editable} type="number" value={child.timeoutSeconds} onChange={event => change({timeoutSeconds:Number(event.target.value)})}/></label></div>
                        </div>
                    </Disclosure>;
                }) : <p className="muted-text text-body">此专家未绑定子专家。</p>}</div>}
                {tab === 'usage' && <ExpertUsage expert={detail.expert} current={currentExperts(catalog.experts).find(row => row.key === detail.expert)}/>}
            </div>
            {tab === 'history' && <>
                <p className="muted-text mb-4 text-body">回退只影响新会话；已有会话继续使用固定版本。</p>
                <ScrollArea horizontal label="专家版本" className="table-wrap"><table className="data-table compact-list min-w-[1080px]"><thead><tr><th>版本</th><th>提交</th>{recordColumns.map(label => <th key={label}>{label}</th>)}<th>操作</th></tr></thead><tbody>
                    {(source.publication?.history ?? []).map(item => <tr key={item.revision}><td><code>{item.version.slice(0,12)}</code>{source.publication?.version === item.version ? ' · 当前' : ''}{item.rollback ? ' · 回退' : ''}</td><td>{item.revision}</td><RecordCells record={{ createdAt: item.created_at, createdUser: item.actor }} /><td><Button size="sm" variant="secondary" disabled={busy || !editable || source.publication?.version === item.version || !versions.some(row => row.version === item.version)} onClick={() => leave.requestLeave(() => setActivation({version:item.version, rollback:true}))}>回退到此版本</Button></td></tr>)}
                </tbody></table></ScrollArea>
                {!source.publication?.history?.length && <p className="muted-text mt-4 text-body">暂无提交记录。</p>}
                <Disclosure className="mt-5" title="查看完整版本标识"><code className="block break-all p-3 text-ui">{detail.base_version}</code></Disclosure>
            </>}
        </Tabs>
        <DiscardChangesDialog open={!!leave.pending || navigation.open} onContinue={() => {leave.cancel(); navigation.cancel();}} onDiscard={navigation.open ? navigation.discard : leave.discard}/>
        <Dialog open={!!activation} onOpenChange={open => {if (!open && !busy) setActivation(undefined);}}
            title={activation?.rollback ? '回退专家版本' : '启用专家版本'}
            description={`将 ${detail.expert} ${activation?.rollback ? '回退到' : '启用为'} ${activation?.version.slice(0,12) ?? ''}。新会话使用此版本，旧会话和历史记录保留。`} busy={busy}>
            <div className="mt-5 flex justify-end gap-2">
                <Button variant="secondary" disabled={busy} onClick={() => setActivation(undefined)}>取消</Button>
                <Button disabled={busy} onClick={activate}>{activation?.rollback ? '确认回退' : '确认启用'}</Button>
            </div>
        </Dialog>
    </>;
}
const toolGroupTitles: Record<ToolDetail['group'], string> = {builtin: '通用内置工具', business: '业务内置工具（Abee）', mcp: 'MCP 工具', other: '其他工具'};
export function ToolChoices({title,tools,details,selected,disabled,onChange,locked}: {locked:boolean;title:string;tools:string[];details?:ToolDetail[];selected:string[];disabled:string[];onChange:(value:string[])=>void}) {
    const [query,setQuery] = useState('');
    const names = [...new Set([...selected,...tools])];
    const known = new Map((details ?? []).map(item => [item.name,item]));
    const toggle = (name: string, checked: boolean) => onChange(checked ? [...selected,name] : selected.filter(item => item !== name));
    const item = (name: string) => {
        const detail = known.get(name);
        // An unavailable tool can be cleared but never newly selected.
        const blocked = disabled.includes(name) || (detail?.available === false && !selected.includes(name));
        const note = disabled.includes(name) ? '原包安全策略 / 自动装配' : detail?.available === false ? detail.reason : undefined;
        return <label key={name} className="flex min-w-0 items-start gap-2 rounded-md bg-muted/30 p-3 text-ui"><Checkbox checked={selected.includes(name)} disabled={locked || blocked} onChange={event => toggle(name,event.target.checked)}/>
            <span className="min-w-0"><span className="block break-all">{name}</span>{detail?.description && <span className="muted-text line-clamp-2 block text-caption">{detail.description}</span>}{note && <span className="block text-caption text-destructive">{note}</span>}</span></label>;
    };
    if (!details?.length) return <fieldset><legend className="mb-3 text-section font-medium">{title}</legend><div className="grid gap-2 lg:grid-cols-2">{names.map(item)}</div></fieldset>;
    const text = query.trim().toLowerCase();
    const visible = names.filter(name => !text || name.toLowerCase().includes(text) || (known.get(name)?.description ?? '').toLowerCase().includes(text));
    const groups = new Map<string,{title:string;names:string[]}>();
    for (const name of visible) {
        const detail = known.get(name);
        const key = detail?.group === 'mcp' ? `mcp:${detail.service?.key ?? ''}` : detail?.group ?? 'other';
        const heading = detail?.group === 'mcp' ? `MCP · ${detail.service?.name ?? detail.service?.key ?? '未归属服务'}` : toolGroupTitles[detail?.group ?? 'other'];
        if (!groups.has(key)) groups.set(key,{title:heading,names:[]});
        groups.get(key)!.names.push(name);
    }
    return <fieldset className="space-y-4"><legend className="mb-3 text-section font-medium">{title}</legend>
        <input className="field max-w-md" aria-label={`搜索${title}`} placeholder="按名称或说明搜索工具" value={query} onChange={event => setQuery(event.target.value)}/>
        {[...groups.values()].map(group => <section key={group.title} aria-label={group.title} className="space-y-2">
            <h3 className="text-body font-medium">{group.title}<span className="muted-text ml-2 text-caption">已选 {group.names.filter(name => selected.includes(name)).length} / {group.names.length}</span></h3>
            <div className="grid gap-2 lg:grid-cols-2">{group.names.map(item)}</div>
        </section>)}
        {!visible.length && <p className="muted-text text-body">没有匹配的工具。</p>}
    </fieldset>;
}
function SkillFiles({files}: {files: NonNullable<NonNullable<Detail['packageEditor']>['available'][number]['files']>}) {
    const [path,setPath] = useState(files[0]?.path ?? '');
    const file = files.find(item => item.path === path);
    if (!file) return null;
    // File inspection is read-only and must remain available to asset readers.
    return <Disclosure title={`查看文件（${files.length}）`}><div className="space-y-3 py-3">
        <Select aria-label="Skill 文件" value={path} onValueChange={setPath} options={files.map(item => ({value:item.path,label:item.path}))}/>
        <p className="muted-text break-all text-caption">{file.bytes} 字节 · SHA-256 {file.sha256}</p>
        <pre className="harness-code">{file.content ?? '二进制文件，仅展示大小与摘要；原文件完整保留。'}</pre>
    </div></Disclosure>;
}
