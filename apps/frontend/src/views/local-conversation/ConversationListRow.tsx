import { useEffect, useRef, useState } from 'react';
import { Archive, ArchiveRestore, Clock3, Folder, MoreVertical, Pencil, RotateCcw } from 'lucide-react';
import { ConversationRenameDialog } from './ConversationRenameDialog';
import { Tooltip } from '@gate/gate-ui';
import { InlineLoading, PopupMenu } from '@/ui';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { archiveConversation, conversationAPI, localGet, type Conversation, type Workspace } from './api';
import { terminal } from './session';
import { ExecutionProviderIcon } from './ExecutionProviderIcon';

export function ConversationListRow({ row, selected, running, disabled, onSelect, onChanged, workflowActions }: { row: Conversation; selected: boolean; running: boolean; disabled: boolean; onSelect: () => void; onChanged: (row: Conversation) => Promise<void>; workflowActions?: { onRestart?: () => void; restoreBlocked?: string } }) {
    const [menu, setMenu] = useState(false);
    const [rename, setRename] = useState(false);
    const [preview, setPreview] = useState(false);
    const hoverTimer = useRef<ReturnType<typeof setTimeout>>();
    const directoryKey = `${row.id}:${row.workspace_ref ?? ''}`;
    const [directory, setDirectory] = useState<{ key: string; path?: string; failed?: boolean }>();
    const path = !row.workspace_ref ? '未记录工作目录' : directory?.key !== directoryKey ? '读取中…' : directory.path || (directory.failed ? '本机目录暂不可用' : '读取中…');
    const [archiveBlocked, setArchiveBlocked] = useState(true);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const clearHoverTimer = () => { clearTimeout(hoverTimer.current); hoverTimer.current = undefined; };
    const closePreview = () => { clearHoverTimer(); setPreview(false); };
    const openPreview = () => { clearHoverTimer(); if (!disabled && !busy && !menu && !rename) hoverTimer.current = setTimeout(() => setPreview(true), 400); };
    const leavePreview = () => { clearHoverTimer(); hoverTimer.current = setTimeout(() => setPreview(false), 120); };
    useEffect(() => () => clearHoverTimer(), []);
    useEffect(() => { if (menu || rename || disabled || busy) closePreview(); }, [menu, rename, disabled, busy, row.id]);
    useEffect(() => {
        if (!preview) return;
        const escape = (event: KeyboardEvent) => { if (event.key === 'Escape') { event.stopPropagation(); closePreview(); } };
        const scroll = () => closePreview();
        window.addEventListener('keydown', escape, true);
        window.addEventListener('scroll', scroll, true);
        return () => { window.removeEventListener('keydown', escape, true); window.removeEventListener('scroll', scroll, true); };
    }, [preview]);
    useEffect(() => {
        if ((!menu && !preview) || !row.workspace_ref || (directory?.key === directoryKey && directory.path)) return;
        let disposed = false;
        setDirectory({ key: directoryKey });
        void localGet<Workspace>(`/workspaces/resolve?${new URLSearchParams({ conversation_id: row.id, workspace_ref: row.workspace_ref })}`)
            .then((value) => { if (!disposed) setDirectory({ key: directoryKey, path: value.path, failed: !value.path }); })
            .catch(() => { if (!disposed) setDirectory({ key: directoryKey, failed: true }); });
        return () => { disposed = true; };
    }, [menu, preview, directoryKey, row.id, row.workspace_ref]);
    useEffect(() => {
        if (!menu || workflowActions) return;
        let disposed = false;
        setArchiveBlocked(true);
        void conversationAPI.runs(row.id).then((runs) => { if (!disposed) setArchiveBlocked(runs.some((run) => !terminal(run.status))); }).catch(() => { if (!disposed) setArchiveBlocked(true); });
        return () => { disposed = true; };
    }, [menu, row.id, row.workspace_ref]);
    const update = async (action: () => Promise<Conversation>) => {
        if (busy) return;
        setBusy(true); setError('');
        try { const updated = await action(); await onChanged(updated); setRename(false); }
        catch (e) { setError(e instanceof Error ? e.message : '操作失败，请重试'); }
        finally { setBusy(false); }
    };
    const updated = row.updated_at ? new Date(row.updated_at) : undefined;
    const updatedLabel = updated && Number.isFinite(updated.getTime()) ? new Intl.DateTimeFormat('zh-CN', { dateStyle: 'medium', timeStyle: 'short' }).format(updated) : '暂无记录';
    const providerLabel = ({ codex: 'Codex', cursor: 'Cursor', claude: 'Claude Code' } as Record<string, string>)[row.provider ?? ''] || row.provider || '未选择客户端';
    // Gate adds 6px for arrowless tooltips: 30 + 6 clears the 28px more button with an 8px gap.
    return <div data-sidebar-glide-row className={`cli-conversation-row${selected ? ' selected' : ''}`} data-menu-open={menu || undefined}>
        <Tooltip opened={preview && !menu && !rename && !disabled && !busy} position="right-start" offset={30} floatingStrategy="fixed" withinPortal withArrow={false} withClose={false}
            events={{ hover: false, focus: false, touch: false }} zIndex={APP_OVERLAY_Z_INDEX.globalNavigation}
            classNames={{ tooltip: 'cli-conversation-preview' }} onMouseEnterTooltip={clearHoverTimer} onMouseLeaveTooltip={leavePreview}
            label={<><strong className="cli-conversation-preview-title">{row.title}</strong>
                <div className="cli-conversation-preview-line"><Clock3 size={14} aria-hidden /><span>最后更新：<time dateTime={updated && Number.isFinite(updated.getTime()) ? row.updated_at : undefined}>{updatedLabel}</time></span></div>
                <div className="cli-conversation-preview-line"><Folder size={14} aria-hidden /><span>工作目录：{path}</span></div>
                <div className="cli-conversation-preview-line"><ExecutionProviderIcon provider={row.provider ?? ''} /><span>CLI：{providerLabel}{row.last_model ? ` · ${row.last_model}` : ''}</span></div></>}>
            <button className="cli-conversation-select" disabled={disabled || busy} onMouseEnter={openPreview} onMouseLeave={leavePreview} onFocus={openPreview} onBlur={closePreview} onClick={() => { closePreview(); onSelect(); }}><span>{row.title}</span>{running && <InlineLoading />}</button>
        </Tooltip>
        <PopupMenu open={menu} onOpenChange={setMenu} disabled={disabled || busy}>
            <PopupMenu.Trigger><button className="cli-conversation-more" aria-label={`${row.title}的更多操作`} onMouseEnter={closePreview} onFocus={closePreview}><MoreVertical size={14} aria-hidden /></button></PopupMenu.Trigger>
            <PopupMenu.Content aria-label="会话操作" styles={{ content: { zIndex: APP_OVERLAY_Z_INDEX.globalNavigation, width: 280, maxWidth: 'calc(100vw - 32px)' } }} popupRender={({ menu: items }) => <div className="cli-conversation-menu">
                <div className="cli-conversation-menu-title">{row.title}</div>
                {items.map((item) => <button key={item.key} disabled={item.disabled} onClick={() => { setMenu(false); item.onClick?.(); }}>{item.icon}{item.label}</button>)}
                <div className="cli-conversation-directory"><span>工作目录：</span><span title={path}>{path}</span></div>
            </div>} menu={[
                ...(workflowActions?.onRestart && row.status !== 'archived' ? [{ key: 'restart', label: '从头开始', icon: <RotateCcw size={16} />, onClick: workflowActions.onRestart }] : []),
                { key: 'rename', label: '重命名', icon: <Pencil size={16} />, onClick: () => { setError(''); setRename(true); } },
                { key: 'archive', label: row.status === 'archived' ? '恢复会话' : '归档会话', icon: row.status === 'archived' ? <ArchiveRestore size={16} /> : <Archive size={16} />, disabled: !workflowActions && (running || archiveBlocked), onClick: () => void update(async () => { if (row.status === 'archived' && workflowActions?.restoreBlocked) throw new Error(workflowActions.restoreBlocked); await archiveConversation(row.id, row.status !== 'archived'); return { ...row, status: row.status === 'archived' ? 'active' : 'archived' }; }) },
            ]} />
        </PopupMenu>
        {error && !rename && <p role="alert">{error}</p>}
        {rename && <ConversationRenameDialog row={row} onClose={() => setRename(false)} onChanged={onChanged} />}
    </div>;
}
