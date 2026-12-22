import { useEffect, useRef, useState, type RefObject } from 'react';

/** Selection transaction shared by create drafts and persisted detail fields.
 * The caller supplies onSave: either fill a local form or await a server mutation.
 * Multi-select callers commit on dismissal; unchanged selections do not write.
 * Background saves retain a failed draft for retry without reopening.
 */
export function usePropertySelectionDraft<T>({ value, onSave, equal = Object.is, readOnly = false, saving = false, triggerRef, onOpen, onClose, closeOnCommit = false }: {
    closeOnCommit?: boolean;
    value: T;
    onSave: (next: T) => unknown | Promise<unknown>;
    equal?: (a: T, b: T) => boolean;
    readOnly?: boolean;
    saving?: boolean;
    triggerRef?: RefObject<HTMLElement | null>;
    onOpen?: () => void;
    onClose?: () => void;
}) {
    const [opened, setOpened] = useState(false);
    const [draft, setDraft] = useState(value);
    const [error, setError] = useState('');
    const [localSaving, setLocalSaving] = useState(false);
    const draftRef = useRef(value);
    const baselineRef = useRef(value);
    const openedRef = useRef(false);
    const savingRef = useRef(false);
    const mounted = useRef(true);
    const session = useRef(0);
    const failedRef = useRef(false);
    useEffect(() => { mounted.current = true; return () => { mounted.current = false; }; }, []);
    useEffect(() => {
        if (!openedRef.current && !savingRef.current && !failedRef.current) { draftRef.current = value; baselineRef.current = value; setDraft(previous => equal(previous, value) ? previous : value); }
    }, [value]);
    const updateDraft = (next: T) => { draftRef.current = next; setDraft(next); setError(''); };
    const close = (restoreFocus = true) => {
        openedRef.current = false; setOpened(false); setError(''); onClose?.();
        if (restoreFocus) requestAnimationFrame(() => { if (mounted.current && !openedRef.current && document.activeElement === document.body) triggerRef?.current?.focus(); });
    };
    const cancel = (restoreFocus = true) => {
        if (savingRef.current || saving) return;
        session.current += 1; failedRef.current = false; updateDraft(baselineRef.current); close(restoreFocus);
    };
    const open = () => {
        if (readOnly || saving || savingRef.current || openedRef.current) return;
        onOpen?.(); session.current += 1; baselineRef.current = value;
        if (!closeOnCommit || !failedRef.current) updateDraft(value);
        openedRef.current = true; setOpened(true);
    };
    const commit = async (next = draftRef.current, restoreFocus = true) => {
        if ((!openedRef.current && !(closeOnCommit && failedRef.current)) || readOnly || saving || savingRef.current) return;
        if (equal(next, baselineRef.current)) { failedRef.current = false; close(restoreFocus); return; }
        const currentSession = session.current;
        savingRef.current = true; setLocalSaving(true); failedRef.current = false; setError('');
        if (closeOnCommit) close(restoreFocus);
        try {
            const result = onSave(next);
            if (result && typeof (result as PromiseLike<unknown>).then === 'function') await result;
            if (!mounted.current || currentSession !== session.current) return;
            baselineRef.current = next;
            if (!closeOnCommit) close(restoreFocus);
        } catch {
            if (mounted.current && currentSession === session.current) { failedRef.current = true; setError('保存失败，请重试'); }
        } finally {
            savingRef.current = false;
            if (mounted.current) setLocalSaving(false);
        }
    };
    useEffect(() => {
        if (readOnly && openedRef.current) { session.current += 1; updateDraft(value); close(false); }
    }, [readOnly]);
    return { opened, draft, error, localSaving, draftRef, openedRef, savingRef, open, cancel, commit, updateDraft };
}

export function propertySelectionEqual(a: string[], b: string[]) {
    return a.length === b.length && a.every(value => b.includes(value));
}
