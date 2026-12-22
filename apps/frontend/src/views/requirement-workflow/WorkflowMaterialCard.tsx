import { WorkflowImageThumbnail } from './WorkflowImageThumbnail';
import type { DocumentMaterial } from './runtimeApi';
import { documentTitle, WorkflowCategoryBadge, WorkflowDocumentIcon } from './WorkflowDocumentAppearance';
import { DocumentTypeIcon, type DocumentType } from '../local-conversation/DocumentTypeIcon';
import { useEffect, useId, useState, type MouseEvent, type ReactNode } from 'react';
import { IconFolder as Folder, IconCheck as Check, IconDownload as Download, IconEye as Eye, IconExternalLink as ExternalLink, IconFileSearch as FileSearch, IconHistory as History, IconDotsVertical as MoreVertical, IconPencil as Pencil, IconRefresh as RotateCcw, IconUpload as Upload, IconX as X } from '@/ui/icons';
import { Tooltip } from '@gate/gate-ui';
import { PopupMenu } from '@/ui';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { downloadArtifactPreviewFile } from '@/utils/artifactMarkdown';
import { FileTypeIcon } from '../local-conversation/FileTypeIcon';
import '../local-conversation/sourceFiles.css';
import '@/components/execution-workspace/ArtifactSurface.css';
import { canEditMaterial, type Material } from './model';
import { useMaterialMenu } from './MaterialMenuBoundary';

export function downloadMaterial(material: Material) {
    if (material.read !== 'ready') return;
    if (material.blob) {
        const url = URL.createObjectURL(material.blob);
        const link = document.createElement('a');
        link.href = url; link.download = material.name; link.click();
        setTimeout(() => URL.revokeObjectURL(url), 1000);
    } else if (material.body) {
        const extension = material.format === 'html' ? '.html' : '.md';
        const name = /\.[a-z0-9]+$/i.test(material.name) ? material.name : `${material.name}${extension}`;
        downloadArtifactPreviewFile(name, material.body, undefined, material.format);
    }
}

export function MaterialCard({ imagePreview, hidePreviewDownload = false, previewEnabled = true, listStyle, finalDelivery = false, adopted = false, document, material: m, onPreview, previewHref, onPreviewLink, details, selected, onSelect, selectionPresentation = 'checkbox', delivered, disabled, onReveal, onEdit, editEnabled, onVersions, onSources, onExclude, onRetry, selectionLabel, statusLabel, onUpload, onRevoke, onDownload, uploadLabel = '上传到任务', retryLabel = '重试读取' }: {
    imagePreview?: { material: DocumentMaterial; url: string };
    previewHref?: string; onPreviewLink?: (event: MouseEvent<HTMLAnchorElement>) => void; details?: ReactNode;
    hidePreviewDownload?: boolean;
    previewEnabled?: boolean;
    listStyle?: 'classified' | 'documents';
    finalDelivery?: boolean; adopted?: boolean;
    document?: DocumentType; selectionPresentation?: 'checkbox' | 'menu'; selectionLabel?: string; statusLabel?: string; retryLabel?: string; onUpload?: () => void; onRevoke?: () => void; onDownload?: () => void; uploadLabel?: string;
    material: Material; onPreview: (material: Material) => void;
    selected?: boolean; onSelect?: () => void; delivered?: boolean; disabled?: boolean;
    editEnabled?: boolean; onReveal?: () => void;
    onEdit?: (material: Material) => void; onVersions?: (material: Material) => void;
    onSources?: (material: Material) => void; onExclude?: () => void; onRetry?: () => void;
}) {
    const [open, setOpen] = useState(false);
    const menuId = useId();
    const { setOpen: setParentMenuOpen } = useMaterialMenu();
    useEffect(() => () => setParentMenuOpen(menuId, false), [menuId, setParentMenuOpen]);
    const status = statusLabel || (delivered ? '已交付' : m.excluded ? '已排除' : m.read === 'failed' ? '读取失败' : m.read === 'unread' ? '未读取' : selected === true ? '已选择' : m.group === 'reference' ? '可用资料' : '生成产物');
    const displayName = listStyle ? documentTitle(m.name, document) : m.name;
    const meta = listStyle === 'classified' ? '' : listStyle === 'documents' ? [m.category, `V${m.version}`].filter(Boolean).join(' · ') : [document?.kind === 'LINK' ? document.linkLabel || 'Lark 链接' : '', `v${m.version}`, m.category || (m.origin === 'manual' ? '手动添加' : ''), status].filter(Boolean).join(' · ');
    const menu = [
        ...(onUpload ? [{ key: 'upload', label: uploadLabel, icon: <Upload size={14} />, disabled, onClick: onUpload }] : []),
        ...(!hidePreviewDownload && previewEnabled ? [{ key: 'preview', label: '预览文档', icon: <Eye size={14} />, onClick: () => onPreview(m) }] : []),
        ...(onSelect && selectionPresentation === 'menu' ? [{ key: 'selection', label: selectionLabel || (selected ? '取消选择' : '选择文档'), icon: selected ? <X size={14} /> : <Check size={14} />, disabled, onClick: onSelect }] : []),
        ...(!hidePreviewDownload && m.read === 'ready' && (m.body || m.blob || onDownload) ? [{ key: 'download', label: '下载文件', icon: <Download size={14} />, onClick: () => onDownload ? onDownload() : downloadMaterial(m) }] : []),
        ...(m.url && /^https?:\/\//i.test(m.url) ? [{ key: 'original', label: '打开原始链接', icon: <ExternalLink size={14} />, onClick: () => window.open(m.url, '_blank', 'noopener,noreferrer') }] : []),
        ...(onReveal ? [{ key: 'reveal', label: '在 Finder 中显示', icon: <Folder size={14} />, disabled, onClick: onReveal }] : []),
        ...(onEdit && (editEnabled ?? canEditMaterial(m)) ? [{ key: 'edit', label: '编辑文档', icon: <Pencil size={14} />, disabled, onClick: () => onEdit(m) }] : []),
        ...(onVersions ? [{ key: 'versions', label: '版本记录', icon: <History size={14} />, onClick: () => onVersions(m) }] : []),
        ...(onSources && m.sources ? [{ key: 'sources', label: '查看来源', icon: <FileSearch size={14} />, onClick: () => onSources(m) }] : []),
        ...(onRetry && m.read === 'failed' ? [{ key: 'retry', label: retryLabel, icon: <RotateCcw size={14} />, disabled, onClick: onRetry }] : []),
        ...(onExclude ? [{ key: 'exclude', label: listStyle ? (m.excluded ? '相关' : '不相关') : (m.excluded ? '恢复资料' : '排除资料'), icon: m.excluded ? <RotateCcw size={14} /> : <X size={14} />, disabled, onClick: onExclude }] : []),
    ];
    const titleActions = menu.filter(item => !['upload', 'selection', 'preview'].includes(item.key) && (item.key !== 'download' || adopted));
    const iconPath = m.format === 'markdown' ? `${m.name}.md` : m.format === 'html' ? `${m.name}.html` : m.name;
    const defaultIcon = listStyle === 'classified' ? <WorkflowCategoryBadge category={m.category || '文档'} /> : listStyle === 'documents' ? <WorkflowDocumentIcon document={document} /> : document ? <DocumentTypeIcon {...document} /> : m.format === 'link' ? <ExternalLink size={18} aria-hidden /> : <FileTypeIcon path={iconPath} />;
    const icon = imagePreview ? <WorkflowImageThumbnail {...imagePreview} fallback={defaultIcon} /> : defaultIcon;
    const previewContent = <>{icon}<span className="wf-material-info"><span className="wf-material-title" title={displayName}>{displayName}</span>{meta && <span className="wf-material-meta" title={meta}>{meta}</span>}{details}</span></>;
    const previewCard = (event: MouseEvent<HTMLElement>) => {
        // Keep native buttons/links (including the keyboard-accessible title)
        // independent; only the card's non-interactive surface opens preview.
        if (!(event.target instanceof Element) || event.target.closest('button, a, input, select, textarea, label, [role="button"], [role="checkbox"], [contenteditable="true"]')) return;
        onPreview(m);
    };
    return <article className="wf-material workspace-artifact-card" aria-label={`${m.name} · v${m.version}`} data-final-delivery={finalDelivery || undefined} data-selected={selected || undefined} data-excluded={m.excluded || undefined} data-read={m.read} data-menu-open={open || undefined} onClick={finalDelivery && previewEnabled ? previewCard : undefined}>
        <div className="wf-material-row">
            {onSelect && selectionPresentation === 'checkbox' && <label className="wf-material-select"><input type="checkbox" aria-label={selectionLabel || `选择 ${m.name} v${m.version}`} disabled={disabled} checked={!!selected} onChange={onSelect} /></label>}
            {finalDelivery ? <div className="wf-material-main">
                <span className="wf-material-type-icon">{icon}</span>
                <div className="wf-material-info">
                    <div className="wf-material-title-row">
                        <button type="button" disabled={!previewEnabled} className="wf-material-title wf-material-title-preview" title={displayName} onClick={() => onPreview(m)} aria-label={`预览 ${m.name} v${m.version}`}>{displayName}</button>
                        <div className="wf-material-title-actions">{titleActions.map(item => <Tooltip key={item.key} label={item.label} withClose={false} withinPortal zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal + 10} events={{ hover: true, focus: true }}><button type="button" className="wf-material-icon" aria-label={item.label} disabled={'disabled' in item ? item.disabled : false} onClick={item.onClick}>{item.icon}</button></Tooltip>)}</div>
                    </div>
                    {meta && <span className="wf-material-meta" title={meta}>{meta}</span>}
                    {details}
                </div>
            </div> : !previewEnabled ? <div className="wf-material-preview">{previewContent}</div> : previewHref ? <a className="wf-material-preview" href={previewHref} target="_blank" rel="noopener noreferrer" aria-label={m.name} onClick={onPreviewLink}>{previewContent}</a> : <button type="button" className="wf-material-preview" onClick={() => onPreview(m)} aria-label={`预览 ${m.name} v${m.version}`}>{previewContent}</button>}
            <div className="wf-material-actions">
                {onRetry && m.read === 'failed' && <Tooltip label={retryLabel} withClose={false} withinPortal events={{ hover: true, focus: true }}><button type="button" className="wf-material-icon workspace-artifact-action" aria-label="重试" disabled={disabled} onClick={onRetry}><RotateCcw size={14} /></button></Tooltip>}
                {!finalDelivery && listStyle && onExclude && <button type="button" className="wf-material-icon" disabled={disabled} onClick={onExclude}>{m.excluded ? '相关' : '不相关'}</button>}
                {finalDelivery ? adopted ? <button type="button" className="wf-adopt-final" disabled={disabled || !onRevoke} onClick={onRevoke}>取消采纳</button> : <button type="button" className="wf-adopt-final wf-suggestion-adopt" disabled={disabled || !onUpload} onClick={onUpload}>设为终稿</button> : <PopupMenu open={open} onOpenChange={(next) => { setOpen(next); setParentMenuOpen(menuId, next); }}>
                    <PopupMenu.Trigger asChild><button type="button" className="wf-material-icon wf-material-more workspace-artifact-action" aria-label={`${m.name} 更多操作`} title="更多操作"><MoreVertical size={14} /></button></PopupMenu.Trigger>
                    <PopupMenu.Content aria-label={`${m.name} 操作`} align="end" size="sm" classNames={{ content: 'wf-document-menu', item: 'wf-document-menu-item' }} styles={{ content: { zIndex: APP_OVERLAY_Z_INDEX.requirementDetailModal + 10 } }} menu={menu} />
                </PopupMenu>}
            </div>
        </div>
    </article>;
}
