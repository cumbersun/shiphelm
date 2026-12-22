import { useRef, useState } from 'react';
import { Link, useNavigate, useSearchParams } from 'react-router-dom';
import { Button } from '@/components/ui/button';
import { IconButton } from '@/components/ui/icon-button';
import { IconDots } from '@/components/ui/icons';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog } from '@/components/ui/dialog';
import { Disclosure } from '@/components/ui/disclosure';
import { Select } from '@/components/ui/select';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { useResource } from '@/lib/useResource';
import { DiscardChangesDialog } from '@/components/forms/DiscardChangesDialog';
import { useUnsavedChanges } from '@/components/forms/useUnsavedChanges';
import { useUnsavedNavigation } from '@/components/forms/useUnsavedNavigation';
import { ErrorState, PageSkeleton } from '@/components/states';
import type { HarnessClient } from './api';
import type { Expert, Identity, Lifecycle, OwnedDraft, PublicConfig } from './types';
import { saveZip } from './package-files';

export function useOpenOwnedDraft(client: HarnessClient, refresh: () => Promise<void>) {
    const navigate = useNavigate();
    const [params] = useSearchParams();
    return async (draft: OwnedDraft, beforeNavigate: () => void) => {
        await refresh();
        const query = new URLSearchParams(params); query.set('version', draft.base_version); query.set('draft', draft.id);
        beforeNavigate();
        navigate(`/harness/experts/${encodeURIComponent(draft.expert)}?${query}`);
    };
}

export function CreateExpertDialog({source, sources, client, refresh, close}: {
    source?: Expert; sources: Expert[]; client: HarnessClient; refresh: () => Promise<void>; close: () => void;
}) {
    const [selected, setSelected] = useState(source?.version ?? sources[0]?.version ?? '');
    const [key, setKey] = useState(''), [name, setName] = useState(source ? `${source.name ?? source.key} 副本`.slice(0,120) : '');
    const [prompt, setPrompt] = useState(''), [description, setDescription] = useState('');
    const [busy, setBusy] = useState(false), [error, setError] = useState('');
    const lock = useRef(false);
    const dirty = !!key || (!source && !!(name || prompt || description));
    const leave = useUnsavedChanges(dirty, busy), navigation = useUnsavedNavigation(dirty, busy);
    const openDraft = useOpenOwnedDraft(client, refresh);
    async function submit(event: React.FormEvent) {
        event.preventDefault(); if (lock.current) return;
        const base = source ?? sources.find(item => item.version === selected);
        if (!base) return;
        lock.current = true; setBusy(true); setError('');
        try {
            const result = await client.request<OwnedDraft>(`experts/${source ? 'copy' : 'create'}`, {
                baseVersion: base.version, expert: base.key, key, name,
                ...(!source ? {prompt, description} : {}),
            });
            await openDraft(result, navigation.allowNextNavigation); close();
        } catch (failure) { setError((failure as Error).message); }
        finally {lock.current = false; setBusy(false);}
    }
    return <>
        <Dialog open title={source ? '复制专家' : '新建文本专家'} busy={busy} dismissOnOutside={false}
            description={source ? '复制所选版本的 Prompt、Skill、工具和子专家。提交配置后才生效。' : '填写自己的 Prompt，沿用来源版本的受信模型目录；不预置 Skill、工具或子专家。'}
            onOpenChange={open => {if (!open) leave.requestLeave(close);}}>
            <form className="space-y-4" onSubmit={submit}>
                {!source && <label className="field-label">来源模型目录<Select aria-label="来源模型目录" value={selected} disabled={busy} onValueChange={setSelected} options={sources.map(item => ({value: item.version, label: `${item.name ?? item.key} · ${item.version.slice(0,12)}`}))}/></label>}
                <label className="field-label">专家标识<input className="field" aria-label="专家标识" value={key} onChange={event => setKey(event.target.value)} required pattern="[a-z][a-z0-9_]{0,63}" disabled={busy}/></label>
                <label className="field-label">专家名称<input className="field" aria-label="新专家名称" value={name} onChange={event => setName(event.target.value)} maxLength={120} required disabled={busy}/></label>
                {!source && <><label className="field-label">描述<textarea className="field h-auto" value={description} onChange={event => setDescription(event.target.value)} disabled={busy}/></label>
                    <label className="field-label">Prompt<textarea className="field h-auto min-h-48" aria-label="新专家 Prompt" value={prompt} onChange={event => setPrompt(event.target.value)} required disabled={busy}/></label></>}
                {error && <p role="alert" className="text-body text-destructive">{error}</p>}
                <div className="flex justify-end gap-2"><Button type="button" variant="secondary" disabled={busy} onClick={() => leave.requestLeave(close)}>取消</Button><Button type="submit" disabled={busy || !selected} aria-busy={busy}>{source ? '创建副本' : '创建专家'}</Button></div>
            </form>
        </Dialog>
        <DiscardChangesDialog open={!!leave.pending || navigation.open} onContinue={() => {leave.cancel(); navigation.cancel();}} onDiscard={() => {leave.discard(); navigation.discard();}}/>
    </>;
}

const stateLabels = {enabled: '启用', disabled: '停用', archived: '归档'};
function LifecycleDialog({expert, client, close, refresh}: {expert: Expert; client: HarnessClient; close: () => void; refresh: () => Promise<void>}) {
    const resource = useResource(() => client.request<Lifecycle>('experts/lifecycle', {expert: expert.key}), expert.key);
    const [state, setState] = useState(''), [reason, setReason] = useState(''), [confirmed, setConfirmed] = useState(false);
    const [busy, setBusy] = useState(false), [error, setError] = useState(''), [uncertain, setUncertain] = useState(false);
    const lock = useRef(false);
    const current = resource.data;
    const target = state || (current?.state === 'enabled' ? 'disabled' : 'enabled');
    const bound = !!(current?.references.routes.length || current?.references.configured.length);
    async function change() {
        if (!current || lock.current || uncertain) return;
        lock.current = true; setBusy(true); setError('');
        try {await client.request('experts/lifecycle/change', {expert: expert.key, state: target, revision: current.revision, reason}); await refresh(); close();}
        catch (failure) {setError((failure as Error).message + '；请重新读取状态后再操作。'); setUncertain(true);}
        finally {lock.current = false; setBusy(false);}
    }
    return <Dialog open title="启停与归档" description={`${expert.name ?? expert.key}；保留版本和历史，已接收任务不因停用而重放。`} busy={busy} dismissOnOutside={false} onOpenChange={open => {if (!open) close();}}>
        {!current ? resource.error ? <ErrorState message={resource.error.message} onRetry={resource.refresh}/> : <PageSkeleton variant="detail"/> : <div className="space-y-4">
            <p className="text-body">当前：{stateLabels[current.state]} · 修订 {current.revision}</p>
            <p className="muted-text text-body">已应用助手：{current.references.routes.join('、') || '无'}；部署绑定：{current.references.configured.join('、') || '无'}；未应用配置：{current.references.drafts.join('、') || '无'}</p>
            <Select aria-label="目标状态" value={target} onValueChange={value => {setState(value); setConfirmed(false);}} disabled={busy || uncertain} options={Object.entries(stateLabels).filter(([value]) => value !== 'archived' || !bound).map(([value,label]) => ({value,label}))}/>
            {bound && <p className="text-body">仍有助手绑定，不能归档；可先停用。</p>}
            <label className="field-label">变更原因<textarea className="field h-auto" aria-label="变更原因" value={reason} maxLength={500} disabled={busy || uncertain} onChange={event => setReason(event.target.value)}/></label>
            <label className="flex items-center gap-2 text-ui"><Checkbox checked={confirmed} disabled={busy || uncertain} onChange={event => setConfirmed(event.target.checked)}/>确认变更此专家的状态</label>
            <Disclosure title="状态变更记录"><ul className="space-y-2 text-body">{current.history.map((item,i) => <li key={i}>{item.previous_state} → {item.state} · {item.actor} · {item.created_at}<p>{item.reason}</p></li>)}</ul></Disclosure>
            {error && <p role="alert" className="text-destructive text-body">{error}</p>}
            {uncertain && <Button variant="secondary" onClick={async () => {await resource.refresh(); setUncertain(false); setConfirmed(false);}}>重新读取状态</Button>}
            <div className="flex justify-end gap-2"><Button variant="secondary" disabled={busy} onClick={close}>取消</Button><Button variant={target === 'enabled' ? 'default' : 'destructive'} disabled={busy || uncertain || !confirmed || !reason.trim() || target === current.state || (target === 'archived' && bound)} aria-busy={busy} onClick={change}>确认变更</Button></div>
        </div>}
    </Dialog>;
}

export function ExpertActions({expert, identity, config, client, refresh}: {expert: Expert; identity: Identity; config: PublicConfig; client: HarnessClient; refresh: () => Promise<void>}) {
    const [dialog, setDialog] = useState<'copy' | 'lifecycle'>(), [error, setError] = useState(''), [busy, setBusy] = useState(false);
    const read = identity.role === 'admin' || expert.capabilities?.read;
    const manage = identity.role === 'admin' || expert.capabilities?.manage;
    const copy = config.copyEnabled && expert.originalPackage && read && identity.role !== 'viewer';
    const lifecycle = config.lifecycleEnabled && manage;
    const downloadable = config.exportEnabled && expert.originalPackage && read && identity.role !== 'viewer';
    return <><DropdownMenu><DropdownMenuTrigger asChild><IconButton variant="subtle" disabled={busy} label={`${expert.name ?? expert.key}的更多操作`}><IconDots aria-hidden="true" /></IconButton></DropdownMenuTrigger><DropdownMenuContent>
        {copy && <DropdownMenuItem onSelect={() => setDialog('copy')}>复制专家</DropdownMenuItem>}
        {downloadable && <DropdownMenuItem onSelect={async () => {setBusy(true); setError(''); try {saveZip(await client.export(expert.key, expert.version), `${expert.key}-${expert.version.slice(0,12)}.zip`);} catch (failure) {setError((failure as Error).message);} finally {setBusy(false);}}}>导出原包</DropdownMenuItem>}
        {lifecycle && <DropdownMenuItem onSelect={() => setDialog('lifecycle')}>启停与归档</DropdownMenuItem>}
        <DropdownMenuItem asChild><Link to={`/harness/access?${new URLSearchParams({expert: expert.key})}`}>资产权限</Link></DropdownMenuItem>
    </DropdownMenuContent></DropdownMenu>
        {error && <p role="alert" className="text-caption text-destructive">{error}</p>}
        {dialog === 'copy' && <CreateExpertDialog source={expert} sources={[expert]} client={client} refresh={refresh} close={() => setDialog(undefined)}/>}
        {dialog === 'lifecycle' && <LifecycleDialog expert={expert} client={client} refresh={refresh} close={() => setDialog(undefined)}/>}
    </>;
}
