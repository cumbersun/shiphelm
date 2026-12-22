import { useRef, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { PageHeader } from '@/components/layout/PageHeader';
import { Button } from '@/components/ui/button';
import { Select } from '@/components/ui/select';
import { ErrorState, PageSkeleton } from '@/components/states';
import { DiscardChangesDialog } from '@/components/forms/DiscardChangesDialog';
import { useUnsavedChanges } from '@/components/forms/useUnsavedChanges';
import { useUnsavedNavigation } from '@/components/forms/useUnsavedNavigation';
import { useResource } from '@/lib/useResource';
import type { HarnessClient } from './api';
import type { AccessPolicy, Catalog, Expert, Identity } from './types';
import { currentExperts } from './list';

export function ExpertAccess({client, catalog, identity, refresh}: {client: HarnessClient; catalog: Catalog; identity: Identity; refresh: () => Promise<void>}) {
    const [params, setParams] = useSearchParams();
    const experts = currentExperts(catalog.experts), source = experts.find(item => item.key === params.get('expert')) ?? experts[0];
    return <><PageHeader title="资产权限" description="维护专家所有者、协作编辑与只读账号；业务数据的访问范围仍由原业务接口校验。"/>
        {source ? <AccessForm key={source.key} source={source} client={client} identity={identity} refresh={refresh}
            select={(next: string) => setParams({...Object.fromEntries(params), expert: next})} options={experts.map(item => ({value: item.key, label: item.name ?? item.key}))}/> : <p className="text-body">暂无可查看的专家。</p>}
    </>;
}
function AccessForm({source, client, identity, refresh, select, options}: {source: Expert; client: HarnessClient; identity: Identity; refresh: () => Promise<void>; select: (key: string) => void; options: {value: string; label: string}[]}) {
    const resource = useResource(() => client.request<AccessPolicy>('experts/access/read', {key: source.key}), source.key);
    const [policy, setPolicy] = useState<AccessPolicy>(), [values, setValues] = useState<{owner: string; editors: string; viewers: string}>();
    const [busy, setBusy] = useState(false), [error, setError] = useState(''), [notice, setNotice] = useState(''), lock = useRef(false);
    const current = policy ?? resource.data;
    const original = {owner: current?.owner ?? '', editors: current?.editors?.join('\n') ?? '', viewers: current?.viewers?.join('\n') ?? ''};
    const form = values ?? original;
    const dirty = JSON.stringify(form) !== JSON.stringify(original);
    const leave = useUnsavedChanges(dirty,busy), navigation = useUnsavedNavigation(dirty,busy);
    const manage = !!current && (identity.role === 'admin' || current.capabilities?.manage === true);
    async function save(event: React.FormEvent) {
        event.preventDefault(); if (!current || lock.current || !manage) return;
        lock.current = true; setBusy(true); setError(''); setNotice('');
        const names = (text: string) => text.split('\n').map(name => name.trim()).filter(Boolean);
        try {
            const result = await client.request<AccessPolicy>(current.revision ? 'experts/access/save' : 'experts/access/assign', current.revision
                ? {key: source.key, owner: form.owner.trim(), revision: current.revision, editors: names(form.editors), viewers: names(form.viewers)}
                : {key: source.key, owner: form.owner.trim(), version: source.version});
            setPolicy({...current,...result}); setValues(undefined); setNotice('权限已保存并记录审计。'); await refresh();
        } catch (failure) {setError((failure as Error).message + '；当前输入保留，请重新读取权限后核对。');}
        finally {lock.current = false; setBusy(false);}
    }
    return <div className="max-w-3xl space-y-5">
        <Select aria-label="权限所属专家" value={source.key} options={options} disabled={busy} onValueChange={next => leave.requestLeave(() => select(next))}/>
        {!current ? resource.error ? <ErrorState message={resource.error.message} onRetry={resource.refresh}/> : <PageSkeleton variant="detail"/> : <form className="space-y-4" onSubmit={save}>
            <p className="muted-text text-body">{current.revision ? `权限修订 ${current.revision}` : '此旧专家尚未分配所有者，仅管理员可指定。'}</p>
            <label className="field-label">所有者<input className="field" aria-label="资产所有者" required value={form.owner} disabled={busy || identity.role !== 'admin'} onChange={event => setValues({...form,owner: event.target.value})}/></label>
            {manage && <><label className="field-label">协作编辑账号（每行一个）<textarea className="field h-auto min-h-24" aria-label="专家协作编辑账号" value={form.editors} disabled={busy || !current.revision} onChange={event => setValues({...form,editors: event.target.value})}/></label>
                <label className="field-label">只读账号（每行一个）<textarea className="field h-auto min-h-24" aria-label="专家只读账号" value={form.viewers} disabled={busy || !current.revision} onChange={event => setValues({...form,viewers: event.target.value})}/></label></>}
            {error && <p role="alert" className="text-body text-destructive">{error}</p>}{notice && <p role="status" className="text-body">{notice}</p>}
            <div className="flex gap-2"><Button type="button" variant="secondary" disabled={busy} onClick={() => leave.requestLeave(() => {setPolicy(undefined); setValues(undefined); void resource.refresh();})}>重新读取权限</Button>{manage && <Button type="submit" disabled={busy || !dirty || !form.owner.trim()} aria-busy={busy}>保存专家权限</Button>}</div>
        </form>}
        <DiscardChangesDialog open={!!leave.pending || navigation.open} onContinue={() => {leave.cancel(); navigation.cancel();}} onDiscard={() => {leave.discard(); navigation.discard();}}/>
    </div>;
}
