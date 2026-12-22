import { useState } from 'react';
import { Button } from '@gate/gate-ui';
import { Dialog } from '@/ui';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { patchConversation, type Conversation } from './api';

export function ConversationRenameDialog({ row, onClose, onChanged }: { row: Conversation; onClose: () => void; onChanged: (row: Conversation) => Promise<void> }) {
    const [title, setTitle] = useState(row.title);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const save = async () => {
        if (busy || !title.trim()) return;
        setBusy(true); setError('');
        try { await onChanged(await patchConversation(row.id, { title: title.trim() })); onClose(); }
        catch (e) { setError(e instanceof Error ? e.message : '保存失败，请重试'); }
        finally { setBusy(false); }
    };
    return <Dialog open onOpenChange={open => { if (!open && !busy) onClose(); }}><Dialog.Content title="重命名会话" type="sm" zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal}>
        <form onSubmit={event => { event.preventDefault(); void save(); }}>
            <input autoFocus className="cli-path-input" aria-label="会话名称" maxLength={80} value={title} disabled={busy} onChange={event => setTitle(event.target.value)} />
            {error && <p role="alert">{error}</p>}
            <div className="cli-action-group cli-dialog-actions cli-rename-actions"><Button type="secondary" disabled={busy} onClick={onClose}>取消</Button><Button type="primary" disabled={busy || !title.trim()} onClick={() => void save()}>保存</Button></div>
        </form>
    </Dialog.Content></Dialog>;
}
