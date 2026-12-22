import { useMemo, useRef, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { PageHeader } from '@/components/layout/PageHeader';
import { Select } from '@/components/ui/select';
import { Button } from '@/components/ui/button';
import type { HarnessClient } from '../api';
import type { Catalog, Identity, OwnedDraft } from '../types';
import { currentExperts } from '../list';
import { saveZip } from '../package-files';
import { SkillLibrary, type SkillBridge } from './library';
import './style.css';

export function SkillsPage({client, identity, catalog, refresh}: {client: HarnessClient; identity: Identity; catalog: Catalog; refresh: () => Promise<void>}) {
    const [params,setParams] = useSearchParams();
    const expert = params.get('expert') ?? '';
    const sources = currentExperts(catalog.experts).filter(item => item.originalPackage && (identity.role === 'admin' || item.capabilities?.edit));
    const working = useRef<OwnedDraft>();
    const [applied, setApplied] = useState<OwnedDraft>();
    const bridge = useMemo<SkillBridge>(() => ({
        request: client.request,
        download: async (id,version) => saveZip(await (await client.raw('skills/export',{id,version})).blob(), `${id}-${version.slice(0,12)}.zip`),
        prepareApply: async () => {
            const source = sources.find(item => item.key === expert);
            if (!source) return null;
            if (working.current?.expert !== expert) working.current = undefined;
            if (!working.current) working.current = await client.request<OwnedDraft>('drafts/create',{expert,baseVersion: source.version});
            return {draftId: working.current.id,draftRevision: working.current.revision};
        },
        applied: result => {
            const row = result as OwnedDraft;
            working.current = row;
            setApplied(row); void refresh();
        },
    }), [client,expert,catalog,refresh]);
    return <><PageHeader title="Skill 库" description="查看和维护完整资源与版本，按固定版本加入专家配置。"/>
        <div className="mb-4 max-w-lg"><label className="field-label">复用到专家<Select aria-label="复用到专家" value={expert} options={[{value:'',label:'仅维护 Skill 库'},...sources.map(item => ({value:item.key,label:item.name ?? item.key}))]} onValueChange={value => {working.current = undefined; setParams({...Object.fromEntries(params),expert:value});}}/></label></div>
        {applied && <div className="mb-4 flex flex-wrap items-center gap-3"><p role="status" className="text-body">已加入 {applied.expert} 的配置，提交后才生效。</p><Button asChild><Link to={`/harness/experts/${encodeURIComponent(applied.expert)}?${new URLSearchParams({draft:applied.id,version:applied.base_version,tab:'skills'})}`}>继续配置专家</Link></Button></div>}
        <SkillLibrary bridge={bridge} identity={identity} draft={expert ? {expert} : undefined}/>
    </>;
}
