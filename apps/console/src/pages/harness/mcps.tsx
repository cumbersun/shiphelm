import { recordColumns, recordWidths, RecordCells } from '@/components/ui/record-columns';
import { harnessMetadata, type HarnessRecordMetadata } from './types';
import { PersonLabel } from '@/components/ui/user-avatar';
import { useRef, useState } from 'react';
import { PageHeader } from '@/components/layout/PageHeader';
import { DataTable } from '@/components/ui/data-table';
import { Button } from '@/components/ui/button';
import { Disclosure } from '@/components/ui/disclosure';
import { EmptyState, ErrorState, PageSkeleton } from '@/components/states';
import { useResource } from '@/lib/useResource';
import { formatDate } from '@/lib/utils';
import type { HarnessClient } from './api';
import { McpServiceDialog, mcpEditor, mcpEditorConfiguration, type McpConfiguration, type McpEditing } from './mcp-service-dialog';

interface Server extends HarnessRecordMetadata {key: string; revision: string; managed?: boolean; display_name?: string; status?: 'active' | 'inactive'; archived?: boolean; health: 'healthy' | 'degraded' | 'unknown'; active_count: number; total_count?: number; last_synced_at: string | null; updated_by: string | null}
interface McpDetail {key: string; revision: string; configuration?: McpConfiguration; tools: {status: string; public_name?: string; tool: {name: string; description?: string; inputSchema: unknown; outputSchema?: unknown}}[]}
interface SyncResult {outcome: 'ok' | 'busy' | 'failed'; diff?: {added: string[]; updated: string[]; removed: string[]} | null}
export function SystemMcps({client}: {client: HarnessClient}) {
    const resource = useResource(() => client.request<{servers: Server[]; management?: {authenticationModes: string[]}}>('system-mcps/list', {}), 'system-mcps');
    const [detail, setDetail] = useState<McpDetail>(), [notice, setNotice] = useState(''), [error, setError] = useState(''), [busy, setBusy] = useState(false);
    const lock = useRef(false), generation = useRef(0);
    const [editing, setEditing] = useState<McpEditing>(), [open, setOpen] = useState(false), [formError, setFormError] = useState('');
    async function action(kind: 'read' | 'sync' | 'edit' | 'archive' | 'restore', server: Server) {
        if (lock.current) return;
        lock.current = true; setBusy(true); setError(''); setNotice(''); const request = ++generation.current;
        try {
            if (kind === 'read' || kind === 'edit') {
                const result = await client.request<McpDetail>('system-mcps/read', {key: server.key});
                if (request === generation.current) {
                    if (kind === 'edit') {setEditing(mcpEditor(result.configuration,result.revision)); setFormError(''); setOpen(true);} else setDetail(result);
                }
            } else if (kind === 'sync') {
                const result = await client.request<SyncResult>('system-mcps/sync', {key: server.key});
                setDetail(undefined);
                setNotice(result.outcome === 'ok' ? `同步成功：新增 ${result.diff!.added.length}，更新 ${result.diff!.updated.length}，停用 ${result.diff!.removed.length}` : result.outcome === 'busy' ? '已有同步进行中，请稍后刷新。' : '同步失败，已保留原目录，请核对服务与系统配置。');
                await resource.refresh();
            } else {
                await client.request('system-mcps/archive', {key: server.key, revision: String(server.revision), archived: kind === 'archive'});
                setDetail(undefined); setNotice(kind === 'archive' ? '服务已归档，专家不能继续调用；可随时恢复服务。' : '服务已恢复。'); await resource.refresh();
            }
        } catch (failure) {if (request === generation.current) setError((failure as Error).message);}
        finally {lock.current = false; setBusy(false);}
    }
    async function save() {
        if(!editing || lock.current) return;
        let configuration: McpConfiguration;
        try {configuration = mcpEditorConfiguration(editing);} catch(failure) {setFormError((failure as Error).message); return;}
        lock.current = true; setBusy(true); setFormError('');
        try {await client.request('system-mcps/save',{configuration,revision:editing.revision}); setOpen(false); setNotice('服务配置已保存。同步目录后，可在专家的“工具”中选择并提交。'); await resource.refresh();}
        catch(failure) {setFormError((failure as Error).message);}
        finally {lock.current = false; setBusy(false);}
    }
    return <>
        <PageHeader title="MCP 管理" description="登记服务、同步工具目录，再到专家配置中选择工具并提交。" action={<div className="flex gap-2"><Button variant="secondary" disabled={resource.loading || busy} onClick={resource.refresh}>刷新目录</Button>{resource.data?.management && <Button disabled={busy} onClick={() => {setEditing(mcpEditor()); setFormError(''); setOpen(true);}}>新增 MCP</Button>}</div>}/>
        {!resource.data ? resource.error ? <ErrorState message={resource.error.message} onRetry={resource.refresh}/> : <PageSkeleton variant="table"/> : <div className="space-y-5">
            {resource.error && <p role="alert" className="text-body text-destructive">刷新失败，以下为上次读取状态。{resource.error.message}</p>}
            {!resource.data.servers.length && <EmptyState message="尚未配置系统 MCP 服务"/>}
            {!!resource.data.servers.length && <DataTable label="MCP 服务列表" className="compact-list harness-mcps"
                columns={['服务名称', '服务标识', '状态', '同步情况', '可用工具数', '工具总数', '最近成功（UTC+08）', '配置来源', ...recordColumns, '操作']}
                widths={[null, 140, 84, 124, 88, 80, 160, 90, ...recordWidths, 320]}>
                {resource.data.servers.map(server => <tr key={server.key}>
                    <td>{server.display_name || '—'}</td><td>{server.key}</td>
                    <td>{server.archived ? '已归档' : server.status === 'inactive' ? '已停用' : server.status === 'active' ? '已启用' : '—'}</td>
                    <td>{{healthy:'同步正常', degraded:'上次同步失败', unknown:'尚未同步'}[server.health]}</td>
                    <td>{server.active_count}</td><td>{server.total_count ?? server.active_count}</td>
                    <td>{server.last_synced_at ? formatDate(server.last_synced_at) : '—'}</td>
                    <td>{server.managed ? '后台管理' : 'Nacos'}</td>
                    <RecordCells record={harnessMetadata(server)} />
                    <td><div className="flex items-center gap-1"><Button size="sm" variant="subtle" disabled={busy} onClick={() => action('read',server)}>查看工具</Button>{!server.archived && <><Button size="sm" variant="subtle" disabled={busy} aria-busy={busy} onClick={() => action('sync',server)}>同步目录</Button>{server.managed && <Button size="sm" variant="subtle" disabled={busy} onClick={() => action('edit',server)}>编辑服务</Button>}</>}{server.managed && <Button size="sm" variant="subtle" disabled={busy} onClick={() => action(server.archived ? 'restore' : 'archive',server)}>{server.archived ? '恢复服务' : '归档服务'}</Button>}</div></td>
                </tr>)}
            </DataTable>}
            {notice && <p role="status" className="text-body">{notice}</p>}{error && <p role="alert" className="text-body text-destructive">{error}</p>}
            {detail && <section className="space-y-3"><h2 className="text-section font-semibold">{detail.key} · 修订 {detail.revision} · {detail.tools.length} 个工具</h2>{detail.tools.map(item => <Disclosure key={item.tool.name} title={`${item.tool.name} · ${item.status === 'active' ? '可用' : '已停用'}`}><p className="mb-3 text-body whitespace-pre-wrap">{item.tool.description}</p>{item.public_name && <p className="muted-text text-caption">专家中名称：{item.public_name}</p>}<pre className="harness-code">{JSON.stringify(item.tool.inputSchema,null,2)}</pre>{item.tool.outputSchema !== undefined && <pre className="harness-code">{JSON.stringify(item.tool.outputSchema,null,2)}</pre>}</Disclosure>)}</section>}
        </div>}
        <McpServiceDialog value={editing} onChange={setEditing} open={open} onOpenChange={setOpen} onAfterClose={() => setEditing(undefined)} busy={busy} error={formError} onSubmit={() => void save()}/>
    </>;
}
