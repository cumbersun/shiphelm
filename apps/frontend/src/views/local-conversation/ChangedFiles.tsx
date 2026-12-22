import { createContext, useContext, useState } from 'react';
import type { DocumentMaterial } from '../requirement-workflow/runtimeApi';
import { documentHref } from '../requirement-workflow/replyPresentation';
import { MiddlePath } from './MiddlePath';
import { FileTypeIcon } from './FileTypeIcon';
import type { RunEvent } from './session';
import type { OpenConversationFile } from './ConversationMarkdown';

type Change = { path: string; added?: number; removed?: number; href?: string };
export const WorkflowReplyDocumentsContext = createContext<DocumentMaterial[]>([]);
const normalizedPath = (path: string) => {
    try { return decodeURIComponent(path.replace(/^file:\/\//, '')).replace(/\\/g, '/').replace(/^(\.\/)+/, ''); }
    catch { return path; }
};
export function mergeRunDocuments(events: RunEvent[], runID: string, documents: DocumentMaterial[]): Change[] {
    const files = changedFiles(events.filter((event) => event.run_id === runID));
    const seen = new Set<string>();
    for (const material of documents) {
        if (material.sourceRunId !== runID || (material.sourceType === 'LOCAL_FILE' && !material.artifactId)) continue;
        if (seen.has(material.materialId)) continue;
        seen.add(material.materialId);
        const paths = [material.localFileRef?.relativePath, material.filePath].filter((path): path is string => !!path).map(normalizedPath);
        const existing = files.find((file) => paths.includes(normalizedPath(file.path)));
        if (existing) {
            // Keep real tool diff counts, but open the registered material via
            // the existing Workflow preview. Never deduplicate by basename.
            existing.href = documentHref(material);
        } else {
            files.push({ path: material.localFileRef?.relativePath || material.filePath || material.title, href: documentHref(material) });
        }
    }
    return files;
}
export function changedFiles(events: RunEvent[]): Change[] {
    const files = new Map<string, Change>();
    const seen = new Set<string>();
    for (const event of events) {
        const data = event.data;
        if (event.name !== 'tool_result.completed' || !['fileChange', 'patch_apply'].includes(String(data.tool_name)) || data.is_error || data.truncated) continue;
        const key = String(data.call_id || event.seq);
        if (seen.has(key)) continue;
        seen.add(key);
        let changes: unknown;
        try { changes = JSON.parse(String(data.output)); } catch { continue; }
        if (!Array.isArray(changes)) continue;
        for (const item of changes) {
            if (!item || typeof item.path !== 'string') continue;
            const previous = files.get(item.path);
            let added: number | undefined;
            let removed: number | undefined;
            if (typeof item.diff === 'string' && /^@@/m.test(item.diff)) {
                const lines = item.diff.split('\n');
                added = lines.filter((line: string) => line.startsWith('+') && !line.startsWith('+++')).length;
                removed = lines.filter((line: string) => line.startsWith('-') && !line.startsWith('---')).length;
            }
            files.set(item.path, { path: item.path,
                added: previous ? previous.added === undefined || added === undefined ? undefined : previous.added + added : added,
                removed: previous ? previous.removed === undefined || removed === undefined ? undefined : previous.removed + removed : removed });
        }
    }
    return [...files.values()];
}

export function ChangedFiles({ events, runID, onOpenFile }: { events: RunEvent[]; runID: string; onOpenFile?: OpenConversationFile }) {
    const [expanded, setExpanded] = useState(false);
    const documents = useContext(WorkflowReplyDocumentsContext);
    const files = mergeRunDocuments(events, runID, documents);
    const hasDocuments = files.some((file) => file.href);
    if (!files.length) return null;
    return <section className="cli-changed-files" aria-label={hasDocuments ? "本轮文件" : "本轮修改文件"}>
        <header>{hasDocuments ? "本轮" : "已修改"} {files.length} 个文件</header>
        {(expanded ? files : files.slice(0, 3)).map((file) => <button type="button" key={file.href || file.path} title={file.path} disabled={!onOpenFile} onClick={() => onOpenFile?.(file.href || file.path, runID)}>
            <FileTypeIcon path={file.path} /><MiddlePath path={file.path} />{file.added !== undefined && file.removed !== undefined && <small><span className="cli-added">+{file.added}</span> <span className="cli-removed">-{file.removed}</span></small>}
        </button>)}
        {files.length > 3 && <button type="button" className="cli-changed-more" onClick={() => setExpanded(!expanded)}>{expanded ? '收起' : `再显示 ${files.length - 3} 个文件`} <span aria-hidden>⌄</span></button>}
    </section>;
}
