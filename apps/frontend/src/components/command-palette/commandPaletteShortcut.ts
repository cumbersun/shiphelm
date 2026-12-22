const BLOCKING_DIALOG_SELECTOR = '[data-command-palette-blocking="true"], [role="alertdialog"]';

export function isCommandPaletteShortcut(event: KeyboardEvent) {
    return !event.isComposing
        && event.key.toLocaleLowerCase() === 'k'
        && event.metaKey
        && !event.ctrlKey
        && !event.altKey;
}

export function hasBlockingCommandPaletteDialog(root: ParentNode = document) {
    return [...root.querySelectorAll<HTMLElement>(BLOCKING_DIALOG_SELECTOR)].some((element) => (
        !element.hidden && element.getAttribute('aria-hidden') !== 'true'
    ));
}
