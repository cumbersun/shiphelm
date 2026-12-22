/** Shared explicit save and cancel actions for property selection drafts. */
export function PropertySelectionFooter({ saving, error, onCancel, onSave, confirmLabel = '保存' }: {
    confirmLabel?: string;
    saving: boolean; error: string; onCancel: () => void; onSave: () => void;
}) {
    return <div className="px-2 py-2" aria-busy={saving}>
        {error && <span role="alert" className="mb-2 block text-[12px] text-[var(--function-error)]">{error}</span>}
        <div className="flex justify-end gap-2 text-[12px] font-normal">
            <button type="button" disabled={saving} onClick={onCancel} className="h-[28px] cursor-pointer rounded-full border-0 bg-transparent px-3 text-[var(--color-text-text-secondary)] hover:bg-[var(--color-cmpt-component-hover)] disabled:cursor-default disabled:opacity-50">取消</button>
            <button type="button" disabled={saving} onClick={onSave} className="h-[28px] cursor-pointer rounded-full border-0 bg-[var(--color-text-text-primary)] px-3 text-[var(--color-bg-primary)] disabled:cursor-default disabled:opacity-50">{saving ? '保存中…' : error ? '重试保存' : confirmLabel}</button>
        </div>
    </div>;
}

/** Background selection saves report failures beside the property, never in the menu. */
export function PropertySelectionFeedback({ saving, error, onRetry }: {
    saving: boolean; error: string; onRetry: () => void;
}) {
    if (saving || !error) return null;
    return <div className="flex items-center justify-between gap-2 px-2 py-2 text-[12px] font-normal" aria-busy={saving}>
            <span role="alert" className="text-[var(--function-error)]">{error}</span>
            <button type="button" onClick={onRetry} className="h-7 shrink-0 cursor-pointer rounded-full border-0 bg-transparent px-3 hover:bg-[var(--color-cmpt-component-hover)]">重试保存</button>
    </div>;
}
