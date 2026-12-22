import { propertySelectionEqual, usePropertySelectionDraft } from '@/ui/usePropertySelectionDraft';

/** Compatibility adapter: dismiss once, save in the background, retain failed choices for retry. */
export function useSidebarSelectionDraft(value: string[], onSave: (next: string[]) => void | Promise<void>) {
    const selection = usePropertySelectionDraft({ value, onSave, equal: propertySelectionEqual, closeOnCommit: true });
    return {
        opened: selection.opened,
        draft: selection.opened || selection.localSaving || selection.error ? selection.draft : value,
        saving: selection.localSaving,
        error: Boolean(selection.error),
        open: selection.open,
        change: (next: string[]) => {
            // Ignore Gate's empty change emitted while dismissing/unmounting the menu.
            if (selection.openedRef.current && !selection.savingRef.current) selection.updateDraft(next);
        },
        close: () => selection.commit([...selection.draftRef.current]),
    };
}
