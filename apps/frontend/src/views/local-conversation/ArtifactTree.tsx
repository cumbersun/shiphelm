import { useState } from 'react';
import type { ArtifactCandidate } from './artifactCandidates';
import { ArtifactRow, type ArtifactActions } from './ArtifactRow';
import { FileTypeIcon } from './FileTypeIcon';

export function ArtifactTree({ files, root, onOpen, actions }: { files: ArtifactCandidate[]; root: string; onOpen: (path: string) => void; actions?: ArtifactActions }) {
    return <div className="cli-artifact-tree"><ArtifactFolder name={root} prefix="" files={files} onOpen={onOpen} actions={actions} /></div>;
}
function ArtifactFolder({ name, prefix, files, onOpen, actions }: { name: string; prefix: string; files: ArtifactCandidate[]; onOpen: (path: string) => void; actions?: ArtifactActions }) {
    const [open, setOpen] = useState(true);
    const folders = new Map<string, ArtifactCandidate[]>();
    const direct: ArtifactCandidate[] = [];
    for (const file of files) {
        const rest = file.path.slice(prefix.length); const slash = rest.indexOf('/');
        if (slash < 0) direct.push(file);
        else { const folder = rest.slice(0, slash); folders.set(folder, [...(folders.get(folder) || []), file]); }
    }
    return <div><button className="cli-artifact-folder" aria-expanded={open} onClick={() => setOpen(!open)}><span>{open ? '⌄' : '›'}</span><FileTypeIcon folder /><span>{name}</span><small>{files.length}</small></button>
        <ul hidden={!open}>{[...folders].sort(([a], [b]) => a.localeCompare(b)).map(([folder, items]) => <li key={folder}><ArtifactFolder name={folder} prefix={`${prefix}${folder}/`} files={items} onOpen={onOpen} actions={actions} /></li>)}{direct.sort((a, b) => a.path.localeCompare(b.path)).map((file) => <li key={file.id || file.path}><ArtifactRow file={file} name={file.path.slice(prefix.length)} onOpen={() => onOpen(file.id || file.path)} actions={actions} /></li>)}</ul>
    </div>;
}
