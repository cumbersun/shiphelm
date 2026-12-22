import { request } from '@/utils/request';
import { allPages, conversationAPI, localGet, LocalGatewayError, type Workspace } from './api';
import { artifactCandidates, type ArtifactCandidate } from './artifactCandidates';
import { resolveFileLink } from './fileLinks';
import { terminal, type Run, type RunEvent, type Snapshot } from './session';

export type RegisteredArtifact = { id: string; file_path: string; gateway_id: string; status: 'published' | 'unpublished'; published_at: string | null; sources: Record<string, { run_id: string }> };
type RegistryRun = Run & { conversation_id?: string; workspace_ref?: string; gateway_id?: string };
export type ArtifactFilter = 'all' | 'conversation' | 'unpublished' | 'published';
export function filterArtifacts(files: ArtifactCandidate[], filter: ArtifactFilter, conversationID: string) {
    return files.filter((file) => filter === 'all' || (filter === 'conversation' ? file.conversations?.includes(conversationID) : file.status === filter));
}

export async function loadRegisteredArtifacts(input: { workItemID: string; conversationID: string; directory: Workspace; snapshot: Snapshot; gatewayID?: string; synced: Map<string,string>; disposed: () => boolean }): Promise<{ files: ArtifactCandidate[]; warning: string }> {
    const { workItemID, conversationID, directory, snapshot, gatewayID, synced, disposed } = input;
    const base = `/work-items/${encodeURIComponent(workItemID)}`;
    const read = () => allPages<RegisteredArtifact>(`${base}/artifacts`);
    // Persisted associations remain usable even when historical event retention
    // or local connectivity prevents a new backfill.
    let rows = await read();
    let warning = '';
    try {
        const history = await allPages<RegistryRun>(`${base}/artifact-runs`);
        const runs = new Map(history.map((run) => [run.id, run]));
        for (const run of snapshot.runs ?? []) runs.set(run.id, { ...runs.get(run.id), ...run, conversation_id: conversationID });
        const messages = new Map<string, Awaited<ReturnType<typeof conversationAPI.messages>>>();
        for (const run of [...runs.values()].filter((r) => terminal(r.status)).reverse()) {
            if (disposed()) return { files: [], warning: '' };
            if (gatewayID && run.gateway_id && run.gateway_id !== gatewayID) continue;
            const owner = run.conversation_id || conversationID;
            let finalText = run.status === 'completed' ? (owner === conversationID ? snapshot.messages.find((m) => m.role === 'assistant' && m.run_id === run.id)?.content : undefined) ?? run.final_text ?? '' : '';
            if (!finalText && run.status === 'completed' && owner !== conversationID) {
                if (!messages.has(owner)) messages.set(owner, await conversationAPI.messages(owner));
                finalText = messages.get(owner)!.find((m) => m.role === 'assistant' && m.run_id === run.id)?.content ?? '';
            }
            const revision = JSON.stringify([directory.workspace_ref, run.status, run.persisted_through_seq, finalText]);
            if (synced.get(run.id) === revision) continue;
            const events = new Map<number, RunEvent>(); let after = 0;
            let incomplete = false;
            while (after < run.persisted_through_seq) {
                const page = await conversationAPI.events(run.id, after);
                let next = after;
                for (const event of page) if (event.run_id === run.id) { events.set(event.seq,event); next = Math.max(next,event.seq); }
                if (next === after) { incomplete = true; warning = '部分历史文件事件已不可用，已保存的产物关联和最终回复链接仍保留。'; break; }
                after = next;
            }
            for (const event of snapshot.events?.[run.id] ?? []) if (event.run_id === run.id) events.set(event.seq,event);
            const items = [...events.values()];
            const ref = run.workspace_ref || items.find((e) => e.name === 'run.started')?.data.workspace_ref;
            let root: string | undefined;
            if (typeof ref === 'string') {
                try { root = (await localGet<Workspace>(`/workspaces/resolve?${new URLSearchParams({ conversation_id: owner,run_id: run.id,workspace_ref: ref })}`)).path; }
                catch { warning = '部分历史工作目录无法解析，相关相对路径暂未补录；已有产物关联仍保留。'; }
            }
            const candidates = artifactCandidates([{ id:run.id,events:items,root,finalText }],directory.path);
            const evidence = [];
            for (const file of candidates) {
                if (disposed()) return { files: [], warning: '' };
                try {
                    const info = await localGet<{type:string}>(`/files/stat?${new URLSearchParams({workspace_ref:directory.workspace_ref,path:file.path})}`);
                    if (info.type === 'file' && file.evidence) evidence.push(file.evidence);
                } catch (error) {
                    if (error instanceof LocalGatewayError && ['file_unavailable','not_regular_file','path_outside_workspace'].includes(error.message)) continue;
                    throw error;
                }
            }
            for (let offset=0;offset<evidence.length;offset+=100) {
                if (disposed()) return { files: [], warning: '' };
                await request.post(`/api/execution${base}/artifacts/sync`,{items:evidence.slice(offset,offset+100)},{skipErrorToast:true});
            }
            if (!incomplete && (typeof ref !== 'string' || root)) synced.set(run.id,revision);
        }
    } catch (error) { warning = error instanceof Error ? error.message : '产物关联同步失败，请重试'; }
    try { rows = await read(); }
    catch { warning = '产物列表更新失败，暂时保留已有记录，请重试'; }
    return { warning, files: rows.flatMap((row): ArtifactCandidate[] => {
        // Registry paths are decoded filesystem names, not Markdown URLs.
        // Encode components before the URL resolver so '%' and ':12' stay literal.
        if (!row.file_path.startsWith('/')) return [];
        const parent = row.file_path.slice(0,row.file_path.lastIndexOf('/')) || '/';
        let path = row.file_path.slice(row.file_path.lastIndexOf('/') + 1);
        let group = parent;
        try { path = resolveFileLink(row.file_path.split('/').map(encodeURIComponent).join('/'),directory.path).path; group = directory.path; } catch { /* A registered artifact may belong to another conversation's directory. */ }
        return [{ path, absolutePath:row.file_path,directoryGroup:group,change:'关联文件',id:row.id,status:row.status,conversations:Object.keys(row.sources),gatewayID:row.gateway_id,publishedAt:row.published_at,unavailable:!!gatewayID && row.gateway_id !== gatewayID }];
    }) };
}
