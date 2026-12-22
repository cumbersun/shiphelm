import { useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import { PageHeader } from '@/components/layout/PageHeader';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Disclosure } from '@/components/ui/disclosure';
import { Select } from '@/components/ui/select';
import { ScrollArea } from '@/components/ui/scroll-area';
import { useUnsavedNavigation } from '@/components/forms/useUnsavedNavigation';
import { DiscardChangesDialog } from '@/components/forms/DiscardChangesDialog';
import type { HarnessClient } from './api';
import { harnessMetadata, type HarnessRecordMetadata, type Catalog, type Identity, type OwnedDraft } from './types';
import { RecordCells, recordColumns } from '@/components/ui/record-columns';
import { currentExperts } from './list';
import { fileBase64, MAX_PACKAGE_BYTES } from './package-files';
import { useOpenOwnedDraft } from './expert-actions';

interface ImportReport {
    key: string; name: string; action: 'unchanged' | 'create' | 'new_candidate'; previewDigest: string;
    packageDigest: string; disabledTools: string[]; removedChildren: string[];
    changes: Record<'added' | 'changed' | 'removed' | 'unchanged', string[]>;
    dependencies: {models: string[]; tools: string[]; skills: string[]};
    files: (HarnessRecordMetadata & {path: string; sha256: string})[]; bindings: unknown[]; skillSources?: unknown[]; ignored: string[]; wrapper: string | null;
}
type ImportPayload = {expert: string; baseVersion: string; zipBase64: string; skillZips?: {skillId: string; zipBase64: string}[]};

/** Re-upload the exact preview payload and digest; never auto-retry an uncertain commit. */
export function ExpertImport({client, catalog, identity, refresh}: {client: HarnessClient; catalog: Catalog; identity: Identity; refresh: () => Promise<void>}) {
    const sources = currentExperts(catalog.experts).filter(item => item.originalPackage && (identity.role === 'admin' || item.capabilities?.read));
    const [source, setSource] = useState(sources[0]?.key ?? ''), [file, setFile] = useState<File>();
    const [skills, setSkills] = useState<{file: File; id: string}[]>([]);
    const [report, setReport] = useState<ImportReport>(), [confirmed, setConfirmed] = useState(false);
    const payload = useRef<ImportPayload>(), lock = useRef(false);
    const [busy, setBusy] = useState(false), [error, setError] = useState(''), [notice, setNotice] = useState('');
    const navigation = useUnsavedNavigation(!!file && !notice, busy), openDraft = useOpenOwnedDraft(client, refresh);
    function reset() {setReport(undefined); payload.current = undefined; setConfirmed(false); setError(''); setNotice('');}
    async function preview() {
        if (lock.current) return;
        reset();
        const base = sources.find(item => item.key === source);
        if (!base || !file || file.size + skills.reduce((sum,item) => sum + item.file.size,0) > MAX_PACKAGE_BYTES) {setError('请选择原包，全部 ZIP 合计不得超过 2 MiB。'); return;}
        if (skills.some(item => !/^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$/.test(item.id)) || new Set(skills.map(item => item.id)).size !== skills.length) {setError('请填写原绑定中的唯一 Skill 标识，只能使用小写字母、数字和连字符。'); return;}
        lock.current = true; setBusy(true);
        try {
            const skillZips = await Promise.all(skills.map(async item => ({skillId: item.id, zipBase64: await fileBase64(item.file)})));
            const next: ImportPayload = {expert: base.key, baseVersion: base.version, zipBase64: await fileBase64(file), ...(skillZips.length ? {skillZips} : {})};
            const result = await client.request<ImportReport>('imports/preview', next);
            payload.current = next; setReport(result);
        } catch (failure) {setError((failure as Error).message);}
        finally {lock.current = false; setBusy(false);}
    }
    async function commit() {
        if (lock.current || !report || !payload.current || !confirmed) return;
        lock.current = true; setBusy(true); setError('');
        try {
            const result = await client.request<OwnedDraft & {unchanged?: boolean}>('imports/commit', {...payload.current, previewDigest: report.previewDigest, confirm: true});
            reset();
            if (result.unchanged) {setNotice('已有相同内容版本，未创建或启用新版本。'); return;}
            await openDraft(result, navigation.allowNextNavigation);
        } catch (failure) {reset(); setError((failure as Error).message + '；请先刷新列表核对，重新预检后再操作。');}
        finally {lock.current = false; setBusy(false);}
    }
    return <>
        <PageHeader title="导入专家原包" description="保留原包文件与绑定。先预检，再导入候选；提交配置后才在当前环境生效。" action={<Button variant="secondary" asChild><Link to="/harness">返回专家</Link></Button>}/>
        <div className="max-w-4xl space-y-5">
            <label className="field-label">来源配置<Select aria-label="导入来源配置" value={source} disabled={busy} onValueChange={value => {reset(); setSource(value);}} options={sources.map(item => ({value: item.key, label: `${item.name ?? item.key} · ${item.version.slice(0,12)}`}))}/></label>
            <label className="field-label">专家原包 ZIP<input className="field h-auto" aria-label="专家原包 ZIP" type="file" accept=".zip,application/zip" disabled={busy} onChange={event => {reset(); setFile(event.target.files?.[0]);}}/></label>
            <label className="field-label">公共 Skill 原包（可选）<input className="field h-auto" aria-label="公共 Skill 原包" type="file" multiple accept=".zip,application/zip" disabled={busy} onChange={event => {reset(); setSkills(Array.from(event.target.files ?? []).map(item => ({file: item, id: item.name.replace(/\.zip$/i,'')})));}}/></label>
            {skills.map((item,index) => <label key={index} className="field-label">{item.file.name} 的原 Skill 标识<input className="field" aria-label={`${item.file.name} 的原 Skill 标识`} value={item.id} disabled={busy} onChange={event => {reset(); setSkills(previous => previous.map((row,i) => i === index ? {...row, id: event.target.value} : row));}}/></label>)}
            <Button disabled={busy || !file || !source} aria-busy={busy} onClick={preview}>预检原包</Button>
            {error && <p role="alert" className="text-body text-destructive">{error}</p>}{notice && <p role="status" className="text-body">{notice}</p>}
            {report && <section className="space-y-4" aria-label="原包预检结果">
                <h2 className="text-section font-semibold">{report.name} · {report.key}</h2>
                <p className="text-body">{report.action === 'unchanged' ? '已有相同内容版本' : report.action === 'create' ? '新建专家候选' : '已有专家的新候选，不覆盖未提交配置'}</p>
                <p className="text-body">新增 {report.changes.added.length} / 修改 {report.changes.changed.length} / 移除 {report.changes.removed.length} / 未变 {report.changes.unchanged.length}</p>
                <p className="text-body">模型：{report.dependencies.models.join('、') || '无'}；Skill：{report.dependencies.skills.join('、') || '无'}</p>
                <Disclosure title="工具、绑定与完整文件差异"><div className="space-y-3">
                    <pre className="harness-code">{JSON.stringify({tools: report.dependencies.tools, disabledTools: report.disabledTools, removedChildren: report.removedChildren, bindings: report.bindings, skillSources: report.skillSources, ignored: report.ignored, wrapper: report.wrapper},null,2)}</pre>
                    <ScrollArea horizontal label="导入文件差异" className="table-wrap"><table className="data-table compact-list min-w-[1200px]"><thead><tr><th>文件</th><th>变化</th><th>SHA-256</th>{recordColumns.map(label => <th key={label}>{label}</th>)}</tr></thead><tbody>{report.files.map(item => <tr key={item.path}><td>{item.path}</td><td>{report.changes.added.includes(item.path) ? '新增' : report.changes.changed.includes(item.path) ? '修改' : '未变'}</td><td><code className="break-all">{item.sha256}</code></td><RecordCells record={harnessMetadata(item)} /></tr>)}{report.changes.removed.map(path => <tr key={path}><td>{path}</td><td>移除</td><td>—</td><RecordCells record={{}} /></tr>)}</tbody></table></ScrollArea>
                </div></Disclosure>
                <label className="flex items-center gap-2 text-ui"><Checkbox checked={confirmed} disabled={busy} onChange={event => setConfirmed(event.target.checked)}/>已核对文件、模型与工具绑定差异</label>
                <Button disabled={busy || !confirmed} aria-busy={busy} onClick={commit}>确认导入候选</Button>
            </section>}
        </div>
        <DiscardChangesDialog open={navigation.open} onContinue={navigation.cancel} onDiscard={navigation.discard}/>
    </>;
}
