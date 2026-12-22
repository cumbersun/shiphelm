/** Keeps background list updates from replacing a summary editor that still has a draft. */
export function createSummaryEditCoordinator() {
    const activeEditors = new Set<string>();
    let refresh = () => {};
    let refreshPending = false;
    let blockPointerClick = false;

    const flush = () => {
        if (activeEditors.size > 0 || !refreshPending) return;
        refreshPending = false;
        refresh();
    };

    return {
        setRefresh(next: () => void) {
            refresh = next;
        },
        editorChanged(rowId: string, editing: boolean) {
            if (editing) activeEditors.add(rowId);
            else activeEditors.delete(rowId);
            flush();
        },
        summarySaved() {
            refreshPending = true;
            flush();
        },
        pointerDownOnTitle() {
            blockPointerClick = activeEditors.size > 0;
        },
        shouldOpenRow() {
            const blocked = blockPointerClick || activeEditors.size > 0;
            blockPointerClick = false;
            return !blocked;
        },
    };
}
