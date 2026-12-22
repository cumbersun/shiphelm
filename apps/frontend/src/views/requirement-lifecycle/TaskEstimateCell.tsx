import { useEffect, useRef, useState } from 'react';
import { Clock3 } from 'lucide-react';
import { usePatchWorkItemMutation } from '@/api/workItemsApi';
import { showErrorToast } from '@/utils/errorToast';

export function TaskEstimateCell({ id, estimateDays, readOnly }: {
    id: string;
    estimateDays?: string | number | null;
    readOnly?: boolean;
}) {
    const mutation = usePatchWorkItemMutation();
    const [value, setValue] = useState(String(estimateDays ?? ''));
    const saved = useRef(String(estimateDays ?? ''));
    const saving = useRef(false);
    const editing = useRef(false);
    const itemId = useRef(id);
    useEffect(() => {
        const itemChanged = itemId.current !== id;
        itemId.current = id;
        saved.current = String(estimateDays ?? '');
        if (itemChanged) editing.current = false;
        // A refetch after saving must not replace a draft the user has started editing.
        if (itemChanged || (!editing.current && !saving.current)) setValue(saved.current);
    }, [id, estimateDays]);
    const save = async (draft: string) => {
        if (readOnly || saving.current) return;
        if (draft === '.') { setValue(saved.current); return; }
        const estimate = draft === '' ? null : Number(draft);
        if (estimate === null && saved.current === '') return;
        if (estimate !== null && (!Number.isFinite(estimate) ||
            (saved.current !== '' && estimate === Number(saved.current)))) return;
        saving.current = true;
        try {
            await mutation.mutateAsync({ id, patch: { estimate_days: estimate } });
            if (itemId.current !== id) return;
            saved.current = String(estimate ?? '');
            if (!editing.current) setValue(saved.current);
        } catch (error) {
            showErrorToast(error, '预估工时更新失败');
        } finally {
            saving.current = false;
        }
    };
    return <label data-task-row-exclude="" title="预估工时（人天），最多一位小数"
        className="requirement-task-estimate inline-flex h-[28px] items-center gap-1 rounded-full bg-[var(--color-cmpt-button-soft,#f5f6f7)] px-2 text-[12px] text-[var(--app-text)]"
        onClick={event => event.stopPropagation()} onKeyDown={event => event.stopPropagation()}>
        <Clock3 size={14} className="shrink-0 text-[var(--color-text-text-secondary)]" aria-hidden />
        <input aria-label="预估工时（人天）" inputMode="decimal" placeholder="预估工时"
            className="w-0 min-w-0 flex-1 border-0 bg-transparent p-0 text-[12px] outline-none"
            value={value} disabled={readOnly || mutation.isPending}
            onChange={event => { if (/^\d*(\.\d?)?$/.test(event.target.value)) setValue(event.target.value); }}
            onFocus={() => { editing.current = true; }}
            onBlur={event => { editing.current = false; void save(event.currentTarget.value); }}
            onKeyDown={event => {
                if (event.key === 'Enter') { event.preventDefault(); event.currentTarget.blur(); }
                if (event.key === 'Escape') { event.preventDefault(); setValue(saved.current); }
            }} />
        <span className="shrink-0 text-[12px] text-[var(--app-text-muted)]">人天</span>
    </label>;
}
