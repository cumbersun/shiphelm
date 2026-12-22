import { DocumentTypeIcon, type DocumentType } from './DocumentTypeIcon';
import { IconX } from '@/ui/icons';
import { RequestIcon } from './ExecutionTools';

export function ContextResourceChip({ document, kind, name, description, label, onPreview, onRemove, removeLabel, disabled }: {
    document?: DocumentType; kind: 'document' | 'agent' | 'skill'; name: string; description?: string; label?: string;
    onPreview?: () => void; onRemove?: () => void; removeLabel?: string; disabled?: boolean;
}) {
    const Main = onPreview ? 'button' : 'span';
    return <span className={`cli-context-chip cli-resource-chip cli-resource-chip--${kind}`}>
        <Main type={onPreview ? "button" : undefined} className="cli-resource-chip-main" title={description ? `${name}\n${description}` : name} aria-label={label || `查看已选资源 ${name}`} onClick={onPreview}>
            {kind === 'document' ? <DocumentTypeIcon name={name} {...document} /> : <RequestIcon name={kind} />}
            <span className="cli-resource-chip-name">{name}</span>
            {kind === 'document' && document?.kind === 'LINK' && <span className="cli-resource-chip-kind">{document.linkLabel || 'Lark 链接'}</span>}
            {kind === 'agent' && <span className="cli-resource-chip-kind" aria-hidden="true">Agent</span>}
        </Main>
        {onRemove && <button type="button" className="cli-resource-chip-remove" disabled={disabled} aria-label={removeLabel} onClick={onRemove}><IconX size={14} stroke={1.5} aria-hidden="true" /></button>}
    </span>;
}
