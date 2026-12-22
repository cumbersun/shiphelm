import type { RunEvent } from './session';
import { isLocalFileLink, resolveFileLink } from './fileLinks';
import { unified } from 'unified';
import remarkParse from 'remark-parse';

const markdownParser = unified().use(remarkParse);
type MarkdownNode = ReturnType<typeof markdownParser.parse>['children'][number];

export type ArtifactEvidence = { run_id: string; source: 'reply_link' | 'file_change'; raw_path: string; root?: string; event_seq?: number };
export type ArtifactCandidate = { path: string; absolutePath?: string; directoryGroup?: string; change: '新增' | '修改' | '新增或修改' | '关联文件'; evidence?: ArtifactEvidence; id?: string; status?: 'published' | 'unpublished'; conversations?: string[]; gatewayID?: string; publishedAt?: string | null; unavailable?: boolean };
export type ArtifactRun = { events: RunEvent[]; root?: string; finalText?: string; id?: string };

// Parse Markdown, not arbitrary path-shaped text. Code, images and raw HTML
// are deliberately excluded; reference-style links follow the same rule.
function replyLinks(text: string): string[] {
    const tree = markdownParser.parse(text);
    const definitions = new Map<string, string>();
    const links: string[] = [];
    const walk = (nodes: MarkdownNode[], visit: (node: MarkdownNode) => void) => {
        for (const node of nodes) {
            visit(node);
            if ('children' in node) walk(node.children, visit);
        }
    };
    walk(tree.children, (node) => {
        if (node.type === 'definition' && !definitions.has(node.identifier)) definitions.set(node.identifier, node.url);
    });
    walk(tree.children, (node) => {
        const href = node.type === 'link' ? node.url : node.type === 'linkReference' ? definitions.get(node.identifier) : undefined;
        if (href && isLocalFileLink(href)) links.push(href);
    });
    return links;
}

export function artifactCandidates(runs: ArtifactRun[], directory: string): ArtifactCandidate[] {
    const files = new Map<string, ArtifactCandidate>();
    for (const run of runs) {
        for (const href of replyLinks(run.finalText ?? '')) {
            try {
                if (!href.startsWith('/') && !/^file:/i.test(href) && !run.root) continue;
                // Resolve against the recorded cwd before checking the explicitly
                // authorized artifact directory (which may be outside cwd).
                const absolute = href.startsWith('/') || /^file:/i.test(href) ? href : `${run.root!.replace(/\/$/, '')}/${href}`;
                const { path } = resolveFileLink(absolute, directory);
                if (!files.has(path)) files.set(path, { path, change: '关联文件', ...(run.id ? { evidence: { run_id: run.id, source: 'reply_link', raw_path: href, root: run.root } as ArtifactEvidence } : {}) });
            } catch { /* Invalid links or outside the selected directory. */ }
        }
        const seen = new Set<string>();
        for (const event of [...run.events].sort((a, b) => a.seq - b.seq)) {
            const d = event.data;
            if (event.name !== 'tool_result.completed' || !['fileChange', 'patch_apply'].includes(String(d.tool_name)) || d.is_error || d.truncated) continue;
            const key = String(d.call_id ?? event.seq); if (seen.has(key)) continue; seen.add(key);
            let changes: unknown; try { changes = JSON.parse(String(d.output)); } catch { continue; }
            if (!Array.isArray(changes)) continue;
            for (const item of changes) {
                if (!item || typeof item.path !== 'string') continue;
                try {
                    // Resolve relative paths against the recorded Run cwd, never
                    // the currently selected cwd. Final containment is enforced
                    // again by Gateway when the file is read.
                    if (!item.path.startsWith('/') && !run.root) continue;
                    const absolute = item.path.startsWith('/') ? item.path : new URL(item.path, `file://${run.root!.replace(/\/$/, '')}/`).pathname;
                    const { path } = resolveFileLink(absolute, directory);
                    const kind = typeof item.kind === 'object' ? item.kind?.type : item.kind;
                    if (kind === 'delete') { files.delete(path); continue; }
                    files.set(path, { path, change: kind === 'add' ? '新增' : kind === 'update' ? '修改' : '新增或修改', ...(run.id ? { evidence: { run_id: run.id, source: 'file_change', raw_path: item.path, root: run.root, event_seq: event.seq } as ArtifactEvidence } : {}) });
                } catch { /* Outside the selected artifact directory. */ }
            }
        }
    }
    return [...files.values()];
}

export function sensitiveArtifact(path: string): boolean {
    return path.split('/').some((part) => /^(?:\.env(?:\..*)?|\.ssh|\.aws|\.git|id_rsa|id_ed25519|credentials(?:\..*)?)$/i.test(part)) || /\.(?:pem|key|p12|pfx)$/i.test(path);
}
