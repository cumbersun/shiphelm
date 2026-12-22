import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import { Textarea as GateTextarea } from '@gate/gate-ui';
import { IconPencil } from '@/ui/icons';
import { request } from '@/utils/request';
import { SummaryInlineActions } from '@/views/project-space/SummaryInlineActions';

export function RequirementSummaryCell({ value, rowId }: { value: string; rowId: string }) {
    const [editing, setEditing] = useState(false);
    const [displayValue, setDisplayValue] = useState(value);
    const [draftValue, setDraftValue] = useState(value);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState('');
    const trigger = useRef<HTMLButtonElement>(null);
    const panel = useRef<HTMLDivElement>(null);
    const restoreFocus = useRef(false);
    const composing = useRef(false);
    const savingLock = useRef(false);
    const generation = useRef(0);
    const hintId = useId();
    const errorId = useId();

    useEffect(() => { setDisplayValue(value); }, [value]);
    useEffect(() => () => { generation.current += 1; }, [rowId]);
    useLayoutEffect(() => {
        if (editing) panel.current?.querySelector('textarea')?.focus();
        else if (restoreFocus.current) {
            trigger.current?.focus();
            restoreFocus.current = false;
        }
    }, [editing]);

    const closeEditor = () => {
        restoreFocus.current = Boolean(panel.current?.contains(document.activeElement));
        composing.current = false;
        setEditing(false);
    };
    const handleCancel = () => {
        if (savingLock.current) return;
        setDraftValue(displayValue);
        setError('');
        closeEditor();
    };
    const handleSave = async () => {
        if (!rowId || savingLock.current || composing.current) return;
        const summary = draftValue.trim();
        if (summary === displayValue.trim()) { closeEditor(); return; }
        savingLock.current = true;
        setSaving(true);
        setError('');
        const currentGeneration = generation.current;
        try {
            await request.patch(`/api/requirements/${rowId}`, { summary });
            if (currentGeneration !== generation.current) return;
            setDisplayValue(summary);
            closeEditor();
            window.dispatchEvent(new CustomEvent('aicp:list-refresh'));
        } catch {
            if (currentGeneration !== generation.current) return;
            setError('摘要保存失败，内容已保留，请重试');
            if (panel.current?.contains(document.activeElement)) panel.current.querySelector('textarea')?.focus();
        } finally {
            if (currentGeneration === generation.current) {
                savingLock.current = false;
                setSaving(false);
            }
        }
    };

    if (editing) return <div ref={panel} className="relative flex min-w-0 flex-col"
        onClick={(event) => event.stopPropagation()}
        onKeyDown={(event) => {
            if (composing.current || event.nativeEvent.isComposing || event.nativeEvent.keyCode === 229) return;
            if (event.key === 'Escape') {
                event.preventDefault(); event.stopPropagation(); handleCancel();
            } else if (event.key === 'Enter' && (event.ctrlKey || event.metaKey)) {
                event.preventDefault(); event.stopPropagation(); void handleSave();
            }
        }}>
        <div className="relative">
            <GateTextarea aria-label="编辑需求摘要" aria-describedby={`${hintId}${error ? ` ${errorId}` : ''}`}
                aria-invalid={Boolean(error)} aria-busy={saving} maxLength={100} showLimitText={false}
                value={draftValue} readOnly={saving}
                onCompositionStart={() => { composing.current = true; }}
                onCompositionEnd={() => { composing.current = false; }}
                onChange={(event) => { setDraftValue(event.currentTarget.value); setError(''); }}
                rows={3} resize="none" className="w-full text-[12px]" classNames={{ input: '!pb-9' }} />
            <SummaryInlineActions saving={saving} onConfirm={() => void handleSave()} onCancel={handleCancel}
                className="absolute bottom-2 right-2" />
        </div>
        <span id={hintId} className="mt-1 text-[11px] text-[var(--color-text-text-secondary)]">Ctrl/⌘ + Enter 保存 · Esc 取消</span>
        <span role="status" className="sr-only">{saving ? '正在保存摘要' : ''}</span>
        {error && <span id={errorId} role="alert" className="mt-1 text-[12px] text-[var(--app-danger)]">{error}</span>}
    </div>;

    return <button ref={trigger} type="button" aria-label={`编辑摘要：${displayValue || '暂无'}`}
        className="group/requirement-summary relative flex w-full min-w-0 items-center gap-1.5 rounded border-0 bg-transparent px-0 py-0.5 text-left font-normal focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--color-text-text-primary)]"
        onClick={(event) => {
            event.stopPropagation(); setDraftValue(displayValue); setError(''); setEditing(true);
        }}
        onAuxClick={(event) => event.stopPropagation()}>
        <span className="block min-w-0 flex-1 truncate text-[12px] text-[var(--app-text)]" title={displayValue || undefined}>
            {displayValue || <span className="text-[var(--app-text-muted)]">暂无</span>}
        </span>
        <IconPencil size={12} stroke={1.5} aria-hidden className="shrink-0 text-[var(--color-text-text-tertiary)] opacity-0 group-hover/requirement-summary:opacity-100 group-focus-visible/requirement-summary:opacity-100 transition-opacity duration-150 motion-reduce:transition-none" />
    </button>;
}
