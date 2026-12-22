import { recordColumns, recordWidths, RecordCells } from '@/components/ui/record-columns';
import { harnessMetadata } from './types';
import { PersonLabel } from '@/components/ui/user-avatar';
import { useEffect, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { PageHeader } from '@/components/layout/PageHeader';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Input } from '@/components/ui/input';
import { Checkbox } from '@/components/ui/checkbox';
import { IconButton } from '@/components/ui/icon-button';
import { OptionLabel } from '@/components/ui/option-label';
import { IconArchive, IconCircleCheck, IconCircleX, IconClock, IconInfoCircle, IconSearch, IconMessage2Ai, IconRefresh } from '@/components/ui/icons';
import { DataTable } from '@/components/ui/data-table';
import { EmptyState } from '@/components/states';
import type { HarnessClient } from './api';
import type { Catalog, Expert, Identity, PublicConfig } from './types';
import { CreateExpertDialog, ExpertActions } from './expert-actions';

const statusOptions = [
    { value: 'archived', label: '已归档', icon: IconArchive, iconTone: 'slate' },
    { value: 'disabled', label: '已停用', icon: IconCircleX, iconTone: 'amber' },
    { value: 'active', label: '已启用', icon: IconCircleCheck, iconTone: 'green' },
    { value: 'inactive', label: '未生效', icon: IconClock, iconTone: 'slate' },
];

function expertMetadata(expert: Expert) {
    const latest = [expert, expert.publication, expert.lifecycle]
        .filter(row => row?.updated_at)
        .sort((a, b) => Date.parse(b!.updated_at!) - Date.parse(a!.updated_at!))[0];
    return harnessMetadata({ ...expert, updated_at: latest?.updated_at, updated_by: latest ? latest.updated_by : expert.updated_by });
}

export function currentExperts(experts: Expert[]) {
    const grouped = new Map<string, Expert>();
    for (const expert of experts) {
        const previous = grouped.get(expert.key);
        if (!previous || expert.active || (!previous.active && expert.publication?.version === expert.version)) grouped.set(expert.key, expert);
    }
    return [...grouped.values()].sort((a, b) => (a.name ?? a.key).localeCompare(b.name ?? b.key, 'zh'));
}
export function ExpertList({client, catalog, identity, config, loading, error, refresh}: {
    client: HarnessClient; catalog: Catalog; identity: Identity; config: PublicConfig; loading: boolean; error?: Error; refresh: () => Promise<void>;
}) {
    const [params, setParams] = useSearchParams();
    const query = params.get('q') ?? '';
    const archived = params.get('archived') === '1';
    const [draft, setDraft] = useState(query);
    const [includeArchived, setIncludeArchived] = useState(archived);
    const pending = draft.trim() !== query || includeArchived !== archived;
    const [creating, setCreating] = useState(false);
    useEffect(() => {
        setDraft(query);
        setIncludeArchived(archived);
    }, [query, archived]);

    function applyFilters(text: string, showArchived: boolean) {
        const next = new URLSearchParams(params);
        if (text) next.set('q', text); else next.delete('q');
        if (showArchived) next.set('archived', '1'); else next.delete('archived');
        setDraft(text);
        setIncludeArchived(showArchived);
        setParams(next);
    }
    const experts = currentExperts(catalog.experts);
    const sources = experts.filter(item => item.originalPackage && (identity.role === 'admin' || item.capabilities?.read));
    const visible = experts.filter(expert => (archived || expert.lifecycle?.state !== 'archived') && `${expert.name} ${expert.key} ${expert.model} ${expert.declaredModel ?? ''}`.toLowerCase().includes(query.toLowerCase()));
    return <>
        <PageHeader title="Abee Harness" action={<>
            <Button variant="secondary" asChild><Link to={`trial?${params}`}>对话试用</Link></Button>
            {config.importEnabled && identity.role !== 'viewer' && <Button variant="secondary" asChild><Link to={`imports?${params}`}>导入原包</Link></Button>}
            {config.copyEnabled && identity.role !== 'viewer' && <Button disabled={!sources.length} onClick={() => setCreating(true)}>新建专家</Button>}
        </>} />
        <form className="page-toolbar" onSubmit={event => {
            event.preventDefault();
            if (pending && !loading) applyFilters(draft.trim(), includeArchived);
        }}>
            <div className="search-control flex w-full max-w-xs items-center rounded-md pl-2.5">
                <IconSearch aria-hidden="true" />
                <Input aria-label="搜索专家" placeholder="搜索专家名称、标识或模型" value={draft}
                    onChange={event => setDraft(event.target.value)}
                    onKeyDown={event => { if (event.key === 'Enter' && (event.nativeEvent.isComposing || event.keyCode === 229)) event.preventDefault(); }} />
            </div>
            <label className="flex items-center gap-2 text-ui"><Checkbox checked={includeArchived} onChange={event => setIncludeArchived(event.target.checked)} />显示已归档</label>
            <Button type="submit" variant={pending ? 'default' : 'secondary'} disabled={loading || !pending}>筛选</Button>
            <Button variant="subtle" disabled={!draft && !query && !archived && !includeArchived} onClick={() => applyFilters('', false)}>清除</Button>
            <IconButton label="刷新专家" variant="subtle" disabled={loading} aria-busy={loading} onClick={refresh}><IconRefresh aria-hidden="true" /></IconButton>
            <div className="ml-auto flex shrink-0 items-center gap-1">
                <span className="muted-text text-caption">{visible.length} 个专家</span>
                <IconButton variant="subtle" label="维护业务专家配置，提交后在当前环境生效，保留版本回退。"><IconInfoCircle aria-hidden="true" /></IconButton>
            </div>
        </form>
        {error && <p role="alert" className="mb-4 text-body text-destructive">刷新失败，当前显示上次加载的数据。{error.message}</p>}
        {visible.length ? <DataTable label="专家列表" className="compact-list harness-experts"
            columns={['专家名称', '专家标识', '所有者', '状态', '模型', 'Skill 数', '工具数', '当前版本', '提交修订', ...recordColumns, '操作']}
            widths={[null, 172, 108, 96, 166, 72, 72, 128, 82, ...recordWidths, 144]}>
            {visible.map(expert => <tr key={expert.key}>
                    <td><Link className="flex items-center gap-2 hover:underline" to={`experts/${encodeURIComponent(expert.key)}?${params}`}><IconMessage2Ai aria-hidden="true" data-icon-tone="slate" /><span className="truncate">{expert.name ?? expert.key}</span></Link></td>
                    <td title={expert.key}><Badge><code className="truncate">{expert.key}</code></Badge></td>
                    <td><PersonLabel name={expert.owner ?? ''} /></td>
                    <td><OptionLabel options={statusOptions} value={expert.lifecycle?.state === 'archived' || expert.lifecycle?.state === 'disabled' ? expert.lifecycle.state : expert.active ? 'active' : 'inactive'} /></td>
                    <td><Badge><span className="truncate">{expert.declaredModel === 'inherit' ? '跟随请求' : expert.declaredModel ?? expert.model}</span></Badge></td>
                    <td>{expert.skills.length}</td><td>{expert.tools.length}</td>
                    <td title={expert.version}><Badge><code>{expert.version.slice(0,12)}</code></Badge></td>
                    <td><Badge>{expert.publication?.revision ?? 0}</Badge></td>
                    <RecordCells record={expertMetadata(expert)} />
                    <td><div className="flex items-center gap-1"><Button asChild size="sm" variant="subtle"><Link to={`experts/${encodeURIComponent(expert.key)}?${params}`}>{identity.role === 'admin' || expert.capabilities?.edit ? '配置专家' : '查看配置'}</Link></Button><ExpertActions expert={expert} identity={identity} config={config} client={client} refresh={refresh}/></div></td>
                </tr>)}
        </DataTable> : <EmptyState message={query || archived ? '没有匹配的专家，请调整筛选' : '暂无专家'} />}
        {creating && <CreateExpertDialog client={client} sources={sources} refresh={refresh} close={() => setCreating(false)}/>}
    </>;
}
